//go:build !windows && !darwin

package service

import (
	"os"
	"path/filepath"
)

func defaultDownloadDir() string {
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, "Videos", "MyPlayerGO")
	}
	return filepath.Join(os.TempDir(), "MyPlayerGO")
}
