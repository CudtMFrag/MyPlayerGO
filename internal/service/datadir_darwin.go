//go:build darwin

package service

import (
	"math"
	"syscall"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/winx"
)

func freeBytes(dir string) (int64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	bavail := uint64(st.Bavail)
	bsize := uint64(st.Bsize)
	if bsize == 0 {
		return 0, false
	}
	if bavail > uint64(math.MaxInt64)/bsize {
		return math.MaxInt64, true
	}
	return int64(bavail * bsize), true
}

func appsUseLightTheme() bool { return winx.SystemLightTheme() }
