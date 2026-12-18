package mpv

import (
	"bytes"
	"testing"
)

type bitWriter struct {
	buf []byte
	bit uint8
	cur byte
}

func (w *bitWriter) bits(v uint64, n int) {
	for i := n - 1; i >= 0; i-- {
		w.cur = (w.cur << 1) | byte((v>>i)&1)
		w.bit++
		if w.bit == 8 {
			w.buf = append(w.buf, w.cur)
			w.cur, w.bit = 0, 0
		}
	}
}

func (w *bitWriter) flag(b bool) {
	if b {
		w.bits(1, 1)
	} else {
		w.bits(0, 1)
	}
}

func (w *bitWriter) ue(v uint64) {
	v++
	bits := 0
	for t := v; t > 1; t >>= 1 {
		bits++
	}
	w.bits(0, bits)
	w.bits(v, bits+1)
}

func (w *bitWriter) se(v int64) {
	if v > 0 {
		w.ue(uint64(2*v - 1))
	} else {
		w.ue(uint64(-2 * v))
	}
}

func (w *bitWriter) bytes() []byte {
	if w.bit > 0 {
		return append(append([]byte(nil), w.buf...), w.cur<<(8-w.bit))
	}
	return append([]byte(nil), w.buf...)
}

// buildProfile7RPU builds a minimal syntactically valid Profile 7 RPU payload
// (without the 0x7C 0x01 0x19 NAL header). When fel is true, the NLQ slope is
// non-zero (residual present); when false, NLQ is identity (MEL).
func buildProfile7RPU(fel bool) []byte {
	var w bitWriter
	w.bits(2, 6)   // rpuType = 2
	w.bits(18, 11) // rpuFormat (bits 8..10 == 0)
	w.bits(1, 4)   // vdrRpuProfile = 1
	w.bits(0, 4)   // vdrRpuLevel
	w.flag(true)   // vdr_seq_info_present_flag
	w.flag(false)  // chroma_resampling_explicit_filter_flag
	w.bits(0, 2)   // coefType = 0 (fixed point)
	w.ue(13)       // denom = 13
	w.bits(1, 2)   // vdr_rpu_normalized_idc
	w.flag(false)  // blFullRange
	w.ue(2)        // blDepth = 10
	w.ue(2)        // elDepth = 10
	w.ue(4)        // vdrDepthMinus8 = 4 => Profile 7
	w.flag(false)  // spatial_resampling_filter_flag
	w.bits(0, 3)   // reserved
	w.flag(true)   // elResample
	w.flag(false)  // disableResidual
	w.flag(false)  // vdr_dm_metadata_present_flag
	w.flag(false)  // use_prev_vdr_rpu_flag
	// rpu_data_mapping
	w.ue(0) // vdr_rpu_id
	w.ue(0) // mapping_color_space
	w.ue(0) // mapping_chroma_format_idc
	for range 3 {
		w.ue(0) // 1 piece
		w.bits(0, 10)
		w.bits(1023, 10)
	}
	w.bits(0, 3) // nlq_method_idc = 0
	w.bits(0, 10)
	w.bits(1023, 10)
	w.ue(0) // num_x_partitions_minus1
	w.ue(0) // num_y_partitions_minus1
	for range 3 {
		w.ue(0) // polynomial
		w.ue(1) // order 1 -> 3 coefs
		for range 3 {
			w.se(0)
			w.bits(0, 13)
		}
	}
	// rpu_data_nlq: 3 components
	for c := range 3 {
		w.bits(0, 10) // offset
		w.ue(1)       // inMaxInt = 1
		w.bits(0, 13) // inMax
		if fel && c == 0 {
			w.ue(1)       // non-zero slopeInt -> FEL
			w.bits(0, 13) // slope
		} else {
			w.ue(0)
			w.bits(0, 13)
		}
		w.ue(0)       // threshInt
		w.bits(0, 13) // thresh
	}
	return w.bytes()
}

func TestScanDoviProfile7(t *testing.T) {
	wrap := func(rpu []byte) []byte {
		var b bytes.Buffer
		for range 3 {
			b.Write([]byte{0x00, 0x00, 0x01, 0x7C, 0x01, 0x19})
			b.Write(rpu)
			b.Write(make([]byte, 64))
		}
		return b.Bytes()
	}

	felInfo, err := ScanDovi(bytes.NewReader(wrap(buildProfile7RPU(true))), 1<<20)
	if err != nil {
		t.Fatalf("ScanDovi FEL: %v", err)
	}
	if felInfo.Profile != 7 || felInfo.EL != "FEL" {
		t.Fatalf("want Profile 7 FEL, got %+v", felInfo)
	}

	melInfo, err := ScanDovi(bytes.NewReader(wrap(buildProfile7RPU(false))), 1<<20)
	if err != nil {
		t.Fatalf("ScanDovi MEL: %v", err)
	}
	if melInfo.Profile != 7 || melInfo.EL != "MEL" {
		t.Fatalf("want Profile 7 MEL, got %+v", melInfo)
	}
}

func TestParseEDLFirstTarget(t *testing.T) {
	u := "http://127.0.0.1:54321/stream/smb/s1?path=foo%2F00075.m2ts"
	edl := "edl://!no_chapters;%58%" + u + ",start=0.000000,length=3600.000000;%58%" + u + ",start=3600,length=100"
	got := parseEDLFirstTarget(edl)
	if got != u {
		t.Fatalf("parseEDLFirstTarget: got %q, want %q", got, u)
	}
	if parseEDLFirstTarget("D:\\movie.mkv") != "" {
		t.Fatalf("non-EDL should return empty")
	}
}
