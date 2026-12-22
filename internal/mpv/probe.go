package mpv

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strings"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mediainfo"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/streamua"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/sysproc"
)

// ProbeVideo describes a file's main video stream.
type ProbeVideo struct {
	Codec       string  `json:"codec"`
	Profile     string  `json:"profile"`
	Width       int     `json:"width"`
	Height      int     `json:"height"`
	FPS         float64 `json:"fps"`
	PixelFormat string  `json:"pixelFormat"`
	Primaries   string  `json:"primaries"`
	Transfer    string  `json:"transfer"`
	Matrix      string  `json:"matrix"`
	Range       string  `json:"range"`
	HdrFormat   string  `json:"hdrFormat"`
	DoviProfile int     `json:"doviProfile"`
	DoviEL      string  `json:"doviEl,omitempty"`
	MaxCll      float64 `json:"maxCll"`
	MaxFall     float64 `json:"maxFall"`
	Aspect      string  `json:"aspect"`
}

// ProbeResult is the media information of a file, read by a hidden mpv.
type ProbeResult struct {
	Format      string            `json:"format"`
	DurationSec float64           `json:"durationSec"`
	SizeBytes   int64             `json:"sizeBytes"`
	BitrateMbps float64           `json:"bitrateMbps"`
	Video       *ProbeVideo       `json:"video,omitempty"`
	Tracks      []TrackInfo       `json:"tracks"`
	Chapters    int               `json:"chapters"`
	Metadata    map[string]string `json:"metadata"`
	// ChapterList is the chapter marks (mpv probe only; MediaInfo's go
	// into Report).
	ChapterList []mediainfo.Chapter `json:"chapterList,omitempty"`
	// Report is the 媒体信息 sheet: MediaInfo's sections when the bundled
	// MediaInfo read the file, else sections built from this probe.
	Report *mediainfo.Report `json:"report,omitempty"`
}

// SniffDovi reads the Dolby Vision RPUs at the start of what mpv would play
// for path (a local file, an EDL's first clip, a stream of this machine's
// gateway); remote servers and ISOs are left alone (zero result).
func SniffDovi(path string) DoviInfo {
	info, err := sniffDoviSource(path)
	if err != nil {
		return DoviInfo{}
	}
	return info
}

// EDLFirstTarget is the first clip of an edl:// path, or "" for other paths.
func EDLFirstTarget(path string) string {
	return parseEDLFirstTarget(path)
}

// Probe opens path in a hidden, paused mpv (no audio, no window), reads
// what it knows once the first frame is decoded, and quits. Over the
// network it reads little more than the headers and one frame.
func (c *Controller) Probe(path string) (ProbeResult, error) {
	return c.probe(path, nil)
}

// ProbeDisc probes a Blu-ray target and fills missing MPEG-TS track languages
// from the MPLS stream table.
func (c *Controller) ProbeDisc(path string, streams []DiscStreamMeta) (ProbeResult, error) {
	return c.probe(path, streams)
}

func (c *Controller) probe(path string, discStreams []DiscStreamMeta) (ProbeResult, error) {
	var out ProbeResult
	if c.mpvExe == "" {
		return out, errors.New(i18n.T("mpv.err.probeNotFound"))
	}
	pipe, cleanup := ipcAddress("probe", time.Now().UnixNano())
	defer cleanup()
	args := []string{
		"--no-config", "--idle=no", "--pause", "--keep-open=always",
		"--vo=null", "--ao=null", "--sid=no", "--hwdec=no",
		"--cache=no", "--demuxer-max-bytes=8MiB", "--msg-level=all=no",
		"--input-ipc-server=" + pipe}
	if ua := streamua.For(path); ua != "" {
		args = append(args, "--user-agent="+ua)
	}
	cmd := exec.Command(c.mpvExe, append(args, "--", path)...)
	sysproc.Background(cmd, true, sysproc.BelowNormalPriority)
	if err := cmd.Start(); err != nil {
		return out, err
	}
	defer func() {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	}()
	exited := make(chan struct{})
	go func() {
		_, _ = cmd.Process.Wait()
		close(exited)
	}()
	f, err := dialIPC(pipe, 8*time.Second)
	if err != nil {
		return out, errors.New(i18n.T("mpv.err.probeRead"))
	}
	conn := newCmdConn(f)
	defer conn.close()

	get := func(name string) json.RawMessage {
		v, err := conn.call(2*time.Second, "get_property", name)
		if err != nil {
			return nil
		}
		return v
	}
	// Wait for the file to open (duration or track list), then for the
	// first frame's parameters.
	deadline := time.Now().Add(15 * time.Second)
	for {
		select {
		case <-exited:
			return out, errors.New(i18n.T("mpv.err.probeUnrec"))
		default:
		}
		if raw := get("track-list"); len(raw) > 2 && string(raw) != "[]" {
			break
		}
		if time.Now().After(deadline) {
			return out, errors.New(i18n.T("mpv.err.probeTimeout"))
		}
		time.Sleep(80 * time.Millisecond)
	}
	vpDeadline := time.Now().Add(6 * time.Second)
	var vp json.RawMessage
	for time.Now().Before(vpDeadline) {
		if vp = get("video-params"); len(vp) > 4 {
			break
		}
		time.Sleep(80 * time.Millisecond)
	}

	out.Format = rawString(get("file-format"))
	out.DurationSec = rawFloat(get("duration"))
	var size int64
	_ = json.Unmarshal(get("file-size"), &size)
	out.SizeBytes = size
	if size > 0 && out.DurationSec > 0 {
		out.BitrateMbps = math.Round(float64(size)*8/out.DurationSec/1e4) / 100
	}
	var chapters []struct {
		Title string  `json:"title"`
		Time  float64 `json:"time"`
	}
	_ = json.Unmarshal(get("chapter-list"), &chapters)
	out.Chapters = len(chapters)
	for _, ch := range chapters {
		out.ChapterList = append(out.ChapterList, mediainfo.Chapter{Start: ch.Time, Title: ch.Title})
	}
	meta := map[string]string{}
	_ = json.Unmarshal(get("metadata"), &meta)
	out.Metadata = map[string]string{}
	for k, v := range meta {
		switch strings.ToLower(k) {
		case "title", "encoder", "creation_time", "comment", "description":
			out.Metadata[strings.ToLower(k)] = v
		}
	}

	streamMap := indexDiscStreams(discStreams)
	var list []mpvTrack
	_ = json.Unmarshal(get("track-list"), &list)
	out.Tracks = make([]TrackInfo, 0, len(list))
	var video *mpvTrack
	for i, t := range list {
		lang := t.Lang
		if lang == "" && streamMap != nil {
			if m, ok := streamMap[t.SrcID]; ok && m.Lang != "" {
				lang = m.Lang
			}
		}
		out.Tracks = append(out.Tracks, TrackInfo{
			ID: t.ID, Type: t.Type, Title: t.Title, Lang: lang, Codec: t.Codec,
			CodecDesc: t.CodecDesc, Profile: t.CodecProfile, Selected: t.Selected,
			External: t.External, Default: t.Default, Forced: t.Forced, Image: t.Image,
			Channels: t.DemuxChannels, ChannelCount: t.ChannelCount, SampleRate: t.SampleRate,
			Width: t.W, Height: t.H, FPS: t.FPS, DoviProfile: t.DoviProfile,
		})
		if t.Type == "video" && !t.Image && (video == nil || t.Selected) {
			video = &list[i]
		}
	}
	if video != nil {
		v := &ProbeVideo{Codec: video.Codec, Profile: video.CodecProfile, Width: video.W, Height: video.H, FPS: video.FPS, DoviProfile: video.DoviProfile}
		var p struct {
			W           int     `json:"w"`
			H           int     `json:"h"`
			PixelFormat string  `json:"pixelformat"`
			HwPixFmt    string  `json:"hw-pixelformat"`
			Primaries   string  `json:"primaries"`
			Gamma       string  `json:"gamma"`
			Colormatrix string  `json:"colormatrix"`
			Levels      string  `json:"colorlevels"`
			Aspect      float64 `json:"aspect"`
			MaxCll      float64 `json:"max-cll"`
			MaxFall     float64 `json:"max-fall"`
		}
		if json.Unmarshal(vp, &p) == nil {
			if p.W > 0 {
				v.Width, v.Height = p.W, p.H
			}
			v.PixelFormat = p.PixelFormat
			v.Primaries = strings.ToUpper(p.Primaries)
			v.Transfer = strings.ToUpper(p.Gamma)
			v.Matrix = strings.ToUpper(p.Colormatrix)
			v.Range = p.Levels
			v.MaxCll, v.MaxFall = p.MaxCll, p.MaxFall
			if p.Aspect > 0 {
				v.Aspect = fmt.Sprintf("%.2f:1", p.Aspect)
			}
		}
		if fps := rawFloat(get("container-fps")); fps > 0 && v.FPS == 0 {
			v.FPS = fps
		}
		v.HdrFormat = hdrFormatOf(v.DoviProfile, v.Transfer, false)
		sniffDoviProbe(v, path)
		out.Video = v
	}
	_, _ = conn.call(500*time.Millisecond, "quit")
	return out, nil
}
