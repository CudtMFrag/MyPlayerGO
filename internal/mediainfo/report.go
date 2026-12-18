package mediainfo

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
)

// Row is one label/value line of a section. Key names the field (a
// MediaInfo field name, or "mpg.*" for the app's own rows).
type Row struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Value string `json:"value"`
}

// Section is one block of the report: 通用, 视频 #1, 音频 #2, 文本, 菜单.
type Section struct {
	Kind    string   `json:"kind"` // general, video, audio, text, image, menu, other
	Title   string   `json:"title"`
	Summary []string `json:"summary,omitempty"` // a few short words for the collapsed header
	Rows    []Row    `json:"rows"`
}

// Chip is a badge of the sheet's header. Kind: res, hdr, codec, audio,
// feature, size, duration.
type Chip struct {
	Text string `json:"text"`
	Kind string `json:"kind"`
}

// Report is the 媒体信息 sheet's content.
type Report struct {
	Engine   string    `json:"engine"` // "MediaInfo 26.10", "mpv"
	Chips    []Chip    `json:"chips"`
	Sections []Section `json:"sections"`
}

// Chapter is a chapter mark.
type Chapter struct {
	Start float64 `json:"start"`
	Title string  `json:"title"`
}

// Options adds what the app knows beyond the file MediaInfo read.
type Options struct {
	CompleteName string
	// Dolby Vision read from the RPUs (when MediaInfo didn't see it, e.g.
	// a Blu-ray clip cut mid-stream), and a profile 7 film's EL kind.
	DoviProfile int
	DoviEL      string // "FEL", "MEL"
	// A Blu-ray title read through one of its clips.
	DiscPlaylist string
	DiscDuration float64
	DiscClip     string
	DiscClips    int
	// Languages of transport-stream PIDs (from the disc's playlist).
	StreamLangs map[int]string
	// Chapters replace the file's own (a disc title's, from its playlist).
	Chapters []Chapter
}

// Builder collects rows.
type Builder struct{ rows []Row }

// Add appends a row when value isn't empty.
func (b *Builder) Add(key, value string) {
	if strings.TrimSpace(value) == "" {
		return
	}
	b.rows = append(b.rows, Row{Key: key, Label: Label(key), Value: value})
}

// AddLabel appends a row with its own label.
func (b *Builder) AddLabel(key, label, value string) {
	if strings.TrimSpace(value) == "" {
		return
	}
	b.rows = append(b.rows, Row{Key: key, Label: label, Value: value})
}

// Rows returns what was added.
func (b *Builder) Rows() []Row { return b.rows }

// SectionTitle is "视频" or, with several streams of a kind, "视频 #2".
func SectionTitle(kind string, index, count int) string {
	t := SectionTitleName(kind)
	if count > 1 {
		return fmt.Sprintf("%s #%d", t, index)
	}
	return t
}

// Build turns a MediaInfo report into the sheet's sections.
func Build(f *File, o Options) Report {
	r := Report{Engine: "MediaInfo"}
	if f.Library != "" {
		r.Engine += " " + f.Library
	}
	g := f.General()
	fileSize := g.N("FileSize")

	// ---- 通用 ----
	var b Builder
	b.Add("ID", idText(g))
	b.Add("CompleteName", o.CompleteName)
	b.Add("Format", g.S("Format"))
	b.Add("Format_Info", g.S("Format_Info"))
	b.Add("Format_Commercial_IfAny", g.S("Format_Commercial_IfAny"))
	b.Add("Format_Version", versionText(g.S("Format_Version")))
	b.Add("Format_Profile", g.S("Format_Profile"))
	codec := g.S("CodecID")
	if c := g.S("CodecID_Compatible"); codec != "" && c != "" {
		codec += " (" + c + ")"
	}
	b.Add("CodecID", codec)
	if o.DiscPlaylist != "" {
		title := o.DiscPlaylist + ".mpls"
		if o.DiscClips > 1 {
			title += i18n.T("mi.unit.clips", o.DiscClips)
		}
		b.Add("mpg.discTitle", title)
		b.Add("mpg.discClip", o.DiscClip)
	}
	b.Add("FileSize", Size(fileSize))
	dur := g.N("Duration")
	if o.DiscDuration > 0 {
		dur = o.DiscDuration
	}
	b.Add("Duration", Duration(dur))
	b.Add("OverallBitRate_Mode", Enum("BitRate_Mode", g.S("OverallBitRate_Mode")))
	b.Add("OverallBitRate", BitRate(g.N("OverallBitRate")))
	b.Add("OverallBitRate_Maximum", BitRate(g.N("OverallBitRate_Maximum")))
	b.Add("FrameRate", FrameRate(g.N("FrameRate"), 0, 0, 0))
	b.Add("Title", g.S("Title"))
	if mv := g.S("Movie"); mv != g.S("Title") {
		b.Add("Movie", mv)
	}
	b.Add("Encoded_Date", g.S("Encoded_Date"))
	b.Add("Encoded_Application", g.S("Encoded_Application"))
	if lib := g.S("Encoded_Library"); lib != g.S("Encoded_Application") {
		b.Add("Encoded_Library", lib)
	}
	b.Add("Comment", g.S("Comment"))
	gen := Section{Kind: "general", Title: SectionTitleName("General"), Rows: b.Rows()}
	if fm := firstNonEmpty(g.S("Format_Commercial_IfAny"), g.S("Format")); fm != "" {
		gen.Summary = []string{fm}
	}
	r.Sections = append(r.Sections, gen)

	// ---- 视频 ----
	videos := f.Of("Video")
	if len(videos) > 0 {
		videos[0] = baseLayer(videos)
	}
	for i, t := range videos {
		r.Sections = append(r.Sections, videoSection(t, i+1, len(videos), fileSize, o, i == 0))
	}
	// ---- 音频 ----
	audios := f.Of("Audio")
	for i, t := range audios {
		r.Sections = append(r.Sections, audioSection(t, i+1, len(audios), fileSize, o))
	}
	// ---- 文本 ----
	texts := f.Of("Text")
	for i, t := range texts {
		r.Sections = append(r.Sections, textSection(t, i+1, len(texts), fileSize, o))
	}
	images := f.Of("Image")
	for i, t := range images {
		var b Builder
		b.Add("ID", idText(t))
		b.Add("Format", t.S("Format"))
		b.Add("Width", Pixels(t.N("Width")))
		b.Add("Height", Pixels(t.N("Height")))
		b.Add("Title", t.S("Title"))
		r.Sections = append(r.Sections, Section{Kind: "image", Title: SectionTitle("Image", i+1, len(images)), Rows: b.Rows()})
	}
	// ---- 菜单 (chapters) ----
	if len(o.Chapters) > 0 {
		r.Sections = append(r.Sections, ChapterSection(o.Chapters))
	} else {
		menus := f.Of("Menu")
		for i, t := range menus {
			if s, ok := menuSection(t, i+1, len(menus)); ok {
				r.Sections = append(r.Sections, s)
			}
		}
	}

	r.Chips = BuildChips(FactsOf(f, o))
	return r
}

func videoSection(t Track, idx, count int, fileSize float64, o Options, first bool) Section {
	var b Builder
	b.Add("ID", idText(t))
	b.Add("MenuID", firstNonEmpty(t.S("MenuID_String"), t.S("MenuID")))
	b.Add("Format", firstNonEmpty(t.S("Format_String"), t.S("Format")))
	b.Add("Format_Info", t.S("Format_Info"))
	if c := t.S("Format_Commercial_IfAny"); c != t.S("Format") {
		b.Add("Format_Commercial_IfAny", c)
	}
	b.Add("Format_Profile", profileText(t))
	b.Add("Format_Settings", videoSettings(t))
	hdr, dvProfile := hdrText(t)
	if first && dvProfile == 0 && o.DoviProfile > 0 && strings.EqualFold(t.S("Format"), "HEVC") {
		dv := fmt.Sprintf("Dolby Vision, Profile %d", o.DoviProfile)
		switch o.DoviProfile {
		case 7:
			dv += ", BL+EL+RPU"
		case 4:
			dv += ", BL+EL+RPU"
		default:
			dv += ", BL+RPU"
		}
		if hdr != "" {
			hdr = dv + " / " + hdr
		} else {
			hdr = dv
		}
		dvProfile = o.DoviProfile
	}
	b.Add("HDR_Format", hdr)
	b.Add("CodecID", t.S("CodecID"))
	b.Add("CodecID_Info", t.S("CodecID_Info"))
	b.Add("Duration", Duration(t.N("Duration")))
	b.Add("BitRate_Mode", Enum("BitRate_Mode", t.S("BitRate_Mode")))
	b.Add("BitRate", BitRate(t.N("BitRate")))
	b.Add("BitRate_Maximum", BitRate(t.N("BitRate_Maximum")))
	b.Add("Width", Pixels(t.N("Width")))
	b.Add("Height", Pixels(t.N("Height")))
	b.Add("DisplayAspectRatio", AspectRatio(t.N("DisplayAspectRatio")))
	b.Add("FrameRate_Mode", Enum("FrameRate_Mode", t.S("FrameRate_Mode")))
	b.Add("FrameRate", FrameRate(t.N("FrameRate"), t.N("FrameRate_Num"), t.N("FrameRate_Den"), 0))
	b.Add("ColorSpace", t.S("ColorSpace"))
	cs := t.S("ChromaSubsampling")
	if p := t.S("ChromaSubsampling_Position"); cs != "" && p != "" {
		cs += " (" + p + ")"
	}
	b.Add("ChromaSubsampling", cs)
	b.Add("BitDepth", bitsText(t.S("BitDepth")))
	b.Add("ScanType", Enum("ScanType", t.S("ScanType")))
	if br, w, h, fps := t.N("BitRate"), t.N("Width"), t.N("Height"), t.N("FrameRate"); br > 0 && w > 0 && h > 0 && fps > 0 {
		b.Add("BitsPixelFrame", strconv.FormatFloat(br/(w*h*fps), 'f', 3, 64))
	}
	b.Add("StreamSize", streamSize(t.N("StreamSize"), fileSize))
	b.Add("Title", t.S("Title"))
	b.Add("Encoded_Library", t.S("Encoded_Library"))
	b.Add("Encoded_Library_Settings", t.S("Encoded_Library_Settings"))
	b.Add("Language", langOf(t, o))
	b.Add("Default", Enum("Bool", t.S("Default")))
	b.Add("Forced", Enum("Bool", t.S("Forced")))
	b.Add("colour_range", t.S("colour_range"))
	b.Add("colour_primaries", t.S("colour_primaries"))
	b.Add("transfer_characteristics", t.S("transfer_characteristics"))
	b.Add("matrix_coefficients", t.S("matrix_coefficients"))
	b.Add("MasteringDisplay_ColorPrimaries", t.S("MasteringDisplay_ColorPrimaries"))
	b.Add("MasteringDisplay_Luminance", luminanceText(t.S("MasteringDisplay_Luminance")))
	b.Add("MaxCLL", nitsText(t.S("MaxCLL")))
	b.Add("MaxFALL", nitsText(t.S("MaxFALL")))
	if first && dvProfile == 7 {
		b.Add("mpg.dvEL", elText(o.DoviEL))
	}
	s := Section{Kind: "video", Title: SectionTitle("Video", idx, count), Rows: b.Rows()}
	if fm := t.S("Format"); fm != "" {
		s.Summary = append(s.Summary, fm)
	}
	if w, h := t.N("Width"), t.N("Height"); w > 0 && h > 0 {
		s.Summary = append(s.Summary, fmt.Sprintf("%d×%d", int(w), int(h)))
	}
	if fps := t.N("FrameRate"); fps > 0 {
		s.Summary = append(s.Summary, strconv.FormatFloat(fps, 'f', 3, 64)+" FPS")
	}
	if l := hdrLabel(t, dvProfile, firstIf(first, o.DoviEL)); l != "" && l != "SDR" {
		s.Summary = append(s.Summary, l)
	}
	return s
}

func audioSection(t Track, idx, count int, fileSize float64, o Options) Section {
	var b Builder
	b.Add("ID", idText(t))
	b.Add("MenuID", firstNonEmpty(t.S("MenuID_String"), t.S("MenuID")))
	b.Add("Format", firstNonEmpty(t.S("Format_String"), t.S("Format")))
	b.Add("Format_Info", t.S("Format_Info"))
	if c := t.S("Format_Commercial_IfAny"); c != t.S("Format") {
		b.Add("Format_Commercial_IfAny", c)
	}
	if fs := t.S("Format_Settings"); fs != "" && fs != t.S("Format_Settings_Endianness") {
		b.Add("Format_Settings", fs)
	}
	b.Add("Format_Version", versionText(t.S("Format_Version")))
	b.Add("Format_Profile", t.S("Format_Profile"))
	if af := t.S("Format_AdditionalFeatures"); af != "" && !strings.Contains(t.S("Format_String"), af) {
		b.Add("Format_AdditionalFeatures", af)
	}
	b.Add("MuxingMode", Enum("MuxingMode", t.S("MuxingMode")))
	b.Add("CodecID", t.S("CodecID"))
	b.Add("CodecID_Info", t.S("CodecID_Info"))
	b.Add("Duration", Duration(t.N("Duration")))
	b.Add("BitRate_Mode", Multi(t.S("BitRate_Mode"), func(s string) string { return Enum("BitRate_Mode", s) }))
	b.Add("BitRate", Multi(t.S("BitRate"), func(s string) string { return BitRate(num(s)) }))
	b.Add("BitRate_Maximum", Multi(t.S("BitRate_Maximum"), func(s string) string { return BitRate(num(s)) }))
	b.Add("Channels", Multi(t.S("Channels"), func(s string) string { return Channels(num(s)) }))
	b.Add("ChannelPositions", t.S("ChannelPositions"))
	b.Add("ChannelLayout", t.S("ChannelLayout"))
	b.Add("SamplingRate", Multi(t.S("SamplingRate"), func(s string) string { return SampleRate(num(s)) }))
	b.Add("FrameRate", FrameRate(t.N("FrameRate"), t.N("FrameRate_Num"), t.N("FrameRate_Den"), t.N("SamplesPerFrame")))
	b.Add("BitDepth", bitsText(t.S("BitDepth")))
	b.Add("Compression_Mode", Multi(t.S("Compression_Mode"), func(s string) string { return Enum("Compression_Mode", s) }))
	if d := t.S("Video_Delay"); d != "" && num(d) != 0 {
		b.Add("Video_Delay", Millis(num(d)))
	}
	b.Add("StreamSize", streamSize(t.N("StreamSize"), fileSize))
	b.Add("Title", t.S("Title"))
	lang := langOf(t, o)
	b.Add("Language", lang)
	b.Add("ServiceKind", Enum("ServiceKind", t.S("ServiceKind")))
	b.Add("Default", Enum("Bool", t.S("Default")))
	b.Add("Forced", Enum("Bool", t.S("Forced")))
	b.Add("NumberOfDynamicObjects", t.Extra["NumberOfDynamicObjects"])
	if n := num(t.Extra["BedChannelCount"]); n > 0 {
		b.Add("BedChannelCount", Channels(n))
	}
	b.Add("BedChannelConfiguration", t.Extra["BedChannelConfiguration"])
	if d := t.Extra["dialnorm"]; d != "" {
		b.Add("dialnorm", d+" dB")
	}
	s := Section{Kind: "audio", Title: SectionTitle("Audio", idx, count), Rows: b.Rows()}
	s.Summary = nonEmpty(lang, firstNonEmpty(t.S("Format_Commercial_IfAny"), t.S("Format")), ChannelShort(t.N("Channels"), t.S("ChannelLayout")))
	return s
}

func textSection(t Track, idx, count int, fileSize float64, o Options) Section {
	var b Builder
	b.Add("ID", idText(t))
	b.Add("MenuID", firstNonEmpty(t.S("MenuID_String"), t.S("MenuID")))
	b.Add("Format", t.S("Format"))
	b.Add("Format_Info", t.S("Format_Info"))
	b.Add("MuxingMode", Enum("MuxingMode", t.S("MuxingMode")))
	b.Add("CodecID", t.S("CodecID"))
	b.Add("CodecID_Info", t.S("CodecID_Info"))
	b.Add("Duration", Duration(t.N("Duration")))
	b.Add("BitRate_Mode", Enum("BitRate_Mode", t.S("BitRate_Mode")))
	b.Add("BitRate", BitRate(t.N("BitRate")))
	b.Add("FrameRate", FrameRate(t.N("FrameRate"), t.N("FrameRate_Num"), t.N("FrameRate_Den"), 0))
	if n := t.N("FrameCount"); n > 0 {
		b.Add("FrameCount", Group(int64(n)))
	}
	if n := t.N("ElementCount"); n > 0 {
		b.Add("ElementCount", Group(int64(n)))
	}
	b.Add("StreamSize", streamSize(t.N("StreamSize"), fileSize))
	b.Add("Title", t.S("Title"))
	lang := langOf(t, o)
	b.Add("Language", lang)
	b.Add("Default", Enum("Bool", t.S("Default")))
	b.Add("Forced", Enum("Bool", t.S("Forced")))
	if d := t.S("Video_Delay"); d != "" && num(d) != 0 {
		b.Add("Video_Delay", Millis(num(d)))
	}
	s := Section{Kind: "text", Title: SectionTitle("Text", idx, count), Rows: b.Rows()}
	s.Summary = nonEmpty(lang, t.S("Format"), t.S("Title"))
	return s
}

var chapterKey = regexp.MustCompile(`^_(\d\d)_(\d\d)_(\d\d)_(\d\d\d)$`)
var chapterLangPrefix = regexp.MustCompile(`^[a-z]{0,3}:`)

func menuSection(t Track, idx, count int) (Section, bool) {
	var chapters []Chapter
	for k, v := range t.Extra {
		m := chapterKey.FindStringSubmatch(k)
		if m == nil {
			continue
		}
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		s, _ := strconv.Atoi(m[3])
		ms, _ := strconv.Atoi(m[4])
		chapters = append(chapters, Chapter{Start: float64(h*3600+mi*60+s) + float64(ms)/1000, Title: chapterLangPrefix.ReplaceAllString(v, "")})
	}
	if len(chapters) > 0 {
		sec := ChapterSection(chapters)
		sec.Title = SectionTitle("Menu", idx, count)
		return sec, true
	}
	// A transport stream's program table: no chapters, just what it lists.
	var b Builder
	b.Add("ID", idText(t))
	b.Add("MenuID", firstNonEmpty(t.S("MenuID_String"), t.S("MenuID")))
	b.Add("Format", t.S("Format"))
	b.Add("Duration", Duration(t.N("Duration")))
	if len(b.Rows()) == 0 {
		return Section{}, false
	}
	return Section{Kind: "menu", Title: SectionTitle("Menu", idx, count), Rows: b.Rows()}, true
}

// ChapterSection lists chapters as "00:12:34.567  name" rows.
func ChapterSection(ch []Chapter) Section {
	sort.SliceStable(ch, func(i, j int) bool { return ch[i].Start < ch[j].Start })
	var b Builder
	for i, c := range ch {
		title := strings.TrimSpace(c.Title)
		if title == "" {
			title = i18n.T("mi.unit.chapterN", i+1)
		}
		b.AddLabel("mpg.chapter", Clock(c.Start), title)
	}
	return Section{Kind: "menu", Title: SectionTitleName("Menu"), Summary: []string{i18n.T("mi.unit.chapters", len(ch))}, Rows: b.Rows()}
}

/* ---------- values ---------- */

func idText(t Track) string {
	if s := t.S("ID_String"); s != "" {
		return s
	}
	id := t.S("ID")
	if id == "" {
		return ""
	}
	if n, err := strconv.Atoi(id); err == nil && (t.S("MenuID") != "" || t.Type == "General" && strings.Contains(t.S("Format"), "TS")) {
		return fmt.Sprintf("%d (0x%X)", n, n)
	}
	return id
}

func versionText(v string) string {
	if v == "" {
		return ""
	}
	if _, err := strconv.ParseFloat(v, 64); err == nil {
		return i18n.T("mi.unit.version", v)
	}
	if strings.HasPrefix(v, "Version ") {
		return i18n.T("mi.unit.version", strings.TrimPrefix(v, "Version "))
	}
	return v
}

// profileText is "Main 10@L5.1@High", "High@L4".
func profileText(t Track) string {
	p := t.S("Format_Profile")
	if p == "" {
		return ""
	}
	if strings.Contains(p, "@") {
		return p
	}
	if l := t.S("Format_Level"); l != "" {
		p += "@L" + l
	}
	if tier := t.S("Format_Tier"); tier != "" {
		p += "@" + tier
	}
	return p
}

func videoSettings(t Track) string {
	var parts []string
	if t.S("Format_Settings_CABAC") == "Yes" {
		parts = append(parts, "CABAC")
	}
	if n := t.S("Format_Settings_RefFrames"); n != "" {
		parts = append(parts, i18n.T("mi.unit.refFrames", n))
	}
	if gop := t.S("Format_Settings_GOP"); gop != "" {
		parts = append(parts, "GOP: "+gop)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, " / ")
}

// hdrText is MediaInfo's HDR line ("Dolby Vision, Version 1.0, Profile
// 7.6, dvhe.07.06, BL+EL+RPU, Blu-ray compatible / SMPTE ST 2086, HDR10
// compatible") and the Dolby Vision profile in it.
func hdrText(t Track) (string, int) {
	dv := doviProfileOf(t)
	if s := t.S("HDR_Format_String"); s != "" {
		return s, dv
	}
	formats := splitMulti(t.S("HDR_Format"))
	if t.S("HDR_Format") == "" {
		return "", 0
	}
	part := func(key string, i int) string {
		vals := splitMulti(t.S(key))
		if i < len(vals) {
			return strings.TrimSpace(vals[i])
		}
		return ""
	}
	var out []string
	for i, fm := range formats {
		out = append(out, hdrPart(strings.TrimSpace(fm), func(key string) string { return part(key, i) }, ""))
	}
	return strings.Join(out, " / "), dv
}

// hdrPart writes one HDR format of a stream from its sub-fields; settings,
// when set, replaces HDR_Format_Settings.
func hdrPart(s string, part func(key string) string, settings string) string {
	if v := part("HDR_Format_Version"); v != "" {
		s += ", Version " + v
	}
	prof, lvl := part("HDR_Format_Profile"), part("HDR_Format_Level")
	if strings.HasPrefix(s, "Dolby Vision") && prof != "" {
		if n := dvNumber(prof); n > 0 {
			lv := ""
			if lvl != "" {
				l, _ := strconv.Atoi(lvl)
				lv = fmt.Sprintf(".%d", l)
			}
			s += fmt.Sprintf(", Profile %d%s", n, lv)
		}
		s += ", " + prof
		if lvl != "" {
			s += "." + lvl
		}
	} else if prof != "" {
		s += ", " + prof
	}
	if settings == "" {
		settings = part("HDR_Format_Settings")
	}
	if settings != "" {
		s += ", " + settings
	}
	if v := part("HDR_Format_Compatibility"); v != "" {
		s += ", " + v + " compatible"
	}
	return s
}

// dvPart is the Dolby Vision part of a stream's HDR line, with settings
// in place of its own ("BL+EL+RPU" for the base layer of an EL's config),
// and its profile; 0 when the stream has no Dolby Vision.
func dvPart(t Track, settings string) (string, int) {
	p := doviProfileOf(t)
	if p == 0 {
		return "", 0
	}
	for i, fm := range splitMulti(t.S("HDR_Format")) {
		if strings.HasPrefix(fm, "Dolby Vision") {
			part := func(key string) string {
				vals := splitMulti(t.S(key))
				if i < len(vals) {
					return vals[i]
				}
				return ""
			}
			return hdrPart(fm, part, settings), p
		}
	}
	return "", 0
}

// withDVPart is t with a Dolby Vision part (of profile p) put before its
// own HDR line.
func withDVPart(t Track, dv string, p int) Track {
	nt := Track{Type: t.Type, F: make(map[string]string, len(t.F)+3), Extra: t.Extra}
	for k, v := range t.F {
		nt.F[k] = v
	}
	if base, _ := hdrText(t); base != "" {
		dv += " / " + base
	}
	nt.F["HDR_Format_String"] = dv
	nt.F["HDR_Format"] = strings.TrimSuffix("Dolby Vision / "+t.S("HDR_Format"), " / ")
	nt.F["HDR_Format_Profile"] = fmt.Sprintf("dvhe.%02d", p)
	return nt
}

// baseLayer is the first video stream, with the Dolby Vision configuration
// MediaInfo reports on a Blu-ray clip's enhancement-layer stream.
func baseLayer(videos []Track) Track {
	v := videos[0]
	if doviProfileOf(v) != 0 {
		return v
	}
	for _, el := range videos[1:] {
		if dv, p := dvPart(el, "BL+EL+RPU"); p > 0 {
			return withDVPart(v, dv, p)
		}
	}
	return v
}

func doviProfileOf(t Track) int {
	if !strings.Contains(t.S("HDR_Format"), "Dolby Vision") {
		return 0
	}
	for _, p := range splitMulti(t.S("HDR_Format_Profile")) {
		if n := dvNumber(p); n > 0 {
			return n
		}
	}
	return 0
}

// dvNumber reads "dvhe.07" -> 7.
func dvNumber(p string) int {
	p = strings.TrimSpace(p)
	if i := strings.LastIndexByte(p, '.'); i >= 0 && strings.HasPrefix(p, "dv") {
		n, _ := strconv.Atoi(p[i+1:])
		return n
	}
	return 0
}

// hdrLabel is the badge: "DV P7 FEL", "HDR10+", "HDR10", "HLG", "SDR".
func hdrLabel(t Track, dvProfile int, el string) string {
	hf := t.S("HDR_Format")
	tr := strings.ToUpper(t.S("transfer_characteristics"))
	switch {
	case dvProfile > 0:
		s := fmt.Sprintf("DV P%d", dvProfile)
		if dvProfile == 7 && el != "" {
			s += " " + el
		}
		return s
	case strings.Contains(hf, "SMPTE ST 2094 App 4") || strings.Contains(hf, "HDR10+"):
		return "HDR10+"
	case strings.Contains(hf, "SMPTE ST 2086") || strings.Contains(tr, "PQ"):
		return "HDR10"
	case strings.Contains(tr, "HLG"):
		return "HLG"
	case t.Type == "Video":
		return "SDR"
	}
	return ""
}

func bitsText(s string) string {
	return Multi(s, func(v string) string {
		if v == "" {
			return ""
		}
		return i18n.T("mi.unit.bits", v)
	})
}

var lumRe = regexp.MustCompile(`min:\s*([\d.]+)\s*cd/m2,\s*max:\s*([\d.]+)\s*cd/m2`)

func luminanceText(s string) string {
	if m := lumRe.FindStringSubmatch(s); m != nil {
		return i18n.T("mi.unit.luminance", m[1], m[2])
	}
	return strings.ReplaceAll(s, "cd/m2", "cd/m²")
}

func nitsText(s string) string {
	if s == "" {
		return ""
	}
	if strings.Contains(s, "cd/m2") {
		return strings.ReplaceAll(s, "cd/m2", "cd/m²")
	}
	return s + " cd/m²"
}

func elText(el string) string {
	switch el {
	case "FEL":
		return i18n.T("mi.dv.fel")
	case "MEL":
		return i18n.T("mi.dv.mel")
	}
	return ""
}

func streamSize(n, total float64) string {
	if n <= 0 {
		return ""
	}
	s := Size(n)
	if total > 0 {
		pct := n / total * 100
		if pct >= 0.5 {
			s += fmt.Sprintf(" (%d%%)", int(math.Round(pct)))
		} else {
			s += " (<1%)"
		}
	}
	return s
}

func langOf(t Track, o Options) string {
	if l := t.S("Language"); l != "" {
		return LangName(l)
	}
	if o.StreamLangs != nil {
		if id, err := strconv.Atoi(t.S("ID")); err == nil {
			if l := o.StreamLangs[id]; l != "" {
				return LangName(l)
			}
		}
	}
	return ""
}

/* ---------- chips ---------- */

// Facts are what the header badges say, from MediaInfo or from mpv.
type Facts struct {
	Width, Height int
	Codec         string  // "HEVC"
	HDR           string  // "DV P7 FEL", "HDR10+", "HDR10", "HLG", "SDR"
	HDRCompat     string  // a Dolby Vision film's other layer: "HDR10", "HDR10+"
	Audio         string  // "TrueHD 7.1"
	AudioFeature  string  // "Atmos", "DTS:X"
	Size          float64 // bytes
	Duration      float64 // seconds
	DoviProfile   int
}

// FactsOf reads the badges' facts from a MediaInfo report: the first video
// stream and the default (else first) audio stream.
func FactsOf(f *File, o Options) Facts {
	g := f.General()
	fx := Facts{Size: g.N("FileSize"), Duration: g.N("Duration")}
	if o.DiscDuration > 0 {
		fx.Duration = o.DiscDuration
	}
	if vs := f.Of("Video"); len(vs) > 0 {
		v := baseLayer(vs)
		fx.Width, fx.Height = int(v.N("Width")), int(v.N("Height"))
		fx.Codec = v.S("Format")
		dv := doviProfileOf(v)
		if dv == 0 && strings.EqualFold(v.S("Format"), "HEVC") {
			dv = o.DoviProfile
		}
		fx.DoviProfile = dv
		fx.HDR = hdrLabel(v, dv, o.DoviEL)
		if dv > 0 {
			hf := v.S("HDR_Format")
			switch {
			case strings.Contains(hf, "SMPTE ST 2094 App 4"):
				fx.HDRCompat = "HDR10+"
			case strings.Contains(hf, "SMPTE ST 2086") || strings.Contains(v.S("HDR_Format_Compatibility"), "HDR10"):
				fx.HDRCompat = "HDR10"
			case strings.Contains(v.S("HDR_Format_Compatibility"), "SDR"):
				fx.HDRCompat = "SDR"
			}
		}
	}
	as := f.Of("Audio")
	if len(as) > 0 {
		a := as[0]
		for _, t := range as {
			if t.S("Default") == "Yes" {
				a = t
				break
			}
		}
		fx.Audio, fx.AudioFeature = AudioShort(a.S("Format"), a.S("Format_Commercial_IfAny"), a.S("Format_Profile"), a.S("Format_AdditionalFeatures"))
		if ch := ChannelShort(a.N("Channels"), a.S("ChannelLayout")); ch != "" {
			fx.Audio = strings.TrimSpace(fx.Audio + " " + ch)
		}
	}
	return fx
}

// AudioShort is a badge's name for an audio format, plus "Atmos"/"DTS:X".
func AudioShort(format, commercial, profile, features string) (string, string) {
	feature := ""
	lc := strings.ToLower(commercial)
	switch {
	case strings.Contains(lc, "atmos") || strings.Contains(features, "JOC") || strings.Contains(features, "16-ch"):
		feature = "Atmos"
	case strings.Contains(commercial, "DTS:X") || strings.Contains(format, "XLL X"):
		feature = "DTS:X"
	case strings.Contains(commercial, "IMAX"):
		feature = "IMAX Enhanced"
	}
	name := format
	switch {
	case strings.HasPrefix(format, "MLP FBA"), strings.Contains(lc, "truehd"):
		name = "TrueHD"
	case format == "E-AC-3":
		name = "DD+"
	case format == "AC-3":
		name = "DD"
	case strings.HasPrefix(format, "DTS"):
		name = "DTS"
		switch {
		case strings.Contains(profile, "MA") || strings.Contains(format, "XLL"):
			name = "DTS-HD MA"
		case strings.Contains(profile, "HRA") || strings.Contains(profile, "HR"):
			name = "DTS-HD HRA"
		case strings.Contains(profile, "ES"):
			name = "DTS-ES"
		}
	case format == "MPEG Audio":
		name = "MP3"
		if strings.Contains(profile, "Layer 2") {
			name = "MP2"
		}
	}
	return name, feature
}

// BuildChips turns the facts into badges, in reading order.
func BuildChips(fx Facts) []Chip {
	var out []Chip
	if r := ResLabel(fx.Width, fx.Height); r != "" {
		out = append(out, Chip{r, "res"})
	}
	if fx.HDR != "" && fx.HDR != "SDR" {
		out = append(out, Chip{fx.HDR, "hdr"})
		if fx.HDRCompat != "" && fx.HDRCompat != "SDR" {
			out = append(out, Chip{fx.HDRCompat, "hdr"})
		}
	}
	if fx.Codec != "" {
		out = append(out, Chip{fx.Codec, "codec"})
	}
	if fx.Audio != "" {
		out = append(out, Chip{fx.Audio, "audio"})
	}
	if fx.AudioFeature != "" {
		out = append(out, Chip{fx.AudioFeature, "feature"})
	}
	if s := Size(fx.Size); s != "" {
		out = append(out, Chip{s, "size"})
	}
	if d := Duration(fx.Duration); d != "" {
		out = append(out, Chip{d, "duration"})
	}
	return out
}

// ResLabel is "8K", "4K", "1080P", "720P", "576P".
func ResLabel(w, h int) string {
	switch {
	case w <= 0 && h <= 0:
		return ""
	case w >= 7600 || h >= 4300:
		return "8K"
	case w >= 3800 || h >= 2100:
		return "4K"
	case w >= 2500 || h >= 1400:
		return "1440P"
	case w >= 1900 || h >= 1000:
		return "1080P"
	case w >= 1260 || h >= 700:
		return "720P"
	default:
		return fmt.Sprintf("%dP", h)
	}
}

/* ---------- helpers ---------- */

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func firstIf(ok bool, s string) string {
	if ok {
		return s
	}
	return ""
}

func nonEmpty(v ...string) []string {
	var out []string
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}
