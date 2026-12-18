package shaders

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const splitCompareGLSL = `//!HOOK OUTPUT
//!BIND HOOKED
//!DESC MyPlayerGO HDR A/B Split Compare

vec4 hook() {
    vec4 c = HOOKED_texOff(0);
    float splitX = 0.50;
    if (abs(HOOKED_pos.x - splitX) < HOOKED_pt.x * 0.8) {
        return vec4(1.0, 1.0, 1.0, 1.0);
    }
    if (HOOKED_pos.x < splitX) {
        vec3 raw = clamp(pow(max(c.rgb, vec3(0.0)), vec3(0.86)) * 1.12, 0.0, 1.0);
        return vec4(raw, c.a);
    }
    return c;
}
`

const mpvKeysLua = `-- MyPlayerGO minimal MPV bridge script
local mp = require 'mp'

mp.add_key_binding('h', 'myplayergo-toggle-hud', function()
    mp.set_property('user-data/myplayergo-hud-toggle', tostring(mp.get_time()))
end)

mp.add_key_binding('f', 'myplayergo-toggle-falsecolor', function()
    mp.set_property('user-data/myplayergo-fc-toggle', tostring(mp.get_time()))
end)
`

type Paths struct {
	// Analysis is the HDR 分析 shader (false colour, gamut warning and
	// the measuring overlays in one file, switched by its params).
	Analysis     string
	SplitCompare string
	IslandBlur   string
	ToneAdjust   string
	KeysScript   string
}

// toneAdjustGLSL lifts the picture after mpv's HDR tone mapping, in the
// display's own light: 明亮 lifts by a fixed gain, 动态 by a gain that
// grows as the scene darkens (its average brightness, measured each frame
// and smoothed over about a second, falls below taHi and is fully on
// below taLo, both in PQ signal). The lift f(x) = g·x / (1 + (g−1)·x), with
// x the light over the display's peak, raises shadows and mid-tones by up
// to g while the peak stays where it is: nothing clips. taPQ says the
// output is PQ (an HDR display), else gamma 2.2 relative to taPeak.
func toneAdjustGLSL() string {
	var b strings.Builder
	param := func(name, def string) {
		fmt.Fprintf(&b, "//!PARAM %s\n//!TYPE DYNAMIC float\n%s\n\n", name, def)
	}
	param("taOn", "0.0")
	param("taGain", "1.0")
	param("taDyn", "0.0")
	param("taLift", "1.7")
	param("taLo", "0.30")
	param("taHi", "0.45")
	param("taPQ", "1.0")
	param("taPeak", "1000.0")
	b.WriteString(`//!BUFFER MPGTA
//!VAR float ta_avg
//!STORAGE

//!HOOK OUTPUT
//!BIND HOOKED
//!BIND MPGTA
//!SAVE MPGTASTAT
//!WIDTH 1
//!HEIGHT 1
//!COMPUTE 1 1 16 16
//!WHEN taOn
//!DESC MyPlayerGO scene brightness

shared float ta_sum[256];

float ta_pq_enc(float nits) {
    float y = pow(clamp(nits / 10000.0, 0.0, 1.0), 0.1593017578125);
    return pow((0.8359375 + 18.8515625 * y) / (1.0 + 18.6875 * y), 78.84375);
}

float ta_signal(vec3 c) {
    if (taPQ > 0.5)
        return dot(c, vec3(0.2627, 0.6780, 0.0593));
    vec3 lin = pow(max(c, 0.0), vec3(2.2));
    return ta_pq_enc(dot(lin, vec3(0.2126, 0.7152, 0.0722)) * taPeak);
}

void hook() {
    uint id = gl_LocalInvocationIndex;
    float acc = 0.0;
    for (uint k = 0u; k < 4u; k++) {
        uint idx = id * 4u + k;
        vec2 uv = (vec2(float(idx % 32u), float(idx / 32u)) + 0.5) / 32.0;
        acc += ta_signal(textureLod(HOOKED_raw, uv, 0.0).rgb * HOOKED_mul);
    }
    ta_sum[id] = acc;
    barrier();
    for (uint s = 128u; s > 0u; s >>= 1u) {
        if (id < s)
            ta_sum[id] += ta_sum[id + s];
        barrier();
    }
    if (id == 0u) {
        float avg = ta_sum[0] / 1024.0;
        // About a second to follow a change: no flicker on flashes.
        ta_avg = (ta_avg <= 0.0 || ta_avg > 1.0) ? avg : mix(ta_avg, avg, 0.04);
        imageStore(out_image, ivec2(0, 0), vec4(ta_avg));
    }
}

//!HOOK OUTPUT
//!BIND HOOKED
//!BIND MPGTASTAT
//!WHEN taOn
//!DESC MyPlayerGO tone lift

vec3 ta_pq_dec(vec3 e) {
    vec3 p = pow(max(e, 0.0), vec3(1.0 / 78.84375));
    vec3 n = max(p - 0.8359375, 0.0) / max(18.8515625 - 18.6875 * p, 1e-6);
    return pow(n, vec3(1.0 / 0.1593017578125)) * 10000.0;
}

vec3 ta_pq_enc3(vec3 nits) {
    vec3 y = pow(clamp(nits / 10000.0, 0.0, 1.0), vec3(0.1593017578125));
    return pow((0.8359375 + 18.8515625 * y) / (1.0 + 18.6875 * y), vec3(78.84375));
}

vec4 hook() {
    vec4 col = HOOKED_texOff(0);
    float g = taGain;
    if (taDyn > 0.5) {
        float w = 1.0 - smoothstep(taLo, taHi, MPGTASTAT_tex(vec2(0.5)).x);
        g = 1.0 + (taLift - 1.0) * w;
    }
    if (g <= 1.001)
        return col;
    vec3 lin = taPQ > 0.5 ? ta_pq_dec(col.rgb) : pow(max(col.rgb, 0.0), vec3(2.2)) * taPeak;
    vec3 k = taPQ > 0.5 ? vec3(0.2627, 0.6780, 0.0593) : vec3(0.2126, 0.7152, 0.0722);
    float L = dot(lin, k);
    float x = L / taPeak;
    if (x <= 1e-6 || x >= 1.0)
        return col;
    float fx = g * x / (1.0 + (g - 1.0) * x);
    lin = min(lin * (fx / x), vec3(taPeak));
    col.rgb = taPQ > 0.5 ? ta_pq_enc3(lin) : pow(lin / taPeak, vec3(1.0 / 2.2));
    return col;
}
`)
	return b.String()
}

// IslandRects is how many rounded rectangles the island blur takes.
const IslandRects = 16

// IslandStride is how many numbers describe one rectangle: x, y, w, h,
// radius and strength.
const IslandStride = 6

// islandBlurGLSL blurs the picture under the full-screen player's islands
// (the floating button groups): the islands are drawn by another window,
// which no page blur can reach, so mpv blurs those spots itself. Each
// rectangle is ib<N>x/y/w/h (0..1 of the output) and ib<N>r (its corner
// radius, a fraction of the output's height); ibOn turns it on. All are
// DYNAMIC, so moving them costs no shader rebuild.
func islandBlurGLSL() string {
	var b strings.Builder
	param := func(name string, def string) {
		fmt.Fprintf(&b, "//!PARAM %s\n//!TYPE DYNAMIC float\n%s\n\n", name, def)
	}
	param("ibOn", "0.0")
	for i := 0; i < IslandRects; i++ {
		for _, k := range []string{"x", "y", "w", "h", "r", "a"} {
			param(fmt.Sprintf("ib%d%s", i, k), "0.0")
		}
	}
	// The soft region behind the title: a rectangle whose blur fades out
	// over ibTf (a fraction of the height) around it, with no edge.
	for _, k := range []string{"x", "y", "w", "h", "f"} {
		param("ibT"+k, "0.0")
	}
	// Rows from ibS0 to ibS1 (0..1, top down) hold no island: skipped.
	param("ibS0", "0.0")
	param("ibS1", "0.0")
	// WHEN: with nothing to blur the pass is skipped, not run as a
	// full-screen copy (0.34 ms a frame at 1800×1000 on an 880M).
	b.WriteString(`//!HOOK OUTPUT
//!BIND HOOKED
//!WHEN ibOn
//!DESC MyPlayerGO island blur

float ib_box(vec2 p, float x, float y, float w, float h, float r) {
    if (w <= 0.0) return 1e6;
    vec2 sz = HOOKED_size;
    vec2 c = vec2(x + w * 0.5, y + h * 0.5) * sz;
    float rad = min(r * sz.y, min(w * sz.x, h * sz.y) * 0.5);
    vec2 q = abs(p - c) - (vec2(w, h) * sz * 0.5 - vec2(rad));
    return length(max(q, 0.0)) + min(max(q.x, q.y), 0.0) - rad;
}

vec4 hook() {
    vec4 col = HOOKED_texOff(0);
    if (ibOn <= 0.001) return col;
    if (HOOKED_pos.y > ibS0 && HOOKED_pos.y < ibS1) return col;
    vec2 p = HOOKED_pos * HOOKED_size;
    // Each rectangle's coverage, times its own strength (a card fading in
    // or out takes its blur with it).
    float cov = 0.0;
`)
	for i := 0; i < IslandRects; i++ {
		fmt.Fprintf(&b, "    cov = max(cov, clamp(0.5 - ib_box(p, ib%[1]dx, ib%[1]dy, ib%[1]dw, ib%[1]dh, ib%[1]dr), 0.0, 1.0) * ib%[1]da);\n", i)
	}
	b.WriteString(`    // The title's soft region: full inside, easing to nothing at ibTf.
    float soft = 0.0;
    if (ibTw > 0.0) {
        float dt = ib_box(p, ibTx, ibTy, ibTw, ibTh, 0.0);
        float fe = max(1.0, ibTf * HOOKED_size.y);
        soft = 1.0 - smoothstep(0.0, fe, dt);
    }
    float a = max(cov, soft) * ibOn;
    if (a <= 0.001) return col;
    // A Gaussian blur, its reach scaled to the output (about 10 px at 1080p).
    float s = 2.6 * max(1.0, HOOKED_size.y / 1080.0);
    vec3 acc = vec3(0.0);
    float wsum = 0.0;
    for (int i = -5; i <= 5; i++) {
        for (int j = -5; j <= 5; j++) {
            vec2 o = vec2(float(i), float(j));
            float wt = exp(-dot(o, o) / 14.0);
            acc += HOOKED_tex(HOOKED_pos + o * s * HOOKED_pt).rgb * wt;
            wsum += wt;
        }
    }
    vec3 blur = acc / wsum;
    // A light smoky tint keeps white buttons readable over bright frames.
    blur = mix(blur, vec3(0.05, 0.055, 0.065), 0.28);
    return vec4(mix(col.rgb, blur, a), col.a);
}
`)
	return b.String()
}

func EnsureRuntimeAssets(portableRoot string) (Paths, error) {
	shaderDir := filepath.Join(portableRoot, "runtime", "shaders")
	scriptDir := filepath.Join(portableRoot, "runtime", "scripts")
	if err := os.MkdirAll(shaderDir, 0o755); err != nil {
		return Paths{}, err
	}
	if err := os.MkdirAll(scriptDir, 0o755); err != nil {
		return Paths{}, err
	}

	p := Paths{
		Analysis:     filepath.Join(shaderDir, "hdr-analysis.glsl"),
		SplitCompare: filepath.Join(shaderDir, "hdr-split-compare.glsl"),
		IslandBlur:   filepath.Join(shaderDir, "island-blur.glsl"),
		ToneAdjust:   filepath.Join(shaderDir, "tone-adjust.glsl"),
		KeysScript:   filepath.Join(scriptDir, "myplayergo-keys.lua"),
	}

	_ = os.WriteFile(p.Analysis, []byte(hdrAnalysisGLSL()), 0o644)
	// The analysis views used to be separate files.
	_ = os.Remove(filepath.Join(shaderDir, "hdr-false-color.glsl"))
	_ = os.Remove(filepath.Join(shaderDir, "hdr-gamut-warning.glsl"))
	_ = os.WriteFile(p.SplitCompare, []byte(splitCompareGLSL), 0o644)
	_ = os.WriteFile(p.IslandBlur, []byte(islandBlurGLSL()), 0o644)
	_ = os.WriteFile(p.ToneAdjust, []byte(toneAdjustGLSL()), 0o644)
	_ = os.WriteFile(p.KeysScript, []byte(mpvKeysLua), 0o644)
	return p, nil
}
