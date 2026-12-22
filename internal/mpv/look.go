package mpv

import (
	"bytes"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/unicode"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// How the picture and subtitles look: the text subtitle style, the HDR
// tone mapping, and the parameters of MyPlayerGO's own shaders.

/* ---------- Text subtitles ---------- */

// subColor passes a #rrggbb colour through, or the fallback.
// textDim is how much text subtitles are darkened on an HDR output beyond
// what sub-hdr-peak does: mpv takes no peak under 10 nits, and the level
// goes down to 1% of SDR white (2 nits). 1 = not darkened.
func textDim(sub store.SubtitleStyleSettings, targetPeak float64) float64 {
	if !sub.SdrPeak || targetPeak <= 300 || sub.SdrPeakLevel <= 0 {
		return 1
	}
	want := 203 * float64(sub.SdrPeakLevel) / 100
	if want >= 10 {
		return 1
	}
	return want / 10
}

// dimColor scales a #RRGGBB colour's light (linear) by f.
func dimColor(hex string, f float64) string {
	if f >= 1 || len(hex) != 7 {
		return hex
	}
	v, err := strconv.ParseUint(hex[1:], 16, 32)
	if err != nil {
		return hex
	}
	ch := func(c uint64) uint64 {
		lin := math.Pow(float64(c)/255, 2.2) * f
		return uint64(math.Round(math.Pow(lin, 1/2.2) * 255))
	}
	return fmt.Sprintf("#%02X%02X%02X", ch(v>>16&0xFF), ch(v>>8&0xFF), ch(v&0xFF))
}

func subColor(v, fallback string) string {
	if len(v) == 7 && v[0] == '#' {
		if _, err := strconv.ParseUint(v[1:], 16, 32); err == nil {
			return v
		}
	}
	return fallback
}

// secondarySubPos places the second subtitle: at the top of the picture, or
// just above the main one.
func secondarySubPos(sub store.SubtitleStyleSettings) int {
	if sub.SecondaryPos == "bottom" {
		return max(0, sub.VerticalPos-10)
	}
	return 4
}

// mpvAssOverrideValue maps the scope to --sub-ass-override. "Keep original"
// still lets the global size scale ASS subtitles. Only "force" carries the
// user's font, size, colours and outline to an ASS track ("yes" doesn't),
// and libass leaves positioned and drawn lines (signs) as they are even
// then: applying the style to dialogue is all there is. "ass-dialogue" is
// what earlier versions saved for it.
func mpvAssOverrideValue(scope string) string {
	switch scope {
	case "ass-dialogue", "force-all":
		return "force"
	default:
		return "scale"
	}
}

// shadowColor is the drop shadow's colour: black at 60%, soft enough to
// read as depth rather than a second outline.
const shadowColor = "#99000000"

func fontSize(sub store.SubtitleStyleSettings) float64 {
	if sub.FontSize <= 0 {
		return 40
	}
	return float64(sub.FontSize)
}

// subFont is the text subtitles' font family; empty is mpv's own default.
func subFont(sub store.SubtitleStyleSettings) string {
	if f := strings.TrimSpace(sub.FontFamily); f != "" {
		return f
	}
	return "sans-serif"
}

// boxAlpha is the background box's opacity as an ASS/mpv alpha byte
// (00 opaque .. FF clear).
func boxAlpha(sub store.SubtitleStyleSettings) int {
	op := sub.BackgroundOpacity
	if op <= 0 {
		op = 60
	}
	op = min(100, op)
	return int(math.Round(255 * (1 - float64(op)/100)))
}

// boxPadding is the background box's margin around the text (libass draws
// a background box's padding from the outline width).
const boxPadding = 3.0

func globalScale(sub store.SubtitleStyleSettings) float64 {
	if sub.GlobalScale <= 0 {
		return 1
	}
	return float64(sub.GlobalScale) / 100
}

// textStyleOpts are mpv's sub-* options for the style: they draw plain-text
// subtitles (SRT, VTT, text tracks inside the film). The global size
// (sub-scale) reaches every subtitle, ASS and pictures included.
func textStyleOpts(sub store.SubtitleStyleSettings, targetPeak float64) [][2]string {
	outline, shadow := 0.0, 0.0
	if sub.Outline {
		outline = sub.OutlineWidth
	}
	if sub.Shadow {
		shadow = sub.ShadowOffset
	}
	yn := func(b bool) string {
		if b {
			return "yes"
		}
		return "no"
	}
	// The background box: one translucent box per line in the back colour
	// (the outline width becomes its padding, the shadow is dropped).
	border, back := "outline-and-shadow", shadowColor
	if sub.Background {
		border = "background-box"
		back = fmt.Sprintf("#%02X000000", 255-boxAlpha(sub))
		outline, shadow = boxPadding, 0
	}
	return [][2]string{
		{"sub-font", subFont(sub)},
		{"sub-font-size", fmt.Sprintf("%.1f", fontSize(sub))},
		{"sub-scale", fmt.Sprintf("%.2f", globalScale(sub))},
		{"sub-color", dimColor(subColor(sub.TextColor, "#FFFFFF"), textDim(sub, targetPeak))},
		{"sub-outline-color", subColor(sub.OutlineColor, "#000000")},
		{"sub-border-style", border},
		{"sub-outline-size", fmt.Sprintf("%.2f", outline)},
		{"sub-shadow-offset", fmt.Sprintf("%.2f", shadow)},
		{"sub-back-color", back},
		{"sub-bold", yn(sub.Bold)},
		{"sub-italic", yn(sub.Italic)},
		{"sub-spacing", fmt.Sprintf("%.1f", sub.LetterSpacing)},
		{"sub-pos", strconv.Itoa(sub.VerticalPos)},
		{"sub-ass-override", mpvAssOverrideValue(sub.AssOverrideScope)},
		{"secondary-sub-pos", strconv.Itoa(secondarySubPos(sub))},
		// On an HDR display mpv would draw subtitle white at the display's
		// peak: held at SDR white, or below it at the user's level. Picture
		// subtitles (PGS) work differently, see imageSubPeak.
		{"sub-hdr-peak", subPeak(sub, "auto")},
		{"image-subs-hdr-peak", imageSubPeak(sub, targetPeak)},
	}
}

// imageSubPeak is mpv's image-subs-hdr-peak for picture subtitles (PGS) on
// an output of targetPeak nits (0 unknown).
//
// A PGS bitmap is in the film's own PQ signal, and the option is only the
// peak it claims: libplacebo maps the overlay from [0, peak] onto the
// output with a perceptually linear (PQ) stretch, and only ever compresses.
// A peak at or below the output's (mpv's "sdr" included) changes nothing:
// the subtitle keeps its authored brightness, which on many discs is near
// 1000 nits. So the claimed peak is raised above the output's, chosen so
// that a 1000-nit white (mpv's own assumption for PGS) lands at the
// user's level of SDR white. It can't claim more than 10000 nits, which
// floors how far a bright HDR display can dim them (about SDR white).
func imageSubPeak(sub store.SubtitleStyleSettings, targetPeak float64) string {
	if !sub.SdrPeak || targetPeak <= 0 {
		return "1000"
	}
	level := sub.SdrPeakLevel
	if level <= 0 || level > 100 {
		level = 100
	}
	want := 203 * float64(level) / 100
	if want >= targetPeak {
		return "1000"
	}
	x := pqOf(1000) * pqOf(targetPeak) / pqOf(want)
	if x >= 1 {
		return "10000"
	}
	return strconv.Itoa(int(math.Round(math.Max(10, nitsOfPQ(x)))))
}

// pqOf is SMPTE ST 2084's signal for a luminance in nits; nitsOfPQ its inverse.
func pqOf(nits float64) float64 {
	const m1, m2, c1, c2, c3 = 0.1593017578125, 78.84375, 0.8359375, 18.8515625, 18.6875
	y := math.Pow(math.Max(0, nits)/10000, m1)
	return math.Pow((c1+c2*y)/(1+c3*y), m2)
}

func nitsOfPQ(e float64) float64 {
	const m1, m2, c1, c2, c3 = 0.1593017578125, 78.84375, 0.8359375, 18.8515625, 18.6875
	p := math.Pow(math.Max(0, e), 1/m2)
	return 10000 * math.Pow(math.Max(0, p-c1)/(c2-c3*p), 1/m1)
}

// subPeak is the subtitles' white in nits for mpv's sub-hdr-peak and
// image-subs-hdr-peak: off is mpv's own value (off), on SDR white (203
// nits) scaled by the level.
func subPeak(sub store.SubtitleStyleSettings, off string) string {
	if !sub.SdrPeak {
		return off
	}
	level := sub.SdrPeakLevel
	if level <= 0 || level > 100 {
		level = 100
	}
	return strconv.Itoa(max(10, int(math.Round(203*float64(level)/100))))
}

func subtitleArgs(sub store.SubtitleStyleSettings, _ string) []string {
	var out []string
	for _, kv := range textStyleOpts(sub, 0) {
		out = append(out, "--"+kv[0]+"="+kv[1])
	}
	return out
}

// assStyleOverride is what is forced onto an ASS track's own styles: only
// when the user chose to apply the style to ASS too (the stretch, which
// sub-ass-override doesn't carry). "Keep original" leaves ASS alone.
func assStyleOverride(sub store.SubtitleStyleSettings) string {
	if sub.AssOverrideScope == "text-only" || sub.AssOverrideScope == "" {
		return ""
	}
	var parts []string
	if sub.ScaleX > 0 && sub.ScaleX != 100 {
		parts = append(parts, fmt.Sprintf("ScaleX=%d", sub.ScaleX))
	}
	if sub.ScaleY > 0 && sub.ScaleY != 100 {
		parts = append(parts, fmt.Sprintf("ScaleY=%d", sub.ScaleY))
	}
	return strings.Join(parts, ",")
}

func isASSCodec(codec string) bool { return codec == "ass" || codec == "ssa" }

func isTextCodec(codec string) bool {
	switch codec {
	case "subrip", "srt", "webvtt", "text", "mov_text", "microdvd", "subviewer", "subviewer1", "realtext", "sami", "stl", "jacosub", "mpl2", "pjs", "vplayer":
		return true
	}
	return false
}

func stretched(sub store.SubtitleStyleSettings) bool {
	return (sub.ScaleX > 0 && sub.ScaleX != 100) || (sub.ScaleY > 0 && sub.ScaleY != 100)
}

// selectedSub is the selected subtitle track. Call with c.mu held.
func (c *Controller) selectedSub() (TrackInfo, bool) {
	for _, t := range c.snap.Tracks {
		if t.Type == "sub" && t.Selected {
			return t, true
		}
	}
	return TrackInfo{}, false
}

func (c *Controller) isConverted(file string) bool {
	if file == "" {
		return false
	}
	c.convMu.Lock()
	defer c.convMu.Unlock()
	_, ok := c.converted[file]
	return ok
}

// refreshSubtitle follows the selected subtitle track: the ASS overrides
// for its kind, whether it can be stretched, and, when the style stretches
// a plain-text file, its conversion to ASS.
func (c *Controller) refreshSubtitle() {
	c.mu.Lock()
	t, ok := c.selectedSub()
	style := c.subStyle
	want := ""
	if ok && isASSCodec(t.Codec) && !c.isConvertedLocked(t.ExternalFile) {
		want = assStyleOverride(style)
	}
	same := want == c.styleOverride
	c.styleOverride = want
	// A text track inside the film, stretched: mpv draws those with square
	// pixels and its own style (no stretch), so the line is drawn here.
	own := ok && !t.External && !t.Image && isTextCodec(t.Codec) && stretched(style) && !style.Background
	ownChanged := own != c.ownText
	c.ownText = own
	line := c.ownLine
	can := ok && (own || c.isConvertedLocked(t.ExternalFile) || (t.External && isTextCodec(t.Codec)) || (isASSCodec(t.Codec) && style.AssOverrideScope != "text-only" && style.AssOverrideScope != ""))
	if c.snap.SubStretchable != can {
		c.snap.SubStretchable = can
		c.dirty = true
	}
	c.mu.Unlock()
	if ownChanged {
		_ = c.send("set_property", "sub-visibility", !own)
		if own {
			if v, err := c.conn().call(time.Second, "get_property", "sub-text/ass"); err == nil {
				line = rawString(v)
			}
		}
	}
	if own || ownChanged {
		c.drawOwnText(line)
	}
	if !same {
		_ = c.send("set_property", "sub-ass-style-overrides", want)
	}
	// 仅对白: picture subtitles (PGS: signs, forced lines placed by the disc)
	// keep their place; the position moves dialogue (text and ASS, whose
	// positioned signs libass leaves alone).
	pos := style.VerticalPos
	if ok && t.Image && style.PosDialogueOnly {
		pos = 100
	}
	_ = c.send("set_property", "sub-pos", pos)
	if ok && t.External && isTextCodec(t.Codec) && stretched(style) {
		c.convertTextSub(t, style)
	}
}

// ownTextOverlay is the OSD overlay id the controller draws subtitles with.
const ownTextOverlay = 61

// drawOwnText draws a stretched embedded text track's current line as an
// OSD overlay with the whole style (font, colours, outline, shadow, the
// stretch as \fscx \fscy), where mpv would draw it: on a 720-line grid of
// the window, like mpv's own text subtitles. "" clears it.
func (c *Controller) drawOwnText(text string) {
	c.mu.Lock()
	on := c.ownText
	st := c.subStyle
	osd := c.osd
	c.ownLine = text
	c.mu.Unlock()
	if !on || strings.TrimSpace(text) == "" {
		_ = c.send(map[string]any{"name": "osd-overlay", "id": ownTextOverlay, "format": "none", "data": ""})
		return
	}
	resY, resX := 720.0, 1280.0
	if osd.W > 0 && osd.H > 0 {
		resX = math.Round(resY * osd.W / osd.H)
	}
	pos := float64(st.VerticalPos)
	if pos <= 0 {
		pos = 100
	}
	y := (resY - 34) * pos / 100
	bgr := func(hex, fallback string) string {
		h := subColor(hex, fallback)[1:]
		return strings.ToUpper(h[4:6] + h[2:4] + h[0:2])
	}
	outline, shadow := 0.0, 0.0
	if st.Outline {
		outline = st.OutlineWidth
	}
	if st.Shadow {
		shadow = st.ShadowOffset
	}
	b2i := func(b bool) int {
		if b {
			return 1
		}
		return 0
	}
	sx, sy := st.ScaleX, st.ScaleY
	if sx <= 0 {
		sx = 100
	}
	if sy <= 0 {
		sy = 100
	}
	font := strings.NewReplacer("\\", "", "}", "", "{", "").Replace(subFont(st))
	tags := fmt.Sprintf(`{\an2\pos(%.0f,%.0f)\fn%s\fs%.1f\b%d\i%d\bord%.2f\shad%.2f\1c&H%s&\3c&H%s&\4c&H000000&\4a&H66&\fscx%d\fscy%d\fsp%.1f}`,
		resX/2, y, font, fontSize(st)*globalScale(st), b2i(st.Bold), b2i(st.Italic), outline, shadow,
		bgr(st.TextColor, "#FFFFFF"), bgr(st.OutlineColor, "#000000"), sx, sy, st.LetterSpacing)
	_ = c.send(map[string]any{
		"name": "osd-overlay", "id": ownTextOverlay, "format": "ass-events",
		"data": tags + ownLineASS(text), "res_x": int(resX), "res_y": int(resY), "z": 0,
	})
}

// ownLineASS readies mpv's sub-text/ass (the line as ASS, its italics,
// bold and colours kept, which plain sub-text strips) for one ass-events
// overlay: a single event, so real line breaks become \N.
func ownLineASS(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	return strings.ReplaceAll(text, "\n", `\N`)
}

// isConvertedLocked is isConverted for callers holding c.mu (convMu is a
// separate lock, so this is safe).
func (c *Controller) isConvertedLocked(file string) bool { return c.isConverted(file) }

// ApplySubtitleStyle sends a new style: mpv's options for text tracks, the
// overrides for ASS, and fresh files for converted text subtitles.
func (c *Controller) ApplySubtitleStyle(style store.SubtitleStyleSettings) error {
	c.mu.Lock()
	c.subStyle = style
	tracks := append([]TrackInfo(nil), c.snap.Tracks...)
	peak := c.targetPeak
	c.mu.Unlock()
	for _, kv := range textStyleOpts(style, peak) {
		_ = c.send("set_property", kv[0], kv[1])
	}
	// Converted files carry the style inside: rewrite and reload them.
	for _, t := range tracks {
		if t.Type != "sub" || !c.isConverted(t.ExternalFile) {
			continue
		}
		c.convMu.Lock()
		src := c.converted[t.ExternalFile]
		c.convMu.Unlock()
		if err := writeConverted(src, t.ExternalFile, style); err == nil {
			_ = c.send("sub-reload", t.ID)
		}
	}
	c.mu.Lock()
	c.styleOverride = "\x00" // force a re-send
	c.mu.Unlock()
	c.refreshSubtitle()
	return c.send("set_property", "sub-delay", float64(style.DelayMs)/1000.0)
}

// convertTextSub swaps a plain-text subtitle file for an ASS rendering of
// it in the current style. mpv draws text subtitles with its own style
// and ignores any stretch; an ASS file keeps every field of it.
func (c *Controller) convertTextSub(t TrackInfo, style store.SubtitleStyleSettings) {
	if t.ExternalFile == "" || c.isConverted(t.ExternalFile) {
		return
	}
	// One conversion per file: the track list and a style change can both
	// ask at once.
	c.convMu.Lock()
	if c.convBusy == nil {
		c.convBusy = map[string]bool{}
	}
	busy := c.convBusy[t.ExternalFile]
	for _, src := range c.converted {
		if src == t.ExternalFile {
			busy = true
		}
	}
	if busy {
		c.convMu.Unlock()
		return
	}
	c.convBusy[t.ExternalFile] = true
	c.convMu.Unlock()
	defer func() {
		c.convMu.Lock()
		delete(c.convBusy, t.ExternalFile)
		c.convMu.Unlock()
	}()
	sum := sha1.Sum([]byte(t.ExternalFile))
	// The file keeps its own name (mpv lists external tracks by it).
	name := externalTitle("", t.ExternalFile, true) // a gateway address: the file's own name
	if name == "" {
		name = filepath.Base(strings.ReplaceAll(t.ExternalFile, "\\", "/"))
	}
	base := strings.TrimSuffix(name, filepath.Ext(name))
	if i := strings.IndexAny(base, "?#"); i >= 0 {
		base = base[:i]
	}
	dir := filepath.Join(os.TempDir(), "myplayergo-subs", hex.EncodeToString(sum[:6]))
	_ = os.MkdirAll(dir, 0o755)
	out := filepath.Join(dir, base+".ass")
	if err := writeConverted(t.ExternalFile, out, style); err != nil {
		return
	}
	c.convMu.Lock()
	c.converted[out] = t.ExternalFile
	c.convMu.Unlock()
	title := t.Title
	if title == "" || strings.HasSuffix(strings.ToLower(title), filepath.Ext(strings.ToLower(t.ExternalFile))) {
		title = base
	}
	if err := c.send("sub-add", out, "select", title); err != nil {
		return
	}
	_ = c.send("sub-remove", t.ID)
}

// writeConverted renders the subtitle file src as ASS into out.
func writeConverted(src, out string, style store.SubtitleStyleSettings) error {
	raw, err := readSubSource(src)
	if err != nil {
		return err
	}
	cues := parseTextSubs(decodeSubText(raw))
	if len(cues) == 0 {
		return fmt.Errorf("no cues")
	}
	return os.WriteFile(out, []byte(renderASS(cues, style)), 0o644)
}

func readSubSource(src string) ([]byte, error) {
	if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
		hc := &http.Client{Timeout: 15 * time.Second}
		resp, err := hc.Get(src)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
		}
		return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	}
	return os.ReadFile(src)
}

// decodeSubText reads UTF-8 (with or without BOM), UTF-16 with a BOM, or
// GB18030, the usual encoding of Chinese subtitle files that aren't UTF-8.
func decodeSubText(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}):
		return string(b[3:])
	case bytes.HasPrefix(b, []byte{0xFF, 0xFE}), bytes.HasPrefix(b, []byte{0xFE, 0xFF}):
		if s, err := unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(b); err == nil {
			return string(s)
		}
	case utf8.Valid(b):
		return string(b)
	}
	if s, err := simplifiedchinese.GB18030.NewDecoder().Bytes(b); err == nil {
		return string(s)
	}
	return string(b)
}

type textCue struct {
	start, end float64
	text       string
}

var (
	cueTime  = regexp.MustCompile(`(?:(\d+):)?(\d{1,2}):(\d{2})[,.](\d{1,3})\s*-->\s*(?:(\d+):)?(\d{1,2}):(\d{2})[,.](\d{1,3})`)
	htmlTag  = regexp.MustCompile(`(?i)<\s*(/?)\s*([a-z]+)([^>]*)>`)
	fontAttr = regexp.MustCompile(`(?i)color\s*=\s*["']?#?([0-9a-f]{6})`)
)

func cueSeconds(h, m, s, ms string) float64 {
	hh, _ := strconv.Atoi(h)
	mm, _ := strconv.Atoi(m)
	ss, _ := strconv.Atoi(s)
	for len(ms) < 3 {
		ms += "0"
	}
	mss, _ := strconv.Atoi(ms)
	return float64(hh*3600+mm*60+ss) + float64(mss)/1000
}

// parseTextSubs reads SRT and WebVTT cues (the timing line, then text up to
// a blank line).
func parseTextSubs(s string) []textCue {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	var out []textCue
	lines := strings.Split(s, "\n")
	for i := 0; i < len(lines); i++ {
		m := cueTime.FindStringSubmatch(lines[i])
		if m == nil {
			continue
		}
		c := textCue{start: cueSeconds(m[1], m[2], m[3], m[4]), end: cueSeconds(m[5], m[6], m[7], m[8])}
		var text []string
		for i+1 < len(lines) && strings.TrimSpace(lines[i+1]) != "" {
			i++
			text = append(text, strings.TrimSpace(lines[i]))
		}
		c.text = strings.Join(text, "\n")
		if c.text != "" && c.end > c.start {
			out = append(out, c)
		}
	}
	return out
}

// assText turns a cue's text into ASS: line breaks, and the HTML-ish tags
// of SRT/VTT (italic, bold, underline, font colour) as override tags.
func assText(s string) string {
	s = strings.ReplaceAll(s, "{", "(")
	s = strings.ReplaceAll(s, "}", ")")
	s = htmlTag.ReplaceAllStringFunc(s, func(tag string) string {
		m := htmlTag.FindStringSubmatch(tag)
		closing, name := m[1] == "/", strings.ToLower(m[2])
		v := "1"
		if closing {
			v = "0"
		}
		switch name {
		case "i", "b", "u", "s":
			return `{\` + name + v + `}`
		case "font":
			if closing {
				return `{\c}`
			}
			if c := fontAttr.FindStringSubmatch(m[3]); c != nil {
				return `{\c&H` + strings.ToUpper(c[1][4:6]+c[1][2:4]+c[1][0:2]) + `&}`
			}
		}
		return ""
	})
	s = strings.ReplaceAll(s, "&amp;", "&")
	s = strings.ReplaceAll(s, "&lt;", "<")
	s = strings.ReplaceAll(s, "&gt;", ">")
	s = strings.ReplaceAll(s, "&nbsp;", " ")
	return strings.ReplaceAll(s, "\n", `\N`)
}

func assColor(hex string, alpha int) string {
	h := subColor(hex, "#FFFFFF")[1:]
	return fmt.Sprintf("&H%02X%s%s%s", alpha, strings.ToUpper(h[4:6]), strings.ToUpper(h[2:4]), strings.ToUpper(h[0:2]))
}

func assTime(sec float64) string {
	cs := int(math.Round(sec * 100))
	return fmt.Sprintf("%d:%02d:%02d.%02d", cs/360000, cs/6000%60, cs/100%60, cs%100)
}

// renderASS writes the cues as an ASS script in the style, on mpv's 720-line
// grid for text subtitles, so the sizes match the unconverted ones.
func renderASS(cues []textCue, sub store.SubtitleStyleSettings) string {
	outline, shadow := 0.0, 0.0
	if sub.Outline {
		outline = sub.OutlineWidth
	}
	if sub.Shadow {
		shadow = sub.ShadowOffset
	}
	b2i := func(b bool) int {
		if b {
			return -1
		}
		return 0
	}
	scaleX, scaleY := sub.ScaleX, sub.ScaleY
	if scaleX <= 0 {
		scaleX = 100
	}
	if scaleY <= 0 {
		scaleY = 100
	}
	marginV := int(math.Round(float64(100-sub.VerticalPos) * 7.2))
	// BorderStyle 4 is libass' background box (one box per line in the back
	// colour, padded by the outline width), as mpv's background-box.
	borderStyle, back := 1, "&H66000000"
	if sub.Background {
		borderStyle, back = 4, fmt.Sprintf("&H%02X000000", boxAlpha(sub))
		outline, shadow = boxPadding, 0
	}
	font := strings.NewReplacer(",", " ", "\n", " ").Replace(subFont(sub))
	var b strings.Builder
	b.WriteString("[Script Info]\nScriptType: v4.00+\nPlayResX: 1280\nPlayResY: 720\nScaledBorderAndShadow: yes\nWrapStyle: 0\n\n")
	b.WriteString("[V4+ Styles]\nFormat: Name, Fontname, Fontsize, PrimaryColour, SecondaryColour, OutlineColour, BackColour, Bold, Italic, Underline, StrikeOut, ScaleX, ScaleY, Spacing, Angle, BorderStyle, Outline, Shadow, Alignment, MarginL, MarginR, MarginV, Encoding\n")
	fmt.Fprintf(&b, "Style: Default,%s,%.1f,%s,%s,%s,%s,%d,%d,0,0,%d,%d,%.1f,0,%d,%.2f,%.2f,2,40,40,%d,1\n\n",
		font, fontSize(sub), assColor(sub.TextColor, 0), assColor(sub.TextColor, 0), assColor(sub.OutlineColor, 0), back,
		b2i(sub.Bold), b2i(sub.Italic), scaleX, scaleY, sub.LetterSpacing, borderStyle, outline, shadow, max(0, marginV))
	b.WriteString("[Events]\nFormat: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n")
	for _, c := range cues {
		fmt.Fprintf(&b, "Dialogue: 0,%s,%s,Default,,0,0,0,,%s\n", assTime(c.start), assTime(c.end), assText(c.text))
	}
	return b.String()
}

/* ---------- HDR ---------- */

// toneCurve is mpv's curve for a look: BT.2390 (ITU's roll-off), with a
// later knee for 标准 (mid-tones exact for longer) or an earlier, gentler
// one plus local contrast recovery for 层次 (more gradation in highlights).
// 明亮 and 动态 take 标准's curve; their lift is the tone-adjust shader's.
func toneCurve(mode string) (curve string, knee, contrast float64) {
	if mode == "detail" {
		return "bt.2390", 1.6, 0.3
	}
	return "bt.2390", 1.0, 0
}

// presetCurve is the curve of h: its preset's own curve and contrast
// recovery while that preset is installed (presetOn), else its look's.
func presetCurve(h store.HdrToneMappingSettings, presetOn bool) (curve string, knee, contrast float64) {
	if presetOn && knownCurve(h.Algorithm) {
		return h.Algorithm, 1.0, max(0, min(1, h.ContrastRecovery))
	}
	return toneCurve(h.ToneMode)
}

// hdrArgs are mpv's start options for h. A preset's display peak is left
// to applyTone, which knows whether the display is HDR.
func hdrArgs(h store.HdrToneMappingSettings, presetOn bool) []string {
	curve, knee, contrast := presetCurve(h, presetOn)
	gamut := h.GamutMode
	if gamut == "" {
		gamut = "perceptual"
	}
	args := []string{
		"--tone-mapping=" + curve,
		fmt.Sprintf("--tone-mapping-knee-offset=%.2f", knee),
		fmt.Sprintf("--hdr-contrast-recovery=%.2f", contrast),
		"--gamut-mapping-mode=" + gamut,
	}
	if h.ComputePeak {
		args = append(args, "--hdr-compute-peak=yes")
	} else {
		args = append(args, "--hdr-compute-peak=no")
	}
	// The display's peak is left to mpv ("auto"): a fixed value above 203
	// nits makes it treat an SDR display as HDR and dims SDR films. A
	// preset's peak is never a plain setting, installed or not.
	if h.TargetPeak > 0 && h.Preset == "" {
		args = append(args, fmt.Sprintf("--target-peak=%d", h.TargetPeak))
	}
	return args
}

// srcPeakOf is the film's brightest light in nits: MaxCLL, else the
// mastering display's peak, else (HDR) mpv's signal peak.
func srcPeakOf(maxCll, maxLuma, sigPeak float64, transfer string) float64 {
	switch {
	case maxCll > 0:
		return maxCll
	case maxLuma > 0:
		return maxLuma
	case sigPeak > 1 && strings.Contains(strings.ToLower(transfer), "pq"):
		return sigPeak * 203
	}
	return 0
}

// ApplyHdrMap takes a new HDR look.
func (c *Controller) ApplyHdrMap(hdr store.HdrToneMappingSettings) error {
	c.mu.Lock()
	c.hdr = hdr
	c.splitCompare = hdr.SplitCompare
	c.toneSent = ""
	c.mu.Unlock()
	_ = c.send("set_property", "hdr-compute-peak", hdr.ComputePeak)
	gamut := hdr.GamutMode
	if gamut == "" {
		gamut = "perceptual"
	}
	_ = c.send("set_property", "gamut-mapping-mode", gamut)
	// A preset's peak is applyTone's (HDR displays only).
	if hdr.TargetPeak > 0 && hdr.Preset == "" {
		_ = c.send("set_property", "target-peak", hdr.TargetPeak)
	} else {
		_ = c.send("set_property", "target-peak", "auto")
	}
	c.applyTone()
	c.syncShaders()
	return nil
}

// Dynamic lift: fully on below an average PQ signal of 0.30 (about 10
// nits), off above 0.45 (about 40 nits), up to 1.7×.
const (
	liftBright = 1.35
	liftDynMax = 1.7
	liftDynLo  = 0.30
	liftDynHi  = 0.45
)

// applyTone sets the tone mapping for the look, the film and the display:
//   - 裁切点 "跟随显示器" on an HDR display: no roll-off at all (clip), the
//     film shown as mastered up to the panel's peak, as the display itself
//     would; on an SDR display there is no such peak to keep, so the
//     look's curve maps the film's whole range.
//   - a clip point (1000…10000 nits) below the film's peak: the film's
//     light above it is cut, and what is left is mapped onto the display
//     with the look's curve.
//   - 明亮 / 动态: the shader's lift on top (HDR films only).
//   - a mapping preset while installed: its own curve and
//     contrast recovery over the film's whole range, and on an HDR display
//     its display peak.
func (c *Controller) applyTone() {
	c.mu.Lock()
	h := c.hdr
	hdrFilm := strings.Contains(strings.ToLower(c.snap.Transfer), "pq") || strings.Contains(strings.ToLower(c.snap.Transfer), "hlg") || c.snap.DoviProfile > 0
	targetHDR := c.targetGamma == "pq" || c.targetGamma == "hlg"
	tpeak := c.targetPeak
	src := c.snap.SrcPeak
	prevClip := c.vfClip
	c.mu.Unlock()
	if tpeak <= 0 {
		tpeak = 203
	}
	presetOn := hdrPresetInstalled(c.dataDir(), h.Preset)
	curve, knee, contrast := presetCurve(h, presetOn)
	clip := 0
	if h.ClipPeak <= 0 {
		if targetHDR && !presetOn {
			curve = "clip"
		}
	} else if src <= 0 || float64(h.ClipPeak) < src {
		clip = h.ClipPeak
	}
	// The display's peak: a preset's on an HDR display, the setting's
	// (never a preset's elsewhere), else mpv's own.
	var peakOpt any = "auto"
	switch {
	case presetOn && targetHDR && h.TargetPeak > 0:
		peakOpt = h.TargetPeak
	case h.Preset == "" && h.TargetPeak > 0:
		peakOpt = h.TargetPeak
	}
	gain, dyn := 1.0, 0.0
	switch h.ToneMode {
	case "bright":
		gain = liftBright
	case "dynamic":
		dyn = 1
	}
	on := hdrFilm && (gain > 1 || dyn > 0)
	pq := 0.0
	if targetHDR {
		pq = 1
	}
	key := fmt.Sprintf("%s|%.2f|%.2f|%d|%v|%.2f|%v|%.0f|%v|%v", curve, knee, contrast, clip, on, gain, dyn, tpeak, presetOn, peakOpt)
	c.mu.Lock()
	if key == c.toneSent {
		c.mu.Unlock()
		return
	}
	c.toneSent = key
	c.vfClip = clip
	c.mu.Unlock()

	_ = c.send("set_property", "tone-mapping", curve)
	_ = c.send("set_property", "target-peak", peakOpt)
	_ = c.send("set_property", "tone-mapping-knee-offset", knee)
	_ = c.send("set_property", "hdr-contrast-recovery", contrast)
	if clip != prevClip {
		_ = c.send("vf", "remove", "@mpgclip")
		if clip > 0 {
			_ = c.send("vf", "add", fmt.Sprintf("@mpgclip:format=max-luma=%d:max_cll=%d", clip, clip))
		}
	}
	onv := 0.0
	if on {
		onv = 1
	}
	_ = c.setShaderOpts(map[string]string{
		"taOn":   fmt.Sprintf("%.0f", onv),
		"taGain": fmt.Sprintf("%.3f", gain),
		"taDyn":  fmt.Sprintf("%.0f", dyn),
		"taLift": fmt.Sprintf("%.3f", liftDynMax),
		"taLo":   fmt.Sprintf("%.3f", liftDynLo),
		"taHi":   fmt.Sprintf("%.3f", liftDynHi),
		"taPQ":   fmt.Sprintf("%.0f", pq),
		"taPeak": fmt.Sprintf("%.1f", tpeak),
	})
}

/* ---------- MyPlayerGO's shaders ---------- */

// syncShaders sets the shader list: the A/B split (not with an analysis
// view), the tone lift, HDR 分析 while any of its parts is on (and its
// extension is installed and fits this build), and the
// island blur. The tone lift and the island blur never leave it. The list
// is sent only when it changes: each change rebuilds mpv's pipeline (and
// restarts its HDR peak detection), so switching HDR 分析's parts, which
// are params of one shader, costs none.
func (c *Controller) syncShaders() {
	c.syncAnalysisParams()
	c.mu.Lock()
	mode := c.analysisMode
	analysis := mode != "off" && mode != "" || c.analysisOv.any()
	split := c.splitCompare
	sp := c.shaderPaths
	prev := c.shaderList
	c.dirty = true
	c.mu.Unlock()

	// The old "A/B 分屏对比" (a brightened left half) compared nothing
	// real and is gone; a setting saved on still does nothing.
	_ = split
	list := []string{}
	if sp.ToneAdjust != "" {
		list = append(list, sp.ToneAdjust)
	}
	// After the tone lift, so the views and overlays show the picture as
	// it is displayed and the lift doesn't brighten the overlays.
	if ha := c.analysisShader(); analysis && ha != "" {
		list = append(list, ha)
	}
	if sp.IslandBlur != "" {
		list = append(list, sp.IslandBlur)
	}
	// 画质增强's Anime4K chain goes first (it works on the source picture).
	list = append(c.EnhanceShaders(), list...)
	key := strings.Join(list, "|")
	if key == prev {
		return
	}
	if c.send("set_property", "glsl-shaders", list) == nil {
		c.mu.Lock()
		c.shaderList = key
		c.mu.Unlock()
	}
	c.mu.Lock()
	all := len(c.shOpts) > 0
	c.mu.Unlock()
	if all {
		_ = c.setShaderOpts(nil)
	}
}

/* ---------- HDR 分析 ---------- */

// AnalysisOverlays are HDR 分析's measuring overlays, each on its own;
// the picture views (false colour, gamut warning) are the analysis mode.
type AnalysisOverlays struct {
	// Markers mark the frame's brightest and darkest spots with their nits.
	Markers bool `json:"markers"`
	// Card shows the frame's average, brightest and darkest light.
	Card bool `json:"card"`
	// Cie is the CIE 1976 u′v′ chart of the frame with gamut coverage.
	Cie bool `json:"cie"`
	// Scope is the waveform (light in nits over the picture's width).
	Scope bool `json:"scope"`
	// Rate is how many times a second the overlays measure the picture
	// (采样频率); 0 is every frame.
	Rate float64 `json:"rate"`
}

func (o AnalysisOverlays) any() bool { return o.Markers || o.Card || o.Cie || o.Scope }

// analysisEvery is how many frames apart the overlays measure: the rate
// over the film's frame rate, every frame while paused (each redraw is
// then a seek, a step or a change of settings, and should show at once).
func analysisEvery(rate, fps float64, playing bool) int {
	if !playing || rate <= 0 || fps <= 0 {
		return 1
	}
	return max(1, int(math.Round(fps/rate)))
}

func flag(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

// syncAnalysisParams sends HDR 分析's switches and what it needs to know
// about the film (its transfer and primaries, to measure in nits) and the
// display (PQ or SDR, its peak, to draw in its light), when they change.
func (c *Controller) syncAnalysisParams() {
	c.mu.Lock()
	mode := c.analysisMode
	ov := c.analysisOv
	t := strings.ToLower(c.snap.Transfer)
	prim := strings.ToLower(c.snap.Primaries)
	dovi := c.snap.DoviProfile > 0
	outPQ := c.targetGamma == "pq" || c.targetGamma == "hlg"
	peak := c.targetPeak
	every := analysisEvery(ov.Rate, c.snap.FPS, c.snap.Playing && !c.snap.Loading)
	c.mu.Unlock()

	trc := "0" // SDR: BT.1886 (gamma 2.4) with a 100-nit white
	switch {
	case strings.Contains(t, "pq") || dovi:
		trc = "1"
	case strings.Contains(t, "hlg"):
		trc = "2"
	}
	pr := "0" // BT.709 / sRGB and the older SD primaries
	switch {
	case strings.Contains(prim, "2020") || dovi:
		pr = "1"
	case strings.Contains(prim, "p3"):
		pr = "2"
	}
	if peak <= 0 {
		peak = 203
	}
	kv := map[string]string{
		"haFC":      flag(mode == "false-color"),
		"haGW":      flag(mode == "gamut-warning"),
		"haStats":   flag(ov.any()),
		"haMark":    flag(ov.Markers),
		"haCard":    flag(ov.Card),
		"haCie":     flag(ov.Cie),
		"haScope":   flag(ov.Scope),
		"haTrc":     trc,
		"haPrim":    pr,
		"haOutPQ":   flag(outPQ),
		"haOutPeak": fmt.Sprintf("%.0f", peak),
		"haEvery":   fmt.Sprintf("%d", every),
	}
	keys := make([]string, 0, len(kv))
	for k := range kv {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		sb.WriteString(k + "=" + kv[k] + ",")
	}
	c.mu.Lock()
	same := sb.String() == c.haSent
	c.haSent = sb.String()
	c.mu.Unlock()
	if !same {
		_ = c.setShaderOpts(kv)
	}
}

// SetAnalysisOverlays switches HDR 分析's overlays; the shader comes and
// goes only when the first part goes on or the last goes off.
func (c *Controller) SetAnalysisOverlays(o AnalysisOverlays) error {
	c.mu.Lock()
	c.analysisOv = o
	c.mu.Unlock()
	c.syncShaders()
	if o.any() {
		c.watchAnalysisRate()
	}
	return nil
}

// analysisWatchers are the controllers whose overlays' sampling is being
// followed (one watcher each).
var analysisWatchers sync.Map

// watchAnalysisRate keeps the overlays' sampling (haEvery) in step with
// pause and the film's frame rate while any overlay is on: mpv tells the
// controller of both, but not this file, so it looks four times a second
// (syncAnalysisParams sends only what changed).
func (c *Controller) watchAnalysisRate() {
	if _, busy := analysisWatchers.LoadOrStore(c, true); busy {
		return
	}
	active := func() bool {
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.analysisOv.any() && c.cmdc != nil
	}
	go func() {
		t := time.NewTicker(250 * time.Millisecond)
		for range t.C {
			if !active() {
				break
			}
			c.syncAnalysisParams()
		}
		t.Stop()
		analysisWatchers.Delete(c)
		// Turned on again as this one was leaving.
		if active() {
			c.watchAnalysisRate()
		}
	}()
}

// setShaderOpts merges kv into the shaders' parameters and sends them all
// (glsl-shader-opts is one list shared by every shader).
func (c *Controller) setShaderOpts(kv map[string]string) error {
	c.mu.Lock()
	if c.shOpts == nil {
		c.shOpts = map[string]string{}
	}
	for k, v := range kv {
		c.shOpts[k] = v
	}
	keys := make([]string, 0, len(c.shOpts))
	for k := range c.shOpts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = k + "=" + c.shOpts[k]
	}
	c.mu.Unlock()
	return c.send("set_property", "glsl-shader-opts", strings.Join(parts, ","))
}

/* ---------- Statistics ---------- */

// statsProps are what the video statistics panel shows.
var statsProps = []string{
	"video-codec", "video-format", "video-params", "video-out-params", "video-target-params",
	"osd-dimensions", "container-fps", "estimated-vf-fps", "display-fps", "estimated-display-fps",
	"frame-drop-count", "decoder-frame-drop-count", "vo-delayed-frame-count", "mistimed-frame-count",
	"avsync", "hwdec-current", "video-bitrate", "audio-bitrate", "audio-codec-name", "audio-params",
	"current-ao", "audio-device", "demuxer-cache-duration", "demuxer-cache-state", "cache-speed",
	"file-format", "file-size", "video-sync", "current-vo", "tone-mapping", "hdr-compute-peak",
	"current-tracks/video/codec-desc", "current-tracks/audio/codec-desc", "time-pos", "duration",
	"speed", "pause", "paused-for-cache", "display-sync-active",
}

// Stats reads the statistics properties (missing ones are left out).
func (c *Controller) Stats() map[string]json.RawMessage {
	out := map[string]json.RawMessage{}
	cc := c.conn()
	if cc == nil {
		return out
	}
	for _, p := range statsProps {
		v, err := cc.call(400*time.Millisecond, "get_property", p)
		if err != nil || len(v) == 0 || string(v) == "null" {
			continue
		}
		if p == "demuxer-cache-state" {
			// Only the totals: the seekable ranges can be long.
			var cs struct {
				FwBytes  float64 `json:"fw-bytes"`
				TotalB   float64 `json:"total-bytes"`
				CacheEnd float64 `json:"cache-end"`
			}
			if json.Unmarshal(v, &cs) == nil {
				v, _ = json.Marshal(cs)
			}
		}
		out[p] = v
	}
	c.mu.Lock()
	dvProf, dvEL, dvOff := c.snap.DoviProfile, c.snap.DoviEL, c.doviELDisabled
	ioSpeed, speed := c.ioSpeed, c.snap.NetSpeed
	c.mu.Unlock()
	if ioSpeed {
		// A bd:// disc is read outside mpv's cache (see watchDiscRead).
		out["cache-speed"], _ = json.Marshal(speed)
	}
	if dvProf > 0 {
		out["mpg-dovi-profile"], _ = json.Marshal(dvProf)
		if dvEL != "" {
			out["mpg-dovi-el"], _ = json.Marshal(dvEL)
		}
		out["mpg-dovi-el-enabled"], _ = json.Marshal(!dvOff)
	}
	if in := c.interpNow(); in != "" {
		mode, _, _ := strings.Cut(in, ":")
		out["mpg-interp"], _ = json.Marshal(mode)
		if mode == "nvidia" {
			out["mpg-interp-runs"], _ = json.Marshal(c.nvidiaInterpRuns())
		}
	}
	return out
}
