package service

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dhowden/tag"
	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/streamua"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// MusicInfo is what the turntable screen shows about the playing music
// file: its tags, its cover (embedded, else a cover/folder image next to
// it) and what the file header says about its resolution.
type MusicInfo struct {
	// Key is the file this describes (the live state's path).
	Key         string `json:"key"`
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	Album       string `json:"album"`
	AlbumArtist string `json:"albumArtist,omitempty"`
	Genre       string `json:"genre,omitempty"`
	Year        int    `json:"year,omitempty"`
	Track       int    `json:"track,omitempty"`
	TrackTotal  int    `json:"trackTotal,omitempty"`
	Disc        int    `json:"disc,omitempty"`
	DiscTotal   int    `json:"discTotal,omitempty"`
	// CoverURL is served by the local gateway; CoverSource is "embedded"
	// or "folder".
	CoverURL    string `json:"coverUrl,omitempty"`
	CoverSource string `json:"coverSource,omitempty"`
	// BitDepth and SampleRate come from the file header (FLAC, WAV, AIFF,
	// DSF) when it says; the pages fall back to mpv's track.
	BitDepth   int `json:"bitDepth,omitempty"`
	SampleRate int `json:"sampleRate,omitempty"`
}

type musicEntry struct {
	done  chan struct{}
	info  MusicInfo
	cover []byte
	mime  string
	at    time.Time
}

type musicCache struct {
	mu      sync.Mutex
	entries map[string]*musicEntry // by file key
	covers  map[string]*musicEntry // by cover id
	once    sync.Once
}

var music musicCache

// isAudioSnapshot says whether the live state is a music file: by its
// extension, or once mpv has opened it, by having sound and no moving
// picture (cover art is a still "image" track).
func isAudioSnapshot(s mpv.LiveSnapshot) bool {
	if !s.Running || s.HasBlurayMenu || s.DiscMenuMode {
		return false
	}
	if vfs.IsAudioFile(s.Path) {
		return true
	}
	if s.Loading || len(s.Tracks) == 0 || vfs.IsMediaFile(s.Path) {
		return false
	}
	hasAudio := false
	for _, t := range s.Tracks {
		switch t.Type {
		case "video":
			if !t.Image {
				return false
			}
		case "audio":
			hasAudio = true
		}
	}
	return hasAudio
}

// withAudio marks a music file's state for the pages.
func withAudio(s mpv.LiveSnapshot) mpv.LiveSnapshot {
	s.Audio = isAudioSnapshot(s)
	return s
}

func (a *AppAPI) initMusic() {
	music.once.Do(func() {
		music.entries = map[string]*musicEntry{}
		music.covers = map[string]*musicEntry{}
		a.gateway.HandleFunc("/music/cover/", handleMusicCover)
	})
}

// PlayerMusicInfo reads the playing music file's tags and cover (once per
// file; later calls answer from memory). mpv's own metadata fills in what
// the tag reader can't parse (APE, WavPack, WMA tags).
func (a *AppAPI) PlayerMusicInfo() MusicInfo {
	a.initMusic()
	s := withAudio(a.mpv.Snapshot())
	if !s.Audio || s.Path == "" {
		return MusicInfo{}
	}
	key := s.Path
	music.mu.Lock()
	e, ok := music.entries[key]
	if !ok {
		e = &musicEntry{done: make(chan struct{}), at: time.Now()}
		music.entries[key] = e
		music.trimLocked(key)
		music.mu.Unlock()
		go a.readMusic(key, e)
	} else {
		music.mu.Unlock()
	}
	select {
	case <-e.done:
	case <-time.After(12 * time.Second):
		return MusicInfo{Key: key, Title: vfs.AudioTitle(displayName(key))}
	}
	info := e.info
	if !s.Loading {
		a.mergeMpvMetadata(&info)
	}
	if info.Title == "" {
		info.Title = vfs.AudioTitle(displayName(a.mpv.CurrentRequest().DisplayPath))
	}
	if info.Title == "" {
		info.Title = vfs.AudioTitle(displayName(key))
	}
	return info
}

// musicTitle is "title - artist" from the tags already read for key (for
// the history), or "".
func musicTitle(key string) string {
	music.mu.Lock()
	e, ok := music.entries[key]
	music.mu.Unlock()
	if !ok {
		return ""
	}
	select {
	case <-e.done:
	default:
		return ""
	}
	if e.info.Title == "" {
		return ""
	}
	if e.info.Artist != "" {
		return e.info.Title + " - " + e.info.Artist
	}
	return e.info.Title
}

// trimLocked keeps the last few files (their covers can be megabytes).
func (c *musicCache) trimLocked(keep string) {
	for len(c.entries) > 6 {
		oldest, at := "", time.Now()
		for k, e := range c.entries {
			if k != keep && e.at.Before(at) {
				oldest, at = k, e.at
			}
		}
		if oldest == "" {
			return
		}
		for id, e := range c.covers {
			if e == c.entries[oldest] {
				delete(c.covers, id)
			}
		}
		delete(c.entries, oldest)
	}
}

func (a *AppAPI) readMusic(key string, e *musicEntry) {
	defer close(e.done)
	info := MusicInfo{Key: key}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if rs, closeFn, err := openMusicSource(ctx, key); err == nil {
		if m, err := tag.ReadFrom(rs); err == nil {
			info.Title = strings.TrimSpace(m.Title())
			info.Artist = strings.TrimSpace(m.Artist())
			info.Album = strings.TrimSpace(m.Album())
			info.AlbumArtist = strings.TrimSpace(m.AlbumArtist())
			info.Genre = strings.TrimSpace(m.Genre())
			info.Year = m.Year()
			info.Track, info.TrackTotal = m.Track()
			info.Disc, info.DiscTotal = m.Disc()
			if p := m.Picture(); p != nil && len(p.Data) > 0 {
				e.cover, e.mime = p.Data, p.MIMEType
				info.CoverSource = "embedded"
			}
		}
		if _, err := rs.Seek(0, io.SeekStart); err == nil {
			info.BitDepth, info.SampleRate = readAudioHeader(rs, vfs.IsAudioFile(key), strings.ToLower(path.Ext(fileOf(key))))
		}
		closeFn()
	}
	if e.cover == nil {
		if data, mime := findFolderArt(ctx, key); data != nil {
			e.cover, e.mime = data, mime
			info.CoverSource = "folder"
		}
	}
	if e.cover != nil {
		if e.mime == "" || !strings.HasPrefix(e.mime, "image/") {
			e.mime = http.DetectContentType(e.cover)
		}
		sum := sha1.Sum([]byte(key))
		id := hex.EncodeToString(sum[:8]) + strconv.Itoa(len(e.cover))
		music.mu.Lock()
		music.covers[id] = e
		music.mu.Unlock()
		info.CoverURL = a.gateway.BaseURL + "/music/cover/" + id
	}
	e.info = info
}

// mergeMpvMetadata fills empty fields from mpv's metadata property.
func (a *AppAPI) mergeMpvMetadata(info *MusicInfo) {
	if info.Title != "" && info.Artist != "" && info.Album != "" && info.Track != 0 && info.Year != 0 {
		return
	}
	raw, err := a.mpv.RawCommand("get_property", "metadata")
	if err != nil {
		return
	}
	var meta map[string]string
	if json.Unmarshal(raw, &meta) != nil {
		return
	}
	get := func(keys ...string) string {
		for _, k := range keys {
			for mk, v := range meta {
				if strings.EqualFold(mk, k) && strings.TrimSpace(v) != "" {
					return strings.TrimSpace(v)
				}
			}
		}
		return ""
	}
	if info.Title == "" {
		info.Title = get("title", "icy-title")
	}
	if info.Artist == "" {
		info.Artist = get("artist", "album_artist", "albumartist", "author")
	}
	if info.Album == "" {
		info.Album = get("album")
	}
	if info.Year == 0 {
		if d := get("date", "year", "originaldate"); len(d) >= 4 {
			info.Year, _ = strconv.Atoi(d[:4])
		}
	}
	if info.Track == 0 {
		if t := get("track", "tracknumber"); t != "" {
			n, total, _ := strings.Cut(t, "/")
			info.Track, _ = strconv.Atoi(strings.TrimSpace(n))
			if info.TrackTotal == 0 {
				info.TrackTotal, _ = strconv.Atoi(strings.TrimSpace(total))
			}
		}
	}
}

func handleMusicCover(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/music/cover/")
	music.mu.Lock()
	e := music.covers[id]
	music.mu.Unlock()
	if e == nil || e.cover == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", e.mime)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_, _ = w.Write(e.cover)
}

// displayName is the file name in a path or URL.
func displayName(p string) string { return fileOf(p) }

// fileOf is the file a path or URL names (a gateway URL in its query).
func fileOf(p string) string {
	if strings.Contains(p, "://") {
		if u, err := url.Parse(p); err == nil {
			q := u.Query()
			for _, k := range []string{"path", "target"} {
				if v := q.Get(k); v != "" {
					return fileOf(v)
				}
			}
			p = u.Path
		}
	}
	p = strings.ReplaceAll(p, "\\", "/")
	return path.Base(p)
}

// openMusicSource opens a local file, or an HTTP URL (the gateway's SMB and
// WebDAV streams, a media server's) as a seekable reader of byte ranges.
func openMusicSource(ctx context.Context, p string) (io.ReadSeeker, func(), error) {
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		hr := &httpRangeReader{ctx: ctx, url: p, size: -1}
		if err := hr.fill(0, 64<<10); err != nil {
			return nil, nil, err
		}
		return hr, func() {}, nil
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, nil, err
	}
	return f, func() { _ = f.Close() }, nil
}

// httpRangeReader reads an HTTP resource with Range requests, keeping the
// last block (tag readers read small pieces, then the picture at once).
type httpRangeReader struct {
	ctx  context.Context
	url  string
	size int64
	pos  int64
	off  int64
	buf  []byte
}

var musicHTTP = &http.Client{Timeout: 15 * time.Second, Transport: streamua.Transport{}}

func (h *httpRangeReader) fill(at int64, n int) error {
	if n < 64<<10 {
		n = 64 << 10
	}
	if n > 16<<20 {
		return errors.New(i18n.T("svc.err.musicChunkTooLarge"))
	}
	req, err := http.NewRequestWithContext(h.ctx, http.MethodGet, h.url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", at, at+int64(n)-1))
	resp, err := musicHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusPartialContent:
		if cr := resp.Header.Get("Content-Range"); cr != "" {
			if i := strings.LastIndexByte(cr, '/'); i >= 0 {
				if total, err := strconv.ParseInt(cr[i+1:], 10, 64); err == nil {
					h.size = total
				}
			}
		}
	case http.StatusOK:
		// No ranges: only usable from the start.
		if at != 0 {
			return errors.New(i18n.T("svc.err.musicNoRange"))
		}
		h.size = resp.ContentLength
	case http.StatusRequestedRangeNotSatisfiable:
		h.off, h.buf = at, nil
		return io.EOF
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, int64(n)))
	if err != nil {
		return err
	}
	h.off, h.buf = at, data
	return nil
}

func (h *httpRangeReader) Read(p []byte) (int, error) {
	if h.size >= 0 && h.pos >= h.size {
		return 0, io.EOF
	}
	if h.pos < h.off || h.pos >= h.off+int64(len(h.buf)) {
		if err := h.fill(h.pos, len(p)); err != nil {
			return 0, err
		}
		if len(h.buf) == 0 {
			return 0, io.EOF
		}
	}
	n := copy(p, h.buf[h.pos-h.off:])
	h.pos += int64(n)
	return n, nil
}

func (h *httpRangeReader) Seek(offset int64, whence int) (int64, error) {
	var np int64
	switch whence {
	case io.SeekStart:
		np = offset
	case io.SeekCurrent:
		np = h.pos + offset
	case io.SeekEnd:
		if h.size < 0 {
			return 0, errors.New(i18n.T("svc.err.musicUnknownLen"))
		}
		np = h.size + offset
	}
	if np < 0 {
		return 0, errors.New(i18n.T("svc.err.musicBadPos"))
	}
	h.pos = np
	return np, nil
}

// folderArtNames are the cover images music folders carry, best first.
var folderArtNames = []string{"cover.jpg", "cover.png", "folder.jpg", "folder.png", "front.jpg", "front.png", "album.jpg", "albumart.jpg", "cover.jpeg", "folder.jpeg", "cover.webp"}

// findFolderArt looks for a cover image next to the file: a local folder
// is listed (any case); a gateway URL (SMB, WebDAV) is asked for each name.
func findFolderArt(ctx context.Context, p string) ([]byte, string) {
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		u, err := url.Parse(p)
		if err != nil || !strings.Contains(u.Path, "/stream/") {
			return nil, ""
		}
		q := u.Query()
		param := ""
		for _, k := range []string{"path", "target"} {
			if q.Get(k) != "" {
				param = k
				break
			}
		}
		if param == "" {
			return nil, ""
		}
		dir := q.Get(param)
		if i := strings.LastIndexByte(dir, '/'); i >= 0 {
			dir = dir[:i+1]
		} else {
			dir = ""
		}
		for _, name := range folderArtNames[:6] {
			q.Set(param, dir+name)
			u.RawQuery = q.Encode()
			if data := fetchSmall(ctx, u.String()); data != nil {
				return data, http.DetectContentType(data)
			}
		}
		return nil, ""
	}
	dir := filepath.Dir(p)
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil, ""
	}
	byName := map[string]string{}
	for _, e := range ents {
		if !e.IsDir() {
			byName[strings.ToLower(e.Name())] = e.Name()
		}
	}
	for _, name := range folderArtNames {
		if real, ok := byName[name]; ok {
			if data, err := os.ReadFile(filepath.Join(dir, real)); err == nil && len(data) > 0 && len(data) < 24<<20 {
				return data, http.DetectContentType(data)
			}
		}
	}
	return nil, ""
}

func fetchSmall(ctx context.Context, u string) []byte {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil
	}
	resp, err := musicHTTP.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 24<<20))
	if err != nil || len(data) == 0 || !strings.HasPrefix(http.DetectContentType(data), "image/") {
		return nil
	}
	return data
}

// readAudioHeader reads bit depth and sample rate from a FLAC, WAV, AIFF
// or DSF header (0 when the format doesn't say or isn't one of these).
func readAudioHeader(r io.Reader, isAudio bool, ext string) (bits, rate int) {
	if !isAudio {
		return 0, 0
	}
	head := make([]byte, 64<<10)
	n, _ := io.ReadFull(r, head)
	head = head[:n]
	switch {
	case len(head) >= 42 && bytes.HasPrefix(head, []byte("fLaC")):
		// STREAMINFO: 20 bits rate, 3 bits channels-1, 5 bits bps-1.
		si := head[8:]
		rate = int(si[10])<<12 | int(si[11])<<4 | int(si[12])>>4
		bits = int((si[12]&0x01)<<4|si[13]>>4) + 1
	case len(head) >= 12 && bytes.HasPrefix(head, []byte("ID3")) && ext == ".flac":
		// FLAC behind an ID3 tag: skip it.
		sz := int(head[6]&0x7f)<<21 | int(head[7]&0x7f)<<14 | int(head[8]&0x7f)<<7 | int(head[9]&0x7f)
		if off := 10 + sz; off+42 <= len(head) && bytes.HasPrefix(head[off:], []byte("fLaC")) {
			si := head[off+8:]
			rate = int(si[10])<<12 | int(si[11])<<4 | int(si[12])>>4
			bits = int((si[12]&0x01)<<4|si[13]>>4) + 1
		}
	case len(head) >= 12 && bytes.HasPrefix(head, []byte("RIFF")) && string(head[8:12]) == "WAVE":
		for off := 12; off+8 <= len(head); {
			id := string(head[off : off+4])
			sz := int(binary.LittleEndian.Uint32(head[off+4:]))
			if id == "fmt " && off+8+16 <= len(head) {
				f := head[off+8:]
				rate = int(binary.LittleEndian.Uint32(f[4:]))
				bits = int(binary.LittleEndian.Uint16(f[14:]))
				break
			}
			off += 8 + sz + sz%2
		}
	case len(head) >= 12 && bytes.HasPrefix(head, []byte("FORM")) && (string(head[8:12]) == "AIFF" || string(head[8:12]) == "AIFC"):
		for off := 12; off+8 <= len(head); {
			id := string(head[off : off+4])
			sz := int(binary.BigEndian.Uint32(head[off+4:]))
			if id == "COMM" && off+8+18 <= len(head) {
				c := head[off+8:]
				bits = int(binary.BigEndian.Uint16(c[6:]))
				rate = int(ieee80(c[8:18]))
				break
			}
			off += 8 + sz + sz%2
		}
	case len(head) >= 92 && bytes.HasPrefix(head, []byte("DSD ")):
		// DSF: "fmt " chunk at 28; sampling frequency at +28, bits at +32.
		if string(head[28:32]) == "fmt " {
			rate = int(binary.LittleEndian.Uint32(head[28+28:]))
			bits = 1
		}
	}
	if rate < 1000 || rate > 30_000_000 {
		rate = 0
	}
	if bits < 1 || bits > 64 {
		bits = 0
	}
	return bits, rate
}

// ieee80 decodes AIFF's 80-bit extended float (the sample rate).
func ieee80(b []byte) float64 {
	exp := int(binary.BigEndian.Uint16(b[0:2]) & 0x7fff)
	mant := binary.BigEndian.Uint64(b[2:10])
	if exp == 0 && mant == 0 {
		return 0
	}
	f := float64(mant) / float64(uint64(1)<<63)
	for e := exp - 16383; e > 0; e-- {
		f *= 2
	}
	return f
}

// PlayerCaptionTheme gives the windowed player's caption buttons the
// page's look: "light" over the music screen's light tone, else dark.
func (a *AppAPI) PlayerCaptionTheme(theme string) {
	ps := a.playerShell()
	ps.mu.Lock()
	w := ps.win
	ps.mu.Unlock()
	if w == nil || w.IsDestroyed() {
		return
	}
	if theme == "light" {
		w.SetWindowButtonsTheme(mygo.ThemeLight)
	} else {
		w.SetWindowButtonsTheme(mygo.ThemeDark)
	}
}
