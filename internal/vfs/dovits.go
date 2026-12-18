package vfs

import (
	"encoding/binary"
	"io"
)

// Dolby Vision on Blu-ray clips. A UHD disc's dual-layer Dolby Vision
// (profile 7) puts the enhancement layer — and with it the RPU, the dynamic
// metadata — on a second HEVC stream (PID 0x1015 beside the base layer's
// 0x1011), but its PMT doesn't say so: players learn it from the disc's
// clip information. FFmpeg (and so mpv) only learns it from a Dolby Vision
// video stream descriptor in the PMT, so it played such clips as their
// HDR10 base layer: no EL, no RPU. The gateway therefore rewrites the PMTs
// of the disc clips it serves to carry that descriptor on the EL stream,
// exactly as a Dolby-authored transport stream does (stream type 0x06, a
// "DOVI" registration descriptor, descriptor 0xB0 naming the base layer as
// the dependency). The clip's bytes keep their length and position, so
// ranged reads and seeking work unchanged.

const (
	tsPacket  = 192 // m2ts: 4-byte timestamp header + 188-byte TS packet
	tsContext = 16  // packets read around a range to see whole PMT sections
)

// DoviTS wraps a disc clip (an .m2ts) for reading with rewritten PMTs.
type DoviTS struct {
	R    io.ReaderAt
	Size int64
}

func (d DoviTS) ReadAt(p []byte, off int64) (int, error) {
	if off >= d.Size {
		return 0, io.EOF
	}
	start := max(0, (off/tsPacket-tsContext)*tsPacket)
	end := min(d.Size, ((off+int64(len(p))+tsPacket-1)/tsPacket+tsContext)*tsPacket)
	buf := make([]byte, end-start)
	n, err := d.R.ReadAt(buf, start)
	if n < len(buf) && err != nil && err != io.EOF {
		// Fall back to the plain bytes for what could be read.
		if int64(n) <= off-start {
			return 0, err
		}
	}
	buf = buf[:n]
	rewriteDoviPMT(buf)
	if off-start >= int64(len(buf)) {
		return 0, io.EOF
	}
	c := copy(p, buf[off-start:])
	if c < len(p) {
		return c, io.EOF
	}
	return c, nil
}

// tsPayload returns where packet i's payload starts and whether it starts
// a section (PUSI); ok is false for a packet without payload.
func tsPayload(pkt []byte) (pid int, pusi bool, at int, ok bool) {
	if len(pkt) < tsPacket || pkt[4] != 0x47 {
		return 0, false, 0, false
	}
	ts := pkt[4:]
	pid = int(ts[1]&0x1f)<<8 | int(ts[2])
	pusi = ts[1]&0x40 != 0
	afc := (ts[3] >> 4) & 3
	at = 4
	if afc&2 != 0 {
		at += 1 + int(ts[4])
	}
	if afc&1 == 0 || at >= 188 {
		return pid, pusi, 0, false
	}
	return pid, pusi, 4 + at, true
}

// rewriteDoviPMT rewrites, in place, every PMT section wholly inside buf
// (whose packets start at multiples of tsPacket).
func rewriteDoviPMT(buf []byte) {
	for i := 0; i+tsPacket <= len(buf); i += tsPacket {
		pid, pusi, at, ok := tsPayload(buf[i : i+tsPacket])
		if !ok || !pusi || pid == 0 || pid == 0x1fff {
			continue
		}
		ptr := int(buf[i+at])
		s0 := i + at + 1 + ptr
		if s0+3 > i+tsPacket || buf[s0] != 0x02 { // table_id: program map section
			continue
		}
		secLen := int(binary.BigEndian.Uint16(buf[s0+1:]) & 0x0fff)
		total := 3 + secLen
		// The section's bytes and where they sit: this packet's tail, then
		// the payloads of the following packets of the same PID.
		type span struct{ a, b int }
		spans := []span{{s0, i + tsPacket}}
		have := i + tsPacket - s0
		for j := i + tsPacket; have < total && j+tsPacket <= len(buf) && j < i+tsPacket*tsContext; j += tsPacket {
			p2, pu2, at2, ok2 := tsPayload(buf[j : j+tsPacket])
			if p2 != pid {
				continue
			}
			if !ok2 || pu2 {
				break
			}
			spans = append(spans, span{j + at2, j + tsPacket})
			have += tsPacket - at2
		}
		if have < total {
			continue // the rest of the section is outside buf
		}
		sec := make([]byte, 0, total)
		for _, s := range spans {
			sec = append(sec, buf[s.a:s.b]...)
		}
		out := doviPMT(sec[:total])
		if out == nil || len(out) > have {
			continue
		}
		// Write it back, stuffing (0xFF) after its end.
		k := 0
		for _, s := range spans {
			for x := s.a; x < s.b; x++ {
				if k < len(out) {
					buf[x] = out[k]
				} else {
					buf[x] = 0xff
				}
				k++
			}
		}
	}
}

// doviPMT returns sec with the Dolby Vision descriptor added to its
// enhancement layer, or nil if it needs none (no second HEVC stream, or
// already described).
func doviPMT(sec []byte) []byte {
	if len(sec) < 16 || crc32mpeg(sec[:len(sec)-4]) != binary.BigEndian.Uint32(sec[len(sec)-4:]) {
		return nil
	}
	pil := int(binary.BigEndian.Uint16(sec[10:]) & 0x0fff)
	q := 12 + pil
	end := len(sec) - 4
	type es struct {
		typ   byte
		pid   int
		descs []byte
	}
	var list []es
	for q+5 <= end {
		il := int(binary.BigEndian.Uint16(sec[q+3:]) & 0x0fff)
		if q+5+il > end {
			return nil
		}
		e := es{typ: sec[q], pid: int(binary.BigEndian.Uint16(sec[q+1:]) & 0x1fff), descs: sec[q+5 : q+5+il]}
		for d := 0; d+2 <= len(e.descs); d += 2 + int(e.descs[d+1]) {
			if e.descs[d] == 0xb0 {
				return nil // already Dolby Vision-described
			}
		}
		list = append(list, e)
		q += 5 + il
	}
	bl, el := -1, -1
	for i, e := range list {
		if e.typ != 0x24 {
			continue
		}
		if bl < 0 {
			bl = i
		} else if el < 0 {
			el = i
		}
	}
	if bl < 0 || el < 0 {
		return nil
	}
	dep := list[bl].pid
	// Profile 7, level 6 (3840×2160 at 24p; FFmpeg only reports it), an
	// RPU and an EL but no BL on this stream; the BL's compatibility id 6.
	pl := uint16(7)<<9 | uint16(6)<<3 | 1<<2 | 1<<1
	desc := []byte{0x05, 0x04, 'D', 'O', 'V', 'I'}
	desc = append(desc, list[el].descs...)
	desc = append(desc, 0xb0, 0x07, 0x01, 0x00, byte(pl>>8), byte(pl), byte(dep>>5), byte(dep<<3)|0x07, 0x6f)
	list[el].typ, list[el].descs = 0x06, desc

	out := append([]byte(nil), sec[:12+pil]...)
	for _, e := range list {
		out = append(out, e.typ, byte(0xe0|e.pid>>8), byte(e.pid), byte(0xf0|len(e.descs)>>8), byte(len(e.descs)))
		out = append(out, e.descs...)
	}
	secLen := len(out) - 3 + 4
	if secLen > 1021 {
		return nil
	}
	out[1] = out[1]&0xf0 | byte(secLen>>8)
	out[2] = byte(secLen)
	return binary.BigEndian.AppendUint32(out, crc32mpeg(out))
}

// crc32mpeg is MPEG-2's CRC-32 (polynomial 0x04C11DB7, no reflection).
func crc32mpeg(b []byte) uint32 {
	c := uint32(0xffffffff)
	for _, x := range b {
		c ^= uint32(x) << 24
		for k := 0; k < 8; k++ {
			if c&0x80000000 != 0 {
				c = c<<1 ^ 0x04c11db7
			} else {
				c <<= 1
			}
		}
	}
	return c
}
