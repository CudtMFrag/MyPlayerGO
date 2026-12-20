//go:build !windows

package mpv

import (
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync/atomic"
	"time"
)

var ipcSeq atomic.Int64

func ipcAddress(kind string, id int64) (string, func()) {
	seq := ipcSeq.Add(1)
	base := fmt.Sprintf("mpg-%s-%d-%d.sock", kind, os.Getpid(), seq)
	p := filepath.Join(os.TempDir(), base)
	// macOS sockaddr_un.sun_path is limited to 104 bytes including the NUL terminator.
	if len(p) >= 100 {
		p = filepath.Join("/tmp", base)
	}
	_ = os.Remove(p)
	return p, func() { _ = os.Remove(p) }
}

func dialIPC(path string, timeout time.Duration) (io.ReadWriteCloser, error) {
	deadline := time.Now().Add(timeout)
	backoff := 2 * time.Millisecond
	for {
		rem := time.Until(deadline)
		if rem <= 0 {
			rem = 50 * time.Millisecond
		}
		if rem > 250*time.Millisecond {
			rem = 250 * time.Millisecond
		}
		conn, err := net.DialTimeout("unix", path, rem)
		if err == nil {
			return conn, nil
		}
		if time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(backoff)
		if backoff < 40*time.Millisecond {
			backoff *= 2
			if backoff > 40*time.Millisecond {
				backoff = 40 * time.Millisecond
			}
		}
	}
}

func locateMpv(portableRoot string) string {
	var candidates []string
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "mpv"),
			filepath.Join(exeDir, "..", "Resources", "runtime", "mpv", "mpv"),
		)
	}
	candidates = append(candidates,
		filepath.Join(portableRoot, "runtime", "mpv", "mpv"),
		filepath.Join(portableRoot, "mpv"),
	)
	if wd, err := os.Getwd(); err == nil {
		candidates = append(candidates,
			filepath.Join(wd, "dist", "libmpv-macos", "bin", "mpv"),
		)
	}
	for _, p := range candidates {
		clean := filepath.Clean(p)
		if fi, err := os.Stat(clean); err == nil && !fi.IsDir() {
			return clean
		}
	}
	if p, err := exec.LookPath("mpv"); err == nil {
		return p
	}
	for _, p := range []string{"/opt/homebrew/bin/mpv", "/usr/local/bin/mpv"} {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}
