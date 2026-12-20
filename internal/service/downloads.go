package service

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/sysproc"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// 下载: files of SMB and WebDAV shares and Jellyfin/Emby items (the
// original files, never transcoded) are copied into the download folder
// (Videos\MyPlayerGO unless set otherwise) so they play offline. Downloads
// belong to this PC, not to an account: one index,
// <DataDir>\downloads\downloads.json, shared by every account and never
// synced. Files keep readable names (<Title> (<Year>)\file, <Series>\Season
// NN\file, a folder's own structure); partial files end in .mpgdl until
// they are complete. Playing an item with a finished download plays the
// local copy (PlayMedia), while history and media-server progress stay
// keyed to the original item.

// DownloadRequest asks for one item (or folder) to be downloaded.
type DownloadRequest struct {
	ServerID      string  `json:"serverId"`
	Path          string  `json:"path"`
	StreamURL     string  `json:"streamUrl,omitempty"`
	RemoteID      string  `json:"remoteId,omitempty"`
	MediaID       string  `json:"mediaId,omitempty"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"originalTitle,omitempty"`
	Year          int     `json:"year,omitempty"`
	Kind          string  `json:"kind,omitempty"`
	EpisodeLabel  string  `json:"episodeLabel,omitempty"`
	PosterURL     string  `json:"posterUrl,omitempty"`
	BackdropURL   string  `json:"backdropUrl,omitempty"`
	DurationSec   float64 `json:"durationSec,omitempty"`
	SizeBytes     int64   `json:"sizeBytes,omitempty"`
	Folder        bool    `json:"folder,omitempty"`
}

// DownloadItem is one download as the pages show it.
type DownloadItem struct {
	ID            string  `json:"id"`
	ServerID      string  `json:"serverId"`
	Path          string  `json:"path"`
	RemoteID      string  `json:"remoteId,omitempty"`
	MediaID       string  `json:"mediaId,omitempty"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"originalTitle,omitempty"`
	Year          int     `json:"year,omitempty"`
	Kind          string  `json:"kind,omitempty"`
	EpisodeLabel  string  `json:"episodeLabel,omitempty"`
	SeriesName    string  `json:"seriesName,omitempty"`
	PosterURL     string  `json:"posterUrl,omitempty"`
	BackdropURL   string  `json:"backdropUrl,omitempty"`
	DurationSec   float64 `json:"durationSec,omitempty"`
	Folder        bool    `json:"folder,omitempty"`
	// LocalPath is the video file (a folder download's folder).
	LocalPath string `json:"localPath"`
	// State: queued | downloading | paused | failed | done.
	State string `json:"state"`
	Bytes int64  `json:"bytes"`
	Total int64  `json:"total"`
	// Speed in bytes per second.
	Speed     float64 `json:"speed"`
	Error     string  `json:"error,omitempty"`
	AddedAt   int64   `json:"addedAt"`
	DoneAt    int64   `json:"doneAt,omitempty"`
	Files     int     `json:"files,omitempty"`
	FilesDone int     `json:"filesDone,omitempty"`
	// Disc: a folder download holding a Blu-ray (BDMV), played as a disc.
	Disc bool `json:"disc,omitempty"`
}

// DownloadsState is every download, with the folder they go to (event
// myplayergo:downloads).
type DownloadsState struct {
	Items     []DownloadItem `json:"items"`
	Dir       string         `json:"dir"`
	FreeBytes int64          `json:"freeBytes"`
	// UsedBytes is the size of the finished downloads.
	UsedBytes int64 `json:"usedBytes"`
	// Active counts the downloads running now.
	Active            int  `json:"active"`
	PausedForPlayback bool `json:"pausedForPlayback,omitempty"`
}

// DownloadEstimate is what the confirm sheet shows before downloads start.
type DownloadEstimate struct {
	Count      int   `json:"count"`
	TotalBytes int64 `json:"totalBytes"`
	// Unknown counts items whose size isn't known.
	Unknown   int    `json:"unknown"`
	FreeBytes int64  `json:"freeBytes"`
	Dir       string `json:"dir"`
	// Already counts items already queued or downloaded.
	Already int `json:"already"`
}

// DownloadsEvent carries every change of the downloads to the pages.
var DownloadsEvent = mygo.NewEvent[DownloadsState]("myplayergo:downloads")

const (
	dlPartSuffix = ".mpgdl"
	dlIndexFile  = "downloads.json"
	dlVersion    = 1
)

// Replaced in tests.
var (
	// dlFreeSpace is the space free on dir's drive (false: unknown).
	dlFreeSpace = func(dir string) (int64, bool) { return freeBytes(existingDir(dir)) }
	// dlMediaToken signs a Jellyfin/Emby download.
	dlMediaToken = func(srv store.MountServer) (string, error) {
		tok, _, err := vfs.MediaServerToken(srv)
		return tok, err
	}
	// dlRefreshToken signs in to Jellyfin/Emby again after a refused token.
	dlRefreshToken = func(srv store.MountServer) error {
		_, err := vfs.RefreshMediaServerToken(srv)
		return err
	}
	// dlBackoff: waits between retries after network errors, then the
	// download fails (a retry resumes where it stopped).
	dlBackoff = []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second, 30 * time.Second, 60 * time.Second}
	// dlReserve is kept free on the disk.
	dlReserve int64 = 1 << 30
	// dlMBUnit is a "MB" of the speed limit.
	dlMBUnit int64 = 1 << 20
	// dlIdleTimeout ends a transfer that stopped sending.
	dlIdleTimeout = 60 * time.Second
	dlDefaultDir  = defaultDownloadDir
)

var (
	errDlPaused    = errors.New("paused")
	errDlPlayback  = errors.New("paused for playback")
	errDlRequeue   = errors.New("requeued")
	errDlCancelled = errors.New("cancelled")
	errDlShutdown  = errors.New("shutting down")
)

// dlPermanent marks an error retrying won't fix.
type dlPermanent struct{ err error }

func (e *dlPermanent) Error() string { return e.err.Error() }
func (e *dlPermanent) Unwrap() error { return e.err }

func permanent(err error) error { return &dlPermanent{err} }

// dlTokenRefreshes limits signing in again to once a minute per server.
var dlTokenRefreshes = &tokenRefreshes{last: map[string]time.Time{}}

type tokenRefreshes struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (t *tokenRefreshes) allow(id string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if at, ok := t.last[id]; ok && time.Since(at) < time.Minute {
		return false
	}
	t.last[id] = time.Now()
	return true
}

func dlUserErr(key string, args ...any) error {
	return &vfs.UserError{Message: i18n.T(key, args...)}
}

// dlFile is one file of a download: its remote address and its place below
// the download's root.
type dlFile struct {
	Addr string `json:"addr,omitempty"`
	// Rel is "/"-separated, every name already fit for Windows.
	Rel  string `json:"rel"`
	Size int64  `json:"size"`
	Done bool   `json:"done,omitempty"`
	// Optional: an external subtitle, skipped when it can't be fetched.
	Optional bool `json:"optional,omitempty"`
}

// dlEntry is a download as the index keeps it.
type dlEntry struct {
	DownloadItem
	StreamURL string `json:"streamUrl,omitempty"`
	// Addr is a folder download's stable address.
	Addr string `json:"addr,omitempty"`
	// Base is the download folder it was started in; Root the folder its
	// files go under.
	Base         string   `json:"base"`
	Root         string   `json:"root"`
	Sources      []dlFile `json:"sources,omitempty"`
	Listed       bool     `json:"listed,omitempty"`
	PosterFile   string   `json:"posterFile,omitempty"`
	BackdropFile string   `json:"backdropFile,omitempty"`
}

func (e *dlEntry) clone() dlEntry {
	c := *e
	c.Sources = append([]dlFile(nil), e.Sources...)
	return c
}

type dlIndex struct {
	Version int        `json:"version"`
	Items   []*dlEntry `json:"items"`
}

type dlRun struct {
	cancel context.CancelCauseFunc
	done   chan struct{}
	speed  float64
	lastT  time.Time
	lastB  int64
}

type dlDeps struct {
	dataDir     string
	settings    func() store.SoftwareSettings
	server      func(id string) (store.MountServer, bool)
	gatewayBase func() string
	emit        func(DownloadsState)
	// readOnly: an extra player reads the index, never writes it.
	readOnly bool
}

type downloads struct {
	deps dlDeps

	mu         sync.Mutex
	items      []*dlEntry
	runs       map[string]*dlRun
	running    bool
	playPaused bool
	limiter    rateLimiter
	dirty      bool
	kick       chan struct{}
	stop       chan struct{}
	lastSave   time.Time
	lastPrune  time.Time

	// The playback seen last: mpv's path, whether it streams from a remote
	// source, and the download it plays (a local copy) with how much of it
	// has really played.
	obsPath    string
	obsRemote  bool
	obsID      string
	obsPos     float64
	obsWatched float64
	// watched: finished downloads to delete once the player leaves them.
	watched map[string]bool
}

func newDownloads(deps dlDeps) *downloads {
	d := &downloads{deps: deps, runs: map[string]*dlRun{}, kick: make(chan struct{}, 1), stop: make(chan struct{}), watched: map[string]bool{}}
	d.load()
	d.limiter.setRate(d.limitRate())
	if deps.emit != nil {
		go d.emitter()
	}
	return d
}

func (d *downloads) indexDir() string  { return filepath.Join(d.deps.dataDir, "downloads") }
func (d *downloads) indexPath() string { return filepath.Join(d.indexDir(), dlIndexFile) }
func (d *downloads) artDir() string    { return filepath.Join(d.indexDir(), "art") }

// load reads the index. Downloads that were running when the app quit are
// queued again (they resume); paused ones stay paused.
func (d *downloads) load() {
	d.items = nil
	raw, err := os.ReadFile(d.indexPath())
	if err != nil {
		return
	}
	var idx dlIndex
	if json.Unmarshal(raw, &idx) != nil {
		return
	}
	for _, e := range idx.Items {
		if e == nil || e.ID == "" {
			continue
		}
		if e.State == "downloading" {
			e.State = "queued"
		}
		e.Speed = 0
		d.items = append(d.items, e)
	}
	if !d.deps.readOnly && d.pruneMissingLocked() {
		d.saveLocked()
	}
}

// pruneMissingLocked drops finished downloads whose files were deleted
// outside the app (true: something was dropped).
func (d *downloads) pruneMissingLocked() bool {
	d.lastPrune = time.Now()
	kept := d.items[:0]
	dropped := false
	for _, e := range d.items {
		if e.State == "done" && e.LocalPath != "" {
			if _, err := os.Stat(e.LocalPath); errors.Is(err, fs.ErrNotExist) {
				for _, f := range []string{e.PosterFile, e.BackdropFile} {
					if f != "" {
						_ = os.Remove(filepath.Join(d.artDir(), f))
					}
				}
				dropped = true
				continue
			}
		}
		kept = append(kept, e)
	}
	d.items = kept
	return dropped
}

func (d *downloads) saveLocked() {
	if d.deps.readOnly {
		return
	}
	d.lastSave = time.Now()
	raw, err := json.MarshalIndent(dlIndex{Version: dlVersion, Items: d.items}, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(d.indexDir(), 0o755); err != nil {
		return
	}
	tmp := d.indexPath() + ".tmp"
	if os.WriteFile(tmp, raw, 0o644) == nil {
		_ = os.Rename(tmp, d.indexPath())
	}
}

// notifyLocked marks the state changed: force sends it at once, else the
// emitter sends it within a quarter of a second.
func (d *downloads) notifyLocked(force bool) {
	d.dirty = true
	if force {
		select {
		case d.kick <- struct{}{}:
		default:
		}
	}
}

func (d *downloads) emitter() {
	t := time.NewTicker(250 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-d.stop:
			return
		case <-d.kick:
		case <-t.C:
		}
		d.mu.Lock()
		if !d.dirty {
			d.mu.Unlock()
			continue
		}
		d.dirty = false
		st := d.stateLocked()
		d.mu.Unlock()
		d.deps.emit(st)
	}
}

func (d *downloads) find(id string) *dlEntry {
	for _, e := range d.items {
		if e.ID == id {
			return e
		}
	}
	return nil
}

// dir is the download folder for new downloads.
func (d *downloads) dir() string {
	if s := strings.TrimSpace(d.deps.settings().DownloadDir); s != "" {
		return filepath.Clean(s)
	}
	return dlDefaultDir()
}

func (d *downloads) concurrency() int {
	n := d.deps.settings().DownloadConcurrency
	if n <= 0 {
		return 2
	}
	return min(n, 3)
}

func (d *downloads) limitRate() float64 {
	n := d.deps.settings().DownloadLimitMBps
	if n <= 0 {
		return 0
	}
	return float64(int64(n) * dlMBUnit)
}

func (d *downloads) stateLocked() DownloadsState {
	dir := d.dir()
	st := DownloadsState{Items: make([]DownloadItem, 0, len(d.items)), Dir: dir, PausedForPlayback: d.playPaused}
	base := ""
	if d.deps.gatewayBase != nil {
		base = d.deps.gatewayBase()
	}
	for _, e := range d.items {
		it := e.DownloadItem
		if base != "" && e.PosterFile != "" {
			it.PosterURL = base + "/downloads/art/" + e.PosterFile
		}
		if base != "" && e.BackdropFile != "" {
			it.BackdropURL = base + "/downloads/art/" + e.BackdropFile
		}
		if e.Folder {
			it.Disc = e.isDisc()
		}
		switch it.State {
		case "done":
			st.UsedBytes += it.Total
		case "downloading":
			st.Active++
		}
		st.Items = append(st.Items, it)
	}
	if free, ok := dlFreeSpace(dir); ok {
		st.FreeBytes = free
	}
	return st
}

func (d *downloads) state() DownloadsState {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.deps.readOnly {
		d.load()
	} else if time.Since(d.lastPrune) > 5*time.Second && d.pruneMissingLocked() {
		d.saveLocked()
		d.notifyLocked(true)
	}
	return d.stateLocked()
}

// start runs the queue (the main process only).
func (d *downloads) start() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.deps.readOnly {
		return
	}
	d.running = true
	d.pumpLocked()
}

// shutdown stops every transfer, keeping the partial files: they resume on
// the next start.
func (d *downloads) shutdown() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.running = false
	for id, r := range d.runs {
		r.cancel(errDlShutdown)
		if e := d.find(id); e != nil {
			e.State, e.Speed = "queued", 0
		}
	}
	d.saveLocked()
}

// pumpLocked starts queued downloads while there is room.
func (d *downloads) pumpLocked() {
	if !d.running || d.playPaused {
		return
	}
	limit := d.concurrency()
	for _, e := range d.items {
		if len(d.runs) >= limit {
			return
		}
		if e.State != "queued" || d.runs[e.ID] != nil {
			continue
		}
		ctx, cancel := context.WithCancelCause(context.Background())
		r := &dlRun{cancel: cancel, done: make(chan struct{})}
		d.runs[e.ID] = r
		e.State, e.Error, e.Speed = "downloading", "", 0
		d.notifyLocked(true)
		go d.run(ctx, e.ID, r)
	}
}

func (d *downloads) run(ctx context.Context, id string, r *dlRun) {
	err := d.download(ctx, id, r)
	d.mu.Lock()
	defer d.mu.Unlock()
	defer close(r.done)
	if d.runs[id] == r {
		delete(d.runs, id)
	}
	e := d.find(id)
	if e == nil {
		return
	}
	e.Speed = 0
	cause := context.Cause(ctx)
	switch {
	case err == nil:
		e.State, e.Error, e.DoneAt = "done", "", time.Now().UnixMilli()
		if e.Total <= 0 || e.Bytes > e.Total {
			e.Total = e.Bytes
		}
	case errors.Is(cause, errDlPaused):
		// Resumed again before this run wound down: it stays queued and
		// the pump below starts it afresh.
		if e.State != "queued" {
			e.State = "paused"
		}
	case errors.Is(cause, errDlPlayback), errors.Is(cause, errDlRequeue), errors.Is(cause, errDlShutdown):
		e.State = "queued"
	case errors.Is(cause, errDlCancelled):
	default:
		e.State, e.Error = "failed", dlErrorText(err)
	}
	if !errors.Is(cause, errDlShutdown) {
		d.saveLocked()
	}
	d.notifyLocked(true)
	d.pumpLocked()
}

// dlErrorText is an error as the downloads page shows it.
func dlErrorText(err error) string {
	if err == nil {
		return ""
	}
	return vfs.Humanize(err, 0).Message
}

// download fetches every file of a download, retrying network errors.
func (d *downloads) download(ctx context.Context, id string, r *dlRun) error {
	attempt := 0
	for {
		before := d.bytesOf(id)
		err := d.attempt(ctx, id, r)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var pe *dlPermanent
		if errors.As(err, &pe) {
			return err
		}
		// A retry that got somewhere starts the waits over.
		if d.bytesOf(id)-before >= 1<<20 {
			attempt = 0
		}
		if attempt >= len(dlBackoff) {
			return err
		}
		// Still downloading: the row says it is reconnecting until bytes flow.
		d.mu.Lock()
		if e := d.find(id); e != nil {
			e.Speed = 0
			e.Error = i18n.T("dl.retrying")
			r.speed = 0
		}
		d.notifyLocked(true)
		d.mu.Unlock()
		select {
		case <-time.After(dlBackoff[attempt]):
		case <-ctx.Done():
			return ctx.Err()
		}
		attempt++
	}
}

func (d *downloads) bytesOf(id string) int64 {
	d.mu.Lock()
	defer d.mu.Unlock()
	if e := d.find(id); e != nil {
		return e.Bytes
	}
	return 0
}

func (d *downloads) snapshot(id string) (dlEntry, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	e := d.find(id)
	if e == nil {
		return dlEntry{}, false
	}
	return e.clone(), true
}

func (d *downloads) attempt(ctx context.Context, id string, r *dlRun) error {
	e, ok := d.snapshot(id)
	if !ok {
		return errDlCancelled
	}
	srv, ok := d.deps.server(e.ServerID)
	if !ok {
		return permanent(errors.New(i18n.T("svc.err.serverNotFound")))
	}
	if !e.Listed {
		if err := d.list(ctx, id, srv, e); err != nil {
			return err
		}
		if e, ok = d.snapshot(id); !ok {
			return errDlCancelled
		}
	}
	if err := os.MkdirAll(e.Root, 0o755); err != nil {
		return permanent(dlUserErr("dl.err.write", err.Error()))
	}
	if err := checkSpace(e.Root, e.Total-e.Bytes); err != nil {
		return err
	}
	var doneBytes int64
	for _, s := range e.Sources {
		if s.Done {
			doneBytes += s.Size
		}
	}
	for i, src := range e.Sources {
		if src.Done {
			continue
		}
		dst := filepath.Join(e.Root, filepath.FromSlash(src.Rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return permanent(dlUserErr("dl.err.write", err.Error()))
		}
		partial := dst + dlPartSuffix
		var checked int64
		r.lastT = time.Time{}
		progress := func(cur, total int64) error {
			d.mu.Lock()
			ent := d.find(id)
			if ent == nil || i >= len(ent.Sources) {
				d.mu.Unlock()
				return errDlCancelled
			}
			if total > 0 && ent.Sources[i].Size != total {
				ent.Total += total - ent.Sources[i].Size
				ent.Sources[i].Size = total
			}
			ent.Bytes = doneBytes + cur
			if ent.Error != "" && ent.State == "downloading" {
				ent.Error = ""
			}
			now := time.Now()
			if r.lastT.IsZero() {
				r.lastT, r.lastB = now, ent.Bytes
			} else if dt := now.Sub(r.lastT).Seconds(); dt >= 0.25 {
				inst := float64(ent.Bytes-r.lastB) / dt
				if r.speed == 0 {
					r.speed = inst
				} else {
					r.speed = r.speed*0.7 + inst*0.3
				}
				r.lastT, r.lastB = now, ent.Bytes
			}
			ent.Speed = r.speed
			left := ent.Total - ent.Bytes
			if time.Since(d.lastSave) > 5*time.Second {
				d.saveLocked()
			}
			d.notifyLocked(false)
			d.mu.Unlock()
			if cur-checked >= 32<<20 {
				checked = cur
				return checkSpace(e.Root, left)
			}
			return nil
		}
		size, err := d.fetch(ctx, srv, e, src, partial, progress)
		if err == nil && src.Size > 0 && !isMediaServer(srv) && size != src.Size {
			err = dlUserErr("dl.err.incomplete")
		}
		if err != nil {
			var pe *dlPermanent
			if src.Optional && errors.As(err, &pe) {
				// A subtitle that can't be fetched doesn't hold the film up.
				_ = os.Remove(partial)
				_ = os.Remove(partial + dlTagSuffix)
				d.dropSource(id, i)
				continue
			}
			return err
		}
		final := dst
		if _, err := os.Stat(final); err == nil {
			final = uniquePath(dst, nil)
		}
		if err := os.Rename(partial, final); err != nil {
			return permanent(dlUserErr("dl.err.write", err.Error()))
		}
		_ = os.Remove(partial + dlTagSuffix)
		doneBytes += size
		d.mu.Lock()
		if ent := d.find(id); ent != nil && i < len(ent.Sources) {
			ent.Sources[i].Done = true
			ent.Sources[i].Size = size
			if final != dst {
				rel, _ := filepath.Rel(ent.Root, final)
				ent.Sources[i].Rel = filepath.ToSlash(rel)
				if !ent.Folder && i == 0 {
					ent.LocalPath = final
				}
			}
			if ent.Folder {
				ent.FilesDone++
			}
			ent.Bytes = doneBytes
			d.saveLocked()
			d.notifyLocked(true)
		}
		d.mu.Unlock()
	}
	return nil
}

// dropSource forgets file i of a download (a subtitle that failed).
func (d *downloads) dropSource(id string, i int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	ent := d.find(id)
	if ent == nil || i >= len(ent.Sources) {
		return
	}
	ent.Total -= ent.Sources[i].Size
	ent.Sources[i].Done = true
	ent.Sources[i].Size = 0
	ent.Sources[i].Rel = ""
	d.saveLocked()
}

// checkSpace fails a download when the disk can't take what is left of it.
func checkSpace(dir string, left int64) error {
	free, ok := dlFreeSpace(dir)
	if !ok || left < 0 {
		return nil
	}
	if free < left+dlReserve {
		return permanent(dlUserErr("dl.err.diskFull", humanBytes(left), humanBytes(free)))
	}
	return nil
}

// list finds the files of a download: a folder's every file, or a file
// with the external subtitles next to it.
func (d *downloads) list(ctx context.Context, id string, srv store.MountServer, e dlEntry) error {
	var sources []dlFile
	switch {
	case e.Folder:
		files, err := vfs.WalkRemote(ctx, srv, e.Addr)
		if err != nil {
			if vfs.IsNotFound(err) {
				return permanent(dlUserErr("dl.err.remoteMissing"))
			}
			return err
		}
		if len(files) == 0 {
			return permanent(dlUserErr("dl.err.emptyFolder"))
		}
		for _, f := range files {
			sources = append(sources, dlFile{Addr: f.Addr, Rel: sanitizeRel(f.Rel), Size: f.Size})
		}
	case isMediaServer(srv):
		sources = []dlFile{{Rel: filepath.Base(e.LocalPath), Size: e.Total}}
	default:
		size, err := vfs.StatRemote(srv, e.Path)
		if err != nil {
			if vfs.IsNotFound(err) {
				return permanent(dlUserErr("dl.err.remoteMissing"))
			}
			return err
		}
		local := filepath.Base(e.LocalPath)
		sources = []dlFile{{Addr: e.Path, Rel: local, Size: size}}
		dir, name := vfs.ParentAddress(e.Path)
		if entries, err := vfs.ListRemote(srv, dir); err == nil {
			sources = append(sources, dlSidecars(entries, name, local)...)
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	ent := d.find(id)
	if ent == nil {
		return errDlCancelled
	}
	ent.Sources, ent.Listed, ent.Bytes, ent.Total = sources, true, 0, 0
	for _, s := range sources {
		ent.Total += s.Size
	}
	if ent.Folder {
		ent.Files, ent.FilesDone = len(sources), 0
	}
	d.saveLocked()
	d.notifyLocked(true)
	return nil
}

// dlSubtitleExts are external subtitles downloaded with their video.
var dlSubtitleExts = map[string]bool{".ass": true, ".ssa": true, ".srt": true, ".sup": true, ".vtt": true, ".idx": true, ".sub": true}

// dlSidecars picks the subtitles of video (its name in the listing) and
// names them after the video's local name.
func dlSidecars(entries []vfs.RemoteFile, video, local string) []dlFile {
	base := strings.TrimSuffix(video, filepath.Ext(video))
	localBase := strings.TrimSuffix(local, filepath.Ext(local))
	if base == "" {
		return nil
	}
	var out []dlFile
	for _, e := range entries {
		if e.Dir || len(e.Rel) <= len(base) || !strings.EqualFold(e.Rel[:len(base)], base) {
			continue
		}
		suffix := e.Rel[len(base):]
		if !strings.HasPrefix(suffix, ".") || !dlSubtitleExts[strings.ToLower(filepath.Ext(suffix))] {
			continue
		}
		out = append(out, dlFile{Addr: e.Addr, Rel: sanitizeName(localBase + suffix), Size: e.Size, Optional: true})
	}
	return out
}

// fetch downloads one file into partial, resuming what is there; it
// returns the file's size.
func (d *downloads) fetch(ctx context.Context, srv store.MountServer, e dlEntry, src dlFile, partial string, progress func(cur, total int64) error) (int64, error) {
	switch srv.Protocol {
	case "SMB":
		return d.fetchSMB(ctx, srv, src, partial, progress)
	case "NFS", "SFTP", "FTP":
		return d.fetchRemote(ctx, srv, src, partial, progress)
	case "WebDAV":
		if !sameHost(srv, src.Addr) {
			return 0, permanent(dlUserErr("dl.err.unsupported"))
		}
		auth := func(r *http.Request) {
			if srv.Username != "" && vfs.OnHTTPServer(srv, r.URL.String()) {
				r.SetBasicAuth(srv.Username, srv.Password)
			}
		}
		return d.fetchHTTP(ctx, vfs.StreamClient(srv), src.Addr, auth, partial, src.Size, nil, progress)
	case "Jellyfin", "Emby":
		tok, err := dlMediaToken(srv)
		if err != nil {
			return 0, err
		}
		target := fmt.Sprintf("%s/Items/%s/Download?api_key=%s", vfs.MediaServerBase(srv), url.PathEscape(e.RemoteID), url.QueryEscape(tok))
		reauth := func() (bool, error) {
			if !dlTokenRefreshes.allow(srv.ID) {
				return false, nil
			}
			return true, dlRefreshToken(srv)
		}
		return d.fetchHTTP(ctx, vfs.StreamClient(srv), target, func(*http.Request) {}, partial, src.Size, reauth, progress)
	case "Plex":
		// The item's file, looked up afresh (its part can change when the
		// server re-scans), signed with the server's token.
		target, err := vfs.PlexDownloadURL(srv, e.RemoteID)
		if err != nil {
			if vfs.IsNotFound(err) {
				return 0, permanent(dlUserErr("dl.err.remoteMissing"))
			}
			return 0, err
		}
		return d.fetchHTTP(ctx, vfs.StreamClient(srv), target, func(*http.Request) {}, partial, src.Size, func() (bool, error) { return false, nil }, progress)
	}
	return 0, permanent(dlUserErr("dl.err.unsupported"))
}

func sameHost(srv store.MountServer, addr string) bool {
	u, err := url.Parse(addr)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && strings.EqualFold(u.Hostname(), vfs.EndpointOf(srv).Host)
}

func partialSize(p string) int64 {
	if fi, err := os.Stat(p); err == nil {
		return fi.Size()
	}
	return 0
}

// A partial file's sidecar records which version of the remote file it
// holds (SMB: size and time; HTTP: the ETag or Last-Modified), so a resume
// after the file was replaced starts over instead of mixing the two.
const dlTagSuffix = ".tag"

func readPartialTag(partial string) string {
	b, err := os.ReadFile(partial + dlTagSuffix)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

func writePartialTag(partial, tag string) {
	if tag == "" {
		_ = os.Remove(partial + dlTagSuffix)
		return
	}
	_ = os.WriteFile(partial+dlTagSuffix, []byte(tag), 0o644)
}

// httpTag is a response's validator for If-Range: a strong ETag, else
// Last-Modified.
func httpTag(h http.Header) string {
	if et := h.Get("ETag"); et != "" && !strings.HasPrefix(et, "W/") {
		return et
	}
	return h.Get("Last-Modified")
}

func openPartial(p string, appendTo bool) (*os.File, error) {
	flags := os.O_CREATE | os.O_WRONLY
	if appendTo {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(p, flags, 0o644)
	if err != nil {
		return nil, permanent(dlUserErr("dl.err.write", err.Error()))
	}
	return f, nil
}

func writeErr(err error) error {
	var en syscall.Errno
	if errors.As(err, &en) && (en == 112 || en == 39 || en == syscall.ENOSPC) {
		return permanent(dlUserErr("dl.err.diskFullNow"))
	}
	return permanent(dlUserErr("dl.err.write", err.Error()))
}

// fetchSMB reads the file straight from the share (not through the
// player's block cache, so a download doesn't evict what plays).
func (d *downloads) fetchSMB(ctx context.Context, srv store.MountServer, src dlFile, partial string, progress func(cur, total int64) error) (int64, error) {
	sharePath, ok := vfs.SMBSharePath(src.Addr)
	if !ok {
		return 0, permanent(dlUserErr("dl.err.unsupported"))
	}
	h, err := vfs.AcquireSMBHandle(srv, sharePath)
	if err != nil {
		if vfs.IsNotFound(err) {
			return 0, permanent(dlUserErr("dl.err.remoteMissing"))
		}
		return 0, vfs.Humanize(err, vfs.EndpointOf(srv).Port)
	}
	defer h.Release()
	return d.fetchHandle(ctx, h, "smb", partial, progress)
}

// fetchRemote reads a file of an NFS, SFTP or FTP server through its
// gateway handle, uncached, as fetchSMB does.
func (d *downloads) fetchRemote(ctx context.Context, srv store.MountServer, src dlFile, partial string, progress func(cur, total int64) error) (int64, error) {
	cp, ok := vfs.RemoteConnPath(srv, src.Addr)
	if !ok {
		return 0, permanent(dlUserErr("dl.err.unsupported"))
	}
	h, err := vfs.AcquireRFSHandle(srv, cp)
	if err != nil {
		if vfs.IsNotFound(err) {
			return 0, permanent(dlUserErr("dl.err.remoteMissing"))
		}
		return 0, vfs.Humanize(err, vfs.EndpointOf(srv).Port)
	}
	defer h.Release()
	return d.fetchHandle(ctx, h, strings.ToLower(srv.Protocol), partial, progress)
}

// dlHandle is a gateway file read by a download.
type dlHandle interface {
	io.ReaderAt
	Size() int64
	ModTime() time.Time
}

// fetchHandle copies h into partial, resuming what is there; the partial
// file's tag is "<kind>:<size>:<mtime>".
func (d *downloads) fetchHandle(ctx context.Context, h dlHandle, kind, partial string, progress func(cur, total int64) error) (int64, error) {
	size := h.Size()
	off := partialSize(partial)
	tag := fmt.Sprintf("%s:%d:%d", kind, size, h.ModTime().UnixNano())
	// A partial of another version of the file starts over (one left by a
	// version without the sidecar is trusted).
	if old := readPartialTag(partial); off > size || old != "" && old != tag {
		off = 0
	}
	f, err := openPartial(partial, off > 0)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	writePartialTag(partial, tag)
	if err := progress(off, size); err != nil {
		return off, err
	}
	buf := make([]byte, 1<<20)
	for off < size {
		if err := ctx.Err(); err != nil {
			return off, err
		}
		want := int64(len(buf))
		if size-off < want {
			want = size - off
		}
		n, rerr := h.ReadAt(buf[:want], off)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return off, writeErr(werr)
			}
			off += int64(n)
			if err := d.limiter.wait(ctx, n); err != nil {
				return off, err
			}
			if err := progress(off, size); err != nil {
				return off, err
			}
		}
		if rerr != nil && !(rerr == io.EOF && off >= size) {
			if vfs.IsNotFound(rerr) {
				return off, permanent(dlUserErr("dl.err.remoteMissing"))
			}
			return off, rerr
		}
	}
	return off, nil
}

var (
	contentRangeRe = regexp.MustCompile(`^bytes (\d+)-\d+/(\d+|\*)$`)
	unsatisfiedRe  = regexp.MustCompile(`^bytes \*/(\d+)$`)
)

// fetchHTTP downloads target into partial, asking for the rest of a
// partial file with Range; a server that ignores it starts over.
func (d *downloads) fetchHTTP(ctx context.Context, hc *http.Client, target string, auth func(*http.Request), partial string, expect int64, reauth func() (bool, error), progress func(cur, total int64) error) (int64, error) {
	// reauth is set for Jellyfin/Emby: after a 401 it signs in again, once
	// a minute per server (true: try again).
	mediaServer := reauth != nil
	off := partialSize(partial)
	if expect > 0 && off > expect {
		off = 0
		_ = os.Truncate(partial, 0)
	}
	if expect > 0 && off == expect {
		return off, nil
	}
	actx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(actx, http.MethodGet, target, nil)
	if err != nil {
		return 0, permanent(dlUserErr("dl.err.unsupported"))
	}
	auth(req)
	if off > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(off, 10)+"-")
		// Only the rest of the same version: a changed file comes whole (200).
		if tag := readPartialTag(partial); tag != "" {
			req.Header.Set("If-Range", tag)
		}
	}
	resp, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return off, ctx.Err()
		}
		return off, err
	}
	defer resp.Body.Close()
	total := expect
	appendTo := false
	switch code := resp.StatusCode; {
	case code == http.StatusPartialContent:
		if m := contentRangeRe.FindStringSubmatch(resp.Header.Get("Content-Range")); m != nil {
			if start, _ := strconv.ParseInt(m[1], 10, 64); start != off {
				_ = os.Truncate(partial, 0)
				return 0, errors.New("unexpected range")
			}
			if n, err := strconv.ParseInt(m[2], 10, 64); err == nil && n > 0 {
				total = n
			}
		} else if resp.ContentLength > 0 {
			total = off + resp.ContentLength
		}
		appendTo = off > 0
	case code == http.StatusOK:
		off = 0
		if resp.ContentLength > 0 {
			total = resp.ContentLength
		}
	case code == http.StatusRequestedRangeNotSatisfiable:
		// The partial file may hold all of it already.
		if m := unsatisfiedRe.FindStringSubmatch(resp.Header.Get("Content-Range")); m != nil {
			if n, err := strconv.ParseInt(m[1], 10, 64); err == nil && n == off {
				return off, progress(off, n)
			}
		} else if expect > 0 && off >= expect {
			return off, nil
		}
		_ = os.Truncate(partial, 0)
		return 0, errors.New("range not satisfiable")
	case code == 401 && mediaServer:
		// An expired login: sign in again, the next attempt uses the new token.
		retry, err := reauth()
		if err != nil {
			return off, permanent(vfs.Humanize(err, 0))
		}
		if retry {
			return off, vfs.HTTPStatusError(code, "Jellyfin")
		}
		return off, permanent(dlUserErr("dl.err.mbForbidden"))
	case (code == 401 || code == 403) && mediaServer:
		return off, permanent(dlUserErr("dl.err.mbForbidden"))
	case code == 404 || code == 410:
		return off, permanent(dlUserErr("dl.err.remoteMissing"))
	case code >= 500 || code == 408 || code == 429:
		return off, vfs.HTTPStatusError(code, "WebDAV")
	default:
		return off, permanent(vfs.HTTPStatusError(code, "WebDAV"))
	}
	f, err := openPartial(partial, appendTo)
	if err != nil {
		return off, err
	}
	defer f.Close()
	if t := httpTag(resp.Header); t != "" || !appendTo {
		writePartialTag(partial, t)
	}
	if err := progress(off, total); err != nil {
		return off, err
	}
	idle := time.AfterFunc(dlIdleTimeout, cancel)
	defer idle.Stop()
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		idle.Reset(dlIdleTimeout)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				return off, writeErr(werr)
			}
			off += int64(n)
			if err := d.limiter.wait(ctx, n); err != nil {
				return off, err
			}
			if err := progress(off, total); err != nil {
				return off, err
			}
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			if ctx.Err() != nil {
				return off, ctx.Err()
			}
			return off, rerr
		}
	}
	if total > 0 && off < total {
		return off, io.ErrUnexpectedEOF
	}
	return off, nil
}

// rateLimiter is a token bucket shared by every transfer (rate in bytes
// per second, 0 = no limit).
type rateLimiter struct {
	mu     sync.Mutex
	rate   float64
	tokens float64
	last   time.Time
}

func (l *rateLimiter) setRate(r float64) {
	l.mu.Lock()
	l.rate, l.tokens, l.last = r, 0, time.Now()
	l.mu.Unlock()
}

// wait takes n bytes from the bucket, sleeping while it is empty.
func (l *rateLimiter) wait(ctx context.Context, n int) error {
	l.mu.Lock()
	if l.rate <= 0 {
		l.mu.Unlock()
		return nil
	}
	now := time.Now()
	l.tokens = min(l.rate/4, l.tokens+now.Sub(l.last).Seconds()*l.rate)
	l.last = now
	l.tokens -= float64(n)
	var delay time.Duration
	if l.tokens < 0 {
		delay = time.Duration(-l.tokens / l.rate * float64(time.Second))
	}
	l.mu.Unlock()
	if delay <= 0 {
		return nil
	}
	t := time.NewTimer(delay)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

/* ---------- names and places ---------- */

func dlID(serverID, p string) string {
	sum := sha1.Sum([]byte(serverID + "\n" + p))
	return "dl-" + hex.EncodeToString(sum[:])[:16]
}

var winReserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9¹²³]|lpt[0-9¹²³])$`)

// sanitizeName makes s a valid Windows file name: no reserved characters,
// no trailing dots or spaces, not a device name, not too long.
func sanitizeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r < 32:
		case r == ':':
			b.WriteString(" -")
		case r == '"':
			b.WriteRune('\'')
		case r == '/' || r == '\\':
			b.WriteRune('-')
		case strings.ContainsRune(`<>|?*`, r):
			b.WriteRune('_')
		default:
			b.WriteRune(r)
		}
	}
	out := strings.Join(strings.Fields(b.String()), " ")
	out = strings.TrimRight(out, ". ")
	if rs := []rune(out); len(rs) > 150 {
		ext := filepath.Ext(out)
		if len([]rune(ext)) > 12 {
			ext = ""
		}
		out = strings.TrimRight(string(rs[:150-len([]rune(ext))]), ". ") + ext
	}
	stem := out
	if i := strings.IndexByte(out, '.'); i >= 0 {
		stem = out[:i]
	}
	if winReserved.MatchString(strings.TrimSpace(stem)) {
		out = stem + "_" + out[len(stem):]
	}
	if out == "" {
		out = "_"
	}
	return out
}

// sanitizeRel fits every name of a "/"-separated path for Windows.
func sanitizeRel(rel string) string {
	parts := strings.Split(rel, "/")
	out := parts[:0]
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			continue
		}
		out = append(out, sanitizeName(p))
	}
	return strings.Join(out, "/")
}

// uniquePath is p, or p with " (2)", " (3)"… before its extension, the
// first that no file (or partial file) uses and taken doesn't claim.
func uniquePath(p string, taken func(string) bool) string {
	free := func(c string) bool {
		if taken != nil && taken(c) {
			return false
		}
		if _, err := os.Stat(c); err == nil {
			return false
		}
		if _, err := os.Stat(c + dlPartSuffix); err == nil {
			return false
		}
		return true
	}
	if free(p) {
		return p
	}
	dir, name := filepath.Split(p)
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 2; i < 10000; i++ {
		c := filepath.Join(dir, fmt.Sprintf("%s (%d)%s", stem, i, ext))
		if free(c) {
			return c
		}
	}
	return p
}

var seasonRe = regexp.MustCompile(`(?i)S(\d{1,3})`)

// remoteFileName is the original file name of a request.
func remoteFileName(srv store.MountServer, req DownloadRequest) string {
	if isMediaServer(srv) {
		p := strings.ReplaceAll(req.Path, "\\", "/")
		name := p[strings.LastIndexByte(p, '/')+1:]
		if name == "" || strings.Contains(req.Path, "://") {
			name = req.Title + ".mkv"
		}
		return name
	}
	_, name := vfs.ParentAddress(req.Path)
	return name
}

// dlLayout places a new download below dir: movies in "<Title> (<Year>)",
// episodes in "<Series>\Season NN", folders under their own name. taken
// says a path is claimed by another download.
func dlLayout(dir string, srv store.MountServer, req DownloadRequest, taken func(string) bool) (root, local string) {
	if req.Folder {
		addr := strings.TrimRight(req.Path, "/")
		_, name := vfs.ParentAddress(addr)
		if name == "" || strings.Contains(name, "://") {
			name = req.Title
		}
		local = uniquePath(filepath.Join(dir, sanitizeName(name)), taken)
		return local, local
	}
	if req.Kind == "series" && req.EpisodeLabel != "" {
		series := req.OriginalTitle
		if series == "" {
			series = req.Title
		}
		root = filepath.Join(dir, sanitizeName(series))
		if m := seasonRe.FindStringSubmatch(req.EpisodeLabel); m != nil {
			n, _ := strconv.Atoi(m[1])
			root = filepath.Join(root, fmt.Sprintf("Season %02d", n))
		}
	} else {
		name := req.Title
		if name == "" {
			name = strings.TrimSuffix(remoteFileName(srv, req), filepath.Ext(remoteFileName(srv, req)))
		}
		// A title that already carries its year ("Big Film (2023)") keeps it once.
		if y := fmt.Sprintf("(%d)", req.Year); req.Year > 0 && !strings.Contains(name, y) {
			name = name + " " + y
		}
		root = filepath.Join(dir, sanitizeName(name))
	}
	local = uniquePath(filepath.Join(root, sanitizeName(remoteFileName(srv, req))), taken)
	return root, local
}

// existingDir is dir or its nearest parent that exists.
func existingDir(dir string) string {
	for p := filepath.Clean(dir); ; {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			return p
		}
		parent := filepath.Dir(p)
		if parent == p {
			return p
		}
		p = parent
	}
}

func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	v, i := float64(n)/unit, 0
	for v >= unit && i < 4 {
		v /= unit
		i++
	}
	return fmt.Sprintf("%.1f %cB", v, "KMGTP"[i])
}

/* ---------- requests ---------- */

// validate checks that a request names a downloadable source.
func (d *downloads) validate(req DownloadRequest) (store.MountServer, error) {
	srv, ok := d.deps.server(req.ServerID)
	if !ok || strings.TrimSpace(req.Path) == "" && req.RemoteID == "" {
		return srv, errors.New(i18n.T("dl.err.unsupported"))
	}
	switch srv.Protocol {
	case "SMB":
		if req.Folder {
			if _, err := vfs.FolderAddress(srv, req.Path); err == nil {
				return srv, nil
			}
		} else if _, ok := vfs.SMBSharePath(req.Path); ok {
			return srv, nil
		}
	case "WebDAV":
		if req.Folder {
			if a, err := vfs.FolderAddress(srv, req.Path); err == nil && sameHost(srv, a) {
				return srv, nil
			}
		} else if sameHost(srv, req.Path) {
			return srv, nil
		}
	case "NFS", "SFTP", "FTP":
		if req.Folder {
			if _, err := vfs.FolderAddress(srv, req.Path); err == nil {
				return srv, nil
			}
		} else if _, ok := vfs.RemoteConnPath(srv, req.Path); ok {
			return srv, nil
		}
	case "Jellyfin", "Emby", "Plex":
		if !req.Folder && req.RemoteID != "" {
			return srv, nil
		}
	}
	return srv, errors.New(i18n.T("dl.err.unsupported"))
}

func (d *downloads) estimate(reqs []DownloadRequest) (DownloadEstimate, error) {
	dir := d.dir()
	est := DownloadEstimate{Dir: dir}
	for _, req := range reqs {
		srv, err := d.validate(req)
		if err != nil {
			return est, err
		}
		d.mu.Lock()
		if d.deps.readOnly {
			d.load()
		}
		have := d.find(dlID(req.ServerID, req.Path)) != nil
		d.mu.Unlock()
		if have {
			est.Already++
			continue
		}
		est.Count++
		size := req.SizeBytes
		switch {
		case req.Folder:
			addr, _ := vfs.FolderAddress(srv, req.Path)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			files, err := vfs.WalkRemote(ctx, srv, addr)
			cancel()
			if err != nil {
				return est, err
			}
			size = 0
			for _, f := range files {
				size += f.Size
			}
		case size <= 0 && !isMediaServer(srv):
			if n, err := vfs.StatRemote(srv, req.Path); err == nil {
				size = n
			}
		}
		if size > 0 {
			est.TotalBytes += size
		} else {
			est.Unknown++
		}
	}
	if free, ok := dlFreeSpace(dir); ok {
		est.FreeBytes = free
	}
	return est, nil
}

// add queues new downloads (already known ones are skipped; failed or
// paused ones go back into the queue).
func (d *downloads) add(reqs []DownloadRequest) (DownloadsState, error) {
	if d.deps.readOnly {
		return d.state(), errors.New(i18n.T("dl.err.mainOnly"))
	}
	srvs := make([]store.MountServer, len(reqs))
	for i, req := range reqs {
		srv, err := d.validate(req)
		if err != nil {
			return d.state(), err
		}
		srvs[i] = srv
	}
	dir := d.dir()
	d.mu.Lock()
	var need int64
	var fresh []int
	seen := map[string]bool{}
	for i, req := range reqs {
		id := dlID(req.ServerID, req.Path)
		if d.find(id) != nil || seen[id] {
			continue
		}
		seen[id] = true
		fresh = append(fresh, i)
		need += max(req.SizeBytes, 0)
	}
	for _, e := range d.items {
		if e.State == "queued" || e.State == "downloading" {
			need += max(e.Total-e.Bytes, 0)
		}
	}
	if free, ok := dlFreeSpace(dir); ok && len(fresh) > 0 && need+dlReserve > free {
		d.mu.Unlock()
		return d.state(), errors.New(i18n.T("dl.err.noSpace", humanBytes(need+dlReserve), humanBytes(free)))
	}
	taken := func(p string) bool {
		for _, e := range d.items {
			if strings.EqualFold(e.LocalPath, p) || strings.EqualFold(e.Root, p) && e.Folder {
				return true
			}
		}
		return false
	}
	for _, req := range reqs {
		if e := d.find(dlID(req.ServerID, req.Path)); e != nil && (e.State == "failed" || e.State == "paused") {
			e.State, e.Error = "queued", ""
		}
	}
	now := time.Now().UnixMilli()
	var art []dlEntry
	for _, i := range fresh {
		req, srv := reqs[i], srvs[i]
		root, local := dlLayout(dir, srv, req, taken)
		e := &dlEntry{
			DownloadItem: DownloadItem{
				ID: dlID(req.ServerID, req.Path), ServerID: req.ServerID, Path: req.Path, RemoteID: req.RemoteID, MediaID: req.MediaID,
				Title: req.Title, OriginalTitle: req.OriginalTitle, Year: req.Year, Kind: req.Kind, EpisodeLabel: req.EpisodeLabel,
				PosterURL: req.PosterURL, BackdropURL: req.BackdropURL, DurationSec: req.DurationSec, Folder: req.Folder,
				LocalPath: local, State: "queued", Total: max(req.SizeBytes, 0), AddedAt: now,
			},
			StreamURL: req.StreamURL,
			Base:      dir,
			Root:      root,
		}
		if req.Kind == "series" && req.EpisodeLabel != "" {
			e.SeriesName = req.OriginalTitle
		}
		if req.Folder {
			e.Addr, _ = vfs.FolderAddress(srv, req.Path)
		}
		d.items = append(d.items, e)
		art = append(art, e.clone())
	}
	d.saveLocked()
	d.notifyLocked(true)
	d.pumpLocked()
	st := d.stateLocked()
	d.mu.Unlock()
	for _, e := range art {
		go d.saveArt(e.ID, "poster", e.PosterURL)
		go d.saveArt(e.ID, "backdrop", e.BackdropURL)
	}
	return st, nil
}

var artClient = &http.Client{Timeout: 30 * time.Second}

// saveArt keeps a copy of a download's poster or backdrop (gateway image
// URLs need the server online), served from the gateway's /downloads/art/.
func (d *downloads) saveArt(id, kind, src string) {
	if !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://") {
		return
	}
	resp, err := artClient.Get(src)
	if err != nil {
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return
	}
	ext := ".jpg"
	switch ct := resp.Header.Get("Content-Type"); {
	case strings.Contains(ct, "png"):
		ext = ".png"
	case strings.Contains(ct, "webp"):
		ext = ".webp"
	case strings.Contains(ct, "gif"):
		ext = ".gif"
	case ct != "" && !strings.HasPrefix(ct, "image/"):
		return
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 20<<20))
	if err != nil || len(data) == 0 {
		return
	}
	name := id + "-" + kind + ext
	if os.MkdirAll(d.artDir(), 0o755) != nil || os.WriteFile(filepath.Join(d.artDir(), name), data, 0o644) != nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	e := d.find(id)
	if e == nil {
		_ = os.Remove(filepath.Join(d.artDir(), name))
		return
	}
	if kind == "poster" {
		e.PosterFile = name
	} else {
		e.BackdropFile = name
	}
	d.saveLocked()
	d.notifyLocked(true)
}

var artFileName = regexp.MustCompile(`^dl-[0-9a-f]{16}-(poster|backdrop)\.(jpg|png|webp|gif)$`)

func (d *downloads) serveArt(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/downloads/art/")
	if !artFileName.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	http.ServeFile(w, r, filepath.Join(d.artDir(), name))
}

/* ---------- actions ---------- */

func (d *downloads) pause(id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.deps.readOnly {
		return errors.New(i18n.T("dl.err.mainOnly"))
	}
	e := d.find(id)
	if e == nil {
		return errors.New(i18n.T("dl.err.notFound"))
	}
	d.pauseLocked(e)
	d.saveLocked()
	d.notifyLocked(true)
	return nil
}

func (d *downloads) pauseLocked(e *dlEntry) {
	if e.State != "queued" && e.State != "downloading" {
		return
	}
	e.State, e.Speed = "paused", 0
	if r := d.runs[e.ID]; r != nil {
		r.cancel(errDlPaused)
	}
}

func (d *downloads) resume(id string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.deps.readOnly {
		return errors.New(i18n.T("dl.err.mainOnly"))
	}
	e := d.find(id)
	if e == nil {
		return errors.New(i18n.T("dl.err.notFound"))
	}
	if e.State == "paused" || e.State == "failed" {
		e.State, e.Error = "queued", ""
	}
	d.saveLocked()
	d.notifyLocked(true)
	d.pumpLocked()
	return nil
}

func (d *downloads) pauseAll() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.deps.readOnly {
		return errors.New(i18n.T("dl.err.mainOnly"))
	}
	for _, e := range d.items {
		d.pauseLocked(e)
	}
	d.saveLocked()
	d.notifyLocked(true)
	return nil
}

func (d *downloads) resumeAll() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.deps.readOnly {
		return errors.New(i18n.T("dl.err.mainOnly"))
	}
	for _, e := range d.items {
		if e.State == "paused" || e.State == "failed" {
			e.State, e.Error = "queued", ""
		}
	}
	d.saveLocked()
	d.notifyLocked(true)
	d.pumpLocked()
	return nil
}

// remove stops a download, drops it from the index and deletes its files
// (cancel and delete alike: a dropped download leaves nothing behind).
func (d *downloads) remove(id string) error {
	d.mu.Lock()
	if d.deps.readOnly {
		d.mu.Unlock()
		return errors.New(i18n.T("dl.err.mainOnly"))
	}
	// A finished download whose files can't go (the player holds one) stays
	// listed rather than leaving files nobody tracks.
	if e := d.find(id); e != nil && e.State == "done" && d.runs[id] == nil {
		c := e.clone()
		d.mu.Unlock()
		if err := deleteEntryFiles(c); err != nil {
			return errors.New(i18n.T("dl.err.deleteFailed", err.Error()))
		}
		d.mu.Lock()
	}
	var e *dlEntry
	out := d.items[:0]
	for _, x := range d.items {
		if x.ID == id {
			e = x
			continue
		}
		out = append(out, x)
	}
	d.items = out
	if e == nil {
		d.mu.Unlock()
		return errors.New(i18n.T("dl.err.notFound"))
	}
	delete(d.watched, id)
	r := d.runs[id]
	if r != nil {
		r.cancel(errDlCancelled)
	}
	d.saveLocked()
	d.notifyLocked(true)
	d.mu.Unlock()
	if r != nil {
		select {
		case <-r.done:
		case <-time.After(20 * time.Second):
		}
	}
	err := deleteEntryFiles(e.clone())
	for _, f := range []string{e.PosterFile, e.BackdropFile} {
		if f != "" {
			_ = os.Remove(filepath.Join(d.artDir(), f))
		}
	}
	d.mu.Lock()
	d.notifyLocked(true)
	d.pumpLocked()
	d.mu.Unlock()
	return err
}

// deleteEntryFiles deletes a download's files and partial files, then the
// folders they leave empty, up to (not including) the download folder.
func deleteEntryFiles(e dlEntry) error {
	// A file not fetched yet has only its partial file to delete: whatever
	// sits at its final name (a subtitle the user already had) isn't ours.
	type owned struct {
		path string
		done bool
	}
	var paths []owned
	if e.Listed {
		for _, s := range e.Sources {
			if s.Rel != "" {
				paths = append(paths, owned{filepath.Join(e.Root, filepath.FromSlash(s.Rel)), s.Done})
			}
		}
	} else if !e.Folder {
		paths = append(paths, owned{e.LocalPath, e.State == "done"})
	}
	if !e.Folder && e.LocalPath != "" && (len(paths) == 0 || paths[0].path != e.LocalPath) {
		paths = append(paths, owned{e.LocalPath, e.State == "done"})
	}
	var firstErr error
	dirs := map[string]bool{}
	for _, o := range paths {
		p := o.path
		files := []string{p + dlPartSuffix, p + dlPartSuffix + dlTagSuffix}
		if o.done {
			files = append(files, p)
		}
		for _, f := range files {
			if err := os.Remove(f); err != nil && !errors.Is(err, os.ErrNotExist) && firstErr == nil {
				firstErr = err
			}
		}
		for dir := filepath.Dir(p); insideDir(dir, e.Base) && !dirs[dir]; dir = filepath.Dir(dir) {
			dirs[dir] = true
		}
	}
	if e.Folder && insideDir(e.Root, e.Base) {
		dirs[e.Root] = true
	}
	list := make([]string, 0, len(dirs))
	for dir := range dirs {
		list = append(list, dir)
	}
	// Deepest first; os.Remove leaves a folder that still holds anything.
	for i := range list {
		for j := i + 1; j < len(list); j++ {
			if len(list[j]) > len(list[i]) {
				list[i], list[j] = list[j], list[i]
			}
		}
	}
	for _, dir := range list {
		_ = os.Remove(dir)
	}
	return firstErr
}

// insideDir: p is below base (not base itself).
func insideDir(p, base string) bool {
	if base == "" {
		return false
	}
	rel, err := filepath.Rel(base, p)
	return err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

func (d *downloads) entryCopy(id string) (dlEntry, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.deps.readOnly {
		d.load()
	}
	e := d.find(id)
	if e == nil {
		return dlEntry{}, errors.New(i18n.T("dl.err.notFound"))
	}
	return e.clone(), nil
}

/* ---------- playback ---------- */

// prefsChanged follows the download settings: the speed limit, how many
// run at once, and whether playback pauses them.
func (d *downloads) prefsChanged() {
	d.limiter.setRate(d.limitRate())
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.running {
		return
	}
	d.setPlayPausedLocked(d.obsPath != "" && d.obsRemote && !d.deps.settings().DownloadKeepWhilePlaying)
	// Fewer at once: the newest running ones wait in the queue again.
	if extra := len(d.runs) - d.concurrency(); extra > 0 {
		for i := len(d.items) - 1; i >= 0 && extra > 0; i-- {
			if r := d.runs[d.items[i].ID]; r != nil {
				r.cancel(errDlRequeue)
				extra--
			}
		}
	}
	d.pumpLocked()
	d.notifyLocked(true)
}

func (d *downloads) setPlayPausedLocked(on bool) {
	if on == d.playPaused {
		return
	}
	d.playPaused = on
	if on {
		for _, r := range d.runs {
			r.cancel(errDlPlayback)
		}
	} else {
		d.pumpLocked()
	}
	d.notifyLocked(true)
}

// observe follows mpv: a remote source playing pauses the downloads (unless
// the setting keeps them going), and a downloaded copy watched to the end
// is deleted once the player leaves it (when that setting is on).
func (d *downloads) observe(s mpv.LiveSnapshot, current func() (remote bool, id string)) {
	d.mu.Lock()
	running, fresh := d.running, s.Running && s.Path != "" && s.Path != d.obsPath
	d.mu.Unlock()
	if !running {
		return
	}
	// What plays is looked up outside the lock (it reads the index).
	var remote bool
	var playID string
	if fresh {
		remote, playID = current()
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	set := d.deps.settings()
	if !s.Running || s.Path == "" {
		if d.obsPath != "" {
			d.obsPath, d.obsRemote, d.obsID = "", false, ""
		}
		d.flushWatchedLocked("")
		d.setPlayPausedLocked(false)
		return
	}
	if fresh && s.Path != d.obsPath {
		d.obsPath, d.obsRemote, d.obsID, d.obsPos, d.obsWatched = s.Path, remote, playID, s.TimePos, 0
		d.flushWatchedLocked(playID)
	}
	d.setPlayPausedLocked(d.obsRemote && !set.DownloadKeepWhilePlaying)
	if d.obsID == "" || !set.DownloadDeleteWatched || s.Loading || s.Duration <= 0 {
		return
	}
	if dt := s.TimePos - d.obsPos; s.Playing && dt > 0 && dt < 5 {
		d.obsWatched += dt
	}
	d.obsPos = s.TimePos
	if s.TimePos >= s.Duration*ticketFinishShare && d.obsWatched >= minFloat(ticketMinWatched, s.Duration*ticketMinShare) {
		d.watched[d.obsID] = true
	}
}

// flushWatchedLocked deletes the watched downloads other than keep.
func (d *downloads) flushWatchedLocked(keep string) {
	if len(d.watched) == 0 {
		return
	}
	on := d.deps.settings().DownloadDeleteWatched
	for id := range d.watched {
		if id == keep {
			continue
		}
		delete(d.watched, id)
		if on {
			go d.removeWatched(id)
		}
	}
}

// removeWatched deletes a finished download; the player may still hold the
// file for a moment, so it tries a few times.
func (d *downloads) removeWatched(id string) {
	for i := 0; i < 5; i++ {
		e, err := d.entryCopy(id)
		if err != nil || e.State != "done" || d.remove(id) == nil {
			return
		}
		time.Sleep(time.Second)
	}
}

// matchLocalCopy finds the finished download of what req plays: the same
// server and address (or a file inside a downloaded folder), or the same
// media-server item. It returns the local path and the download's ID.
func matchLocalCopy(items []dlEntry, req mpv.PlayRequest, exists func(string) bool) (string, string, bool) {
	if req.Live || req.ServerID == "" || req.ServerID == "local" {
		return "", "", false
	}
	cands := []string{}
	for _, p := range []string{req.DisplayPath, req.Path} {
		if p != "" {
			cands = append(cands, strings.TrimRight(p, "/"))
		}
	}
	same := func(a, b string) bool {
		a, b = strings.TrimRight(a, "/"), strings.TrimRight(b, "/")
		return a == b || strings.HasPrefix(strings.ToLower(a), "smb://") && strings.EqualFold(a, b)
	}
	for _, e := range items {
		if e.State != "done" || e.ServerID != req.ServerID || e.LocalPath == "" {
			continue
		}
		for _, c := range cands {
			if same(e.Path, c) || e.Folder && e.Addr != "" && same(e.Addr, c) {
				if exists(e.LocalPath) {
					return e.LocalPath, e.ID, true
				}
			}
		}
		if e.RemoteID != "" && e.RemoteID == req.ReportItemID && exists(e.LocalPath) {
			return e.LocalPath, e.ID, true
		}
		if !e.Folder {
			continue
		}
		for _, base := range []string{e.Addr, e.Path} {
			base = strings.TrimRight(base, "/")
			if base == "" {
				continue
			}
			for _, c := range cands {
				if len(c) <= len(base)+1 || c[len(base)] != '/' || !same(c[:len(base)], base) {
					continue
				}
				rest := c[len(base)+1:]
				if strings.HasPrefix(base, "http://") || strings.HasPrefix(base, "https://") {
					parts := strings.Split(rest, "/")
					for i, p := range parts {
						if dec, err := url.PathUnescape(p); err == nil {
							parts[i] = dec
						}
					}
					rest = strings.Join(parts, "/")
				}
				local := filepath.Join(e.LocalPath, filepath.FromSlash(sanitizeRel(rest)))
				if exists(local) {
					return local, e.ID, true
				}
			}
		}
	}
	return "", "", false
}

func (d *downloads) doneItems() []dlEntry {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.deps.readOnly {
		d.load()
	}
	var out []dlEntry
	for _, e := range d.items {
		if e.State == "done" {
			out = append(out, e.clone())
		}
	}
	return out
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

/* ---------- AppAPI ---------- */

func (a *AppAPI) downloads() *downloads {
	a.dlOnce.Do(func() {
		var d *downloads
		deps := dlDeps{
			dataDir:  a.store.DataDir,
			settings: func() store.SoftwareSettings { return a.store.Snapshot().Settings },
			server:   a.serverByID,
			emit:     func(st DownloadsState) { DownloadsEvent.Broadcast(st) },
			readOnly: a.isInstance(),
		}
		if a.gateway != nil {
			base := a.gateway.BaseURL
			deps.gatewayBase = func() string { return base }
		}
		d = newDownloads(deps)
		if a.gateway != nil {
			a.gateway.HandleFunc("/downloads/art/", d.serveArt)
		}
		a.dl.Store(d)
	})
	return a.dl.Load()
}

// StartDownloads runs the download queue (the main process only): what was
// downloading when the app last quit carries on.
func StartDownloads(a *AppAPI) {
	d := a.downloads()
	d.start()
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { d.shutdown() })
}

// localCopy points req at the finished download of what it plays, keeping
// the original address for history (DisplayPath), the server and the
// media-server item for progress.
func (a *AppAPI) localCopy(req mpv.PlayRequest) (mpv.PlayRequest, bool) {
	if req.Live || req.ServerID == "" || req.ServerID == "local" {
		return req, false
	}
	p, _, ok := matchLocalCopy(a.downloads().doneItems(), req, fileExists)
	if !ok {
		return req, false
	}
	if req.DisplayPath == "" {
		req.DisplayPath = req.Path
	}
	req.Path = p
	req.LocalCopy = true
	return req, true
}

// playsRemote reports whether req streams from another machine (a share, a
// media server, a URL, a live channel), not from this PC.
func (a *AppAPI) playsRemote(req mpv.PlayRequest) bool {
	if req.LocalCopy {
		return false
	}
	if req.Live {
		return true
	}
	if srv, ok := a.serverByID(req.ServerID); ok {
		switch srv.Protocol {
		case "SMB", "WebDAV", "Jellyfin", "Emby", "Plex", "NFS", "SFTP", "FTP":
			return true
		}
	}
	p := strings.ToLower(req.Path)
	return (strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://")) && !strings.HasPrefix(p, "http://127.0.0.1:")
}

// downloadsObserve is called with every mpv state (main process).
func (a *AppAPI) downloadsObserve(s mpv.LiveSnapshot) {
	d := a.dl.Load()
	if d == nil || a.isInstance() {
		return
	}
	d.observe(s, func() (bool, string) {
		req := a.mpv.CurrentRequest()
		id := ""
		if req.LocalCopy {
			items := d.doneItems()
			_, id, _ = matchLocalCopy(items, req, fileExists)
			// One file of a downloaded folder is not the whole download: an
			// episode watched to the end must not delete the season with it.
			// A Blu-ray folder is a single title and still counts.
			for _, e := range items {
				if e.ID == id && e.Folder && !e.Disc {
					id = ""
				}
			}
		}
		return a.playsRemote(req), id
	})
}

// downloadPrefsChanged tells the downloads the settings may have changed.
func (a *AppAPI) downloadPrefsChanged(prev, next store.SoftwareSettings) {
	d := a.dl.Load()
	if d == nil || a.isInstance() {
		return
	}
	if prev.DownloadConcurrency == next.DownloadConcurrency && prev.DownloadLimitMBps == next.DownloadLimitMBps &&
		prev.DownloadKeepWhilePlaying == next.DownloadKeepWhilePlaying && prev.DownloadDir == next.DownloadDir {
		return
	}
	d.prefsChanged()
}

// DownloadsGet returns every download.
func (a *AppAPI) DownloadsGet() DownloadsState { return a.downloads().state() }

// DownloadsEstimate sizes requests for the confirm sheet (folders are
// walked to add up their files).
func (a *AppAPI) DownloadsEstimate(reqs []DownloadRequest) (DownloadEstimate, error) {
	return a.downloads().estimate(reqs)
}

// DownloadsStart queues downloads; ones already queued or done are skipped.
func (a *AppAPI) DownloadsStart(reqs []DownloadRequest) (DownloadsState, error) {
	return a.downloads().add(reqs)
}

// DownloadPause pauses a download, keeping what it has.
func (a *AppAPI) DownloadPause(id string) error { return a.downloads().pause(id) }

// DownloadResume continues a paused download, or retries a failed one.
func (a *AppAPI) DownloadResume(id string) error { return a.downloads().resume(id) }

// DownloadCancel stops a download and deletes what it wrote.
func (a *AppAPI) DownloadCancel(id string) error { return a.downloads().remove(id) }

// DownloadDelete deletes a download's files (and the folders they leave
// empty inside the download folder).
func (a *AppAPI) DownloadDelete(id string) error { return a.downloads().remove(id) }

// isDisc says a folder download holds a Blu-ray.
func (e *dlEntry) isDisc() bool {
	for _, f := range e.Sources {
		if r := strings.ToLower(f.Rel); r == "bdmv/index.bdmv" || strings.HasSuffix(r, "/bdmv/index.bdmv") {
			return true
		}
	}
	return false
}

// DownloadFile is a video inside a folder download.
type DownloadFile struct {
	// Name is its path inside the folder ("/"-separated).
	Name string `json:"name"`
	// Path is its stable remote address: playing it uses the local copy.
	Path      string `json:"path"`
	LocalPath string `json:"localPath"`
	Size      int64  `json:"size"`
}

// DownloadFiles lists the videos of a finished folder download.
func (a *AppAPI) DownloadFiles(id string) ([]DownloadFile, error) {
	e, err := a.downloads().entryCopy(id)
	if err != nil {
		return nil, err
	}
	return downloadFiles(e), nil
}

func downloadFiles(e dlEntry) []DownloadFile {
	out := []DownloadFile{}
	for _, f := range e.Sources {
		if f.Optional || !vfs.IsVideoFile(f.Rel) || f.Addr == "" {
			continue
		}
		local := filepath.Join(e.Root, filepath.FromSlash(f.Rel))
		if _, err := os.Stat(local); err != nil {
			continue
		}
		out = append(out, DownloadFile{Name: f.Rel, Path: f.Addr, LocalPath: local, Size: f.Size})
	}
	sort.SliceStable(out, func(i, j int) bool { return vfs.NaturalLess(out[i].Name, out[j].Name) })
	return out
}

// DownloadReveal shows a download in Explorer.
func (a *AppAPI) DownloadReveal(id string) error {
	e, err := a.downloads().entryCopy(id)
	if err != nil {
		return err
	}
	if e.Folder {
		return mygo.Shell.OpenPath(existingDir(e.LocalPath))
	}
	target := e.LocalPath
	if !fileExists(target) && fileExists(target+dlPartSuffix) {
		target += dlPartSuffix
	}
	if !fileExists(target) {
		return mygo.Shell.OpenPath(existingDir(filepath.Dir(e.LocalPath)))
	}
	cmd := exec.Command("explorer.exe", "/select,"+filepath.Clean(target))
	sysproc.Background(cmd, false, 0)
	return cmd.Start()
}

// DownloadsPauseAll pauses every download.
func (a *AppAPI) DownloadsPauseAll() error { return a.downloads().pauseAll() }

// DownloadsResumeAll continues every paused (or failed) download.
func (a *AppAPI) DownloadsResumeAll() error { return a.downloads().resumeAll() }

// DownloadsOpenDir opens the download folder, creating it if needed.
func (a *AppAPI) DownloadsOpenDir() error {
	dir := a.downloads().dir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return errors.New(i18n.T("dl.err.write", err.Error()))
	}
	return mygo.Shell.OpenPath(dir)
}
