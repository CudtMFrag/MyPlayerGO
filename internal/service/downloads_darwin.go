//go:build darwin

package service

import (
	"os"
	"path/filepath"
)

func defaultDownloadDir() string {
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, "Movies", "MyPlayerGO")
	}
	return filepath.Join(os.TempDir(), "MyPlayerGO")
}
