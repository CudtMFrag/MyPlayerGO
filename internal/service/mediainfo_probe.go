package service

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mediainfo"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
)

// probeWithMediaInfo reads target with the bundled MediaInfo. ok is false
// when MediaInfo is missing or couldn't read it (the caller then probes
// with mpv).
func (a *AppAPI) probeWithMediaInfo(req mpv.PlayRequest, target, name string) (mpv.ProbeResult, bool) {
	exe := mediainfo.Locate(a.store.PortableRoot)
	if exe == "" || os.Getenv("MPG_NO_MEDIAINFO") != "" { // the env var tests the mpv fallback
		return mpv.ProbeResult{}, false
	}
	src := mediaInfoSource(target)
	if src == "" {
		return mpv.ProbeResult{}, false
	}
	t0 := time.Now()
	var f *mediainfo.File
	var err error
	// A transport stream's headers don't say enough (a TrueHD stream's
	// Atmos, Dolby Vision): only other network files may take the quick read.
	if strings.Contains(src, "://") && !transportStream.MatchString(unescaped(src)) {
		f, err = mediainfo.RunBudget(context.Background(), exe, src, 3*time.Second, 45*time.Second)
	} else {
		f, err = mediainfo.Run(context.Background(), exe, src, 45*time.Second)
	}
	if err != nil {
		log.Printf("mediainfo: %v (after %s); falling back to the mpv probe", err, time.Since(t0).Round(time.Millisecond))
		return mpv.ProbeResult{}, false
	}

	opts := mediainfo.Options{CompleteName: name, StreamLangs: discLangs(req.DiscStreams)}
	if len(req.DiscTitles) > 0 {
		dt := req.DiscTitles[0]
		for _, t := range req.DiscTitles {
			if t.Playlist == req.DiscPlaylist {
				dt = t
			}
		}
		opts.DiscPlaylist, opts.DiscDuration, opts.DiscClips = dt.Playlist, dt.Duration, dt.Clips
		opts.DiscClip = clipName(src)
	}
	if req.ChaptersFile != "" {
		opts.Chapters = readFFMetadataChapters(req.ChaptersFile)
	}

	// MediaInfo finds Dolby Vision in the stream's headers; a Blu-ray clip
	// read from the middle, or a profile 7 film's EL kind (FEL/MEL), needs
	// the RPUs themselves.
	if vs := f.Of("Video"); len(vs) > 0 && strings.EqualFold(vs[0].S("Format"), "HEVC") {
		dvProfile := mediainfo.FactsOf(f, mediainfo.Options{}).DoviProfile
		hasDV := dvProfile > 0
		if !hasDV || dvProfile == 7 {
			if info := mpv.SniffDovi(target); info.Profile > 0 {
				if !hasDV {
					opts.DoviProfile = info.Profile
				}
				if info.Profile == 7 && (dvProfile == 7 || !hasDV) {
					opts.DoviEL = info.EL
				}
			}
		}
	}

	report := mediainfo.Build(f, opts)
	res := legacyFromMediaInfo(f, opts)
	if len(req.DiscTitles) > 0 {
		res.Format = "BDMV"
	}
	res.Report = &report
	return res, true
}

// FileRates are the playing file's own bit rates in bits a second (0: the
// file doesn't say), not those of the moment.
type FileRates struct {
	Overall float64 `json:"overall"`
	Video   float64 `json:"video"`
	// VideoAbout: worked out from the others or the encoder's target.
	VideoAbout bool `json:"videoAbout"`
	// Audio is per audio track, in the file's order.
	Audio []float64 `json:"audio"`
}

var fileRates struct {
	mu    sync.Mutex
	path  string
	rates FileRates
}

// errRatesUnread: the bit rates weren't read (yet); asking again may.
var errRatesUnread = errors.New("bit rates not read")

// ratesWait is how long reading the bit rates waits for the playback to
// have enough buffered.
const ratesWait = 30 * time.Second

// PlayerFileRates reads the playing file's bit rates with MediaInfo, once
// per file. Playback comes first: only the headers are read (a full parse
// gives the same rates for 10 to 30 times the data), and from a network
// source only once the player has some seconds buffered.
func (a *AppAPI) PlayerFileRates() (FileRates, error) {
	req := a.mpv.CurrentRequest()
	exe := mediainfo.Locate(a.store.PortableRoot)
	src := mediaInfoSource(req.Path)
	if req.Live || req.Path == "" || src == "" || exe == "" {
		return FileRates{}, errRatesUnread
	}
	fileRates.mu.Lock()
	defer fileRates.mu.Unlock()
	if fileRates.path == req.Path {
		return fileRates.rates, nil
	}
	if strings.Contains(src, "://") {
		for until := time.Now().Add(ratesWait); !buffered(a.mpv.Snapshot()); time.Sleep(500 * time.Millisecond) {
			if a.mpv.CurrentRequest().Path != req.Path || time.Now().After(until) {
				return FileRates{}, errRatesUnread
			}
		}
	}
	f, err := mediainfo.Run(context.Background(), exe, src, 30*time.Second, "--ParseSpeed=0")
	if err != nil {
		log.Printf("mediainfo: bit rates: %v", err)
		return FileRates{}, errRatesUnread
	}
	fileRates.path, fileRates.rates = req.Path, ratesOf(f)
	return fileRates.rates, nil
}

// buffered says whether a small extra read won't be felt: the player has
// ten seconds ahead, or the rest of the file.
func buffered(s mpv.LiveSnapshot) bool {
	if !s.Running || s.Loading || s.Buffering || s.Seeking {
		return false
	}
	return s.CacheEnd-s.TimePos >= 10 || s.Duration > 0 && s.CacheEnd >= s.Duration-1
}

func ratesOf(f *mediainfo.File) FileRates {
	r := FileRates{Overall: f.General().N("OverallBitRate"), Audio: []float64{}}
	sum, all := 0.0, true
	for _, t := range f.Of("Audio") {
		b := t.N("BitRate")
		r.Audio = append(r.Audio, b)
		sum += b
		all = all && b > 0
	}
	vs := f.Of("Video")
	if len(vs) == 0 {
		return r
	}
	r.Video = vs[0].N("BitRate")
	if r.Video <= 0 {
		r.VideoAbout = true
		switch {
		case len(vs) == 1 && all && r.Overall > sum:
			r.Video = r.Overall - sum
		default:
			r.Video = vs[0].N("BitRate_Nominal")
		}
	}
	return r
}

// mediaInfoSource is what MediaInfo should open for an mpv target: an
// EDL's first clip, and a local file directly instead of through this
// run's gateway. Other URLs (the gateway's SMB/WebDAV streams, a media
// server's) go to MediaInfo's libcurl as they are.
func mediaInfoSource(target string) string {
	if first := mpv.EDLFirstTarget(target); first != "" {
		target = first
	} else if strings.HasPrefix(strings.ToLower(target), "edl://") {
		return ""
	}
	lower := strings.ToLower(target)
	if strings.HasPrefix(lower, "bd://") || strings.HasPrefix(lower, "dvd://") {
		return ""
	}
	if strings.HasPrefix(lower, "http://") {
		if u, err := url.Parse(target); err == nil {
			if ip := net.ParseIP(u.Hostname()); ip != nil && ip.IsLoopback() && u.Path == "/stream/m2ts" {
				if p := u.Query().Get("path"); p != "" {
					if _, err := os.Stat(p); err == nil {
						return p
					}
				}
			}
		}
	}
	return target
}

var clipRe = regexp.MustCompile(`(?i)(\d{5}\.m2ts)`)

var transportStream = regexp.MustCompile(`(?i)\.(m2ts|mts|m2t|ts|tp|trp)(\?|&|#|$)`)

func unescaped(s string) string {
	if u, err := url.QueryUnescape(s); err == nil {
		return u
	}
	return s
}

// clipName is the .m2ts a disc title was read through ("00075.m2ts").
func clipName(src string) string {
	s := unescaped(src)
	if m := clipRe.FindAllString(s, -1); len(m) > 0 {
		return m[len(m)-1]
	}
	return filepath.Base(s)
}

func discLangs(streams []mpv.DiscStreamMeta) map[int]string {
	if len(streams) == 0 {
		return nil
	}
	m := map[int]string{}
	for _, s := range streams {
		if s.Lang != "" {
			m[s.PID] = s.Lang
		}
	}
	return m
}

// readFFMetadataChapters reads the chapter starts of an ffmetadata file
// (what the app writes for a Blu-ray title's chapters).
func readFFMetadataChapters(path string) []mediainfo.Chapter {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []mediainfo.Chapter
	base := 1.0 / 1000
	in := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		switch {
		case line == "[CHAPTER]":
			in = true
			out = append(out, mediainfo.Chapter{})
		case !in:
		case strings.HasPrefix(line, "TIMEBASE="):
			if n, d, ok := strings.Cut(line[len("TIMEBASE="):], "/"); ok {
				nn, _ := strconv.ParseFloat(n, 64)
				dd, _ := strconv.ParseFloat(d, 64)
				if nn > 0 && dd > 0 {
					base = nn / dd
				}
			}
		case strings.HasPrefix(line, "START="):
			v, _ := strconv.ParseFloat(line[len("START="):], 64)
			out[len(out)-1].Start = v * base
		case strings.HasPrefix(line, "title="):
			out[len(out)-1].Title = line[len("title="):]
		}
	}
	return out
}

// legacyFromMediaInfo fills the probe's original fields (the scraped film
// page reads them) from MediaInfo, in the mpv probe's vocabulary.
func legacyFromMediaInfo(f *mediainfo.File, o mediainfo.Options) mpv.ProbeResult {
	g := f.General()
	res := mpv.ProbeResult{
		Format:      containerName(g.S("Format")),
		DurationSec: g.N("Duration"),
		SizeBytes:   int64(g.N("FileSize")),
		Metadata:    map[string]string{},
		Tracks:      []mpv.TrackInfo{},
	}
	if o.DiscDuration > 0 {
		res.DurationSec = o.DiscDuration
	}
	if br := g.N("OverallBitRate"); br > 0 {
		res.BitrateMbps = math.Round(br/1e4) / 100
	} else if res.SizeBytes > 0 && res.DurationSec > 0 {
		res.BitrateMbps = math.Round(float64(res.SizeBytes)*8/res.DurationSec/1e4) / 100
	}
	if s := g.S("Title"); s != "" {
		res.Metadata["title"] = s
	}
	if s := g.S("Encoded_Application"); s != "" {
		res.Metadata["encoder"] = s
	}
	if s := g.S("Encoded_Date"); s != "" {
		res.Metadata["creation_time"] = s
	}
	if s := g.S("Comment"); s != "" {
		res.Metadata["comment"] = s
	}
	fx := mediainfo.FactsOf(f, o)
	lang := func(t mediainfo.Track) string {
		if l := t.S("Language"); l != "" {
			return l
		}
		if id, err := strconv.Atoi(t.S("ID")); err == nil && o.StreamLangs != nil {
			return o.StreamLangs[id]
		}
		return ""
	}
	for i, t := range f.Of("Video") {
		ti := mpv.TrackInfo{
			ID: i + 1, Type: "video", Title: t.S("Title"), Lang: lang(t), Codec: videoCodecName(t.S("Format")),
			Profile: t.S("Format_Profile"), Default: t.S("Default") == "Yes", Forced: t.S("Forced") == "Yes",
			Width: int(t.N("Width")), Height: int(t.N("Height")), FPS: t.N("FrameRate"), Selected: i == 0,
		}
		if i == 0 {
			ti.DoviProfile = fx.DoviProfile
			v := &mpv.ProbeVideo{
				Codec: ti.Codec, Profile: ti.Profile, Width: ti.Width, Height: ti.Height, FPS: ti.FPS,
				PixelFormat: pixelFormat(t.S("ChromaSubsampling"), int(t.N("BitDepth"))),
				Primaries:   strings.ToUpper(t.S("colour_primaries")),
				Transfer:    strings.ToUpper(t.S("transfer_characteristics")),
				Matrix:      matrixName(t.S("matrix_coefficients")),
				Range:       strings.ToLower(t.S("colour_range")),
				HdrFormat:   fx.HDR,
				DoviProfile: fx.DoviProfile,
				DoviEL:      o.DoviEL,
				MaxCll:      t.N("MaxCLL"),
				MaxFall:     t.N("MaxFALL"),
			}
			if fx.DoviProfile != 7 {
				v.DoviEL = ""
			}
			if dar := t.N("DisplayAspectRatio"); dar > 0 {
				v.Aspect = fmt.Sprintf("%.2f:1", dar)
			}
			res.Video = v
		}
		res.Tracks = append(res.Tracks, ti)
	}
	for i, t := range f.Of("Audio") {
		_, feature := mediainfo.AudioShort(t.S("Format"), t.S("Format_Commercial_IfAny"), t.S("Format_Profile"), t.S("Format_AdditionalFeatures"))
		codec, profile := audioCodecName(t.S("Format"), t.S("Format_Commercial_IfAny"), t.S("Format_Profile"), feature)
		res.Tracks = append(res.Tracks, mpv.TrackInfo{
			ID: i + 1, Type: "audio", Title: t.S("Title"), Lang: lang(t), Codec: codec, Profile: profile,
			Default: t.S("Default") == "Yes", Forced: t.S("Forced") == "Yes", Selected: i == 0,
			Channels:     mediainfo.ChannelShort(t.N("Channels"), t.S("ChannelLayout")),
			ChannelCount: int(t.N("Channels")), SampleRate: int(t.N("SamplingRate")),
		})
	}
	for i, t := range f.Of("Text") {
		res.Tracks = append(res.Tracks, mpv.TrackInfo{
			ID: i + 1, Type: "sub", Title: t.S("Title"), Lang: lang(t), Codec: subCodecName(t.S("Format")),
			Default: t.S("Default") == "Yes", Forced: t.S("Forced") == "Yes",
			Image: t.S("Format") == "PGS" || t.S("Format") == "VobSub" || t.S("Format") == "DVB Subtitle",
		})
	}
	if len(o.Chapters) > 0 {
		res.Chapters = len(o.Chapters)
	} else {
		for _, m := range f.Of("Menu") {
			for k := range m.Extra {
				if strings.HasPrefix(k, "_") && len(k) == 13 {
					res.Chapters++
				}
			}
		}
	}
	return res
}

func containerName(format string) string {
	switch format {
	case "Matroska":
		return "matroska"
	case "WebM":
		return "webm"
	case "MPEG-4":
		return "mp4"
	case "QuickTime":
		return "mov"
	case "MPEG-TS":
		return "mpegts"
	case "BDAV":
		return "m2ts"
	case "MPEG-PS":
		return "mpeg"
	case "AVI":
		return "avi"
	case "Flash Video":
		return "flv"
	case "Windows Media":
		return "asf"
	}
	return strings.ToLower(format)
}

func videoCodecName(format string) string {
	switch format {
	case "HEVC":
		return "hevc"
	case "AVC":
		return "h264"
	case "AV1":
		return "av1"
	case "VP9":
		return "vp9"
	case "VP8":
		return "vp8"
	case "MPEG Video":
		return "mpeg2video"
	case "MPEG-4 Visual":
		return "mpeg4"
	case "VC-1":
		return "vc1"
	case "VVC":
		return "vvc"
	case "ProRes":
		return "prores"
	}
	return strings.ToLower(format)
}

func audioCodecName(format, commercial, profile, feature string) (string, string) {
	atmos := ""
	if feature == "Atmos" {
		atmos = " + Dolby Atmos"
	}
	switch {
	case strings.HasPrefix(format, "MLP FBA") || format == "MLP":
		return "truehd", "Dolby TrueHD" + atmos
	case format == "E-AC-3":
		return "eac3", "Dolby Digital Plus" + atmos
	case format == "AC-3":
		return "ac3", ""
	case strings.HasPrefix(format, "DTS"):
		if feature == "DTS:X" {
			return "dts", "DTS-HD MA + DTS:X"
		}
		if commercial != "" {
			return "dts", commercial
		}
		return "dts", profile
	case format == "AAC":
		return "aac", profile
	case format == "FLAC":
		return "flac", ""
	case format == "PCM":
		return "pcm", ""
	case format == "Opus":
		return "opus", ""
	case format == "Vorbis":
		return "vorbis", ""
	case format == "ALAC":
		return "alac", ""
	case format == "MPEG Audio":
		if strings.Contains(profile, "Layer 2") {
			return "mp2", ""
		}
		return "mp3", ""
	}
	return strings.ToLower(format), profile
}

func subCodecName(format string) string {
	switch format {
	case "PGS":
		return "hdmv_pgs_subtitle"
	case "UTF-8":
		return "subrip"
	case "ASS":
		return "ass"
	case "SSA":
		return "ssa"
	case "VobSub":
		return "dvd_subtitle"
	case "Timed Text":
		return "mov_text"
	case "WebVTT":
		return "webvtt"
	case "DVB Subtitle":
		return "dvb_subtitle"
	}
	return strings.ToLower(format)
}

func pixelFormat(chroma string, depth int) string {
	if chroma == "" {
		return ""
	}
	s := "yuv" + strings.ReplaceAll(chroma, ":", "") + "p"
	if depth > 8 {
		s += strconv.Itoa(depth)
	}
	return s
}

func matrixName(m string) string {
	switch m {
	case "BT.2020 non-constant":
		return "BT.2020-NCL"
	case "BT.2020 constant":
		return "BT.2020-CL"
	}
	return strings.ToUpper(m)
}

/* ---------- the mpv probe's report (MediaInfo missing or failed) ---------- */

// reportFromProbe builds the sheet's sections from what the mpv probe read.
func reportFromProbe(p mpv.ProbeResult, name string, req mpv.PlayRequest) *mediainfo.Report {
	r := &mediainfo.Report{Engine: "mpv"}
	var b mediainfo.Builder
	b.Add("CompleteName", name)
	b.Add("Format", p.Format)
	if len(req.DiscTitles) > 0 {
		b.Add("mpg.discTitle", req.DiscPlaylist+".mpls")
	}
	b.Add("FileSize", mediainfo.Size(float64(p.SizeBytes)))
	b.Add("Duration", mediainfo.Duration(p.DurationSec))
	b.Add("OverallBitRate", mediainfo.BitRate(p.BitrateMbps*1e6))
	b.Add("Title", p.Metadata["title"])
	b.Add("Encoded_Application", p.Metadata["encoder"])
	b.Add("Encoded_Date", p.Metadata["creation_time"])
	b.Add("Comment", p.Metadata["comment"])
	r.Sections = append(r.Sections, mediainfo.Section{Kind: "general", Title: mediainfo.SectionTitleName("General"), Rows: b.Rows()})

	count := map[string]int{}
	for _, t := range p.Tracks {
		if t.Type == "video" && t.Image {
			continue
		}
		count[t.Type]++
	}
	idx := map[string]int{}
	fx := mediainfo.Facts{Size: float64(p.SizeBytes), Duration: p.DurationSec}
	for _, t := range p.Tracks {
		if t.Type == "video" && t.Image {
			continue
		}
		idx[t.Type]++
		var b mediainfo.Builder
		lang := mediainfo.LangName(t.Lang)
		switch t.Type {
		case "video":
			b.Add("Format", strings.ToUpper(t.Codec))
			b.Add("Format_Info", t.CodecDesc)
			b.Add("Format_Profile", t.Profile)
			first := idx["video"] == 1 && p.Video != nil
			if first {
				v := p.Video
				if v.HdrFormat != "SDR" {
					b.Add("HDR_Format", v.HdrFormat)
				}
				b.Add("Width", mediainfo.Pixels(float64(v.Width)))
				b.Add("Height", mediainfo.Pixels(float64(v.Height)))
				b.Add("DisplayAspectRatio", v.Aspect)
				b.Add("FrameRate", mediainfo.FrameRate(v.FPS, 0, 0, 0))
				b.Add("BitDepth", bitDepthText(v.PixelFormat))
				b.Add("colour_range", v.Range)
				b.Add("colour_primaries", v.Primaries)
				b.Add("transfer_characteristics", v.Transfer)
				b.Add("matrix_coefficients", v.Matrix)
				if v.MaxCll > 0 {
					b.Add("MaxCLL", fmt.Sprintf("%d cd/m²", int(v.MaxCll)))
				}
				if v.MaxFall > 0 {
					b.Add("MaxFALL", fmt.Sprintf("%d cd/m²", int(v.MaxFall)))
				}
				fx.Width, fx.Height, fx.Codec, fx.HDR, fx.DoviProfile = v.Width, v.Height, strings.ToUpper(v.Codec), v.HdrFormat, v.DoviProfile
				if v.DoviProfile == 7 || v.DoviProfile == 8 && strings.Contains(strings.ToUpper(v.Transfer), "PQ") {
					fx.HDRCompat = "HDR10"
				}
			} else {
				b.Add("Width", mediainfo.Pixels(float64(t.Width)))
				b.Add("Height", mediainfo.Pixels(float64(t.Height)))
				b.Add("FrameRate", mediainfo.FrameRate(t.FPS, 0, 0, 0))
			}
			b.Add("Title", t.Title)
			b.Add("Language", lang)
			r.Sections = append(r.Sections, mediainfo.Section{Kind: "video", Title: mediainfo.SectionTitle("Video", idx["video"], count["video"]), Rows: b.Rows(), Summary: nonEmptyStrings(strings.ToUpper(t.Codec), resText(t.Width, t.Height))})
		case "audio":
			b.Add("Format", strings.ToUpper(t.Codec))
			b.Add("Format_Info", t.CodecDesc)
			b.Add("Format_Commercial_IfAny", t.Profile)
			b.Add("Channels", mediainfo.Channels(float64(t.ChannelCount)))
			b.Add("ChannelLayout", t.Channels)
			b.Add("SamplingRate", mediainfo.SampleRate(float64(t.SampleRate)))
			b.Add("Title", t.Title)
			b.Add("Language", lang)
			b.Add("Default", yesNo(t.Default))
			b.Add("Forced", yesNo(t.Forced))
			ch := mediainfo.ChannelShort(float64(t.ChannelCount), t.Channels)
			if idx["audio"] == 1 {
				short, feature := mediainfo.AudioShort(audioFormatHint(t.Codec), t.Profile, t.Profile, "")
				fx.Audio, fx.AudioFeature = strings.TrimSpace(short+" "+ch), feature
			}
			r.Sections = append(r.Sections, mediainfo.Section{Kind: "audio", Title: mediainfo.SectionTitle("Audio", idx["audio"], count["audio"]), Rows: b.Rows(), Summary: nonEmptyStrings(lang, strings.ToUpper(t.Codec), ch)})
		case "sub":
			b.Add("Format", strings.ToUpper(t.Codec))
			b.Add("Format_Info", t.CodecDesc)
			b.Add("Title", t.Title)
			b.Add("Language", lang)
			b.Add("Default", yesNo(t.Default))
			b.Add("Forced", yesNo(t.Forced))
			r.Sections = append(r.Sections, mediainfo.Section{Kind: "text", Title: mediainfo.SectionTitle("Text", idx["sub"], count["sub"]), Rows: b.Rows(), Summary: nonEmptyStrings(lang, strings.ToUpper(t.Codec), t.Title)})
		}
	}
	chapters := p.ChapterList
	if req.ChaptersFile != "" {
		if ch := readFFMetadataChapters(req.ChaptersFile); len(ch) > 0 {
			chapters = ch
		}
	}
	if len(chapters) > 0 {
		r.Sections = append(r.Sections, mediainfo.ChapterSection(chapters))
	}
	r.Chips = mediainfo.BuildChips(fx)
	return r
}

func audioFormatHint(codec string) string {
	switch codec {
	case "truehd":
		return "MLP FBA"
	case "eac3":
		return "E-AC-3"
	case "ac3":
		return "AC-3"
	case "dts":
		return "DTS"
	}
	return strings.ToUpper(codec)
}

func bitDepthText(pixfmt string) string {
	switch {
	case pixfmt == "":
		return ""
	case strings.Contains(pixfmt, "12"):
		return i18n.T("mi.unit.bits", "12")
	case strings.Contains(pixfmt, "10") || strings.Contains(pixfmt, "p010"):
		return i18n.T("mi.unit.bits", "10")
	default:
		return i18n.T("mi.unit.bits", "8")
	}
}

func resText(w, h int) string {
	if w <= 0 || h <= 0 {
		return ""
	}
	return fmt.Sprintf("%d×%d", w, h)
}

func yesNo(b bool) string {
	return mediainfo.Enum("Bool", map[bool]string{true: "Yes", false: "No"}[b])
}

func nonEmptyStrings(v ...string) []string {
	var out []string
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

/* ---------- 完整名称 ---------- */

// mediaDisplayPath is the location to show for a probed file: the share
// path the user browsed (\\host\share\dir\file for SMB), a URL without
// credentials, query or fragment (a media server's carries its token), or
// the local path. gatewayHost resolves this run's gateway URLs to a share.
func mediaDisplayPath(p string, gatewayHost func(serverID string) string) string {
	lower := strings.ToLower(p)
	switch {
	case strings.HasPrefix(lower, "smb://"):
		rest := p[len("smb://"):]
		if at := strings.LastIndex(strings.SplitN(rest, "/", 2)[0], "@"); at >= 0 {
			rest = rest[at+1:]
		}
		if u, err := url.PathUnescape(rest); err == nil {
			rest = u
		}
		return `\\` + strings.ReplaceAll(strings.TrimRight(rest, "/"), "/", `\`)
	case strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://"):
		u, err := url.Parse(p)
		if err != nil {
			if i := strings.IndexAny(p, "?#"); i >= 0 {
				p = p[:i]
			}
			return p
		}
		if ip := net.ParseIP(u.Hostname()); ip != nil && ip.IsLoopback() && strings.HasPrefix(u.Path, "/stream/") {
			q := u.Query()
			switch {
			case strings.HasPrefix(u.Path, "/stream/smb/"):
				id, _ := url.PathUnescape(strings.TrimPrefix(u.Path, "/stream/smb/"))
				host := ""
				if gatewayHost != nil {
					host = gatewayHost(id)
				}
				if sp := q.Get("path"); sp != "" && host != "" {
					return `\\` + host + `\` + strings.ReplaceAll(strings.Trim(sp, "/"), "/", `\`)
				}
			case strings.HasPrefix(u.Path, "/stream/rfs/"):
				id, _ := url.PathUnescape(strings.TrimPrefix(u.Path, "/stream/rfs/"))
				host := ""
				if gatewayHost != nil {
					host = gatewayHost(id)
				}
				if sp := q.Get("path"); sp != "" && host != "" {
					return host + ":" + sp
				}
			case strings.HasPrefix(u.Path, "/stream/webdav/"):
				if t := q.Get("target"); t != "" {
					return mediaDisplayPath(t, nil)
				}
			case u.Path == "/stream/m2ts":
				if lp := q.Get("path"); lp != "" {
					return lp
				}
			}
			return path0(u.Path)
		}
		u.User = nil
		u.RawQuery = ""
		u.Fragment = ""
		s := u.String()
		if d, err := url.PathUnescape(s); err == nil {
			s = d
		}
		return s
	}
	return p
}

func path0(p string) string {
	return p[strings.LastIndex(p, "/")+1:]
}
