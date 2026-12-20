//go:build !windows

package mpv

import "os/exec"

func (c *Controller) watchDiscRead(cmd *exec.Cmd, seq int64) {}
