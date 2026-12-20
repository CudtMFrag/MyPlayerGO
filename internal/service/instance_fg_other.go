//go:build !windows

package service

func allowForeground(pid int) {}
