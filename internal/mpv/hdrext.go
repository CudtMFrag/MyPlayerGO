package mpv

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/shaders"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

/*
 * The HDR extensions: HDR 分析 (the analysis shader, built by
 * build/tools/extpack from internal/shaders and stamped with its ABI) and
 * the HDR mapping presets (a JSON of tone mapping settings; none is
 * published now: OLED 暗室 was retired after 0.0.15).
 * Both are unpacked into <data>\extensions\<dir> by the extension
 * download; nothing here is written by the app itself.
 */

// HDRAnalysisDir is where the HDR 分析 extension keeps its shader.
func HDRAnalysisDir(dataDir string) string {
	return filepath.Join(dataDir, "extensions", "hdr-analysis")
}

// HDRAnalysisStamp is the extension's stamp file.
type HDRAnalysisStamp struct {
	ABI int `json:"abi"`
}

// HDRAnalysisState says what dir holds: "ok" (a shader this build can
// load), "outdated" (a shader stamped with another ABI: it needs the
// extension's update) or "" (none).
func HDRAnalysisState(dir string) string {
	if !filesPresent(dir, []string{shaders.HDRAnalysisFile, shaders.HDRAnalysisStamp}) {
		return ""
	}
	var st HDRAnalysisStamp
	raw, err := os.ReadFile(filepath.Join(dir, shaders.HDRAnalysisStamp))
	if err != nil || json.Unmarshal(raw, &st) != nil || st.ABI != shaders.HDRAnalysisABI {
		return "outdated"
	}
	return "ok"
}

// HDRAnalysisValid says dir holds an HDR 分析 shader with a stamp (of any
// ABI: an outdated copy is still an installed one).
func HDRAnalysisValid(dir string) bool { return HDRAnalysisState(dir) != "" }

// analysisShader is the HDR 分析 shader mpv may load: "" when the
// extension is missing, switched off or doesn't fit this build.
func (c *Controller) analysisShader() string {
	dir := HDRAnalysisDir(c.dataDir())
	if HDRAnalysisState(dir) != "ok" {
		return ""
	}
	if c.store != nil {
		for _, e := range c.store.Snapshot().Extensions {
			if e.ID == "ext-hdr-falsecolor" && !e.Enabled {
				return ""
			}
		}
	}
	return filepath.Join(dir, shaders.HDRAnalysisFile)
}

// RefreshHdr applies the HDR look and the shader list again after an
// extension came or went: HDR 分析 leaves the list when its files are
// gone, a preset's curve and peak when it is.
func (c *Controller) RefreshHdr() {
	c.mu.Lock()
	c.toneSent = ""
	c.mu.Unlock()
	c.applyTone()
	c.syncShaders()
}

/* ---------- HDR mapping presets ---------- */

// HdrPreset is a mapping preset an extension brings: HDR mapping settings
// (store.HdrToneMappingSettings fields) under a name. Choosing it copies
// them into the player's settings with Preset set to its ID, which makes
// the controller honour its curve, contrast recovery and display peak.
type HdrPreset struct {
	ID     string                       `json:"id"`
	Name   string                       `json:"name"`
	NameEn string                       `json:"nameEn,omitempty"`
	Hdr    store.HdrToneMappingSettings `json:"hdr"`
}

// HdrPresetFile is the preset inside its extension's folder.
const HdrPresetFile = "preset.json"

// HdrPresetDirs are the preset extensions' folders under <data>\extensions
// (none at the moment).
var HdrPresetDirs = []string{}

// HdrPresetDir is a preset extension's folder.
func HdrPresetDir(dataDir, dir string) string {
	return filepath.Join(dataDir, "extensions", dir)
}

// ReadHdrPreset reads and checks dir's preset.
func ReadHdrPreset(dir string) (HdrPreset, bool) {
	var p HdrPreset
	raw, err := os.ReadFile(filepath.Join(dir, HdrPresetFile))
	if err != nil || json.Unmarshal(raw, &p) != nil {
		return HdrPreset{}, false
	}
	p.ID = strings.TrimSpace(p.ID)
	if p.ID == "" || p.Name == "" || !knownCurve(p.Hdr.Algorithm) {
		return HdrPreset{}, false
	}
	p.Hdr.Preset = p.ID
	return p, true
}

// HdrPresetValid says dir holds a usable preset.
func HdrPresetValid(dir string) bool {
	_, ok := ReadHdrPreset(dir)
	return ok
}

// HdrPresets are the installed presets.
func HdrPresets(dataDir string) []HdrPreset {
	out := []HdrPreset{}
	for _, d := range HdrPresetDirs {
		if p, ok := ReadHdrPreset(HdrPresetDir(dataDir, d)); ok {
			out = append(out, p)
		}
	}
	return out
}

// hdrPresetInstalled says the preset id is installed.
func hdrPresetInstalled(dataDir, id string) bool {
	if id == "" {
		return false
	}
	for _, p := range HdrPresets(dataDir) {
		if p.ID == id {
			return true
		}
	}
	return false
}

// knownCurve is a tone mapping curve a preset may ask mpv for.
func knownCurve(c string) bool {
	switch c {
	case "bt.2390", "bt.2446a", "spline", "st2094-40", "st2094-10", "hable", "mobius", "reinhard", "clip":
		return true
	}
	return false
}
