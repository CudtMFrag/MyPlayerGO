package vfs

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// A Blu-ray disc folder ("原盘", a BDMV rip) is played as one film: the disc's
// playlists (BDMV/PLAYLIST/*.mpls) say which clips (BDMV/STREAM/*.m2ts) make
// up each title, with chapters and named tracks; the clip information files
// (BDMV/CLIPINF/*.clpi) give each clip's first timestamp. This file reads
// them through any source (a local folder, SMB, WebDAV) and picks the main
// feature.

// DiscFS reads the files of one disc; paths are slash-separated and relative
// to the disc's root (the folder holding BDMV).
type DiscFS interface {
	ReadFile(rel string) ([]byte, error)
	ReadDir(rel string) ([]fs.FileInfo, error)
}

// DiscStream is a track of a title, from its playlist's stream table.
type DiscStream struct {
	PID      int    `json:"pid"`
	Kind     string `json:"kind"` // video audio sub
	Codec    string `json:"codec"`
	Lang     string `json:"lang"`     // ISO 639-2 ("chi", "eng")
	Channels string `json:"channels"` // audio: "2.0", "5.1"...
	Format   string `json:"format"`   // video: "2160p", "1080p"; "HDR10"/"DV"
}

// DiscClip is one play item of a title: a clip and the part of it played.
type DiscClip struct {
	Clip string `json:"clip"` // "00800"
	// Start is where the part begins in the clip file (seconds from the
	// file's first timestamp), Length how long it plays.
	Start  float64 `json:"start"`
	Length float64 `json:"length"`
	Size   int64   `json:"size"`
}

// DiscChapter is a chapter mark of a title, in seconds from its start.
type DiscChapter struct {
	Time float64 `json:"time"`
}

// DiscTitle is one playlist of a disc.
type DiscTitle struct {
	Playlist string        `json:"playlist"` // "00800"
	Duration float64       `json:"duration"`
	Clips    []DiscClip    `json:"clips"`
	Chapters []DiscChapter `json:"chapters"`
	Streams  []DiscStream  `json:"streams"`
	Main     bool          `json:"main"`
	// Repeats says a clip appears more than once (a sign of an obfuscated
	// decoy playlist); Size is the clips' total size in bytes.
	Repeats bool  `json:"repeats,omitempty"`
	Size    int64 `json:"size"`
}

// DiscInfo is what playback needs of a disc: its titles, main one first,
// then the other distinct ones (extras) longest first.
type DiscInfo struct {
	Titles []DiscTitle `json:"titles"`
}

// Main returns the main feature.
func (d *DiscInfo) Main() *DiscTitle {
	if d == nil || len(d.Titles) == 0 {
		return nil
	}
	return &d.Titles[0]
}

// Title returns the title of a playlist ("00800"), or nil.
func (d *DiscInfo) Title(playlist string) *DiscTitle {
	if d == nil {
		return nil
	}
	for i := range d.Titles {
		if d.Titles[i].Playlist == playlist {
			return &d.Titles[i]
		}
	}
	return nil
}

const clock45k = 45000.0

// minExtraSec hides menu loops and logos from the extras list.
const minExtraSec = 60

func be16(b []byte, o int) int { return int(binary.BigEndian.Uint16(b[o:])) }
func be32(b []byte, o int) int { return int(binary.BigEndian.Uint32(b[o:])) }

var errShort = errors.New("bluray: truncated file")

// mplsItem is a play item as read from a playlist.
type mplsItem struct {
	clip    string
	stcID   int
	in, out int64
}

type mplsMark struct {
	item int
	ts   int64
}

type mplsFile struct {
	items   []mplsItem
	marks   []mplsMark
	streams []DiscStream
}

// parseMPLS reads a playlist: its play items, chapter marks and the stream
// table of the first play item.
func parseMPLS(b []byte) (*mplsFile, error) {
	if len(b) < 40 || string(b[0:4]) != "MPLS" {
		return nil, errors.New("bluray: not a playlist")
	}
	plStart, markStart := be32(b, 8), be32(b, 12)
	if plStart+10 > len(b) || markStart+6 > len(b) {
		return nil, errShort
	}
	out := &mplsFile{}
	nItems := be16(b, plStart+6)
	o := plStart + 10
	for i := 0; i < nItems; i++ {
		if o+2 > len(b) {
			return nil, errShort
		}
		ln := be16(b, o)
		end := o + 2 + ln
		if end > len(b) || ln < 32 {
			return nil, errShort
		}
		p := o + 2
		it := mplsItem{
			clip:  string(b[p : p+5]),
			stcID: int(b[p+11]),
			in:    int64(be32(b, p+12)),
			out:   int64(be32(b, p+16)),
		}
		multiAngle := b[p+10]&0x10 != 0
		q := p + 32
		if multiAngle && q+2 <= end {
			angles := int(b[q])
			q += 2 + 10*max(0, angles-1)
		}
		if i == 0 && q+16 <= end {
			out.streams = parseSTN(b[q:end])
		}
		out.items = append(out.items, it)
		o = end
	}
	nMarks := be16(b, markStart+4)
	o = markStart + 6
	for i := 0; i < nMarks && o+14 <= len(b); i++ {
		if b[o+1] == 1 { // an entry mark: a chapter
			out.marks = append(out.marks, mplsMark{item: be16(b, o+2), ts: int64(be32(b, o+4))})
		}
		o += 14
	}
	return out, nil
}

// parseSTN reads the primary video, primary audio and presentation-graphics
// (subtitle) entries of a stream table.
func parseSTN(b []byte) []DiscStream {
	if len(b) < 16 {
		return nil
	}
	nV, nA, nPG := int(b[4]), int(b[5]), int(b[6])
	nPIPPG := int(b[10])
	o := 16
	var out []DiscStream
	read := func(kind string) bool {
		if o+1 > len(b) {
			return false
		}
		eLen := int(b[o])
		if o+1+eLen+1 > len(b) {
			return false
		}
		entry := b[o+1 : o+1+eLen]
		o += 1 + eLen
		aLen := int(b[o])
		if o+1+aLen > len(b) {
			return false
		}
		attr := b[o+1 : o+1+aLen]
		o += 1 + aLen
		s := DiscStream{Kind: kind, PID: -1}
		if len(entry) >= 3 {
			switch entry[0] {
			case 1:
				s.PID = be16(entry, 1)
			case 2, 4:
				if len(entry) >= 5 {
					s.PID = be16(entry, 3)
				}
			case 3:
				if len(entry) >= 4 {
					s.PID = be16(entry, 2)
				}
			}
		}
		if len(attr) >= 1 {
			ct := attr[0]
			s.Codec = streamCodec(ct)
			switch kind {
			case "video":
				if len(attr) >= 2 {
					s.Format = videoFormat(attr[1] >> 4)
				}
				if ct == 0x24 && len(attr) >= 3 {
					switch attr[2] >> 4 {
					case 1:
						s.Format += " HDR10"
					case 2:
						s.Format += " DV"
					}
				}
			case "audio":
				if len(attr) >= 5 {
					s.Channels = audioChannels(attr[1] >> 4)
					s.Lang = string(attr[2:5])
				}
			case "sub":
				switch {
				case ct == 0x92 && len(attr) >= 5:
					s.Lang = string(attr[2:5])
				case len(attr) >= 4:
					s.Lang = string(attr[1:4])
				}
			}
		}
		s.Lang = strings.ToLower(strings.TrimSpace(strings.Trim(s.Lang, "\x00")))
		out = append(out, s)
		return true
	}
	for i := 0; i < nV; i++ {
		if !read("video") {
			return out
		}
	}
	for i := 0; i < nA; i++ {
		if !read("audio") {
			return out
		}
	}
	for i := 0; i < nPG+nPIPPG; i++ {
		if !read("sub") {
			return out
		}
	}
	return out
}

func streamCodec(ct byte) string {
	switch ct {
	case 0x01, 0x02:
		return "MPEG-2"
	case 0x1B:
		return "AVC"
	case 0x20:
		return "MVC"
	case 0xEA:
		return "VC-1"
	case 0x24:
		return "HEVC"
	case 0x80:
		return "LPCM"
	case 0x81:
		return "Dolby Digital"
	case 0x82:
		return "DTS"
	case 0x83:
		return "TrueHD"
	case 0x84, 0xA1:
		return "Dolby Digital Plus"
	case 0x85:
		return "DTS-HD HRA"
	case 0x86:
		return "DTS-HD MA"
	case 0xA2:
		return "DTS Express"
	case 0x90:
		return "PGS"
	case 0x91:
		return "IG"
	case 0x92:
		return "Text"
	}
	return fmt.Sprintf("0x%02X", ct)
}

func videoFormat(f byte) string {
	switch f {
	case 1:
		return "480i"
	case 2:
		return "576i"
	case 3:
		return "480p"
	case 4:
		return "1080i"
	case 5:
		return "720p"
	case 6:
		return "1080p"
	case 7:
		return "576p"
	case 8:
		return "2160p"
	}
	return ""
}

func audioChannels(f byte) string {
	switch f {
	case 1:
		return i18n.T("vfs.audio.mono")
	case 3:
		return i18n.T("vfs.audio.stereo")
	case 6, 12:
		return i18n.T("vfs.audio.multichannel")
	}
	return ""
}

// clpiStarts reads a clip information file's STC sequences: the first
// timestamp (45 kHz) and the length of each, in order.
func clpiStarts(b []byte) (starts, lengths []int64, err error) {
	if len(b) < 40 || string(b[0:4]) != "HDMV" {
		return nil, nil, errors.New("bluray: not a clip information file")
	}
	o := be32(b, 8)
	if o+6 > len(b) {
		return nil, nil, errShort
	}
	nATC := int(b[o+5])
	o += 6
	for a := 0; a < nATC; a++ {
		if o+6 > len(b) {
			return starts, lengths, errShort
		}
		nSTC := int(b[o+4])
		o += 6
		for s := 0; s < nSTC; s++ {
			if o+14 > len(b) {
				return starts, lengths, errShort
			}
			st, en := int64(be32(b, o+6)), int64(be32(b, o+10))
			starts = append(starts, st)
			lengths = append(lengths, en-st)
			o += 14
		}
	}
	return starts, lengths, nil
}

// ReadDisc reads a disc's playlists and picks the main feature. A disc with
// hundreds of decoy playlists is read concurrently.
func ReadDisc(d DiscFS) (*DiscInfo, error) {
	ents, err := d.ReadDir("BDMV/PLAYLIST")
	if err != nil {
		return nil, errors.New(i18n.T("vfs.err.bdPlaylistRead", err))
	}
	sizes := map[string]int64{}
	if st, err := d.ReadDir("BDMV/STREAM"); err == nil {
		for _, fi := range st {
			if n := strings.ToUpper(fi.Name()); strings.HasSuffix(n, ".M2TS") {
				sizes[strings.TrimSuffix(n, ".M2TS")] = fi.Size()
			}
		}
	}
	var names []string
	for _, fi := range ents {
		n := fi.Name()
		if !fi.IsDir() && strings.EqualFold(path.Ext(n), ".mpls") && fi.Size() >= 40 && fi.Size() < 1<<20 {
			names = append(names, n)
		}
	}
	if len(names) == 0 {
		return nil, errors.New(i18n.T("vfs.err.bdNoPlaylist"))
	}
	type parsed struct {
		name string
		f    *mplsFile
	}
	results := make([]parsed, len(names))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, n := range names {
		wg.Add(1)
		go func(i int, n string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			raw, err := d.ReadFile("BDMV/PLAYLIST/" + n)
			if err != nil {
				return
			}
			if f, err := parseMPLS(raw); err == nil && len(f.items) > 0 {
				results[i] = parsed{name: n, f: f}
			}
		}(i, n)
	}
	wg.Wait()

	var titles []DiscTitle
	for _, r := range results {
		if r.f == nil {
			continue
		}
		t := DiscTitle{Playlist: strings.TrimSuffix(strings.ToUpper(r.name), ".MPLS"), Streams: r.f.streams}
		seen := map[string]bool{}
		offsets := make([]float64, len(r.f.items))
		for i, it := range r.f.items {
			offsets[i] = t.Duration
			ln := float64(it.out-it.in) / clock45k
			if ln < 0 {
				ln = 0
			}
			c := strings.ToUpper(it.clip)
			if seen[c] {
				t.Repeats = true
			}
			seen[c] = true
			t.Clips = append(t.Clips, DiscClip{Clip: c, Length: ln, Size: sizes[c]})
			t.Duration += ln
		}
		for c := range seen {
			t.Size += sizes[c]
		}
		for _, m := range r.f.marks {
			if m.item < 0 || m.item >= len(r.f.items) {
				continue
			}
			at := offsets[m.item] + float64(m.ts-r.f.items[m.item].in)/clock45k
			if at < 0 || at > t.Duration {
				continue
			}
			if n := len(t.Chapters); n > 0 && at-t.Chapters[n-1].Time < 1 {
				continue // marks closer than a second apart are one chapter
			}
			t.Chapters = append(t.Chapters, DiscChapter{Time: at})
		}
		titles = append(titles, t)
	}
	if len(titles) == 0 {
		return nil, errors.New(i18n.T("vfs.err.bdPlaylistFailed"))
	}
	titles = rankTitles(titles)

	// Clip start times are needed for the titles that can be played.
	clips := map[string][]int64{}
	clipLens := map[string][]int64{}
	var mu sync.Mutex
	for _, t := range titles {
		for _, c := range t.Clips {
			clips[c.Clip] = nil
		}
	}
	for c := range clips {
		wg.Add(1)
		go func(c string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			raw, err := d.ReadFile("BDMV/CLIPINF/" + c + ".clpi")
			if err != nil {
				return
			}
			st, ln, _ := clpiStarts(raw)
			mu.Lock()
			clips[c], clipLens[c] = st, ln
			mu.Unlock()
		}(c)
	}
	wg.Wait()
	byName := map[string]*mplsFile{}
	for _, r := range results {
		if r.f != nil {
			byName[strings.TrimSuffix(strings.ToUpper(r.name), ".MPLS")] = r.f
		}
	}
	for ti := range titles {
		f := byName[titles[ti].Playlist]
		for ci := range titles[ti].Clips {
			it := f.items[ci]
			st, ln := clips[titles[ti].Clips[ci].Clip], clipLens[titles[ti].Clips[ci].Clip]
			titles[ti].Clips[ci].Start = clipOffset(it, st, ln)
		}
	}
	return &DiscInfo{Titles: titles}, nil
}

// clipOffset is where a play item begins in its clip file, in seconds from
// the file's first timestamp (the time mpv's EDL counts from).
func clipOffset(it mplsItem, starts, lengths []int64) float64 {
	if it.stcID >= len(starts) {
		if len(starts) == 0 {
			return 0
		}
		return max(0, float64(it.in-starts[0])/clock45k)
	}
	var before int64
	for i := 0; i < it.stcID; i++ {
		before += lengths[i]
	}
	return max(0, float64(before+it.in-starts[it.stcID])/clock45k)
}

// rankTitles orders the titles main feature first, then the distinct
// others (extras) longest first. Decoy playlists of obfuscated discs repeat
// clips or reorder the same clips; exact duplicates are dropped.
func rankTitles(ts []DiscTitle) []DiscTitle {
	var longest float64
	for _, t := range ts {
		if !t.Repeats && t.Duration > longest {
			longest = t.Duration
		}
	}
	if longest == 0 {
		for _, t := range ts {
			longest = max(longest, t.Duration)
		}
	}
	streams := func(t DiscTitle) int { return len(t.Streams) }
	score := func(t DiscTitle) (bool, int) {
		near := t.Duration >= longest*0.97 && !t.Repeats
		return near, streams(t)
	}
	sort.SliceStable(ts, func(i, j int) bool {
		ni, si := score(ts[i])
		nj, sj := score(ts[j])
		if ni != nj {
			return ni
		}
		if ni {
			// Among full-length candidates: the most tracks, the most
			// chapters, the fewest pieces, then the lowest number.
			if si != sj {
				return si > sj
			}
			if len(ts[i].Chapters) != len(ts[j].Chapters) {
				return len(ts[i].Chapters) > len(ts[j].Chapters)
			}
			if len(ts[i].Clips) != len(ts[j].Clips) {
				return len(ts[i].Clips) < len(ts[j].Clips)
			}
			return ts[i].Playlist < ts[j].Playlist
		}
		if ts[i].Repeats != ts[j].Repeats {
			return !ts[i].Repeats
		}
		if int(ts[i].Duration) != int(ts[j].Duration) {
			return ts[i].Duration > ts[j].Duration
		}
		return ts[i].Playlist < ts[j].Playlist
	})
	out := ts[:0:0]
	seen := map[string]bool{}
	for i, t := range ts {
		if i > 0 && (t.Duration < minExtraSec || t.Repeats) {
			continue
		}
		var key strings.Builder
		for _, c := range t.Clips {
			fmt.Fprintf(&key, "%s@%.1f+%.1f;", c.Clip, c.Start, c.Length)
		}
		// Same clips in another order (with the same length) is a decoy too.
		sorted := make([]string, len(t.Clips))
		for k, c := range t.Clips {
			sorted[k] = c.Clip
		}
		sort.Strings(sorted)
		alt := strings.Join(sorted, ",") + "|" + strconv.Itoa(int(t.Duration))
		if seen[key.String()] || seen[alt] {
			continue
		}
		seen[key.String()], seen[alt] = true, true
		t.Main = i == 0
		out = append(out, t)
	}
	return out
}

// DiscTarget is what mpv opens to play a title: the clip itself when the
// title is one whole clip, else an EDL joining the played parts of its
// clips (clipURL gives a clip's address: a file path or a gateway URL).
func DiscTarget(t *DiscTitle, clipURL func(clip string) string) string {
	if len(t.Clips) == 1 && t.Clips[0].Start < 0.5 {
		return clipURL(t.Clips[0].Clip)
	}
	var b strings.Builder
	b.WriteString("edl://!no_chapters")
	for _, c := range t.Clips {
		u := clipURL(c.Clip)
		fmt.Fprintf(&b, ";%%%d%%%s,start=%.6f,length=%.6f", len(u), u, c.Start, c.Length)
	}
	return b.String()
}

// DiscChapters is a title's chapters as an FFMETADATA file (mpv's
// --chapters-file reads it). Marks in the last seconds are dropped: discs
// often mark the very end.
func DiscChapters(t *DiscTitle) string {
	var b strings.Builder
	b.WriteString(";FFMETADATA1\n")
	var times []float64
	for _, c := range t.Chapters {
		if c.Time < t.Duration-5 || t.Duration == 0 {
			times = append(times, c.Time)
		}
	}
	for i, at := range times {
		end := t.Duration
		if i+1 < len(times) {
			end = times[i+1]
		}
		fmt.Fprintf(&b, "[CHAPTER]\nTIMEBASE=1/1000\nSTART=%d\nEND=%d\n", int64(at*1000), int64(end*1000))
	}
	return b.String()
}

// TrackLabel is a disc track's name for the player: its codec and channels
// ("TrueHD 多声道"), the language being shown separately.
func (s DiscStream) TrackLabel() string {
	parts := []string{s.Codec}
	if s.Channels != "" {
		parts = append(parts, s.Channels)
	}
	return strings.Join(parts, " ")
}

// ---- Sources ----

// LocalDiscFS reads a disc folder on this PC (or a UNC path).
type LocalDiscFS struct{ Root string }

func (l LocalDiscFS) ReadFile(rel string) ([]byte, error) {
	return os.ReadFile(filepath.Join(l.Root, filepath.FromSlash(rel)))
}

func (l LocalDiscFS) ReadDir(rel string) ([]fs.FileInfo, error) {
	ents, err := os.ReadDir(filepath.Join(l.Root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, err
	}
	out := make([]fs.FileInfo, 0, len(ents))
	for _, e := range ents {
		if fi, err := e.Info(); err == nil {
			out = append(out, fi)
		}
	}
	return out, nil
}

// SMBDiscFS reads a disc folder on an SMB share through the app's own
// client; SharePath is "share/path/to/disc".
type SMBDiscFS struct {
	Srv       store.MountServer
	SharePath string
}

func (s SMBDiscFS) split(rel string) (share, p string) {
	full := strings.Trim(strings.ReplaceAll(s.SharePath, "\\", "/"), "/")
	share, p, _ = strings.Cut(full, "/")
	p = strings.Trim(p+"/"+rel, "/")
	if p == "" {
		p = "."
	}
	return share, p
}

func (s SMBDiscFS) ReadFile(rel string) ([]byte, error) {
	share, p := s.split(rel)
	var out []byte
	err := withSMB(s.Srv, func(c *smbConn) error {
		sh, err := c.share(share)
		if err != nil {
			return err
		}
		f, err := sh.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		out, err = io.ReadAll(io.LimitReader(f, 16<<20))
		return err
	})
	return out, err
}

func (s SMBDiscFS) ReadDir(rel string) ([]fs.FileInfo, error) {
	share, p := s.split(rel)
	var out []fs.FileInfo
	err := withSMB(s.Srv, func(c *smbConn) error {
		sh, err := c.share(share)
		if err != nil {
			return err
		}
		out, err = sh.ReadDir(p)
		return err
	})
	return out, err
}

// statSMB reports whether share/path exists on srv.
func statSMB(srv store.MountServer, sharePath string) bool {
	share, p, _ := strings.Cut(strings.Trim(strings.ReplaceAll(sharePath, "\\", "/"), "/"), "/")
	if share == "" || p == "" {
		return false
	}
	err := withSMB(srv, func(c *smbConn) error {
		sh, err := c.share(share)
		if err != nil {
			return err
		}
		_, err = sh.Stat(p)
		return err
	})
	return err == nil
}

// DAVDiscFS reads a disc folder on a WebDAV server; Base is the disc
// folder's URL.
type DAVDiscFS struct {
	Srv  store.MountServer
	Base string
}

func (d DAVDiscFS) url(rel string) string {
	u := strings.TrimRight(d.Base, "/")
	for _, part := range strings.Split(strings.Trim(rel, "/"), "/") {
		if part != "" {
			u += "/" + url.PathEscape(part)
		}
	}
	return u
}

func (d DAVDiscFS) ReadFile(rel string) ([]byte, error) {
	req, err := http.NewRequest("GET", d.url(rel), nil)
	if err != nil {
		return nil, err
	}
	if d.Srv.Username != "" {
		req.SetBasicAuth(d.Srv.Username, d.Srv.Password)
	}
	resp, err := clientFor(d.Srv).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, httpStatusErr(resp.StatusCode, "WebDAV")
	}
	return io.ReadAll(io.LimitReader(resp.Body, 16<<20))
}

type davInfo struct {
	name string
	size int64
	dir  bool
	mod  time.Time
}

func (i davInfo) Name() string       { return i.name }
func (i davInfo) Size() int64        { return i.size }
func (i davInfo) Mode() fs.FileMode  { return map[bool]fs.FileMode{true: fs.ModeDir, false: 0}[i.dir] }
func (i davInfo) ModTime() time.Time { return i.mod }
func (i davInfo) IsDir() bool        { return i.dir }
func (i davInfo) Sys() any           { return nil }

func (d DAVDiscFS) ReadDir(rel string) ([]fs.FileInfo, error) {
	target := d.url(rel) + "/"
	ms, err := propfind(d.Srv, target, "1")
	if err != nil {
		return nil, err
	}
	self, _ := url.Parse(target)
	var out []fs.FileInfo
	for _, r := range ms.Responses {
		href, err := url.Parse(strings.TrimSpace(r.Href))
		if err != nil {
			continue
		}
		abs := self.ResolveReference(href)
		if strings.TrimRight(abs.Path, "/") == strings.TrimRight(self.Path, "/") {
			continue
		}
		var prop davProp
		for _, ps := range r.Propstat {
			if ps.Status == "" || strings.Contains(ps.Status, " 200") {
				prop = ps.Prop
				break
			}
		}
		name := path.Base(strings.TrimRight(abs.Path, "/"))
		if dec, err := url.PathUnescape(name); err == nil {
			name = dec
		}
		size, _ := strconv.ParseInt(strings.TrimSpace(prop.ContentLength), 10, 64)
		mod, _ := http.ParseTime(prop.LastModified)
		out = append(out, davInfo{name: name, size: size, dir: prop.ResourceType.Collection != nil || strings.HasSuffix(href.Path, "/"), mod: mod})
	}
	return out, nil
}

// ---- Disc cache ----

var discCache = struct {
	sync.Mutex
	m map[string]discEntry
}{m: map[string]discEntry{}}

type discEntry struct {
	info *DiscInfo
	at   time.Time
}

// ReadDiscCached reads a disc once per key (its stable address) for a
// while: picking another title or resuming doesn't read it again.
func ReadDiscCached(key string, d DiscFS) (*DiscInfo, error) {
	discCache.Lock()
	e, ok := discCache.m[key]
	discCache.Unlock()
	if ok && time.Since(e.at) < 30*time.Minute {
		return e.info, nil
	}
	info, err := ReadDisc(d)
	if err != nil {
		return nil, err
	}
	discCache.Lock()
	discCache.m[key] = discEntry{info: info, at: time.Now()}
	discCache.Unlock()
	return info, nil
}
