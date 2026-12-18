package vfs

import (
	"crypto/sha1"
	"net/url"
	"path"
	"strings"
)

// audioExts are the music files the player opens (it shows them on the
// turntable screen instead of a picture).
var audioExts = map[string]bool{
	".mp3":  true,
	".flac": true,
	".m4a":  true,
	".aac":  true,
	".alac": true,
	".wav":  true,
	".aif":  true,
	".aiff": true,
	".ape":  true,
	".ogg":  true,
	".oga":  true,
	".opus": true,
	".wma":  true,
	".dsf":  true,
	".dff":  true,
	".wv":   true,
}

// IsAudioFile reports whether name (a path, or a URL whose path or
// gateway query names the file) ends in a music extension.
func IsAudioFile(name string) bool {
	return audioExts[mediaExt(name)]
}

// IsMediaFile reports whether name is something the player opens: a
// video, a disc image or a music file.
func IsMediaFile(name string) bool {
	ext := mediaExt(name)
	return videoExts[ext] || audioExts[ext]
}

// audioCodecNames are the formats as people know them.
var audioCodecNames = map[string]string{
	".mp3": "MP3", ".flac": "FLAC", ".m4a": "AAC", ".aac": "AAC", ".alac": "ALAC",
	".wav": "WAV", ".aif": "AIFF", ".aiff": "AIFF", ".ape": "APE", ".ogg": "Vorbis",
	".oga": "Vorbis", ".opus": "Opus", ".wma": "WMA", ".dsf": "DSD", ".dff": "DSD", ".wv": "WavPack",
}

// buildAudioItem is BuildMediaItemFromPath for a music file: no picture
// fields, the file name as its title until the player reads the tags.
func buildAudioItem(fullPath, displayName string, size int64, serverID, shortcutID, streamURL string) MediaItem {
	ext := mediaExt(fullPath)
	sum := sha1Sum(fullPath)
	return MediaItem{
		ID:             stableID("media", fullPath),
		Title:          AudioTitle(displayName),
		OriginalTitle:  AudioTitle(displayName),
		Kind:           "music",
		Container:      strings.ToUpper(strings.TrimPrefix(ext, ".")),
		AudioCodec:     audioCodecNames[ext],
		FileSize:       FormatBytes(size),
		SizeBytes:      size,
		ServerID:       serverID,
		ShortcutID:     shortcutID,
		Path:           fullPath,
		StreamURL:      streamURL,
		IsRealFile:     true,
		PosterTheme:    paletteThemes[int(sum[0])%len(paletteThemes)],
		AudioTracks:    []MediaTrack{},
		SubtitleTracks: []MediaTrack{},
		Chapters:       []ChapterInfo{},
	}
}

// mediaExt is the lower-case extension of the file name points at. A
// gateway URL names its file in the query (path= for SMB, target= for
// WebDAV); another URL in its path.
func mediaExt(name string) string {
	n := strings.ReplaceAll(name, "\\", "/")
	if i := strings.Index(n, "://"); i > 0 && i < 8 {
		if u, err := url.Parse(name); err == nil {
			q := u.Query()
			for _, k := range []string{"path", "target"} {
				if v := q.Get(k); v != "" {
					return mediaExt(v)
				}
			}
			n = u.Path
		}
	}
	return strings.ToLower(path.Ext(n))
}

func sha1Sum(s string) [20]byte { return sha1.Sum([]byte(s)) }

// AudioTitle is a music file's name without its extension: song names keep
// their dots, years and brackets (PrettyTitle's release-name rules are for
// films).
func AudioTitle(name string) string {
	n := strings.ReplaceAll(name, "\\", "/")
	if i := strings.LastIndex(n, "/"); i >= 0 {
		n = n[i+1:]
	}
	if ext := path.Ext(n); audioExts[strings.ToLower(ext)] {
		n = strings.TrimSuffix(n, ext)
	}
	n = strings.Join(strings.Fields(strings.ReplaceAll(n, "_", " ")), " ")
	if n == "" {
		return name
	}
	return n
}
