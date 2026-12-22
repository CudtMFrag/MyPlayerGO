package service

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/danmaku"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// 弹幕: once a film plays, the user's server is asked what it is and for
// its comments, which the pages draw in the layer over the picture. What
// the user picked by hand is kept for the film, and the title for the
// show's other episodes. A server like danmu_api numbers episodes anew when
// it starts, so names are what is kept; the number is only tried first.

// DanmakuState is what the player's 弹幕 card shows.
type DanmakuState struct {
	Path string `json:"path"`
	// Server: an address is set. On: not switched off.
	Server bool               `json:"server"`
	On     bool               `json:"on"`
	Style  store.DanmakuStyle `json:"style"`
	// Phase: "" (nothing plays, or no server), "matching", "loading",
	// "ready", "none" (the server doesn't know the film), "error".
	Phase   string `json:"phase"`
	Error   string `json:"error,omitempty"`
	Anime   string `json:"anime,omitempty"`
	Episode string `json:"episode,omitempty"`
	// File is the local file they come from.
	File     string `json:"file,omitempty"`
	Count    int    `json:"count"`
	OffsetMs int    `json:"offsetMs"`
	// Query is what 换一个 looks for first.
	Query string `json:"query"`
	// Rev changes with the comments: the pages read them again.
	Rev int `json:"rev"`
}

var DanmakuEvent = mygo.NewEvent[DanmakuState]("myplayergo:danmaku")

// dmFilm is what plays.
type dmFilm struct {
	path    string
	key     string // the film's
	show    string // its show's, "" for a film
	title   string
	year    int
	season  int
	episode int
	name    string // the file's
	dur     float64
}

// dmPick is what a film's (or show's) comments come from.
type dmPick struct {
	Query     string `json:"query,omitempty"`
	Anime     string `json:"anime,omitempty"`
	Episode   string `json:"episode,omitempty"`
	EpisodeID int64  `json:"episodeId,omitempty"`
	File      string `json:"file,omitempty"`
	OffsetMs  int    `json:"offsetMs,omitempty"`
	At        int64  `json:"at"`
}

type dmService struct {
	mu     sync.Mutex
	gen    int
	cancel context.CancelFunc
	film   dmFilm
	st     DanmakuState
	list   []danmaku.Comment
	found  map[string]danmaku.Anime // the last search's, by Bangumi
	query  string
}

var dmSvc = &dmService{}

// dmKeepDays is how long an episode's comments are read from the disk.
const dmKeepDays = 3

func (a *AppAPI) dmDir() string { return filepath.Join(a.store.DataDir, "danmaku") }

func dmHash(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:])
}

func (a *AppAPI) dmPicks() map[string]dmPick {
	m := map[string]dmPick{}
	if b, err := os.ReadFile(filepath.Join(a.dmDir(), "picks.json")); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func (a *AppAPI) dmSavePicks(fn func(m map[string]dmPick)) {
	m := a.dmPicks()
	fn(m)
	for len(m) > 2000 { // the oldest go
		old, at := "", int64(math.MaxInt64)
		for k, p := range m {
			if p.At < at {
				old, at = k, p.At
			}
		}
		delete(m, old)
	}
	b, err := json.MarshalIndent(m, "", " ")
	if err != nil || os.MkdirAll(a.dmDir(), 0o755) != nil {
		return
	}
	p := filepath.Join(a.dmDir(), "picks.json")
	if os.WriteFile(p+".tmp", b, 0o644) == nil {
		_ = os.Rename(p+".tmp", p)
	}
}

func (a *AppAPI) dmClient() (danmaku.Client, bool) {
	s := danmaku.CleanServer(a.store.Snapshot().Settings.DanmakuServer)
	return danmaku.Client{Base: s}, s != ""
}

// dmFill adds the settings to a state. dmSvc.mu may be held.
func (a *AppAPI) dmFill(st DanmakuState) DanmakuState {
	s := a.store.Snapshot().Settings
	st.Server = danmaku.CleanServer(s.DanmakuServer) != ""
	st.On = !s.DanmakuOff
	st.Style = s.Danmaku.Normalized()
	return st
}

func (a *AppAPI) dmEmit() {
	dmSvc.mu.Lock()
	st := a.dmFill(dmSvc.st)
	dmSvc.mu.Unlock()
	for _, w := range a.extWindows() {
		_ = DanmakuEvent.Emit(w, st)
	}
}

// dmSet changes the state of run gen, unless another one began.
func (a *AppAPI) dmSet(gen int, fn func(sv *dmService)) bool {
	dmSvc.mu.Lock()
	if gen != dmSvc.gen {
		dmSvc.mu.Unlock()
		return false
	}
	fn(dmSvc)
	dmSvc.mu.Unlock()
	a.dmEmit()
	return true
}

// dmObserve follows the player: a new film's comments are looked for.
func (a *AppAPI) dmObserve(s mpv.LiveSnapshot) {
	path := s.Path
	if !s.Running || s.Live || s.Audio || s.DiscMenuMode || s.Error != "" {
		path = ""
	}
	if path != "" && (s.Loading || s.Duration <= 0) {
		return
	}
	dmSvc.mu.Lock()
	if path == dmSvc.film.path {
		dmSvc.mu.Unlock()
		return
	}
	dmSvc.gen++
	if dmSvc.cancel != nil {
		dmSvc.cancel()
		dmSvc.cancel = nil
	}
	dmSvc.film = dmFilm{path: path, dur: s.Duration}
	dmSvc.list = nil
	dmSvc.st = DanmakuState{Path: path, Rev: dmSvc.st.Rev + 1}
	gen := dmSvc.gen
	dmSvc.mu.Unlock()
	if path == "" {
		go a.dmEmit()
		return
	}
	req := a.mpv.CurrentRequest()
	go func() {
		f := a.dmIdentify(req, s.Duration)
		f.path = path
		if a.dmSet(gen, func(sv *dmService) { sv.film = f; sv.st.Query = f.query() }) {
			a.dmStart(false)
		}
	}()
}

var reSxxExx = regexp.MustCompile(`(?i)S(\d{1,3})\s*E(\d{1,4})`)

// dmIdentify works out which film or episode req plays.
func (a *AppAPI) dmIdentify(req mpv.PlayRequest, dur float64) dmFilm {
	display := req.DisplayPath
	if display == "" {
		display = req.Path
	}
	f := dmFilm{key: "path|" + store.StripMediaToken(display), name: fileOf(display), dur: dur}
	srv, ok := a.serverByID(req.ServerID)
	if ok && vfs.IsMediaServer(srv.Protocol) {
		f.name = ""
		if req.ReportItemID == "" {
			f.title = req.Title
			return f
		}
		f.key = "item|" + req.ServerID + "|" + req.ReportItemID
		d, err := vfs.MediaServerDetail(srv, a.gateway.BaseURL, req.ReportItemID)
		if err != nil {
			f.title = req.Title
			return f
		}
		f.title, f.year = d.Name, d.Year
		if d.Type == "Episode" {
			f.title, f.year = d.SeriesName, 0
			if m := reSxxExx.FindStringSubmatch(d.EpisodeLabel); m != nil {
				f.season, _ = strconv.Atoi(m[1])
				f.episode, _ = strconv.Atoi(m[2])
			}
		}
	} else {
		g := scrape.ParsePath(display)
		f.title, f.year = g.Title, g.Year
		if g.AltTitle != "" {
			f.title = g.AltTitle // the Chinese one: the platforms are Chinese
		}
		if g.Kind == "tv" {
			f.season, f.episode = g.Season, g.Episode
		}
		if m, ok := a.meta().store.Get(req.ServerID + "|" + display); ok && m.Title != "" {
			f.title, f.year = m.Title, m.Year
			f.season, f.episode = 0, 0
			if m.Kind == "tv" {
				f.season, f.episode = m.Season, m.Episode
			}
		}
	}
	if f.episode > 0 {
		f.show = fmt.Sprintf("show|%s|%d", strings.ToLower(f.title), max(1, f.season))
		f.year = 0
	}
	return f
}

// query is what to look a film up by.
func (f dmFilm) query() string {
	if f.title == "" {
		return strings.TrimSuffix(f.name, extOf(f.name))
	}
	if f.season > 1 {
		return fmt.Sprintf("%s 第%d季", f.title, f.season)
	}
	return f.title
}

// matchName is the film as the server's matching reads names.
func (f dmFilm) matchName() string {
	switch {
	case f.title == "":
		return strings.TrimSuffix(f.name, extOf(f.name))
	case f.episode > 0:
		return fmt.Sprintf("%s S%02dE%02d", f.title, max(1, f.season), f.episode)
	case f.year > 0:
		return fmt.Sprintf("%s (%d)", f.title, f.year)
	}
	return f.title
}

// dmStart looks for the playing film's comments. again: not from the disk.
func (a *AppAPI) dmStart(again bool) {
	cl, ok := a.dmClient()
	off := a.store.Snapshot().Settings.DanmakuOff
	dmSvc.mu.Lock()
	f := dmSvc.film
	if f.path == "" || f.key == "" {
		dmSvc.mu.Unlock()
		return
	}
	dmSvc.gen++
	gen := dmSvc.gen
	if dmSvc.cancel != nil {
		dmSvc.cancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	dmSvc.cancel = cancel
	dmSvc.mu.Unlock()

	picks := a.dmPicks()
	p := picks[f.key]
	if off || (!ok && p.File == "") {
		cancel()
		a.dmSet(gen, func(sv *dmService) { sv.st.Phase, sv.st.Error = "", "" })
		return
	}
	a.dmSet(gen, func(sv *dmService) {
		sv.st.Phase, sv.st.Error, sv.st.OffsetMs = "matching", "", p.OffsetMs
		sv.st.Anime, sv.st.Episode, sv.st.File = p.Anime, p.Episode, ""
	})
	go func() {
		defer cancel()
		if p.File != "" {
			if a.dmFromFile(gen, p.File) == nil {
				return
			}
			p = dmPick{OffsetMs: p.OffsetMs} // the file is gone
		}
		if !ok {
			a.dmSet(gen, func(sv *dmService) { sv.st.Phase = "" })
			return
		}
		cache := filepath.Join(a.dmDir(), dmHash(cl.Base+"|"+f.key)+".json")
		if !again && p.Anime != "" {
			if fi, err := os.Stat(cache); err == nil && time.Since(fi.ModTime()) < dmKeepDays*24*time.Hour {
				var l []danmaku.Comment
				if b, err := os.ReadFile(cache); err == nil && json.Unmarshal(b, &l) == nil && len(l) > 0 {
					a.dmReady(gen, p, l)
					return
				}
			}
		}
		p, l, err := a.dmFetch(ctx, gen, cl, f, p, picks[f.show])
		switch {
		case err != nil:
			a.dmSet(gen, func(sv *dmService) { sv.st.Phase, sv.st.Error = "error", dmError(err) })
		case p.Anime == "":
			a.dmSet(gen, func(sv *dmService) { sv.st.Phase = "none" })
		default:
			if !a.dmReady(gen, p, l) {
				return
			}
			p.At = time.Now().UnixMilli()
			a.dmSavePicks(func(m map[string]dmPick) { m[f.key] = p })
			if b, err := json.Marshal(l); err == nil && len(l) > 0 {
				_ = os.WriteFile(cache, b, 0o644)
				a.dmTrim()
			}
		}
	}()
}

func (a *AppAPI) dmReady(gen int, p dmPick, l []danmaku.Comment) bool {
	return a.dmSet(gen, func(sv *dmService) {
		sv.list = l
		sv.st.Phase, sv.st.Error = "ready", ""
		sv.st.Anime, sv.st.Episode, sv.st.File, sv.st.OffsetMs = p.Anime, p.Episode, "", p.OffsetMs
		sv.st.Count = len(l)
		sv.st.Rev++
	})
}

// dmFetch finds the film on the server and reads its comments: by what was
// picked for it, by what was picked for its show, else by asking what it is.
func (a *AppAPI) dmFetch(ctx context.Context, gen int, cl danmaku.Client, f dmFilm, p, show dmPick) (dmPick, []danmaku.Comment, error) {
	read := func(id int64) ([]danmaku.Comment, error) {
		a.dmSet(gen, func(sv *dmService) { sv.st.Phase = "loading" })
		return cl.Comments(ctx, id)
	}
	if p.EpisodeID != 0 {
		l, err := read(p.EpisodeID)
		if err == nil && len(l) > 0 {
			return p, l, nil
		}
		if err != nil && !errors.Is(err, danmaku.ErrNotFound) {
			return p, nil, err
		}
	}
	for i, by := range []dmPick{p, show} {
		if by.Anime == "" || by.Query == "" {
			continue
		}
		title := ""
		if i == 0 {
			title = by.Episode
		}
		e, err := dmFind(ctx, cl, by, title, f.episode)
		if err != nil {
			return p, nil, err
		}
		if e == nil {
			continue
		}
		l, err := read(e.ID)
		if err != nil && !errors.Is(err, danmaku.ErrNotFound) {
			return p, nil, err
		}
		off := p.OffsetMs
		if i == 1 && p.Anime == "" {
			off = show.OffsetMs
		}
		return dmPick{Query: by.Query, Anime: by.Anime, Episode: e.Title, EpisodeID: e.ID, OffsetMs: off}, l, nil
	}
	m, err := cl.MatchFile(ctx, f.matchName(), f.dur)
	if err != nil && !errors.Is(err, danmaku.ErrNotFound) {
		return p, nil, err
	}
	if m == nil {
		return dmPick{}, nil, nil
	}
	l, err := read(m.EpisodeID)
	if err != nil && !errors.Is(err, danmaku.ErrNotFound) {
		return p, nil, err
	}
	off := p.OffsetMs
	if off == 0 {
		off = int(math.Round(m.Shift * 1000))
	}
	return dmPick{Query: f.query(), Anime: m.Anime, Episode: m.Episode, EpisodeID: m.EpisodeID, OffsetMs: off}, l, nil
}

// dmFind looks a picked title up again and its episode in it.
func dmFind(ctx context.Context, cl danmaku.Client, by dmPick, title string, number int) (*danmaku.Episode, error) {
	l, err := cl.Search(ctx, by.Query)
	if err != nil {
		if errors.Is(err, danmaku.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	for _, x := range l {
		if x.Title != by.Anime {
			continue
		}
		eps, err := cl.EpisodesOf(ctx, x.Bangumi)
		if err != nil {
			if errors.Is(err, danmaku.ErrNotFound) {
				continue
			}
			return nil, err
		}
		if e := danmaku.PickEpisode(eps, title, number); e != nil {
			return e, nil
		}
	}
	return nil, nil
}

func dmError(err error) string {
	switch {
	case errors.Is(err, danmaku.ErrBusy):
		return i18n.T("svc.err.danmakuBusy")
	case errors.Is(err, danmaku.ErrToken):
		return i18n.T("svc.err.danmakuToken")
	case errors.Is(err, danmaku.ErrAnswer), errors.Is(err, danmaku.ErrNotFound):
		return i18n.T("svc.err.danmakuAnswer")
	}
	return i18n.T("svc.err.danmakuReach")
}

// dmTrim keeps the newest 300 episodes on the disk.
func (a *AppAPI) dmTrim() {
	es, _ := os.ReadDir(a.dmDir())
	type f struct {
		p  string
		at time.Time
	}
	var l []f
	for _, e := range es {
		if e.Name() == "picks.json" || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if fi, err := e.Info(); err == nil {
			l = append(l, f{filepath.Join(a.dmDir(), e.Name()), fi.ModTime()})
		}
	}
	for len(l) > 300 {
		old := 0
		for i := range l {
			if l[i].at.Before(l[old].at) {
				old = i
			}
		}
		_ = os.Remove(l[old].p)
		l = append(l[:old], l[old+1:]...)
	}
}

func (a *AppAPI) dmFromFile(gen int, file string) error {
	fi, err := os.Stat(file)
	if err != nil {
		return err
	}
	if fi.Size() > 64<<20 {
		return danmaku.ErrAnswer
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	l, err := danmaku.ParseXML(b)
	if err != nil {
		return err
	}
	if len(l) == 0 {
		return danmaku.ErrAnswer
	}
	a.dmSet(gen, func(sv *dmService) {
		sv.list = l
		sv.st.Phase, sv.st.Error = "ready", ""
		sv.st.Anime, sv.st.Episode, sv.st.File = "", "", filepath.Base(file)
		sv.st.Count = len(l)
		sv.st.Rev++
	})
	return nil
}

/* ---------- RPCs ---------- */

// DanmakuGet returns the state.
func (a *AppAPI) DanmakuGet() DanmakuState {
	dmSvc.mu.Lock()
	defer dmSvc.mu.Unlock()
	return a.dmFill(dmSvc.st)
}

// DanmakuComments returns the playing film's comments, sorted by time.
func (a *AppAPI) DanmakuComments() []danmaku.Comment {
	dmSvc.mu.Lock()
	defer dmSvc.mu.Unlock()
	if dmSvc.list == nil {
		return []danmaku.Comment{}
	}
	return dmSvc.list
}

// DanmakuSetOn switches 弹幕 on or off.
func (a *AppAPI) DanmakuSetOn(on bool) error {
	err := a.store.Update(func(st *store.State) { st.Settings.DanmakuOff = !on })
	a.settingsChanged("")
	dmSvc.mu.Lock()
	need := on && len(dmSvc.list) == 0
	dmSvc.mu.Unlock()
	if need {
		a.dmStart(false)
	}
	a.dmEmit()
	return err
}

// DanmakuSetStyle changes how they look.
func (a *AppAPI) DanmakuSetStyle(s store.DanmakuStyle) error {
	err := a.store.Update(func(st *store.State) { st.Settings.Danmaku = s.Normalized() })
	a.settingsChanged("")
	a.dmEmit()
	return err
}

// DanmakuSetServer checks an address by a search and keeps it ("" removes
// it). What plays gets its comments at once.
func (a *AppAPI) DanmakuSetServer(addr string) error {
	clean := danmaku.CleanServer(addr)
	if strings.TrimSpace(addr) != "" {
		if clean == "" {
			return errors.New(i18n.T("svc.err.danmakuAddress"))
		}
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		// A server that answers knows how to search; whether it finds
		// anything doesn't matter.
		if _, err := (danmaku.Client{Base: clean}).Search(ctx, "三体"); err != nil && !errors.Is(err, danmaku.ErrBusy) {
			return errors.New(dmError(err))
		}
	}
	err := a.store.Update(func(st *store.State) {
		st.Settings.DanmakuServer = clean
		if clean != "" {
			st.Settings.DanmakuOff = false
		}
	})
	a.settingsChanged("")
	dmSvc.mu.Lock()
	if dmSvc.st.File == "" {
		dmSvc.list = nil
		dmSvc.st.Rev++
		dmSvc.st.Count, dmSvc.st.Anime, dmSvc.st.Episode = 0, "", ""
	}
	fromFile := dmSvc.st.File != ""
	dmSvc.mu.Unlock()
	if !fromFile {
		a.dmStart(false)
	}
	a.dmEmit()
	return err
}

// DanmakuReload asks the server again.
func (a *AppAPI) DanmakuReload() { a.dmStart(true) }

// DanmakuSetOffset shifts the film's comments (positive: later).
func (a *AppAPI) DanmakuSetOffset(ms int) {
	ms = min(600_000, max(-600_000, ms))
	dmSvc.mu.Lock()
	dmSvc.st.OffsetMs = ms
	f := dmSvc.film
	dmSvc.mu.Unlock()
	if f.key != "" {
		a.dmSavePicks(func(m map[string]dmPick) {
			p := m[f.key]
			p.OffsetMs, p.At = ms, time.Now().UnixMilli()
			m[f.key] = p
		})
	}
	a.dmEmit()
}

// DanmakuSearch looks for titles (换一个).
func (a *AppAPI) DanmakuSearch(query string) ([]danmaku.Anime, error) {
	cl, ok := a.dmClient()
	if query = strings.TrimSpace(query); !ok || query == "" {
		return []danmaku.Anime{}, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	l, err := cl.Search(ctx, query)
	if err != nil {
		if errors.Is(err, danmaku.ErrNotFound) {
			return []danmaku.Anime{}, nil
		}
		return nil, errors.New(dmError(err))
	}
	dmSvc.mu.Lock()
	dmSvc.query, dmSvc.found = query, map[string]danmaku.Anime{}
	for _, x := range l {
		dmSvc.found[x.Bangumi] = x
	}
	dmSvc.mu.Unlock()
	return l, nil
}

// DanmakuEpisodes is a found title's episodes, with the one that plays.
type DanmakuEpisodes struct {
	List    []danmaku.Episode `json:"list"`
	Current int64             `json:"current"`
}

// DanmakuEpisodesOf lists the episodes of a title found.
func (a *AppAPI) DanmakuEpisodesOf(bangumi string) (DanmakuEpisodes, error) {
	out := DanmakuEpisodes{List: []danmaku.Episode{}}
	cl, ok := a.dmClient()
	if !ok {
		return out, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	l, err := cl.EpisodesOf(ctx, bangumi)
	if err != nil {
		return out, errors.New(dmError(err))
	}
	out.List = l
	dmSvc.mu.Lock()
	n := dmSvc.film.episode
	dmSvc.mu.Unlock()
	if e := danmaku.PickEpisode(l, "", n); e != nil {
		out.Current = e.ID
	}
	return out, nil
}

// DanmakuPick takes an episode of a title found for the playing film; the
// show's other episodes then come from the same title.
func (a *AppAPI) DanmakuPick(bangumi string, e danmaku.Episode) {
	dmSvc.mu.Lock()
	an, ok := dmSvc.found[bangumi]
	q, f := dmSvc.query, dmSvc.film
	dmSvc.mu.Unlock()
	if !ok || f.key == "" || e.ID == 0 {
		return
	}
	now := time.Now().UnixMilli()
	a.dmSavePicks(func(m map[string]dmPick) {
		m[f.key] = dmPick{Query: q, Anime: an.Title, Episode: e.Title, EpisodeID: e.ID, At: now}
		if f.show != "" {
			m[f.show] = dmPick{Query: q, Anime: an.Title, At: now}
		}
	})
	a.dmStart(true)
}

// DanmakuOpenFile has the user pick an XML file for the playing film.
func (a *AppAPI) DanmakuOpenFile() error {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   i18n.T("dialog.openDanmaku.title"),
		Filters: []mygo.FileFilter{{Name: i18n.T("dialog.openDanmaku.filter"), Extensions: []string{"xml"}}},
	})
	if err != nil || len(paths) == 0 {
		return nil
	}
	return a.danmakuUseFile(paths[0])
}

func (a *AppAPI) danmakuUseFile(file string) error {
	dmSvc.mu.Lock()
	dmSvc.gen++
	gen, f := dmSvc.gen, dmSvc.film
	if dmSvc.cancel != nil {
		dmSvc.cancel()
		dmSvc.cancel = nil
	}
	dmSvc.mu.Unlock()
	if f.key == "" {
		return nil
	}
	if err := a.dmFromFile(gen, file); err != nil {
		a.dmStart(false) // back to what it had
		return errors.New(i18n.T("svc.err.danmakuFile"))
	}
	a.dmSavePicks(func(m map[string]dmPick) {
		m[f.key] = dmPick{File: file, At: time.Now().UnixMilli()}
	})
	if a.store.Snapshot().Settings.DanmakuOff {
		return a.DanmakuSetOn(true)
	}
	return nil
}
