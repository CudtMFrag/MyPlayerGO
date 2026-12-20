//go:build !windows && !darwin

package service

func freeBytes(dir string) (int64, bool) { return 0, false }

func appsUseLightTheme() bool { return true }
