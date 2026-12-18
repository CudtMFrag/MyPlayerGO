package mpv

// A disc played through libbluray (bd://, the menu mode) is read by mpv
// itself over the Windows share, outside its stream cache: cache-speed
// stays 0. The read rate is then mpv's process I/O, sampled once a second.

import (
	"os/exec"
	"syscall"
	"time"
	"unsafe"
)

var procGetProcessIoCounters = syscall.NewLazyDLL("kernel32.dll").NewProc("GetProcessIoCounters")

type ioCounters struct {
	ReadOps, WriteOps, OtherOps       uint64
	ReadBytes, WriteBytes, OtherBytes uint64
}

func processReadBytes(pid uint32) (uint64, bool) {
	const processQueryLimitedInformation = 0x1000
	h, err := syscall.OpenProcess(processQueryLimitedInformation, false, pid)
	if err != nil {
		return 0, false
	}
	defer syscall.CloseHandle(h)
	var c ioCounters
	if r, _, _ := procGetProcessIoCounters.Call(uintptr(h), uintptr(unsafe.Pointer(&c))); r == 0 {
		return 0, false
	}
	return c.ReadBytes, true
}

// watchDiscRead reports a bd:// session's read rate as its network speed
// until the session (seq) or the process ends.
func (c *Controller) watchDiscRead(cmd *exec.Cmd, seq int64) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	pid := uint32(cmd.Process.Pid)
	last, ok := processReadBytes(pid)
	if !ok {
		return
	}
	lastAt := time.Now()
	t := time.NewTicker(time.Second)
	defer t.Stop()
	speed := 0.0
	for range t.C {
		n, ok := processReadBytes(pid)
		c.mu.Lock()
		if !ok || seq != c.sessionSeq.Load() || c.cmd != cmd {
			c.ioSpeed = false
			c.mu.Unlock()
			return
		}
		now := time.Now()
		if dt := now.Sub(lastAt).Seconds(); dt > 0 && n >= last {
			// Smoothed a little: libbluray reads in bursts.
			speed = 0.5*speed + 0.5*float64(n-last)/dt
		}
		last, lastAt = n, now
		c.ioSpeed = true
		c.snap.NetSpeed = speed
		c.fastDirty = true
		c.mu.Unlock()
	}
}
