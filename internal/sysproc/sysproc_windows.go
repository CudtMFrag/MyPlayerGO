//go:build windows

package sysproc

import (
	"os/exec"
	"syscall"
)

// Background sets Windows process creation attributes on cmd.
func Background(cmd *exec.Cmd, hide bool, flags uint32) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    hide,
		CreationFlags: flags,
	}
}
