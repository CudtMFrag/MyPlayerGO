package service

import (
	"log"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
)

// The notification-area icon: closing the library window can keep the app
// running there (Settings.CloseToTray), with 显示 and 退出 in its menu.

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
			ID:             "myplayergo",
			Icon:           trayPNG,
			IconIsTemplate: trayIconIsTemplate,
			ToolTip:        "MyPlayerGO",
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
		popMenu := func() {
			m := menu()
			// The icon on the taskbar: its menu opens centered on it, as
			// Windows 11 opens its own. Clicked elsewhere (a status bar of
			// another app that shows the notification icons, the overflow),
			// Windows still reports the taskbar's spot, so the menu opens at
			// the pointer instead.
			if trayLeftClickOpensMenu || menuAtIcon(t.Bounds(), mygo.Screen.CursorScreenPoint()) {
				t.SetMenu(m)
				t.PopUpMenu()
				t.SetMenu(nil)
				return
			}
			m.Popup(nil)
		}
		if trayLeftClickOpensMenu {
			t.OnClick(popMenu)
		} else {
			t.OnClick(func() { a.ShowMainWindow() })
		}
		t.OnRightClick(popMenu)
		mygo.App.OnWillQuit(func(*mygo.QuitEvent) { t.Destroy() })
	})
}

// HideToTray reports whether the library window should hide instead of
// closing (the setting is on and the tray icon exists).
func HideToTray(a *AppAPI) bool {
	return trayIcon != nil && !quitting.Load() && a.store.Snapshot().Settings.CloseToTray
}

// menuAtIcon reports whether the pointer is on the icon (with a little
// slack), where a menu centered on the icon belongs.
func menuAtIcon(icon mygo.Rectangle, cursor mygo.Point) bool {
	const slack = 8
	if icon.Width <= 0 || icon.Height <= 0 {
		return false
	}
	return cursor.X >= icon.X-slack && cursor.X <= icon.X+icon.Width+slack && cursor.Y >= icon.Y-slack && cursor.Y <= icon.Y+icon.Height+slack
}
