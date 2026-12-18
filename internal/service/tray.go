package service

import (
	_ "embed"
	"log"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
)

// The notification-area icon: closing the library window can keep the app
// running there (Settings.CloseToTray), with 显示 and 退出 in its menu.

// trayPNG is the logo at the tray's size (32 px; Windows scales it to the
// notification area's 16 to 32 px).
//
//go:embed assets/tray.png
var trayPNG []byte

var (
	trayOnce sync.Once
	trayIcon *mygo.Tray
	// quitting is set once the app is ending (退出, a quit from the OS):
	// the library window then closes instead of hiding.
	quitting atomic.Bool
)

// MarkQuitting records that the app is ending.
func MarkQuitting() { quitting.Store(true) }

// EnsureTray adds the tray icon once; quit is how 退出 ends the app.
func EnsureTray(a *AppAPI, quit func()) {
	trayOnce.Do(func() {
		t, err := mygo.NewTray(mygo.TrayOptions{
			ID:      "myplayergo",
			Icon:    trayPNG,
			ToolTip: "MyPlayerGO",
		})
		if err != nil {
			log.Print("no tray icon: ", err)
			return
		}
		trayIcon = t
		menu := func() *mygo.Menu {
			return mygo.NewMenu([]*mygo.MenuItem{
				{Label: i18n.T("tray.showMain"), Click: func(*mygo.MenuItem, *mygo.Window) { a.ShowMainWindow() }},
				{Label: i18n.T("tray.backToPlaying"), Hidden: len(a.playerWindows()) == 0, Click: func(*mygo.MenuItem, *mygo.Window) { a.ShowPlayer() }},
				mygo.Separator(),
				{Label: i18n.T("tray.quit"), Click: func(*mygo.MenuItem, *mygo.Window) {
					MarkQuitting()
					quit()
				}},
			})
		}
		t.OnClick(func() { a.ShowMainWindow() })
		t.OnRightClick(func() {
			t.SetMenu(menu())
			t.PopUpMenu()
			t.SetMenu(nil)
		})
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { t.Destroy() })
	})
}

// HideToTray reports whether the library window should hide instead of
// closing (the setting is on and the tray icon exists).
func HideToTray(a *AppAPI) bool {
	return trayIcon != nil && !quitting.Load() && a.store.Snapshot().Settings.CloseToTray
}
