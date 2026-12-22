package service

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/streamua"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/sysproc"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// Frame thumbnails: a still from about a third into a file, for wide cards
// of files without artwork. Made only when a card that needs one is shown
// (never by scanning ahead), two at a time at low priority, and kept in
// data/thumbs within a size cap (oldest dropped first). Settings.FrameThumbs
// "auto" makes them for files on this PC only, so network sources cost no
// traffic unless the user turns them on.

const frameCacheCap = 256 << 20

type frameThumbs struct {
	ctx    context.Context
	cancel context.CancelFunc
	dir    string
	sem    chan struct{}
	mu     sync.Mutex
	busy   map[string]*sync.WaitGroup
	fail   map[string]time.Time // recently failed keys, not retried at once
}

func (a *AppAPI) startFrameThumbs() {
	ctx, cancel := context.WithCancel(context.Background())
	ft := &frameThumbs{
		ctx:    ctx,
		cancel: cancel,
		dir:    filepath.Join(a.store.DataDir, "thumbs"),
		sem:    make(chan struct{}, 2),
		busy:   map[string]*sync.WaitGroup{},
		fail:   map[string]time.Time{},
	}
	_ = os.MkdirAll(ft.dir, 0o755)
	a.frames = ft
	a.gateway.HandleFunc("/thumb/frame", a.handleFrameThumb)
	go ft.trim()
}

// CloseFrameThumbs cancels any in-flight frame-thumbnail helper processes.
func (a *AppAPI) CloseFrameThumbs() {
	if a.frames != nil && a.frames.cancel != nil {
		a.frames.cancel()
	}
}

// FrameThumbsEnabled says whether a file (by server and path) gets frame thumbnails.
func (a *AppAPI) frameThumbAllowed(serverID, path string) bool {
	if vfs.IsAudioFile(path) {
		return false
	}
	mode := a.store.Snapshot().Settings.FrameThumbs
	switch mode {
	case "off":
		return false
	case "on":
		return true
	default:
		return isLocalFile(serverID, path)
	}
}

func isLocalFile(serverID, p string) bool {
	if len(p) > 2 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return true
	}
	if runtime.GOOS != "windows" && strings.HasPrefix(p, "/") && (serverID == "" || serverID == "local") {
		return true
	}
	return false
}

func (a *AppAPI) handleFrameThumb(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	serverID, path := q.Get("server"), q.Get("path")
	if path == "" || a.frames == nil || !a.frameThumbAllowed(serverID, path) {
		http.NotFound(w, r)
		return
	}
	file, err := a.frames.get(r.Context(), a, serverID, path)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=604800")
	http.ServeFile(w, r, file)
}

func (ft *frameThumbs) key(serverID, path string) string {
	h := sha1.Sum([]byte(serverID + "\x00" + path))
	return hex.EncodeToString(h[:12])
}

func (ft *frameThumbs) get(ctx context.Context, a *AppAPI, serverID, path string) (string, error) {
	k := ft.key(serverID, path)
	file := filepath.Join(ft.dir, k+".jpg")
	if fi, err := os.Stat(file); err == nil && fi.Size() > 0 {
		now := time.Now()
		_ = os.Chtimes(file, now, now) // recently used: kept longest
		return file, nil
	}
	ft.mu.Lock()
	if t, ok := ft.fail[k]; ok && time.Since(t) < 10*time.Minute {
		ft.mu.Unlock()
		return "", errors.New("no frame")
	}
	if wg, ok := ft.busy[k]; ok {
		ft.mu.Unlock()
		wg.Wait()
		if _, err := os.Stat(file); err == nil {
			return file, nil
		}
		return "", errors.New("no frame")
	}
	wg := &sync.WaitGroup{}
	wg.Add(1)
	ft.busy[k] = wg
	ft.mu.Unlock()
	defer func() {
		ft.mu.Lock()
		delete(ft.busy, k)
		ft.mu.Unlock()
		wg.Done()
	}()

	select {
	case ft.sem <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-ft.sem }()

	req, err := a.resolvePlayable(mpv.PlayRequest{Path: path, ServerID: serverID})
	if err != nil {
		return "", err
	}
	if err := ft.grab(a.mpv.Exe(), req.Path, file); err != nil {
		ft.mu.Lock()
		ft.fail[k] = time.Now()
		ft.mu.Unlock()
		return "", err
	}
	return file, nil
}

// grab writes one frame from a third of the way in, 480 px wide.
func (ft *frameThumbs) grab(exe, src, dst string) error {
	if exe == "" {
		return errors.New("no mpv")
	}
	tmp, err := os.MkdirTemp("", "myplayergo-frame-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	base := ft.ctx
	if base == nil {
		base = context.Background()
	}
	ctx, cancel := context.WithTimeout(base, 30*time.Second)
	defer cancel()
	args := []string{
		"--no-config", "--vo=image", "--vo-image-format=jpg", "--vo-image-jpeg-quality=82",
		"--vo-image-outdir=" + tmp, "--frames=1", "--start=33%", "--ao=null", "--aid=no", "--sid=no",
		"--hwdec=no", "--hr-seek=no", "--vf=scale=480:-2", "--msg-level=all=no"}
	if ua := streamua.For(src); ua != "" {
		args = append(args, "--user-agent="+ua)
	}
	cmd := exec.CommandContext(ctx, exe, append(args, "--", src)...)
	sysproc.Background(cmd, true, sysproc.BelowNormalPriority)
	if err := cmd.Run(); err != nil && ctx.Err() != nil {
		return ctx.Err()
	}
	names, _ := filepath.Glob(filepath.Join(tmp, "*.jpg"))
	if len(names) == 0 {
		return errors.New("no frame")
	}
	sort.Strings(names)
	raw, err := os.ReadFile(names[len(names)-1])
	if err != nil || len(raw) == 0 {
		return errors.New("no frame")
	}
	return os.WriteFile(dst, raw, 0o644)
}

// trim keeps the cache under its cap, dropping the least recently used.
func (ft *frameThumbs) trim() {
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	for {
		entries, _ := os.ReadDir(ft.dir)
		type f struct {
			path string
			size int64
			at   time.Time
		}
		var files []f
		var total int64
		for _, e := range entries {
			if !strings.HasSuffix(e.Name(), ".jpg") {
				continue
			}
			if fi, err := e.Info(); err == nil {
				files = append(files, f{filepath.Join(ft.dir, e.Name()), fi.Size(), fi.ModTime()})
				total += fi.Size()
			}
		}
		if total > frameCacheCap {
			sort.Slice(files, func(i, j int) bool { return files[i].at.Before(files[j].at) })
			for _, x := range files {
				if total <= frameCacheCap*8/10 {
					break
				}
				if os.Remove(x.path) == nil {
					total -= x.size
				}
			}
		}
		select {
		case <-ft.ctx.Done():
			return
		case <-t.C:
		}
	}
}

// FrameCacheInfo is the frame-thumbnail cache's size.
type FrameCacheInfo struct {
	Bytes int64 `json:"bytes"`
	Files int   `json:"files"`
}

// FrameThumbCacheInfo reports the cache's size, for settings.
func (a *AppAPI) FrameThumbCacheInfo() FrameCacheInfo {
	if a.frames == nil {
		return FrameCacheInfo{}
	}
	entries, _ := os.ReadDir(a.frames.dir)
	var total int64
	n := 0
	for _, e := range entries {
		if fi, err := e.Info(); err == nil && !fi.IsDir() {
			total += fi.Size()
			n++
		}
	}
	return FrameCacheInfo{Bytes: total, Files: n}
}

// ClearFrameThumbs empties the cache.
func (a *AppAPI) ClearFrameThumbs() error {
	if a.frames == nil {
		return nil
	}
	entries, _ := os.ReadDir(a.frames.dir)
	for _, e := range entries {
		_ = os.Remove(filepath.Join(a.frames.dir, e.Name()))
	}
	return nil
}
