//go:build windows

package mpv

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

func ipcAddress(kind string, id int64) (string, func()) {
	if id == 0 {
		return fmt.Sprintf(`\\.\pipe\myplayergo-%s-%d`, kind, os.Getpid()), func() {}
	}
	return fmt.Sprintf(`\\.\pipe\myplayergo-%s-%d-%d`, kind, os.Getpid(), id), func() {}
}

func dialIPC(path string, timeout time.Duration) (io.ReadWriteCloser, error) {
	deadline := time.Now().Add(timeout)
	for {
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err == nil {
			return f, nil
		}
		if time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(40 * time.Millisecond)
	}
}

func locateMpv(portableRoot string) string {
	candidates := []string{
		filepath.Join(portableRoot, "runtime", "mpv", "mpv.exe"),
		filepath.Join(portableRoot, "mpv.exe"),
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("mpv.exe"); err == nil {
		return p
	}
	return ""
}

func gpuAPIArgs() []string {
	return []string{"--gpu-api=d3d11"}
}

func hwdecArg(mode string) string { return mode }

func shaderRoot(portableRoot, _ string) string { return portableRoot }

func locateLibmpv(portableRoot string) string { return "" }

func probeLibmpvVersion(libPath string) string { return "" }

func startLibmpv(libPath string, opts []string) (mpvProc, error) {
	return nil, errors.New("in-process libmpv not used on Windows")
}
