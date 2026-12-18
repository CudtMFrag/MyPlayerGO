// Command winres writes cmd/myplayergo/rsrc_windows_amd64.syso, the Windows
// resources of MyPlayerGO.exe: the app icon (group 1, which Windows shows for
// the exe and the taskbar, and which mygo loads for every window and
// notification), from assets/brand/icon/icon-<size>.png. The build scripts
// run it from the repository root before compiling (the .syso is generated,
// not committed):
//
//	go run ./build/tools/winres [-out cmd/myplayergo/rsrc_windows_amd64.syso]
//
// The COFF layout follows mygo's own resource writer (cmd/mygo/winres.go).
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"sort"
)

var sizes = []int{16, 20, 24, 32, 40, 48, 64, 96, 128, 256}

const (
	rtIcon      = 3
	rtGroupIcon = 14
	langNeutral = 0
	machine     = 0x8664 // AMD64
	relocation  = 0x0003 // IMAGE_REL_AMD64_ADDR32NB
)

func main() {
	out := flag.String("out", filepath.Join("cmd", "myplayergo", "rsrc_windows_amd64.syso"), "the .syso to write")
	flag.Parse()
	res := map[uint16]map[uint16][]byte{rtIcon: {}}
	var group bytes.Buffer
	le := binary.LittleEndian
	_ = binary.Write(&group, le, [3]uint16{0, 1, uint16(len(sizes))})
	for i, s := range sizes {
		p := filepath.Join("assets", "brand", "icon", fmt.Sprintf("icon-%d.png", s))
		img, err := os.ReadFile(p)
		if err != nil {
			log.Fatal(err)
		}
		cfg, err := png.DecodeConfig(bytes.NewReader(img))
		if err != nil || cfg.Width != s || cfg.Height != s {
			log.Fatalf("%s: want a %d×%d PNG", p, s, s)
		}
		id := uint16(i + 1)
		res[rtIcon][id] = img
		dim := byte(s)
		if s >= 256 {
			dim = 0
		}
		group.Write([]byte{dim, dim, 0, 0})
		_ = binary.Write(&group, le, [2]uint16{1, 32})
		_ = binary.Write(&group, le, uint32(len(img)))
		_ = binary.Write(&group, le, id)
	}
	res[rtGroupIcon] = map[uint16][]byte{1: group.Bytes()}
	if err := os.WriteFile(*out, coff(res), 0o644); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote %s", *out)
}

func keys[V any](m map[uint16]V) []uint16 {
	out := make([]uint16, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// coff lays the resources out as a .rsrc section: three levels of
// directories (type, id, language), the data entries, then the data; data
// entries hold relative addresses, which the linker fills from relocations.
func coff(res map[uint16]map[uint16][]byte) []byte {
	le := binary.LittleEndian
	types := keys(res)
	dirSize := func(n int) int { return 16 + 8*n }
	size := dirSize(len(types))
	count := 0
	for _, t := range types {
		size += dirSize(len(res[t])) + len(res[t])*dirSize(1)
		count += len(res[t])
	}
	entriesAt := size
	dataAt := entriesAt + 16*count
	raw := make([]byte, dataAt)
	dir := func(at, n int) { le.PutUint16(raw[at+14:], uint16(n)) }
	var relocs []uint32
	var data bytes.Buffer
	dir(0, len(types))
	next := dirSize(len(types))
	entry := entriesAt
	for i, t := range types {
		le.PutUint32(raw[16+8*i:], uint32(t))
		le.PutUint32(raw[16+8*i+4:], uint32(next)|0x80000000)
		ids := keys(res[t])
		idDir := next
		dir(idDir, len(ids))
		next += dirSize(len(ids))
		for j, id := range ids {
			le.PutUint32(raw[idDir+16+8*j:], uint32(id))
			le.PutUint32(raw[idDir+16+8*j+4:], uint32(next)|0x80000000)
			dir(next, 1)
			le.PutUint32(raw[next+16:], langNeutral)
			le.PutUint32(raw[next+20:], uint32(entry))
			next += dirSize(1)
			for data.Len()%8 != 0 {
				data.WriteByte(0)
			}
			le.PutUint32(raw[entry:], uint32(dataAt+data.Len()))
			le.PutUint32(raw[entry+4:], uint32(len(res[t][id])))
			relocs = append(relocs, uint32(entry))
			entry += 16
			data.Write(res[t][id])
		}
	}
	raw = append(raw, data.Bytes()...)
	for len(raw)%4 != 0 {
		raw = append(raw, 0)
	}
	var out bytes.Buffer
	const headerSize, sectionHeaderSize = 20, 40
	rawAt := headerSize + sectionHeaderSize
	relocAt := rawAt + len(raw)
	symbolsAt := relocAt + 10*len(relocs)
	_ = binary.Write(&out, le, struct {
		Machine, Sections                   uint16
		Time, Symbols, SymbolCount          uint32
		OptionalHeaderSize, Characteristics uint16
	}{machine, 1, 0, uint32(symbolsAt), 1, 0, 0})
	_ = binary.Write(&out, le, struct {
		Name                                        [8]byte
		VirtualSize, VirtualAddress, RawSize, RawAt uint32
		RelocAt, LineNumbersAt                      uint32
		Relocs, LineNumbers                         uint16
		Characteristics                             uint32
	}{[8]byte{'.', 'r', 's', 'r', 'c'}, 0, 0, uint32(len(raw)), uint32(rawAt), uint32(relocAt), 0, uint16(len(relocs)), 0, 0x40000040})
	out.Write(raw)
	for _, r := range relocs {
		_ = binary.Write(&out, le, r)
		_ = binary.Write(&out, le, uint32(0))
		_ = binary.Write(&out, le, uint16(relocation))
	}
	out.Write([]byte{'.', 'r', 's', 'r', 'c', 0, 0, 0})
	_ = binary.Write(&out, le, uint32(0))
	_ = binary.Write(&out, le, uint16(1))
	_ = binary.Write(&out, le, uint16(0))
	out.Write([]byte{3, 0})
	_ = binary.Write(&out, le, uint32(4))
	return out.Bytes()
}
