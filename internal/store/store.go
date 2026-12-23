package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
)

type MountServer struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Remark   string `json:"remark,omitempty"`
	Protocol string `json:"protocol"`
	// Scheme is http or https (WebDAV, Jellyfin, Emby), or ftps for FTP
	// with explicit TLS.
	Scheme string `json:"scheme,omitempty"`
	Host   string `json:"host"`
	// Port 0 means the protocol's default.
	Port int `json:"port,omitempty"`
	// Path is the share[/folder] (SMB), the WebDAV path, the media server's
	// base path, the NFS export, or the SFTP/FTP folder.
	Path string `json:"path,omitempty"`
	// Address is the endpoint in one line, kept for display and for state
	// files of earlier versions (migrated into the fields above on load).
	Address  string `json:"address"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	// PrivateKey (SFTP) is a pasted private key or the path of a key file,
	// KeyPassphrase its passphrase. Secrets, handled as Password is.
	PrivateKey    string `json:"privateKey,omitempty"`
	KeyPassphrase string `json:"keyPassphrase,omitempty"`
	// HostKey is the SFTP server's host key fingerprint (SHA256:…),
	// remembered on first connection; a different key is refused.
	HostKey string `json:"hostKey,omitempty"`
	// UID and GID are the NFS AUTH_UNIX identity; MountPort is where the
	// MOUNT service listens (0: ask the portmapper).
	UID           int  `json:"uid,omitempty"`
	GID           int  `json:"gid,omitempty"`
	MountPort     int  `json:"mountPort,omitempty"`
	SkipTLSVerify bool `json:"skipTlsVerify,omitempty"`
	// UserAgent is what the app and mpv call themselves to an HTTP server
	// (WebDAV, Jellyfin, Emby, Plex); empty for their own names.
	UserAgent     string `json:"userAgent,omitempty"`
	Pinned        bool   `json:"pinned"`
	Status        string `json:"status"`
	ItemCount     int    `json:"itemCount"`
	LatencyMs     int    `json:"latencyMs"`
	LastError     string `json:"lastError,omitempty"`
	IdentityLabel string `json:"identityLabel,omitempty"`
	// LibraryPaths are the folders of the server indexed into the home
	// page; empty means the configured root (or nothing, for an SMB server
	// without a share, whose root is just a list of shares).
	LibraryPaths []string `json:"libraryPaths,omitempty"`
	// NeedsLogin: the server came from the account's sync, which never
	// carries credentials; the user still has to enter them on this PC.
	NeedsLogin bool `json:"needsLogin,omitempty"`
}

type FolderShortcut struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	SourceLabel string `json:"sourceLabel"`
	Path        string `json:"path"`
	ItemCount   int    `json:"itemCount"`
}

type FontFolder struct {
	ID        string   `json:"id"`
	Path      string   `json:"path"`
	Enabled   bool     `json:"enabled"`
	Recursive bool     `json:"recursive"`
	FontCount int      `json:"fontCount"`
	Status    string   `json:"status"`
	Families  []string `json:"families"`
}

type ExtensionItem struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Category  string `json:"category"`
	Version   string `json:"version"`
	Size      string `json:"size"`
	Author    string `json:"author"`
	Installed bool   `json:"installed"`
	Enabled   bool   `json:"enabled"`
	Tag       string `json:"tag"`
	// Kind is "builtin" (part of the app: a switch only) or "download"
	// (fetched on request, can be removed); empty for the older entries.
	Kind string `json:"kind,omitempty"`
	// Outdated: the installed copy doesn't fit this build (HDR 分析's
	// shader of another ABI) and isn't used until it is updated.
	Outdated bool `json:"outdated,omitempty"`
	// Enhance holds the parts of 画面增强 (ext-enhance); nil elsewhere.
	Enhance *EnhanceFeatures `json:"enhance,omitempty"`
}

// EnhanceFeatures are 画面增强's switches. A part works only while the
// extension itself is on too; Anime4K also needs its download in place
// (Anime4KInstalled follows the disk).
type EnhanceFeatures struct {
	Anime4K          bool `json:"anime4k"`
	Anime4KInstalled bool `json:"anime4kInstalled"`
	SdrToHdr         bool `json:"sdrToHdr"`
	HdrToSdr         bool `json:"hdrToSdr"`
	Interp           bool `json:"interp"` // 插帧
	RTX              bool `json:"rtx"`
}

// EnhanceExtensionID is 画面增强, which replaced the four entries of
// schema 12 in schema 13.
const EnhanceExtensionID = "ext-enhance"

// EnhanceExtension is the 画面增强 entry with its defaults (a download:
// whether it is installed follows the disk).
func EnhanceExtension() ExtensionItem {
	return ExtensionItem{
		ID: EnhanceExtensionID, Name: "画面增强", Category: "quality", Version: "1.0", Size: "0.3 MB", Author: "Anime4K / libplacebo / NVIDIA", Installed: false, Enabled: true, Tag: "超分 / HDR", Kind: "download",
		Enhance: &EnhanceFeatures{Anime4K: true, SdrToHdr: true, HdrToSdr: true, Interp: true, RTX: true},
	}
}

// enhanceExtensions are the 画质增强 entries of schema 12 (merged by 13).
func enhanceExtensions() []ExtensionItem {
	return []ExtensionItem{
		{ID: "ext-anime4k", Name: "Anime4K 动漫超分", Category: "shader", Version: "4.0.1", Size: "0.8 MB", Author: "bloc97 (MIT)", Installed: false, Enabled: true, Tag: "GLSL", Kind: "download"},
		{ID: "ext-sdr2hdr", Name: "SDR 转 HDR", Category: "enhance", Version: "1.0.0", Size: "内置", Author: "libplacebo", Installed: true, Enabled: true, Tag: "逆色调映射", Kind: "builtin"},
		{ID: "ext-hdr2sdr", Name: "HDR 转 SDR 调整", Category: "enhance", Version: "1.0.0", Size: "内置", Author: "libplacebo", Installed: true, Enabled: true, Tag: "色调映射", Kind: "builtin"},
		{ID: "ext-rtx", Name: "NVIDIA 超分辨率 / RTX HDR", Category: "enhance", Version: "1.0.0", Size: "内置", Author: "NVIDIA / Intel", Installed: true, Enabled: true, Tag: "d3d11vpp", Kind: "builtin"},
	}
}

type LocalProfile struct {
	ID string `json:"id"`
	// Username (用户名) is the account's identity: chosen when it is made,
	// unique in its sync folder, part of its sync file's name, never
	// changed afterwards. Name is the 显示名称, shown everywhere and
	// editable (and synced) at any time.
	Username string `json:"username,omitempty"`
	Name     string `json:"name"`
	Initials string `json:"initials"`
	// Signature (自定义签名) is an optional short line shown under the name
	// instead of the sync status (synced).
	Signature string `json:"signature,omitempty"`
	// Emoji is the avatar when there is no picture; Avatar is a picture as
	// a data URL (small: the editor scales it down).
	Emoji  string `json:"emoji,omitempty"`
	Avatar string `json:"avatar,omitempty"`
	// SyncEnabled makes it a cloud account (云端账户, synced through the
	// WebDAV folder below); off, a local one (本地账户).
	SyncEnabled bool `json:"syncEnabled"`
	// SyncTarget is the WebDAV folder synced to, in one line (display).
	SyncTarget string `json:"syncTarget"`
	LastSynced string `json:"lastSynced"`
	// The WebDAV server the account syncs through.
	SyncScheme   string `json:"syncScheme,omitempty"`
	SyncHost     string `json:"syncHost,omitempty"`
	SyncPort     int    `json:"syncPort,omitempty"`
	SyncPath     string `json:"syncPath,omitempty"`
	SyncUser     string `json:"syncUser,omitempty"`
	SyncPassword string `json:"syncPassword,omitempty"`
	SyncSkipTLS  bool   `json:"syncSkipTls,omitempty"`
	// Or a folder on one of the account's own servers (any that can hold
	// files: WebDAV, SMB, SFTP, NFS, FTP): the server's ID on this PC and
	// the folder as browsing names it. Set, it replaces the fields above.
	// Not synced: each PC reaches the folder through its own server entry.
	SyncServerID string `json:"syncServerId,omitempty"`
	SyncFolder   string `json:"syncFolder,omitempty"`
	// SyncID is the account's own ID in the sync folder (its file is
	// MyPlayerGO-<username>-<SyncID>.json); set when the account goes to
	// the cloud (a new one, or the one it was merged with).
	SyncID string `json:"syncId,omitempty"`
	// AutoSyncOff stops syncing on start, every few minutes and on quit.
	AutoSyncOff bool `json:"autoSyncOff,omitempty"`
	// SyncError is why the last sync failed ("" after one that worked).
	SyncError string `json:"syncError,omitempty"`
	// LoginRemote: the cloud account has an 账户密码 (its file carries the
	// servers' logins, encrypted with a key derived from it); LoginSync:
	// this PC holds that key (without it, this PC needs the password).
	// Both are set by the sync. The password itself is never kept.
	LoginSync   bool `json:"loginSync,omitempty"`
	LoginRemote bool `json:"loginRemote,omitempty"`
}

type HistoryEntry struct {
	MediaID     string  `json:"mediaId"`
	Title       string  `json:"title"`
	Path        string  `json:"path"`
	ServerID    string  `json:"serverId"`
	Container   string  `json:"container"`
	HdrFormat   string  `json:"hdrFormat"`
	DurationSec float64 `json:"durationSec"`
	PositionSec float64 `json:"positionSec"`
	PlayedAt    int64   `json:"playedAt"`
	IsRealFile  bool    `json:"isRealFile"`
	// RemoteID is the Jellyfin/Emby item, for its artwork.
	RemoteID string `json:"remoteId,omitempty"`
}

type SubtitleStyleSettings struct {
	FontSize         int     `json:"fontSize"`
	ScaleX           int     `json:"scaleX"`
	ScaleY           int     `json:"scaleY"`
	LetterSpacing    float64 `json:"letterSpacing"`
	VerticalPos      int     `json:"verticalPos"`
	OutlineWidth     float64 `json:"outlineWidth"`
	AssOverrideScope string  `json:"assOverrideScope"`
	DelayMs          int     `json:"delayMs"`
	// TextColor and OutlineColor are #rrggbb.
	TextColor    string `json:"textColor"`
	OutlineColor string `json:"outlineColor"`
	Bold         bool   `json:"bold"`
	Italic       bool   `json:"italic"`
	// Outline and Shadow switch the text subtitles' border and drop shadow
	// (OutlineWidth, ShadowOffset in mpv's scaled pixels).
	Outline      bool    `json:"outline"`
	Shadow       bool    `json:"shadow"`
	ShadowOffset float64 `json:"shadowOffset"`
	// GlobalScale (percent) sizes every subtitle, ASS and pictures too;
	// FontSize is the text subtitles' own size (mpv's sub-font-size).
	GlobalScale int `json:"globalScale"`
	// SecondaryPos places the second subtitle: "top" or "bottom" (just
	// above the main one).
	SecondaryPos string `json:"secondaryPos"`
	// FontFamily is the text subtitles' font ("" = the fallback font).
	FontFamily string `json:"fontFamily"`
	// Background draws a translucent box behind text subtitles;
	// BackgroundOpacity is its opacity in percent.
	Background        bool `json:"background"`
	BackgroundOpacity int  `json:"backgroundOpacity"`
	// SdrPeak keeps subtitles at SDR white (203 nits) on an HDR display, so
	// white text isn't driven to the display's peak.
	SdrPeak bool `json:"sdrPeak"`
	// SdrPeakLevel is how bright subtitles are while SdrPeak holds them
	// down, in percent of SDR white (0 = 100%): users who still find them
	// glaring dim them further.
	SdrPeakLevel int `json:"sdrPeakLevel,omitempty"`
	// PosDialogueOnly: the position moves dialogue only; picture subtitles
	// (PGS, often signs and forced lines) stay where the disc put them.
	PosDialogueOnly bool `json:"posDialogueOnly"`
}

type HdrToneMappingSettings struct {
	Algorithm string `json:"algorithm"`
	// TargetPeak is the display's peak in nits; 0 lets mpv decide ("auto").
	TargetPeak       int     `json:"targetPeak"`
	ComputePeak      bool    `json:"computePeak"`
	GamutMode        string  `json:"gamutMode"`
	ContrastRecovery float64 `json:"contrastRecovery"`
	SplitCompare     bool    `json:"splitCompare"`
	SplitPosition    int     `json:"splitPosition"`
	// ToneMode is the HDR look: "standard", "detail" (more highlight
	// detail), "bright" or "dynamic" (lifts dark scenes only).
	ToneMode string `json:"toneMode"`
	// ClipPeak (nits) is where the source's highlights are clipped before
	// mapping: 0 follows the display ("clip"), else 1000/2000/4000/10000.
	ClipPeak int `json:"clipPeak"`
	// Preset is the mapping preset these settings came from (an extension,
	// e.g. OLED 暗室): while it is installed, Algorithm, ContrastRecovery
	// and TargetPeak (on an HDR display) apply as it set them. "" for the
	// looks above, which use neither.
	Preset string `json:"preset,omitempty"`
}

type SoftwareSettings struct {
	Theme               string `json:"theme"`
	WindowFrameMode     string `json:"windowFrameMode"`
	Language            string `json:"language"`
	FileAssociation     bool   `json:"fileAssociation"`
	StandaloneOnOpen    bool   `json:"standaloneOnOpen"`
	PreferredAudioLang  string `json:"preferredAudioLang"`
	PreferredSubLang    string `json:"preferredSubLang"`
	AutoLoadExternalSub bool   `json:"autoLoadExternalSub"`
	HwdecMode           string `json:"hwdecMode"`
	RememberProgress    bool   `json:"rememberProgress"`
	FallbackFont        string `json:"fallbackFont"`
	CacheSizeMb         int    `json:"cacheSizeMb"`
	PrefetchThreads     int    `json:"prefetchThreads"`
	ScraperSource       string `json:"scraperSource"`
	WriteNfo            bool   `json:"writeNfo"`
	JavaHomePath        string `json:"javaHomePath"`
	// Accent is the accent colour: "graphite" (the default neutral ink),
	// a preset name, or a #rrggbb colour.
	Accent string `json:"accent"`
	// WindowMaterial is "solid" (drawn by the app, the same on every PC) or
	// "system" (Windows' translucent material, which follows its settings).
	WindowMaterial string `json:"windowMaterial"`
	// Motion is "full" or "reduced": the app's own choice, independent of
	// Windows' animation setting.
	Motion string `json:"motion"`
	// BlurOff turns every blur off (frosted panels become solid, the player
	// no longer blurs the picture under its islands): for slower PCs.
	BlurOff bool `json:"blurOff,omitempty"`
	// ScrubPreview shows a frame over the progress bar: "auto" (local files
	// only, no extra network traffic), "on" or "off".
	ScrubPreview string `json:"scrubPreview"`
	// FrameThumbs makes stills for files without artwork: "auto" (files on
	// this PC only), "on" or "off".
	FrameThumbs string `json:"frameThumbs"`
	// ShowNetSpeed keeps the network speed in the player's top bar.
	ShowNetSpeed bool `json:"showNetSpeed"`
	// HomeStyle picks the home page: "welcome", "library" or "media"
	// (media servers first).
	HomeStyle string `json:"homeStyle"`
	// HiddenTips are dismissed hint banners.
	HiddenTips []string `json:"hiddenTips"`
	// AccountEnabled shows the account (avatar, name, sync); off by default.
	AccountEnabled bool `json:"accountEnabled"`
	// Onboarding is the first-launch 引导 on this PC: "pending" (a fresh
	// data folder: show it), "done", or "" in files of earlier versions
	// (settled when the state opens: done, as they already have data).
	Onboarding string `json:"onboarding,omitempty"`
	// AudioLangs and SubLangs are the preferred track languages, in order
	// ("zh-Hans", "en"...; "orig" is the film's own language).
	AudioLangs []string `json:"audioLangs"`
	SubLangs   []string `json:"subLangs"`
	// SeekShortSec is the arrow keys' jump, SeekLongSec the buttons' and
	// J / L's. KeyframeSeek lands jumps on keyframes (instant, less exact).
	SeekShortSec int  `json:"seekShortSec"`
	SeekLongSec  int  `json:"seekLongSec"`
	KeyframeSeek bool `json:"keyframeSeek"`
	// SeekForwardSec and SeekBackSec are the jumps of 快进 and 快退 (the
	// buttons, the arrow keys, J and L), which replaced the two above.
	SeekForwardSec int `json:"seekForwardSec"`
	SeekBackSec    int `json:"seekBackSec"`
	// ScrapeEnabled matches films on the user's shares with TMDB (needs
	// TmdbKey, a v3 API key or a v4 read token).
	ScrapeEnabled bool   `json:"scrapeEnabled"`
	TmdbKey       string `json:"tmdbKey"`
	// CloseToTray keeps the app in the notification area when the library
	// window closes.
	CloseToTray bool `json:"closeToTray"`
	// ScrapeProviders are the enabled metadata sources, most trusted first:
	// "tmdb", "bangumi", "tvmaze", "itunes".
	ScrapeProviders []string `json:"scrapeProviders"`
	// ScreenshotButton shows the camera in the player's toolbar.
	ScreenshotButton bool `json:"screenshotButton"`
	// HideHdrSplash turns off the HDR format mark shown as an HDR film starts.
	HideHdrSplash bool `json:"hideHdrSplash"`
	// FullscreenHideChrome is when the player's bars hide in full screen:
	// "1", "2", "3" or "5" (seconds after the pointer stops), "never", or
	// "edge" (shown only while the pointer is near the top or bottom edge).
	// "" (files of earlier versions) is "3".
	FullscreenHideChrome string `json:"fullscreenHideChrome"`
	// TicketPromptOff stops the 观影票根 offered when a film is finished.
	TicketPromptOff bool `json:"ticketPromptOff,omitempty"`
	// 跳过片头/片尾 (episodes): SkipAutoIntro / SkipAutoOutro skip on their
	// own (after a short notice); SkipNext makes the outro's button play the
	// next episode. All off by default.
	SkipAutoIntro bool `json:"skipAutoIntro,omitempty"`
	SkipAutoOutro bool `json:"skipAutoOutro,omitempty"`
	SkipNext      bool `json:"skipNext,omitempty"`
	// Search: SearchIndexOff keeps no index of file names (no crawl either),
	// SearchExclude lists folder names / path words left out of it,
	// SearchOnlineOff hides the TMDB scope, SearchHistoryOff keeps no recent
	// searches.
	SearchIndexOff   bool     `json:"searchIndexOff"`
	SearchExclude    []string `json:"searchExclude"`
	SearchOnlineOff  bool     `json:"searchOnlineOff"`
	SearchHistoryOff bool     `json:"searchHistoryOff"`
	// MultiInstance: playing another file from the library while one plays
	// opens another player (its own process) instead of replacing it.
	MultiInstance bool `json:"multiInstance"`
	// ScreenshotMode: "clipboard", "saveas" (ask where) or "folder"
	// (straight into ScreenshotFolder). ScreenshotCopy also copies the
	// picture in the two saving modes.
	ScreenshotMode   string `json:"screenshotMode"`
	ScreenshotFolder string `json:"screenshotFolder"`
	ScreenshotCopy   bool   `json:"screenshotCopy"`
	// EndAction is what the player does when a file ends: "pause" (stay on
	// the last frame), "close" (close the player window) or "loop".
	EndAction string `json:"endAction"`
	// ShowScrapedTitle shows a matched film's title instead of the file's.
	ShowScrapedTitle bool `json:"showScrapedTitle"`
	// ScrapeAuto matches files as they are shown; off, files are matched
	// only when the user asks (a folder's 刮削 action, 重新刮削).
	ScrapeAuto bool `json:"scrapeAuto"`
	// ScrapeNFOOnline fills what an NFO next to a film lacks (artwork, cast,
	// story) from the network; off, the NFO is used as it is.
	ScrapeNFOOnline bool `json:"scrapeNfoOnline"`
	// ScrapeLanguage is the language of scraped titles and overviews
	// ("zh-CN", "zh-TW", "zh-HK", "en-US", "ja-JP", "ko-KR"; "" = zh-CN).
	// ScrapeRegion is the country whose release titles/dates are preferred
	// ("" = no preference).
	ScrapeLanguage string `json:"scrapeLanguage"`
	ScrapeRegion   string `json:"scrapeRegion"`
	// BlurayMenuEnabled opens BDMV folders and ISOs in interactive Blu-ray
	// menu mode (HDMV / BD-J) by default; off plays the main feature directly.
	BlurayMenuEnabled bool `json:"blurayMenuEnabled"`
	// 字幕翻译 (service/subtranslate.go): SubTransEngine is "" (Microsoft)
	// or "ai", an AI service of the user's: its protocol ("openai",
	// "openai-responses", "anthropic", "gemini"), address ("" = the
	// protocol's own), model and key. SubTransLang is the target language
	// ("" = zh-CN); SubTransBoth shows the original under the translation.
	SubTransEngine   string `json:"subTransEngine"`
	SubTransProtocol string `json:"subTransProtocol"`
	SubTransBaseURL  string `json:"subTransBaseUrl"`
	SubTransModel    string `json:"subTransModel"`
	SubTransKey      string `json:"subTransKey"`
	SubTransLang     string `json:"subTransLang"`
	SubTransBoth     bool   `json:"subTransBoth"`
	// 在线字幕 (service/onlinesubs.go): the sources not looked in (all are,
	// by default, those with a key once it is set) and the user's keys.
	SubFindOff []string `json:"subFindOff,omitempty"`
	AssrtKey   string   `json:"assrtKey,omitempty"`
	OpenSubKey string   `json:"openSubKey,omitempty"`
	// 弹幕 (service/danmaku.go): the server's address (its token is part of
	// it), whether it is switched off, and how the comments look.
	DanmakuServer string       `json:"danmakuServer,omitempty"`
	DanmakuOff    bool         `json:"danmakuOff,omitempty"`
	Danmaku       DanmakuStyle `json:"danmaku"`
	// DiscMenuKeep keeps a disc in its menu while the feature plays. By
	// default the feature, once chosen in the menu, is handed to direct
	// playback (Dolby Vision's enhancement layer, the app's subtitles and
	// timeline), and the menu is a button away.
	DiscMenuKeep bool `json:"discMenuKeep,omitempty"`
	// 关于 › 更新 (this computer's, not synced): UpdateCheckOff stops the
	// automatic checks (自动检查更新; the 检查更新 button still works),
	// UpdateCheckDays is how often they run (1, 3 or 7 days), and
	// UpdateDownloadOff stops downloading a newer version on its own
	// (自动下载更新, which needs the automatic checks).
	UpdateCheckOff    bool `json:"updateCheckOff,omitempty"`
	UpdateCheckDays   int  `json:"updateCheckDays"`
	UpdateDownloadOff bool `json:"updateDownloadOff,omitempty"`
	// ExtAutoUpdateOff stops installed extensions from updating themselves
	// (扩展插件 › 自动更新扩展; this computer's, not synced).
	ExtAutoUpdateOff bool `json:"extAutoUpdateOff,omitempty"`
	// 下载 (this computer's, not synced): DownloadDir is where downloads go
	// ("" = Videos\MyPlayerGO), DownloadConcurrency how many run at once
	// (1-3, 0 = 2), DownloadLimitMBps the speed limit (0 = none).
	// DownloadKeepWhilePlaying keeps them running while a remote source
	// plays (they pause by default); DownloadDeleteWatched deletes a
	// download once it has been watched to the end.
	DownloadDir              string `json:"downloadDir,omitempty"`
	DownloadConcurrency      int    `json:"downloadConcurrency,omitempty"`
	DownloadLimitMBps        int    `json:"downloadLimitMBps,omitempty"`
	DownloadKeepWhilePlaying bool   `json:"downloadKeepWhilePlaying,omitempty"`
	DownloadDeleteWatched    bool   `json:"downloadDeleteWatched,omitempty"`
}

// DanmakuStyle is how 弹幕 look. 0 is the default everywhere.
type DanmakuStyle struct {
	Size    int `json:"size,omitempty"`    // % of the normal size, 50-200 (100)
	Opacity int `json:"opacity,omitempty"` // %, 10-100 (80)
	Speed   int `json:"speed,omitempty"`   // %, 50-200 (100)
	Area    int `json:"area,omitempty"`    // % of the picture's height: 25, 50, 75, 100 (50)
	// What doesn't show: the flying ones, those at the top, at the bottom,
	// and any with one of these words.
	HideScroll bool     `json:"hideScroll,omitempty"`
	HideTop    bool     `json:"hideTop,omitempty"`
	HideBottom bool     `json:"hideBottom,omitempty"`
	Words      []string `json:"words,omitempty"`
}

// Normalized keeps every value in its range.
func (d DanmakuStyle) Normalized() DanmakuStyle {
	in := func(v, lo, hi int) int {
		if v == 0 {
			return 0
		}
		return min(hi, max(lo, v))
	}
	d.Size, d.Opacity, d.Speed = in(d.Size, 50, 200), in(d.Opacity, 10, 100), in(d.Speed, 50, 200)
	switch d.Area {
	case 25, 50, 75, 100:
	default:
		d.Area = 0
	}
	words := []string{}
	for _, w := range d.Words {
		if w = strings.TrimSpace(w); w != "" && !slices.Contains(words, w) && len(words) < 200 {
			words = append(words, w)
		}
	}
	d.Words = words
	return d
}

// DownloadLimitChoices are the speed limits offered (MB/s; 0 = none).
var DownloadLimitChoices = []int{0, 2, 5, 10, 20}

// UpdateCheckDayChoices are the 检查频率 choices; DefaultUpdateCheckDays
// is the default.
var UpdateCheckDayChoices = []int{1, 3, 7}

const DefaultUpdateCheckDays = 3

// FullscreenHideChoices are the 全屏时隐藏播放器界面 choices;
// DefaultFullscreenHideChrome is the default.
var FullscreenHideChoices = []string{"never", "1", "2", "3", "5", "edge"}

const DefaultFullscreenHideChrome = "3"

// DefaultScrapeProviders is every source, in the default order.
var DefaultScrapeProviders = []string{"tmdb", "bangumi", "tvmaze", "itunes"}

type State struct {
	Servers              []MountServer          `json:"servers"`
	Shortcuts            []FolderShortcut       `json:"shortcuts"`
	FontFolders          []FontFolder           `json:"fontFolders"`
	Extensions           []ExtensionItem        `json:"extensions"`
	Profiles             []LocalProfile         `json:"profiles"`
	ActiveProfileID      string                 `json:"activeProfileId"`
	FavoriteIDs          []string               `json:"favoriteIds"`
	History              []HistoryEntry         `json:"history"`
	Settings             SoftwareSettings       `json:"settings"`
	DefaultSubtitleStyle SubtitleStyleSettings  `json:"defaultSubtitleStyle"`
	DefaultHdrMap        HdrToneMappingSettings `json:"defaultHdrMap"`
	SchemaVersion        int                    `json:"schemaVersion"`
	// Pins are folders the user pinned to the sidebar (servers have their
	// own Pinned flag).
	Pins []SidebarPin `json:"pins"`
	// SidebarOrder is the order of the sidebar's pinned servers and folders
	// ("server:<id>", "pin:<id>", "shortcut:<id>"; the sidebar's own keys).
	// Items it doesn't name come after the ones it does, in their lists'
	// order. The 媒体服务器 page keeps its own order.
	SidebarOrder []string `json:"sidebarOrder"`
	// MSFavorites are the favourites of media servers that keep none
	// themselves (Plex), as "<serverID>|<item id>".
	MSFavorites []string `json:"msFavorites,omitempty"`
	// Watched are the media IDs of the files watched (watched.go).
	Watched []string `json:"watched"`
}

// SidebarPin is a folder of a server (or local shortcut) in the sidebar.
type SidebarPin struct {
	ID       string `json:"id"`
	ServerID string `json:"serverId"`
	// Kind is "server" (ServerID is a server) or "shortcut" (a local folder).
	Kind string `json:"kind"`
	Path string `json:"path"`
	Name string `json:"name"`
}

// MigrateServer fills the structured endpoint fields of servers saved by
// earlier versions (only Address); package vfs, which knows the address
// formats, sets it.
var MigrateServer func(*MountServer)

type Manager struct {
	mu           sync.RWMutex
	PortableRoot string
	DataDir      string
	StatePath    string
	state        State
	// ReadOnly: an extra player process (multiple players allowed) reads
	// the state but never writes it, so it can't undo what the main
	// process saves.
	ReadOnly bool
	// OnHistory, set in a read-only store, gets every history upsert (an
	// extra player hands them to the main process).
	OnHistory func(HistoryEntry)
	// OnUpdate, set in a read-only store, gets the state before and after
	// every Update (an extra player hands its settings to the main process).
	OnUpdate func(before, after State)
	// legacy: the data is one state file (accounts.go: moving it into
	// accounts failed, or a read-only process found no accounts).
	legacy bool
	// backup is accounts.json's Backup; written holds the bytes last read
	// or written per file (saves skip files that didn't change).
	backup  string
	written map[string][]byte
	// MigrateErr is why moving the data into accounts failed (nil: done).
	MigrateErr error
}

func ResolvePortableRoot() string {
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		// If running via `go run` in temp dir, prefer working directory
		if _, err := os.Stat(filepath.Join(dir, "runtime")); err == nil {
			return dir
		}
		if wd, err := os.Getwd(); err == nil {
			if _, err := os.Stat(filepath.Join(wd, "dist", "MyPlayerGO-Portable", "runtime")); err == nil {
				return filepath.Join(wd, "dist", "MyPlayerGO-Portable")
			}
			return dir
		}
		return dir
	}
	wd, _ := os.Getwd()
	return wd
}

func DefaultState() State {
	return State{
		Servers:     []MountServer{},
		Shortcuts:   []FolderShortcut{},
		FontFolders: []FontFolder{},
		Extensions: []ExtensionItem{
			{
				ID:        "ext-bdj-menu",
				Name:      "蓝光菜单",
				Category:  "interact",
				Version:   "1.0",
				Size:      "126 MB",
				Author:    "Temurin 17 + libbluray",
				Installed: false,
				Enabled:   true,
				Tag:       "BD-J / HDMV",
				Kind:      "download",
			},
			{
				ID:        "ext-hdr-falsecolor",
				Name:      "HDR 分析",
				Category:  "pro",
				Version:   "1.0",
				Size:      "0.2 MB",
				Author:    "MyPlayerGO",
				Installed: false,
				Enabled:   true,
				Tag:       "GLSL Hook",
				Kind:      "download",
			},
			EnhanceExtension(),
			NvidiaInterpExtension(),
			CloudDrivesExtension(),
			SubSyncExtension(),
			SubTransExtension(),
		},
		Profiles: []LocalProfile{
			{
				ID:          "prof-local",
				Name:        "本地档案",
				Initials:    "本",
				SyncEnabled: false,
				SyncTarget:  "",
				LastSynced:  "未启用",
			},
		},
		ActiveProfileID: "prof-local",
		FavoriteIDs:     []string{},
		History:         []HistoryEntry{},
		Settings: SoftwareSettings{
			Theme:               "light",
			WindowFrameMode:     "fullscreen",
			Language:            "zh-CN",
			FileAssociation:     false,
			StandaloneOnOpen:    true,
			PreferredAudioLang:  "原声优先",
			PreferredSubLang:    "简体中文",
			AutoLoadExternalSub: true,
			HwdecMode:           defaultHwdecMode(),
			RememberProgress:    true,
			FallbackFont:        defaultFallbackFont(),
			CacheSizeMb:         512,
			PrefetchThreads:     8,
			ScraperSource:       "TMDB + Bangumi",
			WriteNfo:            true,
			JavaHomePath:        "",
			Accent:              "graphite",
			WindowMaterial:      "solid",
			Motion:              "full",
			ScrubPreview:        "auto",
			FrameThumbs:         "auto",
			HomeStyle:           "library",
			HiddenTips:          []string{},
			AudioLangs:          []string{"orig"},
			SubLangs:            []string{"zh-Hans", "zh-Hant", "en"},
			SeekShortSec:        5,
			SeekLongSec:         10,
			SeekForwardSec:      10,
			SeekBackSec:         10,
			ScrapeEnabled:       true,
			CloseToTray:         true,
			ScrapeProviders:     append([]string(nil), DefaultScrapeProviders...),
			ScreenshotMode:      "clipboard",
			ScreenshotCopy:      true,
			// Set by migrations for older files; a fresh state (and 恢复默认)
			// needs them too.
			EndAction:            "pause",
			ShowScrapedTitle:     true,
			ScrapeAuto:           true,
			UpdateCheckDays:      DefaultUpdateCheckDays,
			FullscreenHideChrome: DefaultFullscreenHideChrome,
		},
		SchemaVersion:        currentSchema,
		DefaultSubtitleStyle: defaultSubtitleStyle(),
		DefaultHdrMap: HdrToneMappingSettings{
			Algorithm:        "bt.2446a",
			TargetPeak:       0,
			ComputePeak:      true,
			GamutMode:        "perceptual",
			ContrastRecovery: 0.3,
			SplitCompare:     false,
			SplitPosition:    50,
			ToneMode:         "standard",
		},
	}
}

// currentSchema numbers the state format; load() upgrades older files.
//
//	2: subtitle defaults no longer restyle ASS tracks (ScaleX 90 made typeset
//	   fansub subtitles drop frames); old untouched defaults are reset.
//	3: the HDR target peak defaults to mpv's "auto" (800 dimmed SDR films
//	   on SDR displays); untouched old defaults are reset.
//	4: preferred languages become ordered lists; seek steps; close to tray.
//	5: scraping (on by default once a TMDB key is set).
//	6: text subtitle style (outline, shadow, global size), HDR tone modes,
//	   scraping sources, screenshot options.
//	7: corrects 6's first cut, which set the text size to 48.
//	8: subtitle font and background box, end-of-file action, scraped
//	   titles, automatic scraping switch; the HDR plugin is "HDR 分析".
//	9: update bundled BD-J runtime (Temurin 17 + libbluray 1.5.1) and HDR 分析 v3.1 metadata.
//	10: hardware decoding stays on the GPU (d3d11va: copying 4K frames back
//	    dropped frames, worst with dual-layer Dolby Vision); subtitles grey
//	    by default, kept at SDR brightness on HDR, position moves dialogue.
//	11: subtitles sit at the bottom (100%) by default.
//	12: the 画质增强 extensions (Anime4K download, SDR 转 HDR, HDR 转 SDR,
//	    NVIDIA RTX) join the list; entries already there are left alone.
//	13: those four become one entry, 画面增强 (ext-enhance), whose parts
//	    keep the old switches and Anime4K's installed state.
//	14: extensions download on demand: categories become 画质 / 交互 /
//	    专业 / 字体 (quality, interact, pro, font), 蓝光菜单运行时 is
//	    蓝光菜单 (a download), HDR 分析 is built in; 检查频率 of updates.
//	15: nothing is built in: 画面增强, HDR 分析 and the OLED preset are
//	    downloads too (installed when their files are in the data folder).
//	16: 字幕翻译 joins the extensions; 画面增强 has 插帧, switched on.
//	17: NVIDIA AI 插帧 joins the extensions.
//	18: 网盘 joins them; HDR 分析 has a switch, on for everybody.
//	19: automatic subtitle sync joins the extensions.
const currentSchema = 19

func SubSyncExtension() ExtensionItem {
	return ExtensionItem{ID: "ext-subtitle-sync", Name: "字幕自动对轴", Category: "interact", Version: "1.0", Author: "LAPSE", Enabled: true, Kind: "download"}
}

// NvidiaInterpExtension is NVIDIA AI 插帧's entry.
func NvidiaInterpExtension() ExtensionItem {
	return ExtensionItem{ID: "ext-nvidia-interp", Name: "NVIDIA AI 插帧", Category: "quality", Version: "1.0", Size: "7.8 MB", Author: "MyPlayerGO / VapourSynth", Enabled: true, Tag: "RTX 40 / 50", Kind: "download"}
}

// CloudDrivesExtension is 网盘's entry.
func CloudDrivesExtension() ExtensionItem {
	return ExtensionItem{ID: "ext-cloud-drives", Name: "网盘", Category: "interact", Version: "1.0", Size: "60 MB", Author: "OpenList", Enabled: true, Kind: "download"}
}

// SubTransExtension is 字幕翻译's entry.
func SubTransExtension() ExtensionItem {
	return ExtensionItem{ID: "ext-subtitle-translate", Name: "字幕翻译", Category: "interact", Version: "1.0", Size: "1 KB", Author: "MyPlayerGO", Enabled: true, Tag: "Microsoft / AI", Kind: "download"}
}

func defaultSubtitleStyle() SubtitleStyleSettings {
	return SubtitleStyleSettings{
		FontSize:          40,
		ScaleX:            100,
		ScaleY:            100,
		LetterSpacing:     0,
		VerticalPos:       100,
		OutlineWidth:      2.0,
		AssOverrideScope:  "text-only",
		DelayMs:           0,
		TextColor:         DefaultSubtitleGrey,
		OutlineColor:      "#000000",
		SecondaryPos:      "top",
		Bold:              true,
		Outline:           true,
		Shadow:            true,
		ShadowOffset:      1.0,
		GlobalScale:       100,
		BackgroundOpacity: 60,
		SdrPeak:           true,
		PosDialogueOnly:   true,
	}
}

// DefaultSubtitleGrey is the default text colour: a soft grey, easier on
// the eyes than pure white (and the colour preset of that name).
const DefaultSubtitleGrey = "#BEBEBE"

func migrateState(st *State) {
	if st.SchemaVersion < 2 {
		s := st.DefaultSubtitleStyle
		if s.ScaleX == 90 && s.ScaleY == 100 && s.LetterSpacing == 0.4 && s.AssOverrideScope == "ass-dialogue" {
			d := defaultSubtitleStyle()
			d.FontSize, d.VerticalPos, d.DelayMs = s.FontSize, s.VerticalPos, s.DelayMs
			st.DefaultSubtitleStyle = d
		}
	}
	if st.SchemaVersion < 3 {
		h := st.DefaultHdrMap
		if h.TargetPeak == 800 && h.Algorithm == "bt.2446a" {
			st.DefaultHdrMap.TargetPeak = 0
		}
	}
	if st.DefaultSubtitleStyle.TextColor == "" {
		st.DefaultSubtitleStyle.TextColor = "#FFFFFF"
	}
	if st.DefaultSubtitleStyle.OutlineColor == "" {
		st.DefaultSubtitleStyle.OutlineColor = "#000000"
	}
	if st.DefaultSubtitleStyle.SecondaryPos == "" {
		st.DefaultSubtitleStyle.SecondaryPos = "top"
	}
	if st.Settings.HomeStyle == "" {
		st.Settings.HomeStyle = "library"
	}
	if st.Settings.HiddenTips == nil {
		st.Settings.HiddenTips = []string{}
	}
	if st.SchemaVersion < 4 {
		st.Settings.CloseToTray = true
	}
	if st.SchemaVersion < 5 {
		st.Settings.ScrapeEnabled = true
	}
	if st.SchemaVersion < 6 {
		// Text subtitles: bold, outline and shadow on by default; the old
		// font size (44 = 100%) becomes the global size.
		s := &st.DefaultSubtitleStyle
		s.Bold, s.Outline, s.Shadow = true, true, true
		s.GlobalScale = 100
		// FontSize was a percentage of mpv's 38 (44 = 100%); it is now
		// mpv's sub-font-size itself.
		if s.FontSize > 0 {
			s.FontSize = max(24, min(72, int(float64(s.FontSize)*38/44+0.5)))
		} else {
			s.FontSize = 40
		}
		if s.OutlineWidth <= 0 || s.OutlineWidth == 1.8 {
			s.OutlineWidth = 2.0
		}
		s.ShadowOffset = 1.0
		st.Settings.ScreenshotMode = "clipboard"
		st.Settings.ScreenshotCopy = true
		h := &st.DefaultHdrMap
		h.ToneMode = "standard"
		h.ComputePeak = true
	}
	if st.SchemaVersion == 6 && st.DefaultSubtitleStyle.FontSize == 48 {
		st.DefaultSubtitleStyle.FontSize = 40
	}
	if st.SchemaVersion < 8 {
		st.Settings.EndAction = "pause"
		st.Settings.ShowScrapedTitle = true
		st.Settings.ScrapeAuto = true
		st.DefaultSubtitleStyle.BackgroundOpacity = 60
		for i := range st.Extensions {
			if st.Extensions[i].ID == "ext-hdr-falsecolor" {
				st.Extensions[i].Name = "HDR 分析"
				st.Extensions[i].Version = "3.0.0"
				st.Extensions[i].Size = "380 KB"
			}
		}
	}
	if st.SchemaVersion < 9 {
		for i := range st.Extensions {
			switch st.Extensions[i].ID {
			case "ext-bdj-menu":
				st.Extensions[i].Version = "1.5.1"
				st.Extensions[i].Size = "126 MB"
				st.Extensions[i].Author = "Temurin 17 + libbluray"
				st.Extensions[i].Tag = "BD-J / HDMV"
			case "ext-hdr-falsecolor":
				st.Extensions[i].Name = "HDR 分析"
				st.Extensions[i].Version = "3.1.0"
				st.Extensions[i].Size = "650 KB"
			}
		}
	}
	if st.SchemaVersion < 10 {
		if st.Settings.HwdecMode == "d3d11va-copy" || st.Settings.HwdecMode == "" {
			st.Settings.HwdecMode = "d3d11va"
		}
		s := &st.DefaultSubtitleStyle
		if s.TextColor == "#FFFFFF" || s.TextColor == "#C8C8C8" || s.TextColor == "" {
			s.TextColor = DefaultSubtitleGrey
		}
		s.SdrPeak, s.PosDialogueOnly = true, true
	}
	if st.SchemaVersion < 11 {
		// The subtitle's default place is the bottom (100%), not 92%.
		if st.DefaultSubtitleStyle.VerticalPos == 92 || st.DefaultSubtitleStyle.VerticalPos == 0 {
			st.DefaultSubtitleStyle.VerticalPos = 100
		}
	}
	if st.SchemaVersion < 12 {
		// Append the entries that are missing; touch nothing else.
		for _, e := range enhanceExtensions() {
			have := false
			for _, x := range st.Extensions {
				have = have || x.ID == e.ID
			}
			if !have {
				st.Extensions = append(st.Extensions, e)
			}
		}
	}
	if st.SchemaVersion < 13 {
		mergeEnhanceExtensions(st)
	}
	if st.SchemaVersion < 14 {
		migrateExtensions14(st)
	}
	if st.SchemaVersion < 15 {
		migrateExtensions15(st)
	}
	if st.SchemaVersion < 16 && !slices.ContainsFunc(st.Extensions, func(e ExtensionItem) bool { return e.ID == "ext-subtitle-translate" }) {
		st.Extensions = append(st.Extensions, SubTransExtension())
	}
	if st.SchemaVersion < 16 {
		for i := range st.Extensions {
			if f := st.Extensions[i].Enhance; f != nil {
				f.Interp = true
			}
		}
	}
	if st.SchemaVersion < 17 && !slices.ContainsFunc(st.Extensions, func(e ExtensionItem) bool { return e.ID == "ext-nvidia-interp" }) {
		st.Extensions = append(st.Extensions, NvidiaInterpExtension())
	}
	if st.SchemaVersion < 18 {
		for i := range st.Extensions {
			if st.Extensions[i].ID == "ext-hdr-falsecolor" {
				st.Extensions[i].Enabled = true
			}
		}
	}
	if st.SchemaVersion < 18 && !slices.ContainsFunc(st.Extensions, func(e ExtensionItem) bool { return e.ID == "ext-cloud-drives" }) {
		st.Extensions = append(st.Extensions, CloudDrivesExtension())
	}
	if !slices.Contains(UpdateCheckDayChoices, st.Settings.UpdateCheckDays) {
		st.Settings.UpdateCheckDays = DefaultUpdateCheckDays
	}
	if st.Settings.EndAction == "" {
		st.Settings.EndAction = "pause"
	}
	if !slices.Contains(FullscreenHideChoices, st.Settings.FullscreenHideChrome) {
		st.Settings.FullscreenHideChrome = DefaultFullscreenHideChrome
	}
	if st.DefaultSubtitleStyle.BackgroundOpacity <= 0 {
		st.DefaultSubtitleStyle.BackgroundOpacity = 60
	}
	if st.Settings.ScrapeProviders == nil {
		st.Settings.ScrapeProviders = append([]string(nil), DefaultScrapeProviders...)
	}
	if st.DefaultSubtitleStyle.GlobalScale <= 0 {
		st.DefaultSubtitleStyle.GlobalScale = 100
	}
	if st.DefaultHdrMap.ToneMode == "" {
		st.DefaultHdrMap.ToneMode = "standard"
	}
	if st.Settings.AudioLangs == nil {
		st.Settings.AudioLangs = langsFromLabel(st.Settings.PreferredAudioLang, []string{"orig"})
	}
	if st.Settings.SubLangs == nil {
		st.Settings.SubLangs = langsFromLabel(st.Settings.PreferredSubLang, []string{"zh-Hans", "zh-Hant", "en"})
	}
	if st.Settings.SeekShortSec <= 0 {
		st.Settings.SeekShortSec = 5
	}
	if st.Settings.SeekLongSec <= 0 {
		st.Settings.SeekLongSec = 10
	}
	// -1 jumps to the next keyframe; lengths run 1..60 s.
	if st.Settings.SeekForwardSec == 0 || st.Settings.SeekForwardSec < -1 {
		st.Settings.SeekForwardSec = min(60, st.Settings.SeekLongSec)
	}
	if st.Settings.SeekBackSec == 0 || st.Settings.SeekBackSec < -1 {
		st.Settings.SeekBackSec = min(60, st.Settings.SeekLongSec)
	}
	st.Settings.SeekForwardSec = min(60, st.Settings.SeekForwardSec)
	st.Settings.SeekBackSec = min(60, st.Settings.SeekBackSec)
	st.Settings.KeyframeSeek = false
	if st.SchemaVersion < 19 && !slices.ContainsFunc(st.Extensions, func(e ExtensionItem) bool { return e.ID == "ext-subtitle-sync" }) {
		st.Extensions = append(st.Extensions, SubSyncExtension())
	}
	st.SchemaVersion = currentSchema
}

// mergeEnhanceExtensions replaces schema 12's four 画质增强 entries with
// 画面增强, in the place of the first of them: each old switch becomes a
// part's switch, and Anime4K's installed state carries over. An
// ext-enhance entry already there is kept (given parts if it has none).
func mergeEnhanceExtensions(st *State) {
	merged := EnhanceExtension()
	f := merged.Enhance
	at, have := -1, false
	out := make([]ExtensionItem, 0, len(st.Extensions)+1)
	for _, e := range st.Extensions {
		legacy := true
		switch e.ID {
		case "ext-anime4k":
			f.Anime4K, f.Anime4KInstalled = e.Enabled, e.Installed
		case "ext-sdr2hdr":
			f.SdrToHdr = e.Enabled
		case "ext-hdr2sdr":
			f.HdrToSdr = e.Enabled
		case "ext-rtx":
			f.RTX = e.Enabled
		default:
			legacy = false
		}
		if legacy {
			if at < 0 {
				at = len(out)
			}
			continue
		}
		if e.ID == EnhanceExtensionID {
			have = true
			if e.Enhance == nil {
				e.Enhance = f
			}
		}
		out = append(out, e)
	}
	if !have {
		if at < 0 {
			at = len(out)
		}
		out = append(out[:at], append([]ExtensionItem{merged}, out[at:]...)...)
	}
	st.Extensions = out
}

// extCategory14 maps the categories before schema 14 to theirs.
var extCategory14 = map[string]string{
	"runtime":  "interact",
	"shader":   "quality",
	"preset":   "quality",
	"enhance":  "quality",
	"fontpack": "font",
}

// migrateExtensions14 moves the entries to the four categories, renames
// 蓝光菜单运行时 (a download now: whether it is installed follows the disk)
// and makes HDR 分析 a built-in entry.
func migrateExtensions14(st *State) {
	for i := range st.Extensions {
		e := &st.Extensions[i]
		if c, ok := extCategory14[e.Category]; ok {
			e.Category = c
		}
		switch e.ID {
		case "ext-bdj-menu":
			if e.Name == "" || e.Name == "蓝光菜单运行时" {
				e.Name = "蓝光菜单"
			}
			e.Category, e.Kind = "interact", "download"
		case "ext-hdr-falsecolor":
			e.Category, e.Kind, e.Size = "pro", "builtin", "内置"
		case "ext-oled-preset":
			e.Kind = "builtin"
		}
	}
}

// migrateExtensions15 makes the built-in entries downloads: not installed
// until the app finds their files (the extension list follows the disk at
// launch), with their package's details.
func migrateExtensions15(st *State) {
	defaults := map[string]ExtensionItem{}
	for _, e := range DefaultState().Extensions {
		defaults[e.ID] = e
	}
	for i := range st.Extensions {
		e := &st.Extensions[i]
		d, ok := defaults[e.ID]
		if !ok || e.ID == "ext-bdj-menu" {
			continue
		}
		e.Kind, e.Installed = "download", false
		e.Version, e.Size, e.Author, e.Tag, e.Category = d.Version, d.Size, d.Author, d.Tag, d.Category
	}
}

// langsFromLabel reads the single preferred language of earlier versions.
func langsFromLabel(label string, fallback []string) []string {
	switch label {
	case "简体中文":
		return []string{"zh-Hans", "zh-Hant"}
	case "繁体中文":
		return []string{"zh-Hant", "zh-Hans"}
	case "双语优先":
		return []string{"zh-Hans", "en"}
	case "英语":
		return []string{"en"}
	case "日语":
		return []string{"ja"}
	case "原声优先":
		return []string{"orig"}
	}
	return fallback
}

func NewManager(portableRoot string) *Manager {
	return NewManagerAt(portableRoot, filepath.Join(portableRoot, "data"))
}

// NewManagerAt opens the state in dataDir (ResolveLayout says where).
func NewManagerAt(portableRoot, dataDir string) *Manager {
	return OpenManager(portableRoot, dataDir, false)
}

// OpenManager opens the state in dataDir; the main process (not readOnly)
// first moves the data of earlier versions into accounts (accounts_migrate.go).
func OpenManager(portableRoot, dataDir string, readOnly bool) *Manager {
	_ = os.MkdirAll(dataDir, 0o755)
	_ = os.MkdirAll(filepath.Join(dataDir, "font-stage"), 0o755)

	m := &Manager{
		PortableRoot: portableRoot,
		DataDir:      dataDir,
		StatePath:    filepath.Join(dataDir, "state.json"),
		state:        DefaultState(),
		ReadOnly:     readOnly,
	}
	// A data folder without state is a first launch on this PC.
	_, statErr := os.Stat(m.StatePath)
	_, acctErr := os.Stat(m.accountsPath())
	firstRun := os.IsNotExist(statErr) && os.IsNotExist(acctErr)
	if !readOnly {
		m.MigrateErr = m.migrateToAccounts()
	}
	m.load()
	if !readOnly {
		m.settleOnboarding(firstRun)
	}
	return m
}

// settleOnboarding decides once whether the first-launch 引导 shows: on a
// first launch it is pending; a state from an earlier version (which
// already has data) never shows it.
func (m *Manager) settleOnboarding(firstRun bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.state.Settings.Onboarding != "" {
		return
	}
	m.state.Settings.Onboarding = "done"
	if firstRun {
		m.state.Settings.Onboarding = "pending"
	}
	_ = m.saveLocked()
}

func (m *Manager) load() {
	if m.loadAccountsLocked() {
		return
	}
	m.legacy = true
	m.loadLegacy()
}

// loadLegacy reads the single state file of earlier versions.
func (m *Manager) loadLegacy() {
	raw, err := os.ReadFile(m.StatePath)
	if err != nil {
		_ = m.saveLocked()
		return
	}
	st := DefaultState()
	st.SchemaVersion = 0 // files without the field predate versioning
	// json reuses a slice's elements, so a default entry's fields (such as
	// 画面增强's Enhance) would stick to the file's entry at that index.
	st.Extensions = nil
	if err := json.Unmarshal(raw, &st); err == nil {
		if st.Extensions == nil {
			st.Extensions = DefaultState().Extensions
		}
		if len(st.Profiles) == 0 {
			st.Profiles = DefaultState().Profiles
			st.ActiveProfileID = st.Profiles[0].ID
		}
		normalizeState(&st)
		m.state = st
	}
}

// normalizeState fills what older files lack and upgrades them.
func normalizeState(st *State) {
	if st.Servers == nil {
		st.Servers = []MountServer{}
	}
	for i := range st.Servers {
		if MigrateServer != nil {
			MigrateServer(&st.Servers[i])
		}
	}
	if st.Settings.Accent == "" {
		st.Settings.Accent = "graphite"
	}
	if st.Settings.WindowMaterial == "" {
		st.Settings.WindowMaterial = "solid"
	}
	if st.Settings.Motion == "" {
		st.Settings.Motion = "full"
	}
	if st.Settings.ScrubPreview == "" {
		st.Settings.ScrubPreview = "auto"
	}
	if st.Settings.FrameThumbs == "" {
		st.Settings.FrameThumbs = "auto"
	}
	st.Settings.FallbackFont = normalizeFallbackFont(st.Settings.FallbackFont)
	st.Settings.HwdecMode = normalizeHwdecMode(st.Settings.HwdecMode)
	if st.Shortcuts == nil {
		st.Shortcuts = []FolderShortcut{}
	}
	if st.FontFolders == nil {
		st.FontFolders = []FontFolder{}
	}
	if st.FavoriteIDs == nil {
		st.FavoriteIDs = []string{}
	}
	if st.History == nil {
		st.History = []HistoryEntry{}
	}
	st.History = stripHistoryTokens(st.History)
	if st.Pins == nil {
		st.Pins = []SidebarPin{}
	}
	if st.SidebarOrder == nil {
		st.SidebarOrder = []string{}
	}
	if st.Watched == nil {
		st.Watched = []string{}
	}
	migrateState(st)
	dropRetiredExtensions(st)
}

// RetiredHdrPresetID is the OLED 暗室 mapping preset, published up to
// 0.0.15 and withdrawn: its extension entry goes, and the HDR settings it
// set fall back to the looks (its 1000-nit peak must not stay behind as a
// plain setting, which would treat an SDR display as HDR).
const RetiredHdrPresetID = "oled-dark-room"

// retiredExtensions are extension ids no longer published.
var retiredExtensions = map[string]bool{"ext-oled-preset": true}

func dropRetiredExtensions(st *State) {
	kept := st.Extensions[:0]
	for _, e := range st.Extensions {
		if !retiredExtensions[e.ID] {
			kept = append(kept, e)
		}
	}
	st.Extensions = kept
	if st.DefaultHdrMap.Preset == RetiredHdrPresetID {
		st.DefaultHdrMap.Preset = ""
		st.DefaultHdrMap.TargetPeak = 0
	}
}

func (m *Manager) saveLocked() error {
	if m.ReadOnly {
		return nil
	}
	if !m.legacy {
		return m.saveAccountsLocked()
	}
	data, err := json.MarshalIndent(m.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := m.StatePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, m.StatePath)
}

func (m *Manager) Snapshot() State {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state
}

func (m *Manager) Update(fn func(s *State)) error {
	m.mu.Lock()
	before := m.state
	fn(&m.state)
	if !m.legacy {
		m.reconcileLocked(before)
	}
	after := m.state
	err := m.saveLocked()
	hook := m.OnUpdate
	m.mu.Unlock()
	if m.ReadOnly && hook != nil {
		hook(before, after)
	}
	return err
}

// Reload reads the state file again: a read-only store follows what the
// main process saved.
func (m *Manager) Reload() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.load()
}

func (m *Manager) UpsertHistory(entry HistoryEntry) []HistoryEntry {
	entry.Path = StripMediaToken(entry.Path)
	if m.ReadOnly && m.OnHistory != nil {
		m.OnHistory(entry)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]HistoryEntry, 0, len(m.state.History)+1)
	out = append(out, entry)
	for _, h := range m.state.History {
		if StripMediaToken(h.Path) == entry.Path {
			continue
		}
		out = append(out, h)
		if len(out) >= 100 {
			break
		}
	}
	m.state.KeepWatched(append([]HistoryEntry{entry}, m.state.History...))
	m.state.History = out
	_ = m.saveLocked()
	return out
}
