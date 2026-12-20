//go:build !darwin

package store

import (
	"os"
	"path/filepath"
)

func defaultDataHome(root string, installed bool) (home, def string) {
	if installed {
		base := os.Getenv("APPDATA")
		if base == "" {
			base, _ = os.UserConfigDir()
		}
		dir := filepath.Join(base, "MyPlayerGO")
		return dir, dir
	}
	return root, filepath.Join(root, "data")
}
