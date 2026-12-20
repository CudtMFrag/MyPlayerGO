//go:build darwin

package service

import (
	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/winx"
)

// On macOS the player window typically floats alongside the library window, so
// the sidebar's mini player remains visible even while the player window has
// focus. Measure audio levels whenever the library window is visible on screen
// (not hidden, minimized, or completely occluded by a full-screen player or
// another window).
func mainWindowShowsLevel(mw *mygo.Window) bool {
	return mw != nil && !mw.IsDestroyed() && !mw.IsMinimized() && winx.WindowVisibleOnScreen(mw.NativeHandle())
}
