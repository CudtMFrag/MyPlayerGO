//go:build darwin

package store

import (
	"os"
	"path/filepath"
)

func defaultFallbackFont() string { return "PingFang SC" }

func defaultHwdecMode() string { return "videotoolbox" }

func normalizeFallbackFont(f string) string {
	if f == "" {
		return defaultFallbackFont()
	}
	if f == "Microsoft YaHei" && !hasMacFont("msyh*") {
		return defaultFallbackFont()
	}
	return f
}

func normalizeHwdecMode(m string) string {
	if m == "" || m == "d3d11va" {
		return defaultHwdecMode()
	}
	return m
}

func hasMacFont(pattern string) bool {
	dirs := []string{"/Library/Fonts"}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		dirs = append(dirs, filepath.Join(h, "Library", "Fonts"))
	}
	for _, d := range dirs {
		if m, _ := filepath.Glob(filepath.Join(d, pattern)); len(m) > 0 {
			return true
		}
	}
	return false
}
