//go:build !windows

package sysproc

import "os/exec"

// Background is a no-op on non-Windows platforms.
func Background(cmd *exec.Cmd, hide bool, flags uint32) {}
