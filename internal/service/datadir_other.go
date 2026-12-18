//go:build !windows

package service

func freeBytes(dir string) (int64, bool) { return 0, false }

func appsUseLightTheme() bool { return true }
