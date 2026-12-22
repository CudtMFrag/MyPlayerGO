package mpv

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/winx"
)

/*
 * NVIDIA AI 插帧: NVIDIA Video Frame Generation in mpv's filter chain. The
 * extension brings VapourSynth (with the Python it needs), a filter for it
 * and the program that filter starts, vfg-worker.exe (build/tools/vsvfx).
 * NVIDIA's libraries aren't in it: the user downloads them from NVIDIA after
 * accepting its licence, and only the worker loads them, never mpv.
 */

// NVIDIA's Video Effects package for Python, whose libraries are used: only
// the ones for frame generation, with the package's licences and notices.
// NvidiaVfxSize is what that takes to download.
const (
	NvidiaVfxURL     = "https://pypi.nvidia.com/nvidia-vfx/nvidia_vfx-0.2.1.0-cp312-abi3-win_amd64.whl"
	NvidiaVfxVersion = "0.2.1.0"
	NvidiaVfxSize    = 187784944
	NvidiaLicenseURL = "https://www.nvidia.com/en-us/agreements/enterprise-software/nvidia-software-license-agreement/"
	NvidiaTermsURL   = "https://www.nvidia.com/en-us/agreements/enterprise-software/product-specific-terms-for-ai-products/"
)

// NvidiaVfxSHA256 are the libraries as NVIDIA published them.
var NvidiaVfxSHA256 = map[string]string{
	"nvvfx/libs/nvVFXVideoFrameGeneration.dll": "1101955d455314ee7ed268d65c7351d40277b7232afde28518d2d91c256a3a56",
	"nvvfx/libs/NVVideoEffects.dll":            "c0c6df9719de374df252fa43532f08c7e0d5e29bee30672ee552de0566c1331f",
	"nvvfx/libs/NVCVImage.dll":                 "b3ec1993e8393970ed19f7e34a9851560dea46659376ee9296a57a7e820337d8",
	"nvvfx/libs/cudart64_12.dll":               "3e9946360ba7b0e7bd730d77e4ca95a5977124a9ddc7cbdf1c57b66a871e91ce",
}

const nvidiaWorker = "vfg-worker.exe"

// NvidiaInterpDir is the extension's folder.
func NvidiaInterpDir(dataDir string) string {
	return filepath.Join(dataDir, "extensions", "nvidia-interp")
}

// NvidiaVfxDir is where NVIDIA's files are, laid out as in its package. It is
// a folder of its own, so an update of the extension leaves it alone.
func NvidiaVfxDir(dataDir string) string {
	return filepath.Join(dataDir, "extensions", "nvidia-vfx")
}

// NvidiaWorker is the program that runs NVIDIA's libraries.
func NvidiaWorker(dataDir string) string {
	return filepath.Join(NvidiaInterpDir(dataDir), nvidiaWorker)
}

func vsscriptPath(dataDir string) string {
	return filepath.Join(NvidiaInterpDir(dataDir), "Lib", "site-packages", "vapoursynth", "vsscript.dll")
}

// NvidiaInterpValid checks the extension's files.
func NvidiaInterpValid(dir string) bool {
	vs := filepath.Join("Lib", "site-packages", "vapoursynth")
	return runtime.GOOS == "windows" && filesPresent(dir, []string{
		"python.exe", "python3.dll", "vsvfx.dll", nvidiaWorker, "vfg.vpy",
		filepath.Join(vs, "vsscript.dll"), filepath.Join(vs, "libvapoursynth.dll"), filepath.Join(vs, "vapoursynth.pyd"),
	})
}

// CheckNvidiaVfx checks an unpacked package: its licences are there, and
// every library in it is signed by NVIDIA.
func CheckNvidiaVfx(dir string) error {
	if m, _ := filepath.Glob(filepath.Join(dir, "nvidia_vfx-*.dist-info", "licenses")); len(m) == 0 {
		return errors.New("no licenses folder")
	}
	libs := nvidiaLibs(dir)
	if !filesPresent(libs, nvidiaNeeded) {
		return errors.New("a library is missing")
	}
	all, err := filepath.Glob(filepath.Join(libs, "*.dll"))
	if err != nil {
		return err
	}
	for _, p := range all {
		if err := winx.VerifyNvidiaSignature(p); err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
	}
	return nil
}

func nvidiaLibs(dir string) string { return filepath.Join(dir, "nvvfx", "libs") }

// nvidiaNeeded are the libraries the worker can't start without.
var nvidiaNeeded = []string{"nvVFXVideoFrameGeneration.dll", "NVVideoEffects.dll", "NVCVImage.dll", "cudart64_12.dll"}

// nvidiaChecked remembers the files found to be NVIDIA's (path, size and
// time of change): checking reads them whole, some 200 MB.
var nvidiaChecked sync.Map

// NvidiaVfxReady says NVIDIA's libraries are installed and still NVIDIA's.
func NvidiaVfxReady(dataDir string) bool {
	if runtime.GOOS != "windows" {
		return false
	}
	libs := nvidiaLibs(NvidiaVfxDir(dataDir))
	for _, n := range nvidiaNeeded {
		p := filepath.Join(libs, n)
		fi, err := os.Stat(p)
		if err != nil {
			return false
		}
		key := fmt.Sprintf("%s|%d|%d", p, fi.Size(), fi.ModTime().UnixNano())
		ok, known := nvidiaChecked.Load(key)
		if !known {
			ok = winx.VerifyNvidiaSignature(p) == nil
			nvidiaChecked.Store(key, ok)
		}
		if ok != true {
			return false
		}
	}
	return true
}

// NvidiaInterpReady says everything NVIDIA AI 插帧 needs is on disk.
func NvidiaInterpReady(dataDir string) bool {
	return NvidiaInterpValid(NvidiaInterpDir(dataDir)) && NvidiaVfxReady(dataDir)
}

// nvidiaInterpEnv tells mpv where VapourSynth is. The extension may arrive
// while mpv runs, so it is set whether or not it is there yet.
func nvidiaInterpEnv(dataDir string, env []string) []string {
	vs := vsscriptPath(dataDir)
	cur := os.Getenv("PATH")
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && strings.EqualFold(k, "PATH") {
			cur = v
		}
	}
	// Last in PATH: the C++ runtime beside it, for a Windows without one.
	return []string{"VSSCRIPT_PATH=" + vs, "PATH=" + strings.TrimSuffix(cur, ";") + ";" + filepath.Dir(vs)}
}

// Sizes in pixels: 4x is for films up to 1080p, and above 4K there is none.
const (
	nvidia4xPixels  = 1920 * 1088
	nvidiaMaxPixels = 4096 * 2304
)

// nvidiaInterpRate is how many times the film's rate NVIDIA's interpolation
// makes, 0 for none. Never more than the display shows. None for Dolby
// Vision: its metadata tells how to turn each frame's own values into
// colours, which a frame made between two has none for.
func nvidiaInterpRate(want, w, h int, fps, displayFps float64, dovi bool) int {
	if dovi || w*h > nvidiaMaxPixels {
		return 0
	}
	rate := 2
	if want == 4 && w*h <= nvidia4xPixels {
		rate = 4
	}
	for ; rate >= 2; rate /= 2 {
		if fps <= 0 || displayFps <= 0 || fps*float64(rate) <= displayFps+0.5 {
			return rate
		}
	}
	return 0
}

// nvidiaFilter is the filter for a rate. It is given frames in memory: the
// one worker shares them with is not mpv's Direct3D device.
func nvidiaFilter(dataDir string, rate int) string {
	script := filepath.ToSlash(filepath.Join(NvidiaInterpDir(dataDir), "vfg.vpy"))
	return fmt.Sprintf("@mpgnvfg:vapoursynth=file=%%%d%%%s:buffered-frames=4:concurrent-frames=2:user-data=%d", len(script), script, rate)
}

func (c *Controller) hwdecSetting() string {
	mode := "auto"
	if c.store != nil {
		mode = c.store.Snapshot().Settings.HwdecMode
	}
	return hwdecArg(mode)
}

// copyHwdec is the decoding that leaves its frames in memory.
func copyHwdec(mode string) string {
	if mode == "no" || strings.HasSuffix(mode, "-copy") {
		return mode
	}
	return "d3d11va-copy"
}

// nvidiaInterpRuns says the worker is up. The filter shows the film's own
// frames again without it, at the same doubled rate.
func (c *Controller) nvidiaInterpRuns() bool {
	c.mu.Lock()
	pid := 0
	if c.cmd != nil && c.cmd.Process != nil {
		pid = c.cmd.Process.Pid
	}
	c.mu.Unlock()
	return pid != 0 && winx.HasChild(pid, nvidiaWorker)
}
