package service

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

// defaultDownloadDir is the user's Videos folder + MyPlayerGO.
func defaultDownloadDir() string {
	if p, err := windows.KnownFolderPath(windows.FOLDERID_Videos, 0); err == nil && p != "" {
		return filepath.Join(p, "MyPlayerGO")
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, "Videos", "MyPlayerGO")
	}
	return filepath.Join(os.TempDir(), "MyPlayerGO")
}
