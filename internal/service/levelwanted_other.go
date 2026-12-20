//go:build !darwin

package service

import "github.com/egoist/mygo"

func mainWindowShowsLevel(mw *mygo.Window) bool {
	return mw != nil && !mw.IsDestroyed() && mw.IsFocused() && !mw.IsMinimized()
}
