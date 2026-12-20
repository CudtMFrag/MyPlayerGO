//go:build darwin

package store

import (
	"os"
	"path/filepath"
)

func defaultDataHome(root string, installed bool) (home, def string) {
	base, err := os.UserConfigDir()
	if err != nil || base == "" {
		if h, herr := os.UserHomeDir(); herr == nil && h != "" {
			base = filepath.Join(h, "Library", "Application Support")
		}
	}
	if base == "" {
		return root, filepath.Join(root, "data")
	}
	dir := filepath.Join(base, "MyPlayerGO")
	return dir, dir
}
