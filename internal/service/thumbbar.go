package service

import (
	_ "embed"
	"sync"

	"github.com/egoist/mygo"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/winx"
)

// The player's taskbar thumbnail buttons: previous, play/pause, next. The
// previous / next file comes from the folder the file was played from (the
// main window keeps that queue: it gets PlayerSkipEvent); without one they
// step through chapters, and are greyed when there are none.

var (
	//go:embed assets/thumb-prev.png
	thumbPrevPNG []byte
	//go:embed assets/thumb-play.png
	thumbPlayPNG []byte
	//go:embed assets/thumb-pause.png
	thumbPausePNG []byte
	//go:embed assets/thumb-next.png
	thumbNextPNG []byte
)

// PlayerSkipEvent asks the main window for the previous (-1) or next (1)
// file of its queue.
var PlayerSkipEvent = mygo.NewEvent[int]("myplayergo:player-skip")

const (
	thumbPrev = 1
	thumbPlay = 2
	thumbNext = 3
)

var thumbs = struct {
	mu       sync.Mutex
	bar      *winx.ThumbBar
	hwnd     uintptr
	shown    string // the state last drawn
	hasPrev  bool
	hasNext  bool
	playing  bool
	chapters int
}{}

// setupThumbBar gives the player window its buttons (once per window).
func (a *AppAPI) setupThumbBar(w *mygo.Window) {
	hwnd := w.NativeHandle()
	thumbs.mu.Lock()
	same := thumbs.bar != nil && thumbs.hwnd == hwnd
	thumbs.mu.Unlock()
	if same || hwnd == 0 {
		return
	}
	mygo.RunOnMain(func() {
		bar := winx.NewThumbBar(hwnd, a.onThumbClick)
		thumbs.mu.Lock()
		old := thumbs.bar
		thumbs.bar, thumbs.hwnd, thumbs.shown = bar, hwnd, ""
		thumbs.mu.Unlock()
		old.Close()
	})
	a.refreshThumbBar()
}

func (a *AppAPI) closeThumbBar() {
	thumbs.mu.Lock()
	bar := thumbs.bar
	thumbs.bar, thumbs.hwnd, thumbs.shown = nil, 0, ""
	thumbs.hasPrev, thumbs.hasNext = false, false
	thumbs.mu.Unlock()
	if bar != nil {
		mygo.RunOnMain(bar.Close)
	}
}

// PlayerSetQueue tells whether the file playing has a previous / next file.
func (a *AppAPI) PlayerSetQueue(hasPrev, hasNext bool) {
	thumbs.mu.Lock()
	thumbs.hasPrev, thumbs.hasNext = hasPrev, hasNext
	thumbs.mu.Unlock()
	a.refreshThumbBar()
}

// thumbFromState follows play/pause and the chapter count.
func (a *AppAPI) thumbFromState(s mpv.LiveSnapshot) {
	thumbs.mu.Lock()
	changed := thumbs.playing != s.Playing || thumbs.chapters != len(s.Chapters)
	thumbs.playing, thumbs.chapters = s.Playing, len(s.Chapters)
	has := thumbs.bar != nil
	thumbs.mu.Unlock()
	if changed && has {
		a.refreshThumbBar()
	}
}

func (a *AppAPI) refreshThumbBar() {
	thumbs.mu.Lock()
	bar := thumbs.bar
	prevOK := thumbs.hasPrev || thumbs.chapters > 1
	nextOK := thumbs.hasNext || thumbs.chapters > 1
	playing := thumbs.playing
	key := ""
	for _, b := range []bool{prevOK, nextOK, playing} {
		if b {
			key += "1"
		} else {
			key += "0"
		}
	}
	key += i18n.Lang()
	if bar == nil || key == thumbs.shown {
		thumbs.mu.Unlock()
		return
	}
	thumbs.shown = key
	prevTip, nextTip := i18n.T("player.thumb.prev"), i18n.T("player.thumb.next")
	if !thumbs.hasPrev && !thumbs.hasNext && thumbs.chapters > 1 {
		prevTip, nextTip = i18n.T("player.thumb.prevChapter"), i18n.T("player.thumb.nextChapter")
	}
	thumbs.mu.Unlock()
	play := winx.ThumbButton{ID: thumbPlay, PNG: thumbPlayPNG, Tip: i18n.T("player.thumb.play")}
	if playing {
		play = winx.ThumbButton{ID: thumbPlay, PNG: thumbPausePNG, Tip: i18n.T("player.thumb.pause")}
	}
	buttons := []winx.ThumbButton{
		{ID: thumbPrev, PNG: thumbPrevPNG, Tip: prevTip, Disabled: !prevOK},
		play,
		{ID: thumbNext, PNG: thumbNextPNG, Tip: nextTip, Disabled: !nextOK},
	}
	mygo.RunOnMain(func() { bar.Set(buttons) })
}

func (a *AppAPI) onThumbClick(id int) {
	switch id {
	case thumbPlay:
		_ = a.mpv.TogglePause()
	case thumbPrev, thumbNext:
		dir := 1
		if id == thumbPrev {
			dir = -1
		}
		a.skipFile(dir)
	}
}

// skipFile plays the previous / next file of the queue, or steps a chapter.
func (a *AppAPI) skipFile(dir int) bool {
	thumbs.mu.Lock()
	queued := (dir > 0 && thumbs.hasNext) || (dir < 0 && thumbs.hasPrev)
	thumbs.mu.Unlock()
	if queued {
		a.mu.Lock()
		mw := a.mainWin
		a.mu.Unlock()
		if mw != nil && !mw.IsDestroyed() {
			_ = PlayerSkipEvent.Emit(mw, dir)
			return true
		}
		return false
	}
	s := a.mpv.Snapshot()
	if len(s.Chapters) > 1 {
		next := s.Chapter + dir
		if next >= 0 && next < len(s.Chapters) {
			_ = a.mpv.SetChapter(next)
			return true
		}
	}
	return false
}

// queueHasNext: a song that ends goes on to the next one.
func queueHasNext() bool {
	thumbs.mu.Lock()
	defer thumbs.mu.Unlock()
	return thumbs.hasNext
}

// AudioLevelEvent carries the output level (dBFS) to the library window's
// mini player, whose bars follow it.
var AudioLevelEvent = mygo.NewEvent[float64]("myplayergo:audio-level")

func (a *AppAPI) emitAudioLevel(db float64) {
	a.mu.Lock()
	mw := a.mainWin
	a.mu.Unlock()
	if mw != nil && !mw.IsDestroyed() {
		_ = AudioLevelEvent.Emit(mw, db)
	}
}

// levelWanted: the library window is in front (its mini player shows the
// level); while the user watches in the player nothing is measured.
func (a *AppAPI) levelWanted() bool {
	a.mu.Lock()
	mw := a.mainWin
	a.mu.Unlock()
	return mw != nil && !mw.IsDestroyed() && mw.IsFocused() && !mw.IsMinimized()
}
