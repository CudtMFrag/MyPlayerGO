package service

import (
	"sync"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/skip"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

/*
 * 跳过片头 / 跳过片尾 for episodes (films never get it). When a file
 * starts, the player is told the episode's intro, recap, outro and preview,
 * from the media server's marks (Jellyfin / Emby) and the file's chapters
 * (package skip). The player pages draw the 跳过 button and do the
 * skipping. There are no manual per-season rules and no audio analysis.
 */

// SkipPrefs are the settings the player pages need.
type SkipPrefs struct {
	AutoIntro bool `json:"autoIntro"`
	AutoOutro bool `json:"autoOutro"`
	// Next: the outro's button plays the next episode when one is queued.
	Next bool `json:"next"`
}

// SkipInfo is what the player pages know about the playing file.
type SkipInfo struct {
	// Path is mpv's path the info is for.
	Path    string `json:"path"`
	Episode bool   `json:"episode"`
	// Segments: the merged intro / recap / outro / preview.
	Segments []skip.Segment `json:"segments"`
	HasNext  bool           `json:"hasNext"`
	Prefs    SkipPrefs      `json:"prefs"`
}

// SkipInfoEvent tells the player pages the playing file's skip info.
var SkipInfoEvent = mygo.NewEvent[SkipInfo]("myplayergo:skip-info")

// episodeCtx is what was worked out about the playing file once (whether
// it is an episode, the server's marks); the segments are merged from it
// on every change.
type episodeCtx struct {
	path    string
	episode bool
	server  []skip.Segment
}

type skipService struct {
	mu       sync.Mutex
	gen      int
	ctx      episodeCtx
	resolved string // path whose identity is worked out (or being)
	chapN    int
	hasDur   bool
	chapters []skip.Chapter
	dur      float64
	info     SkipInfo
}

var skipSvc = &skipService{}

func (a *AppAPI) skipper() *skipService { return skipSvc }

func (a *AppAPI) skipPrefs() SkipPrefs {
	st := a.store.Snapshot().Settings
	return SkipPrefs{AutoIntro: st.SkipAutoIntro, AutoOutro: st.SkipAutoOutro, Next: st.SkipNext}
}

// skipObserve follows the player's state: a new file (or its chapters and
// length arriving) works out the episode's segments.
func (a *AppAPI) skipObserve(s mpv.LiveSnapshot) {
	sv := a.skipper()
	path := s.Path
	if !s.Running || s.Live || s.Audio || s.DiscMenuMode || s.Error != "" {
		path = ""
	}
	ready := path != "" && !s.Loading && s.Duration > 0
	sv.mu.Lock()
	if !ready {
		if path == "" && sv.resolved != "" {
			sv.resolved, sv.ctx, sv.info = "", episodeCtx{}, SkipInfo{}
			sv.gen++
		}
		sv.mu.Unlock()
		return
	}
	newFile := path != sv.resolved
	changed := newFile || len(s.Chapters) != sv.chapN || !sv.hasDur
	if !changed {
		sv.mu.Unlock()
		return
	}
	sv.chapN, sv.hasDur, sv.dur = len(s.Chapters), true, s.Duration
	sv.chapters = sv.chapters[:0]
	for _, c := range s.Chapters {
		sv.chapters = append(sv.chapters, skip.Chapter{Title: c.Title, Time: c.Time})
	}
	if newFile {
		sv.resolved = path
		sv.gen++
		sv.ctx = episodeCtx{path: path}
		g := sv.gen
		sv.mu.Unlock()
		req := a.mpv.CurrentRequest()
		go a.skipResolve(g, path, req)
		return
	}
	sv.mu.Unlock()
	a.skipRefresh()
}

// skipResolve works out whether the playing file is an episode and the
// server's marks, then publishes the segments.
func (a *AppAPI) skipResolve(gen int, path string, req mpv.PlayRequest) {
	sv := a.skipper()
	ctx := episodeCtx{path: path}
	srv, hasSrv := a.serverByID(req.ServerID)
	display := req.DisplayPath
	if display == "" {
		display = req.Path
	}
	switch {
	case req.BlurayMenu || req.HasBlurayMenu || len(req.DiscTitles) > 0 || req.Live:
		// Discs and channels: nothing.
	case hasSrv && (srv.Protocol == "Jellyfin" || srv.Protocol == "Emby") && req.ReportItemID != "":
		ep, err := vfs.MediaServerEpisodeSkip(srv, req.ReportItemID)
		if err == nil && ep.Type == "Episode" {
			ctx.episode = true
			for _, s := range ep.Segments {
				ctx.server = append(ctx.server, skip.Segment{Kind: s.Type, Start: s.Start, End: s.End, Source: skip.SrcServer})
			}
		}
	default:
		ctx.episode = a.localEpisode(req.ServerID, display)
	}
	sv.mu.Lock()
	if gen != sv.gen {
		sv.mu.Unlock()
		return
	}
	sv.ctx = ctx
	sv.mu.Unlock()
	a.skipRefresh()
}

// localEpisode: whether a file on this PC or a share is an episode (its
// match says so, or its name: S01E02, 第3集, "Show - 05").
func (a *AppAPI) localEpisode(serverID, display string) bool {
	g := scrape.ParsePath(display)
	episode := g.Kind == "tv" && g.Episode > 0
	if m, ok := a.meta().store.Get(serverID + "|" + display); ok && m.Kind != "" {
		episode = m.Kind == "tv" && m.Episode > 0
	}
	return episode
}

// skipRefresh merges the segments of the playing file and tells the pages.
func (a *AppAPI) skipRefresh() {
	sv := a.skipper()
	prefs := a.skipPrefs()
	sv.mu.Lock()
	ctx := sv.ctx
	dur := sv.dur
	chs := append([]skip.Chapter(nil), sv.chapters...)
	sv.mu.Unlock()
	info := SkipInfo{Path: ctx.path, Episode: ctx.episode, Segments: []skip.Segment{}, Prefs: prefs, HasNext: queueHasNext()}
	if ctx.episode {
		info.Segments = skip.Merge(dur, ctx.server, skip.FromChapters(chs, dur))
	}
	sv.mu.Lock()
	if ctx.path != sv.ctx.path {
		sv.mu.Unlock()
		return
	}
	sv.info = info
	sv.mu.Unlock()
	for _, w := range a.playerWindows() {
		_ = SkipInfoEvent.Emit(w, info)
	}
}

/* ---------- RPCs of the player pages ---------- */

// SkipInfo returns the playing file's skip info.
func (a *AppAPI) SkipInfo() SkipInfo {
	sv := a.skipper()
	sv.mu.Lock()
	info := sv.info
	sv.mu.Unlock()
	info.HasNext = queueHasNext()
	info.Prefs = a.skipPrefs()
	if info.Segments == nil {
		info.Segments = []skip.Segment{}
	}
	return info
}

// SkipPlayNext plays the next episode of the queue (the outro's 下一集);
// false when there is none.
func (a *AppAPI) SkipPlayNext() bool {
	if !queueHasNext() {
		return false
	}
	return a.skipFile(1)
}
