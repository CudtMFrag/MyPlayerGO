//go:build !windows && !darwin

package service

func systemSubtitleFonts(bool) []SubtitleFont { return nil }
