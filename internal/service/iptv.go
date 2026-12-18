package service

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/iptv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
)

// 电视直播: IPTV playlists, guides, favourites and live playback.

var (
	// iptvMgr is the active account's (nil until used); iptvMu guards it.
	iptvMu  sync.Mutex
	iptvMgr *iptv.Manager

	// IptvChangedEvent tells every window that sources, channels or guides
	// changed (a refresh finished, a favourite was set).
	IptvChangedEvent = mygo.NewEvent[int64]("myplayergo:iptv-changed")
)

func (a *AppAPI) iptv() *iptv.Manager {
	iptvMu.Lock()
	defer iptvMu.Unlock()
	if iptvMgr == nil {
		iptvMgr = iptv.NewManager(filepath.Join(a.store.AccountDir(), "iptv"))
		iptvMgr.OnChange = func() { IptvChangedEvent.Broadcast(time.Now().UnixMilli()) }
	}
	return iptvMgr
}

// iptvRetarget drops the playlists of the account switched from; the
// active account's load on first use.
func (a *AppAPI) iptvRetarget() {
	iptvMu.Lock()
	iptvMgr = nil
	iptvMu.Unlock()
	IptvChangedEvent.Broadcast(time.Now().UnixMilli())
}

// nowPlayingDur is the mini player's length: none for a live channel (its
// HLS window is not a timeline).
func nowPlayingDur(s mpv.LiveSnapshot) float64 {
	if s.Live {
		return 0
	}
	return s.Duration
}

// IptvData is everything the 电视直播 page shows.
type IptvData struct {
	Sources   []iptv.Source      `json:"sources"`
	Channels  []iptv.ChannelView `json:"channels"`
	Favorites []string           `json:"favorites"`
	Recent    []string           `json:"recent"`
	Busy      []string           `json:"busy"`
}

// IptvGetData lists the sources and channels with what is on now and next;
// playlists and guides past their refresh time reload in the background.
func (a *AppAPI) IptvGetData() IptvData {
	m := a.iptv()
	m.RefreshStale()
	st := m.Snapshot()
	return IptvData{Sources: st.Sources, Channels: m.Channels(), Favorites: st.Favorites, Recent: st.Recent, Busy: m.Busy()}
}

// IptvSaveSource adds (no id) or edits a playlist and loads it. An edited
// playlist that fails to load is kept (with its error) so it can be fixed;
// a new one is not added.
func (a *AppAPI) IptvSaveSource(src iptv.Source) (iptv.Source, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	out, err := a.iptv().SaveSource(ctx, src)
	if err != nil {
		return out, errors.New(i18n.T("iptv.err.load", err))
	}
	return out, nil
}

// IptvRemoveSource deletes a playlist and what was kept of it.
func (a *AppAPI) IptvRemoveSource(id string) error { return a.iptv().RemoveSource(id) }

// IptvRefresh reloads a playlist and its guide ("" = all).
func (a *AppAPI) IptvRefresh(id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	if err := a.iptv().Refresh(ctx, id, true); err != nil {
		return errors.New(i18n.T("iptv.err.load", err))
	}
	return nil
}

// IptvSetFavorite adds or removes a favourite channel.
func (a *AppAPI) IptvSetFavorite(id string, on bool) ([]string, error) {
	list, err := a.iptv().SetFavorite(id, on)
	IptvChangedEvent.Broadcast(time.Now().UnixMilli())
	return list, err
}

// IptvChannelInfo is one channel with what is on (the player's live bar).
func (a *AppAPI) IptvChannelInfo(id string) (iptv.ChannelView, error) {
	v, ok := a.iptv().View(id)
	if !ok {
		return v, errors.New(i18n.T("iptv.err.noChannel"))
	}
	return v, nil
}

// IptvGuide lists a channel's programmes from the one on now (at most n).
func (a *AppAPI) IptvGuide(id string, n int) []iptv.Programme {
	return a.iptv().Guide(id, time.Now().UnixMilli(), n)
}

// IptvPlay plays a channel. group is the list it was picked in, which
// channel up/down steps through: "" all, "fav:", "recent:", or
// "grp:<sourceId>\x00<group>".
func (a *AppAPI) IptvPlay(id, group string) (mpv.LiveSnapshot, error) {
	c, ok := a.iptv().Channel(id)
	if !ok {
		return mpv.LiveSnapshot{}, errors.New(i18n.T("iptv.err.noChannel"))
	}
	return a.playChannel(c, group)
}

func (a *AppAPI) playChannel(c iptv.Channel, group string) (mpv.LiveSnapshot, error) {
	liveReset() // a channel picked (again) starts with a fresh count
	snap, err := a.PlayMedia(mpv.PlayRequest{
		Path:        c.URL,
		DisplayPath: c.URL,
		Title:       c.Name,
		Live:        true,
		ChannelID:   c.ID,
		UserAgent:   c.UserAgent,
		Referrer:    c.Referrer,
	})
	if err == nil {
		a.iptv().MarkWatched(c.ID, group)
	}
	return snap, err
}

// IptvContextChannels lists the channels of the list the playing channel
// was picked in (the player's channel card).
func (a *AppAPI) IptvContextChannels() []iptv.ChannelView { return a.iptv().ContextViews() }

// IptvPlayAdjacent switches the player to the next (1) or previous (-1)
// channel of the list the current one was picked in.
func (a *AppAPI) IptvPlayAdjacent(dir int) (iptv.Channel, error) {
	cur := a.mpv.CurrentRequest().ChannelID
	if dir == 0 {
		dir = 1
	}
	c, ok := a.iptv().Adjacent(cur, dir)
	if !ok {
		return iptv.Channel{}, errors.New(i18n.T("iptv.err.noChannel"))
	}
	_, err := a.playChannel(c, iptv.KeepContext)
	return c, err
}

// IptvPlayNumber switches to the channel with that number (typed digits).
func (a *AppAPI) IptvPlayNumber(n int) (iptv.Channel, error) {
	c, ok := a.iptv().ByNumber(n)
	if !ok {
		return iptv.Channel{}, errors.New(i18n.T("iptv.err.noNumber", n))
	}
	_, err := a.playChannel(c, iptv.KeepContext)
	return c, err
}

// IptvLogoTone says how a channel logo's ink reads ("light", "dark",
// "opaque", "mixed"; "" unknown), so the page picks the tile behind it.
// The page asks once per logo and keeps the answer.
func (a *AppAPI) IptvLogoTone(url string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return iptv.LogoTone(ctx, url, "")
}

/* ---------- Config export / import ---------- */

// iptvExport is the "iptv" part of an exported config.
type iptvExport struct {
	Iptv *iptv.State `json:"iptv,omitempty"`
}

// iptvForExport is what a config export carries of 电视直播: the sources as
// typed, favourites, recent channels.
func (a *AppAPI) iptvForExport() *iptv.State {
	st := a.iptv().ExportState()
	return &st
}

// importIptvConfig applies an exported config's "iptv" part; a config
// without one (an older export) leaves 电视直播 as it is.
func (a *AppAPI) importIptvConfig(raw []byte) {
	var in iptvExport
	if json.Unmarshal(raw, &in) != nil || in.Iptv == nil {
		return
	}
	a.iptv().ImportState(*in.Iptv)
}

/* ---------- Live reconnect ---------- */

// A live channel whose stream drops (an error, the stream ending, or a
// stall) is opened again with growing pauses. The pages see a loading
// player and the live bar says 正在重新连接; after liveMaxTries the player
// shows the error and the live bar a retry button.

const (
	liveMaxTries = 8
	// A stream buffering this long without a frame is reopened.
	liveStall = 20 * time.Second
	// A reopen that hasn't played after this counts as failed.
	liveLoadTimeout = 30 * time.Second
	// After playing this long, a new drop starts the count again.
	liveSteady = 30 * time.Second
)

var liveDelays = []time.Duration{time.Second, 2 * time.Second, 3 * time.Second, 5 * time.Second, 8 * time.Second, 12 * time.Second, 15 * time.Second, 15 * time.Second}

// IptvLiveState is the live channel's reconnect state.
type IptvLiveState struct {
	ChannelID string `json:"channelId"`
	// State: "" playing, "reconnecting", "failed".
	State   string `json:"state"`
	Attempt int    `json:"attempt"`
	Max     int    `json:"max"`
	// Seq orders the events (a page keeps the newest).
	Seq int `json:"seq"`
}

// IptvLiveEvent tells the player pages the reconnect state.
var IptvLiveEvent = mygo.NewEvent[IptvLiveState]("myplayergo:iptv-live")

var live struct {
	mu sync.Mutex
	st IptvLiveState
	// phase of a reconnect: "wait" (pause before it), "open" (mpv being
	// told), "load" (mpv opening), "" none.
	phase string
	// gen changes with every channel and step; a stale timer sees it.
	gen         int
	steadySince time.Time
	stallSince  time.Time
	// played: the channel has shown a picture since it was picked (one
	// that never did gets two quick tries, then mpv's own error).
	played  bool
	lastErr string
	// prevPos: the last position seen; a small step forward is playback
	// (a sign of life even if the first-frame flag were missed).
	prevPos float64
}

// liveStateLocked is the state to send, with its order. live.mu held.
func liveStateLocked() IptvLiveState {
	st := live.st
	st.Seq = live.gen
	return st
}

func liveBroadcast(st IptvLiveState) { IptvLiveEvent.Broadcast(st) }

// liveReset forgets the reconnect state (the user picked a channel).
func liveReset() {
	live.mu.Lock()
	had := live.st.State != ""
	live.gen++
	live.st = IptvLiveState{}
	live.phase = ""
	live.steadySince, live.stallSince = time.Time{}, time.Time{}
	live.played, live.lastErr = false, ""
	live.prevPos = -1
	st := liveStateLocked()
	live.mu.Unlock()
	if had {
		liveBroadcast(st)
	}
}

// liveObserve watches every player state of a live channel and starts
// reconnects; it returns the state as the pages should see it.
func (a *AppAPI) liveObserve(s mpv.LiveSnapshot) mpv.LiveSnapshot {
	live.mu.Lock()
	before := live.st
	if !s.Live || !s.Running || s.ChannelID == "" {
		if live.st.ChannelID != "" {
			live.gen++
			live.st = IptvLiveState{}
			live.phase = ""
		}
		changed, st := live.st != before, liveStateLocked()
		live.mu.Unlock()
		if changed {
			liveBroadcast(st)
		}
		return s
	}
	if s.ChannelID != live.st.ChannelID {
		live.gen++
		live.st = IptvLiveState{ChannelID: s.ChannelID, Max: liveMaxTries}
		live.phase = ""
		live.steadySince, live.stallSince = time.Time{}, time.Time{}
		live.played, live.lastErr = false, ""
		live.prevPos = -1
	}
	dropped := s.Error != "" || s.EOF
	step := s.TimePos - live.prevPos
	progressed := live.prevPos >= 0 && step > 0.01 && step < 5
	live.prevPos = s.TimePos
	healthy := !dropped && !s.Buffering && (!s.Loading || progressed)
	if healthy && live.steadySince.IsZero() {
		live.steadySince = time.Now()
	}
	if healthy {
		live.played = true
	}
	if s.Error != "" {
		live.lastErr = s.Error
	}
	if !s.Buffering || s.Loading || dropped {
		live.stallSince = time.Time{}
	}
	switch {
	case healthy && (live.phase != "" || live.st.State != ""):
		// Back on air (a reconnect worked, or ffmpeg's own did).
		live.gen++
		live.phase = ""
		live.st.State = ""
	case dropped && live.st.State != "failed" && (live.phase == "" || live.phase == "load"):
		a.liveScheduleLocked(false)
	case s.Buffering && !s.Loading && !dropped && live.phase == "" && live.stallSince.IsZero():
		live.stallSince = time.Now()
		g, ch := live.gen, live.st.ChannelID
		time.AfterFunc(liveStall, func() { a.liveStallCheck(ch, g) })
	}
	switch {
	case live.st.State == "reconnecting":
		s.Error, s.EOF, s.Loading = "", false, true
	case live.st.State == "failed":
		s.Error, s.Loading = i18n.T("iptv.err.signalLost"), false
		if !live.played && live.lastErr != "" {
			s.Error = live.lastErr
		}
	}
	changed, st := live.st != before, liveStateLocked()
	live.mu.Unlock()
	if changed {
		liveBroadcast(st)
	}
	return s
}

// liveScheduleLocked plans the next reconnect (now: at once, a retry the
// user asked for). live.mu held.
func (a *AppAPI) liveScheduleLocked(now bool) {
	if !live.steadySince.IsZero() && time.Since(live.steadySince) > liveSteady {
		live.st.Attempt = 0
	}
	live.steadySince = time.Time{}
	live.gen++
	live.st.Max = liveMaxTries
	if !live.played && !now {
		live.st.Max = 2
	}
	if live.st.Attempt >= live.st.Max {
		live.st.State = "failed"
		live.phase = ""
	} else {
		d := liveDelays[min(live.st.Attempt, len(liveDelays)-1)]
		if now {
			d = 0
		}
		live.st.Attempt++
		live.st.State = "reconnecting"
		live.phase = "wait"
		g, ch := live.gen, live.st.ChannelID
		time.AfterFunc(d, func() { a.liveReconnect(ch, g) })
	}
	st := liveStateLocked()
	go func() {
		liveBroadcast(st)
		a.livePush()
	}()
}

// livePush sends the pages the player state as liveObserve shapes it.
func (a *AppAPI) livePush() { a.onMpvState(a.mpv.Snapshot(), false) }

func (a *AppAPI) liveStallCheck(ch string, g int) {
	s := a.mpv.Snapshot()
	live.mu.Lock()
	defer live.mu.Unlock()
	if live.gen != g || live.st.ChannelID != ch || live.phase != "" || live.stallSince.IsZero() {
		return
	}
	if s.Live && s.ChannelID == ch && s.Buffering && !s.Loading && time.Since(live.stallSince) >= liveStall-time.Second {
		live.stallSince = time.Time{}
		a.liveScheduleLocked(false)
	}
}

// liveReconnect opens the channel again in the running player (without
// raising its window, unlike PlayMedia).
func (a *AppAPI) liveReconnect(ch string, g int) {
	live.mu.Lock()
	if live.gen != g || live.st.ChannelID != ch {
		live.mu.Unlock()
		return
	}
	live.phase = "open"
	live.mu.Unlock()

	req := a.mpv.CurrentRequest()
	ps := a.playerShell()
	ps.mu.Lock()
	host := ps.host
	ps.mu.Unlock()
	var err error
	if req.Live && req.ChannelID == ch && host != nil && a.mpv.Snapshot().Running {
		req.StartSec = 0
		_, err = a.mpv.Launch(req, host.HWND())
	} else {
		err = errors.New("player gone")
	}

	live.mu.Lock()
	defer live.mu.Unlock()
	if live.gen != g || live.st.ChannelID != ch {
		return
	}
	if err != nil {
		live.phase = "load"
		a.liveScheduleLocked(false)
		return
	}
	live.phase = "load"
	time.AfterFunc(liveLoadTimeout, func() {
		live.mu.Lock()
		defer live.mu.Unlock()
		if live.gen == g && live.phase == "load" {
			a.liveScheduleLocked(false)
		}
	})
}

// IptvLiveState reports the live channel's reconnect state (a player page
// that just loaded).
func (a *AppAPI) IptvLiveState() IptvLiveState {
	live.mu.Lock()
	defer live.mu.Unlock()
	return liveStateLocked()
}

// IptvLiveRetry reconnects at once, with a fresh count (the live bar's
// retry button after the reconnects gave up).
func (a *AppAPI) IptvLiveRetry() error {
	s := a.mpv.Snapshot()
	if !s.Live || s.ChannelID == "" {
		return errors.New(i18n.T("iptv.err.noChannel"))
	}
	live.mu.Lock()
	if live.st.ChannelID != s.ChannelID {
		live.st = IptvLiveState{ChannelID: s.ChannelID, Max: liveMaxTries}
	}
	live.st.Attempt = 0
	live.steadySince = time.Time{}
	a.liveScheduleLocked(true)
	live.mu.Unlock()
	return nil
}

// IptvPickPlaylistFile asks for a local M3U file.
func (a *AppAPI) IptvPickPlaylistFile() (string, error) {
	a.mu.Lock()
	mw := a.mainWin
	a.mu.Unlock()
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: mw,
		Title:  i18n.T("iptv.dialog.pickTitle"),
		Filters: []mygo.FileFilter{
			{Name: i18n.T("iptv.dialog.filter"), Extensions: []string{"m3u", "m3u8", "txt"}},
			{Name: i18n.T("dialog.openMedia.filterAny"), Extensions: []string{"*"}},
		},
	})
	if err != nil || len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}
