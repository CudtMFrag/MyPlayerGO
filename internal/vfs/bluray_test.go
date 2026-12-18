package vfs

import (
	"encoding/binary"
	"strings"
	"testing"
)

func TestRankTitlesAndDiscTarget(t *testing.T) {
	// Main feature (multi-clip seamless branching), decoy (repeats clip), and extra.
	decoy := DiscTitle{
		Playlist: "00100",
		Duration: 7200,
		Repeats:  true,
		Clips:    []DiscClip{{Clip: "00001", Length: 3600}, {Clip: "00001", Length: 3600}},
		Streams:  []DiscStream{{PID: 0x1011, Kind: "video"}},
	}
	main := DiscTitle{
		Playlist: "00800",
		Duration: 7150,
		Clips: []DiscClip{
			{Clip: "00010", Start: 0, Length: 3500},
			{Clip: "00011", Start: 1.5, Length: 3650},
		},
		Chapters: []DiscChapter{{Time: 0}, {Time: 1800}, {Time: 3600}},
		Streams: []DiscStream{
			{PID: 0x1011, Kind: "video", Codec: "HEVC", Format: "2160p DV"},
			{PID: 0x1100, Kind: "audio", Codec: "TrueHD", Lang: "eng", Channels: "多声道"},
			{PID: 0x1200, Kind: "sub", Codec: "PGS", Lang: "chi"},
		},
	}
	// Exact clip-set reorder decoy with same duration should be deduped.
	reordered := DiscTitle{
		Playlist: "00801",
		Duration: 7150,
		Clips: []DiscClip{
			{Clip: "00011", Start: 1.5, Length: 3650},
			{Clip: "00010", Start: 0, Length: 3500},
		},
		Streams: []DiscStream{{PID: 0x1011, Kind: "video"}},
	}
	extra := DiscTitle{
		Playlist: "00810",
		Duration: 600,
		Clips:    []DiscClip{{Clip: "00050", Start: 0, Length: 600}},
	}
	shortLogo := DiscTitle{
		Playlist: "00001",
		Duration: 15,
		Clips:    []DiscClip{{Clip: "00002", Start: 0, Length: 15}},
	}

	ranked := rankTitles([]DiscTitle{shortLogo, decoy, reordered, extra, main})
	if len(ranked) != 2 {
		t.Fatalf("expected 2 ranked titles (main + extra), got %d: %+v", len(ranked), ranked)
	}
	if ranked[0].Playlist != "00800" || !ranked[0].Main {
		t.Fatalf("expected 00800 as main, got %+v", ranked[0])
	}
	if ranked[1].Playlist != "00810" || ranked[1].Main {
		t.Fatalf("expected 00810 as extra, got %+v", ranked[1])
	}

	// Single-clip target is direct URL; multi-clip target is EDL.
	singleURL := DiscTarget(&ranked[1], func(clip string) string { return "http://127.0.0.1/s/" + clip + ".m2ts" })
	if singleURL != "http://127.0.0.1/s/00050.m2ts" {
		t.Fatalf("unexpected single clip target: %q", singleURL)
	}
	edl := DiscTarget(&ranked[0], func(clip string) string { return "http://127.0.0.1/s/" + clip + ".m2ts" })
	if !strings.HasPrefix(edl, "edl://!no_chapters;") || !strings.Contains(edl, "00010.m2ts") || !strings.Contains(edl, "00011.m2ts") {
		t.Fatalf("unexpected EDL target: %q", edl)
	}

	// Chapters FFMETADATA generation.
	ch := DiscChapters(&ranked[0])
	if !strings.HasPrefix(ch, ";FFMETADATA1\n") || strings.Count(ch, "[CHAPTER]") != 3 {
		t.Fatalf("unexpected chapters output:\n%s", ch)
	}
}

func TestParseMPLSMinimal(t *testing.T) {
	// Build a minimal valid MPLS with 1 PlayItem (clip 00800, 10s) and 2 chapter marks.
	plStart := 40
	// PlayList: 4-byte length + 2 reserved + 2 nItems + 2 nSubPaths = 10 bytes, then 1 PlayItem.
	// PlayItem: 2-byte len (32) + 5 clip + 4 codec + 2 flags/misc + 1 stcID + 4 in + 4 out + 12 UO/misc = 34 bytes.
	pi := make([]byte, 34)
	binary.BigEndian.PutUint16(pi[0:], 32)
	copy(pi[2:7], "00800")
	copy(pi[7:11], "M2TS")
	binary.BigEndian.PutUint32(pi[14:], 45000)    // in = 1.0s
	binary.BigEndian.PutUint32(pi[18:], 45000*11) // out = 11.0s
	pl := make([]byte, 10+len(pi))
	binary.BigEndian.PutUint32(pl[0:], uint32(len(pl)-4))
	binary.BigEndian.PutUint16(pl[6:], 1)
	copy(pl[10:], pi)

	markStart := plStart + len(pl)
	// PlayListMark: 4-byte len + 2 nMarks + 2*14 bytes.
	mk := make([]byte, 6+2*14)
	binary.BigEndian.PutUint32(mk[0:], uint32(len(mk)-4))
	binary.BigEndian.PutUint16(mk[4:], 2)
	// Mark 0 at 1.0s (offset 0s)
	mk[6+1] = 1
	binary.BigEndian.PutUint32(mk[6+4:], 45000)
	// Mark 1 at 6.0s (offset 5s)
	mk[6+14+1] = 1
	binary.BigEndian.PutUint32(mk[6+14+4:], 45000*6)

	buf := make([]byte, markStart+len(mk))
	copy(buf[0:8], "MPLS0200")
	binary.BigEndian.PutUint32(buf[8:], uint32(plStart))
	binary.BigEndian.PutUint32(buf[12:], uint32(markStart))
	copy(buf[plStart:], pl)
	copy(buf[markStart:], mk)

	f, err := parseMPLS(buf)
	if err != nil {
		t.Fatalf("parseMPLS failed: %v", err)
	}
	if len(f.items) != 1 || f.items[0].clip != "00800" || f.items[0].out-f.items[0].in != 45000*10 {
		t.Fatalf("unexpected items: %+v", f.items)
	}
	if len(f.marks) != 2 || f.marks[1].ts != 45000*6 {
		t.Fatalf("unexpected marks: %+v", f.marks)
	}
}
