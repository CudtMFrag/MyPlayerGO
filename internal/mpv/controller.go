package mpv

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/fonts"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/shaders"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/streamua"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/sysproc"
)

type TrackInfo struct {
	ID           int     `json:"id"`
	Type         string  `json:"type"`
	Title        string  `json:"title"`
	Lang         string  `json:"lang"`
	Codec        string  `json:"codec"`
	CodecDesc    string  `json:"codecDesc,omitempty"`
	Profile      string  `json:"profile,omitempty"`
	Selected     bool    `json:"selected"`
	External     bool    `json:"external"`
	Default      bool    `json:"default"`
	Forced       bool    `json:"forced"`
	Image        bool    `json:"image,omitempty"`
	Channels     string  `json:"channels,omitempty"`
	ChannelCount int     `json:"channelCount,omitempty"`
	SampleRate   int     `json:"sampleRate,omitempty"`
	Width        int     `json:"width,omitempty"`
	Height       int     `json:"height,omitempty"`
	FPS          float64 `json:"fps,omitempty"`
	DoviProfile  int     `json:"doviProfile,omitempty"`
	// ExternalFile is an external track's file (not sent to the pages).
	ExternalFile string `json:"-"`
	// SrcID is the stream's id in the source (an m2ts PID on a disc).
	SrcID int `json:"-"`
}

type AudioDevice struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type ChapterItem struct {
	Title string  `json:"title"`
	Time  float64 `json:"time"`
}

// DiscStreamMeta carries Blu-ray MPLS stream metadata keyed by MPEG-TS PID,
// because raw .m2ts files do not carry ISO 639-2 language tags in their headers.
type DiscStreamMeta struct {
	PID      int    `json:"pid"`
	Kind     string `json:"kind"`
	Codec    string `json:"codec"`
	Lang     string `json:"lang"`
	Channels string `json:"channels,omitempty"`
}

// DiscTitleItem describes one playable playlist (main feature or extra) of a disc.
type DiscTitleItem struct {
	Playlist string  `json:"playlist"`
	Label    string  `json:"label"`
	Duration float64 `json:"duration"`
	Chapters int     `json:"chapters"`
	Clips    int     `json:"clips"`
	Main     bool    `json:"main"`
}

// LiveSnapshot is everything the player UI shows about the running mpv.
type LiveSnapshot struct {
	Running          bool          `json:"running"`
	Loading          bool          `json:"loading"`
	Title            string        `json:"title"`
	Path             string        `json:"path"`
	MediaID          string        `json:"mediaId"`
	ServerID         string        `json:"serverId"`
	Playing          bool          `json:"playing"`
	TimePos          float64       `json:"timePos"`
	Duration         float64       `json:"duration"`
	Volume           float64       `json:"volume"`
	Muted            bool          `json:"muted"`
	Speed            float64       `json:"speed"`
	AudioID          int           `json:"audioId"`
	SubID            int           `json:"subId"`
	SecondarySubID   int           `json:"secondarySubId"`
	AudioDelayMs     int           `json:"audioDelayMs"`
	SubDelayMs       int           `json:"subDelayMs"`
	AudioDevice      string        `json:"audioDevice"`
	AudioPassthrough bool          `json:"audioPassthrough"`
	AudioDevices     []AudioDevice `json:"audioDevices"`
	Tracks           []TrackInfo   `json:"tracks"`
	Chapters         []ChapterItem `json:"chapters"`
	Chapter          int           `json:"chapter"`
	VideoWidth       int           `json:"videoWidth"`
	VideoHeight      int           `json:"videoHeight"`
	VideoCodec       string        `json:"videoCodec"`
	FPS              float64       `json:"fps"`
	BitrateMbps      float64       `json:"bitrateMbps"`
	// NetSpeed is how fast the demuxer cache fills, in bytes a second.
	NetSpeed       float64         `json:"netSpeed"`
	HdrFormat      string          `json:"hdrFormat"`
	Primaries      string          `json:"primaries"`
	Transfer       string          `json:"transfer"`
	SigPeak        float64         `json:"sigPeak"`
	MaxCll         float64         `json:"maxCll"`
	MaxFall        float64         `json:"maxFall"`
	DoviProfile    int             `json:"doviProfile"`
	DoviEL         string          `json:"doviEl,omitempty"`
	DoviELDisabled bool            `json:"doviElDisabled,omitempty"`
	HwdecCurrent   string          `json:"hwdecCurrent"`
	Buffering      bool            `json:"buffering"`
	CacheEnd       float64         `json:"cacheEnd"`
	Seeking        bool            `json:"seeking"`
	EOF            bool            `json:"eof"`
	Error          string          `json:"error"`
	HasBlurayMenu  bool            `json:"hasBlurayMenu"`
	DiscMenuMode   bool            `json:"discMenuMode,omitempty"`
	DiscMenuActive bool            `json:"discMenuActive,omitempty"`
	DiscPlaylist   string          `json:"discPlaylist,omitempty"`
	DiscTitles     []DiscTitleItem `json:"discTitles,omitempty"`
	// DiscHandoff: the menu's feature is being handed to direct playback
	// (the pages say so while the disc reopens). DiscFromMenu: this direct
	// playback came from the menu (its menu is a button away).
	DiscHandoff  bool `json:"discHandoff,omitempty"`
	DiscFromMenu bool `json:"discFromMenu,omitempty"`
	// DiscNotice says why a disc asked to open in its menu plays directly
	// (the 蓝光菜单 extension is missing or off); the player shows it once.
	DiscNotice   string `json:"discNotice,omitempty"`
	AnalysisMode string `json:"analysisMode"`
	// AnalysisOverlays are HDR 分析's measuring overlays.
	AnalysisOverlays AnalysisOverlays `json:"analysisOverlays"`
	SplitCompare     bool             `json:"splitCompare"`
	// AspectMode is how the picture fills the window: fit, fill (crop),
	// stretch, original, or a forced ratio such as "16:9".
	AspectMode string `json:"aspectMode"`
	// Reverse is backward playback (mpv's play-direction).
	Reverse bool `json:"reverse"`
	// SrcPeak is the film's brightest light in nits (MaxCLL, else the
	// mastering display's peak; 0 unknown). TargetPeak is the display's
	// peak that mpv maps to, TargetHDR whether it sends HDR (PQ) to it.
	SrcPeak    float64 `json:"srcPeak"`
	TargetPeak float64 `json:"targetPeak"`
	TargetHDR  bool    `json:"targetHdr"`
	// SubStretchable says the selected subtitle can be stretched: ASS, or a
	// text file of our own conversion; text tracks inside the film can't.
	SubStretchable bool `json:"subStretchable"`
	// LogoURL is the title's logo, when the source has one.
	LogoURL string `json:"logoUrl,omitempty"`
	// Audio: a music file (no picture; the pages show the turntable).
	// Filled in by package service before the state reaches the pages.
	Audio bool `json:"audio,omitempty"`
	// Live: an IPTV channel; ChannelID says which.
	Live      bool   `json:"live,omitempty"`
	ChannelID string `json:"channelId,omitempty"`
	// AudioLevel is the output's RMS level in dBFS (-90..0) while playing,
	// nil otherwise (see audiolevel.go).
	AudioLevel   *float64          `json:"audioLevel,omitempty"`
	MatchedFonts []fonts.FontMatch `json:"matchedFonts"`
	StartSec     float64           `json:"startSec"`
	UpdatedAt    int64             `json:"updatedAt"`
}

type PlayRequest struct {
	Path          string  `json:"path"`
	Title         string  `json:"title"`
	ServerID      string  `json:"serverId"`
	MediaID       string  `json:"mediaId"`
	StartSec      float64 `json:"startSec"`
	HasBlurayMenu bool    `json:"hasBlurayMenu"`
	Standalone    bool    `json:"standalone"`
	// NewWindow: played from the library, it may open another player when
	// multiple players are allowed (instead of replacing the one playing).
	NewWindow bool `json:"newWindow,omitempty"`
	// ReportItemID, when set, is the Jellyfin/Emby item the app reports
	// playback progress to; carried here so OnExit has it.
	ReportItemID string `json:"reportItemId,omitempty"`
	// LogoURL is the title's logo (a media server's), shown by the player.
	LogoURL string `json:"logoUrl,omitempty"`
	// DisplayPath is the stable address recorded in history (smb://…, a
	// WebDAV URL) when Path is a gateway URL of this run.
	DisplayPath string `json:"displayPath,omitempty"`
	// LocalCopy: Path is the finished download of DisplayPath (set by
	// service.PlayMedia).
	LocalCopy bool `json:"-"`
	// BlurayMenu opens a Blu-ray disc in full interactive menu mode (HDMV/BD-J).
	BlurayMenu bool `json:"blurayMenu,omitempty"`
	// ForceDirect overrides BlurayMenuEnabled and plays the main feature directly.
	ForceDirect bool `json:"forceDirect,omitempty"`
	// DiscPlaylist selects a specific MPLS playlist ("00800") in direct/EDL mode.
	DiscPlaylist string `json:"discPlaylist,omitempty"`
	// Internal disc metadata filled by service.resolveDiscPlayable.
	DiscDevice   string           `json:"-"`
	ChaptersFile string           `json:"-"`
	DiscStreams  []DiscStreamMeta `json:"-"`
	DiscTitles   []DiscTitleItem  `json:"-"`
	// FromMenu: the feature was chosen in the disc's menu and handed over
	// to direct playback; PreferAudioPID is the audio stream the menu had
	// selected (an m2ts PID), kept across the handover.
	FromMenu       bool `json:"-"`
	PreferAudioPID int  `json:"-"`
	// MenuTop: back to the menu from direct playback, so go straight to
	// the top menu (past the disc's warnings and trailers).
	MenuTop bool `json:"-"`
	// DiscNotice: see LiveSnapshot.DiscNotice.
	DiscNotice string `json:"-"`
	// Live: an IPTV channel (no resume, no scrub previews); ChannelID is
	// the iptv channel; UserAgent/Referrer go to mpv for this file only.
	Live      bool   `json:"live,omitempty"`
	ChannelID string `json:"channelId,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
	Referrer  string `json:"referrer,omitempty"`
	// SubFiles are subtitles to load with this file (gateway addresses of
	// the ones next to a remote video, which mpv can't look for itself).
	SubFiles []string `json:"-"`
}

// subFileOpts are SubFiles as per-file options of loadfile (each value
// length-quoted: an address may hold commas).
func subFileOpts(files []string) []string {
	out := make([]string, 0, len(files))
	for _, f := range files {
		out = append(out, fmt.Sprintf("sub-files-append=%%%d%%%s", len(f), f))
	}
	return out
}

// headerOpts are the headers a stream is asked with, as per-file options
// (key=value, each value length-quoted so commas in a user agent survive).
func headerOpts(req PlayRequest) []string {
	var out []string
	if req.UserAgent != "" {
		out = append(out, fmt.Sprintf("user-agent=%%%d%%%s", len(req.UserAgent), req.UserAgent))
	}
	if req.Referrer != "" {
		out = append(out, fmt.Sprintf("referrer=%%%d%%%s", len(req.Referrer), req.Referrer))
	}
	return out
}

// liveFileOpts are a live channel's per-file options.
func liveFileOpts(req PlayRequest) []string {
	return append(headerOpts(req), liveNetOpts...)
}

// liveNetOpts: mpv's HTTP layer (libcurl) retries a dropped request by
// itself first, and a dead stream gives up sooner than a file would;
// package service then reopens the channel (iptv.go).
var liveNetOpts = []string{"curl-max-retries=10", "network-timeout=20"}

type Controller struct {
	mu sync.Mutex
	// muteNext: the next launch starts muted (an agent's play with muted).
	muteNext     atomic.Bool
	portableRoot string
	mpvExe       string
	libmpvPath   string
	mpvVersion   string
	shaderPaths  shaders.Paths
	store        *store.Manager
	fonts        *fonts.Indexer

	cmd        *exec.Cmd
	proc       mpvProc
	pid        uint32
	wid        uintptr
	cmdc       *cmdConn
	evc        *eventConn
	sessionSeq atomic.Int64
	currentReq PlayRequest

	// kfLast is where the last backward keyframe jump landed (kfPending:
	// still to be read at the next playback-restart), so a quick second
	// press steps from that keyframe and not from just past it.
	kfLast    float64
	kfAt      time.Time
	kfPending bool

	snap      LiveSnapshot
	dirty     bool // something the pages lay out from changed
	fastDirty bool // only the clock (time, cache, bitrate) moved
	lastFlush time.Time
	flushTick *time.Ticker
	stopFlush chan struct{}

	analysisMode string
	analysisOv   AnalysisOverlays
	// shaderList is the glsl-shaders list last sent, haSent HDR 分析's
	// params last sent (each sent again only when it changes).
	shaderList   string
	haSent       string
	splitCompare bool
	passthrough  bool
	aspectMode   string
	// islandBlur is whether the island blur shader is loaded (full screen);
	// blurMu keeps its updates in order (they come from page events).
	islandBlur bool
	blurMu     sync.Mutex
	blurSeq    float64
	// lastBlur is the last island blur sent; osd is where mpv puts the
	// picture in its window (the shader only sees the picture, not the
	// bars around it), so a change of either re-sends the blur.
	lastBlur IslandBlur
	osd      osdDims
	// subStyle is the style in use; styleOverride what was sent for it.
	subStyle      store.SubtitleStyleSettings
	subFont       string
	styleOverride string
	// converted are the text subtitle files turned into styled ASS (by
	// the ASS file's path), so they can be stretched; mpv's own text
	// subtitles ignore ScaleX/ScaleY.
	converted map[string]string
	// ownText: the stretched embedded text track is drawn by the controller
	// (ownLine: the line on screen), see drawOwnText.
	ownText  bool
	ownLine  string
	convBusy map[string]bool
	convMu   sync.Mutex
	// hdr is the HDR look in use; vfClip the clip point sent to mpv (a
	// format filter capping the film's peak); target* what mpv maps to.
	hdr         store.HdrToneMappingSettings
	vfClip      int
	targetGamma string
	targetPeak  float64
	toneSent    string
	// dovi is what the playing file's Dolby Vision RPUs say (dovi_play.go).
	dovi           doviState
	doviELDisabled bool
	// Disc direct/EDL playback state: MPLS stream languages keyed by PID and
	// temporary FFMETADATA chapters file cleaned up when playback changes.
	discStreams      map[int]DiscStreamMeta
	discLangApplied  bool
	chaptersTempFile string
	// disc is the menu playback's title and its handover (disc_handoff.go).
	disc discMenuState
	// hdr10Plus: the file carries HDR10+ (mpv reports scene-max-* in
	// video-params), seen once per file. vpKey is the static part of the
	// last video-params: dynamic metadata changes them every scene, and
	// only a real change re-derives the tone and the analysis.
	hdr10Plus bool
	vpKey     string
	// ioSpeed: the network speed is mpv's own read rate (bd://, see
	// watchDiscRead), not cache-speed.
	ioSpeed bool
	// shOpts are the user shaders' parameters: glsl-shader-opts is one
	// list for every shader, so each update sends them all.
	shOpts       map[string]string
	pendingStart float64
	thumbs       *thumbnailer
	ipcCleanup   func()

	// OnState receives the coalesced live state: within 60 ms of a change
	// the pages lay out from, and four times a second while only the clock
	// moves (fast is then true; the pages interpolate the playhead between
	// updates, so sending every frame's time-pos only burns CPU).
	OnState func(s LiveSnapshot, fast bool)
	// OnExit runs when the mpv process ends, with the last position.
	OnExit func(lastTime, duration float64, req PlayRequest)
	// OnFileEnded runs when a file stops playing while mpv keeps running
	// (another file replaced it, or it reached its end).
	OnFileEnded func(lastTime, duration float64, req PlayRequest, reason string)
	// OnEOF runs when playback reaches the end of a file (mpv then holds the
	// last frame, paused); it is not called while the file loops.
	OnEOF func()
	// OnLevel gets the output level (dBFS) eight times a second while a
	// file plays.
	OnLevel func(db float64)
	// LevelWanted says whether anyone shows the level now (else it isn't read).
	LevelWanted func() bool
	// OnOSD runs when mpv's window changes size (in pixels): it has
	// reconfigured for the new size and draws at it from now on.
	OnOSD func(w, h int)
	// OnDiscFeature runs when a disc's menu starts its feature: the caller
	// reopens the disc in direct playback of that playlist at pos.
	OnDiscFeature func(playlist string, pos float64, audioPID int)
}

// loopValue is mpv's loop-file for an end-of-file action.
func loopValue(endAction string) string {
	if endAction == "loop" {
		return "inf"
	}
	return "no"
}

// SetEndAction applies the end-of-file action ("pause", "close", "loop") to
// the running player; "close" itself is handled through OnEOF.
func (c *Controller) SetEndAction(action string) error {
	return c.send("set_property", "loop-file", loopValue(action))
}

func NewController(portableRoot string, st *store.Manager, fi *fonts.Indexer) *Controller {
	dataDir := ""
	if st != nil {
		dataDir = st.DataDir
	}
	sp, _ := shaders.EnsureRuntimeAssets(shaderRoot(portableRoot, dataDir))
	c := &Controller{
		portableRoot: portableRoot,
		shaderPaths:  sp,
		store:        st,
		fonts:        fi,
		analysisMode: "off",
	}
	c.libmpvPath = locateLibmpv(portableRoot)
	c.mpvExe = c.locateMpv()
	if c.libmpvPath != "" {
		c.mpvVersion = probeLibmpvVersion(c.libmpvPath)
	}
	if c.mpvVersion == "" && c.mpvExe != "" {
		c.mpvVersion = c.probeVersion()
	}
	return c
}

func (c *Controller) locateMpv() string {
	return locateMpv(c.portableRoot)
}

func (c *Controller) probeVersion() string {
	cmd := exec.Command(c.mpvExe, "--version")
	sysproc.Background(cmd, true, 0)
	out, err := cmd.Output()
	if err != nil {
		return "mpv"
	}
	first := strings.TrimSpace(strings.SplitN(strings.TrimSpace(string(out)), "\n", 2)[0])
	if idx := strings.Index(first, "Copyright"); idx > 0 {
		first = strings.TrimSpace(first[:idx])
	}
	return first
}

func (c *Controller) Available() bool { return c.libmpvPath != "" || c.mpvExe != "" }

// Exe is the mpv binary (for helper processes).
func (c *Controller) Exe() string     { return c.mpvExe }
func (c *Controller) Version() string { return c.mpvVersion }

func (c *Controller) ProcessPID() uint32 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.pid
}

func (c *Controller) IsRunning() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return (c.cmd != nil && c.cmd.Process != nil) || c.proc != nil
}

// CurrentRequest is what is playing.
func (c *Controller) CurrentRequest() PlayRequest {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.currentReq
}

// Stop quits mpv and forgets it.
func (c *Controller) Stop() {
	c.mu.Lock()
	cmd := c.cmd
	proc := c.proc
	cc := c.cmdc
	ec := c.evc
	c.cmd = nil
	c.proc = nil
	c.pid = 0
	c.cmdc = nil
	c.evc = nil
	c.wid = 0
	thumbs := c.thumbs
	c.thumbs = nil
	chFile := c.chaptersTempFile
	c.chaptersTempFile = ""
	cleanup := c.ipcCleanup
	c.ipcCleanup = nil
	c.discStreams = nil
	c.discLangApplied = false
	// A handover the menu armed must not open the disc again once closed.
	c.resetDiscMenu()
	c.mu.Unlock()

	if chFile != "" {
		_ = os.Remove(chFile)
	}

	if thumbs != nil {
		if runtime.GOOS == "windows" {
			go thumbs.Close()
		} else {
			thumbs.Close()
		}
	}
	if cc != nil {
		_, _ = cc.call(300*time.Millisecond, "quit")
		cc.close()
	}
	ec.close()
	if proc != nil {
		proc.stop()
	}
	if cmd != nil && cmd.Process != nil {
		done := make(chan struct{})
		go func() {
			_, _ = cmd.Process.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(600 * time.Millisecond):
			_ = cmd.Process.Kill()
		}
	}
	if cleanup != nil {
		cleanup()
	}
}

// langTags are the track language tags each preferred language matches,
// for --alang / --slang.
var langTags = map[string]string{
	// Streaming-service rips tag Mandarin as cmn-Hans / cmn-Hant (BCP 47):
	// without them a 简体中文 preference skipped the Chinese track and mpv
	// fell through to English. The script-specific tags come first, the
	// bare ones (which also match the other script) last.
	"zh-Hans": "chs,sc,zh-Hans,cmn-Hans,zh-CN,zh-SG,cmn-CN,zh,cmn,chi,zho",
	"zh-Hant": "cht,tc,zh-Hant,cmn-Hant,zh-TW,zh-HK,cmn-TW",
	"yue":     "yue,can",
	"en":      "eng,en",
	"ja":      "jpn,ja",
	"ko":      "kor,ko",
	"fr":      "fre,fra,fr",
	"de":      "ger,deu,de",
	"es":      "spa,es",
	"it":      "ita,it",
	"ru":      "rus,ru",
	"th":      "tha,th",
	"pt":      "por,pt",
}

// langList turns the ordered preferred languages into mpv's list; "orig"
// (the film's own language) ends it, so mpv falls back to the default track.
func langList(codes []string) string {
	var parts []string
	seen := map[string]bool{}
	for _, c := range codes {
		if c == "orig" {
			break
		}
		for _, t := range strings.Split(langTags[c], ",") {
			if t != "" && !seen[t] {
				seen[t] = true
				parts = append(parts, t)
			}
		}
	}
	return strings.Join(parts, ",")
}

func langCodeFor(label string) string {
	switch label {
	case "简体中文":
		return "zh-Hans,chs,sc,zh,zho,chi"
	case "繁体中文":
		return "zh-Hant,cht,tc,zh,zho"
	case "双语优先":
		return "chs,zh,chi,eng,en"
	case "英语":
		return "eng,en"
	case "日语":
		return "jpn,ja"
	default:
		return ""
	}
}

func isBDMVOrISO(p string) (isDisc bool, devicePath string) {
	lower := strings.ToLower(p)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return false, ""
	}
	if strings.HasSuffix(lower, ".iso") {
		return true, p
	}
	if _, err := os.Stat(filepath.Join(p, "BDMV", "index.bdmv")); err == nil {
		return true, p
	}
	if strings.EqualFold(filepath.Base(p), "BDMV") {
		return true, filepath.Dir(p)
	}
	return false, ""
}

var observed = []string{
	"pause", "time-pos", "duration", "volume", "mute", "speed",
	"aid", "sid", "audio-delay", "sub-delay", "audio-device", "audio-device-list",
	"track-list", "chapter-list", "chapter", "video-codec", "estimated-vf-fps",
	"container-fps", "video-bitrate", "video-params", "hwdec-current",
	"paused-for-cache", "demuxer-cache-state", "seeking", "eof-reached",
	"media-title", "path", "idle-active", "cache-speed", "secondary-sid", "play-direction",
	"osd-dimensions", "video-target-params", "disc-menu-active", "sub-text/ass",
	"current-edition",
}

// osdDims is mpv's osd-dimensions: the window's size and the margins
// around the picture inside it (letterbox and pillarbox bars).
type osdDims struct {
	W  float64 `json:"w"`
	H  float64 `json:"h"`
	ML float64 `json:"ml"`
	MT float64 `json:"mt"`
	MR float64 `json:"mr"`
	MB float64 `json:"mb"`
}

// Launch plays req in mpv, embedded in the window wid (0: mpv's own window).
// When mpv already runs in that same window the file is loaded into it,
// which keeps the picture's surface and avoids a restart.
func (c *Controller) Launch(req PlayRequest, wid uintptr) (LiveSnapshot, error) {
	if req.UserAgent == "" && !req.Live {
		req.UserAgent = streamua.For(req.Path)
	}
	if !c.Available() {
		return LiveSnapshot{}, errors.New(i18n.T("mpv.err.portableMissing"))
	}

	c.mu.Lock()
	reuse := (c.cmd != nil || c.proc != nil) && c.cmdc != nil && c.wid == wid && wid != 0 && !req.BlurayMenu && !c.currentReq.BlurayMenu
	c.mu.Unlock()
	if reuse {
		if err := c.loadInto(req); err == nil {
			return c.Snapshot(), nil
		}
	}

	c.Stop()

	st := c.store.Snapshot()
	seq := c.sessionSeq.Add(1)
	pipe, cleanup := ipcAddress("mpv", seq)
	stageDir, matches := c.fonts.StageForVideo(req.Path)

	loopOpt := loopValue(st.Settings.EndAction)
	if req.BlurayMenu {
		loopOpt = "no"
	}
	args := []string{
		"--vo=gpu-next",
	}
	args = append(args, gpuAPIArgs()...)
	args = append(args,
		"--target-colorspace-hint=yes",
		"--hwdec="+hwdecArg(st.Settings.HwdecMode),
		"--osc=no",
		"--osd-bar=no",
		"--osd-level=0",
		"--border=no",
		"--input-default-bindings=no",
		"--input-vo-keyboard=no",
		"--input-cursor=no",
		"--cursor-autohide=no",
		"--keep-open=yes",
		"--loop-file="+loopOpt,
		"--idle=yes",
		"--force-window=yes",
		"--background-color=#000000",
		"--input-ipc-server="+pipe,
		"--title=MyPlayerGO",
		fmt.Sprintf("--demuxer-max-bytes=%dMiB", max(64, st.Settings.CacheSizeMb)),
		"--cache=yes",
		"--volume-max=150",
		// A music file's cover is drawn by the player page (on the
		// turntable), not decoded by mpv as a still picture.
		"--audio-display=no",
		levelArg(),
	)
	args = append(args, subtitleArgs(st.DefaultSubtitleStyle, st.Settings.FallbackFont)...)
	// A disc's menu: a still screen (a language choice) ends its title, and
	// keep-open's pause at the end would still hold the disc after the next
	// pick (its menu then never draws).
	if req.BlurayMenu {
		args = append(args, "--keep-open-pause=no")
	}
	args = append(args, hdrArgs(st.DefaultHdrMap, hdrPresetInstalled(c.dataDir(), st.DefaultHdrMap.Preset))...)
	// The tone lift and the island blur stay loaded for the whole session:
	// loading a shader rebuilds mpv's pipeline (and restarts its HDR peak
	// measurement), which showed as the picture settling again after
	// going full screen.
	for _, p := range []string{c.shaderPaths.ToneAdjust, c.shaderPaths.IslandBlur} {
		if p != "" {
			args = append(args, "--glsl-shaders-append="+p)
		}
	}
	if wid != 0 {
		args = append(args, fmt.Sprintf("--wid=%d", int64(wid)))
	} else {
		args = append(args, "--autofit=78%")
	}
	if alang := langList(st.Settings.AudioLangs); alang != "" {
		args = append(args, "--alang="+alang)
	}
	if slang := langList(st.Settings.SubLangs); slang != "" {
		args = append(args, "--slang="+slang)
	}
	if st.Settings.AutoLoadExternalSub {
		args = append(args, "--sub-auto=fuzzy")
	}
	if stageDir != "" {
		args = append(args, "--sub-fonts-dir="+stageDir)
	}
	if req.StartSec > 5 && !req.BlurayMenu {
		args = append(args, fmt.Sprintf("--start=%.0f", req.StartSec))
	}
	if c.muteNext.Swap(false) {
		args = append(args, "--mute=yes")
	}
	if req.Title != "" {
		args = append(args, "--force-media-title="+req.Title)
	}
	if req.ChaptersFile != "" && !req.BlurayMenu {
		args = append(args, "--chapters-file="+req.ChaptersFile)
	}

	var target string
	var fileOpts []string
	if req.BlurayMenu {
		discDev := req.DiscDevice
		if discDev == "" {
			_, discDev = isBDMVOrISO(req.Path)
		}
		if discDev == "" {
			discDev = req.Path
		}
		args = append(args, "--disc-menu=yes", "--bluray-region=auto", "--bluray-device="+discDev)
		target = "bd://"
		req.HasBlurayMenu = true
	} else if req.DiscDevice != "" {
		args = append(args, "--bluray-device="+req.DiscDevice)
		target = "bd://"
	} else if isDisc, discDev := isBDMVOrISO(req.Path); isDisc && !req.ForceDirect {
		args = append(args, "--bluray-device="+discDev)
		target = "bd://"
		req.HasBlurayMenu = true
	} else if req.Live {
		target = req.Path
		fileOpts = liveFileOpts(req)
	} else {
		target = req.Path
		fileOpts = append(headerOpts(req), subFileOpts(req.SubFiles)...)
	}

	var cmd *exec.Cmd
	var proc mpvProc
	var pid uint32
	if c.libmpvPath != "" {
		if req.BlurayMenu || req.HasBlurayMenu {
			for _, kv := range c.bdjEnv(st.Settings.JavaHomePath) {
				if k, v, ok := strings.Cut(kv, "="); ok {
					_ = os.Setenv(k, v)
				}
			}
		} else if st.Settings.JavaHomePath != "" {
			_ = os.Setenv("JAVA_HOME", st.Settings.JavaHomePath)
		}
		var err error
		proc, err = startLibmpv(c.libmpvPath, args)
		if err != nil {
			cleanup()
			return LiveSnapshot{}, err
		}
		pid = proc.pid()
	} else {
		if req.Live {
			// A per-file group: the headers apply to this channel only.
			args = append(args, "--{")
			for _, o := range liveNetOpts {
				args = append(args, "--"+o)
			}
			if req.UserAgent != "" {
				args = append(args, "--user-agent="+req.UserAgent)
			}
			if req.Referrer != "" {
				args = append(args, "--referrer="+req.Referrer)
			}
			args = append(args, target, "--}")
		} else if target == "bd://" {
			args = append(args, target)
		} else if len(req.SubFiles) > 0 || req.UserAgent != "" || req.Referrer != "" {
			// A per-file group: subtitles and headers belong to this file only.
			args = append(args, "--{")
			if req.UserAgent != "" {
				args = append(args, "--user-agent="+req.UserAgent)
			}
			if req.Referrer != "" {
				args = append(args, "--referrer="+req.Referrer)
			}
			for _, f := range req.SubFiles {
				args = append(args, "--sub-file="+f)
			}
			args = append(args, target, "--}")
		} else {
			args = append(args, "--", target)
		}
		cmd = exec.Command(c.mpvExe, args...)
		env := os.Environ()
		if req.BlurayMenu || req.HasBlurayMenu {
			env = mergeEnv(env, c.bdjEnv(st.Settings.JavaHomePath))
		} else if st.Settings.JavaHomePath != "" {
			env = mergeEnv(env, []string{"JAVA_HOME=" + st.Settings.JavaHomePath})
		}
		if runtime.GOOS == "windows" {
			env = mergeEnv(env, nvidiaInterpEnv(c.dataDir(), env))
		}
		cmd.Env = env
		sysproc.Background(cmd, wid != 0, 0)
		if err := cmd.Start(); err != nil {
			cleanup()
			return LiveSnapshot{}, err
		}
		pid = uint32(cmd.Process.Pid)
	}

	c.mu.Lock()
	c.cmd = cmd
	c.proc = proc
	c.pid = pid
	c.wid = wid
	c.ipcCleanup = cleanup
	c.currentReq = req
	c.analysisMode = "off"
	c.analysisOv = AnalysisOverlays{}
	c.shaderList = ""
	c.haSent = ""
	c.splitCompare = st.DefaultHdrMap.SplitCompare
	c.passthrough = false
	c.aspectMode = "fit"
	c.islandBlur = false
	c.subStyle = st.DefaultSubtitleStyle
	c.subFont = st.Settings.FallbackFont
	c.hdr = st.DefaultHdrMap
	c.styleOverride = ""
	c.shOpts = map[string]string{}
	c.vfClip = 0
	c.doviELDisabled = false
	c.discStreams = indexDiscStreams(req.DiscStreams)
	c.discLangApplied = false
	c.chaptersTempFile = req.ChaptersFile
	// A new mpv reports its output again: forget the last one, or the same
	// output (HDR) never reached the fresh snapshot, which then said SDR.
	c.targetGamma, c.targetPeak = "", 0
	c.hdr10Plus, c.vpKey = false, ""
	c.ioSpeed = false
	c.resetDiscMenu()
	c.convMu.Lock()
	c.converted = map[string]string{}
	c.convMu.Unlock()
	c.snap = LiveSnapshot{
		Running:        true,
		Loading:        true,
		Title:          req.Title,
		Path:           req.Path,
		MediaID:        req.MediaID,
		ServerID:       req.ServerID,
		Volume:         100,
		Speed:          1,
		HasBlurayMenu:  req.HasBlurayMenu,
		DiscMenuMode:   req.BlurayMenu,
		DiscMenuActive: false,
		DiscPlaylist:   req.DiscPlaylist,
		DiscTitles:     req.DiscTitles,
		DiscFromMenu:   req.FromMenu,
		DiscNotice:     req.DiscNotice,
		StartSec:       req.StartSec,
		LogoURL:        req.LogoURL,
		Live:           req.Live,
		ChannelID:      req.ChannelID,
		AnalysisMode:   "off",
		SplitCompare:   st.DefaultHdrMap.SplitCompare,
		MatchedFonts:   matches,
		Tracks:         []TrackInfo{},
		Chapters:       []ChapterItem{},
		AudioDevices:   []AudioDevice{},
	}
	c.dirty = true
	c.mu.Unlock()
	c.startFlusher()
	c.sniffDovi(req)

	if err := c.connect(pipe, cmd, proc); err != nil {
		if proc != nil {
			c.Stop()
		}
		return c.Snapshot(), err
	}
	if proc != nil {
		if err := c.loadInitial(target, fileOpts); err != nil {
			c.Stop()
			return c.Snapshot(), err
		}
	}

	go c.watchExit(cmd, proc)
	go c.watchLevel(cmd, proc, seq)
	if cmd != nil && (req.BlurayMenu || req.DiscDevice != "") {
		go c.watchDiscRead(cmd, seq)
	}
	return c.Snapshot(), nil
}

func (c *Controller) loadInitial(target string, fileOpts []string) error {
	cc := c.conn()
	if cc == nil {
		return errNotConnected
	}
	var err error
	if len(fileOpts) > 0 {
		_, err = cc.call(3*time.Second, "loadfile", target, "replace", -1, strings.Join(fileOpts, ","))
	} else {
		_, err = cc.call(3*time.Second, "loadfile", target, "replace")
	}
	return err
}

func (c *Controller) connect(pipe string, launched *exec.Cmd, launchedProc mpvProc) error {
	cf, err := dialIPC(pipe, 6*time.Second)
	if err != nil {
		return fmt.Errorf("%s", i18n.T("mpv.err.connect", err))
	}
	ef, err := dialIPC(pipe, 2*time.Second)
	if err != nil {
		_ = cf.Close()
		return fmt.Errorf("%s", i18n.T("mpv.err.connectEvents", err))
	}
	cc := newCmdConn(cf)
	ec, err := newEventConn(ef, observed)
	if err != nil {
		cc.close()
		_ = ef.Close()
		return err
	}
	c.mu.Lock()
	if c.cmd != launched || c.proc != launchedProc {
		c.mu.Unlock()
		cc.close()
		ec.close()
		return errors.New(i18n.T("mpv.err.replaced"))
	}
	c.cmdc = cc
	c.evc = ec
	c.mu.Unlock()
	go ec.loop(c.onEvent)
	return nil
}

func (c *Controller) watchExit(launched *exec.Cmd, launchedProc mpvProc) {
	if launchedProc != nil {
		launchedProc.wait()
	} else {
		_ = launched.Wait()
	}
	c.mu.Lock()
	if c.cmd != launched || c.proc != launchedProc {
		c.mu.Unlock()
		return
	}
	last, dur := c.snap.TimePos, c.snap.Duration
	req := c.currentReq
	c.cmd = nil
	c.proc = nil
	c.pid = 0
	c.wid = 0
	cc, ec := c.cmdc, c.evc
	c.cmdc, c.evc = nil, nil
	cleanup := c.ipcCleanup
	c.ipcCleanup = nil
	c.snap.Running = false
	c.dirty = true
	c.resetDiscMenu()
	onExit := c.OnExit
	c.mu.Unlock()
	cc.close()
	ec.close()
	if cleanup != nil {
		cleanup()
	}
	c.flushNow()
	if onExit != nil {
		onExit(last, dur, req)
	}
}

// loadInto replaces the file playing in the running mpv.
func (c *Controller) loadInto(req PlayRequest) error {
	c.mu.Lock()
	prev := c.currentReq
	last, dur := c.snap.TimePos, c.snap.Duration
	cc := c.cmdc
	c.mu.Unlock()
	if cc == nil {
		return errNotConnected
	}
	if c.muteNext.Swap(false) {
		_, _ = cc.call(time.Second, "set_property", "mute", true)
	}
	target := req.Path
	opts := []string{}
	if req.StartSec > 5 {
		opts = append(opts, fmt.Sprintf("start=%.0f", req.StartSec))
	} else {
		// Launch's --start (a resumed first file) is global: without this
		// every later file, live channels too, would seek to it.
		opts = append(opts, "start=none")
	}
	if req.Title != "" {
		// Length-quoted: a fansub title starts with "[", which mpv reads as
		// bracket quoting, and the whole loadfile failed (mpv restarted).
		opts = append(opts, fmt.Sprintf("force-media-title=%%%d%%%s", len(req.Title), req.Title))
	}
	if req.Live {
		opts = append(opts, liveFileOpts(req)...)
	}
	if req.DiscDevice != "" {
		target = "bd://"
		_, _ = cc.call(time.Second, "set_property", "bluray-device", req.DiscDevice)
	} else if isDisc, discDev := isBDMVOrISO(req.Path); isDisc && !req.ForceDirect {
		target = "bd://"
		_, _ = cc.call(time.Second, "set_property", "bluray-device", discDev)
		req.HasBlurayMenu = true
	}
	_, _ = cc.call(time.Second, "set_property", "chapters-file", req.ChaptersFile)
	stageDir, matches := c.fonts.StageForVideo(req.Path)
	if stageDir != "" {
		_, _ = cc.call(time.Second, "set_property", "sub-fonts-dir", stageDir)
	}
	// Reverse play, EL disable, and EOF pause are per-file states: the next file starts playing forward.
	_, _ = cc.call(time.Second, "set_property", "play-direction", "forward")
	_, _ = cc.call(time.Second, "vf", "remove", "@mpgel")
	_, _ = cc.call(time.Second, "set_property", "pause", false)
	c.mu.Lock()
	oldCh := c.chaptersTempFile
	c.chaptersTempFile = req.ChaptersFile
	c.discStreams = indexDiscStreams(req.DiscStreams)
	c.discLangApplied = false
	c.snap.Reverse = false
	c.doviELDisabled = false
	c.snap.DoviELDisabled = false
	c.snap.DoviEL = ""
	c.hdr10Plus, c.vpKey = false, ""
	c.resetDiscMenu()
	c.mu.Unlock()
	if oldCh != "" && oldCh != req.ChaptersFile {
		_ = os.Remove(oldCh)
	}
	if target != "bd://" && !req.Live {
		opts = append(opts, headerOpts(req)...)
		opts = append(opts, subFileOpts(req.SubFiles)...)
	}
	if _, err := cc.call(3*time.Second, "loadfile", target, "replace", -1, strings.Join(opts, ",")); err != nil {
		return err
	}
	c.mu.Lock()
	c.currentReq = req
	c.snap.Loading = true
	c.snap.Title = req.Title
	c.snap.Path = req.Path
	c.snap.MediaID = req.MediaID
	c.snap.ServerID = req.ServerID
	c.snap.HasBlurayMenu = req.HasBlurayMenu
	c.snap.DiscMenuMode = req.BlurayMenu
	c.snap.DiscMenuActive = false
	c.snap.DiscPlaylist = req.DiscPlaylist
	c.snap.DiscTitles = req.DiscTitles
	c.snap.DiscFromMenu = req.FromMenu
	c.snap.DiscNotice = req.DiscNotice
	c.snap.DiscHandoff = false
	c.snap.StartSec = req.StartSec
	c.snap.LogoURL = req.LogoURL
	c.snap.Live = req.Live
	c.snap.ChannelID = req.ChannelID
	c.snap.MatchedFonts = matches
	c.snap.Error = ""
	c.snap.EOF = false
	c.dirty = true
	cb := c.OnFileEnded
	c.mu.Unlock()
	c.sniffDovi(req)
	if cb != nil && prev.Path != "" && prev.Path != req.Path {
		cb(last, dur, prev, "replaced")
	}
	return nil
}

func (c *Controller) startFlusher() {
	c.mu.Lock()
	if c.stopFlush != nil {
		c.mu.Unlock()
		return
	}
	stop := make(chan struct{})
	c.stopFlush = stop
	c.mu.Unlock()
	go func() {
		t := time.NewTicker(60 * time.Millisecond)
		defer t.Stop()
		n := 0
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				c.flushNow()
				n++
				if n%12 == 0 {
					go c.pollPausedCache()
				}
			}
		}
	}()
}

const clockFlushEvery = 250 * time.Millisecond

// pollPausedCache reads the cache while paused: mpv keeps filling it, but
// only reports observed properties as playback advances, so the network
// speed and the buffered stretch would freeze at their last values.
func (c *Controller) pollPausedCache() {
	c.mu.Lock()
	paused := c.snap.Running && !c.snap.Playing && !c.snap.Loading
	cc := c.cmdc
	c.mu.Unlock()
	if !paused || cc == nil {
		return
	}
	if raw, err := cc.call(time.Second, "get_property", "cache-speed"); err == nil {
		c.onProperty("cache-speed", raw)
	}
	if raw, err := cc.call(time.Second, "get_property", "demuxer-cache-state"); err == nil {
		c.onProperty("demuxer-cache-state", raw)
	}
}

func (c *Controller) flushNow() {
	c.mu.Lock()
	fast := false
	switch {
	case c.dirty:
	case c.fastDirty && time.Since(c.lastFlush) >= clockFlushEvery:
		fast = true
	default:
		c.mu.Unlock()
		return
	}
	c.dirty, c.fastDirty = false, false
	c.lastFlush = time.Now()
	snap := c.snapshotLocked()
	cb := c.OnState
	c.mu.Unlock()
	if cb != nil {
		cb(snap, fast)
	}
}

func (c *Controller) snapshotLocked() LiveSnapshot {
	s := c.snap
	s.AnalysisMode = c.analysisMode
	s.AnalysisOverlays = c.analysisOv
	s.SplitCompare = c.splitCompare
	s.AudioPassthrough = c.passthrough
	s.DoviELDisabled = c.doviELDisabled
	s.AspectMode = c.aspectMode
	if s.AspectMode == "" {
		s.AspectMode = "fit"
	}
	s.UpdatedAt = time.Now().UnixMilli()
	s.Tracks = append([]TrackInfo(nil), s.Tracks...)
	s.Chapters = append([]ChapterItem(nil), s.Chapters...)
	s.AudioDevices = append([]AudioDevice(nil), s.AudioDevices...)
	if len(s.DiscTitles) > 0 {
		s.DiscTitles = append([]DiscTitleItem(nil), s.DiscTitles...)
	}
	if s.Tracks == nil {
		s.Tracks = []TrackInfo{}
	}
	if s.Chapters == nil {
		s.Chapters = []ChapterItem{}
	}
	if s.AudioDevices == nil {
		s.AudioDevices = []AudioDevice{}
	}
	if s.MatchedFonts == nil {
		s.MatchedFonts = []fonts.FontMatch{}
	}
	return s
}

// Snapshot is the current live state.
func (c *Controller) Snapshot() LiveSnapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.snapshotLocked()
}

// GetSnapshot is kept for callers of the old polling API.
func (c *Controller) GetSnapshot() (LiveSnapshot, error) { return c.Snapshot(), nil }

func rawFloat(raw json.RawMessage) float64 {
	var f float64
	if json.Unmarshal(raw, &f) == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
		return f
	}
	return 0
}

func rawBool(raw json.RawMessage) bool {
	var b bool
	_ = json.Unmarshal(raw, &b)
	return b
}

func rawString(raw json.RawMessage) string {
	var s string
	_ = json.Unmarshal(raw, &s)
	return s
}

// rawTrackID reads aid/sid, which are numbers, false or "no".
func rawTrackID(raw json.RawMessage) int {
	var n int
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if v, err := strconv.Atoi(s); err == nil {
			return v
		}
	}
	return 0
}

type mpvTrack struct {
	ID            int     `json:"id"`
	SrcID         int     `json:"src-id"`
	Type          string  `json:"type"`
	Title         string  `json:"title"`
	Lang          string  `json:"lang"`
	Codec         string  `json:"codec"`
	CodecDesc     string  `json:"codec-desc"`
	CodecProfile  string  `json:"codec-profile"`
	Selected      bool    `json:"selected"`
	External      bool    `json:"external"`
	Default       bool    `json:"default"`
	Forced        bool    `json:"forced"`
	Image         bool    `json:"image"`
	DemuxChannels string  `json:"demux-channels"`
	ChannelCount  int     `json:"demux-channel-count"`
	SampleRate    int     `json:"demux-samplerate"`
	W             int     `json:"demux-w"`
	H             int     `json:"demux-h"`
	FPS           float64 `json:"demux-fps"`
	DoviProfile   int     `json:"dolby-vision-profile"`
	ExternalFile  string  `json:"external-filename"`
}

func (c *Controller) onEvent(m ipcLine) {
	switch m.Event {
	case "property-change":
		c.onProperty(m.Name, m.Data)
	case "start-file":
		c.mu.Lock()
		c.snap.Loading = true
		c.snap.Error = ""
		c.snap.EOF = false
		c.dirty = true
		c.mu.Unlock()
	case "playback-restart":
		// The first frame is ready (file-loaded comes before it, and on a
		// slow source the picture would stay black without the spinner).
		c.mu.Lock()
		c.snap.Loading = false
		c.dirty = true
		menu := c.currentReq.BlurayMenu
		kf := c.kfPending
		c.kfPending = false
		c.mu.Unlock()
		if kf {
			go c.noteKeyframeLanding()
		}
		if menu {
			go c.checkHandoff()
			go c.jumpTopMenu()
			go c.pollDiscEdition()
		}
	case "end-file":
		c.mu.Lock()
		if m.Reason == "error" {
			msg := m.FileError
			if msg == "" {
				msg = i18n.T("mpv.err.openFailed")
			}
			c.snap.Error = friendlyFileError(msg)
			c.snap.Loading = false
		}
		c.dirty = true
		c.mu.Unlock()
	}
}

func friendlyFileError(e string) string {
	switch {
	case strings.Contains(e, "loading failed"), strings.Contains(e, "unrecognized file format"):
		return i18n.T("mpv.err.unrecognized")
	case strings.Contains(e, "no audio or video"):
		return i18n.T("mpv.err.noStreams")
	default:
		return e
	}
}

func (c *Controller) onProperty(name string, raw json.RawMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s := &c.snap
	switch name {
	case "pause":
		s.Playing = !rawBool(raw)
	case "time-pos":
		s.TimePos = rawFloat(raw)
	case "duration":
		s.Duration = rawFloat(raw)
	case "volume":
		s.Volume = rawFloat(raw)
	case "mute":
		s.Muted = rawBool(raw)
	case "speed":
		s.Speed = rawFloat(raw)
	case "aid":
		s.AudioID = rawTrackID(raw)
	case "sid":
		s.SubID = rawTrackID(raw)
		go c.refreshSubtitle()
	case "secondary-sid":
		s.SecondarySubID = rawTrackID(raw)
	case "cache-speed":
		if !c.ioSpeed {
			s.NetSpeed = rawFloat(raw)
		}
	case "play-direction":
		d := rawString(raw)
		s.Reverse = d == "backward" || d == "-"
	case "audio-delay":
		s.AudioDelayMs = int(math.Round(rawFloat(raw) * 1000))
	case "sub-delay":
		s.SubDelayMs = int(math.Round(rawFloat(raw) * 1000))
	case "audio-device":
		s.AudioDevice = rawString(raw)
	case "audio-device-list":
		var list []AudioDevice
		if json.Unmarshal(raw, &list) == nil {
			s.AudioDevices = list
		}
	case "track-list":
		var list []mpvTrack
		if json.Unmarshal(raw, &list) == nil {
			out := make([]TrackInfo, 0, len(list))
			s.DoviProfile = 0
			for _, t := range list {
				lang := t.Lang
				if lang == "" && c.discStreams != nil {
					if m, ok := c.discStreams[t.SrcID]; ok && m.Lang != "" {
						lang = m.Lang
					}
				}
				out = append(out, TrackInfo{
					ID: t.ID, Type: t.Type, Title: externalTitle(t.Title, t.ExternalFile, t.External), Lang: lang, Codec: t.Codec,
					CodecDesc: t.CodecDesc, Profile: t.CodecProfile, Selected: t.Selected,
					External: t.External, Default: t.Default, Forced: t.Forced, Image: t.Image,
					Channels: t.DemuxChannels, ChannelCount: t.ChannelCount, SampleRate: t.SampleRate,
					Width: t.W, Height: t.H, FPS: t.FPS, DoviProfile: t.DoviProfile, ExternalFile: t.ExternalFile,
					SrcID: t.SrcID,
				})
				if t.Type == "video" && t.DoviProfile > 0 && (t.Selected || s.DoviProfile == 0) {
					s.DoviProfile = t.DoviProfile
				}
			}
			s.Tracks = out
			c.setHdrFormat(s)
			if len(c.discStreams) > 0 && !c.discLangApplied && len(out) > 0 {
				c.discLangApplied = true
				go c.selectPreferredDiscTracks(append([]TrackInfo(nil), out...))
			}
			go c.refreshSubtitle()
		}
	case "disc-menu-active":
		s.DiscMenuActive = rawBool(raw)
		go c.checkHandoff()
	case "current-edition":
		var n int
		if json.Unmarshal(raw, &n) == nil && c.currentReq.BlurayMenu {
			go c.readDiscEdition(n)
		}
	case "chapter-list":
		var list []ChapterItem
		if json.Unmarshal(raw, &list) == nil {
			s.Chapters = list
		}
	case "chapter":
		var n int
		if json.Unmarshal(raw, &n) == nil {
			s.Chapter = n
		}
	case "video-codec":
		s.VideoCodec = rawString(raw)
	case "estimated-vf-fps":
		if f := rawFloat(raw); f > 0 {
			s.FPS = f
		}
	case "container-fps":
		if s.FPS == 0 {
			s.FPS = rawFloat(raw)
		}
	case "video-bitrate":
		s.BitrateMbps = rawFloat(raw) / 1_000_000.0
	case "video-params":
		var vp struct {
			W         int     `json:"w"`
			H         int     `json:"h"`
			Primaries string  `json:"primaries"`
			Gamma     string  `json:"gamma"`
			SigPeak   float64 `json:"sig-peak"`
			MaxCll    float64 `json:"max-cll"`
			MaxFall   float64 `json:"max-fall"`
			MaxLuma   float64 `json:"max-luma"`
			SceneMaxR float64 `json:"scene-max-r"`
			SceneMaxG float64 `json:"scene-max-g"`
			SceneMaxB float64 `json:"scene-max-b"`
		}
		if json.Unmarshal(raw, &vp) == nil {
			// HDR10+ shows as its per-scene maxima (mpv maps the dynamic
			// metadata into video-params); Dolby Vision's RPU doesn't set them.
			plus := !c.hdr10Plus && strings.EqualFold(vp.Gamma, "pq") && vp.SceneMaxR+vp.SceneMaxG+vp.SceneMaxB > 0
			if plus {
				c.hdr10Plus = true
			}
			key := fmt.Sprintf("%dx%d|%s|%s|%g|%g|%g|%g", vp.W, vp.H, vp.Primaries, vp.Gamma, vp.SigPeak, vp.MaxCll, vp.MaxFall, vp.MaxLuma)
			if key == c.vpKey && !plus {
				return // only the dynamic metadata moved: nothing to show
			}
			c.vpKey = key
			s.VideoWidth, s.VideoHeight = vp.W, vp.H
			s.Primaries = strings.ToUpper(vp.Primaries)
			s.Transfer = strings.ToUpper(vp.Gamma)
			s.SigPeak, s.MaxCll, s.MaxFall = vp.SigPeak, vp.MaxCll, vp.MaxFall
			s.SrcPeak = srcPeakOf(vp.MaxCll, vp.MaxLuma, vp.SigPeak, s.Transfer)
			go c.applyTone()
			go c.syncAnalysisParams()
			c.setHdrFormat(s)
		}
	case "hwdec-current":
		s.HwdecCurrent = rawString(raw)
	case "paused-for-cache":
		s.Buffering = rawBool(raw)
	case "demuxer-cache-state":
		var cs struct {
			CacheEnd float64 `json:"cache-end"`
		}
		if json.Unmarshal(raw, &cs) == nil {
			s.CacheEnd = cs.CacheEnd
		}
	case "seeking":
		s.Seeking = rawBool(raw)
	case "eof-reached":
		was := s.EOF
		s.EOF = rawBool(raw)
		if s.EOF && !was && c.OnEOF != nil {
			go c.OnEOF()
		}
	case "media-title":
		if t := rawString(raw); t != "" && s.Title == "" {
			s.Title = t
		}
	case "sub-text/ass":
		if c.ownText {
			go c.drawOwnText(rawString(raw))
		}
		return
	case "osd-dimensions":
		var d osdDims
		if json.Unmarshal(raw, &d) == nil && d != c.osd {
			c.osd = d
			if c.islandBlur {
				go c.resendIslandBlur()
			}
			if cb := c.OnOSD; cb != nil {
				go cb(int(d.W), int(d.H))
			}
			if c.ownText {
				go c.drawOwnText(c.ownLine)
			}
		}
		return
	case "video-target-params":
		var tp struct {
			Gamma   string  `json:"gamma"`
			MaxLuma float64 `json:"max-luma"`
			SigPeak float64 `json:"sig-peak"`
		}
		if json.Unmarshal(raw, &tp) == nil && tp.Gamma != "" {
			peak := tp.MaxLuma
			if peak <= 0 && tp.SigPeak > 0 {
				peak = tp.SigPeak * 203
			}
			g := strings.ToLower(tp.Gamma)
			if g != "pq" && g != "hlg" {
				peak = 203 // an SDR display: its white is the reference white
			}
			if g != c.targetGamma || peak != c.targetPeak {
				c.targetGamma, c.targetPeak = g, peak
				s.TargetHDR = g == "pq" || g == "hlg"
				s.TargetPeak = peak
				// Picture subtitles' brightness depends on the output's peak.
				go c.send("set_property", "image-subs-hdr-peak", imageSubPeak(c.subStyle, peak))
				go c.send("set_property", "sub-color", dimColor(subColor(c.subStyle.TextColor, "#FFFFFF"), textDim(c.subStyle, peak)))
				go c.applyTone()
				go c.syncAnalysisParams()
				c.dirty = true
			}
		}
		// mpv reports this every frame (its "par" is NaN, which never
		// equals itself), and a layout push per frame re-rendered both
		// player pages ~17 times a second: only a real change counts.
		return
	}
	switch name {
	case "time-pos", "demuxer-cache-state", "estimated-vf-fps", "video-bitrate", "container-fps", "cache-speed":
		c.fastDirty = true
	default:
		c.dirty = true
	}
}

func hdrFormatOf(dovi int, transfer string, hdr10Plus bool) string {
	t := strings.ToLower(transfer)
	switch {
	case dovi == 0 && hdr10Plus && strings.Contains(t, "pq"):
		return "HDR10+"
	case dovi == 7:
		return "DV P7"
	case dovi == 8:
		return "DV P8"
	case dovi == 5:
		return "DV P5"
	case dovi > 0:
		return fmt.Sprintf("DV P%d", dovi)
	case strings.Contains(t, "pq"):
		return "HDR10"
	case strings.Contains(t, "hlg"):
		return "HLG"
	case t == "":
		return ""
	default:
		return "SDR"
	}
}

func (c *Controller) conn() *cmdConn {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cmdc
}

func (c *Controller) send(args ...any) error {
	_, err := c.conn().call(2*time.Second, args...)
	return err
}

func (c *Controller) thumbnailer() (*thumbnailer, string, float64) {
	c.mu.Lock()
	if c.thumbs == nil && c.mpvExe != "" {
		c.thumbs = newThumbnailer(c.mpvExe)
	}
	if c.currentReq.BlurayMenu || strings.HasPrefix(c.currentReq.Path, "edl://") || strings.HasPrefix(c.currentReq.Path, "bd://") {
		c.mu.Unlock()
		return nil, "", 0
	}
	t, path, dur, ipt := c.thumbs, c.currentReq.Path, c.snap.Duration, c.snap.DoviProfile == 5
	c.mu.Unlock()
	if t != nil {
		t.setIPT(ipt)
	}
	return t, path, dur
}

// Thumbnail returns a small JPEG of the playing file near sec, for the
// scrub preview.
func (c *Controller) Thumbnail(sec float64) ([]byte, error) {
	t, path, dur := c.thumbnailer()
	if t == nil || path == "" {
		return nil, errors.New(i18n.T("mpv.err.noPreview"))
	}
	return t.Frame(path, sec, dur)
}

// ThumbnailNear returns an already made preview frame close to sec, or nil.
func (c *Controller) ThumbnailNear(sec float64) []byte {
	t, path, dur := c.thumbnailer()
	if t == nil || path == "" {
		return nil
	}
	return t.Near(path, sec, dur)
}

// WarmThumbnails prepares the scrub preview of the playing file.
func (c *Controller) WarmThumbnails() {
	t, path, dur := c.thumbnailer()
	if t != nil && path != "" {
		t.Warm(path, dur)
	}
}

// RawCommand runs any mpv IPC command and returns its reply (debug tooling).
func (c *Controller) RawCommand(args ...any) (json.RawMessage, error) {
	return c.conn().call(3*time.Second, args...)
}

func (c *Controller) SetPause(paused bool) error { return c.send("set_property", "pause", paused) }

// SetLogo gives the playing title a logo found after it started, when the
// same item is still playing and has none yet. It reports whether it did.
func (c *Controller) SetLogo(mediaID, logoURL string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if logoURL == "" || mediaID == "" || c.snap.MediaID != mediaID || c.snap.LogoURL != "" {
		return false
	}
	c.snap.LogoURL = logoURL
	c.currentReq.LogoURL = logoURL
	c.dirty = true
	return true
}

// TogglePause plays or pauses; at the end of a file (mpv holds the last
// frame, and "cycle pause" would just stay there) it plays from the start.
func (c *Controller) TogglePause() error {
	c.mu.Lock()
	eof := c.snap.EOF
	c.mu.Unlock()
	if eof {
		if err := c.send("seek", 0, "absolute+exact"); err != nil {
			return err
		}
		return c.send("set_property", "pause", false)
	}
	return c.send("cycle", "pause")
}

// Seek moves the playhead. mode: "absolute", "relative", "absolute-percent";
// fast keyframe seeks are used while scrubbing.
func (c *Controller) Seek(sec float64, relative bool) error {
	mode := "absolute+exact"
	if relative {
		mode = "relative+exact"
	}
	return c.send("seek", sec, mode)
}

// SeekKeyframe jumps to the next keyframe (dir > 0) or the previous one.
// Forward, a short relative keyframe seek lands on the keyframe past it.
// Backward, a seek just behind the playhead lands on the keyframe the
// picture came from: while playing the playhead is past it again by the
// next press, so presses would stay there. The jump steps from the keyframe
// the last one landed on, to the one before it.
func (c *Controller) SeekKeyframe(dir int) error {
	if dir > 0 {
		return c.send("seek", 0.3, "relative+keyframes")
	}
	cc := c.conn()
	if cc == nil {
		return errors.New(i18n.T("mpv.err.notRunning"))
	}
	raw, err := cc.call(time.Second, "get_property", "time-pos")
	if err != nil {
		return c.send("seek", -0.3, "relative+keyframes")
	}
	var pos float64
	if json.Unmarshal(raw, &pos) != nil {
		return c.send("seek", -0.3, "relative+keyframes")
	}
	base := pos
	c.mu.Lock()
	if !c.kfAt.IsZero() && time.Since(c.kfAt) < 4*time.Second && pos >= c.kfLast-0.05 && pos-c.kfLast < 1.2 {
		base = c.kfLast
	}
	c.kfPending = true
	c.mu.Unlock()
	// Relative, so mpv searches backward (keyframe at or before the target).
	return c.send("seek", math.Max(0, base-0.25)-pos-0.001, "relative+keyframes")
}

// noteKeyframeLanding records where a backward keyframe jump landed.
func (c *Controller) noteKeyframeLanding() {
	cc := c.conn()
	if cc == nil {
		return
	}
	raw, err := cc.call(time.Second, "get_property", "time-pos")
	var pos float64
	if err != nil || json.Unmarshal(raw, &pos) != nil {
		return
	}
	c.mu.Lock()
	c.kfLast, c.kfAt = pos, time.Now()
	c.mu.Unlock()
}

func (c *Controller) SeekFast(sec float64) error {
	return c.send("seek", sec, "absolute+keyframes")
}

// MuteNextLaunch makes the next file start muted (no sound before the
// agent API's muted play could reach mpv); false withdraws it.
func (c *Controller) MuteNextLaunch(on bool) { c.muteNext.Store(on) }

func (c *Controller) SetVolume(vol float64, muted bool) error {
	_ = c.send("set_property", "volume", vol)
	return c.send("set_property", "mute", muted)
}

func (c *Controller) SetSpeed(speed float64) error { return c.send("set_property", "speed", speed) }

// SetReverse plays backward (or forward again). mpv decodes backward from
// its cache, so it needs the demuxer cache, which is on.
func (c *Controller) SetReverse(on bool) error {
	dir := "forward"
	if on {
		dir = "backward"
	}
	if err := c.send("set_property", "play-direction", dir); err != nil {
		return err
	}
	// Set here as well as observed: the pages must never keep showing the
	// old direction (the old play-dir alias was never reported at all), or
	// the pages would keep showing forward and the switch never turn off.
	c.mu.Lock()
	c.snap.Reverse = on
	c.dirty = true
	c.mu.Unlock()
	return nil
}

func (c *Controller) SetTrack(kind string, id int) error {
	prop := "aid"
	switch kind {
	case "sub":
		prop = "sid"
	case "sub2":
		prop = "secondary-sid"
	}
	if id <= 0 {
		return c.send("set_property", prop, "no")
	}
	return c.send("set_property", prop, id)
}

// RemoveSubtitlesIn takes away the external subtitles whose files are in dir.
func (c *Controller) RemoveSubtitlesIn(dir string) {
	c.mu.Lock()
	var ids []int
	for _, t := range c.snap.Tracks {
		if rel, err := filepath.Rel(dir, filepath.FromSlash(t.ExternalFile)); t.Type == "sub" && t.External && t.ExternalFile != "" && err == nil && filepath.IsLocal(rel) {
			ids = append(ids, t.ID)
		}
	}
	c.mu.Unlock()
	for _, id := range ids {
		_ = c.send("sub-remove", id)
	}
}

func (c *Controller) AddSubtitle(subPath string) error {
	ext := strings.ToLower(filepath.Ext(subPath))
	if ext == ".ass" || ext == ".ssa" {
		if dir, matches := c.fonts.StageForVideo(subPath); len(matches) > 0 {
			c.mu.Lock()
			c.snap.MatchedFonts = matches
			c.dirty = true
			c.mu.Unlock()
			if dir != "" {
				_ = c.send("set_property", "sub-fonts-dir", dir)
			}
		}
	}
	return c.send("sub-add", subPath, "select")
}

// selectedSubIsASS reports whether the selected subtitle track is styled
// ASS (or SSA). Call with c.mu held.
func (c *Controller) selectedSubIsASS() bool {
	for _, t := range c.snap.Tracks {
		if t.Type == "sub" && t.Selected {
			return t.Codec == "ass" || t.Codec == "ssa"
		}
	}
	return false
}

func (c *Controller) SetAudioOptions(device string, passthrough bool, delayMs int) error {
	c.mu.Lock()
	c.passthrough = passthrough
	c.dirty = true
	c.mu.Unlock()
	if device != "" {
		_ = c.send("set_property", "audio-device", device)
	}
	if passthrough {
		c.setLevelFilter(false)
		codecs := "ac3,eac3,dts,dts-hd,truehd"
		if runtime.GOOS == "darwin" {
			codecs = "ac3,eac3,dts"
		}
		_ = c.send("set_property", "audio-spdif", codecs)
	} else {
		_ = c.send("set_property", "audio-spdif", "")
		c.setLevelFilter(true)
	}
	return c.send("set_property", "audio-delay", float64(delayMs)/1000.0)
}

// IslandBlur says where mpv blurs the picture under the full-screen
// islands. Mode: "show", "hide" (the islands faded out; the shader stays
// loaded) or "off" (windowed: the shader goes, so it costs nothing). Rects
// are x, y, w, h, radius (0..1 of the output) and strength (0..1, a card
// fading in or out) each; Title is the soft
// region behind the title: x, y, w, h, feather. Level (0..1) fades it all,
// in step with the bars. Seq orders calls that may arrive out of order.
// Floats is how many of the first rectangles float over the picture (a
// card or menu a button opened, the statistics, a prompt) rather than
// being islands: HDR 分析's panels make room for the islands only.
type IslandBlur struct {
	Mode   string    `json:"mode"`
	Rects  []float64 `json:"rects"`
	Title  []float64 `json:"title"`
	Level  float64   `json:"level"`
	Floats int       `json:"floats"`
	Seq    float64   `json:"seq"`
}

func (c *Controller) SetIslandBlur(b IslandBlur) error {
	c.blurMu.Lock()
	defer c.blurMu.Unlock()
	if b.Seq > 0 && b.Seq < c.blurSeq {
		return nil
	}
	c.blurSeq = b.Seq
	c.mu.Lock()
	// The shader stays loaded (no pipeline rebuild on going full screen or
	// back): "off" only turns it down to nothing.
	c.islandBlur = b.Mode != "off"
	c.lastBlur = b
	osd := c.osd
	c.mu.Unlock()
	return c.sendIslandBlur(b, osd)
}

// ResetIslandBlur turns the blur off as the window enters or leaves full
// screen, and drops every request made before (their sequence numbers are
// page clocks in ms): a page's late request for the old layout's islands
// left blurred patches on the picture ("residual shadows").
func (c *Controller) ResetIslandBlur() {
	c.blurMu.Lock()
	defer c.blurMu.Unlock()
	if now := float64(time.Now().UnixMilli()); now > c.blurSeq {
		c.blurSeq = now
	}
	c.mu.Lock()
	c.islandBlur = false
	c.lastBlur = IslandBlur{Mode: "off"}
	osd := c.osd
	c.mu.Unlock()
	_ = c.sendIslandBlur(IslandBlur{Mode: "off"}, osd)
}

// resendIslandBlur re-sends the last blur after the picture moved inside
// the window (resize, aspect change, another file's shape).
func (c *Controller) resendIslandBlur() {
	c.blurMu.Lock()
	defer c.blurMu.Unlock()
	c.mu.Lock()
	b, osd, on := c.lastBlur, c.osd, c.islandBlur
	c.mu.Unlock()
	if on {
		_ = c.sendIslandBlur(b, osd)
	}
}

// sendIslandBlur hands the rectangles to the shader. The page measures them
// against the whole window, but an OUTPUT hook only sees the picture, which
// sits inside the window with bars around it when the shapes differ (a
// 2.39:1 film on a 16:9 screen): window fractions are moved onto the
// picture, or the blur lands beside the islands.
func (c *Controller) sendIslandBlur(b IslandBlur, osd osdDims) error {
	level := 0.0
	if b.Mode == "show" {
		level = math.Max(0, math.Min(1, b.Level))
	}
	sx, ox, sy, oy, sr := 1.0, 0.0, 1.0, 0.0, 1.0
	if pw, ph := osd.W-osd.ML-osd.MR, osd.H-osd.MT-osd.MB; osd.W > 0 && osd.H > 0 && pw > 1 && ph > 1 {
		sx, ox = osd.W/pw, osd.ML/pw
		sy, oy = osd.H/ph, osd.MT/ph
		sr = sy
	}
	opts := map[string]string{"ibOn": fmt.Sprintf("%.3f", level)}
	put := func(prefix string, vals []float64, names []string, off int) {
		for k, name := range names {
			v := 0.0
			if off+k < len(vals) {
				v = vals[off+k]
				switch k {
				case 0:
					v = v*sx - ox
				case 1:
					v = v*sy - oy
				case 2:
					v *= sx
				case 3:
					v *= sy
				case 4:
					v *= sr
				}
			}
			opts[prefix+name] = fmt.Sprintf("%.5f", v)
		}
	}
	for i := 0; i < shaders.IslandRects; i++ {
		put(fmt.Sprintf("ib%d", i), b.Rects, []string{"x", "y", "w", "h", "r", "a"}, i*shaders.IslandStride)
	}
	put("ibT", b.Title, []string{"x", "y", "w", "h", "f"}, 0)
	// HDR 分析's panels keep clear of the bars: the room from the picture's
	// top to the lowest island of the top half, and from the highest island
	// of the bottom half to its bottom (kept while the bars fade out, so
	// the panels don't jump with them; none windowed). What floats (a
	// card or menu, the statistics, a prompt) comes first and is left out:
	// the panels stay put while it opens and closes. occT and occB are the
	// same room for everything blurred, floats included.
	padT, padB, occT, occB := 0.0, 0.0, 0.0, 0.0
	if b.Mode != "off" {
		edges := func(x, y, w, h float64, island bool) {
			if w <= 0 || h <= 0 {
				return
			}
			top, bot := y*sy-oy, (y+h)*sy-oy
			if (top+bot)/2 < 0.5 {
				occT = math.Max(occT, bot)
				if island {
					padT = math.Max(padT, bot)
				}
			} else {
				occB = math.Max(occB, 1-top)
				if island {
					padB = math.Max(padB, 1-top)
				}
			}
		}
		floats := max(b.Floats, 0) * shaders.IslandStride
		for i := 0; i+4 <= len(b.Rects); i += shaders.IslandStride {
			edges(b.Rects[i], b.Rects[i+1], b.Rects[i+2], b.Rects[i+3], i >= floats)
		}
		if len(b.Title) >= 4 {
			edges(b.Title[0], b.Title[1], b.Title[2], b.Title[3], true)
		}
	}
	opts["haPadT"] = fmt.Sprintf("%.4f", math.Max(0, math.Min(0.4, padT)))
	opts["haPadB"] = fmt.Sprintf("%.4f", math.Max(0, math.Min(0.4, padB)))
	// The rows between the top islands and floats (and the title's soft
	// edge) and the bottom ones have nothing to blur: the shader returns
	// at once there instead of testing every rectangle (with the bars up
	// the pass cost 2.5 ms a frame at 4K on an 880M).
	skip0, skip1 := 0.0, 0.0
	if b.Mode == "show" {
		feather := 0.0
		if len(b.Title) >= 5 {
			feather = b.Title[4] * sr
		}
		skip0, skip1 = occT+feather+0.004, 1-occB-0.004
		if skip0 >= skip1 {
			skip0, skip1 = 0, 0
		}
	}
	opts["ibS0"] = fmt.Sprintf("%.4f", skip0)
	opts["ibS1"] = fmt.Sprintf("%.4f", skip1)
	return c.setShaderOpts(opts)
}

// SetAspect sets how the picture fills the window: "fit" (whole picture,
// bars where needed), "fill" (fills, cropping the edges), "stretch",
// "original" (pixel for pixel), or a ratio such as "16:9" forced onto it.
func (c *Controller) SetAspect(mode string) error {
	keep, panscan, override, unscaled := "yes", 0.0, "no", "no"
	switch mode {
	case "fill":
		panscan = 1.0
	case "stretch":
		keep = "no"
	case "original":
		unscaled = "downscale-big"
	case "16:9", "4:3", "21:9", "2.35:1", "2.39:1", "1.85:1", "1:1":
		override = mode
	default:
		mode = "fit"
	}
	c.mu.Lock()
	c.aspectMode = mode
	c.dirty = true
	c.mu.Unlock()
	_ = c.send("set_property", "keepaspect", keep)
	_ = c.send("set_property", "video-aspect-override", override)
	_ = c.send("set_property", "video-unscaled", unscaled)
	return c.send("set_property", "panscan", panscan)
}

func (c *Controller) SetAnalysisMode(mode string) error {
	c.mu.Lock()
	c.analysisMode = mode
	c.mu.Unlock()
	c.syncShaders()
	return nil
}

func (c *Controller) ToggleOsdStats() error {
	return c.send("script-binding", "stats/display-stats-toggle")
}

func (c *Controller) ToggleFullscreen() error { return c.send("cycle", "fullscreen") }

func (c *Controller) OpenBlurayMenu() error { return c.send("discnav", "menu") }

// DiscNav sends a Blu-ray menu navigation command to mpv. For "mouse-move" and
// "mouse-click", nx and ny are 0..1 coordinates in the picture viewport; they
// are mapped onto the source video frame accounting for letterbox/pillarbox bars.
func (c *Controller) DiscNav(action string, nx, ny float64) error {
	switch action {
	case "mouse-move", "mouse-click":
		vx, vy := nx, ny
		c.mu.Lock()
		osd := c.osd
		c.mu.Unlock()
		if pw, ph := osd.W-osd.ML-osd.MR, osd.H-osd.MT-osd.MB; osd.W > 0 && osd.H > 0 && pw > 1 && ph > 1 {
			vx = (nx*osd.W - osd.ML) / pw
			vy = (ny*osd.H - osd.MT) / ph
		}
		vx = math.Max(0, math.Min(1, vx))
		vy = math.Max(0, math.Min(1, vy))
		if action == "mouse-click" {
			c.notePick()
		}
		return c.send("discnav", action, vx, vy)
	case "select":
		c.notePick()
		return c.send("discnav", action)
	case "up", "down", "left", "right", "prev",
		"menu", "title-menu", "popup", "audio-menu", "sub-menu", "angle-menu", "up-menu",
		"red", "green", "yellow", "blue":
		return c.send("discnav", action)
	default:
		return errors.New(i18n.T("mpv.err.badDiscNav", action))
	}
}

func indexDiscStreams(streams []DiscStreamMeta) map[int]DiscStreamMeta {
	if len(streams) == 0 {
		return nil
	}
	m := make(map[int]DiscStreamMeta, len(streams))
	for _, s := range streams {
		if s.PID >= 0 {
			m[s.PID] = s
		}
	}
	return m
}

func mergeEnv(base, extra []string) []string {
	if len(extra) == 0 {
		return base
	}
	override := make(map[string]bool, len(extra))
	for _, kv := range extra {
		if k, _, ok := strings.Cut(kv, "="); ok {
			override[strings.ToUpper(k)] = true
		}
	}
	out := make([]string, 0, len(base)+len(extra))
	for _, kv := range base {
		if k, _, ok := strings.Cut(kv, "="); ok && override[strings.ToUpper(k)] {
			continue
		}
		out = append(out, kv)
	}
	return append(out, extra...)
}

// selectPreferredDiscTracks applies the user's preferred audio/subtitle languages
// for BDMV direct/EDL playback, where mpv's --alang/--slang cannot match raw
// .m2ts tracks lacking container language tags.
func (c *Controller) selectPreferredDiscTracks(tracks []TrackInfo) {
	if c.store == nil {
		return
	}
	st := c.store.Snapshot()
	pick := func(kind string, codes []string) int {
		if len(codes) == 0 || codes[0] == "orig" {
			return 0
		}
		tags := strings.Split(langList(codes), ",")
		// In MPLS, Chinese is always ISO 639-2 "chi" or "zho".
		wantChi := false
		for _, code := range codes {
			if code == "orig" {
				break
			}
			if code == "zh-Hans" || code == "zh-Hant" {
				wantChi = true
			}
		}
		if wantChi {
			tags = append(tags, "chi", "zho")
		}
		for _, want := range tags {
			want = strings.ToLower(strings.TrimSpace(want))
			if want == "" {
				continue
			}
			for _, t := range tracks {
				if t.Type == kind && strings.EqualFold(t.Lang, want) {
					return t.ID
				}
			}
		}
		return 0
	}
	// Handed over from the disc's menu: the audio the menu had chosen.
	c.mu.Lock()
	pid := c.currentReq.PreferAudioPID
	c.mu.Unlock()
	if pid > 0 {
		for _, t := range tracks {
			if t.Type == "audio" && t.SrcID == pid {
				_ = c.SetTrack("audio", t.ID)
				pid = -1
				break
			}
		}
	}
	if pid >= 0 {
		if aid := pick("audio", st.Settings.AudioLangs); aid > 0 {
			_ = c.SetTrack("audio", aid)
		}
	}
	if sid := pick("sub", st.Settings.SubLangs); sid > 0 {
		_ = c.SetTrack("sub", sid)
	}
}

func (c *Controller) SetChapter(index int) error { return c.send("set_property", "chapter", index) }

// Screenshot saves the current frame (with subtitles) to dir and returns
// the path.
// ScreenshotTo saves the current frame (with subtitles) as path. A 4K PNG
// takes a while to encode, hence the long wait.
func (c *Controller) ScreenshotTo(path string) error {
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	cc := c.conn()
	if cc == nil {
		return errNotConnected
	}
	_, err := cc.call(15*time.Second, "screenshot-to-file", path, "subtitles")
	return err
}

func (c *Controller) Screenshot(dir string) (string, error) {
	_ = os.MkdirAll(dir, 0o755)
	name := filepath.Join(dir, "MyPlayerGO-"+time.Now().Format("20060102-150405")+".png")
	return name, c.send("screenshot-to-file", name, "subtitles")
}
