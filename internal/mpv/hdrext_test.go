package mpv

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/shaders"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

func TestAnalysisShaderNeedsItsExtension(t *testing.T) {
	root := t.TempDir()
	c := &Controller{portableRoot: root}
	if c.analysisShader() != "" {
		t.Fatal("no extension: no shader")
	}
	dir := HDRAnalysisDir(c.dataDir())
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, shaders.HDRAnalysisFile), []byte("//!HOOK MAIN\n"), 0o644)
	if c.analysisShader() != "" || HDRAnalysisState(dir) != "" {
		t.Fatal("a shader without its stamp is not installed")
	}
	stamp := func(abi int) {
		_ = os.WriteFile(filepath.Join(dir, shaders.HDRAnalysisStamp), []byte(fmt.Sprintf(`{"abi": %d}`, abi)), 0o644)
	}
	stamp(shaders.HDRAnalysisABI + 1)
	if c.analysisShader() != "" || HDRAnalysisState(dir) != "outdated" {
		t.Fatal("another ABI: outdated, never loaded")
	}
	stamp(shaders.HDRAnalysisABI)
	if got := c.analysisShader(); got != filepath.Join(dir, shaders.HDRAnalysisFile) || HDRAnalysisState(dir) != "ok" {
		t.Fatalf("fitting copy: %q", got)
	}
}

func TestHdrPresetCurve(t *testing.T) {
	root := t.TempDir()
	old := HdrPresetDirs
	HdrPresetDirs = []string{"test-preset"} // none is published now
	t.Cleanup(func() { HdrPresetDirs = old })
	h := store.HdrToneMappingSettings{Algorithm: "bt.2446a", ContrastRecovery: 0.3, TargetPeak: 800, ToneMode: "detail", Preset: "test-dark-room"}
	if hdrPresetInstalled(root, h.Preset) {
		t.Fatal("not installed")
	}
	// Not installed: the look's curve, and the preset's peak is not
	// taken as a plain setting (it would treat an SDR display as HDR).
	if c, k, r := presetCurve(h, false); c != "bt.2390" || k != 1.6 || r != 0.3 {
		t.Fatalf("look: %s %v %v", c, k, r)
	}
	if strings.Contains(strings.Join(hdrArgs(h, false), " "), "--target-peak") {
		t.Fatal("a missing preset's peak applied")
	}
	plain := h
	plain.Preset = ""
	if !strings.Contains(strings.Join(hdrArgs(plain, false), " "), "--target-peak=800") {
		t.Fatal("plain settings keep their peak")
	}
	dir := HdrPresetDir(root, "test-preset")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, HdrPresetFile), []byte(`{"id":"test-dark-room","name":"测试","hdr":{"algorithm":"bt.2446a","targetPeak":800,"contrastRecovery":0.3}}`), 0o644)
	if !hdrPresetInstalled(root, h.Preset) || len(HdrPresets(root)) != 1 {
		t.Fatal("installed")
	}
	if c, k, r := presetCurve(h, true); c != "bt.2446a" || k != 1.0 || r != 0.3 {
		t.Fatalf("preset: %s %v %v", c, k, r)
	}
	// A preset's peak waits for applyTone (HDR displays only).
	if args := strings.Join(hdrArgs(h, true), " "); strings.Contains(args, "--target-peak") || !strings.Contains(args, "--tone-mapping=bt.2446a") {
		t.Fatalf("preset args: %s", args)
	}
	_ = os.WriteFile(filepath.Join(dir, HdrPresetFile), []byte(`{"id":"x","name":"x","hdr":{"algorithm":"nonsense"}}`), 0o644)
	if HdrPresetValid(dir) {
		t.Fatal("an unknown curve is refused")
	}
}
