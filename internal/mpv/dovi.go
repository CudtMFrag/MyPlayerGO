package mpv

// Dolby Vision RPU sniffing: which profile a stream is and, for profile 7,
// whether its enhancement layer is a FEL (a real residual the picture needs)
// or a MEL (an empty one). mpv plays both the same way — since v0.42 it
// decodes the EL on a second decoder and libplacebo applies the RPU's NLQ —
// but it doesn't say which kind it is, and on a Blu-ray m2ts it doesn't even
// report the profile on the base track. The RPU (HEVC NAL type 62) says it.
//
// The syntax follows dovi_tool's dolby_vision crate (rpu_data_header.rs,
// rpu_data_mapping.rs, rpu_data_nlq.rs).

import (
	"errors"
	"io"
)

// DoviInfo is what a stream's RPUs say.
type DoviInfo struct {
	Profile int    // 4, 5, 7, 8; 0 when no RPU was read
	EL      string // "FEL" or "MEL" (profile 7 only)
	RPUs    int    // RPUs parsed
}

// doviScanBytes is how much of a source is read to find its RPUs: a 4K
// Blu-ray's first second or so, which carries a few dozen.
const doviScanBytes = 12 << 20

// ScanDovi reads up to limit bytes of r (a transport stream, an MKV/MP4 or
// a raw HEVC stream) and returns what its RPUs say.
func ScanDovi(r io.Reader, limit int64) (DoviInfo, error) {
	buf, err := io.ReadAll(io.LimitReader(r, limit))
	if err != nil && len(buf) == 0 {
		return DoviInfo{}, err
	}
	var info DoviInfo
	fel, mel := 0, 0
	for _, es := range tsStreams(buf) {
		for i := 0; i+3 <= len(es); i++ {
			// NAL header of UNSPEC62 (0x7C 0x01) then rpu_nal_prefix 25.
			if es[i] != 0x7C || es[i+1] != 0x01 || es[i+2] != 0x19 {
				continue
			}
			end := min(len(es), i+3+4096)
			rpu, err := parseRPU(unescapeRBSP(es[i+3 : end]))
			if err != nil {
				continue
			}
			if info.Profile != 0 && rpu.profile != info.Profile {
				continue // a stray match; the first profile wins
			}
			info.Profile = rpu.profile
			info.RPUs++
			switch rpu.el {
			case "FEL":
				fel++
			case "MEL":
				mel++
			}
			i += 2
			if info.RPUs >= 48 {
				break
			}
		}
		if info.RPUs >= 48 {
			break
		}
	}
	if info.RPUs < 2 {
		return DoviInfo{}, nil
	}
	if info.Profile == 7 {
		// Any frame with a residual makes it a FEL (dovi_tool's is_mel is
		// per frame; a MEL has none anywhere).
		switch {
		case fel > 0:
			info.EL = "FEL"
		case mel > 0:
			info.EL = "MEL"
		}
	}
	return info, nil
}

// tsStreams returns buf as elementary streams: one per PID when it is an
// MPEG-TS (188-byte packets) or Blu-ray m2ts (192), else buf itself (MKV and
// MP4 keep each NAL whole inside a block, so the RPU is found in place).
func tsStreams(buf []byte) [][]byte {
	size, off := 0, 0
	for _, c := range []struct{ size, off int }{{192, 4}, {188, 0}} {
		ok := len(buf) >= c.size*8
		for k := 0; ok && k < 8; k++ {
			ok = buf[c.off+k*c.size] == 0x47
		}
		if ok {
			size, off = c.size, c.off
			break
		}
	}
	if size == 0 {
		return [][]byte{buf}
	}
	pids := map[int][]byte{}
	order := []int{}
	for p := 0; p+size <= len(buf); p += size {
		pk := buf[p+off : p+off+188]
		if pk[0] != 0x47 {
			continue
		}
		pid := int(pk[1]&0x1F)<<8 | int(pk[2])
		if pid == 0 || pid == 0x1FFF {
			continue
		}
		afc := pk[3] >> 4 & 3
		pl := 4
		if afc&2 != 0 {
			pl += 1 + int(pk[4])
		}
		if afc&1 == 0 || pl >= 188 {
			continue
		}
		payload := pk[pl:]
		if pk[1]&0x40 != 0 && len(payload) >= 9 && payload[0] == 0 && payload[1] == 0 && payload[2] == 1 {
			// PES header: 6 bytes, 2 flag bytes, header_data_length.
			h := 9 + int(payload[8])
			if h > len(payload) {
				continue
			}
			payload = payload[h:]
		}
		if _, seen := pids[pid]; !seen {
			order = append(order, pid)
		}
		pids[pid] = append(pids[pid], payload...)
	}
	out := make([][]byte, 0, len(order))
	for _, pid := range order {
		out = append(out, pids[pid])
	}
	return out
}

// unescapeRBSP drops H.265's emulation-prevention bytes (00 00 03 → 00 00).
func unescapeRBSP(b []byte) []byte {
	out := make([]byte, 0, len(b))
	zeros := 0
	for _, c := range b {
		if zeros >= 2 && c == 3 {
			zeros = 0
			continue
		}
		if c == 0 {
			zeros++
		} else {
			zeros = 0
		}
		out = append(out, c)
	}
	return out
}

type rpuSummary struct {
	profile int
	el      string // "FEL"/"MEL" when the RPU carries NLQ data
}

var errRPU = errors.New("not a Dolby Vision RPU")

// parseRPU reads an RPU (after rpu_nal_prefix) as far as its NLQ data.
func parseRPU(b []byte) (rpuSummary, error) {
	r := &bitReader{b: b}
	var s rpuSummary
	rpuType := r.bits(6)
	rpuFormat := r.bits(11)
	if r.err != nil || rpuType != 2 {
		return s, errRPU
	}
	vdrRpuProfile := r.bits(4)
	r.bits(4) // vdr_rpu_level
	if !r.flag() {
		return s, errRPU // no sequence info: nothing to tell the profile by
	}
	r.flag() // chroma_resampling_explicit_filter_flag
	coefType := r.bits(2)
	var denom uint64
	switch coefType {
	case 0:
		denom = r.ue()
	case 1:
		denom = 32
	default:
		return s, errRPU
	}
	r.bits(2) // vdr_rpu_normalized_idc
	blFullRange := r.flag()
	var blDepth, elDepth, vdrDepthMinus8 uint64 = 8, 8, 0
	var elResample, disableResidual bool
	if rpuFormat&0x700 == 0 {
		blDepth = r.ue() + 8
		elDepth = r.ue()&0xFF + 8
		vdrDepthMinus8 = r.ue()
		r.flag()  // spatial_resampling_filter_flag
		r.bits(3) // reserved_zero_3bits
		elResample = r.flag()
		disableResidual = r.flag()
	}
	if r.err != nil || denom == 0 || denom > 32 || blDepth > 16 || elDepth > 16 || vdrDepthMinus8 > 8 {
		return s, errRPU
	}
	switch {
	case vdrRpuProfile == 0 && blFullRange:
		s.profile = 5
	case vdrRpuProfile == 1 && elResample && !disableResidual:
		if vdrDepthMinus8 == 4 {
			s.profile = 7
		} else {
			s.profile = 4
		}
	case vdrRpuProfile == 1:
		s.profile = 8
	default:
		return s, errRPU
	}
	r.flag()      // vdr_dm_metadata_present_flag
	if r.flag() { // use_prev_vdr_rpu_flag: no mapping in this frame
		r.ue()
		return s, r.err
	}

	// rpu_data_mapping
	r.ue() // vdr_rpu_id
	r.ue() // mapping_color_space
	r.ue() // mapping_chroma_format_idc
	var pieces [3]int
	for c := range 3 {
		n := r.ue()
		if n >= 8 {
			return s, errRPU
		}
		pieces[c] = int(n) + 1
		for range n + 2 {
			r.bits(int(blDepth))
		}
	}
	nlq := rpuFormat&0x700 == 0 && !disableResidual
	if nlq {
		if r.bits(3) != 0 { // nlq_method_idc: only linear deadzone exists
			return s, errRPU
		}
		r.bits(int(blDepth))
		r.bits(int(blDepth))
	}
	r.ue() // num_x_partitions_minus1
	r.ue() // num_y_partitions_minus1
	coef := func() {
		if coefType == 0 {
			r.se()
		}
		r.bits(int(denom))
	}
	for c := range 3 {
		for range pieces[c] {
			switch r.ue() { // mapping_idc
			case 0: // polynomial
				order := r.ue()
				if order > 1 {
					return s, errRPU
				}
				if order == 0 && r.flag() {
					return s, errRPU // linear interpolation: never seen in the wild
				}
				for range order + 2 {
					coef()
				}
			case 1: // MMR
				order := r.bits(2)
				if order > 2 {
					return s, errRPU
				}
				coef() // mmr_constant
				for range (order + 1) * 7 {
					coef()
				}
			default:
				return s, errRPU
			}
			if r.err != nil {
				return s, r.err
			}
		}
	}
	if !nlq {
		return s, r.err
	}

	// rpu_data_nlq, one pivot: MEL when every component is the identity.
	mel := true
	ue := func() uint64 {
		if coefType == 0 {
			return r.ue()
		}
		return 0
	}
	for range 3 {
		offset := r.bits(int(elDepth))
		inMaxInt := ue()
		inMax := r.bits(int(denom))
		slopeInt := ue()
		slope := r.bits(int(denom))
		threshInt := ue()
		thresh := r.bits(int(denom))
		if coefType != 0 {
			inMaxInt = 1 // no integer parts to compare
		}
		if offset != 0 || inMaxInt != 1 || inMax != 0 || slopeInt != 0 || slope != 0 || threshInt != 0 || thresh != 0 {
			mel = false
		}
	}
	if r.err != nil {
		return s, r.err
	}
	s.el = "FEL"
	if mel {
		s.el = "MEL"
	}
	return s, nil
}

// bitReader reads MSB-first bits and Exp-Golomb codes; the first read past
// the end sets err and every later read returns 0.
type bitReader struct {
	b   []byte
	pos int // in bits
	err error
}

func (r *bitReader) bits(n int) uint64 {
	if r.err != nil {
		return 0
	}
	if n > 64 || r.pos+n > len(r.b)*8 {
		r.err = io.ErrUnexpectedEOF
		return 0
	}
	var v uint64
	for range n {
		v = v<<1 | uint64(r.b[r.pos>>3]>>(7-r.pos&7)&1)
		r.pos++
	}
	return v
}

func (r *bitReader) flag() bool { return r.bits(1) == 1 }

func (r *bitReader) ue() uint64 {
	zeros := 0
	for r.err == nil && !r.flag() {
		zeros++
		if zeros > 32 {
			r.err = errRPU
			return 0
		}
	}
	if r.err != nil {
		return 0
	}
	return 1<<zeros - 1 + r.bits(zeros)
}

func (r *bitReader) se() int64 {
	v := r.ue()
	if v&1 == 1 {
		return int64(v+1) / 2
	}
	return -int64(v / 2)
}
