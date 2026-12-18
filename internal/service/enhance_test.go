package service

import (
	"strings"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/winx"
)

func TestEnhanceCapsFor(t *testing.T) {
	amd := winx.GPUAdapter{Name: "AMD Radeon 880M Graphics", Vendor: "amd", VendorID: 0x1002}
	rtx := winx.GPUAdapter{Name: "NVIDIA GeForce RTX 4070", Vendor: "nvidia", VendorID: 0x10DE}
	gtx := winx.GPUAdapter{Name: "NVIDIA GeForce GTX 1660", Vendor: "nvidia", VendorID: 0x10DE}
	intel := winx.GPUAdapter{Name: "Intel(R) Arc(TM) Graphics", Vendor: "intel", VendorID: 0x8086}

	c := enhanceCapsFor([]winx.GPUAdapter{amd})
	if c.NvidiaVSR || c.NvidiaHDR || c.IntelVSR || c.HwNote != "需要 NVIDIA RTX 显卡" || c.GpuVendor != "amd" {
		t.Fatalf("amd: %+v", c)
	}
	c = enhanceCapsFor([]winx.GPUAdapter{rtx})
	if !c.NvidiaVSR || !c.NvidiaHDR || c.IntelVSR || c.HwNote != "" {
		t.Fatalf("rtx: %+v", c)
	}
	c = enhanceCapsFor([]winx.GPUAdapter{gtx})
	if c.NvidiaVSR || c.NvidiaHDR {
		t.Fatalf("gtx: %+v", c)
	}
	c = enhanceCapsFor([]winx.GPUAdapter{intel})
	if !c.IntelVSR || c.NvidiaVSR {
		t.Fatalf("intel: %+v", c)
	}
	// An RTX card that isn't the one rendering.
	c = enhanceCapsFor([]winx.GPUAdapter{amd, rtx})
	if c.NvidiaVSR || !strings.Contains(c.HwNote, "Windows 图形设置") {
		t.Fatalf("hybrid: %+v", c)
	}
	if c := enhanceCapsFor(nil); c.NvidiaVSR || c.HwNote == "" {
		t.Fatalf("none: %+v", c)
	}
}

func TestGPUAdaptersEnumerates(t *testing.T) {
	ads, err := winx.GPUAdapters()
	if err != nil {
		t.Skip("DXGI unavailable:", err)
	}
	for _, a := range ads {
		if a.Name == "" || a.Vendor == "" {
			t.Fatalf("bad adapter %+v", a)
		}
		t.Logf("adapter: %+v", a)
	}
}

func TestEnhanceCapsListsExtensions(t *testing.T) {
	a := newTestAPI(t)
	c := a.EnhanceCaps()
	// The whole list (the player offers 画面增强's and HDR 分析's downloads).
	e := find(c.Extensions, extEnhance)
	if len(c.Extensions) != len(a.store.Snapshot().Extensions) || e.Enhance == nil || e.Installed || find(c.Extensions, extHDR).ID == "" || c.Anime4K {
		t.Fatalf("caps: %+v, anime4k=%v", c.Extensions, c.Anime4K)
	}
}
