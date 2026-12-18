package vfs

import (
	"bytes"
	"encoding/binary"
	"io"
	"path"
	"strings"
)

// VideoFacts is what a video file's container says about its dynamic
// range, read from its header (no decoding). Known is false when the
// container couldn't be read or doesn't say (a transport stream: a Blu-ray
// clip's Dolby Vision layer isn't declared in it).
type VideoFacts struct {
	Known     bool   `json:"known"`
	DV        bool   `json:"dv"`
	DVProfile int    `json:"dvProfile,omitempty"`
	Transfer  string `json:"transfer,omitempty"` // "pq", "hlg", "sdr" or "" (not stated)
}

// HdrFormat is the card label for the facts: "DV P8", "HDR10", "HLG",
// "SDR", or "" when they don't settle it.
func (f VideoFacts) HdrFormat() string {
	switch {
	case !f.Known:
		return ""
	case f.DV && f.DVProfile > 0:
		return "DV P" + itoa(f.DVProfile)
	case f.DV:
		return "DV"
	case f.Transfer == "pq":
		return "HDR10"
	case f.Transfer == "hlg":
		return "HLG"
	case f.Transfer == "sdr":
		return "SDR"
	}
	return ""
}

func itoa(n int) string {
	if n <= 0 {
		return "0"
	}
	var b [8]byte
	i := len(b)
	for n > 0 && i > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

const (
	sniffMKVHead = 3 << 20  // Matroska keeps Tracks near the start
	sniffMoovMax = 12 << 20 // the most of a moov box read (in one ranged request)
	sniffTSHead  = 1 << 20
)

// SniffVideo reads a video's container header for Dolby Vision
// configuration records and the declared transfer function.
func SniffVideo(r io.ReadSeeker, size int64, name string) VideoFacts {
	// The container by its first bytes (downloads are often misnamed: a
	// WebM saved as .mp4), else by the name.
	kind := strings.ToLower(path.Ext(strings.ReplaceAll(name, "\\", "/")))
	if head := readAt(r, 0, 12); len(head) >= 12 {
		switch {
		case bytes.Equal(head[:4], []byte{0x1A, 0x45, 0xDF, 0xA3}):
			kind = ".mkv"
		case string(head[4:8]) == "ftyp" || string(head[4:8]) == "moov" || string(head[4:8]) == "mdat" || string(head[4:8]) == "free":
			kind = ".mp4"
		case head[0] == 0x47 || head[4] == 0x47:
			kind = ".ts"
		}
	}
	switch kind {
	case ".mp4", ".m4v", ".mov":
		return sniffMP4(r, size)
	case ".mkv", ".webm":
		return sniffMKV(r)
	case ".ts", ".m2ts", ".mts":
		head := readAt(r, 0, sniffTSHead)
		if bytes.Contains(head, []byte("DOVI")) {
			return VideoFacts{Known: true, DV: true}
		}
	}
	return VideoFacts{}
}

func readAt(r io.ReadSeeker, off int64, n int) []byte {
	if _, err := r.Seek(off, io.SeekStart); err != nil {
		return nil
	}
	buf := make([]byte, n)
	got, _ := io.ReadFull(r, buf)
	return buf[:got]
}

// sniffMP4 walks the top-level boxes to moov (which may sit at the end)
// and reads it whole.
func sniffMP4(r io.ReadSeeker, size int64) VideoFacts {
	var off int64
	for i := 0; i < 64; i++ {
		if size > 0 && off+8 > size {
			break
		}
		h := readAt(r, off, 16)
		if len(h) < 8 {
			break
		}
		bsize := int64(binary.BigEndian.Uint32(h[:4]))
		typ := string(h[4:8])
		hdr := int64(8)
		if bsize == 1 && len(h) >= 16 {
			bsize = int64(binary.BigEndian.Uint64(h[8:16]))
			hdr = 16
		} else if bsize == 0 {
			if size <= 0 {
				break
			}
			bsize = size - off
		}
		if bsize < hdr {
			break
		}
		if typ == "moov" {
			n := bsize - hdr
			if n > sniffMoovMax {
				n = sniffMoovMax
			}
			return factsFromBoxes(readAt(r, off+hdr, int(n)))
		}
		off += bsize
	}
	return VideoFacts{}
}

// factsFromBoxes reads an MP4 moov: dvcC/dvvC/dvwC records (or dvh1/dvhe
// sample entries) and the colr nclx transfer characteristics.
func factsFromBoxes(moov []byte) VideoFacts {
	if len(moov) == 0 {
		return VideoFacts{}
	}
	f := VideoFacts{Known: true}
	for _, tag := range []string{"dvcC", "dvvC", "dvwC"} {
		if i := bytes.Index(moov, []byte(tag)); i >= 0 {
			f.DV = true
			if i+7 <= len(moov) {
				f.DVProfile = int(moov[i+6] >> 1)
			}
			break
		}
	}
	if !f.DV && (bytes.Contains(moov, []byte("dvh1")) || bytes.Contains(moov, []byte("dvhe")) || bytes.Contains(moov, []byte("dvav")) || bytes.Contains(moov, []byte("dva1"))) {
		f.DV = true
	}
	if i := bytes.Index(moov, []byte("colrnclx")); i >= 0 && i+14 <= len(moov) {
		f.Transfer = transferName(int(binary.BigEndian.Uint16(moov[i+10 : i+12])))
	}
	return f
}

// sniffMKV looks at Matroska's start: the Tracks element, its block
// addition mappings (BlockAddIDType "dvcC"/"dvvC", with the record in
// BlockAddIDExtraData) and Colour's TransferCharacteristics.
func sniffMKV(r io.ReadSeeker) VideoFacts {
	head := readAt(r, 0, sniffMKVHead)
	tracks := bytes.Index(head, []byte{0x16, 0x54, 0xAE, 0x6B})
	if tracks < 0 {
		return VideoFacts{}
	}
	f := VideoFacts{Known: true}
	body := head[tracks:]
	if bytes.Contains(body, []byte("dvcC")) || bytes.Contains(body, []byte("dvvC")) || bytes.Contains(body, []byte("dvwC")) {
		f.DV = true
		// BlockAddIDExtraData (0x41ED), a one-byte size, then the record.
		if i := bytes.Index(body, []byte{0x41, 0xED}); i >= 0 && i+3+3 <= len(body) && body[i+2]&0x80 != 0 {
			rec := body[i+3:]
			if len(rec) >= 3 {
				f.DVProfile = int(rec[2] >> 1)
			}
		}
	}
	// TransferCharacteristics (0x55BA) with a one-byte value.
	if i := bytes.Index(body, []byte{0x55, 0xBA, 0x81}); i >= 0 && i+4 <= len(body) {
		f.Transfer = transferName(int(body[i+3]))
	}
	return f
}

func transferName(tc int) string {
	switch tc {
	case 16:
		return "pq"
	case 18:
		return "hlg"
	case 1, 6, 14, 15, 13:
		return "sdr"
	}
	return ""
}
