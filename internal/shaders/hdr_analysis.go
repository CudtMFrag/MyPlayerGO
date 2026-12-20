package shaders

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"math"
	"strings"
)

//go:generate go run genatlas.go

// haAtlasItem is a word or glyph in the text atlas.
type haAtlasItem struct {
	X, Y, W int
	Adv     float64
}

// haGlyphs are the characters numbers are built from; the shader indexes
// them as 0..15 (small regular), 16..31 (large semibold) and 32..47 (small
// semibold), in this order. The words follow from 48.
const haGlyphs = "0123456789.,%+- "

// haWords are the fixed labels the overlay draws, by their GLSL name; "*"
// in front of the text is bold. Keep in step with genatlas.go. The card's
// three labels and the four gamuts are each in a row (indexed from the
// first).
var haWords = []struct{ Name, Text string }{
	{"W_TITLE", "*画面亮度"}, {"W_AVG", "平均"}, {"W_HI", "最高"}, {"W_LO", "最低"}, {"W_NITS", "nits"},
	{"W_CIE", "*CIE 1976 u′v′"}, {"W_CIESUB", "当前画面色域分布"}, {"W_U", "u′"}, {"W_V", "v′"},
	{"W_SRGB", "sRGB"}, {"W_P3", "DCI-P3"}, {"W_2020", "BT.2020"}, {"W_OUT", "范围外"},
	{"W_PIX", "分析像素"}, {"W_FOOT", "低于 0.01 nits 不计入"}, {"W_SCOPE", "*示波器"},
	{"W_PEAK", "显示器峰值"}, {"W_REF", "参考白"},
}

// spectralLocus is the CIE 1931 2° spectral locus (x, y), 380–700 nm.
var spectralLocus = [][2]float64{
	{0.1741, 0.0050}, {0.1733, 0.0048}, {0.1714, 0.0051}, {0.1689, 0.0069},
	{0.1644, 0.0109}, {0.1566, 0.0177}, {0.1440, 0.0297}, {0.1355, 0.0399},
	{0.1241, 0.0578}, {0.1096, 0.0868}, {0.0913, 0.1327}, {0.0687, 0.2007},
	{0.0454, 0.2950}, {0.0235, 0.4127}, {0.0082, 0.5384}, {0.0039, 0.6548},
	{0.0139, 0.7502}, {0.0389, 0.8120}, {0.0743, 0.8338}, {0.1142, 0.8262},
	{0.1547, 0.8059}, {0.1929, 0.7816}, {0.2296, 0.7543}, {0.2658, 0.7243},
	{0.3016, 0.6923}, {0.3373, 0.6589}, {0.3731, 0.6245}, {0.4087, 0.5896},
	{0.4441, 0.5547}, {0.4788, 0.5202}, {0.5125, 0.4866}, {0.5448, 0.4544},
	{0.5752, 0.4242}, {0.6029, 0.3965}, {0.6270, 0.3725}, {0.6658, 0.3340},
	{0.6915, 0.3083}, {0.7079, 0.2920}, {0.7190, 0.2809}, {0.7260, 0.2740},
	{0.7300, 0.2700}, {0.7334, 0.2666}, {0.7347, 0.2653},
}

func xyToUV(x, y float64) (float64, float64) {
	d := -2*x + 12*y + 3
	return 4 * x / d, 9 * y / d
}

// haSDF is the side of the spectral locus's distance field: u′v′ 0…0.65
// each way in haSDF cells (about a pixel each on a 1080p screen).
const haSDF = 256

// haSDFRange is the distance field's reach either side of the locus, in
// u′v′: the texture's 0…1 holds -haSDFRange…+haSDFRange.
const haSDFRange = 0.25

// locusSDFHex is the signed distance (u′v′, negative inside) from each
// cell's centre to the closed spectral locus (the purple line closes it),
// as a little-endian r16 texture in hex: the chart then reads one bilinear
// tap per pixel instead of looping over the locus's segments.
func locusSDFHex() string {
	n := len(spectralLocus)
	pts := make([][2]float64, n)
	for i, p := range spectralLocus {
		pts[i][0], pts[i][1] = xyToUV(p[0], p[1])
	}
	buf := make([]byte, 2*haSDF*haSDF)
	for j := 0; j < haSDF; j++ {
		v := (float64(j) + 0.5) / haSDF * 0.65
		for i := 0; i < haSDF; i++ {
			u := (float64(i) + 0.5) / haSDF * 0.65
			best := math.Inf(1)
			inside := false
			for a := 0; a < n; a++ {
				p, q := pts[a], pts[(a+1)%n]
				bx, by := q[0]-p[0], q[1]-p[1]
				px, py := u-p[0], v-p[1]
				h := 0.0
				if l := bx*bx + by*by; l > 0 {
					h = math.Max(0, math.Min(1, (px*bx+py*by)/l))
				}
				best = math.Min(best, math.Hypot(px-bx*h, py-by*h))
				if (p[1] > v) != (q[1] > v) && u < p[0]+(v-p[1])/(q[1]-p[1])*bx {
					inside = !inside
				}
			}
			if inside {
				best = -best
			}
			t := math.Max(0, math.Min(1, 0.5+best/(2*haSDFRange)))
			w := uint16(math.Round(t * 65535))
			buf[2*(j*haSDF+i)] = byte(w)
			buf[2*(j*haSDF+i)+1] = byte(w >> 8)
		}
	}
	return hex.EncodeToString(buf)
}

func glslFloat(v float64) string {
	s := fmt.Sprintf("%.5f", v)
	if !strings.ContainsAny(s, ".e") {
		s += ".0"
	}
	return s
}

// atlasHex is the text atlas as the hex string a //!TEXTURE block takes.
func atlasHex() string {
	raw, err := base64.StdEncoding.DecodeString(haAtlasData)
	if err != nil {
		return ""
	}
	zr, err := zlib.NewReader(bytes.NewReader(raw))
	if err != nil {
		return ""
	}
	pix, err := io.ReadAll(zr)
	if err != nil || len(pix) != haAtlasW*haAtlasH {
		return ""
	}
	return hex.EncodeToString(pix)
}

// haItemKeys lists the atlas items in the shader's order: the small
// regular glyphs, the large semibold ones, the small semibold ones, then
// the words.
func haItemKeys() []string {
	keys := make([]string, 0, 48+len(haWords))
	for _, set := range []string{"r", "b", "s"} {
		for _, r := range haGlyphs {
			keys = append(keys, set+string(r))
		}
	}
	for _, w := range haWords {
		keys = append(keys, "w"+w.Text)
	}
	return keys
}

// HDRAnalysisABI is the version of the HDR 分析 shader's interface with
// the app: its params, their meaning and the passes the controller relies
// on. The shader ships as an extension (build/tools/extpack writes
// HDRAnalysisGLSL with a stamp of this number), and a build loads only a
// copy stamped with its own number: bump it with any change the app's
// side depends on.
const HDRAnalysisABI = 1

// HDRAnalysisFile and HDRAnalysisStamp are the extension's shader and its
// stamp ({"abi": HDRAnalysisABI}).
const (
	HDRAnalysisFile  = "hdr-analysis.glsl"
	HDRAnalysisStamp = "hdr-analysis.json"
)

// HDRAnalysisGLSL is the HDR 分析 shader: the false colour and gamut
// warning views, and the analysis overlays (the brightest and darkest
// spots, the frame's brightness, a CIE 1976 u′v′ chart with gamut
// coverage, and a waveform). Everything is switched by DYNAMIC params,
// so toggling a part costs no pipeline rebuild.
//
// The statistics are measured on the source, in nits, before mpv's tone
// mapping: three compute passes hook MAIN (the decoded RGB picture, still
// in the film's own transfer and primaries), decode PQ / HLG / SDR to
// light themselves, and gather on a grid of about 960×540 samples into a
// storage buffer (per-workgroup reductions, histograms by atomics). An
// OUTPUT pass then draws the overlays from that buffer in the display's
// light, with the text from an embedded glyph atlas.
func HDRAnalysisGLSL() string {
	var b strings.Builder
	param := func(name, def string) {
		fmt.Fprintf(&b, "//!PARAM %s\n//!TYPE DYNAMIC float\n%s\n\n", name, def)
	}
	param("haFC", "0.0")    // false colour view
	param("haGW", "0.0")    // gamut warning view
	param("haStats", "0.0") // any overlay below: run the measurement
	param("haMark", "0.0")  // brightest / darkest markers
	param("haCard", "0.0")  // brightness card
	param("haCie", "0.0")   // CIE u′v′ chart
	param("haScope", "0.0") // waveform
	param("haTrc", "1.0")   // source transfer: 0 SDR (BT.1886, 100 nits), 1 PQ, 2 HLG
	param("haPrim", "1.0")  // source primaries: 0 BT.709, 1 BT.2020, 2 P3
	param("haOutPQ", "0.0") // the output is PQ (an HDR display), else SDR gamma 2.2
	param("haOutPeak", "203.0")
	param("haUIW", "203.0") // the overlay's white on an HDR display, nits
	// Measure every haEvery-th frame (the sampling rate: Go works it out
	// from the rate chosen and the film's frame rate; 1 while paused).
	param("haEvery", "1.0")
	// Room kept free at the top and the bottom (0..1 of the picture's
	// height): the full-screen player's floating bars.
	param("haPadT", "0.0")
	param("haPadB", "0.0")
	param("haCross", "1.0") // markers as a plain cross (else reticle + value)

	keys := haItemKeys()
	if h := atlasHex(); h != "" {
		fmt.Fprintf(&b, "//!TEXTURE MPGHAFONT\n//!SIZE %d %d\n//!FORMAT r8\n//!FILTER LINEAR\n//!BORDER CLAMP\n%s\n\n", haAtlasW, haAtlasH, h)
	}
	fmt.Fprintf(&b, "//!TEXTURE MPGHALOCUS\n//!SIZE %d %d\n//!FORMAT r16\n//!FILTER LINEAR\n//!BORDER CLAMP\n%s\n\n", haSDF, haSDF, locusSDFHex())

	// Shared helpers, repeated in each pass (passes are separate shaders).
	var common strings.Builder
	fmt.Fprintf(&common, "const float HA_PAD = %d.0;\nconst vec2 HA_ATLAS = vec2(%d.0, %d.0);\n", haAtlasPad, haAtlasW, haAtlasH)
	// A glyph's text size, baseline and row in the atlas: items 16..31 are
	// the large set, the rest small.
	fmt.Fprintf(&common, "vec3 ha_set(uint it) { return it >= 16u && it < 32u ? vec3(%d.0, %d.0, %d.0) : vec3(%d.0, %d.0, %d.0); }\n", haAtlasEmL, haAtlasBaseL, haAtlasRowL, haAtlasEmS, haAtlasBaseS, haAtlasRowS)
	fmt.Fprintf(&common, "const int HA_NITEMS = %d;\nconst vec4 HA_ITEM[%d] = vec4[%d](\n", len(keys), len(keys), len(keys))
	for i, k := range keys {
		it := haAtlasItems[k]
		sep := ","
		if i == len(keys)-1 {
			sep = ""
		}
		fmt.Fprintf(&common, "    vec4(%d.0, %d.0, %d.0, %s)%s\n", it.X, it.Y, it.W, glslFloat(it.Adv), sep)
	}
	common.WriteString(");\n")
	// The words are runs too, after the numbers' runs.
	fmt.Fprintf(&common, "const uint HA_NWORDS = %du;\nconst uint HA_WRUN = %du;\nconst uint HA_WITEM = 48u;\n", len(haWords), haWordRun)
	for i, w := range haWords {
		fmt.Fprintf(&common, "const uint HA_%s = %du;\n", w.Name, haWordRun+i)
	}
	fmt.Fprintf(&common, "const float HA_SDFR = %s;\n", glslFloat(haSDFRange))
	common.WriteString(haCommonGLSL)
	cm := common.String()

	b.WriteString(haBufferGLSL)
	b.WriteString(strings.ReplaceAll(haFalseColorPass, "//COMMON", cm))
	b.WriteString(strings.ReplaceAll(haGamutPass, "//COMMON", cm))
	b.WriteString(strings.ReplaceAll(haClearPass, "//COMMON", cm))
	b.WriteString(strings.ReplaceAll(haGatherPass, "//COMMON", cm))
	b.WriteString(strings.ReplaceAll(haPrepPass, "//COMMON", cm))
	b.WriteString(strings.ReplaceAll(haResolvePass, "//COMMON", cm))
	b.WriteString(strings.ReplaceAll(haDrawPass, "//COMMON", cm))
	b.WriteString(strings.ReplaceAll(haComposePass, "//REGION", haRegionGLSL()))
	return b.String()
}

// Histogram sizes: the u′v′ chart's bins over 0…0.65 each way, and the
// waveform's columns and rows (rows over the PQ signal of the light).
const (
	haUVBins = 128
	haWFCols = 320
	haWFRows = 192
	haGroups = 8192
	haRunLen = 16
	// Runs 0..21 are numbers the resolve pass writes; the words follow.
	haWordRun = 24
	haRuns    = 48
)

var haBufferGLSL = fmt.Sprintf(`//!BUFFER MPGHA
//!VAR float ha_gsum[%[1]d]
//!VAR uint ha_gcnt[%[1]d]
//!VAR float ha_gmax[%[1]d]
//!VAR uint ha_gmaxp[%[1]d]
//!VAR float ha_gmin[%[1]d]
//!VAR uint ha_gminp[%[1]d]
//!VAR uint ha_gmaxn[%[1]d]
//!VAR uint ha_gminn[%[1]d]
//!VAR uint ha_uv[%[2]d]
//!VAR uint ha_wf[%[3]d]
//!VAR float ha_uvg[%[2]d]
//!VAR vec2 ha_wfg[%[3]d]
//!VAR uint ha_cnt[8]
//!VAR float ha_res[24]
//!VAR uint ha_runs[%[4]d]
//!VAR uint ha_rlen[%[5]d]
//!VAR float ha_rw[%[5]d]
//!VAR uint ha_frame
//!VAR uint ha_skip
//!STORAGE

`, haGroups, haUVBins*haUVBins, haWFCols*haWFRows, haRuns*haRunLen, haRuns)

// haCommonGLSL: decoding the source to light, gamut maths, constants.
// ha_cnt: 0..3 samples in sRGB / P3 / BT.2020 / outside, 4 all counted
// (≥ 0.01 nits), 5 the fullest u′v′ bin, 6 workgroups, 7 grid size.
// ha_res: 0 avg, 1 max, 2 min, 3-4 max at (u,v), 5-6 min at, 7 samples,
// 11-14 coverage (%). They change only on a measured frame.
var haCommonGLSL = fmt.Sprintf(`const uint HA_UVB = %du;
const uint HA_WFC = %du;
const uint HA_WFR = %du;
const uint HA_GROUPS = %du;
const uint HA_RL = %du;
const float HA_UVMAX = 0.65;

float ha_pq_enc(float nits) {
    float y = pow(clamp(nits / 10000.0, 0.0, 1.0), 0.1593017578125);
    return pow((0.8359375 + 18.8515625 * y) / (1.0 + 18.6875 * y), 78.84375);
}
vec3 ha_pq_enc3(vec3 nits) {
    vec3 y = pow(clamp(nits / 10000.0, 0.0, 1.0), vec3(0.1593017578125));
    return pow((0.8359375 + 18.8515625 * y) / (1.0 + 18.6875 * y), vec3(78.84375));
}
vec3 ha_pq_dec3(vec3 e) {
    vec3 p = pow(clamp(e, 0.0, 1.0), vec3(1.0 / 78.84375));
    vec3 n = max(p - 0.8359375, 0.0) / max(18.8515625 - 18.6875 * p, 1e-6);
    return pow(n, vec3(1.0 / 0.1593017578125)) * 10000.0;
}
float ha_hlg_inv(float e) {
    return e <= 0.5 ? e * e / 3.0 : (exp((e - 0.55991073) / 0.17883277) + 0.28466892) / 12.0;
}
// The source's RGB in nits, still in its own primaries.
vec3 ha_nits(vec3 e) {
    e = max(e, 0.0);
    if (haTrc > 0.5 && haTrc < 1.5)
        return ha_pq_dec3(e);
    if (haTrc > 1.5) {
        vec3 s = vec3(ha_hlg_inv(e.r), ha_hlg_inv(e.g), ha_hlg_inv(e.b));
        float ys = dot(s, vec3(0.2627, 0.6780, 0.0593));
        return 1000.0 * pow(max(ys, 1e-6), 0.2) * s;
    }
    return pow(min(e, 1.0), vec3(2.4)) * 100.0;
}
// To BT.2020 primaries, where the gamut tests and the chart work.
vec3 ha_to2020(vec3 c) {
    if (haPrim < 0.5)
        return mat3(0.627404, 0.069097, 0.016391,
                    0.329283, 0.919541, 0.088013,
                    0.043313, 0.011362, 0.895595) * c;
    if (haPrim > 1.5)
        return mat3(0.753833, 0.045744, -0.001210,
                    0.198597, 0.941777, 0.017601,
                    0.047570, 0.012479, 0.983609) * c;
    return c;
}
// Where the overlays can be (a little larger than they are): the
// overlay pass draws only there and the compose pass reads only there,
// so the rest of the picture costs no texture traffic.
float ha_k(vec2 size) { return clamp(size.y / 1080.0, 0.8, 4.0); }
// The panels' frame: the picture less the room kept for the bars (p and
// size in it; markers are placed from the picture's own coordinates).
vec2 ha_frame_p(vec2 p, vec2 size) { return p - vec2(0.0, haPadT * size.y); }
vec2 ha_frame_size(vec2 size) { return vec2(size.x, max(size.y * (1.0 - haPadT - haPadB), 1.0)); }
bool ha_region(vec2 p0, vec2 size0, float k) {
    vec2 p = ha_frame_p(p0, size0);
    vec2 size = ha_frame_size(size0);
    if (haCard > 0.5 && p.x < 324.0 * k && p.y < 146.0 * k)
        return true;
    if (haCie > 0.5 && p.x < 324.0 * k && p.y > size.y - 432.0 * k)
        return true;
    if (haScope > 0.5 && p.x > size.x - 444.0 * k && p.y > size.y - 264.0 * k)
        return true;
    if (haMark > 0.5) {
        vec2 hi = ha_frame_p(vec2(ha_res[3], ha_res[4]) * size0, size0);
        vec2 lo = ha_frame_p(vec2(ha_res[5], ha_res[6]) * size0, size0);
        if (abs(p.y - hi.y) < 52.0 * k && abs(p.x - hi.x) < 240.0 * k)
            return true;
        if (abs(p.y - lo.y) < 52.0 * k && abs(p.x - lo.x) < 240.0 * k)
            return true;
    }
    return false;
}

// Whether this frame is measured: every haEvery-th (the resolve pass
// keeps count), every one when haEvery is 1. A new buffer starts at 0, so
// the first frame always is.
bool ha_measuring() { return ha_skip == 0u || haEvery < 1.5; }

// Zero, but not to the compiler: loop bounds with it stay loops (FXC
// unrolls constant ones, which made the shader take seconds to build).
uint ha_zu() { return uint(haTrc < -100.0); }
int ha_z() { return int(haTrc < -100.0); }
float ha_lum2020(vec3 c) { return dot(c, vec3(0.2627, 0.6780, 0.0593)); }
bool ha_inside(vec3 v) {
    float t = max(1e-7, max(max(abs(v.r), abs(v.g)), abs(v.b)) * 1e-4);
    return all(greaterThanEqual(v, vec3(-t)));
}
// 0 inside sRGB, 1 inside P3, 2 inside BT.2020, 3 outside.
uint ha_category(vec3 c) {
    vec3 s = mat3(1.660491, -0.124550, -0.018151,
                  -0.587641, 1.132900, -0.100579,
                  -0.072850, -0.008349, 1.118730) * c;
    if (ha_inside(s)) return 0u;
    vec3 p = mat3(1.34357821, -0.0652974545, 0.00282178726,
                  -0.282179683, 1.07578790, -0.0195984952,
                  -0.0613985806, -0.0104904631, 1.01677668) * c;
    if (ha_inside(p)) return 1u;
    return ha_inside(c) ? 2u : 3u;
}
vec2 ha_uvof(vec3 c) {
    vec3 xyz = mat3(0.636958, 0.262700, 0.000000,
                    0.144617, 0.677998, 0.028073,
                    0.168881, 0.059302, 1.060985) * c;
    float d = xyz.x + 15.0 * xyz.y + 3.0 * xyz.z;
    return d > 1e-8 ? vec2(4.0 * xyz.x, 9.0 * xyz.y) / d : vec2(-1.0);
}
`, haUVBins, haWFCols, haWFRows, haGroups, haRunLen)

const haFalseColorPass = `//!HOOK OUTPUT
//!BIND HOOKED
//!WHEN haFC
//!DESC MyPlayerGO HDR analysis: false colour

vec3 false_color_map(float v) {
    if (v < 0.04) return vec3(0.09, 0.11, 0.16);
    if (v < 0.25) {
        float t = (v - 0.04) / 0.21;
        return vec3(0.18 + t * 0.35, 0.20 + t * 0.36, 0.24 + t * 0.38);
    }
    if (v < 0.52) {
        float t = (v - 0.25) / 0.27;
        return mix(vec3(0.11, 0.62, 0.36), vec3(0.24, 0.86, 0.28), t);
    }
    if (v < 0.76) {
        float t = (v - 0.52) / 0.24;
        return mix(vec3(0.84, 0.78, 0.16), vec3(0.96, 0.52, 0.12), t);
    }
    if (v < 0.92) {
        float t = (v - 0.76) / 0.16;
        return mix(vec3(0.95, 0.32, 0.14), vec3(0.95, 0.12, 0.30), t);
    }
    return vec3(0.96, 0.48, 0.91);
}

vec4 hook() {
    vec4 c = HOOKED_texOff(0);
    float luma = clamp(dot(max(c.rgb, vec3(0.0)), vec3(0.2627, 0.6780, 0.0593)), 0.0, 1.0);
    return vec4(false_color_map(luma), c.a);
}

`

const haGamutPass = `//!HOOK OUTPUT
//!BIND HOOKED
//!WHEN haGW
//!DESC MyPlayerGO HDR analysis: gamut warning

vec4 hook() {
    vec4 c = HOOKED_texOff(0);
    vec3 rgb = max(c.rgb, vec3(0.0));
    float luma = dot(rgb, vec3(0.2627, 0.6780, 0.0593));
    float maxC = max(rgb.r, max(rgb.g, rgb.b));
    float minC = min(rgb.r, min(rgb.g, rgb.b));
    float sat = maxC > 0.02 ? (maxC - minC) / maxC : 0.0;

    if (sat > 0.72 && luma > 0.22) {
        return vec4(0.94, 0.27, 0.83, c.a);
    }
    if (sat > 0.50 && luma > 0.14) {
        return vec4(0.22, 0.80, 0.89, c.a);
    }
    float g = luma * 0.42;
    return vec4(g, g, g, c.a);
}

`

// The histograms and counters start each measured frame empty.
var haClearPass = fmt.Sprintf(`//!HOOK MAIN
//!BIND MPGHA
//!SAVE MPGHA0
//!WIDTH 256
//!HEIGHT %d
//!COMPUTE 16 16
//!WHEN haStats
//!DESC MyPlayerGO HDR analysis: clear

//COMMON

void hook() {
    if (!ha_measuring())
        return;
    uint i = gl_GlobalInvocationID.y * 256u + gl_GlobalInvocationID.x;
    if (i < HA_UVB * HA_UVB)
        ha_uv[i] = 0u;
    if (i < HA_WFC * HA_WFR)
        ha_wf[i] = 0u;
    if (i < 6u)
        ha_cnt[i] = 0u;
}

`, (max(haUVBins*haUVBins, haWFCols*haWFRows)+255)/256)

// The gather: one thread per grid sample (the grid is about 540 rows),
// each workgroup reduces its 16×16 samples (sum, and the brightest and
// darkest 3×3-sample region with where it is) into its own slot; the
// histograms take every other sample each way.
const haGatherPass = `//!HOOK MAIN
//!BIND HOOKED
//!BIND MPGHA
//!SAVE MPGHA1
//!WIDTH HOOKED.w 540 * HOOKED.h /
//!HEIGHT 540
//!COMPUTE 16 16
//!WHEN haStats
//!DESC MyPlayerGO HDR analysis: gather

//COMMON

shared float t_l[324];
shared float s_sum[256];
shared uint s_cnt[256];
shared float s_mx[256];
shared uint s_mxp[256];
shared float s_mn[256];
shared uint s_mnp[256];
shared uint s_cat[5];
shared uint s_uvmax;
shared uint s_tie[6];

vec3 ha_fetch(ivec2 g, ivec2 gs) {
    vec2 pos = (floor((vec2(g) + 0.5) / vec2(gs) * HOOKED_size) + 0.5) / HOOKED_size;
    return ha_nits(textureLod(HOOKED_raw, pos, 0.0).rgb * HOOKED_mul);
}

void hook() {
    // A frame that isn't measured reads nothing and writes nothing (the
    // barriers below stay in uniform flow, so no early return).
    bool meas = ha_measuring();
    ivec2 gs = imageSize(out_image);
    uint lid = gl_LocalInvocationIndex;
    ivec2 base = ivec2(gl_WorkGroupID.xy) * 16;
    for (uint i = meas ? lid : 324u; i < 324u; i += 256u) {
        ivec2 g = base + ivec2(int(i % 18u), int(i / 18u)) - 1;
        bool ok = all(greaterThanEqual(g, ivec2(0))) && all(lessThan(g, gs));
        t_l[i] = ok ? ha_lum2020(ha_to2020(ha_fetch(g, gs))) : -1.0;
    }
    if (lid < 5u)
        s_cat[lid] = 0u;
    if (lid < 6u)
        s_tie[lid] = 0u;
    if (lid == 0u)
        s_uvmax = 0u;
    barrier();

    ivec2 g = ivec2(gl_GlobalInvocationID.xy);
    ivec2 l = ivec2(gl_LocalInvocationID.xy);
    bool valid = meas && all(lessThan(g, gs));
    float reg = 0.0;
    float rn = 0.0;
    for (int dy = valid ? 0 : 3; dy < 3; dy++) {
        for (int dx = 0; dx < 3; dx++) {
            float v = t_l[(l.y + dy) * 18 + l.x + dx];
            if (v >= 0.0) {
                reg += v;
                rn += 1.0;
            }
        }
    }
    reg = rn > 0.0 ? reg / rn : 0.0;
    float lum = valid ? max(t_l[(l.y + 1) * 18 + l.x + 1], 0.0) : 0.0;
    uint pos = uint(g.x) | (uint(g.y) << 16);
    s_sum[lid] = lum;
    s_cnt[lid] = valid ? 1u : 0u;
    s_mx[lid] = valid ? reg : -1.0;
    s_mxp[lid] = pos;
    s_mn[lid] = valid ? reg : 1e9;
    s_mnp[lid] = pos;

    if (valid && ((g.x | g.y) & 1) == 0) {
        vec3 c = ha_to2020(ha_fetch(g, gs));
        float L = max(ha_lum2020(c), 0.0);
        uint col = min(uint(float(g.x) * float(HA_WFC) / float(gs.x)), HA_WFC - 1u);
        uint row = min(uint(ha_pq_enc(L) * float(HA_WFR)), HA_WFR - 1u);
        atomicAdd(ha_wf[row * HA_WFC + col], 1u);
        if (L >= 0.01) {
            atomicAdd(s_cat[ha_category(c)], 1u);
            atomicAdd(s_cat[4], 1u);
            vec2 uv = ha_uvof(c);
            if (all(greaterThanEqual(uv, vec2(0.0))) && all(lessThan(uv, vec2(HA_UVMAX)))) {
                uvec2 bin = min(uvec2(uv / HA_UVMAX * float(HA_UVB)), uvec2(HA_UVB - 1u));
                uint old = atomicAdd(ha_uv[bin.y * HA_UVB + bin.x], 1u);
                atomicMax(s_uvmax, old + 1u);
            }
        }
    }
    barrier();

    for (uint s = 128u; s > 0u; s >>= 1u) {
        if (lid < s) {
            s_sum[lid] += s_sum[lid + s];
            s_cnt[lid] += s_cnt[lid + s];
            if (s_mx[lid + s] > s_mx[lid]) {
                s_mx[lid] = s_mx[lid + s];
                s_mxp[lid] = s_mxp[lid + s];
            }
            if (s_mn[lid + s] < s_mn[lid]) {
                s_mn[lid] = s_mn[lid + s];
                s_mnp[lid] = s_mnp[lid + s];
            }
        }
        barrier();
    }
    // Where the brightest / darkest is: the middle of the samples within
    // a hair of it (a flat patch is marked at its middle, not its edge).
    float gmx = s_mx[0];
    float gmn = s_mn[0];
    if (valid && reg >= gmx - max(gmx * 0.005, 1e-6)) {
        atomicAdd(s_tie[0], uint(g.x));
        atomicAdd(s_tie[1], uint(g.y));
        atomicAdd(s_tie[2], 1u);
    }
    if (valid && reg <= gmn + max(gmn * 0.02, 1e-4)) {
        atomicAdd(s_tie[3], uint(g.x));
        atomicAdd(s_tie[4], uint(g.y));
        atomicAdd(s_tie[5], 1u);
    }
    barrier();
    if (lid == 0u && meas) {
        uint gi = gl_WorkGroupID.y * gl_NumWorkGroups.x + gl_WorkGroupID.x;
        uint mxp = s_mxp[0];
        uint mnp = s_mnp[0];
        if (s_tie[2] > 0u)
            mxp = ((s_tie[0] + s_tie[2] / 2u) / s_tie[2]) | (((s_tie[1] + s_tie[2] / 2u) / s_tie[2]) << 16);
        if (s_tie[5] > 0u)
            mnp = ((s_tie[3] + s_tie[5] / 2u) / s_tie[5]) | (((s_tie[4] + s_tie[5] / 2u) / s_tie[5]) << 16);
        if (gi < HA_GROUPS) {
            ha_gsum[gi] = s_sum[0];
            ha_gcnt[gi] = s_cnt[0];
            ha_gmax[gi] = s_mx[0];
            ha_gmaxp[gi] = mxp;
            ha_gmin[gi] = s_mn[0];
            ha_gminp[gi] = mnp;
            ha_gmaxn[gi] = max(s_tie[2], 1u);
            ha_gminn[gi] = max(s_tie[5], 1u);
        }
        for (uint k = 0u; k < 5u; k++)
            atomicAdd(ha_cnt[k], s_cat[k]);
        atomicMax(ha_cnt[5], s_uvmax);
        if (gi == 0u) {
            ha_cnt[6] = min(gl_NumWorkGroups.x * gl_NumWorkGroups.y, HA_GROUPS);
            ha_cnt[7] = uint(gs.x) | (uint(gs.y) << 16);
        }
    }
}

`

// The prepare pass, on a measured frame: the histograms as the overlays
// draw them, so each screen pixel reads four values instead of blurring
// dozens. The waveform: each bin's share of its column's samples (columns
// get one or two samples' worth, so counts alone would stripe) and a glow
// over the rows around it. The u′v′ chart: each bin a soft gaussian over
// its neighbours, of the log of the count (so a few pixels still show).
var haPrepPass = fmt.Sprintf(`//!HOOK MAIN
//!BIND MPGHA
//!SAVE MPGHA3
//!WIDTH %d
//!HEIGHT %d
//!COMPUTE 16 16
//!WHEN haStats
//!DESC MyPlayerGO HDR analysis: prepare

//COMMON

float hp_wfn(ivec2 b, vec2 gs) {
    ivec2 cm = ivec2(int(HA_WFC) - 1, int(HA_WFR) - 1);
    uvec2 c = uvec2(clamp(b, ivec2(0), cm));
    float hx = gs.x * 0.5 / float(HA_WFC);
    float cols = ceil(float(c.x + 1u) * hx - 1e-4) - ceil(float(c.x) * hx - 1e-4);
    return float(ha_wf[c.y * HA_WFC + c.x]) / max(cols * ceil(gs.y * 0.5), 1.0);
}

void hook() {
    if (!ha_measuring())
        return;
    ivec2 b = ivec2(gl_GlobalInvocationID.xy);
    if (b.x < int(HA_WFC) && b.y < int(HA_WFR)) {
        vec2 gs = vec2(float(ha_cnt[7] & 0xffffu), float(ha_cnt[7] >> 16));
        float core = 0.0;
        float glow = 0.0;
        // Seven taps: the five rows around the bin for the glow, and its
        // neighbours each side, a quarter each, for the trace (columns of
        // a uniform patch then read the same where the grid's sampled
        // columns fall unevenly into bins).
        for (int j = 0; j < 7 + ha_z(); j++) {
            ivec2 d = j < 5 ? ivec2(0, j - 2) : ivec2(j * 2 - 11, 0);
            float v = hp_wfn(b + d, gs);
            core += v * (j == 2 ? 0.5 : j >= 5 ? 0.25 : 0.0);
            glow += v * (j == 2 ? 0.4 : j == 1 || j == 3 ? 0.25 : j < 5 ? 0.1 : 0.0);
        }
        ha_wfg[uint(b.y) * HA_WFC + uint(b.x)] = vec2(core, glow);
    }
    if (b.x < int(HA_UVB) && b.y < int(HA_UVB)) {
        float m = log(1.0 + max(float(ha_cnt[5]), 1.0));
        float sum = 0.0;
        for (int j = 0; j < 25 + ha_z(); j++) {
            ivec2 d = ivec2(j %% 5 - 2, j / 5 - 2);
            ivec2 bb = b + d;
            if (any(lessThan(bb, ivec2(0))) || any(greaterThanEqual(bb, ivec2(int(HA_UVB)))))
                continue;
            float n = float(ha_uv[uint(bb.y) * HA_UVB + uint(bb.x)]);
            if (n > 0.0)
                sum += exp(-float(d.x * d.x + d.y * d.y) * 1.1) * (0.35 + 0.65 * log(1.0 + n) / m);
        }
        ha_uvg[uint(b.y) * HA_UVB + uint(b.x)] = sum;
    }
}

`, max(haWFCols, haUVBins), max(haWFRows, haUVBins))

// The resolve: one workgroup folds the workgroups' slots into the frame's
// numbers (on a measured frame), lays out the numbers' text, and counts
// the frames to the next measured one.
const haResolvePass = `//!HOOK MAIN
//!BIND MPGHA
//!SAVE MPGHA2
//!WIDTH 1
//!HEIGHT 1
//!COMPUTE 1 1 16 16
//!WHEN haStats
//!DESC MyPlayerGO HDR analysis: resolve

//COMMON

shared float r_sum[256];
shared uint r_cnt[256];
shared float r_mx[256];
shared uint r_mxp[256];
shared float r_mn[256];
shared uint r_mnp[256];
shared vec3 r_hc[256];
shared vec3 r_lc[256];

vec2 ha_unpack(uint p) { return vec2(float(p & 0xffffu), float(p >> 16)); }

// Writes v as text into run r: dec decimals, b the glyph set (0 small
// regular, 16 large semibold, 32 small semibold), commas between
// thousands, a % sign after. The run's width is in ems. One loop over the
// digits, the run's length and width kept in registers (the compiler
// took hundreds of milliseconds over the nested version).
void ha_num(uint r, float v, int dec, int b, bool comma, bool pct) {
    float em = ha_set(uint(b)).x;
    v = clamp(v, 0.0, 1e7);
    uint m = dec >= 3 ? 1000u : dec == 2 ? 100u : dec == 1 ? 10u : 1u;
    uint t = uint(floor(v * float(m) + 0.5));
    uint ip = t / m;
    uint nd = 1u;
    uint pw = m;
    while (nd < 8u && ip / (pw / m) >= 10u) {
        pw *= 10u;
        nd++;
    }
    uint nf = uint(dec);
    uint n = 0u;
    float w = 0.0;
    for (uint i = 0u; i < nd + nf; i++) {
        int it = b + int((t / pw) % 10u);
        if (n < HA_RL) {
            ha_runs[r * HA_RL + n] = uint(it);
            w += HA_ITEM[it].w;
            n++;
        }
        int sep = -1;
        if (i + 1u == nd && nf > 0u)
            sep = b + 10;
        else if (comma && i + 1u < nd && (nd - 1u - i) % 3u == 0u)
            sep = b + 11;
        else if (pct && i + 1u == nd + nf)
            sep = b + 12;
        if (sep >= 0 && n < HA_RL) {
            ha_runs[r * HA_RL + n] = uint(sep);
            w += HA_ITEM[sep].w;
            n++;
        }
        pw /= 10u;
    }
    ha_rlen[r] = n;
    ha_rw[r] = w / em;
}
int ha_dec(float v) { return v < 1.0 ? 3 : v < 10.0 ? 2 : v < 1000.0 ? 1 : 0; }
// The markers' values: whole nits from 10 (after rounding), one decimal
// under 10, two under 1; below 0.01 they read 0.01 and the draw pass puts
// a "<" in front.
int ha_mdec(float v) { return v >= 9.95 ? 0 : v >= 0.995 ? 1 : 2; }

void hook() {
    bool meas = ha_measuring();
    uint lid = gl_LocalInvocationIndex;
    uint ng = meas ? ha_cnt[6] : 0u;
    float sum = 0.0;
    uint cnt = 0u;
    float mx = -1.0;
    uint mxp = 0u;
    float mn = 1e9;
    uint mnp = 0u;
    for (uint i = lid; i < ng; i += 256u) {
        sum += ha_gsum[i];
        cnt += ha_gcnt[i];
        if (ha_gmax[i] > mx) {
            mx = ha_gmax[i];
            mxp = ha_gmaxp[i];
        }
        if (ha_gmin[i] < mn) {
            mn = ha_gmin[i];
            mnp = ha_gminp[i];
        }
    }
    r_sum[lid] = sum;
    r_cnt[lid] = cnt;
    r_mx[lid] = mx;
    r_mxp[lid] = mxp;
    r_mn[lid] = mn;
    r_mnp[lid] = mnp;
    barrier();
    for (uint s = 128u; s > 0u; s >>= 1u) {
        if (lid < s) {
            r_sum[lid] += r_sum[lid + s];
            r_cnt[lid] += r_cnt[lid + s];
            if (r_mx[lid + s] > r_mx[lid]) {
                r_mx[lid] = r_mx[lid + s];
                r_mxp[lid] = r_mxp[lid + s];
            }
            if (r_mn[lid + s] < r_mn[lid]) {
                r_mn[lid] = r_mn[lid + s];
                r_mnp[lid] = r_mnp[lid + s];
            }
        }
        barrier();
    }
    // Where to mark: the middle of the brightest (darkest) patch, the
    // tie-weighted centre of the workgroups as bright as the brightest
    // within 64 samples of it (each group already gives the centre of its
    // own ties), so a patch wider than a group is marked in its middle and
    // two highlights far apart are not averaged.
    float gmx = r_mx[0];
    float gmn = r_mn[0];
    vec2 pmx = ha_unpack(r_mxp[0]);
    vec2 pmn = ha_unpack(r_mnp[0]);
    vec3 hc = vec3(0.0);
    vec3 lc = vec3(0.0);
    for (uint i = lid; i < ng; i += 256u) {
        if (ha_gmax[i] >= gmx - max(gmx * 0.005, 1e-6)) {
            vec2 q = ha_unpack(ha_gmaxp[i]);
            if (distance(q, pmx) < 64.0)
                hc += vec3(q, 1.0) * float(ha_gmaxn[i]);
        }
        if (ha_gmin[i] <= gmn + max(gmn * 0.02, 1e-4)) {
            vec2 q = ha_unpack(ha_gminp[i]);
            if (distance(q, pmn) < 64.0)
                lc += vec3(q, 1.0) * float(ha_gminn[i]);
        }
    }
    r_hc[lid] = hc;
    r_lc[lid] = lc;
    barrier();
    for (uint s = 128u; s > 0u; s >>= 1u) {
        if (lid < s) {
            r_hc[lid] += r_hc[lid + s];
            r_lc[lid] += r_lc[lid + s];
        }
        barrier();
    }
    if (lid != 0u)
        return;
    if (r_hc[0].z > 0.0)
        pmx = r_hc[0].xy / r_hc[0].z;
    if (r_lc[0].z > 0.0)
        pmn = r_lc[0].xy / r_lc[0].z;

    if (meas) {
        vec2 gs = vec2(float(ha_cnt[7] & 0xffffu), float(ha_cnt[7] >> 16));
        float total = float(ha_cnt[4]);
        ha_res[0] = r_cnt[0] > 0u ? r_sum[0] / float(r_cnt[0]) : 0.0;
        ha_res[1] = max(r_mx[0], 0.0);
        ha_res[2] = r_mn[0] < 1e8 ? r_mn[0] : 0.0;
        ha_res[3] = (pmx.x + 0.5) / gs.x;
        ha_res[4] = (pmx.y + 0.5) / gs.y;
        ha_res[5] = (pmn.x + 0.5) / gs.x;
        ha_res[6] = (pmn.y + 0.5) / gs.y;
        ha_res[7] = total;
        for (uint k = 0u; k < 4u + ha_zu(); k++)
            ha_res[11u + k] = total > 0.0 ? 100.0 * float(ha_cnt[k]) / total : 0.0;
    }
    // The next measured frame.
    ha_frame = ha_frame + 1u;
    ha_skip = ha_frame % uint(max(haEvery, 1.0) + 0.5) == 0u ? 0u : 1u;

    // The numbers' runs, one formatting site: 0-2 avg / max / min (large),
    // 3-6 coverage %, 7 samples, 8-13 the chart's ticks 0.1 … 0.6, 14-18
    // 1 … 10000 nits, 19 the display's peak, 20-21 max / min (small
    // semibold, for the markers). The words follow.
    for (uint j = 0u; j < 22u + ha_zu(); j++) {
        float v = haOutPeak;
        int dec = 0;
        int gset = 0;
        if (j < 3u) {
            v = ha_res[j];
            dec = ha_dec(v);
            gset = 16;
        } else if (j < 7u) {
            v = ha_res[11u + j - 3u];
            dec = 1;
            gset = 32;
        } else if (j == 7u) {
            v = ha_res[7];
        } else if (j < 14u) {
            v = float(j - 7u) * 0.1;
            dec = 1;
        } else if (j < 19u) {
            v = pow(10.0, float(j - 14u));
        } else if (j > 19u) {
            v = max(ha_res[j - 19u], 0.01);
            dec = ha_mdec(v);
            gset = 32;
        }
        ha_num(j, v, dec, gset, j == 7u, j >= 3u && j < 7u);
    }
    for (uint k = 0u; k < HA_NWORDS + ha_zu(); k++) {
        ha_runs[(HA_WRUN + k) * HA_RL] = HA_WITEM + k;
        ha_rlen[HA_WRUN + k] = 1u;
        ha_rw[HA_WRUN + k] = HA_ITEM[HA_WITEM + k].w / ha_set(HA_WITEM + k).x;
    }
}

`

// The overlays: a compute pass draws them into their own texture
// (premultiplied, sRGB-coded colours) and a small pass lays that over the
// picture in the display's light. Drawing apart from the picture keeps
// the big shader the same whatever mpv's output stage is, so it is
// compiled once and then comes from mpv's shader cache; the compositing
// pass is the one merged with mpv's output conversion. Each text element
// only tests its box; the one under the pixel is drawn once at the end
// (a single glyph-sampling site keeps the shader small).
const haDrawPass = `//!HOOK OUTPUT
//!BIND MPGHA
//!BIND MPGHAFONT
//!BIND MPGHALOCUS
//!SAVE MPGHAOV
//!WIDTH HOOKED.w
//!HEIGHT HOOKED.h
//!COMPUTE 16 16
//!WHEN haStats
//!DESC MyPlayerGO HDR analysis: overlays

//COMMON

struct HaPick {
    vec2 o;
    float em;
    uint r;
    vec3 c;
    float a;
};

// The sheets are the app's (#16171b, a hairline edge; 92 % so HDR highlights don't shine through); colour is
// kept for what carries meaning: the brightest (warm) and darkest (cool)
// spots, the gamuts, the waveform's trace.
const vec3 HA_BG = vec3(0.086, 0.090, 0.106);
const vec3 HA_HI = vec3(1.0, 0.62, 0.36);
const vec3 HA_LO = vec3(0.42, 0.70, 1.0);
const vec3 HA_C_SRGB = vec3(0.39, 0.82, 1.0);
const vec3 HA_C_P3 = vec3(1.0, 0.80, 0.26);
const vec3 HA_C_2020 = vec3(0.80, 0.46, 1.0);
const vec3 HA_C_OUT = vec3(1.0, 0.36, 0.33);
const vec3 HA_TRACE = vec3(0.42, 0.92, 0.76);

float ha_w(uint r, float em) { return ha_rw[r] * em; }

// Text run r with its baseline at (x, by); em is the font size in screen
// pixels. Each text only tests its box; the one under the pixel is drawn
// once at the end (a single glyph-sampling site keeps the shader small).
void ha_t(inout HaPick k, vec2 p, float x, float by, float em, uint r, vec3 c, float a) {
    vec3 st = ha_set(ha_runs[r * HA_RL]);
    float s = em / st.x;
    vec2 o = vec2(floor(x + 0.5), floor(by + 0.5) - st.y * s);
    if (p.x >= o.x - HA_PAD * s && p.x < o.x + ha_w(r, em) + HA_PAD * s && p.y >= o.y && p.y < o.y + st.z * s)
        k = HaPick(o, em, r, c, a);
}

// The run's coverage at p: four bilinear taps over the pixel's footprint
// in the atlas (the atlas is drawn at about twice the size on a 1080p
// screen, about the size at 4K).
float ha_run(vec2 p, vec2 o, float em, uint r) {
    uint n = min(ha_rlen[r], HA_RL);
    float sc = ha_set(ha_runs[r * HA_RL]).x / em;
    vec2 q = (p - o) * sc;
    float d = 0.25 * sc;
    float pen = 0.0;
    float cov = 0.0;
    for (uint i = 0u; i < n; i++) {
        vec4 c = HA_ITEM[ha_runs[r * HA_RL + i]];
        float lx = q.x - pen + HA_PAD;
        if (lx >= 0.0 && lx < c.z) {
            vec2 a = c.xy + vec2(lx, q.y);
            float s = textureLod(MPGHAFONT, (a + vec2(-d, -d)) / HA_ATLAS, 0.0).r
                    + textureLod(MPGHAFONT, (a + vec2(d, -d)) / HA_ATLAS, 0.0).r
                    + textureLod(MPGHAFONT, (a + vec2(-d, d)) / HA_ATLAS, 0.0).r
                    + textureLod(MPGHAFONT, (a + vec2(d, d)) / HA_ATLAS, 0.0).r;
            cov = max(cov, s * 0.25);
        }
        pen += c.w;
    }
    return cov;
}

float ha_rr(vec2 p, vec2 o, vec2 s, float r) {
    vec2 q = abs(p - o - s * 0.5) - (s * 0.5 - vec2(r));
    return length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - r;
}
void ha_over(inout vec4 acc, vec3 c, float a) {
    a = clamp(a, 0.0, 1.0);
    acc.rgb = c * a + acc.rgb * (1.0 - a);
    acc.a = a + acc.a * (1.0 - a);
}
float ha_seg(vec2 p, vec2 a, vec2 b) {
    vec2 pa = p - a, ba = b - a;
    float h = clamp(dot(pa, ba) / max(dot(ba, ba), 1e-9), 0.0, 1.0);
    return length(pa - ba * h);
}
bool ha_in(vec2 p, vec2 o, vec2 s) { return all(greaterThanEqual(p, o - 2.0)) && all(lessThanEqual(p, o + s + 2.0)); }
// Coverage of a shape at signed distance d, of a line w wide at distance d.
float ha_fill(float d) { return clamp(0.5 - d, 0.0, 1.0); }
float ha_line(float d, float w) { return clamp(w * 0.5 + 0.5 - d, 0.0, 1.0); }

// A sheet: the app's dark glass, a hairline round the edge.
void ha_sheet(inout vec4 acc, vec2 p, vec2 o, vec2 s, float r, float a, float k) {
    float d = ha_rr(p, o, s, r);
    ha_over(acc, HA_BG, ha_fill(d) * a);
    float hw = max(1.0, 0.75 * k);
    ha_over(acc, vec3(1.0), ha_line(abs(d + hw * 0.5), hw) * 0.085);
}

// The light of a u′v′ point as a colour, for the chart.
vec3 ha_uvcolor(vec2 uv) {
    float dd = 6.0 * uv.x - 16.0 * uv.y + 12.0;
    vec2 xy = vec2(9.0 * uv.x, 4.0 * uv.y) / dd;
    vec3 xyz = vec3(xy.x / max(xy.y, 1e-4), 1.0, (1.0 - xy.x - xy.y) / max(xy.y, 1e-4));
    vec3 c = mat3(3.240970, -0.969244, 0.055630,
                  -1.537383, 1.875968, -0.203977,
                  -0.498611, 0.041555, 1.056972) * xyz;
    c = max(c, 0.0);
    return pow(c / max(max(c.r, max(c.g, c.b)), 1e-4), vec3(0.6));
}

// A gamut's triangle; uv is the pixel's chromaticity, px u′v′ per pixel.
void ha_tri(inout vec4 acc, vec2 uv, float px, vec2 r, vec2 g, vec2 b, vec3 col, float w) {
    float d = min(ha_seg(uv, r, g), min(ha_seg(uv, g, b), ha_seg(uv, b, r))) / px;
    ha_over(acc, col, ha_line(d, w) * 0.95);
}

// Whether the box (o, s), grown by m, meets a panel that is on.
bool ha_hits(vec2 o, vec2 s, float m, float k, vec2 size) {
    vec4 b = vec4(o - m, o + s + m);
    vec4 cr = vec4(20.0, 20.0, 320.0, 144.0) * k;
    vec4 ce = vec4(20.0 * k, size.y - 428.0 * k, 320.0 * k, size.y - 20.0 * k);
    vec4 sc = vec4(size.x - 440.0 * k, size.y - 264.0 * k, size.x - 20.0 * k, size.y - 20.0 * k);
    return (haCard > 0.5 && b.x < cr.z && b.z > cr.x && b.y < cr.w && b.w > cr.y)
        || (haCie > 0.5 && b.x < ce.z && b.z > ce.x && b.y < ce.w && b.w > ce.y)
        || (haScope > 0.5 && b.x < sc.z && b.z > sc.x && b.y < sc.w && b.w > sc.y);
}

// A brightest / darkest spot: a plain cross (haCross) or a thin reticle
// (ring, four ticks, a centre dot), each with a dark halo so it reads on
// any picture, and its light in a pill beside it.
void ha_marker(inout vec4 acc, inout HaPick pk, vec2 p, vec2 c, vec3 col, uint word, uint run, float k, vec2 size, vec2 size0) {
    // Under a panel: the panels show the numbers anyway.
    if (ha_hits(c, vec2(0.0), 0.0, k, size))
        return;
    bool cross = haCross > 0.5;
    if (cross) {
        // A plain cross: two thin lines in the spot's colour over a soft
        // dark halo, so it reads on any picture.
        vec2 qc = abs(p - c);
        float carm = 11.0 * k;
        float dc = min(length(vec2(max(qc.x - carm, 0.0), qc.y)), length(vec2(qc.x, max(qc.y - carm, 0.0))));
        ha_over(acc, vec3(0.0), ha_fill(dc - 2.2 * k) * 0.45);
        ha_over(acc, col, ha_fill(dc - 0.75 * k));
    } else {
        vec2 q = abs(p - c);
        float d = length(p - c);
        float ax = max(q.x, q.y);
        float arm = length(vec2(max(max(9.5 * k - ax, ax - 15.0 * k), 0.0), min(q.x, q.y)));
        float sh = min(min(abs(d - 6.0 * k), arm) - 0.65 * k, d - 1.5 * k);
        ha_over(acc, vec3(0.0), ha_fill(sh - 1.25 * k) * 0.5);
        ha_over(acc, col, ha_fill(sh));
    }
    // Its light in a pill beside it ("1000 nits"; the reticle adds 最高 /
    // 最低): a "<" in front when it is below 0.01 nits (run 20 is the
    // brightest, ha_res[1]; run 21 the darkest, ha_res[2]).
    float le = 11.0 * k;
    float ve = 12.5 * k;
    bool lt = ha_res[run - 19u] < 0.01;
    float lw = lt ? 0.62 * ve : 0.0;
    float ww = cross ? 0.0 : ha_w(word, le) + 5.0 * k;
    vec2 ls = vec2(ww + lw + ha_w(run, ve) + ha_w(HA_W_NITS, le) + 25.0 * k, (cross ? 22.0 : 24.0) * k);
    // Right of the spot, else left, below, above: the first place inside
    // the panels' frame (clear of the bars) and clear of the panels; else
    // the first one clear of the panels once moved inside the picture (a
    // spot at the edge or under a bar); else none (the cross alone).
    vec2 pmin = vec2(8.0 * k, 8.0 * k - haPadT * size0.y);
    vec2 pmax = vec2(size.x, size0.y * (1.0 - haPadT)) - 8.0 * k - ls;
    vec2 lo = vec2(-1e5);
    vec2 lf = vec2(-1e5);
    for (int i = 0; i < 4 + ha_z(); i++) {
        vec2 o = i == 0 ? vec2(c.x + 21.0 * k, c.y - ls.y * 0.5)
               : i == 1 ? vec2(c.x - 21.0 * k - ls.x, c.y - ls.y * 0.5)
               : i == 2 ? vec2(c.x - ls.x * 0.5, c.y + 21.0 * k)
                        : vec2(c.x - ls.x * 0.5, c.y - 21.0 * k - ls.y);
        vec2 oc = clamp(o, pmin, pmax);
        if (ha_hits(oc, ls, 2.0 * k, k, size))
            continue;
        if (lf.x < -1e4)
            lf = oc;
        if (all(greaterThanEqual(o, vec2(8.0 * k))) && all(lessThanEqual(o, size - 8.0 * k - ls))) {
            lo = o;
            break;
        }
    }
    if (lo.x < -1e4)
        lo = lf;
    if (lo.x < -1e4 || ha_rr(p, lo, ls, ls.y * 0.5) > 1.0)
        return;
    ha_sheet(acc, p, lo, ls, ls.y * 0.5, 0.92, k);
    float by = lo.y + ls.y * 0.5 + 0.37 * le;
    float x = lo.x + 11.0 * k;
    if (!cross) {
        ha_t(pk, p, x, by, le, word, col, 1.0);
        x += ww;
    }
    vec3 vc = cross ? mix(col, vec3(1.0), 0.3) : vec3(1.0);
    if (lt) {
        // "<", drawn: the atlas has no such glyph.
        vec2 a = vec2(x + 0.44 * ve, by - 0.60 * ve);
        vec2 m = vec2(x + 0.04 * ve, by - 0.34 * ve);
        vec2 b = vec2(x + 0.44 * ve, by - 0.08 * ve);
        float dl = min(ha_seg(p, a, m), ha_seg(p, m, b));
        ha_over(acc, vc, ha_line(dl, max(1.0, 0.09 * ve)) * 0.95);
        x += lw;
    }
    ha_t(pk, p, x, by, ve, run, vc, 0.95);
    x += ha_w(run, ve) + 3.0 * k;
    ha_t(pk, p, x, by, le, HA_W_NITS, vec3(1.0), 0.5);
}

// The brightness card: average, brightest and darkest light, and where
// they sit on a 0 … 10000 nits (PQ) scale.
void ha_card(inout vec4 acc, inout HaPick pk, vec2 p, float k) {
    vec2 o = vec2(20.0) * k;
    vec2 s = vec2(300.0, 124.0) * k;
    if (!ha_in(p, o, s))
        return;
    ha_sheet(acc, p, o, s, 16.0 * k, 0.92, k);
    float pd = 16.0 * k;
    float ty = o.y + 27.0 * k;
    ha_t(pk, p, o.x + pd, ty, 12.5 * k, HA_W_TITLE, vec3(1.0), 0.92);
    float ue = 11.0 * k;
    ha_t(pk, p, o.x + s.x - pd - ha_w(HA_W_NITS, ue), ty, ue, HA_W_NITS, vec3(1.0), 0.4);
    float cw = (s.x - 2.0 * pd) / 3.0;
    for (uint i = 0u; i < 3u + ha_zu(); i++) {
        float x = o.x + pd + float(i) * cw;
        if (i > 0u) {
            ha_over(acc, vec3(1.0), ha_line(ha_seg(p, vec2(x - 0.5, o.y + 42.0 * k), vec2(x - 0.5, o.y + 86.0 * k)), 1.0) * 0.08);
            x += 13.0 * k;
            ha_over(acc, i == 1u ? HA_HI : HA_LO, ha_fill(length(p - vec2(x + 3.0 * k, o.y + 50.0 * k)) - 3.0 * k));
            ha_t(pk, p, x + 10.0 * k, o.y + 54.0 * k, ue, HA_W_AVG + i, vec3(1.0), 0.5);
        } else {
            ha_t(pk, p, x, o.y + 54.0 * k, ue, HA_W_AVG, vec3(1.0), 0.5);
        }
        ha_t(pk, p, x, o.y + 84.0 * k, 23.0 * k, i, vec3(1.0), 0.96);
    }
    vec2 bo = vec2(o.x + pd, o.y + 96.0 * k);
    vec2 bs = vec2(s.x - 2.0 * pd, 4.0 * k);
    if (abs(p.y - bo.y - bs.y * 0.5) < 7.0 * k) {
        ha_over(acc, vec3(1.0), ha_fill(ha_rr(p, bo, bs, 2.0 * k)) * 0.08);
        float x0 = bo.x + bs.x * ha_pq_enc(ha_res[2]);
        float x1 = max(bo.x + bs.x * ha_pq_enc(ha_res[1]), x0 + bs.y);
        float t = clamp((p.x - x0) / max(x1 - x0, 1.0), 0.0, 1.0);
        ha_over(acc, mix(HA_LO, HA_HI, t), ha_fill(ha_rr(p, vec2(x0, bo.y), vec2(x1 - x0, bs.y), 2.0 * k)) * 0.9);
        float xa = bo.x + bs.x * ha_pq_enc(ha_res[0]);
        float ad = ha_rr(p, vec2(xa - 1.0 * k, bo.y - 3.0 * k), vec2(2.0 * k, bs.y + 6.0 * k), 1.0 * k);
        ha_over(acc, HA_BG, ha_fill(ad - 1.0 * k));
        ha_over(acc, vec3(1.0), ha_fill(ad));
    }
    float te = 9.0 * k;
    for (uint i = 0u; i < 5u + ha_zu(); i++) {
        float tx = bo.x + bs.x * ha_pq_enc(pow(10.0, float(i)));
        float tw = ha_w(14u + i, te);
        ha_t(pk, p, i == 4u ? tx - tw : tx - tw * 0.5, o.y + 113.0 * k, te, 14u + i, vec3(1.0), 0.32);
    }
}

// The CIE 1976 u′v′ chart: the spectral locus faintly in its colours, the
// frame's chromaticities as a glow, the three gamuts, and the share of
// the picture in each.
void ha_cie(inout vec4 acc, inout HaPick pk, vec2 p, float k, vec2 size) {
    vec2 s = vec2(300.0, 408.0) * k;
    vec2 o = vec2(20.0 * k, size.y - 20.0 * k - s.y);
    if (!ha_in(p, o, s))
        return;
    ha_sheet(acc, p, o, s, 16.0 * k, 0.92, k);
    float pd = 16.0 * k;
    float ty = o.y + 27.0 * k;
    ha_t(pk, p, o.x + pd, ty, 12.5 * k, HA_W_CIE, vec3(1.0), 0.92);
    float se = 11.0 * k;
    ha_t(pk, p, o.x + s.x - pd - ha_w(HA_W_CIESUB, se), ty, se, HA_W_CIESUB, vec3(1.0), 0.4);

    float ps = 246.0 * k;
    vec2 po = o + vec2(38.0, 44.0) * k;
    float le = 9.5 * k;
    if (all(greaterThanEqual(p, po - 3.0 * k)) && all(lessThanEqual(p, po + ps + 3.0 * k))) {
        float px = HA_UVMAX / ps;
        vec2 uv = vec2(p.x - po.x, po.y + ps - p.y) * px;
        if (all(greaterThanEqual(p, po)) && all(lessThanEqual(p, po + ps))) {
            vec2 gd = abs(fract(uv / 0.1 + 0.5) - 0.5) * 0.1 / px;
            ha_over(acc, vec3(1.0), ha_line(min(gd.x, gd.y), 1.0) * 0.05);
        }
        // The spectral locus: its signed distance (worked out in Go into
        // MPGHALOCUS), one bilinear tap; faintly in its colours inside.
        // (Past the chart's edge the field clamps: add the way beyond.)
        vec2 uc = clamp(uv, vec2(0.0), vec2(HA_UVMAX));
        float sd = ((textureLod(MPGHALOCUS, uc / HA_UVMAX, 0.0).r - 0.5) * (2.0 * HA_SDFR) + length(uv - uc)) / px;
        ha_over(acc, ha_uvcolor(uv), ha_fill(sd) * 0.10);
        ha_over(acc, vec3(1.0), ha_line(abs(sd), 1.0 * k) * 0.38);
        // The frame's chromaticities as a glow (the prepare pass blurred
        // the histogram), bilinear between bins.
        vec2 fb = uv / HA_UVMAX * float(HA_UVB) - 0.5;
        ivec2 b0 = ivec2(floor(fb));
        vec2 bt = fb - vec2(b0);
        ivec2 bm = ivec2(int(HA_UVB) - 1);
        uvec2 u0 = uvec2(clamp(b0, ivec2(0), bm));
        uvec2 u1 = uvec2(clamp(b0 + 1, ivec2(0), bm));
        float sum = mix(mix(ha_uvg[u0.y * HA_UVB + u0.x], ha_uvg[u0.y * HA_UVB + u1.x], bt.x),
                        mix(ha_uvg[u1.y * HA_UVB + u0.x], ha_uvg[u1.y * HA_UVB + u1.x], bt.x), bt.y);
        float t = 1.0 - exp(-1.8 * sum);
        if (t > 0.002)
            ha_over(acc, mix(ha_uvcolor(uv), vec3(1.0), 0.25 + 0.6 * t), t);
        float lw = 1.25 * k;
        ha_tri(acc, uv, px, vec2(0.5566, 0.5165), vec2(0.0556, 0.5868), vec2(0.1593, 0.1258), HA_C_2020, lw);
        ha_tri(acc, uv, px, vec2(0.4964, 0.5255), vec2(0.0986, 0.5777), vec2(0.1754, 0.1579), HA_C_P3, lw);
        ha_tri(acc, uv, px, vec2(0.4507, 0.5229), vec2(0.1250, 0.5625), vec2(0.1754, 0.1579), HA_C_SRGB, lw);
        // D65.
        float dw = length(uv - vec2(0.1978, 0.4683)) / px;
        ha_over(acc, vec3(0.0), ha_fill(dw - 3.0 * k) * 0.5);
        ha_over(acc, vec3(1.0), ha_fill(dw - 1.8 * k) * 0.9);
    }
    // Axes: ticks 0.1 … 0.6.
    for (uint i = 0u; i < 6u + ha_zu(); i++) {
        float f = float(i + 1u) * 0.1 / HA_UVMAX * ps;
        float w = ha_w(8u + i, le);
        ha_t(pk, p, po.x + f - w * 0.5, po.y + ps + 14.0 * k, le, 8u + i, vec3(1.0), 0.36);
        ha_t(pk, p, po.x - w - 7.0 * k, po.y + ps - f + 0.36 * le, le, 8u + i, vec3(1.0), 0.36);
    }
    ha_t(pk, p, po.x + ps + 4.0 * k, po.y + ps + 14.0 * k, le, HA_W_U, vec3(1.0), 0.5);
    ha_t(pk, p, po.x - ha_w(HA_W_V, le) - 7.0 * k, po.y + 3.0 * k, le, HA_W_V, vec3(1.0), 0.5);

    // The shares: one stacked bar, then a 2 × 2 table.
    float y0 = po.y + ps + 28.0 * k;
    vec2 bo = vec2(o.x + pd, y0);
    vec2 bs = vec2(s.x - 2.0 * pd, 4.0 * k);
    float bd = ha_rr(p, bo, bs, 2.0 * k);
    if (bd < 1.0) {
        float f = (p.x - bo.x) / bs.x * 100.0;
        float c0 = ha_res[11];
        float c1 = c0 + ha_res[12];
        float c2 = c1 + ha_res[13];
        float c3 = c2 + ha_res[14];
        vec3 col = f < c0 ? HA_C_SRGB : f < c1 ? HA_C_P3 : f < c2 ? HA_C_2020 : HA_C_OUT;
        ha_over(acc, f < c3 ? col : vec3(1.0), ha_fill(bd) * (f < c3 ? 0.95 : 0.08));
    }
    float cw = (bs.x - 16.0 * k) * 0.5;
    float ne = 11.0 * k;
    float ve = 11.5 * k;
    for (uint i = 0u; i < 4u + ha_zu(); i++) {
        float lx = bo.x + float(i % 2u) * (cw + 16.0 * k);
        float ly = y0 + 26.0 * k + float(i / 2u) * 20.0 * k;
        vec3 col = i == 0u ? HA_C_SRGB : i == 1u ? HA_C_P3 : i == 2u ? HA_C_2020 : HA_C_OUT;
        ha_over(acc, col, ha_fill(length(p - vec2(lx + 3.5 * k, ly - 4.0 * k)) - 3.5 * k));
        ha_t(pk, p, lx + 13.0 * k, ly, ne, HA_W_SRGB + i, vec3(1.0), 0.62);
        ha_t(pk, p, lx + cw - ha_w(3u + i, ve), ly, ve, 3u + i, vec3(1.0), 0.92);
    }
    ha_over(acc, vec3(1.0), ha_line(ha_seg(p, vec2(bo.x, y0 + 60.0 * k), vec2(bo.x + bs.x, y0 + 60.0 * k)), 1.0) * 0.07);
    float fe = 10.5 * k;
    float fy = y0 + 78.0 * k;
    ha_t(pk, p, bo.x, fy, fe, HA_W_PIX, vec3(1.0), 0.4);
    ha_t(pk, p, bo.x + ha_w(HA_W_PIX, fe) + 5.0 * k, fy, fe, 7u, vec3(1.0), 0.62);
    ha_t(pk, p, bo.x + bs.x - ha_w(HA_W_FOOT, fe), fy, fe, HA_W_FOOT, vec3(1.0), 0.32);
}

// The waveform's trace and glow (from the prepare pass) bilinear at f, in
// bins.
vec2 ha_wfat(vec2 f) {
    ivec2 c0 = ivec2(floor(f));
    vec2 t = f - vec2(c0);
    ivec2 cm = ivec2(int(HA_WFC) - 1, int(HA_WFR) - 1);
    uvec2 a0 = uvec2(clamp(c0, ivec2(0), cm));
    uvec2 a1 = uvec2(clamp(c0 + 1, ivec2(0), cm));
    return mix(mix(ha_wfg[a0.y * HA_WFC + a0.x], ha_wfg[a0.y * HA_WFC + a1.x], t.x),
               mix(ha_wfg[a1.y * HA_WFC + a0.x], ha_wfg[a1.y * HA_WFC + a1.x], t.x), t.y);
}

// The waveform: the light of each column of the picture on a PQ scale,
// as a glow, with reference white and (on an HDR display) its peak.
void ha_scope(inout vec4 acc, inout HaPick pk, vec2 p, float k, vec2 size) {
    vec2 s = vec2(420.0, 244.0) * k;
    vec2 o = vec2(size.x - 20.0 * k - s.x, size.y - 20.0 * k - s.y);
    if (!ha_in(p, o, s))
        return;
    ha_sheet(acc, p, o, s, 16.0 * k, 0.92, k);
    float pd = 16.0 * k;
    float ty = o.y + 27.0 * k;
    ha_t(pk, p, o.x + pd, ty, 12.5 * k, HA_W_SCOPE, vec3(1.0), 0.92);
    // The legend, from the right: the display's peak, reference white.
    float le = 10.5 * k;
    float sy = ty - 3.5 * k;
    float x = o.x + s.x - pd;
    if (haOutPQ > 0.5) {
        x -= ha_w(19u, le);
        ha_t(pk, p, x, ty, le, 19u, vec3(1.0), 0.75);
        x -= ha_w(HA_W_PEAK, le) + 4.0 * k;
        ha_t(pk, p, x, ty, le, HA_W_PEAK, vec3(1.0), 0.5);
        x -= 18.0 * k;
        ha_over(acc, HA_C_P3, ha_line(ha_seg(p, vec2(x, sy), vec2(x + 12.0 * k, sy)), 1.5 * k));
        x -= 14.0 * k;
    }
    x -= ha_w(HA_W_REF, le);
    ha_t(pk, p, x, ty, le, HA_W_REF, vec3(1.0), 0.5);
    x -= 18.0 * k;
    if (fract((p.x - x) / (4.0 * k)) < 0.55)
        ha_over(acc, vec3(1.0), ha_line(ha_seg(p, vec2(x, sy), vec2(x + 12.0 * k, sy)), 1.5 * k) * 0.6);

    vec2 po = o + vec2(46.0, 42.0) * k;
    vec2 ps = vec2(s.x - 46.0 * k - pd, s.y - 42.0 * k - 16.0 * k);
    float sd = ha_rr(p, po, ps, 6.0 * k);
    ha_over(acc, vec3(0.0), ha_fill(sd) * 0.28);
    bool in_plot = sd < 0.5;
    // Scale lines at 1, 10, 100, 1000 and 10000 nits.
    float ge = 9.5 * k;
    for (uint i = 0u; i < 5u + ha_zu(); i++) {
        float y = po.y + ps.y * (1.0 - ha_pq_enc(pow(10.0, float(i))));
        ha_t(pk, p, po.x - ha_w(14u + i, ge) - 8.0 * k, y + 0.34 * ge, ge, 14u + i, vec3(1.0), 0.36);
        if (in_plot)
            ha_over(acc, vec3(1.0), ha_line(abs(p.y - y), 1.0) * 0.07);
    }
    if (!in_plot)
        return;
    float qx = fract((p.x - po.x) / ps.x * 4.0 + 0.5) - 0.5;
    ha_over(acc, vec3(1.0), ha_line(abs(qx) * ps.x * 0.25, 1.0) * 0.035);
    // The trace, with a soft glow above and below it.
    vec2 cg = ha_wfat(vec2((p.x - po.x) / ps.x * float(HA_WFC), (1.0 - (p.y - po.y) / ps.y) * float(HA_WFR)) - 0.5);
    float core = cg.x;
    float g = 1.0 - exp(-cg.y * 30.0);
    ha_over(acc, HA_TRACE, g * 0.3);
    float a = 1.0 - exp(-core * 40.0);
    if (core > 0.0)
        ha_over(acc, mix(HA_TRACE, vec3(0.92, 1.0, 0.97), a), min(core * 4000.0, 1.0) * 0.35 + a);
    // Reference white (dashed) and the display's peak.
    float yw = po.y + ps.y * (1.0 - ha_pq_enc(203.0));
    if (fract((p.x - po.x) / (6.0 * k)) < 0.5)
        ha_over(acc, vec3(1.0), ha_line(abs(p.y - yw), 1.0) * 0.4);
    if (haOutPQ > 0.5) {
        float yp = po.y + ps.y * (1.0 - ha_pq_enc(haOutPeak));
        ha_over(acc, HA_C_P3, ha_line(abs(p.y - yp), 1.0 * k) * 0.8);
    }
}

void hook() {
    ivec2 gid = ivec2(gl_GlobalInvocationID.xy);
    ivec2 isz = imageSize(out_image);
    if (any(greaterThanEqual(gid, isz)))
        return;
    vec2 size0 = vec2(isz);
    vec2 p0 = vec2(gid) + 0.5;
    float k = ha_k(size0);
    if (!ha_region(p0, size0, k))
        return;
    // Everything below is laid out in the panels' frame (clear of the bars).
    vec2 p = ha_frame_p(p0, size0);
    vec2 size = ha_frame_size(size0);
    vec4 acc = vec4(0.0);
    HaPick pk = HaPick(vec2(0.0), 1.0, 0u, vec3(0.0), 0.0);
    if (haMark > 0.5 && ha_rlen[20] > 0u) {
        vec2 lo = ha_frame_p(vec2(ha_res[5], ha_res[6]) * size0, size0);
        vec2 hi = ha_frame_p(vec2(ha_res[3], ha_res[4]) * size0, size0);
        if (abs(p.y - lo.y) < 52.0 * k)
            ha_marker(acc, pk, p, lo, HA_LO, HA_W_LO, 21u, k, size, size0);
        if (abs(p.y - hi.y) < 52.0 * k)
            ha_marker(acc, pk, p, hi, HA_HI, HA_W_HI, 20u, k, size, size0);
    }
    if (haCard > 0.5)
        ha_card(acc, pk, p, k);
    if (haCie > 0.5)
        ha_cie(acc, pk, p, k, size);
    if (haScope > 0.5)
        ha_scope(acc, pk, p, k, size);
    if (pk.a > 0.0)
        ha_over(acc, pk.c, pk.a * ha_run(p, pk.o, pk.em, pk.r));
    imageStore(out_image, gid, acc);
}

`

// The overlays laid over the picture. Their white is haUIW nits on an
// HDR display (BT.2020 PQ), the display's white on an SDR one. They blend
// in the display's signal (PQ or gamma), which is close to how bright
// things look: blending in light let a bright picture shine through the
// panels.
var haComposePass = `//!HOOK OUTPUT
//!BIND HOOKED
//!BIND MPGHA
//!BIND MPGHAOV
//!WHEN haStats
//!DESC MyPlayerGO HDR analysis: compose

//REGION

vec3 hc_pq_enc(vec3 nits) {
    vec3 y = pow(clamp(nits / 10000.0, 0.0, 1.0), vec3(0.1593017578125));
    return pow((0.8359375 + 18.8515625 * y) / (1.0 + 18.6875 * y), vec3(78.84375));
}

vec4 hook() {
    vec4 base = HOOKED_texOff(0);
    vec2 size = HOOKED_size;
    if (!ha_region(HOOKED_pos * size, size, ha_k(size)))
        return base;
    vec4 acc = MPGHAOV_texOff(0);
    if (acc.a <= 0.0)
        return base;
    vec3 c = clamp(acc.rgb / max(acc.a, 1e-4), 0.0, 1.0);
    if (haOutPQ > 0.5) {
        c = hc_pq_enc(mat3(0.627404, 0.069097, 0.016391,
                           0.329283, 0.919541, 0.088013,
                           0.043313, 0.011362, 0.895595) * pow(c, vec3(2.2)) * haUIW);
    }
    return vec4(base.rgb * (1.0 - acc.a) + c * acc.a, base.a);
}

`

// haRegionGLSL is ha_region and ha_k, for the compose pass.
func haRegionGLSL() string {
	a := strings.Index(haCommonGLSL, "float ha_k(vec2 size)")
	b := strings.Index(haCommonGLSL, "// Zero, but not to the compiler:")
	if a < 0 || b < a {
		return ""
	}
	return haCommonGLSL[a:b]
}

// haCheck reports an atlas item the shader needs but the atlas lacks.
func haCheck() error {
	for _, k := range haItemKeys() {
		if _, ok := haAtlasItems[k]; !ok {
			return fmt.Errorf("hdr analysis atlas lacks %q (run go generate)", k)
		}
	}
	return nil
}
