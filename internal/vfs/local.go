package vfs

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

type PosterTheme struct {
	Base      string `json:"base"`
	Mid       string `json:"mid"`
	Accent    string `json:"accent"`
	Highlight string `json:"highlight"`
	Motif     string `json:"motif"`
}

type MediaTrack struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Language  string `json:"language"`
	Codec     string `json:"codec"`
	IsDefault bool   `json:"isDefault,omitempty"`
	Type      string `json:"type,omitempty"`
}

type MediaItem struct {
	ID            string      `json:"id"`
	Title         string      `json:"title"`
	OriginalTitle string      `json:"originalTitle"`
	Year          int         `json:"year"`
	Kind          string      `json:"kind"`
	DurationSec   int         `json:"durationSec"`
	Progress      float64     `json:"progress"`
	Resolution    string      `json:"resolution"`
	HdrFormat     string      `json:"hdrFormat"`
	Container     string      `json:"container"`
	VideoCodec    string      `json:"videoCodec"`
	AudioCodec    string      `json:"audioCodec"`
	FileSize      string      `json:"fileSize"`
	BitrateMbps   float64     `json:"bitrateMbps"`
	MaxCll        int         `json:"maxCll"`
	MaxFall       int         `json:"maxFall"`
	Gamut         string      `json:"gamut"`
	HasBlurayMenu bool        `json:"hasBlurayMenu"`
	ServerID      string      `json:"serverId"`
	ShortcutID    string      `json:"shortcutId,omitempty"`
	Path          string      `json:"path"`
	StreamURL     string      `json:"streamUrl,omitempty"`
	PosterURL     string      `json:"posterUrl,omitempty"`
	IsRealFile    bool        `json:"isRealFile"`
	PosterTheme   PosterTheme `json:"posterTheme"`
	EpisodeLabel  string      `json:"episodeLabel,omitempty"`
	RemoteID      string      `json:"remoteId,omitempty"`
	SizeBytes     int64       `json:"sizeBytes"`
	// Library and LibraryPath name the home-page library (a folder the user
	// added) the item was indexed from; the home groups its rows by them.
	Library     string `json:"library,omitempty"`
	LibraryPath string `json:"libraryPath,omitempty"`
	// Dir is the folder it was found in, as the browser addresses it (a
	// library scan only); ShowPath the folder of the show it is an episode
	// of, which the home shows as one poster. ShowSeason: that folder is one
	// season, better known by its own name.
	Dir        string `json:"-"`
	ShowPath   string `json:"showPath,omitempty"`
	ShowSeason bool   `json:"showSeason,omitempty"`
	// BackdropURL is a wide image (Jellyfin/Emby backdrop) when known.
	BackdropURL string `json:"backdropUrl,omitempty"`
	ModTime     int64  `json:"modTime,omitempty"`
	// Watched is a media server's own mark.
	Watched        bool           `json:"watched,omitempty"`
	AudioTracks    []MediaTrack   `json:"audioTracks"`
	SubtitleTracks []MediaTrack   `json:"subtitleTracks"`
	Chapters       []ChapterInfo  `json:"chapters"`
	SampleDialogue SampleDialogue `json:"sampleDialogue"`
}

type ChapterInfo struct {
	Title   string `json:"title"`
	TimeSec int    `json:"timeSec"`
}

type SampleDialogue struct {
	Main      string `json:"main"`
	Secondary string `json:"secondary"`
	AssSign   string `json:"assSign"`
}

var videoExts = map[string]bool{
	".mkv":  true,
	".mp4":  true,
	".mov":  true,
	".avi":  true,
	".ts":   true,
	".m2ts": true,
	".webm": true,
	".flv":  true,
	".wmv":  true,
	".iso":  true,
	".m4v":  true,
}

// IsVideoFile reports whether name ends in a video (or disc image) extension.
// A Blu-ray folder's name often has dots too ("...TrueHD.7.1.Atmos-TMT"),
// so an extension alone doesn't make a file.
func IsVideoFile(name string) bool {
	return videoExts[strings.ToLower(path.Ext(strings.ReplaceAll(name, "\\", "/")))]
}

var yearRe = regexp.MustCompile(`\b(19\d{2}|20\d{2})\b`)

var paletteThemes = []PosterTheme{
	{Base: "#171514", Mid: "#4d2b18", Accent: "#d97736", Highlight: "#f7c58a", Motif: "beam"},
	{Base: "#121820", Mid: "#2c465d", Accent: "#7ea8be", Highlight: "#e6eff4", Motif: "wave"},
	{Base: "#0d1118", Mid: "#1f2d42", Accent: "#9eb6d4", Highlight: "#f5efe6", Motif: "ring"},
	{Base: "#121826", Mid: "#2d3b66", Accent: "#d66d75", Highlight: "#f7d8b5", Motif: "prism"},
	{Base: "#0d1514", Mid: "#1b3835", Accent: "#4ea38e", Highlight: "#c8ebe0", Motif: "grid"},
	{Base: "#191410", Mid: "#614122", Accent: "#c88d48", Highlight: "#f4ddb4", Motif: "horizon"},
	{Base: "#121819", Mid: "#233b3b", Accent: "#78a6a0", Highlight: "#e2eceb", Motif: "corridor"},
}

// MediaIDForPath is the ID BuildMediaItemFromPath gives a file at p.
func MediaIDForPath(p string) string { return store.MediaID(p) }

func stableID(prefix, s string) string {
	sum := sha1.Sum([]byte(s))
	return prefix + "-" + hex.EncodeToString(sum[:6])
}

func FormatBytes(n int64) string {
	if n <= 0 {
		return "-"
	}
	const gb = 1024 * 1024 * 1024
	const mb = 1024 * 1024
	if n >= gb {
		return fmt.Sprintf("%.1f GB", float64(n)/float64(gb))
	}
	return fmt.Sprintf("%.0f MB", float64(n)/float64(mb))
}

func BuildMediaItemFromPath(fullPath, displayName string, size int64, serverID, shortcutID, streamURL string, isBDMV bool) MediaItem {
	lower := strings.ToLower(displayName + " " + fullPath)
	ext := strings.ToLower(filepath.Ext(fullPath))
	if !isBDMV && audioExts[ext] {
		return buildAudioItem(fullPath, displayName, size, serverID, shortcutID, streamURL)
	}

	container := "MKV"
	if isBDMV {
		container = "BDMV"
	} else if ext == ".iso" {
		container = "ISO"
	} else if ext == ".mp4" || ext == ".m4v" {
		container = "MP4"
	} else if ext != "" {
		container = strings.ToUpper(strings.TrimPrefix(ext, "."))
	}

	res := "1080P"
	if strings.Contains(lower, "2160") || strings.Contains(lower, "4k") || strings.Contains(lower, "uhd") {
		res = "4K"
	}

	hdr := "SDR"
	gamut := "Rec.709"
	if strings.Contains(lower, "fel") || (strings.Contains(lower, "p7") && strings.Contains(lower, "dv")) {
		hdr = "DV P7 FEL"
		gamut = "BT.2020"
	} else if strings.Contains(lower, "hlg") {
		// A name is only a guess; what mpv reports when the file plays
		// (kept in the history) replaces it on the cards.
		hdr = "HLG"
		gamut = "BT.2020"
	} else if strings.Contains(lower, "dovi") || strings.Contains(lower, "dolby vision") || strings.Contains(lower, "dolbyvision") || strings.Contains(lower, "杜比视界") || strings.Contains(lower, ".dv.") || strings.Contains(lower, " dv ") {
		hdr = "DV P8.1"
		gamut = "BT.2020"
	} else if strings.Contains(lower, "hdr10+") || strings.Contains(lower, "hdr10plus") || strings.Contains(lower, "hdr10.plus") || strings.Contains(lower, "hdr10p.") {
		hdr = "HDR10+"
		gamut = "BT.2020"
	} else if strings.Contains(lower, "hdr") {
		hdr = "HDR10"
		gamut = "BT.2020"
	}

	audio := i18n.T("vfs.audio.multiTrack")
	switch {
	case strings.Contains(lower, "truehd") || strings.Contains(lower, "atmos"):
		audio = "TrueHD Atmos"
	case strings.Contains(lower, "dts-hd") || strings.Contains(lower, "dtshd"):
		audio = "DTS-HD MA"
	case strings.Contains(lower, "flac"):
		audio = "FLAC"
	case strings.Contains(lower, "eac3") || strings.Contains(lower, "ddp"):
		audio = "EAC3"
	case strings.Contains(lower, "aac"):
		audio = "AAC"
	}

	year := 0
	if m := yearRe.FindStringSubmatch(displayName); len(m) == 2 {
		year, _ = strconv.Atoi(m[1])
	}

	kind := "movie"
	if strings.Contains(lower, "s0") || strings.Contains(lower, "e0") || strings.Contains(lower, "ep") {
		kind = "series"
	}
	if strings.Contains(lower, "anime") || strings.Contains(lower, "番剧") || strings.Contains(lower, "bdrip") {
		kind = "anime"
	}

	cleanTitle := PrettyTitle(displayName)

	sum := sha1.Sum([]byte(fullPath))
	theme := paletteThemes[int(sum[0])%len(paletteThemes)]

	return MediaItem{
		ID:             stableID("media", fullPath),
		Title:          cleanTitle,
		OriginalTitle:  cleanTitle,
		Year:           year,
		Kind:           kind,
		DurationSec:    0,
		Progress:       0,
		Resolution:     res,
		HdrFormat:      hdr,
		Container:      container,
		VideoCodec:     "HEVC",
		AudioCodec:     audio,
		FileSize:       FormatBytes(size),
		SizeBytes:      size,
		BitrateMbps:    0,
		MaxCll:         1000,
		MaxFall:        250,
		Gamut:          gamut,
		HasBlurayMenu:  isBDMV || ext == ".iso",
		ServerID:       serverID,
		ShortcutID:     shortcutID,
		Path:           fullPath,
		StreamURL:      streamURL,
		IsRealFile:     true,
		PosterTheme:    theme,
		AudioTracks:    []MediaTrack{},
		SubtitleTracks: []MediaTrack{},
		Chapters:       []ChapterInfo{},
	}
}

// ScanLimit is how many videos a library scan reads at most. A show is one
// poster on the home, so a few shows are already hundreds of files.
const ScanLimit = 3000

// ScanLocalDir scans a local Windows folder, collapsing BDMV structures into single disc items.
func ScanLocalDir(root, shortcutID string) ([]MediaItem, error) {
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil, err
	}
	var items []MediaItem
	rootDepth := strings.Count(filepath.Clean(root), string(os.PathSeparator))

	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		depth := strings.Count(filepath.Clean(p), string(os.PathSeparator)) - rootDepth
		if d.IsDir() {
			if depth > 4 {
				return filepath.SkipDir
			}
			// Detect BDMV folder directly inside p
			if _, err := os.Stat(filepath.Join(p, "BDMV", "index.bdmv")); err == nil {
				items = append(items, BuildMediaItemFromPath(p, filepath.Base(p), 0, "local", shortcutID, "", true))
				return filepath.SkipDir
			}
			if strings.EqualFold(d.Name(), "BDMV") || strings.EqualFold(d.Name(), "CERTIFICATE") {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if !videoExts[ext] {
			return nil
		}
		var sz int64
		if fi, err := d.Info(); err == nil {
			sz = fi.Size()
		}
		m := BuildMediaItemFromPath(p, d.Name(), sz, "local", shortcutID, "", false)
		if rel, err := filepath.Rel(root, filepath.Dir(p)); err == nil {
			m.Dir = "/" + strings.TrimPrefix(filepath.ToSlash(rel), ".")
		}
		items = append(items, m)
		if len(items) >= ScanLimit {
			return fs.SkipAll
		}
		return nil
	})

	return items, nil
}

// localRoot is the folder a local server browses.
func localRoot(srv store.MountServer) string {
	e := EndpointOf(srv)
	if e.Path != "" {
		return e.Path
	}
	return srv.Address
}

func listLocalLike(srv store.MountServer, p string) ([]Entry, error) {
	root := localRoot(srv)
	dir := filepath.Join(root, filepath.FromSlash(strings.Trim(p, "/")))
	items, err := os.ReadDir(dir)
	if err != nil {
		return nil, Humanize(err, 0)
	}
	// If this folder itself is a Blu-ray disc root, show it as one disc item.
	if _, err := os.Stat(filepath.Join(dir, "BDMV", "index.bdmv")); err == nil {
		name := filepath.Base(dir)
		var mod int64
		if fi, err := os.Stat(dir); err == nil {
			mod = fi.ModTime().UnixMilli()
		}
		m := BuildMediaItemFromPath(dir, name, 0, srv.ID, "", "", true)
		return []Entry{{Name: name, Path: p, Kind: "disc", ModTime: mod, Media: &m}}, nil
	}
	out := make([]Entry, 0, len(items))
	for _, d := range items {
		name := d.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "$") || name == "System Volume Information" {
			continue
		}
		full := filepath.Join(dir, name)
		child := joinPath(p, name)
		info, _ := d.Info()
		var mod int64
		var size int64
		if info != nil {
			mod = info.ModTime().UnixMilli()
			size = info.Size()
		}
		if d.IsDir() {
			if _, err := os.Stat(filepath.Join(full, "BDMV", "index.bdmv")); err == nil {
				m := BuildMediaItemFromPath(full, name, 0, srv.ID, "", "", true)
				out = append(out, Entry{Name: name, Path: child, Kind: "disc", ModTime: mod, Media: &m})
				continue
			}
			if strings.EqualFold(name, "BDMV") || strings.EqualFold(name, "CERTIFICATE") {
				continue
			}
			out = append(out, Entry{Name: name, Path: child, Kind: "folder", ModTime: mod})
			continue
		}
		ext := strings.ToLower(filepath.Ext(name))
		if !videoExts[ext] && !audioExts[ext] {
			continue
		}
		m := BuildMediaItemFromPath(full, name, size, srv.ID, "", "", false)
		out = append(out, Entry{Name: name, Path: child, Kind: kindForExt(ext), Size: size, ModTime: mod, Media: &m})
	}
	return out, nil
}

// ListLocalFolder lists a folder under root for a local shortcut.
func ListLocalFolder(name, root, p string) (Listing, error) {
	srv := store.MountServer{ID: "local", Name: name, Protocol: "本地", Path: root}
	if p == "" {
		p = "/"
	}
	entries, err := listLocalLike(srv, p)
	if err != nil {
		return Listing{}, err
	}
	for i := range entries {
		if entries[i].Media != nil {
			entries[i].Media.ServerID = "local"
		}
	}
	sortEntries(entries)
	if entries == nil {
		entries = []Entry{}
	}
	crumbs := pathCrumbs(name, p)
	return Listing{ServerID: "local", Path: p, Title: crumbs[len(crumbs)-1].Name, Crumbs: crumbs, Entries: entries}, nil
}

var (
	releaseTagRe = regexp.MustCompile(`(?i)[\s.\-_\[(](2160p|1080p|720p|4k|uhd|bluray|blu-ray|bdrip|dvdrip|remux|web-?dl|webrip|hdtv|hdr10?|dv|dovi|x26[45]|h\.?26[45]|hevc|avc|truehd|atmos|dts|ddp?5\.1|aac|10bit)\b.*$`)
	yearTailRe   = regexp.MustCompile(`^(.*\S)[\s.(\[]+((?:19|20)\d{2})(?:[\s.)\]].*)?$`)
)

// PrettyTitle turns a release file name into a readable title:
// "The.Movie.2025.2160p.WEB-DL.mkv" -> "The Movie (2025)".
func PrettyTitle(name string) string {
	t := strings.TrimSpace(name)
	if ext := filepath.Ext(t); ext != "" && len(ext) <= 5 && (videoExts[strings.ToLower(ext)] || audioExts[strings.ToLower(ext)]) {
		t = strings.TrimSuffix(t, ext)
	}
	if !strings.Contains(t, " ") || strings.Count(t, ".") >= 2 {
		t = strings.NewReplacer(".", " ", "_", " ").Replace(t)
	}
	t = releaseTagRe.ReplaceAllString(t, "")
	// What the cut leaves of a tag's bracket: "Show - 01 [".
	t = strings.TrimRight(t, " .-_[(")
	if m := yearTailRe.FindStringSubmatch(t); len(m) == 3 && len(strings.TrimSpace(m[1])) > 1 {
		t = strings.TrimSpace(m[1]) + " (" + m[2] + ")"
	}
	t = strings.Join(strings.Fields(t), " ")
	if t == "" {
		return name
	}
	return t
}
