// Package subtrans translates subtitles: it reads the lines of a text
// subtitle (a file, or a track inside a Matroska film), has them translated
// (Microsoft, or an AI service of the user's), and writes them as a
// subtitle file for mpv.
package subtrans

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"slices"
	"strings"
	"sync"
)

// Cue is one line of a subtitle, times in seconds. Text is plain, with \n
// between its lines.
type Cue struct {
	Start, End float64
	Text       string
}

var (
	// ErrNoIndex: the film doesn't say where its subtitle's lines are, so
	// reading them would mean reading the whole film.
	ErrNoIndex = errors.New("subtitle not indexed")
	// ErrNotText: the track holds pictures, or isn't there.
	ErrNotText = errors.New("not a text subtitle")
	errBad     = errors.New("damaged Matroska file")
)

// Matroska element IDs.
const (
	idEBML        = 0x1A45DFA3
	idSegment     = 0x18538067
	idSeekHead    = 0x114D9B74
	idSeek        = 0x4DBB
	idSeekID      = 0x53AB
	idSeekPos     = 0x53AC
	idInfo        = 0x1549A966
	idScale       = 0x2AD7B1
	idTracks      = 0x1654AE6B
	idTrackEntry  = 0xAE
	idTrackNumber = 0xD7
	idTrackType   = 0x83
	idCodecID     = 0x86
	idEncodings   = 0x6D80
	idEncoding    = 0x6240
	idCompression = 0x5034
	idCompAlgo    = 0x4254
	idCompSet     = 0x4255
	idCues        = 0x1C53BB6B
	idCuePoint    = 0xBB
	idCueTime     = 0xB3
	idCueTrackPos = 0xB7
	idCueTrack    = 0xF7
	idCueCluster  = 0xF1
	idCueRel      = 0xF0
	idCluster     = 0x1F43B675
	idTimecode    = 0xE7
	idBlockGroup  = 0xA0
	idBlock       = 0xA1
	idBlockDur    = 0x9B
	idSimpleBlock = 0xA3
)

const (
	unknownSize = int64(-1)
	maxElement  = 64 << 20 // the largest index read whole
	blockGuess  = 4 << 10  // a subtitle block is nearly always smaller
	readers     = 6
)

// vint reads an EBML number; keep leaves its length marker in (IDs).
func vint(b []byte, keep bool) (v int64, n int, ok bool) {
	if len(b) == 0 || b[0] == 0 {
		return 0, 0, false
	}
	n = 1
	for m := byte(0x80); b[0]&m == 0; m >>= 1 {
		n++
	}
	if len(b) < n {
		return 0, 0, false
	}
	first := b[0]
	if !keep {
		first &= byte(0xFF >> n)
	}
	u := uint64(first)
	ones := first == byte(0xFF>>n)
	for _, c := range b[1:n] {
		u = u<<8 | uint64(c)
		ones = ones && c == 0xFF
	}
	if !keep && ones {
		return unknownSize, n, true
	}
	return int64(u), n, true
}

// element parses the header at the start of b: its ID, its data's size and
// where the data starts.
func element(b []byte) (id, size int64, hdr int, ok bool) {
	id, n, ok := vint(b, true)
	if !ok || n > 4 {
		return 0, 0, 0, false
	}
	size, m, ok := vint(b[n:], false)
	return id, size, n + m, ok
}

// children calls fn for each element inside data.
func children(data []byte, fn func(id int64, d []byte)) {
	for len(data) > 0 {
		id, size, hdr, ok := element(data)
		if !ok || size < 0 || int64(len(data)-hdr) < size {
			return
		}
		fn(id, data[hdr:hdr+int(size)])
		data = data[hdr+int(size):]
	}
}

func uintOf(d []byte) int64 {
	var v int64
	for _, c := range d {
		v = v<<8 | int64(c)
	}
	return v
}

type mkvTrack struct {
	number int64
	kind   int64
	codec  string
	zlib   bool
	strip  []byte // header stripping: these bytes start every block
}

func (t mkvTrack) text() bool {
	return strings.HasPrefix(t.codec, "S_TEXT/") || t.codec == "S_ASS" || t.codec == "S_SSA"
}

type cuePos struct{ time, cluster, rel int64 }

type mkv struct {
	r      io.ReaderAt
	size   int64
	seg    int64 // where the Segment's data starts
	first  int64 // the first cluster, 0 if not seen
	scale  int64 // nanoseconds per tick
	tracks []mkvTrack
	cues   []byte
}

func (m *mkv) read(off int64, n int) ([]byte, error) {
	if off < 0 || off >= m.size {
		return nil, errBad
	}
	b := make([]byte, min(int64(n), m.size-off))
	k, err := m.r.ReadAt(b, off)
	if k == len(b) {
		err = nil
	}
	return b[:k], err
}

// whole reads the data of the element at off, which must be id.
func (m *mkv) whole(off, id int64) ([]byte, error) {
	h, err := m.read(off, 16)
	if err != nil {
		return nil, err
	}
	got, size, hdr, ok := element(h)
	if !ok || got != id || size < 0 || size > maxElement {
		return nil, errBad
	}
	return m.read(off+int64(hdr), int(size))
}

func openMKV(r io.ReaderAt, size int64) (*mkv, error) {
	m := &mkv{r: r, size: size, scale: 1_000_000}
	h, err := m.read(0, 64)
	if err != nil {
		return nil, err
	}
	id, n, hdr, ok := element(h)
	if !ok || id != idEBML || n < 0 {
		return nil, ErrNotText
	}
	off := int64(hdr) + n
	if h, err = m.read(off, 16); err != nil {
		return nil, err
	}
	id, _, hdr, ok = element(h)
	if !ok || id != idSegment {
		return nil, errBad
	}
	m.seg = off + int64(hdr)
	at := map[int64]int64{} // what the seek head says is where
	for off = m.seg; off < size; {
		if h, err = m.read(off, 16); err != nil {
			return nil, err
		}
		id, n, hdr, ok := element(h)
		if !ok {
			return nil, errBad
		}
		if id == idCluster {
			m.first = off
			break
		}
		if n < 0 {
			return nil, errBad
		}
		switch id {
		case idSeekHead:
			d, err := m.whole(off, id)
			if err != nil {
				return nil, err
			}
			children(d, func(id int64, d []byte) {
				if id != idSeek {
					return
				}
				var what, pos int64
				children(d, func(id int64, d []byte) {
					switch id {
					case idSeekID:
						what = uintOf(d)
					case idSeekPos:
						pos = m.seg + uintOf(d)
					}
				})
				at[what] = pos
			})
		case idInfo, idTracks, idCues:
			at[id] = off
		}
		off += int64(hdr) + n
	}
	if p := at[idInfo]; p > 0 {
		if d, err := m.whole(p, idInfo); err == nil {
			children(d, func(id int64, d []byte) {
				if id == idScale && uintOf(d) > 0 {
					m.scale = uintOf(d)
				}
			})
		}
	}
	d, err := m.whole(at[idTracks], idTracks)
	if err != nil {
		return nil, err
	}
	children(d, func(id int64, d []byte) {
		if id == idTrackEntry {
			m.tracks = append(m.tracks, parseTrack(d))
		}
	})
	if p := at[idCues]; p > 0 {
		m.cues, _ = m.whole(p, idCues)
	}
	return m, nil
}

func parseTrack(d []byte) mkvTrack {
	var t mkvTrack
	children(d, func(id int64, d []byte) {
		switch id {
		case idTrackNumber:
			t.number = uintOf(d)
		case idTrackType:
			t.kind = uintOf(d)
		case idCodecID:
			t.codec = strings.TrimRight(string(d), "\x00")
		case idEncodings:
			children(d, func(id int64, d []byte) {
				if id != idEncoding {
					return
				}
				children(d, func(id int64, d []byte) {
					if id != idCompression {
						return
					}
					algo := int64(0)
					children(d, func(id int64, d []byte) {
						switch id {
						case idCompAlgo:
							algo = uintOf(d)
						case idCompSet:
							t.strip = d
						}
					})
					t.zlib = algo == 0
				})
			})
		}
	})
	return t
}

// positions are the places of a track's blocks, from the film's index.
func (m *mkv) positions(track int64) []cuePos {
	var out []cuePos
	children(m.cues, func(id int64, d []byte) {
		if id != idCuePoint {
			return
		}
		var t int64
		var here []cuePos
		children(d, func(id int64, d []byte) {
			switch id {
			case idCueTime:
				t = uintOf(d)
			case idCueTrackPos:
				var tr int64
				p := cuePos{rel: -1}
				children(d, func(id int64, d []byte) {
					switch id {
					case idCueTrack:
						tr = uintOf(d)
					case idCueCluster:
						p.cluster = uintOf(d)
					case idCueRel:
						p.rel = uintOf(d)
					}
				})
				if tr == track && p.rel >= 0 {
					here = append(here, p)
				}
			}
		})
		for _, p := range here {
			p.time = t
			out = append(out, p)
		}
	})
	return out
}

// block reads a block's data and duration (ticks) from the element at the
// start of b; ok false: another track's, or not a block.
func (t mkvTrack) block(id int64, d []byte) (payload []byte, rel, dur int64, ok bool) {
	raw := d
	if id == idBlockGroup {
		raw = nil
		children(d, func(id int64, d []byte) {
			switch id {
			case idBlock:
				raw = d
			case idBlockDur:
				dur = uintOf(d)
			}
		})
	} else if id != idSimpleBlock {
		return nil, 0, 0, false
	}
	num, n, good := vint(raw, false)
	if !good || num != t.number || len(raw) < n+3 {
		return nil, 0, 0, false
	}
	rel = int64(int16(binary.BigEndian.Uint16(raw[n:])))
	payload = raw[n+3:]
	switch {
	case t.zlib:
		zr, err := zlib.NewReader(bytes.NewReader(payload))
		if err != nil {
			return nil, 0, 0, false
		}
		if payload, err = io.ReadAll(io.LimitReader(zr, 1<<20)); err != nil {
			return nil, 0, 0, false
		}
	case len(t.strip) > 0:
		payload = append(slices.Clone(t.strip), payload...)
	}
	return payload, rel, dur, true
}

// cue makes a line of a block's text ("" for one with nothing to say).
func (m *mkv) cue(t mkvTrack, ticks, dur int64, payload []byte) Cue {
	s := strings.TrimRight(string(payload), "\x00")
	if strings.HasSuffix(t.codec, "ASS") || strings.HasSuffix(t.codec, "SSA") {
		// ReadOrder,Layer,Style,Name,MarginL,MarginR,MarginV,Effect,Text
		f := strings.SplitN(s, ",", 9)
		if len(f) < 9 {
			return Cue{}
		}
		s = plainASS(f[8])
	} else {
		s = plainText(s)
	}
	sec := func(v int64) float64 { return float64(v) * float64(m.scale) / 1e9 }
	return Cue{Start: sec(ticks), End: sec(ticks + dur), Text: s}
}

// ReadMKV reads a text subtitle track out of a Matroska film. number is
// the track's number in the file (0: the nth subtitle track, from 1). Only
// the index and the lines themselves are read; walk allows going through a
// film without an index (a local file).
func ReadMKV(ctx context.Context, r io.ReaderAt, size int64, number int64, nth int, walk bool) ([]Cue, error) {
	m, err := openMKV(r, size)
	if err != nil {
		return nil, err
	}
	var track *mkvTrack
	seen := 0
	for i, t := range m.tracks {
		if t.kind != 17 {
			continue
		}
		seen++
		if number > 0 && t.number == number || number <= 0 && seen == nth {
			track = &m.tracks[i]
			break
		}
	}
	if track == nil || !track.text() {
		return nil, ErrNotText
	}
	pos := m.positions(track.number)
	var out []Cue
	switch {
	case len(pos) > 0:
		out, err = m.readAt(ctx, *track, pos)
	case walk && m.first > 0:
		out, err = m.walk(ctx, *track)
	default:
		return nil, ErrNoIndex
	}
	if err != nil {
		return nil, err
	}
	return tidy(out), nil
}

// readAt reads the blocks at pos, a few at a time.
func (m *mkv) readAt(ctx context.Context, t mkvTrack, pos []cuePos) ([]Cue, error) {
	out := make([]Cue, len(pos))
	var (
		mu    sync.Mutex
		first error
		start = map[int64]int64{} // cluster → where its data starts
		wg    sync.WaitGroup
		next  = make(chan int)
	)
	one := func(p cuePos) (Cue, error) {
		mu.Lock()
		data, ok := start[p.cluster]
		mu.Unlock()
		if !ok {
			h, err := m.read(m.seg+p.cluster, 16)
			if err != nil {
				return Cue{}, err
			}
			id, _, hdr, ok := element(h)
			if !ok || id != idCluster {
				return Cue{}, errBad
			}
			data = m.seg + p.cluster + int64(hdr)
			mu.Lock()
			start[p.cluster] = data
			mu.Unlock()
		}
		b, err := m.read(data+p.rel, blockGuess)
		if err != nil {
			return Cue{}, err
		}
		id, n, hdr, ok := element(b)
		if !ok || n < 0 || n > 1<<20 {
			return Cue{}, errBad
		}
		if int64(len(b)-hdr) < n {
			if b, err = m.read(data+p.rel, hdr+int(n)); err != nil {
				return Cue{}, err
			}
			if int64(len(b)-hdr) < n {
				return Cue{}, errBad
			}
		}
		payload, _, dur, ok := t.block(id, b[hdr:hdr+int(n)])
		if !ok {
			return Cue{}, nil
		}
		return m.cue(t, p.time, dur, payload), nil
	}
	for range readers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				c, err := one(pos[i])
				mu.Lock()
				if err != nil && first == nil {
					first = err
				}
				out[i] = c
				mu.Unlock()
			}
		}()
	}
	for i := range pos {
		mu.Lock()
		stop := first != nil
		mu.Unlock()
		if stop || ctx.Err() != nil {
			break
		}
		next <- i
	}
	close(next)
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return out, first
}

// walk goes through every cluster, reading little more than the headers.
func (m *mkv) walk(ctx context.Context, t mkvTrack) ([]Cue, error) {
	const window = 64 << 10
	var buf []byte
	var at int64
	peek := func(off int64, n int) []byte {
		if off < at || off+int64(n) > at+int64(len(buf)) {
			buf, _ = m.read(off, max(window, n))
			at = off
		}
		b := buf[off-at:]
		return b[:min(n, len(b))]
	}
	var out []Cue
	var base int64
	for off := m.first; off < m.size; {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		id, n, hdr, ok := element(peek(off, 16))
		if !ok {
			break
		}
		if id == idCluster {
			off += int64(hdr) // into it: its blocks come next
			continue
		}
		if n < 0 {
			break
		}
		switch id {
		case idTimecode:
			base = uintOf(peek(off+int64(hdr), int(min(n, 8))))
		case idBlockGroup, idSimpleBlock:
			// Another track's blocks are told by their first bytes.
			if n < 1<<20 {
				h := peek(off+int64(hdr), int(min(n, 32)))
				if id == idBlockGroup {
					if bid, _, bh, ok := element(h); ok && bid == idBlock {
						h = h[bh:]
					}
				}
				if num, _, ok := vint(h, false); ok && num == t.number {
					if payload, rel, dur, ok := t.block(id, peek(off+int64(hdr), int(n))); ok {
						out = append(out, m.cue(t, base+rel, dur, payload))
					}
				}
			}
		}
		off += int64(hdr) + n
	}
	return out, nil
}

// tidy sorts the lines, drops empty ones, and ends those without a length.
func tidy(cues []Cue) []Cue {
	cues = slices.DeleteFunc(cues, func(c Cue) bool { return strings.TrimSpace(c.Text) == "" })
	slices.SortStableFunc(cues, func(a, b Cue) int {
		switch {
		case a.Start < b.Start:
			return -1
		case a.Start > b.Start:
			return 1
		}
		return 0
	})
	for i := range cues {
		if cues[i].End > cues[i].Start {
			continue
		}
		cues[i].End = cues[i].Start + 5
		if i+1 < len(cues) && cues[i+1].Start > cues[i].Start {
			cues[i].End = min(cues[i].End, cues[i+1].Start)
		}
	}
	return cues
}
