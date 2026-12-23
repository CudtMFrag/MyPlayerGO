package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/winx"
)

// PlayerWindowState tells the player pages how their window is shown.
type PlayerWindowState struct {
	Fullscreen    bool `json:"fullscreen"`
	Transitioning bool `json:"transitioning,omitempty"`
	Maximized     bool `json:"maximized"`
	OnTop         bool `json:"onTop"`
	Focused       bool `json:"focused"`
}

var (
	MpvStateEvent     = mygo.NewEvent[mpv.LiveSnapshot]("myplayergo:mpv-state")
	PlayerWindowEvent = mygo.NewEvent[PlayerWindowState]("myplayergo:player-window")
)

// playerShell is MyPlayerGO's own player window: our page draws the title
// bar and the controls, and mpv renders the picture into a native surface
// between them (windowed), or under a transparent overlay page that draws
// the controls over the picture (full screen).
type playerShell struct {
	mu sync.Mutex
	// closing is open while a closed player window's mpv is being stopped
	// and its progress saved (off the UI thread).
	closing         chan struct{}
	win             *mygo.Window
	overlay         *mygo.Window
	host            *winx.VideoHost
	insets          winx.Insets
	onTop           bool
	fullscreen      bool
	fsTransition    bool
	fsTransitionGen int
	stopFS          func()
	lastWinState    PlayerWindowState
	hasWinState     bool
	showVideo       bool
	lastSaved       time.Time
	doneSaved       string // the file noted as watched, once it played far enough
	// popup is how the overlay window serves the windowed player as its
	// popup layer over the picture: "off", "passive" (shows tooltips and
	// the scrub preview, lets the mouse through) or "interactive" (a card).
	popup string
	// popupWant is what the page asked for last (kept through full screen,
	// so leaving it brings the layer back), popupSeq/hotSeq order the calls
	// (RPCs may arrive out of order), hot the parts of a passive layer that
	// take the mouse (the statistics panel), in the overlay's DIPs.
	popupWant        string
	popupSeq, hotSeq int64
	hot              []mygo.Rectangle
	// warmed is the file whose scrub previews are being prepared.
	warmed string
	// The curtain: going full screen (or maximised) and back changes the
	// picture's shape, and until mpv — another process — has drawn at the
	// new size (100-300 ms), Windows stretches its last frame to it: the
	// picture squashed, then snapped back. The picture is hidden over that
	// moment instead (curtainW/H: the size mpv must report).
	lastFS, lastMax    bool
	curtainOn          bool
	curtainGen         int
	curtainW, curtainH int32
}

// curtainIfReshaped hides the picture while mpv redraws, when the window
// just entered or left full screen or maximised and the picture's shape
// changed (not while the user drags an edge: that would flicker).
func (a *AppAPI) curtainIfReshaped(host *winx.VideoHost, ow, oh int32, fs, mx bool) {
	ps := a.playerShell()
	ps.mu.Lock()
	changed := fs != ps.lastFS || mx != ps.lastMax
	ps.lastFS, ps.lastMax = fs, mx
	show := ps.showVideo
	ps.mu.Unlock()
	nw, nh := host.Size()
	if !changed || !show || ow < 2 || oh < 2 || nw < 2 || nh < 2 {
		return
	}
	before, after := float64(ow)/float64(oh), float64(nw)/float64(nh)
	if math.Abs(before-after)/after < 0.015 {
		return
	}
	ps.mu.Lock()
	ps.curtainGen++
	g := ps.curtainGen
	ps.curtainOn, ps.curtainW, ps.curtainH = true, nw, nh
	ps.mu.Unlock()
	host.Hold()
	time.AfterFunc(800*time.Millisecond, func() { a.releaseCurtain(g) })
}

// onMpvOSD lifts the curtain once mpv draws at the picture's new size.
func (a *AppAPI) onMpvOSD(w, h int) {
	ps := a.playerShell()
	ps.mu.Lock()
	on, g, cw, ch := ps.curtainOn, ps.curtainGen, int(ps.curtainW), int(ps.curtainH)
	ps.mu.Unlock()
	if on && abs(w-cw) <= 2 && abs(h-ch) <= 2 {
		// mpv reports the size as it reconfigures; its first frame at it
		// follows within a frame or two.
		time.AfterFunc(70*time.Millisecond, func() { a.releaseCurtain(g) })
	}
}

func (a *AppAPI) releaseCurtain(g int) {
	ps := a.playerShell()
	ps.mu.Lock()
	if !ps.curtainOn || g != ps.curtainGen {
		ps.mu.Unlock()
		return
	}
	ps.curtainOn = false
	host := ps.host
	ps.mu.Unlock()
	if host != nil {
		host.Release()
	}
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func (a *AppAPI) playerShell() *playerShell {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.player == nil {
		a.player = &playerShell{insets: winx.Insets{Top: 52, Bottom: 112}}
	}
	return a.player
}

// ensurePlayerWindow returns the live player window, creating it (and its
// video surface and hidden full-screen overlay) when needed.
func (a *AppAPI) ensurePlayerWindow(title string) (*mygo.Window, *winx.VideoHost, error) {
	ps := a.playerShell()
	// A player window that just closed finishes stopping mpv in the
	// background: a new one waits for that, or the old Stop would end it.
	ps.mu.Lock()
	closing := ps.closing
	ps.mu.Unlock()
	if closing != nil {
		select {
		case <-closing:
		case <-time.After(3 * time.Second):
		}
	}
	ps.mu.Lock()
	if ps.win != nil && !ps.win.IsDestroyed() && ps.host != nil {
		w, h := ps.win, ps.host
		ps.mu.Unlock()
		w.SetTitle(windowTitle(title))
		if w.IsMinimized() {
			w.Restore()
		}
		w.Show()
		w.Focus()
		return w, h, nil
	}
	ps.mu.Unlock()

	w := mygo.NewWindow(mygo.WindowOptions{
		Title:           windowTitle(title),
		URL:             playerPageURL,
		Width:           1280,
		Height:          780,
		MinWidth:        760,
		MinHeight:       460,
		TitleBarStyle:   mygo.TitleBarHidden,
		TitleBarHeight:  playerTitleBarHeight,
		BackgroundColor: "#0b0b0d",
		StateKey:        "player",
	})
	// Windows' own caption buttons (with Windows 11's snap layouts), dark to
	// match the player's bar whatever the system theme.
	w.SetWindowButtonsTheme(mygo.ThemeDark)

	var host *winx.VideoHost
	var herr error
	mygo.RunOnMain(func() {
		host, herr = winx.NewVideoHost(w.NativeHandle())
	})
	if herr != nil {
		w.Close()
		return nil, nil, herr
	}

	var overlay *mygo.Window
	if playerNeedsOverlay {
		overlay = mygo.NewWindow(mygo.WindowOptions{
			Title:           "MyPlayerGO",
			URL:             "/?mode=overlay",
			Parent:          w,
			Frameless:       true,
			Transparent:     true,
			SkipTaskbar:     true,
			DisableResize:   true,
			DisableShadow:   true,
			Hidden:          true,
			BackgroundColor: "#00000000",
		})
	}

	ps.mu.Lock()
	ps.win = w
	ps.host = host
	ps.overlay = overlay
	ps.fullscreen = false
	ps.fsTransition = false
	ps.hasWinState = false
	ps.showVideo = false
	ps.lastFS, ps.lastMax, ps.curtainOn = false, false, false
	ps.popup, ps.popupWant, ps.hot = "", "", nil
	in := ps.insets
	ps.mu.Unlock()
	host.SetInsets(in)
	if !playerNeedsOverlay {
		stopFS := winx.ObserveFullScreen(w.NativeHandle(), a.onPlayerFullscreenPhase)
		ps.mu.Lock()
		ps.stopFS = stopFS
		ps.mu.Unlock()
	}
	a.setupThumbBar(w)

	w.OnResize(func() {
		// Lay the picture out for the state the window is entering on its
		// first resize (full screen: edge to edge; windowed: between the
		// bars), rather than once with the old insets and again when the
		// full-screen event comes: that second layout was the jump.
		ps.mu.Lock()
		in := ps.insets
		trans := ps.fsTransition
		fsTarget := ps.fullscreen
		ps.mu.Unlock()
		fs, mx := w.IsFullScreen(), w.IsMaximized()
		if trans {
			fs = fsTarget
		}
		ow, oh := host.Size()
		if fs {
			host.SetInsets(winx.Insets{})
		} else {
			host.SetInsets(in)
		}
		if playerNeedsCurtain {
			a.curtainIfReshaped(host, ow, oh, fs, mx)
		}
		a.placePopupLayer()
		a.emitPlayerWindowState()
	})
	w.OnMove(func() { a.placePopupLayer() })
	w.OnMinimize(func() { a.hidePopupLayer() })
	w.OnRestore(func() { a.applyPopupLayer() })
	w.OnMaximize(func() { a.emitPlayerWindowState() })
	w.OnUnmaximize(func() { a.emitPlayerWindowState() })
	w.OnEnterFullScreen(func() { a.onPlayerFullscreen(true) })
	w.OnLeaveFullScreen(func() { a.onPlayerFullscreen(false) })
	w.OnFocus(func() { a.emitPlayerWindowState() })
	w.OnBlur(func() { a.emitPlayerWindowState() })
	w.OnClosed(func() { a.onPlayerClosed(w) })
	dropHandler := func(e *mygo.FileDropEvent) {
		if len(e.Paths) == 0 {
			return
		}
		p := e.Paths[0]
		switch strings.ToLower(filepath.Ext(p)) {
		case ".ass", ".ssa", ".srt", ".vtt", ".sup", ".sub", ".idx":
			go func() { _ = a.mpv.AddSubtitle(p) }()
		default:
			go func() {
				_, _ = a.PlayMedia(mpv.PlayRequest{Path: p, ServerID: "local", MediaID: "file:" + p})
			}()
		}
	}
	w.OnFileDrop(dropHandler)
	if overlay != nil {
		overlay.OnFileDrop(dropHandler)
	}
	return w, host, nil
}

// playerTitleBarHeight is the player page's top bar, which the caption
// buttons sit in.
const playerTitleBarHeight = 50

// PlayerPopupLayer shows the overlay window over the picture of the
// windowed player, so the player page can float things there (the picture
// is a native surface no page content can draw over): mode is "off",
// "passive" (display only, the mouse goes through) or "interactive".
func (a *AppAPI) PlayerPopupLayer(mode string) { a.PlayerPopupSet(mode, 0) }

// PlayerPopupSet is PlayerPopupLayer with the page's sequence number: a
// call older than the last one applied is dropped (an "interactive" that
// overtook the later "off" left the layer taking the mouse).
func (a *AppAPI) PlayerPopupSet(mode string, seq int64) {
	switch mode {
	case "passive", "interactive":
	default:
		mode = "off"
	}
	ps := a.playerShell()
	ps.mu.Lock()
	if seq > 0 {
		if seq < ps.popupSeq {
			ps.mu.Unlock()
			return
		}
		ps.popupSeq = seq
	}
	ps.popupWant = mode
	ps.mu.Unlock()
	a.applyPopupLayer()
}

// PlayerPopupHot sets the parts of the passive popup layer that take the
// mouse: the statistics panel, so its close button works.
func (a *AppAPI) PlayerPopupHot(rects []mygo.Rectangle, seq int64) {
	ps := a.playerShell()
	ps.mu.Lock()
	if seq > 0 {
		if seq < ps.hotSeq {
			ps.mu.Unlock()
			return
		}
		ps.hotSeq = seq
	}
	ps.hot = nil
	for _, r := range rects {
		if r.Width > 0 && r.Height > 0 {
			ps.hot = append(ps.hot, r)
		}
	}
	ps.mu.Unlock()
	a.applyPopupLayer()
}

// hidePopupLayer hides the layer (the window was minimised) but keeps what
// the page wants, for when it comes back.
func (a *AppAPI) hidePopupLayer() {
	ps := a.playerShell()
	ps.mu.Lock()
	overlay, prev, fs := ps.overlay, ps.popup, ps.fullscreen
	ps.popup = "off"
	ps.mu.Unlock()
	if fs || overlay == nil || overlay.IsDestroyed() || prev == "off" || prev == "" {
		return
	}
	overlay.Hide()
}

// applyPopupLayer brings the overlay window to what the page asked for.
func (a *AppAPI) applyPopupLayer() {
	ps := a.playerShell()
	ps.mu.Lock()
	win := ps.win
	ps.mu.Unlock()
	if win == nil || win.IsMinimized() {
		return
	}
	ps.mu.Lock()
	if ps.fullscreen || ps.overlay == nil || ps.overlay.IsDestroyed() {
		ps.mu.Unlock()
		return
	}
	mode := ps.popupWant
	if mode == "" {
		mode = "off"
	}
	prev := ps.popup
	ps.popup = mode
	overlay := ps.overlay
	hot := append([]mygo.Rectangle(nil), ps.hot...)
	ps.mu.Unlock()
	if prev == "interactive" && mode != "interactive" && overlay.IsFocused() {
		// A card took the keyboard with the click that used it: give it
		// back to the player page, or the arrow keys (and the Blu-ray
		// menu's) went to the layer and did nothing. (Not when the user
		// has moved on to another app.)
		defer win.Focus()
	}
	if mode == "off" {
		if prev != "off" && prev != "" {
			overlay.Hide()
			overlay.SetInputRegion(nil)
			overlay.SetIgnoreMouseEvents(false)
		}
		return
	}
	switch {
	case mode == "interactive":
		overlay.SetIgnoreMouseEvents(false)
		overlay.SetInputRegion(nil)
	case len(hot) > 0:
		// Pass-through but over the panel.
		overlay.SetIgnoreMouseEvents(false)
		overlay.SetInputRegion(hot)
	default:
		overlay.SetInputRegion(nil)
		overlay.SetIgnoreMouseEvents(true)
	}
	a.placePopupLayer()
	if prev == "off" || prev == "" {
		overlay.ShowInactive()
	}
}

// placePopupLayer lays the popup layer over the picture's area.
func (a *AppAPI) placePopupLayer() {
	ps := a.playerShell()
	ps.mu.Lock()
	w, overlay, in, mode, fs := ps.win, ps.overlay, ps.insets, ps.popup, ps.fullscreen
	ps.mu.Unlock()
	if fs || mode == "off" || mode == "" || w == nil || overlay == nil || overlay.IsDestroyed() {
		return
	}
	cb := w.ContentBounds()
	r := mygo.Rectangle{
		X:      cb.X + int(in.Left),
		Y:      cb.Y + int(in.Top),
		Width:  cb.Width - int(in.Left+in.Right),
		Height: cb.Height - int(in.Top+in.Bottom),
	}
	if r.Width < 40 || r.Height < 40 {
		return
	}
	overlay.SetBounds(r)
}

func windowTitle(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return "MyPlayerGO"
	}
	return title + " — MyPlayerGO"
}

func (a *AppAPI) onPlayerClosed(w *mygo.Window) {
	ps := a.playerShell()
	ps.mu.Lock()
	if ps.win != w {
		ps.mu.Unlock()
		return
	}
	host, overlay, stopFS := ps.host, ps.overlay, ps.stopFS
	ps.win, ps.host, ps.overlay, ps.stopFS = nil, nil, nil, nil
	ps.fullscreen, ps.fsTransition, ps.hasWinState = false, false, false
	done := make(chan struct{})
	ps.closing = done
	ps.mu.Unlock()

	if stopFS != nil {
		stopFS()
	}

	if overlay != nil && !overlay.IsDestroyed() {
		overlay.Close()
	}
	// This runs on the UI thread: saving the progress, the ticket check and
	// stopping mpv (up to ~1 s while it quits) froze the library window as
	// the player closed. They run in the background, in the same order.
	// An extra player process (no library window to keep smooth) ends with
	// its window, so there they stay in step, before the process goes.
	work := func() {
		defer func() {
			ps.mu.Lock()
			if ps.closing == done {
				ps.closing = nil
			}
			ps.mu.Unlock()
			close(done)
		}()
		a.saveProgress(true)
		a.ticketOnPlayerClosed()
		a.mpv.Stop()
		// Stop doesn't report an exit: tell the downloads playback is over.
		a.downloadsObserve(mpv.LiveSnapshot{})
		a.closeThumbBar()
		a.emitNowPlaying(mpv.LiveSnapshot{})
		if host != nil {
			mygo.RunOnMain(host.Destroy)
		}
		a.mu.Lock()
		standalone := a.standaloneApp
		mw := a.mainWin
		a.mu.Unlock()
		if standalone && (mw == nil || mw.IsDestroyed()) {
			mygo.RunOnMain(mygo.App.Quit)
		}
	}
	if a.store.ReadOnly && playerNeedsOverlay {
		work()
		return
	}
	go work()
}

// onPlayerFullscreenPhase handles AppKit's will/did/fail full-screen
// notifications on macOS so the page switches layout once before the Spaces
// animation starts (not after it finishes) and fades the title cleanly across
// the transition.
func (a *AppAPI) onPlayerFullscreenPhase(phase string) {
	ps := a.playerShell()
	ps.mu.Lock()
	host, insets := ps.host, ps.insets
	switch phase {
	case "will-enter":
		ps.fullscreen = true
		ps.fsTransition = true
		ps.fsTransitionGen++
	case "did-enter":
		ps.fullscreen = true
		ps.fsTransition = false
		ps.fsTransitionGen++
	case "will-exit":
		ps.fullscreen = false
		ps.fsTransition = true
		ps.fsTransitionGen++
	case "did-exit":
		ps.fullscreen = false
		ps.fsTransition = true
		ps.fsTransitionGen++
		gen := ps.fsTransitionGen
		time.AfterFunc(45*time.Millisecond, func() {
			ps.mu.Lock()
			if ps.fsTransitionGen != gen {
				ps.mu.Unlock()
				return
			}
			ps.fsTransition = false
			ps.mu.Unlock()
			a.emitPlayerWindowState()
		})
	case "fail-enter":
		ps.fullscreen = false
		ps.fsTransition = false
		ps.fsTransitionGen++
	case "fail-exit":
		ps.fullscreen = true
		ps.fsTransition = false
		ps.fsTransitionGen++
	default:
		ps.mu.Unlock()
		return
	}
	fs := ps.fullscreen
	ps.mu.Unlock()

	if phase == "will-enter" || phase == "will-exit" {
		go a.mpv.ResetIslandBlur()
	}
	// Do not resize the video surface at will-enter / will-exit while the
	// window still has its old bounds: that triggered an extra intermediate
	// Vulkan swapchain (e.g. fullscreen width minus windowed bars). w.OnResize
	// applies the target insets atomically with the window's new bounds; we
	// only enforce them here on completion/failure as a safety net.
	if host != nil && phase != "will-enter" && phase != "will-exit" {
		if fs {
			host.SetInsets(winx.Insets{})
		} else {
			host.SetInsets(insets)
		}
	}
	a.emitPlayerWindowState()
}

func (a *AppAPI) onPlayerFullscreen(on bool) {
	if !playerNeedsOverlay {
		// macOS updates layout, insets, and blur via onPlayerFullscreenPhase
		// at will-enter / will-exit so the transition never flips at the end.
		if s := a.mpv.Snapshot(); s.Running {
			a.emitMpvState(s, false)
		}
		return
	}
	go a.mpv.ResetIslandBlur()
	ps := a.playerShell()
	ps.mu.Lock()
	ps.fullscreen = on
	ps.popup = "off"
	w, host, overlay, insets := ps.win, ps.host, ps.overlay, ps.insets
	ps.mu.Unlock()
	if overlay != nil && !overlay.IsDestroyed() {
		overlay.SetInputRegion(nil)
		overlay.SetIgnoreMouseEvents(false)
	}
	if host != nil {
		if on {
			host.SetInsets(winx.Insets{})
		} else {
			host.SetInsets(insets)
		}
	}
	if overlay != nil && !overlay.IsDestroyed() && w != nil {
		if on {
			overlay.SetBounds(w.Bounds())
			overlay.Show()
			overlay.Focus()
		} else {
			overlay.Hide()
			w.Focus()
		}
	}
	a.emitPlayerWindowState()
	if !on {
		// Back to the popup layer the page still wants (the statistics
		// panel stays open across full screen and back).
		a.applyPopupLayer()
	}
	if s := a.mpv.Snapshot(); s.Running {
		a.emitMpvState(s, false)
	}
}

func (a *AppAPI) playerWindows() []*mygo.Window {
	ps := a.playerShell()
	ps.mu.Lock()
	defer ps.mu.Unlock()
	var out []*mygo.Window
	if ps.win != nil && !ps.win.IsDestroyed() {
		out = append(out, ps.win)
	}
	if ps.overlay != nil && !ps.overlay.IsDestroyed() {
		out = append(out, ps.overlay)
	}
	return out
}

func (a *AppAPI) emitPlayerWindowState() {
	st := a.PlayerGetWindowState()
	ps := a.playerShell()
	ps.mu.Lock()
	if ps.hasWinState && ps.lastWinState == st {
		ps.mu.Unlock()
		return
	}
	ps.lastWinState = st
	ps.hasWinState = true
	ps.mu.Unlock()
	for _, w := range a.playerWindows() {
		_ = PlayerWindowEvent.Emit(w, st)
	}
}

// emitMpvState sends the live state to the player pages. Clock-only updates
// (fast) skip a page nobody sees: the window page under the full-screen
// overlay, the overlay while it is hidden.
func (a *AppAPI) emitMpvState(s mpv.LiveSnapshot, fast bool) {
	s = withAudio(s)
	ps := a.playerShell()
	ps.mu.Lock()
	w, overlay, fs, popup := ps.win, ps.overlay, ps.fullscreen, ps.popup
	ps.mu.Unlock()
	if w != nil && !w.IsDestroyed() && !(fast && fs && overlay != nil) {
		_ = MpvStateEvent.Emit(w, s)
	}
	overlayShown := fs || (popup != "" && popup != "off")
	if overlay != nil && !overlay.IsDestroyed() && (!fast || overlayShown) {
		_ = MpvStateEvent.Emit(overlay, s)
	}
	a.emitNowPlaying(s)
}

// NowPlaying is the slim state the library window's mini player shows.
type NowPlaying struct {
	Running  bool    `json:"running"`
	Title    string  `json:"title"`
	Playing  bool    `json:"playing"`
	TimePos  float64 `json:"timePos"`
	Duration float64 `json:"duration"`
	MediaID  string  `json:"mediaId"`
}

var NowPlayingEvent = mygo.NewEvent[NowPlaying]("myplayergo:now-playing")

// emitNowPlaying tells the library window about playback, when something
// visible changed or once a second.
func (a *AppAPI) emitNowPlaying(s mpv.LiveSnapshot) {
	np := NowPlaying{Running: s.Running && len(a.playerWindows()) > 0, Title: s.Title, Playing: s.Playing, TimePos: s.TimePos, Duration: nowPlayingDur(s), MediaID: s.MediaID}
	a.mu.Lock()
	mw := a.mainWin
	last := a.lastNowPlaying
	due := np.Running != last.Running || np.Title != last.Title || np.Playing != last.Playing || time.Since(a.lastNowPlayingAt) > time.Second
	if due {
		a.lastNowPlaying = np
		a.lastNowPlayingAt = time.Now()
	}
	a.mu.Unlock()
	if due {
		a.instanceNotify(np) // an extra player reports to the main process (instance_link.go)
	}
	if due && mw != nil && !mw.IsDestroyed() {
		_ = NowPlayingEvent.Emit(mw, np)
	}
}

// GetNowPlaying returns the mini player's state for a page that just loaded.
func (a *AppAPI) GetNowPlaying() NowPlaying {
	s := a.mpv.Snapshot()
	return NowPlaying{Running: s.Running && len(a.playerWindows()) > 0, Title: s.Title, Playing: s.Playing, TimePos: s.TimePos, Duration: nowPlayingDur(s), MediaID: s.MediaID}
}

// ShowPlayer brings the player window forward.
func (a *AppAPI) ShowPlayer() {
	ps := a.playerShell()
	ps.mu.Lock()
	w := ps.win
	ps.mu.Unlock()
	if w != nil && !w.IsDestroyed() {
		if w.IsMinimized() {
			w.Restore()
		}
		w.Show()
		w.Focus()
	}
}

// onMpvState receives mpv's live state: it forwards it to the player pages,
// shows the picture once the file has a frame, and saves progress now and
// then so a crash loses little.
func (a *AppAPI) onMpvState(s mpv.LiveSnapshot, fast bool) {
	s = withAudio(s)
	s = a.liveObserve(s) // IPTV reconnect (iptv.go)
	ps := a.playerShell()
	ps.mu.Lock()
	host := ps.host
	// A music file has no picture: the page's turntable shows instead.
	want := s.Running && !s.Loading && s.Error == "" && !s.Audio
	changed := want != ps.showVideo
	ps.showVideo = want
	ps.mu.Unlock()
	if host != nil && changed {
		if want {
			host.Show()
		} else {
			host.Hide()
		}
	}
	a.emitMpvState(s, fast && !changed)
	a.thumbFromState(s)
	a.ticketObserve(s)
	a.skipObserve(s) // 跳过片头/片尾 (skip.go)
	a.downloadsObserve(s)
	a.subTransObserve(s)
	a.subSyncObserve(s)
	a.dmObserve(s) // 弹幕 (danmaku.go)

	// Prepare the scrub preview once the file plays.
	if !s.Loading && s.Duration > 0 && s.Path != "" && !s.Audio && !s.Live {
		ps.mu.Lock()
		warm := ps.warmed != s.Path
		ps.warmed = s.Path
		ps.mu.Unlock()
		if warm && a.PlayerPreviewEnabled() {
			go a.mpv.WarmThumbnails()
		}
	}

	ps.mu.Lock()
	due := s.Playing && s.TimePos > 5 && time.Since(ps.lastSaved) > 15*time.Second
	// Watched far enough: noted at once, not when the player closes.
	done := !s.Loading && !s.Live && s.Path != "" && s.Duration > 0 && s.TimePos >= s.Duration*store.WatchedShare
	finished := done && ps.doneSaved != s.Path
	if finished {
		ps.doneSaved = s.Path
	} else if !done && ps.doneSaved == s.Path {
		ps.doneSaved = "" // played again from earlier
	}
	due = due || finished
	if due {
		ps.lastSaved = time.Now()
	}
	ps.mu.Unlock()
	if due {
		go func() {
			a.saveProgress(false)
			if finished {
				broadcastHistory(a, a.store.Snapshot().History)
			}
		}()
	}
}

// saveProgress records the current file and position in the history.
func (a *AppAPI) saveProgress(broadcast bool) {
	s := a.mpv.Snapshot()
	req := a.mpv.CurrentRequest()
	a.recordHistory(req, s.TimePos, s.Duration, broadcast)
}

func (a *AppAPI) recordHistory(req mpv.PlayRequest, pos, dur float64, broadcast bool) {
	snap := a.mpv.Snapshot()
	if req.BlurayMenu && snap.DiscMenuActive {
		return
	}
	// A live channel has no position to resume: its recent list lives in
	// package iptv (recorded when it starts).
	if req.Live {
		return
	}
	if t := musicTitle(req.Path); t != "" {
		req.Title = t
	}
	if req.DisplayPath != "" {
		req.Path = req.DisplayPath
	}
	if req.Path == "" {
		return
	}
	// A disc's menu playing a short title (its intros, trailers, the menu's
	// background loop) says nothing of how far the film got: the disc is
	// listed, without a position, unless it already is.
	if req.BlurayMenu && dur < 20*60 {
		if a.inHistory(req.Path) {
			return
		}
		pos, dur = 0, 0
	} else if pos < 2 {
		return
	}
	if dur > 0 && pos > dur-20 {
		// Finished: remember it as watched, from the start next time.
		pos = dur
	}
	container := containerOf(req.Path)
	// A disc folder's name has dots of its own ("…TrueHD.7.1.Atmos-TMT").
	if (req.HasBlurayMenu || len(req.DiscTitles) > 0) && container != "ISO" {
		container = "BDMV"
	}
	hist := a.store.UpsertHistory(store.HistoryEntry{
		MediaID:     req.MediaID,
		Title:       req.Title,
		Path:        req.Path,
		ServerID:    req.ServerID,
		Container:   container,
		HdrFormat:   snap.HdrFormat,
		DurationSec: dur,
		PositionSec: pos,
		PlayedAt:    time.Now().UnixMilli(),
		IsRealFile:  true,
		RemoteID:    req.ReportItemID,
	})
	if broadcast {
		broadcastHistory(a, hist)
	}
	if req.ReportItemID != "" {
		if srv, ok := a.serverByID(req.ServerID); ok {
			go func() { _ = vfs.ReportPlayback(srv, req.ReportItemID, pos, broadcast) }()
		}
	}
}

// inHistory reports whether the history lists the address p.
func (a *AppAPI) inHistory(p string) bool {
	p = store.StripMediaToken(p)
	for _, h := range a.store.Snapshot().History {
		if store.StripMediaToken(h.Path) == p {
			return true
		}
	}
	return false
}

func containerOf(p string) string {
	ext := strings.ToUpper(strings.TrimPrefix(filepath.Ext(p), "."))
	switch {
	case strings.Contains(strings.ToLower(p), "bdmv"):
		return "BDMV"
	case ext == "":
		return "FILE"
	default:
		return ext
	}
}

// PlayMedia opens req in the player window.
func (a *AppAPI) PlayMedia(req mpv.PlayRequest) (mpv.LiveSnapshot, error) {
	if !a.mpv.Available() {
		return mpv.LiveSnapshot{}, errors.New(i18n.T("mpv.err.notFound"))
	}
	if a.spawnPlayer(req) {
		return a.mpv.Snapshot(), nil
	}
	// A finished download plays from this PC (downloads.go).
	req, _ = a.localCopy(req)
	resolved, err := a.resolvePlayable(req)
	if err != nil {
		return mpv.LiveSnapshot{}, err
	}
	req = resolved
	if req, err = a.resolveStrm(req); err != nil {
		return mpv.LiveSnapshot{}, err
	}
	req.SubFiles = append(a.onlineSubFiles(req), a.sideSubtitles(req)...)
	if vfs.IsAudioFile(req.DisplayPath) && (req.Title == "" || req.Title == fileOf(req.DisplayPath)) {
		req.Title = vfs.AudioTitle(fileOf(req.DisplayPath))
	} else if req.Title == "" || req.Title == filepath.Base(req.DisplayPath) {
		req.Title = vfs.PrettyTitle(filepath.Base(req.DisplayPath))
	}
	_, host, err := a.ensurePlayerWindow(req.Title)
	if err != nil {
		return mpv.LiveSnapshot{}, err
	}
	a.saveProgress(true)
	ps := a.playerShell()
	ps.mu.Lock()
	ps.showVideo = false
	ps.lastSaved = time.Now()
	ps.mu.Unlock()
	host.Hide()
	snap, err := a.mpv.Launch(req, host.HWND())
	if err == nil && isAudioSnapshot(snap) {
		// Read the tags and cover while mpv opens the file.
		go a.PlayerMusicInfo()
	}
	if err == nil {
		go a.fillServerLogo(req)
	}
	return snap, err
}

// fillServerLogo looks up the logo of a Jellyfin/Emby item that started
// without one (replayed from the history, which keeps only the item's id),
// and hands it to the player once found. An episode gets its show's logo.
func (a *AppAPI) fillServerLogo(req mpv.PlayRequest) {
	if req.LogoURL != "" || req.ReportItemID == "" || req.MediaID == "" || a.gateway == nil {
		return
	}
	srv, ok := a.serverByID(req.ServerID)
	if !ok || !vfs.IsMediaServer(srv.Protocol) {
		return
	}
	d, err := vfs.MediaServerDetail(srv, a.gateway.BaseURL, req.ReportItemID)
	if err != nil || d.LogoURL == "" {
		return
	}
	a.mpv.SetLogo(req.MediaID, d.LogoURL)
}

// StopMpv stops playback and closes the player window.
func (a *AppAPI) StopMpv() {
	ps := a.playerShell()
	ps.mu.Lock()
	w := ps.win
	ps.mu.Unlock()
	if w != nil && !w.IsDestroyed() {
		w.Close()
		return
	}
	a.mpv.Stop()
	a.downloadsObserve(mpv.LiveSnapshot{})
}

// GetMpvSnapshot returns the live state, for a player page that just loaded.
func (a *AppAPI) GetMpvSnapshot() mpv.LiveSnapshot { return withAudio(a.mpv.Snapshot()) }

// PlayerSetInsets tells where the picture goes in the player window: the
// room the page's bars and inspector take, in CSS pixels.
func (a *AppAPI) PlayerSetInsets(top, right, bottom, left float64) {
	ps := a.playerShell()
	ps.mu.Lock()
	ps.insets = winx.Insets{Top: top, Right: right, Bottom: bottom, Left: left}
	host, fs := ps.host, ps.fullscreen
	in := ps.insets
	ps.mu.Unlock()
	if host != nil && !fs {
		host.SetInsets(in)
	}
}

// PlayerGetWindowState reports the player window's state.
func (a *AppAPI) PlayerGetWindowState() PlayerWindowState {
	ps := a.playerShell()
	ps.mu.Lock()
	w, onTop, fs, trans := ps.win, ps.onTop, ps.fullscreen, ps.fsTransition
	ps.mu.Unlock()
	st := PlayerWindowState{OnTop: onTop, Fullscreen: fs, Transitioning: trans}
	if w != nil && !w.IsDestroyed() {
		st.Maximized = w.IsMaximized()
		st.Focused = w.IsFocused()
	}
	return st
}

// PlayerWindowAction runs a window command of the player pages:
// minimize, maximize, close, fullscreen, exit-fullscreen, ontop.
func (a *AppAPI) PlayerWindowAction(ctx context.Context, action string) {
	ps := a.playerShell()
	ps.mu.Lock()
	w := ps.win
	ps.mu.Unlock()
	if w == nil || w.IsDestroyed() {
		if cw := mygo.CallerWindow(ctx); cw != nil {
			cw.Close()
		}
		return
	}
	switch action {
	case "minimize":
		w.Minimize()
	case "maximize":
		if w.IsMaximized() {
			w.Unmaximize()
		} else {
			w.Maximize()
		}
	case "close":
		w.Close()
	case "fullscreen":
		ps.mu.Lock()
		busy := ps.fsTransition
		ps.mu.Unlock()
		if !busy {
			w.SetFullScreen(!w.IsFullScreen())
		}
	case "exit-fullscreen":
		ps.mu.Lock()
		busy := ps.fsTransition
		ps.mu.Unlock()
		if !busy && w.IsFullScreen() {
			w.SetFullScreen(false)
		}
	case "ontop":
		ps.mu.Lock()
		ps.onTop = !ps.onTop
		on := ps.onTop
		ps.mu.Unlock()
		w.SetAlwaysOnTop(on)
		a.emitPlayerWindowState()
	case "library":
		a.ShowMainWindow()
		a.instanceShowLibrary()
	case "background":
		// Keep playing with the window out of the way: the library window's
		// mini player (or the tray) brings it back. An extra player hides
		// too while the main process's library window lists it
		// (instance_link.go); without one it only minimises.
		if w.IsFullScreen() {
			return
		}
		if a.isInstance() && !a.instanceLinked() {
			w.Minimize()
			return
		}
		ps.mu.Lock()
		overlay := ps.overlay
		ps.mu.Unlock()
		a.hidePopupLayer()
		if overlay != nil && !overlay.IsDestroyed() {
			overlay.Hide()
		}
		w.Hide()
		a.ShowMainWindow()
		a.instanceShowLibrary()
	case "start-drag":
		if !w.IsFullScreen() {
			mygo.RunOnMain(func() { winx.StartWindowDrag(w.NativeHandle()) })
		}
	}
}

// SubtitleFont is a font offered for text subtitles: the family libass
// looks up, and the name shown.
type SubtitleFont struct {
	Family string `json:"family"`
	Label  string `json:"label"`
}

// SubtitleFonts lists the fonts the text subtitles can use: the common
// system fonts that are installed on this machine (Chinese ones first), then
// the families of the user's enabled font folders.
func (a *AppAPI) SubtitleFonts() []SubtitleFont {
	en := i18n.Lang() == i18n.EnUS
	out := []SubtitleFont{}
	seen := map[string]bool{}
	for _, f := range systemSubtitleFonts(en) {
		k := strings.ToLower(f.Family)
		if k != "" && !seen[k] {
			seen[k] = true
			out = append(out, f)
		}
	}
	for _, folder := range a.store.Snapshot().FontFolders {
		if !folder.Enabled {
			continue
		}
		for _, fam := range folder.Families {
			if k := strings.ToLower(fam); fam != "" && !seen[k] {
				seen[k] = true
				out = append(out, SubtitleFont{Family: fam, Label: fam})
			}
		}
	}
	return out
}

// closePlayerWindow closes the player window (the end-of-file action
// "close"); closing it stops playback the same way the close button does.
func (a *AppAPI) closePlayerWindow() {
	ps := a.playerShell()
	ps.mu.Lock()
	w := ps.win
	ps.mu.Unlock()
	if w != nil && !w.IsDestroyed() {
		mygo.RunOnMain(func() { w.Close() })
	}
}

// ScreenshotResult says what became of a screenshot: the file it was saved
// to (if any), whether it is on the clipboard, or that saving was
// cancelled.
type ScreenshotResult struct {
	Path      string `json:"path,omitempty"`
	Copied    bool   `json:"copied"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// userPicturesDir is the user's Pictures folder.
func userPicturesDir() string {
	if runtime.GOOS != "windows" {
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			return filepath.Join(h, "Pictures")
		}
		return os.TempDir()
	}
	return filepath.Join(os.Getenv("USERPROFILE"), "Pictures")
}

// defaultShotDir is Pictures\MyPlayerGO (~/Pictures/MyPlayerGO on macOS).
func defaultShotDir() string {
	return filepath.Join(userPicturesDir(), "MyPlayerGO")
}

// PlayerScreenshot takes the current frame (with subtitles) the way the
// settings say: onto the clipboard, into a file chosen each time, or
// straight into a folder; the two saving modes copy it too unless turned
// off. The frame is grabbed first, so a save dialog doesn't move it on.
func (a *AppAPI) PlayerScreenshot() (ScreenshotResult, error) {
	s := a.store.Snapshot().Settings
	mode := s.ScreenshotMode
	name := "MyPlayerGO-" + time.Now().Format("20060102-150405") + ".png"
	tmp := filepath.Join(os.TempDir(), "myplayergo-shots", name)
	if err := a.mpv.ScreenshotTo(tmp); err != nil {
		return ScreenshotResult{}, errors.New(i18n.T("shot.err.failedDetail", err.Error()))
	}
	defer os.Remove(tmp)
	png, err := os.ReadFile(tmp)
	if err != nil {
		return ScreenshotResult{}, errors.New(i18n.T("shot.err.failed"))
	}
	var res ScreenshotResult
	copyIt := mode == "clipboard" || mode == "" || s.ScreenshotCopy
	if copyIt {
		res.Copied = mygo.Clipboard.WriteImage(png) == nil
	}
	switch mode {
	case "saveas":
		ps := a.playerShell()
		ps.mu.Lock()
		w := ps.win
		ps.mu.Unlock()
		dir := expandUserPath(s.ScreenshotFolder)
		if dir == "" {
			dir = defaultShotDir()
		}
		_ = os.MkdirAll(dir, 0o755)
		out, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      w,
			Title:       i18n.T("dialog.saveShot.title"),
			DefaultPath: filepath.Join(dir, name),
			Filters:     []mygo.FileFilter{{Name: i18n.T("dialog.saveShot.filter"), Extensions: []string{"png"}}},
		})
		if err != nil || out == "" {
			res.Cancelled = true
			return res, nil
		}
		if !strings.EqualFold(filepath.Ext(out), ".png") {
			out += ".png"
		}
		if err := os.WriteFile(out, png, 0o644); err != nil {
			return res, errors.New(i18n.T("shot.err.saveDetail", err.Error()))
		}
		res.Path = out
	case "folder":
		dir := expandUserPath(s.ScreenshotFolder)
		if dir == "" {
			dir = defaultShotDir()
		}
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return res, errors.New(i18n.T("shot.err.folder"))
		}
		out := filepath.Join(dir, name)
		if err := os.WriteFile(out, png, 0o644); err != nil {
			return res, errors.New(i18n.T("shot.err.saveDetail", err.Error()))
		}
		res.Path = out
	default:
		if !res.Copied {
			return res, errors.New(i18n.T("shot.err.clipboard"))
		}
	}
	return res, nil
}

// PlayerScreenshotDir is where screenshots go by default.
func (a *AppAPI) PlayerScreenshotDir() string { return defaultShotDir() }

// MpvStats reads the video statistics (the panel over the picture polls it).
func (a *AppAPI) MpvStats() map[string]json.RawMessage { return a.mpv.Stats() }

func (a *AppAPI) MpvSeekFast(sec float64) error { return a.mpv.SeekFast(sec) }

// PlayerThumbnail returns the scrub preview frame near sec as a data URL,
// or "" when previews are off for this file (Settings.ScrubPreview: "auto"
// previews local files only, so network sources cost no extra traffic).
func (a *AppAPI) PlayerThumbnail(sec float64) (string, error) {
	mode := a.store.Snapshot().Settings.ScrubPreview
	path := a.mpv.CurrentRequest().Path
	remote := strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") || strings.HasPrefix(path, `\\`)
	if mode == "off" || (mode != "on" && remote) || vfs.IsAudioFile(path) {
		return "", nil
	}
	img, err := a.mpv.Thumbnail(sec)
	if err != nil {
		return "", nil
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(img), nil
}

// PlayerThumbnailNear returns an already made preview frame close to sec
// (instant, nothing decoded), or "".
func (a *AppAPI) PlayerThumbnailNear(sec float64) string {
	if !a.PlayerPreviewEnabled() {
		return ""
	}
	img := a.mpv.ThumbnailNear(sec)
	if img == nil {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(img)
}

// PlayerShowNetSpeed sets whether the player's top bar keeps the network
// speed, and tells the player pages.
func (a *AppAPI) PlayerShowNetSpeed(on bool) error {
	err := a.store.Update(func(st *store.State) { st.Settings.ShowNetSpeed = on })
	a.emitPlayerPrefs()
	a.settingsChanged("")
	return err
}

// PlayerPrefsState is what the player pages read from the settings.
type PlayerPrefsState struct {
	ShowNetSpeed     bool   `json:"showNetSpeed"`
	ScreenshotButton bool   `json:"screenshotButton"`
	SeekForwardSec   int    `json:"seekForwardSec"`
	SeekBackSec      int    `json:"seekBackSec"`
	KeyframeSeek     bool   `json:"keyframeSeek"`
	HdrSplash        bool   `json:"hdrSplash"`
	Language         string `json:"language"`
	BlurOff          bool   `json:"blurOff"`
	// HideChrome is when the bars hide in full screen (FullscreenHideChrome).
	HideChrome string `json:"hideChrome"`
	// Theme is the app's theme resolved to "light" or "dark" (系统 read from
	// Windows): the music screen follows it.
	Theme string `json:"theme"`
}

// resolvedTheme turns the theme setting into "light" or "dark".
func resolvedTheme(t string) string {
	switch t {
	case "light", "dark":
		return t
	}
	if systemLight() {
		return "light"
	}
	return "dark"
}

var PlayerPrefsEvent = mygo.NewEvent[PlayerPrefsState]("myplayergo:player-prefs")

// PlayerPrefs returns the player pages' settings.
func (a *AppAPI) PlayerPrefs() PlayerPrefsState {
	s := a.store.Snapshot().Settings
	return PlayerPrefsState{ShowNetSpeed: s.ShowNetSpeed, ScreenshotButton: s.ScreenshotButton, SeekForwardSec: seekStep(s.SeekForwardSec), SeekBackSec: seekStep(s.SeekBackSec), KeyframeSeek: false, HdrSplash: !s.HideHdrSplash, Language: i18n.Normalize(s.Language), BlurOff: s.BlurOff, HideChrome: hideChrome(s.FullscreenHideChrome), Theme: resolvedTheme(s.Theme)}
}

// hideChrome is a known 全屏时隐藏播放器界面 choice, or the default.
func hideChrome(v string) string {
	if slices.Contains(store.FullscreenHideChoices, v) {
		return v
	}
	return store.DefaultFullscreenHideChrome
}

// seekStep is a jump length (1..60 s), or -1: to the next keyframe.
func seekStep(v int) int {
	if v == -1 {
		return -1
	}
	return min(60, max(1, v))
}

// MpvSetReverse plays backward or forward.
func (a *AppAPI) MpvSetReverse(on bool) error { return a.mpv.SetReverse(on) }

// MpvSeekKeyframe jumps to the next keyframe (dir 1) or the previous one (-1).
func (a *AppAPI) MpvSeekKeyframe(dir int) error {
	return a.mpv.SeekKeyframe(dir)
}

// emitPlayerPrefs tells the player pages the settings changed.
func (a *AppAPI) emitPlayerPrefs() {
	p := a.PlayerPrefs()
	for _, w := range a.playerWindows() {
		_ = PlayerPrefsEvent.Emit(w, p)
	}
}

// MpvSetIslandBlur blurs the picture under the full-screen islands
// ("show" with their rectangles, "hide", "off").
func (a *AppAPI) MpvSetIslandBlur(b mpv.IslandBlur) error {
	return a.mpv.SetIslandBlur(b)
}

// MpvSetAspect sets how the picture fills the window (fit, fill, stretch,
// original, or a ratio such as "16:9").
func (a *AppAPI) MpvSetAspect(mode string) error { return a.mpv.SetAspect(mode) }

// PlayerPreviewEnabled reports whether the playing file gets scrub previews.
func (a *AppAPI) PlayerPreviewEnabled() bool {
	mode := a.store.Snapshot().Settings.ScrubPreview
	path := a.mpv.CurrentRequest().Path
	remote := strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") || strings.HasPrefix(path, `\\`)
	if vfs.IsAudioFile(path) {
		return false
	}
	return mode == "on" || (mode != "off" && !remote && path != "")
}

// MpvSetSubDelay shifts the subtitles by ms (positive: later).
func (a *AppAPI) MpvSetSubDelay(ms int) error {
	_, err := a.mpv.RawCommand("set_property", "sub-delay", float64(ms)/1000.0)
	return err
}
func (a *AppAPI) MpvTogglePause() error { return a.mpv.TogglePause() }

// HandOffToPlayer is called when the library window closes: with a film
// playing, the app keeps running until the player closes. It reports
// whether the player took over.
func HandOffToPlayer(a *AppAPI) bool {
	if len(a.playerWindows()) == 0 {
		return false
	}
	a.mu.Lock()
	a.mainWin = nil
	a.standaloneApp = true
	a.mu.Unlock()
	return true
}
