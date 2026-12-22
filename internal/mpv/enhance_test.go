package mpv

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestAnime4KChainsUseInstalledFiles(t *testing.T) {
	files := Anime4KFiles()
	if len(files) != 14 {
		t.Fatalf("Anime4KFiles = %d files: %v", len(files), files)
	}
	for _, hq := range []bool{false, true} {
		for _, m := range []string{"a", "b", "c", "aa", "bb", "ca"} {
			chain := anime4kChain(m, hq)
			if len(chain) < 5 {
				t.Fatalf("mode %s hq=%v: short chain %v", m, hq, chain)
			}
			for _, f := range chain {
				if !slices.Contains(files, f) {
					t.Errorf("mode %s hq=%v: %s not in Anime4KFiles", m, hq, f)
				}
			}
		}
	}
	if anime4kChain("", false) != nil || anime4kChain("x", true) != nil {
		t.Fatal("off / unknown mode should have no shaders")
	}
}

func TestAnime4KPathsNeedInstall(t *testing.T) {
	root := t.TempDir()
	c := &Controller{portableRoot: root}
	// Without a store the data folder is the portable one.
	data := filepath.Join(root, "data")
	e := Enhance{Anime4K: "a"}
	if Anime4KInstalled(data) || c.anime4kPaths(e) != nil {
		t.Fatal("nothing downloaded: no Anime4K")
	}
	dir := Anime4KDir(data)
	if want := filepath.Join(root, "data", "extensions", "anime4k"); dir != want {
		t.Fatalf("dir %s", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, f := range anime4kChain("a", false) {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("//!HOOK MAIN"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// Mode A's files are there, the full set isn't yet.
	if Anime4KInstalled(data) {
		t.Fatal("partial set should not count as installed")
	}
	p := c.anime4kPaths(e)
	if len(p) != 6 || p[0] != filepath.Join(dir, "Anime4K_Clamp_Highlights.glsl") {
		t.Fatalf("paths %v", p)
	}
	if c.anime4kPaths(Enhance{Anime4K: "a", Anime4KHQ: true}) != nil {
		t.Fatal("HQ files missing: no chain")
	}
	for _, f := range Anime4KFiles() {
		_ = os.WriteFile(filepath.Join(dir, f), []byte("//!HOOK MAIN"), 0o644)
	}
	if !Anime4KInstalled(data) || !c.Anime4KReady() {
		t.Fatal("full set should be installed")
	}
}

func TestAnime4KChainMatchesOfficialPresets(t *testing.T) {
	// GLSL_Windows_High-end input.conf, CTRL+4 (Mode A+A HQ).
	want := "Clamp_Highlights Restore_CNN_VL Upscale_CNN_x2_VL Restore_CNN_M AutoDownscalePre_x2 AutoDownscalePre_x4 Upscale_CNN_x2_M"
	var got []string
	for _, f := range anime4kChain("aa", true) {
		got = append(got, strings.TrimSuffix(strings.TrimPrefix(f, "Anime4K_"), ".glsl"))
	}
	if strings.Join(got, " ") != want {
		t.Fatalf("A+A HQ = %v", got)
	}
	// GLSL_Windows_Low-end input.conf, CTRL+6 (Mode C+A Fast).
	want = "Clamp_Highlights Upscale_Denoise_CNN_x2_M AutoDownscalePre_x2 AutoDownscalePre_x4 Restore_CNN_S Upscale_CNN_x2_S"
	got = nil
	for _, f := range anime4kChain("ca", false) {
		got = append(got, strings.TrimSuffix(strings.TrimPrefix(f, "Anime4K_"), ".glsl"))
	}
	if strings.Join(got, " ") != want {
		t.Fatalf("C+A fast = %v", got)
	}
}

func TestWithAnime4K(t *testing.T) {
	root := t.TempDir()
	base := []string{
		filepath.Join(root, "runtime", "shaders", "tone-adjust.glsl"),
		filepath.Join(root, "runtime", "shaders", "island-blur.glsl"),
	}
	a := []string{
		filepath.Join(root, "runtime", "shaders", "anime4k", "Anime4K_Clamp_Highlights.glsl"),
		filepath.Join(root, "runtime", "shaders", "anime4k", "Anime4K_Upscale_CNN_x2_S.glsl"),
	}
	out, same := withAnime4K(base, a)
	if same || len(out) != 4 || out[0] != a[0] || out[3] != base[1] {
		t.Fatalf("add: %v %v", out, same)
	}
	if _, same := withAnime4K(out, a); !same {
		t.Fatal("already there should be same")
	}
	// Elsewhere in the list but in order still counts as there.
	moved := []string{base[0], a[0], a[1], base[1]}
	if _, same := withAnime4K(moved, a); !same {
		t.Fatal("moved but ordered should be same")
	}
	off, same := withAnime4K(out, nil)
	if same || len(off) != 2 || off[0] != base[0] {
		t.Fatalf("remove: %v %v", off, same)
	}
}

func TestEnhanceProps(t *testing.T) {
	e := Enhance{SdrToHdr: true, SdrToHdrPeak: 600, HdrCurve: "bt.2446a", HdrContrast: 0.6, HdrHighlights: "keep", HdrSaturation: 10}.Normalized()
	// SDR film, HDR output: inverse tone mapping with a curve that can.
	p := enhanceProps(e, false, true)
	if p["inverse-tone-mapping"] != true || p["tone-mapping"] != "spline" || p["target-peak"] != 600 || len(p) != 3 {
		t.Fatalf("sdr→hdr: %v", p)
	}
	// HDR film, SDR output: the HDR→SDR adjustments only.
	p = enhanceProps(e, true, false)
	if p["tone-mapping"] != "bt.2446a" || p["hdr-contrast-recovery"] != 0.6 || p["hdr-film-strength"] != 0.0 || p["saturation"] != 10 || p["inverse-tone-mapping"] != nil {
		t.Fatalf("hdr→sdr: %v", p)
	}
	// HDR on HDR and SDR on SDR: nothing.
	if len(enhanceProps(e, true, true)) != 0 || len(enhanceProps(e, false, false)) != 0 {
		t.Fatal("pass-through cases should want nothing")
	}
	// Peak 0 follows the display: target-peak is left alone.
	if _, ok := enhanceProps(Enhance{SdrToHdr: true}, false, true)["target-peak"]; ok {
		t.Fatal("display peak should not set target-peak")
	}
}

func TestNormalized(t *testing.T) {
	e := Enhance{Anime4K: "zz", Anime4KHQ: true, SdrToHdrPeak: 50, HdrCurve: "hable", HdrContrast: 9, HdrHighlights: "x", HdrSaturation: 99, NvidiaVSR: true, IntelVSR: true}.Normalized()
	if e.Anime4K != "" || e.Anime4KHQ || e.SdrToHdrPeak != 0 || e.HdrCurve != "" || e.HdrContrast != 1.5 || e.HdrHighlights != "" || e.HdrSaturation != 30 || e.IntelVSR {
		t.Fatalf("%+v", e)
	}
	if (Enhance{SdrToHdr: true, SdrToHdrPeak: 50}).Normalized().SdrToHdrPeak != 300 {
		t.Fatal("peak should clamp to 300")
	}
	if !(Enhance{}).Normalized().isDefault() {
		t.Fatal("zero should stay default")
	}
}

func TestVsrScaleAndFilter(t *testing.T) {
	cases := []struct{ v, s, want float64 }{
		{0, 1080, 0}, {1080, 0, 0}, {1080, 1080, 1}, {1080, 1150, 1}, {720, 1080, 1.5}, {1080, 1440, 1.5}, {1080, 2160, 2}, {480, 2160, 4}, {360, 2160, 4},
	}
	for _, c := range cases {
		if got := vsrScale(c.v, c.s); got != c.want {
			t.Errorf("vsrScale(%v,%v)=%v want %v", c.v, c.s, got, c.want)
		}
	}
	if f := vppFilter(Enhance{NvidiaVSR: true}, 2, false); f != "@mpgvpp:d3d11vpp=scaling-mode=nvidia:scale=2.00" {
		t.Fatal(f)
	}
	if f := vppFilter(Enhance{IntelVSR: true}, 1.5, true); f != "@mpgvpp:d3d11vpp=scaling-mode=intel:scale=1.50" {
		t.Fatal(f)
	}
	if f := vppFilter(Enhance{NvidiaVSR: true, NvidiaHDR: true}, 1, true); f != "@mpgvpp:d3d11vpp=nvidia-true-hdr=yes" {
		t.Fatal(f)
	}
	if f := vppFilter(Enhance{NvidiaHDR: true}, 2, false); f != "" {
		t.Fatal("RTX HDR without an SDR film on HDR output:", f)
	}
	if f := vppFilter(Enhance{NvidiaVSR: true}, 1, false); f != "" {
		t.Fatal("no enlargement should need no filter:", f)
	}
}

func TestInterp(t *testing.T) {
	for _, c := range []struct {
		want string
		dovi bool
		fps  float64
		got  string
	}{{"", false, 24, ""}, {"motion", true, 60, "motion"}, {"amd", false, 23.976, "amd"}, {"amd", true, 23.976, ""}, {"amd", false, 59.94, ""}} {
		if g := interpMode(Enhance{Interp: c.want}, c.dovi, c.fps, 0, 0, 0); g != c.got {
			t.Errorf("%+v: %q", c, g)
		}
	}
	if (Enhance{Interp: "x"}).Normalized().Interp != "" {
		t.Error("an unknown mode was kept")
	}

	ctl := &Controller{}
	r := &enhRun{}
	var sent []string
	refuse := false
	call := func(a ...any) error {
		sent = append(sent, fmt.Sprint(a...))
		if refuse {
			return errors.New("no")
		}
		return nil
	}
	step := func(in string, pass bool) string {
		sent = nil
		if interpChanges(r, in, pass) {
			if ctl.applyInterp(call, r.interp, in, pass) {
				r.interp, r.passed = in, pass
			} else {
				r.interp, r.interpBad = "", in
			}
		}
		return strings.Join(sent, "; ")
	}
	has := func(s string, parts ...string) {
		t.Helper()
		for _, p := range parts {
			if !strings.Contains(s, p) {
				t.Errorf("%q lacks %q", s, p)
			}
		}
	}
	has(step("motion", false), "display-resample", "motion")
	if s := step("motion", false); s != "" {
		t.Errorf("sent again: %s", s)
	}
	has(step("motion", true), "display-vdrop")
	has(step("amd", true), "interpolation", "amf_frc")
	has(step("", true), "remove")
	refuse = true
	has(step("amd", false), "amf_frc")
	if s := step("amd", false); s != "" {
		t.Errorf("a refused mode was tried again: %s", s)
	}
	refuse = false
	has(step("motion", false), "motion")
	has(step("", false), "interpolation", "audio")

	// NVIDIA's takes its frames from memory and gives the decoder back.
	has(step("nvidia:2", false), "hwdecd3d11va-copy", "vfpre@mpgnvfg:", "user-data=2")
	if s := step("nvidia:4", false); !strings.Contains(s, "user-data=4") || strings.Contains(s, "hwdec") {
		t.Errorf("another rate: %q", s)
	}
	has(step("", false), "vfremove@mpgnvfg", "hwdecauto")
	refuse = true
	has(step("nvidia:2", false), "vfpre", "hwdecauto")
}

func TestNvidiaInterpRate(t *testing.T) {
	for _, c := range []struct {
		want, w, h, fps, display int
		dovi                     bool
		rate                     int
	}{
		{2, 1920, 1080, 24, 240, false, 2},
		{4, 1920, 1080, 24, 240, false, 4},
		{4, 1920, 1088, 24, 240, false, 4},
		{4, 1080, 1920, 24, 240, false, 4},
		{4, 2560, 1440, 24, 240, false, 2},
		{4, 3840, 2160, 24, 240, false, 2},
		{2, 7680, 4320, 24, 240, false, 0},
		{4, 1920, 1080, 24, 60, false, 2},
		{2, 1920, 1080, 30, 60, false, 2},
		{2, 1920, 1080, 50, 60, false, 0},
		{2, 1920, 1080, 24, 240, true, 0},
		{2, 1920, 1080, 0, 0, false, 2},
	} {
		if g := nvidiaInterpRate(c.want, c.w, c.h, float64(c.fps), float64(c.display), c.dovi); g != c.rate {
			t.Errorf("%+v: %d", c, g)
		}
	}
	if g := nvidiaInterpRate(4, 1920, 1080, 24000.0/1001, 95, false); g != 2 {
		t.Error("over the display's rate:", g)
	}
}

func TestNvidiaInterpEnv(t *testing.T) {
	env := mergeEnv([]string{"Path=C:\\java", "A=1"}, nvidiaInterpEnv("D:\\data", []string{"Path=C:\\java", "A=1"}))
	n := 0
	for _, kv := range env {
		if k, v, _ := strings.Cut(kv, "="); strings.EqualFold(k, "PATH") {
			n++
			if !strings.HasPrefix(v, "C:\\java;") || !strings.HasSuffix(v, "vapoursynth") {
				t.Error(kv)
			}
		}
	}
	if n != 1 {
		t.Error(env)
	}
}
