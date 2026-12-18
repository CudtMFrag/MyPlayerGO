package vfs

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
)

// A read-only UDF reader (ECMA-167 / OSTA UDF 1.02-2.60), enough to read a
// Blu-ray ISO's files without mounting it: UHD discs use UDF 2.50, whose
// directories and file entries live in a "metadata partition" (a file whose
// contents are addressed as a partition of their own). Files are exposed as
// lists of extents on the image, so the gateway can stream an .m2ts out of
// an ISO on a share with ranged reads, and mpv opens it as a plain file —
// which matters for Dolby Vision: libbluray (bd://) doesn't pair a profile 7
// disc's enhancement layer with its base layer, an .m2ts opened directly
// does.

const udfSector = 2048

var errNotUDF error = i18n.Error("vfs.err.notUdf")

// udfExtent is a run of a file's bytes on the image.
type udfExtent struct {
	off, n int64 // byte offset on the image, length
	zero   bool  // allocated but not recorded: reads as zeros
}

type udfPartMap struct {
	kind     int // 1 physical, 2 metadata (other type-2 maps unsupported)
	physPart int // partition number of the backing physical partition
	meta     []udfExtent
}

// UDF is an opened image.
type UDF struct {
	r       io.ReaderAt
	bs      int64
	parts   map[int]int64 // partition number -> start sector
	maps    []udfPartMap
	rootICB udfLongAD
}

type udfLongAD struct {
	length int64
	lbn    uint32
	part   uint16
}

func readLongAD(b []byte) udfLongAD {
	return udfLongAD{length: int64(binary.LittleEndian.Uint32(b) & 0x3fffffff), lbn: binary.LittleEndian.Uint32(b[4:]), part: binary.LittleEndian.Uint16(b[8:])}
}

func (u *UDF) sector(n int64, count int) ([]byte, error) {
	b := make([]byte, int64(count)*u.bs)
	if _, err := u.r.ReadAt(b, n*u.bs); err != nil && !(errors.Is(err, io.EOF) && len(b) > 0) {
		return nil, err
	}
	return b, nil
}

func tagID(b []byte) int { return int(binary.LittleEndian.Uint16(b)) }

// OpenUDF reads an image's volume structure.
func OpenUDF(r io.ReaderAt) (*UDF, error) {
	u := &UDF{r: r, bs: udfSector, parts: map[int]int64{}}
	avdp, err := u.sector(256, 1)
	if err != nil {
		return nil, err
	}
	if tagID(avdp) != 2 {
		return nil, errNotUDF
	}
	vdsLen := int64(binary.LittleEndian.Uint32(avdp[16:]))
	vdsLoc := int64(binary.LittleEndian.Uint32(avdp[20:]))
	n := int(min(vdsLen/u.bs, 64))
	vds, err := u.sector(vdsLoc, n)
	if err != nil {
		return nil, err
	}
	var lvd []byte
	for i := 0; i < n; i++ {
		d := vds[i*udfSector : (i+1)*udfSector]
		switch tagID(d) {
		case 5: // partition descriptor
			num := int(binary.LittleEndian.Uint16(d[22:]))
			u.parts[num] = int64(binary.LittleEndian.Uint32(d[188:]))
		case 6: // logical volume descriptor
			if lvd == nil {
				lvd = d
			}
		case 8:
			i = n
		}
	}
	if lvd == nil || len(u.parts) == 0 {
		return nil, errNotUDF
	}
	if bs := int64(binary.LittleEndian.Uint32(lvd[212:])); bs == udfSector {
		u.bs = bs
	}
	fsd := readLongAD(lvd[248:])
	nmaps := int(binary.LittleEndian.Uint32(lvd[268:]))
	p := 440
	for i := 0; i < nmaps && p+2 <= len(lvd); i++ {
		typ, l := int(lvd[p]), int(lvd[p+1])
		if l == 0 || p+l > len(lvd) {
			break
		}
		m := lvd[p : p+l]
		switch typ {
		case 1:
			u.maps = append(u.maps, udfPartMap{kind: 1, physPart: int(binary.LittleEndian.Uint16(m[4:]))})
		case 2:
			id := strings.TrimRight(string(m[5:28]), "\x00 ")
			pm := udfPartMap{kind: 2, physPart: int(binary.LittleEndian.Uint16(m[38:]))}
			if strings.Contains(id, "Metadata") {
				pm.kind = 2
				loc := binary.LittleEndian.Uint32(m[40:])
				mirror := binary.LittleEndian.Uint32(m[44:])
				// The metadata file's own entry sits in the physical partition.
				for _, at := range []uint32{loc, mirror} {
					if ext, err := u.metadataExtents(pm.physPart, at); err == nil && len(ext) > 0 {
						pm.meta = ext
						break
					}
				}
			} else {
				pm.kind = 0 // virtual / sparable: not used by Blu-ray
			}
			u.maps = append(u.maps, pm)
		}
		p += l
	}
	if len(u.maps) == 0 {
		return nil, errNotUDF
	}
	b, err := u.readBlock(fsd.part, fsd.lbn)
	if err != nil {
		return nil, err
	}
	if tagID(b) != 256 {
		return nil, fmt.Errorf("UDF: no file set descriptor")
	}
	u.rootICB = readLongAD(b[400:])
	return u, nil
}

// metadataExtents reads the metadata file's entry and returns its extents.
func (u *UDF) metadataExtents(physPart int, lbn uint32) ([]udfExtent, error) {
	start, ok := u.parts[physPart]
	if !ok {
		return nil, errNotUDF
	}
	b, err := u.sector(start+int64(lbn), 1)
	if err != nil {
		return nil, err
	}
	fe, err := u.parseFE(b, -1, physPart)
	if err != nil {
		return nil, err
	}
	return fe.ext, nil
}

// physical maps (partition reference, block) to a byte offset on the image.
func (u *UDF) physical(ref uint16, lbn uint32) (int64, error) {
	if int(ref) >= len(u.maps) {
		return 0, fmt.Errorf("UDF: bad partition reference %d", ref)
	}
	m := u.maps[ref]
	start, ok := u.parts[m.physPart]
	if !ok {
		return 0, fmt.Errorf("UDF: missing partition %d", m.physPart)
	}
	switch m.kind {
	case 1:
		return (start + int64(lbn)) * u.bs, nil
	case 2:
		off := int64(lbn) * u.bs
		for _, e := range m.meta {
			if off < e.n {
				return e.off + off, nil
			}
			off -= e.n
		}
		return 0, fmt.Errorf("UDF: block %d outside the metadata partition", lbn)
	}
	return 0, fmt.Errorf("UDF: unsupported partition type")
}

func (u *UDF) readBlock(ref uint16, lbn uint32) ([]byte, error) {
	off, err := u.physical(ref, lbn)
	if err != nil {
		return nil, err
	}
	b := make([]byte, u.bs)
	if _, err := u.r.ReadAt(b, off); err != nil {
		return nil, err
	}
	return b, nil
}

type udfFE struct {
	dir    bool
	size   int64
	mod    time.Time
	ext    []udfExtent
	inline []byte
}

// parseFE decodes a (extended) file entry. ref is the partition reference the
// entry was read from (-1: the physical partition physPart directly).
func (u *UDF) parseFE(b []byte, ref int, physPart int) (*udfFE, error) {
	var ea, ad, base int
	switch tagID(b) {
	case 261:
		ea, ad, base = int(binary.LittleEndian.Uint32(b[168:])), int(binary.LittleEndian.Uint32(b[172:])), 176
	case 266:
		ea, ad, base = int(binary.LittleEndian.Uint32(b[208:])), int(binary.LittleEndian.Uint32(b[212:])), 216
	default:
		return nil, fmt.Errorf("UDF: not a file entry (tag %d)", tagID(b))
	}
	fe := &udfFE{
		dir:  b[27] == 4,
		size: int64(binary.LittleEndian.Uint64(b[56:])),
	}
	if t := udfTime(b[map[bool]int{true: 84, false: 92}[tagID(b) == 261]:]); !t.IsZero() {
		fe.mod = t
	}
	start, end := base+ea, base+ea+ad
	if start > len(b) || end > len(b) {
		return nil, fmt.Errorf("UDF: allocation descriptors overflow")
	}
	ads := b[start:end]
	flags := binary.LittleEndian.Uint16(b[34:]) & 7
	// Where a short_ad points: the entry's own partition — except that data
	// of a file whose entry is in the metadata partition lives in the
	// physical partition under it (the metadata partition holds only
	// entries and directories).
	shortRef := ref
	if ref >= 0 && int(ref) < len(u.maps) && u.maps[ref].kind == 2 && !fe.dir {
		for i, m := range u.maps {
			if m.kind == 1 && m.physPart == u.maps[ref].physPart {
				shortRef = i
			}
		}
	}
	addExt := func(off int64, n int64, kind uint32) {
		if n <= 0 {
			return
		}
		fe.ext = append(fe.ext, udfExtent{off: off, n: n, zero: kind != 0})
	}
	switch flags {
	case 0: // short_ad
		for i := 0; i+8 <= len(ads); i += 8 {
			l := binary.LittleEndian.Uint32(ads[i:])
			kind, n := l>>30, int64(l&0x3fffffff)
			if n == 0 {
				break
			}
			if kind == 3 {
				continue // continuation extents: not used by disc images
			}
			pos := binary.LittleEndian.Uint32(ads[i+4:])
			var off int64
			if shortRef < 0 {
				off = (u.parts[physPart] + int64(pos)) * u.bs
			} else {
				o, err := u.physical(uint16(shortRef), pos)
				if err != nil {
					return nil, err
				}
				off = o
			}
			addExt(off, n, kind)
		}
	case 1: // long_ad
		for i := 0; i+16 <= len(ads); i += 16 {
			l := binary.LittleEndian.Uint32(ads[i:])
			kind, n := l>>30, int64(l&0x3fffffff)
			if n == 0 {
				break
			}
			if kind == 3 {
				continue
			}
			o, err := u.physical(binary.LittleEndian.Uint16(ads[i+8:]), binary.LittleEndian.Uint32(ads[i+4:]))
			if err != nil {
				return nil, err
			}
			addExt(o, n, kind)
		}
	case 3: // data inside the entry
		fe.inline = append([]byte(nil), ads...)
	default:
		return nil, fmt.Errorf("UDF: unsupported allocation descriptors (%d)", flags)
	}
	return fe, nil
}

func udfTime(b []byte) time.Time {
	if len(b) < 12 {
		return time.Time{}
	}
	y := int(binary.LittleEndian.Uint16(b[2:]))
	if y == 0 {
		return time.Time{}
	}
	return time.Date(y, time.Month(b[4]), int(b[5]), int(b[6]), int(b[7]), int(b[8]), 0, time.UTC)
}

func (u *UDF) entry(icb udfLongAD) (*udfFE, error) {
	b, err := u.readBlock(icb.part, icb.lbn)
	if err != nil {
		return nil, err
	}
	return u.parseFE(b, int(icb.part), 0)
}

// data reads a (small) entry's whole contents: directories, playlists.
func (u *UDF) data(fe *udfFE) ([]byte, error) {
	if fe.inline != nil {
		return fe.inline[:min(int64(len(fe.inline)), fe.size)], nil
	}
	if fe.size > 64<<20 {
		return nil, errors.New("UDF: file too large to read whole")
	}
	out := make([]byte, 0, fe.size)
	for _, e := range fe.ext {
		n := min(e.n, fe.size-int64(len(out)))
		if n <= 0 {
			break
		}
		chunk := make([]byte, n)
		if !e.zero {
			if _, err := u.r.ReadAt(chunk, e.off); err != nil && !errors.Is(err, io.EOF) {
				return nil, err
			}
		}
		out = append(out, chunk...)
	}
	return out, nil
}

type udfDirent struct {
	name string
	dir  bool
	icb  udfLongAD
}

func udfName(b []byte) string {
	if len(b) == 0 {
		return ""
	}
	switch b[0] {
	case 8:
		return string(b[1:])
	case 16:
		u := make([]uint16, 0, len(b)/2)
		for i := 1; i+1 < len(b); i += 2 {
			u = append(u, binary.BigEndian.Uint16(b[i:]))
		}
		return string(utf16.Decode(u))
	}
	return string(b[1:])
}

func (u *UDF) readDirents(fe *udfFE) ([]udfDirent, error) {
	b, err := u.data(fe)
	if err != nil {
		return nil, err
	}
	var out []udfDirent
	for p := 0; p+38 <= len(b); {
		if tagID(b[p:]) != 257 {
			break
		}
		chars := b[p+18]
		lfi := int(b[p+19])
		liu := int(binary.LittleEndian.Uint16(b[p+36:]))
		icb := readLongAD(b[p+20:])
		nameAt := p + 38 + liu
		if nameAt+lfi > len(b) {
			break
		}
		if chars&(4|8) == 0 && lfi > 0 { // not deleted, not the parent
			out = append(out, udfDirent{name: udfName(b[nameAt : nameAt+lfi]), dir: chars&2 != 0, icb: icb})
		}
		p += (38 + liu + lfi + 3) &^ 3
	}
	return out, nil
}

// lookup finds the entry at a slash-separated path ("" = the root).
func (u *UDF) lookup(rel string) (*udfFE, error) {
	fe, err := u.entry(u.rootICB)
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(strings.Trim(path.Clean("/"+rel), "/"), "/") {
		if part == "" {
			continue
		}
		if !fe.dir {
			return nil, fs.ErrNotExist
		}
		ents, err := u.readDirents(fe)
		if err != nil {
			return nil, err
		}
		var next *udfDirent
		for i := range ents {
			if strings.EqualFold(ents[i].name, part) {
				next = &ents[i]
				break
			}
		}
		if next == nil {
			return nil, fs.ErrNotExist
		}
		if fe, err = u.entry(next.icb); err != nil {
			return nil, err
		}
	}
	return fe, nil
}

// ReadFile reads a small file of the image.
func (u *UDF) ReadFile(rel string) ([]byte, error) {
	fe, err := u.lookup(rel)
	if err != nil {
		return nil, err
	}
	if fe.dir {
		return nil, errors.New(i18n.T("vfs.err.isFolder", rel))
	}
	return u.data(fe)
}

type udfInfo struct {
	name string
	size int64
	dir  bool
	mod  time.Time
}

func (i udfInfo) Name() string { return i.name }
func (i udfInfo) Size() int64  { return i.size }
func (i udfInfo) Mode() fs.FileMode {
	if i.dir {
		return fs.ModeDir
	}
	return 0
}
func (i udfInfo) ModTime() time.Time { return i.mod }
func (i udfInfo) IsDir() bool        { return i.dir }
func (i udfInfo) Sys() any           { return nil }

// ReadDir lists a folder of the image.
func (u *UDF) ReadDir(rel string) ([]fs.FileInfo, error) {
	fe, err := u.lookup(rel)
	if err != nil {
		return nil, err
	}
	if !fe.dir {
		return nil, errors.New(i18n.T("vfs.err.notFolder", rel))
	}
	ents, err := u.readDirents(fe)
	if err != nil {
		return nil, err
	}
	out := make([]fs.FileInfo, 0, len(ents))
	for _, e := range ents {
		info := udfInfo{name: e.name, dir: e.dir}
		if c, err := u.entry(e.icb); err == nil {
			info.size, info.mod = c.size, c.mod
		}
		out = append(out, info)
	}
	return out, nil
}

// UDFFile is a file of the image, readable at any offset.
type UDFFile struct {
	r    io.ReaderAt
	ext  []udfExtent
	size int64
}

// Open returns a file of the image for ranged reads (the gateway streams
// an .m2ts out of the ISO with it).
func (u *UDF) Open(rel string) (*UDFFile, error) {
	fe, err := u.lookup(rel)
	if err != nil {
		return nil, err
	}
	if fe.dir || fe.inline != nil {
		return nil, errors.New(i18n.T("vfs.err.notRangeReadable", rel))
	}
	return &UDFFile{r: u.r, ext: fe.ext, size: fe.size}, nil
}

// Size is the file's length.
func (f *UDFFile) Size() int64 { return f.size }

// ReadAt reads from the file's extents.
func (f *UDFFile) ReadAt(p []byte, off int64) (int, error) {
	if off >= f.size {
		return 0, io.EOF
	}
	if rem := f.size - off; int64(len(p)) > rem {
		p = p[:rem]
	}
	n := 0
	pos := int64(0)
	for _, e := range f.ext {
		if n == len(p) {
			break
		}
		if off+int64(n) >= pos+e.n {
			pos += e.n
			continue
		}
		in := off + int64(n) - pos
		want := min(int64(len(p)-n), e.n-in)
		if e.zero {
			clear(p[n : n+int(want)])
		} else if _, err := f.r.ReadAt(p[n:n+int(want)], e.off+in); err != nil && !errors.Is(err, io.EOF) {
			return n, err
		}
		n += int(want)
		pos += e.n
	}
	if off+int64(n) >= f.size {
		return n, io.EOF
	}
	if n < len(p) {
		return n, io.ErrUnexpectedEOF
	}
	return n, nil
}

// ISODiscFS reads a Blu-ray image's files for the disc reader (ReadDisc).
type ISODiscFS struct{ U *UDF }

func (i ISODiscFS) ReadFile(rel string) ([]byte, error)       { return i.U.ReadFile(rel) }
func (i ISODiscFS) ReadDir(rel string) ([]fs.FileInfo, error) { return i.U.ReadDir(rel) }
