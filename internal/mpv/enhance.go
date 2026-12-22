package mpv

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
)

/*
 * 画质增强: Anime4K upscaling (GLSL shaders, a downloaded extension), SDR→HDR expansion
 * and HDR→SDR fine-tuning (libplacebo's own options, no extra shaders),
 * and the GPU vendors' video processors (NVIDIA RTX Video Super
 * Resolution / RTX Video HDR, Intel VSR) through mpv's d3d11vpp filter.
 *
 * The controller owns the shader list (syncShaders), the tone curve
 * (applyTone) and restarts mpv now and then, each of which can undo what
 * this file set. So the enhancement is kept per controller and a light
 * watcher puts it back: when the mpv connection changes (a new process),
 * when syncShaders sends a new list, and when applyTone sends its curve
 * again.
 */

// Enhance is the 画质增强 setup.
type Enhance struct {
	// Anime4K is the mode: "" (off), "a", "b", "c", "aa", "bb", "ca"
	// (Anime4K's own presets Mode A/B/C and A+A/B+B/C+A).
	Anime4K string `json:"anime4k"`
	// Anime4KHQ picks the HQ chains (VL/M networks) instead of the fast ones
	// (M/S networks), for strong GPUs.
	Anime4KHQ bool `json:"anime4kHq"`
	// SdrToHdr expands SDR films on an HDR output (libplacebo's inverse
	// tone mapping); SdrToHdrPeak caps the expanded highlights in nits
	// (0: the display's peak).
	SdrToHdr     bool `json:"sdrToHdr"`
	SdrToHdrPeak int  `json:"sdrToHdrPeak"`
	// HDR films on an SDR output: HdrCurve overrides the tone-mapping curve
	// ("" keeps the picture panel's, "bt.2446a", "spline", "st2094-40");
	// HdrContrast the highlight contrast recovery (0 keeps the panel's);
	// HdrHighlights the film-like highlight response ("" default, "keep"
	// keeps their colour, "film" whitens them); HdrSaturation adds
	// saturation (0..30).
	HdrCurve      string  `json:"hdrCurve"`
	HdrContrast   float64 `json:"hdrContrast"`
	HdrHighlights string  `json:"hdrHighlights"`
	HdrSaturation int     `json:"hdrSaturation"`
	// The GPU's video processor (d3d11vpp): NVIDIA RTX Video Super
	// Resolution, NVIDIA RTX Video HDR (SDR films on an HDR output), Intel
	// Video Super Resolution. The service clears what the GPU can't do.
	NvidiaVSR bool `json:"nvidiaVsr"`
	NvidiaHDR bool `json:"nvidiaHdr"`
	IntelVSR  bool `json:"intelVsr"`
	// Interp makes frames between the film's own: "" (off), "motion"
	// (mpv's motion-compensated interpolation up to the display's rate, any
	// GPU), "amd" (AMD's driver, twice the film's rate) or "nvidia" (NVIDIA
	// Video Frame Generation, RTX 40 and 50; nvidia_vfg.go).
	Interp string `json:"interp"`
	// InterpRate is how many times the film's rate "nvidia" makes: 2 or 4.
	InterpRate int `json:"interpRate,omitempty"`
}

// Normalized drops unknown choices and clamps the numbers.
func (e Enhance) Normalized() Enhance {
	switch e.Anime4K {
	case "a", "b", "c", "aa", "bb", "ca":
	default:
		e.Anime4K = ""
		e.Anime4KHQ = false
	}
	if e.SdrToHdrPeak < 0 {
		e.SdrToHdrPeak = 0
	}
	if e.SdrToHdrPeak > 0 {
		e.SdrToHdrPeak = min(max(e.SdrToHdrPeak, 300), 4000)
	}
	if !e.SdrToHdr {
		e.SdrToHdrPeak = 0
	}
	switch e.HdrCurve {
	case "bt.2446a", "spline", "st2094-40":
	default:
		e.HdrCurve = ""
	}
	if e.HdrContrast <= 0 || math.IsNaN(e.HdrContrast) {
		e.HdrContrast = 0
	} else {
		e.HdrContrast = math.Min(e.HdrContrast, 1.5)
	}
	switch e.HdrHighlights {
	case "keep", "film":
	default:
		e.HdrHighlights = ""
	}
	e.HdrSaturation = min(max(e.HdrSaturation, 0), 30)
	if e.NvidiaVSR {
		e.IntelVSR = false
	}
	if e.Interp != "motion" && e.Interp != "amd" && e.Interp != "nvidia" {
		e.Interp = ""
	}
	if e.Interp != "nvidia" {
		e.InterpRate = 0
	} else if e.InterpRate != 4 {
		e.InterpRate = 2
	}
	return e
}

func (e Enhance) isDefault() bool { return e == Enhance{} }

/* ---------- Anime4K ---------- */

// anime4kChain is the shader files of a mode, in Anime4K's own order (its
// mpv templates: GLSL_Windows_High-end / Low-end input.conf, v4.0.1).
func anime4kChain(mode string, hq bool) []string {
	big, small := "M", "S"
	if hq {
		big, small = "VL", "M"
	}
	f := func(s string) string { return "Anime4K_" + s + ".glsl" }
	clamp := f("Clamp_Highlights")
	down := []string{f("AutoDownscalePre_x2"), f("AutoDownscalePre_x4")}
	up := f("Upscale_CNN_x2_" + small)
	join := func(parts ...any) []string {
		var out []string
		for _, p := range parts {
			switch v := p.(type) {
			case string:
				out = append(out, v)
			case []string:
				out = append(out, v...)
			}
		}
		return out
	}
	switch mode {
	case "a":
		return join(clamp, f("Restore_CNN_"+big), f("Upscale_CNN_x2_"+big), down, up)
	case "b":
		return join(clamp, f("Restore_CNN_Soft_"+big), f("Upscale_CNN_x2_"+big), down, up)
	case "c":
		return join(clamp, f("Upscale_Denoise_CNN_x2_"+big), down, up)
	case "aa":
		return join(clamp, f("Restore_CNN_"+big), f("Upscale_CNN_x2_"+big), f("Restore_CNN_"+small), down, up)
	case "bb":
		return join(clamp, f("Restore_CNN_Soft_"+big), f("Upscale_CNN_x2_"+big), down, f("Restore_CNN_Soft_"+small), up)
	case "ca":
		return join(clamp, f("Upscale_Denoise_CNN_x2_"+big), down, f("Restore_CNN_"+small), up)
	}
	return nil
}

// Anime4KFiles are the shader files every mode's chain draws on, sorted:
// what the Anime4K extension installs.
func Anime4KFiles() []string {
	var out []string
	for _, hq := range []bool{false, true} {
		for _, m := range []string{"a", "b", "c", "aa", "bb", "ca"} {
			for _, f := range anime4kChain(m, hq) {
				if !slices.Contains(out, f) {
					out = append(out, f)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// Anime4KDir is where the Anime4K extension keeps its shaders, in the
// data folder (data/extensions/anime4k of a portable folder).
func Anime4KDir(dataDir string) string {
	return filepath.Join(dataDir, "extensions", "anime4k")
}

// Anime4KInstalled says every shader the chains need is in place.
func Anime4KInstalled(dataDir string) bool {
	return filesPresent(Anime4KDir(dataDir), Anime4KFiles())
}

// Anime4KValid says dir holds every shader the chains need.
func Anime4KValid(dir string) bool { return filesPresent(dir, Anime4KFiles()) }

// Anime4K's official release (its zip carries no licence): the source the
// extension is packed from (build/tools/extpack) and downloaded from when the
// extension catalogue can't be read.
const (
	Anime4KUpstreamURL    = "https://github.com/bloc97/Anime4K/releases/download/v4.0.1/Anime4K_v4.0.zip"
	Anime4KUpstreamSHA256 = "139cd282086457c5adc79caf7b75b8b825091d71c9b54958c18745fea62d7ed7"
	Anime4KUpstreamSize   = 776303
)

// Anime4KLicense is Anime4K's licence, written beside the shaders.
const Anime4KLicense = `Anime4K v4.0.1 GLSL shaders
https://github.com/bloc97/Anime4K

MIT License

Copyright (c) 2019 bloc97

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
`

func filesPresent(dir string, names []string) bool {
	for _, n := range names {
		if fi, err := os.Stat(filepath.Join(dir, n)); err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
			return false
		}
	}
	return true
}

func (c *Controller) anime4kDir() string { return Anime4KDir(c.dataDir()) }

// Anime4KReady says the downloaded shaders are in place for mpv.
func (c *Controller) Anime4KReady() bool { return Anime4KInstalled(c.dataDir()) }

func (c *Controller) dataDir() string {
	if c.store != nil && c.store.DataDir != "" {
		return c.store.DataDir
	}
	return filepath.Join(c.portableRoot, "data")
}

// EnhanceShaders are the Anime4K shaders the current setup wants, in
// order (none when it is off). The controller's shader list may put them
// at its start so a list change doesn't drop them for a moment.
func (c *Controller) EnhanceShaders() []string {
	r := c.enhRun()
	r.mu.Lock()
	e := r.want
	r.mu.Unlock()
	return c.anime4kPaths(e)
}

func (c *Controller) anime4kPaths(e Enhance) []string {
	names := anime4kChain(e.Anime4K, e.Anime4KHQ)
	if len(names) == 0 {
		return nil
	}
	dir := c.anime4kDir()
	// Not downloaded (or removed while playing): no Anime4K.
	if !filesPresent(dir, names) {
		return nil
	}
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = filepath.Join(dir, n)
	}
	return out
}

// isAnime4KPath tells the Anime4K entries of a glsl-shaders list.
func isAnime4KPath(p string) bool {
	return strings.HasPrefix(strings.ToLower(filepath.Base(p)), "anime4k_")
}

// withAnime4K is list with its Anime4K entries replaced by want (put in
// front); same says list already holds exactly want, in order.
func withAnime4K(list, want []string) (out []string, same bool) {
	var have, rest []string
	for _, p := range list {
		if isAnime4KPath(p) {
			have = append(have, p)
		} else {
			rest = append(rest, p)
		}
	}
	same = len(have) == len(want)
	for i := 0; same && i < len(want); i++ {
		same = strings.EqualFold(filepath.Clean(have[i]), filepath.Clean(want[i]))
	}
	out = append(append([]string{}, want...), rest...)
	return out, same
}

/* ---------- SDR→HDR and HDR→SDR ---------- */

// enhanceProps are the mpv properties the setup wants for the film and the
// output: on an HDR output an SDR film is expanded with libplacebo's
// inverse tone mapping (only some curves can run backwards: spline and
// bt.2446a do, the controller's bt.2390 and clip don't, so the curve is
// switched to spline while it plays); on an SDR output an HDR film takes
// the chosen curve, contrast recovery, highlight response and saturation.
// Nothing is wanted in the other cases.
func enhanceProps(e Enhance, hdrFilm, targetHDR bool) map[string]any {
	m := map[string]any{}
	switch {
	case !hdrFilm && targetHDR && e.SdrToHdr:
		m["inverse-tone-mapping"] = true
		m["tone-mapping"] = "spline"
		if e.SdrToHdrPeak > 0 {
			m["target-peak"] = e.SdrToHdrPeak
		}
	case hdrFilm && !targetHDR:
		if e.HdrCurve != "" {
			m["tone-mapping"] = e.HdrCurve
		}
		if e.HdrContrast > 0 {
			m["hdr-contrast-recovery"] = e.HdrContrast
		}
		switch e.HdrHighlights {
		case "keep":
			m["hdr-film-strength"] = 0.0
		case "film":
			m["hdr-film-strength"] = 0.8
		}
		if e.HdrSaturation > 0 {
			m["saturation"] = e.HdrSaturation
		}
	}
	return m
}

// toneOwned are the properties applyTone sets: they are given back by
// running it again, and set again after it runs.
var toneOwned = map[string]bool{"tone-mapping": true, "hdr-contrast-recovery": true}

// enhanceRestore is what a property goes back to when the setup lets go
// of it (the toneOwned ones go back through applyTone instead).
func enhanceRestore(name string, basePeak int) any {
	switch name {
	case "inverse-tone-mapping":
		return false
	case "target-peak":
		if basePeak > 0 {
			return basePeak
		}
		return "auto"
	case "hdr-film-strength":
		return 0.3
	case "saturation":
		return 0
	}
	return nil
}

/* ---------- d3d11vpp ---------- */

// vsrScale is the video processor's scale for super resolution: the
// picture's height on screen over the film's, rounded up to a quarter
// (small window changes then don't rebuild the filter), at most 4. It is 1
// when the film isn't enlarged and 0 while either size is unknown.
func vsrScale(videoH, shownH float64) float64 {
	if videoH <= 0 || shownH <= 0 {
		return 0
	}
	r := shownH / videoH
	if r < 1.1 {
		return 1
	}
	return math.Min(4, math.Ceil(r*4-1e-6)/4)
}

// vppFilter is the labelled d3d11vpp entry for the setup ("" for none).
// RTX Video HDR only turns SDR into HDR, so it is asked for only with an
// SDR film on an HDR output.
func vppFilter(e Enhance, scale float64, sdrOnHDR bool) string {
	var parts []string
	mode := ""
	switch {
	case e.NvidiaVSR:
		mode = "nvidia"
	case e.IntelVSR:
		mode = "intel"
	}
	if mode != "" && scale > 1 {
		parts = append(parts, "scaling-mode="+mode, fmt.Sprintf("scale=%.2f", scale))
	}
	if e.NvidiaHDR && sdrOnHDR {
		parts = append(parts, "nvidia-true-hdr=yes")
	}
	if len(parts) == 0 {
		return ""
	}
	return "@mpgvpp:d3d11vpp=" + strings.Join(parts, ":")
}

/* ---------- 插帧 ---------- */

// interpMode is the interpolation for a film: AMD's drops Dolby Vision's
// metadata, and doubles a rate that is high already for nothing. NVIDIA's
// comes with its rate ("nvidia:2").
func interpMode(e Enhance, dovi bool, fps, displayFps float64, videoW, videoH int) string {
	switch e.Interp {
	case "amd":
		if dovi || fps > 45 {
			return ""
		}
		return "amd"
	case "nvidia":
		if r := nvidiaInterpRate(e.InterpRate, videoW, videoH, fps, displayFps, dovi); r > 0 {
			return fmt.Sprintf("nvidia:%d", r)
		}
		return ""
	}
	return e.Interp
}

// interpChanges says whether mpv has to be told: off always goes through,
// a mode it refused isn't tried over and over.
func interpChanges(r *enhRun, in string, passthrough bool) bool {
	if in != "" && in == r.interpBad {
		return false
	}
	return in != r.interp || in == "motion" && passthrough != r.passed
}

// frcFilter is AMD's interpolation, searching at half size: integrated
// GPUs keep up, and the frames it makes hardly differ.
const frcFilter = "@mpgfrc:amf_frc=mv-search=performance"

// applyInterp moves mpv from one interpolation to another. Following the
// display needs mpv's display-synced timing, which nudges the audio's
// speed; bitstreamed audio can't be, so the video gives way then.
func (c *Controller) applyInterp(call func(...any) error, from, to string, passthrough bool) bool {
	fromNv := strings.HasPrefix(from, "nvidia:")
	toNv := strings.HasPrefix(to, "nvidia:")
	switch {
	case from == "motion":
		_ = call("set_property", "interpolation", "no")
		_ = call("set_property", "video-sync", "audio")
	case from == "amd":
		_ = call("vf", "remove", "@mpgfrc")
	case fromNv:
		_ = call("vf", "remove", "@mpgnvfg")
		if !toNv {
			_ = call("set_property", "hwdec", c.hwdecSetting())
		}
	}
	switch {
	case to == "motion":
		sync := "display-resample"
		if passthrough {
			sync = "display-vdrop"
		}
		if call("set_property", "video-sync", sync) != nil {
			return false
		}
		if call("set_property", "interpolation", "motion") != nil {
			_ = call("set_property", "video-sync", "audio")
			return false
		}
	case to == "amd":
		return call("vf", "add", frcFilter) == nil
	case toNv:
		rate := 2
		if to == "nvidia:4" {
			rate = 4
		}
		if !fromNv {
			_ = call("set_property", "hwdec", copyHwdec(c.hwdecSetting()))
		}
		// First in the chain: RTX VSR and RTX HDR get its frames, at the
		// film's own size.
		if call("vf", "pre", nvidiaFilter(c.dataDir(), rate)) != nil {
			_ = call("set_property", "hwdec", c.hwdecSetting())
			return false
		}
	}
	return true
}

/* ---------- Applying and keeping it applied ---------- */

// enhRun is a controller's enhancement and what of it mpv has now.
type enhRun struct {
	mu   sync.Mutex
	want Enhance
	// cc is the connection the state below belongs to (a new mpv process
	// starts from nothing).
	cc *cmdConn
	// a4k is the Anime4K list sent, shaderSeen the controller's shader
	// list key when it was checked.
	a4k        string
	shaderSeen string
	// sent are the properties set (name → value); toneSeen and hdrSeen the
	// controller's tone key and HDR look when they were last set.
	sent     map[string]string
	toneSeen string
	hdrSeen  string
	// vpp is the filter in place; vppNext a size change waiting a tick.
	vpp     string
	vppNext string
	// interp is the interpolation in place, passed whether it was set for
	// bitstreamed audio; interpBad one mpv refused (not asked again).
	interp    string
	passed    bool
	interpBad string
	watching  bool
}

var enhRuns sync.Map // *Controller → *enhRun

func (c *Controller) enhRun() *enhRun {
	v, _ := enhRuns.LoadOrStore(c, &enhRun{sent: map[string]string{}})
	return v.(*enhRun)
}

// interpNow is the interpolation mpv has now ("motion", "amd", "nvidia:2", "").
func (c *Controller) interpNow() string {
	v, ok := enhRuns.Load(c)
	if !ok {
		return ""
	}
	r := v.(*enhRun)
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.interp
}

// EnhanceState is the enhancement in use.
func (c *Controller) EnhanceState() Enhance {
	r := c.enhRun()
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.want
}

// ApplyEnhance takes a new 画质增强 setup. It is kept through new files
// and new mpv processes until changed.
func (c *Controller) ApplyEnhance(e Enhance) error {
	e = e.Normalized()
	r := c.enhRun()
	r.mu.Lock()
	r.want = e
	r.mu.Unlock()
	var err error
	if e.Anime4K != "" && !c.Anime4KReady() {
		err = fmt.Errorf("%s", i18n.T("mpv.err.anime4kMissing"))
	}
	c.syncEnhance(r, true)
	c.watchEnhance(r)
	return err
}

// syncEnhance brings mpv in line with the setup; it says whether there is
// anything left to watch.
func (c *Controller) syncEnhance(r *enhRun, force bool) bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	c.mu.Lock()
	cc := c.cmdc
	shaderKey := c.shaderList
	toneKey := c.toneSent
	hdrKey := fmt.Sprintf("%+v", c.hdr)
	basePeak := c.hdr.TargetPeak
	passthrough := c.passthrough
	transfer := strings.ToLower(c.snap.Transfer)
	dovi := c.snap.DoviProfile > 0
	gamma := c.targetGamma
	videoW := c.snap.VideoWidth
	videoH := float64(c.snap.VideoHeight)
	shownH := c.osd.H - c.osd.MT - c.osd.MB
	c.mu.Unlock()

	if cc == nil {
		// No mpv: whatever was set went with it.
		r.cc = nil
		return !r.want.isDefault()
	}
	if cc != r.cc {
		// A new mpv: it has none of it.
		r.cc = cc
		r.a4k, r.shaderSeen, r.vpp, r.vppNext = "", "", "", ""
		r.interp, r.passed, r.interpBad = "", false, ""
		r.sent = map[string]string{}
		r.toneSeen, r.hdrSeen = "", ""
		force = true
	}
	call := func(args ...any) error {
		wait := 2 * time.Second
		if args[0] == "vf" {
			// VapourSynth starts Python the first time.
			wait = 10 * time.Second
		}
		_, err := cc.call(wait, args...)
		return err
	}

	// Anime4K: put back whenever the controller sent its own list.
	want := c.anime4kPaths(r.want)
	wantKey := strings.Join(want, "|")
	if force || wantKey != r.a4k || shaderKey != r.shaderSeen {
		var cur []string
		if raw, err := cc.call(time.Second, "get_property", "glsl-shaders"); err == nil {
			_ = json.Unmarshal(raw, &cur)
			if list, same := withAnime4K(cur, want); same || call("set_property", "glsl-shaders", list) == nil {
				r.a4k = wantKey
				r.shaderSeen = shaderKey
			}
		}
	}

	// The tone properties wait until the film and the output are known.
	if transfer != "" && gamma != "" {
		hdrFilm := strings.Contains(transfer, "pq") || strings.Contains(transfer, "hlg") || dovi
		targetHDR := gamma == "pq" || gamma == "hlg"
		e := r.want
		if e.NvidiaHDR && !dovi && !hdrFilm && targetHDR {
			// RTX Video HDR does the expansion; the two don't stack.
			e.SdrToHdr = false
		}
		props := enhanceProps(e, hdrFilm, targetHDR)
		toneAgain := toneKey != r.toneSeen
		hdrAgain := hdrKey != r.hdrSeen
		retone := false
		for name := range r.sent {
			if _, keep := props[name]; keep {
				continue
			}
			delete(r.sent, name)
			if toneOwned[name] {
				retone = true
			} else {
				_ = call("set_property", name, enhanceRestore(name, basePeak))
			}
		}
		if retone {
			c.mu.Lock()
			c.toneSent = ""
			c.mu.Unlock()
			c.applyTone()
		}
		for name, v := range props {
			s := fmt.Sprint(v)
			again := force || (toneOwned[name] && toneAgain) || (name == "target-peak" && hdrAgain)
			if r.sent[name] == s && !again {
				continue
			}
			if call("set_property", name, v) == nil {
				r.sent[name] = s
			}
		}
		c.mu.Lock()
		r.toneSeen = c.toneSent
		c.mu.Unlock()
		r.hdrSeen = hdrKey

		fps, displayFps := 0.0, 0.0
		if r.want.Interp == "amd" || r.want.Interp == "nvidia" {
			// The film's own rate: the one the player shows doubles too.
			if raw, err := cc.call(time.Second, "get_property", "container-fps"); err == nil {
				fps = rawFloat(raw)
			}
		}
		if r.want.Interp == "nvidia" {
			if raw, err := cc.call(time.Second, "get_property", "display-fps"); err == nil {
				displayFps = rawFloat(raw)
			}
			// Played faster, more frames a second come out.
			if raw, err := cc.call(time.Second, "get_property", "speed"); err == nil {
				fps *= max(1, rawFloat(raw))
			}
		}
		if r.want.Interp != "nvidia" || (videoW > 0 && videoH > 0) {
			in := interpMode(r.want, dovi, fps, displayFps, videoW, int(videoH))
			if strings.HasPrefix(in, "nvidia:") && !NvidiaInterpReady(c.dataDir()) {
				in = ""
			}
			if force {
				r.interpBad = ""
			}
			if interpChanges(r, in, passthrough) {
				if c.applyInterp(call, r.interp, in, passthrough) {
					r.interp, r.passed = in, passthrough
				} else {
					r.interp, r.interpBad = "", in
				}
			}
		}

		// The video processor (left out for Dolby Vision, whose metadata it
		// would drop).
		scale := vsrScale(videoH, shownH)
		vsr := r.want.NvidiaVSR || r.want.IntelVSR
		if !(vsr && scale == 0) {
			vf := ""
			if !dovi {
				vf = vppFilter(r.want, scale, !hdrFilm && targetHDR)
			}
			apply := vf != r.vpp
			// A size change waits one tick, so dragging the window doesn't
			// rebuild the filter on every step.
			if apply && !force && vf != "" && r.vpp != "" && vf != r.vppNext {
				r.vppNext = vf
				apply = false
			}
			if apply {
				if r.vpp != "" {
					_ = call("vf", "remove", "@mpgvpp")
				}
				ok := true
				if vf != "" {
					ok = call("vf", "add", vf) == nil
				}
				if ok {
					r.vpp = vf
				} else {
					r.vpp = ""
				}
				r.vppNext = ""
			}
		}
	}
	return !r.want.isDefault() || r.a4k != "" || r.vpp != "" || r.interp != "" || len(r.sent) > 0
}

// watchEnhance keeps the setup applied while anything of it is on.
func (c *Controller) watchEnhance(r *enhRun) {
	r.mu.Lock()
	if r.watching {
		r.mu.Unlock()
		return
	}
	r.watching = true
	r.mu.Unlock()
	go func() {
		t := time.NewTicker(500 * time.Millisecond)
		for range t.C {
			if !c.syncEnhance(r, false) {
				break
			}
		}
		t.Stop()
		r.mu.Lock()
		r.watching = false
		again := !r.want.isDefault()
		r.mu.Unlock()
		// Turned on again as it was leaving.
		if again {
			c.watchEnhance(r)
		}
	}()
}
