package service

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/subfind"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// 在线字幕: from a film's page its subtitles are looked for online and used
// once, or saved. Saved ones go next to the film, named after it, where
// this and any other player finds them; where that can't be written (a
// media server, a read-only share) the app keeps them and loads them with
// the film. Nothing is ever looked for or picked without being asked.

// OnlineSubFilm says which film.
type OnlineSubFilm struct {
	ServerID string `json:"serverId"`
	// Path is what plays: the library's address, or a stream's.
	Path string `json:"path"`
	// ItemID is a media server's item.
	ItemID        string  `json:"itemId"`
	File          string  `json:"file"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"originalTitle"`
	Year          int     `json:"year"`
	Season        int     `json:"season"`
	Episode       int     `json:"episode"`
	DurationSec   float64 `json:"durationSec"`
}

// OnlineSubState is what a film has of subtitles outside its file.
type OnlineSubState struct {
	// Beside are the subtitle files next to the film.
	Beside []string `json:"beside"`
	// Name is the one the app keeps for it, Temp: for this run only.
	Name string `json:"name"`
	Temp bool   `json:"temp"`
}

// OnlineSubFound is a search's answer.
type OnlineSubFound struct {
	Source string `json:"source"`
	// NeedKey: this source works only with a key, and none is set.
	NeedKey bool             `json:"needKey"`
	Query   string           `json:"query"`
	List    []subfind.Result `json:"list"`
}

// OnlineSubSaved says where a subtitle went.
type OnlineSubSaved struct {
	// Place is "beside" (next to the film) or "app".
	Place string `json:"place"`
	Name  string `json:"name"`
}

type onlineSub struct {
	File string `json:"file"` // in the folder
	Name string `json:"name"`
	Temp bool   `json:"temp,omitempty"`
}

var onlineSubs struct {
	sync.Mutex
	found map[string]subfind.Result
	got   map[string]gotSub // the last ones downloaded
}

type gotSub struct {
	r subfind.Result
	b []byte
}

func (a *AppAPI) onlineSubDir() string { return filepath.Join(a.store.DataDir, "onlinesubs") }

func onlineSubKey(serverID, itemID, path string) string {
	s := "path|" + store.StripMediaToken(path)
	if itemID != "" {
		s = "item|" + serverID + "|" + itemID
	}
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

func (f OnlineSubFilm) key() string { return onlineSubKey(f.ServerID, f.ItemID, f.Path) }

// The index is read from the disk each time: an extra player is another
// process.
func (a *AppAPI) onlineSubIndex() map[string]onlineSub {
	m := map[string]onlineSub{}
	if b, err := os.ReadFile(filepath.Join(a.onlineSubDir(), "index.json")); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (a *AppAPI) writeOnlineSubIndex(m map[string]onlineSub) error {
	b, err := json.MarshalIndent(m, "", " ")
	if err != nil {
		return err
	}
	p := filepath.Join(a.onlineSubDir(), "index.json")
	if err := os.WriteFile(p+".tmp", b, 0o644); err != nil {
		return err
	}
	return os.Rename(p+".tmp", p)
}

// dropTempSubs forgets the subtitles of the last run that were for once.
func (a *AppAPI) dropTempSubs() {
	onlineSubs.Lock()
	defer onlineSubs.Unlock()
	m := a.onlineSubIndex()
	n := len(m)
	for k, s := range m {
		if s.Temp {
			_ = os.RemoveAll(filepath.Join(a.onlineSubDir(), k))
			delete(m, k)
		}
	}
	if len(m) != n {
		_ = a.writeOnlineSubIndex(m)
	}
	// Folders nothing points at: mpv still had the file open when it went.
	es, _ := os.ReadDir(a.onlineSubDir())
	for _, e := range es {
		if _, ok := m[e.Name()]; e.IsDir() && !ok {
			_ = os.RemoveAll(filepath.Join(a.onlineSubDir(), e.Name()))
		}
	}
}

// onlineSubFiles is the subtitle the app keeps for what req plays.
func (a *AppAPI) onlineSubFiles(req mpv.PlayRequest) []string {
	if req.Live || req.DiscDevice != "" || req.BlurayMenu {
		return nil
	}
	m := a.onlineSubIndex()
	for _, k := range []string{onlineSubKey(req.ServerID, req.ReportItemID, req.DisplayPath), onlineSubKey("", "", req.DisplayPath)} {
		if s, ok := m[k]; ok {
			p := filepath.Join(a.onlineSubDir(), k, s.File)
			if _, err := os.Stat(p); err == nil {
				return []string{p}
			}
		}
	}
	return nil
}

func (a *AppAPI) besideOf(f OnlineSubFilm) (vfs.SideFolder, string, error) {
	srv, _ := a.serverByID(f.ServerID)
	if vfs.IsMediaServer(srv.Protocol) {
		return vfs.SideFolder{}, "", vfs.ErrSideUnsupported
	}
	dir, name, err := vfs.SideFolderOf(srv, f.Path)
	if err == nil && name == "" {
		err = vfs.ErrSideUnsupported // a disc's folder
	}
	return dir, name, err
}

func besideSubs(dir vfs.SideFolder, video string) ([]string, error) {
	l, err := dir.List()
	if err != nil {
		return nil, err
	}
	es := make([]vfs.RemoteFile, 0, len(l))
	for _, e := range l {
		es = append(es, vfs.RemoteFile{Rel: e.Name, Dir: e.Dir})
	}
	out := []string{}
	for _, e := range pickSideSubs(es, video) {
		out = append(out, e.Rel)
	}
	return out, nil
}

// OnlineSubState says what subtitles a film has besides those inside it.
func (a *AppAPI) OnlineSubState(f OnlineSubFilm) OnlineSubState {
	st := OnlineSubState{Beside: []string{}}
	if dir, name, err := a.besideOf(f); err == nil {
		if l, err := besideSubs(dir, name); err == nil {
			st.Beside = l
		}
	}
	if s, ok := a.onlineSubIndex()[f.key()]; ok {
		st.Name, st.Temp = s.Name, s.Temp
	}
	return st
}

// onlineSubQuery is what to look for when the user typed nothing.
func onlineSubQuery(f OnlineSubFilm) string {
	title := strings.TrimSpace(f.Title)
	if title == "" {
		title = strings.TrimSpace(f.OriginalTitle)
	}
	if title == "" {
		return strings.TrimSuffix(f.File, extOf(f.File))
	}
	if f.Episode > 0 {
		return fmt.Sprintf("%s S%02dE%02d", title, max(1, f.Season), f.Episode)
	}
	if f.Year > 0 {
		return fmt.Sprintf("%s %d", title, f.Year)
	}
	return title
}

// OnlineSubSearch looks for f's subtitles in one source (the page asks
// them all at once and shows each answer as it comes): under query, or
// under its title, then its original title when the first finds nothing.
func (a *AppAPI) OnlineSubSearch(f OnlineSubFilm, query, src string) (OnlineSubFound, error) {
	key := a.onlineSubKeyOf(src)
	query = strings.TrimSpace(query)
	if f.Episode == 0 && f.File != "" {
		if g := scrape.ParseName(f.File); g.Episode > 0 {
			f.Season, f.Episode = g.Season, g.Episode
		}
	}
	tries := []subfind.Query{{Text: query}}
	film := subfind.Film{File: f.File, Season: f.Season, Episode: f.Episode, DurationSec: f.DurationSec}
	if query == "" {
		tries = []subfind.Query{{Text: onlineSubQuery(f), Title: f.Title, Year: f.Year}}
		if o := strings.TrimSpace(f.OriginalTitle); o != "" && o != f.Title {
			g := f
			g.Title = o
			tries = append(tries, subfind.Query{Text: onlineSubQuery(g), Title: o, Year: f.Year})
		}
	} else if g := scrape.ParseName(query + ".mkv"); g.Episode > 0 {
		film.Season, film.Episode = g.Season, g.Episode // another episode, asked for by name
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out := OnlineSubFound{Query: tries[0].Text, List: []subfind.Result{}}
	for _, q := range tries {
		l, err := subfind.Search(ctx, src, key, q, film)
		if err != nil {
			return out, onlineSubErr(err, "svc.err.onlineSubSearch")
		}
		if len(l) > 0 {
			out.Query, out.List = q.Text, l
			break
		}
	}
	onlineSubs.Lock()
	if onlineSubs.found == nil || len(onlineSubs.found) > 2000 {
		onlineSubs.found = map[string]subfind.Result{}
	}
	for _, r := range out.List {
		onlineSubs.found[r.ID] = r
	}
	onlineSubs.Unlock()
	return out, nil
}

// onlineSubKeyOf is the user's key for a source.
func (a *AppAPI) onlineSubKeyOf(src string) string {
	s := a.store.Snapshot().Settings
	switch src {
	case subfind.Assrt:
		return strings.TrimSpace(s.AssrtKey)
	case subfind.OpenSub:
		return strings.TrimSpace(s.OpenSubKey)
	}
	return ""
}

func onlineSubErr(err error, other string) error {
	switch {
	case errors.Is(err, subfind.ErrNotSubtitle):
		return errors.New(i18n.T("svc.err.onlineSubBad"))
	case errors.Is(err, subfind.ErrKey), errors.Is(err, subfind.ErrNoKey):
		return errors.New(i18n.T("svc.err.onlineSubKey"))
	case errors.Is(err, subfind.ErrQuota):
		return errors.New(i18n.T("svc.err.onlineSubQuota"))
	case errors.Is(err, subfind.ErrShort):
		return errors.New(i18n.T("svc.err.onlineSubShort"))
	}
	return &vfs.UserError{Message: i18n.T(other), Detail: err.Error()}
}

// OnlineSubSource is one place to look in. Ready: it needs no key, or has
// one. On: the user hasn't switched it off.
type OnlineSubSource struct {
	ID    string `json:"id"`
	Ready bool   `json:"ready"`
	On    bool   `json:"on"`
}

// OnlineSubSources lists the sources.
func (a *AppAPI) OnlineSubSources() []OnlineSubSource {
	off := a.store.Snapshot().Settings.SubFindOff
	out := []OnlineSubSource{}
	for _, s := range subfind.Sources {
		out = append(out, OnlineSubSource{ID: s, Ready: !subfind.NeedsKey(s) || a.onlineSubKeyOf(s) != "", On: !slices.Contains(off, s)})
	}
	return out
}

// OnlineSubSetSource switches a source on or off.
func (a *AppAPI) OnlineSubSetSource(src string, on bool) error {
	if !slices.Contains(subfind.Sources, src) {
		return nil
	}
	defer a.settingsChanged("")
	return a.store.Update(func(st *store.State) {
		off := []string{} // a new list: snapshots share the old one
		for _, s := range st.Settings.SubFindOff {
			if s != src {
				off = append(off, s)
			}
		}
		if !on {
			off = append(off, src)
		}
		st.Settings.SubFindOff = off
	})
}

func (a *AppAPI) fetchOnlineSub(id string) (subfind.Result, []byte, error) {
	onlineSubs.Lock()
	r, ok := onlineSubs.found[id]
	got, have := onlineSubs.got[id]
	onlineSubs.Unlock()
	if have { // used, then saved: a service may count every download
		return got.r, got.b, nil
	}
	if !ok {
		return r, nil, errors.New(i18n.T("svc.err.onlineSubGone"))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r, b, err := subfind.Fetch(ctx, r)
	if err != nil {
		return r, nil, onlineSubErr(err, "svc.err.onlineSubGet")
	}
	onlineSubs.Lock()
	if onlineSubs.got == nil || len(onlineSubs.got) >= 20 {
		onlineSubs.got = map[string]gotSub{}
	}
	onlineSubs.got[id] = gotSub{r, b}
	onlineSubs.Unlock()
	return r, b, nil
}

// keepOnlineSub makes b the film's subtitle in the app's own folder.
func (a *AppAPI) keepOnlineSub(f OnlineSubFilm, r subfind.Result, b []byte, temp bool) error {
	onlineSubs.Lock()
	defer onlineSubs.Unlock()
	k := f.key()
	dir := filepath.Join(a.onlineSubDir(), k)
	_ = os.RemoveAll(dir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	file := subFileName(r)
	if err := os.WriteFile(filepath.Join(dir, file), b, 0o644); err != nil {
		return err
	}
	m := a.onlineSubIndex()
	m[k] = onlineSub{File: file, Name: r.Name, Temp: temp}
	return a.writeOnlineSubIndex(m)
}

// subFileName is a safe name for r's file; the player shows it.
func subFileName(r subfind.Result) string {
	n := strings.TrimSuffix(r.Name, "."+r.Ext)
	n = strings.Map(func(c rune) rune {
		if c < 0x20 || strings.ContainsRune(`<>:"/\|?*`, c) {
			return ' '
		}
		return c
	}, n)
	if rs := []rune(n); len(rs) > 80 {
		n = string(rs[:80])
	}
	if n = strings.Trim(n, " ."); n == "" {
		n = "subtitle"
	}
	return n + "." + r.Ext
}

// OnlineSubUse has the film play with the subtitle found as id, until the
// app is closed.
func (a *AppAPI) OnlineSubUse(f OnlineSubFilm, id string) error {
	r, b, err := a.fetchOnlineSub(id)
	if err != nil {
		return err
	}
	return a.keepOnlineSub(f, r, b, true)
}

// OnlineSubSave keeps the subtitle found as id: next to the film when that
// can be written, else in the app.
func (a *AppAPI) OnlineSubSave(f OnlineSubFilm, id string) (OnlineSubSaved, error) {
	r, b, err := a.fetchOnlineSub(id)
	if err != nil {
		return OnlineSubSaved{}, err
	}
	if dir, video, derr := a.besideOf(f); derr == nil {
		if l, lerr := dir.List(); lerr == nil {
			name := besideName(l, video, r)
			if dir.WriteNew(name, b) == nil {
				_ = a.OnlineSubForget(f) // the one kept for once
				return OnlineSubSaved{Place: "beside", Name: name}, nil
			}
		}
	}
	if err := a.keepOnlineSub(f, r, b, false); err != nil {
		return OnlineSubSaved{}, err
	}
	return OnlineSubSaved{Place: "app", Name: r.Name}, nil
}

// besideName is a free name after the video's: film.zh-Hans.srt, then
// film.zh-Hans.2.srt.
func besideName(l []vfs.SideEntry, video string, r subfind.Result) string {
	taken := map[string]bool{}
	for _, e := range l {
		taken[strings.ToLower(e.Name)] = true
	}
	base := strings.TrimSuffix(video, extOf(video))
	if r.Lang != "" {
		base += "." + r.Lang
	}
	name := base + "." + r.Ext
	for i := 2; taken[strings.ToLower(name)]; i++ {
		name = fmt.Sprintf("%s.%d.%s", base, i, r.Ext)
	}
	return name
}

// OnlineSubForget drops the subtitle the app keeps for the film (files
// next to it stay).
func (a *AppAPI) OnlineSubForget(f OnlineSubFilm) error {
	onlineSubs.Lock()
	defer onlineSubs.Unlock()
	m, k := a.onlineSubIndex(), f.key()
	if _, ok := m[k]; !ok {
		return nil
	}
	_ = os.RemoveAll(filepath.Join(a.onlineSubDir(), k))
	delete(m, k)
	return a.writeOnlineSubIndex(m)
}

/* ---------- While it plays ---------- */

func (a *AppAPI) onlineSubPlaying() (OnlineSubFilm, bool) {
	s := a.mpv.Snapshot()
	req := a.mpv.CurrentRequest()
	if !s.Running || s.Path == "" || s.Live || s.Audio || req.DiscDevice != "" || req.BlurayMenu {
		return OnlineSubFilm{}, false
	}
	d := a.dmIdentify(req, s.Duration)
	display := req.DisplayPath
	if display == "" {
		display = req.Path
	}
	return OnlineSubFilm{
		ServerID: req.ServerID, Path: display, ItemID: req.ReportItemID, File: d.name,
		Title: d.title, Year: d.year, Season: d.season, Episode: d.episode, DurationSec: s.Duration,
	}, true
}

// OnlineSubPlaying is the playing film, to look its subtitles up (no path:
// it takes none, a disc or a channel).
func (a *AppAPI) OnlineSubPlaying() OnlineSubFilm {
	f, _ := a.onlineSubPlaying()
	return f
}

// OnlineSubApply shows the subtitle found as id over the playing film at
// once, in place of one tried before; save keeps it as OnlineSubSave does.
func (a *AppAPI) OnlineSubApply(id string, save bool) (OnlineSubSaved, error) {
	f, ok := a.onlineSubPlaying()
	if !ok {
		return OnlineSubSaved{}, errors.New(i18n.T("svc.err.onlineSubGone"))
	}
	r, b, err := a.fetchOnlineSub(id)
	if err != nil {
		return OnlineSubSaved{}, err
	}
	a.mpv.RemoveSubtitlesIn(a.onlineSubDir())
	if err := a.keepOnlineSub(f, r, b, true); err != nil {
		return OnlineSubSaved{}, err
	}
	if err := a.mpv.AddSubtitle(filepath.Join(a.onlineSubDir(), f.key(), subFileName(r))); err != nil {
		return OnlineSubSaved{}, err
	}
	if !save {
		return OnlineSubSaved{}, nil
	}
	return a.OnlineSubSave(f, id)
}
