//go:build !windows && !darwin

package service

func systemLight() bool { return true }
