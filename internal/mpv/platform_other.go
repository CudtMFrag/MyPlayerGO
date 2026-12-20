//go:build !windows && !darwin

package mpv

import "errors"

func gpuAPIArgs() []string { return nil }

func hwdecArg(mode string) string { return mode }

func shaderRoot(portableRoot, _ string) string { return portableRoot }

func locateLibmpv(portableRoot string) string { return "" }

func probeLibmpvVersion(libPath string) string { return "" }

func startLibmpv(libPath string, opts []string) (mpvProc, error) {
	return nil, errors.New("in-process libmpv not supported on this platform")
}
