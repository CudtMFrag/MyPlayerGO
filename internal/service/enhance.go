package service

import (
	"strings"
	"sync"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/winx"
)

// EnhanceCaps is what the 画质增强 panel may offer on this computer.
type EnhanceCaps struct {
	// GpuName and GpuVendor ("nvidia", "amd", "intel", "other", "" unknown)
	// are the adapter mpv renders on: DXGI's first.
	GpuName   string            `json:"gpuName"`
	GpuVendor string            `json:"gpuVendor"`
	Adapters  []winx.GPUAdapter `json:"adapters"`
	// Anime4K: the downloaded shaders are in place and mpv is there.
	Anime4K bool `json:"anime4k"`
	// Extensions is the extension list (the player's panels hide what is
	// switched off and offer the downloads of 画面增强 and HDR 分析).
	Extensions []store.ExtensionItem `json:"extensions"`
	// NvidiaVSR / NvidiaHDR: an NVIDIA RTX card renders (RTX Video Super
	// Resolution and RTX Video HDR; the driver's own RTX Video switches
	// must be on too). IntelVSR: an Intel GPU renders.
	NvidiaVSR bool `json:"nvidiaVsr"`
	NvidiaHDR bool `json:"nvidiaHdr"`
	IntelVSR  bool `json:"intelVsr"`
	// AmdFRC: an AMD GPU renders, whose driver can interpolate frames.
	AmdFRC bool `json:"amdFrc"`
	// NvidiaInterp: NVIDIA AI 插帧 is installed and runs on this card.
	NvidiaInterp bool `json:"nvidiaInterp"`
	// HwNote says why the hardware features are off, when they are.
	HwNote string `json:"hwNote"`
	// Current is the setup in use.
	Current mpv.Enhance `json:"current"`
}

var (
	gpuOnce sync.Once
	gpuList []winx.GPUAdapter
)

func gpuAdapters() []winx.GPUAdapter {
	gpuOnce.Do(func() {
		gpuList, _ = winx.GPUAdapters()
	})
	return gpuList
}

// enhanceCapsFor works out the offer from the adapters (first = mpv's).
func enhanceCapsFor(ads []winx.GPUAdapter) EnhanceCaps {
	c := EnhanceCaps{Adapters: ads}
	if len(ads) == 0 {
		c.HwNote = i18n.T("enhance.gpuUnknown")
		return c
	}
	p := ads[0]
	c.GpuName, c.GpuVendor = p.Name, p.Vendor
	name := strings.ToUpper(p.Name)
	switch p.Vendor {
	case "nvidia":
		// RTX Video needs an RTX card (20 series and later).
		if strings.Contains(name, "RTX") {
			c.NvidiaVSR, c.NvidiaHDR = true, true
		} else {
			c.HwNote = i18n.T("enhance.needRtx")
		}
	case "amd":
		c.AmdFRC = true
		c.HwNote = i18n.T("enhance.needRtx")
	case "intel":
		c.IntelVSR = true
		c.HwNote = i18n.T("enhance.needRtx")
	default:
		c.HwNote = i18n.T("enhance.needRtx")
	}
	// A second card that mpv doesn't render on (a laptop's dGPU, say).
	if !c.NvidiaVSR {
		for _, a := range ads[1:] {
			if a.Vendor == "nvidia" && strings.Contains(strings.ToUpper(a.Name), "RTX") {
				c.HwNote = i18n.T("enhance.wrongGpu", p.Name, a.Name)
				break
			}
		}
	}
	return c
}

// EnhanceCaps reports the GPU and which 画质增强 features it can run.
func (a *AppAPI) EnhanceCaps() EnhanceCaps {
	c := enhanceCapsFor(gpuAdapters())
	if a.store != nil {
		c.Extensions = a.store.Snapshot().Extensions
	}
	if a.mpv != nil {
		c.Anime4K = a.mpv.Available() && a.mpv.Anime4KReady()
		c.Current = a.mpv.EnhanceState()
	}
	c.NvidiaInterp = a.nvidiaInterpOn()
	return c
}

// MpvApplyEnhance takes a 画质增强 setup; what the GPU can't run and what
// the extensions don't allow (switched off, not downloaded) are dropped.
// It stays in force for later files.
func (a *AppAPI) MpvApplyEnhance(e mpv.Enhance) error {
	enhWant.Lock()
	enhWant.e, enhWant.set = e, true
	enhWant.Unlock()
	return a.mpv.ApplyEnhance(a.gatedEnhance(e))
}

// gatedEnhance is e without what this computer or the extensions rule out.
func (a *AppAPI) gatedEnhance(e mpv.Enhance) mpv.Enhance {
	c := enhanceCapsFor(gpuAdapters())
	if !c.NvidiaVSR {
		e.NvidiaVSR = false
	}
	if !c.NvidiaHDR {
		e.NvidiaHDR = false
	}
	if !c.IntelVSR {
		e.IntelVSR = false
	}
	if !c.AmdFRC && e.Interp == "amd" {
		e.Interp = "motion"
	}
	if e.Interp == "nvidia" && !a.nvidiaInterpOn() {
		e.Interp = ""
	}
	return gateEnhance(e, a.store.Snapshot().Extensions, a.store.DataDir)
}
