package vfs

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func box(typ string, payload []byte) []byte {
	b := make([]byte, 8, 8+len(payload))
	binary.BigEndian.PutUint32(b, uint32(8+len(payload)))
	copy(b[4:], typ)
	return append(b, payload...)
}

func TestSniffMP4(t *testing.T) {
	colr := box("colr", append([]byte("nclx"), 0, 9, 0, 16, 0, 9, 0))
	dvcc := box("dvcC", []byte{1, 0, 8<<1 | 0, 0x35, 0, 0, 0, 0})
	hvc1 := box("hvc1", append(append(make([]byte, 78), colr...), dvcc...))
	moov := box("moov", box("trak", hvc1))
	file := append(append(box("ftyp", []byte("isom0000")), box("mdat", make([]byte, 1000))...), moov...)
	f := SniffVideo(bytes.NewReader(file), int64(len(file)), "a.mp4")
	if !f.Known || !f.DV || f.DVProfile != 8 || f.Transfer != "pq" || f.HdrFormat() != "DV P8" {
		t.Fatalf("dv mp4: %+v", f)
	}
	// A YouTube HDR10 demo named "Dolby Vision": PQ, no DV record.
	moov2 := box("moov", box("trak", box("hvc1", append(make([]byte, 78), colr...))))
	file2 := append(box("ftyp", []byte("isom0000")), moov2...)
	f2 := SniffVideo(bytes.NewReader(file2), int64(len(file2)), "The Craziest Dolby Vision.mp4")
	if !f2.Known || f2.DV || f2.HdrFormat() != "HDR10" {
		t.Fatalf("hdr10 mp4: %+v", f2)
	}
}

func TestSniffMKV(t *testing.T) {
	head := []byte{0x1A, 0x45, 0xDF, 0xA3, 0x80, 0x16, 0x54, 0xAE, 0x6B, 0x90}
	head = append(head, 0x55, 0xBA, 0x81, 16)
	f := SniffVideo(bytes.NewReader(head), int64(len(head)), "x.mkv")
	if !f.Known || f.DV || f.Transfer != "pq" {
		t.Fatalf("mkv pq: %+v", f)
	}
	dv := append(append([]byte{}, head...), 0x41, 0xE7, 0x84)
	dv = append(dv, []byte("dvcC")...)
	dv = append(dv, 0x41, 0xED, 0x98, 1, 0, 7<<1, 0)
	f = SniffVideo(bytes.NewReader(dv), int64(len(dv)), "x.mkv")
	if !f.DV || f.DVProfile != 7 {
		t.Fatalf("mkv dv: %+v", f)
	}
	if f := SniffVideo(bytes.NewReader([]byte("junk")), 4, "x.mkv"); f.Known {
		t.Fatalf("junk known: %+v", f)
	}
}
