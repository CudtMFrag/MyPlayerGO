//go:build ignore

// genatlas renders the HDR analysis overlay's text into a glyph atlas, in
// the fonts the app's own UI falls back to on Windows: Segoe UI Variable /
// Segoe UI for digits and Latin, Microsoft YaHei for Chinese. It holds
// three sets of number glyphs (tabular digits) — regular and semibold at
// the small size, semibold at the large size the brightness card's values
// use — and the fixed labels as whole words (so they keep the fonts'
// spacing), some of them bold. It writes hdr_atlas.go. Run from
// internal/shaders:
//
//	go run genatlas.go
package main

import (
	"bytes"
	"compress/zlib"
	"encoding/base64"
	"fmt"
	"go/format"
	"image"
	"os"
	"sort"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

// Two text sizes, in atlas pixels: small (labels, small numbers) and large
// (the card's values). base is the baseline from the top of a row.
const (
	emS, baseS, rowS = 28, 27, 36
	emL, baseL, rowL = 48, 40, 52
	atlasW           = 1024
	pad              = 2
)

// words are the fixed labels, "*" in front for bold; keep in step with
// haWords in hdr_analysis.go.
var words = []string{
	"*画面亮度", "平均", "最高", "最低", "nits",
	"*CIE 1976 u′v′", "当前画面色域分布", "u′", "v′",
	"sRGB", "DCI-P3", "BT.2020", "范围外",
	"分析像素", "低于 0.01 nits 不计入", "*示波器", "显示器峰值", "参考白",
}

// glyphs are the single characters numbers are made of.
const glyphs = "0123456789.,%+- "

type item struct {
	key   string
	text  string
	large bool
	bold  bool
	num   bool // a number glyph: digits share one (tabular) advance
	x, y  int
	w     int
	adv   fixed.Int26_6
}

func load(path string) *sfnt.Font {
	b, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	if c, err := sfnt.ParseCollection(b); err == nil {
		f, err := c.Font(0)
		if err != nil {
			panic(err)
		}
		return f
	}
	f, err := sfnt.Parse(b)
	if err != nil {
		panic(err)
	}
	return f
}

type fontPair struct {
	latin, cjk *sfnt.Font
}

type faces struct {
	latin, cjk font.Face
	latinF     *sfnt.Font
}

func mkFace(f *sfnt.Font, size float64) font.Face {
	fc, err := opentype.NewFace(f, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingNone})
	if err != nil {
		panic(err)
	}
	return fc
}

func (p fontPair) at(size float64) faces {
	return faces{latin: mkFace(p.latin, size), cjk: mkFace(p.cjk, size), latinF: p.latin}
}

var sbuf sfnt.Buffer

// faceFor picks the font a browser would: the Latin one when it has the
// character, else YaHei.
func (f faces) faceFor(r rune) font.Face {
	if r < 0x2E80 {
		if gi, err := f.latinF.GlyphIndex(&sbuf, r); err == nil && gi != 0 {
			return f.latin
		}
	}
	return f.cjk
}

func (f faces) advance(r rune) fixed.Int26_6 {
	a, _ := f.faceFor(r).GlyphAdvance(r)
	return a
}

func main() {
	latin := `C:\Windows\Fonts\SegUIVar.ttf`
	if _, err := os.Stat(latin); err != nil {
		latin = `C:\Windows\Fonts\segoeui.ttf`
	}
	reg := fontPair{load(latin), load(`C:\Windows\Fonts\msyh.ttc`)}
	semi := fontPair{load(`C:\Windows\Fonts\seguisb.ttf`), load(`C:\Windows\Fonts\msyhbd.ttc`)}
	fReg, fSemi, fLarge := reg.at(emS), semi.at(emS), semi.at(emL)
	pick := func(it item) faces {
		switch {
		case it.large:
			return fLarge
		case it.bold:
			return fSemi
		}
		return fReg
	}

	var items []item
	for _, r := range glyphs {
		items = append(items, item{key: "r" + string(r), text: string(r), num: true})
	}
	for _, r := range glyphs {
		items = append(items, item{key: "b" + string(r), text: string(r), num: true, large: true, bold: true})
	}
	for _, r := range glyphs {
		items = append(items, item{key: "s" + string(r), text: string(r), num: true, bold: true})
	}
	for _, w := range words {
		bold := strings.HasPrefix(w, "*")
		items = append(items, item{key: "w" + w, text: strings.TrimPrefix(w, "*"), bold: bold})
	}

	// Advances; the digits of each set share the widest one.
	for i := range items {
		f := pick(items[i])
		for _, r := range items[i].text {
			items[i].adv += f.advance(r)
		}
	}
	for s := 0; s < 3; s++ {
		var dmax fixed.Int26_6
		for i := s * 16; i < s*16+10; i++ {
			dmax = max(dmax, items[i].adv)
		}
		for i := s * 16; i < s*16+10; i++ {
			items[i].adv = dmax
		}
	}

	// Lay the items out: the small ones in rows of rowS, then the large.
	x, y := 0, 0
	place := func(i, rh int) {
		w := items[i].adv.Ceil() + 2*pad
		if x+w > atlasW {
			x, y = 0, y+rh
		}
		items[i].x, items[i].y, items[i].w = x, y, w
		x += w
	}
	for i := range items {
		if !items[i].large {
			place(i, rowS)
		}
	}
	x, y = 0, y+rowS
	for i := range items {
		if items[i].large {
			place(i, rowL)
		}
	}
	atlasH := y + rowL

	img := image.NewAlpha(image.Rect(0, 0, atlasW, atlasH))
	for _, it := range items {
		f := pick(it)
		base := baseS
		if it.large {
			base = baseL
		}
		dot := fixed.P(it.x+pad, it.y+base)
		if it.num && len(it.text) == 1 {
			// Centred in the tabular advance.
			r := rune(it.text[0])
			dot.X += (it.adv - f.advance(r)) / 2
		}
		for _, r := range it.text {
			fc := f.faceFor(r)
			d := font.Drawer{Dst: img, Src: image.Opaque, Face: fc, Dot: dot}
			d.DrawString(string(r))
			dot.X += f.advance(r)
		}
	}

	var z bytes.Buffer
	zw, _ := zlib.NewWriterLevel(&z, zlib.BestCompression)
	_, _ = zw.Write(img.Pix)
	_ = zw.Close()
	enc := base64.StdEncoding.EncodeToString(z.Bytes())

	var out strings.Builder
	out.WriteString("// Code generated by genatlas.go; DO NOT EDIT.\n\npackage shaders\n\n")
	fmt.Fprintf(&out, "// The HDR analysis text atlas: %d×%d, r8. Small text: %d px font,\n// baseline %d px into a %d px row; large: %d px, %d, %d. %d px of\n// padding on each side of an item.\n", atlasW, atlasH, emS, baseS, rowS, emL, baseL, rowL, pad)
	fmt.Fprintf(&out, "const (\n\thaAtlasW = %d\n\thaAtlasH = %d\n\thaAtlasPad = %d\n\thaAtlasEmS = %d\n\thaAtlasBaseS = %d\n\thaAtlasRowS = %d\n\thaAtlasEmL = %d\n\thaAtlasBaseL = %d\n\thaAtlasRowL = %d\n)\n\n", atlasW, atlasH, pad, emS, baseS, rowS, emL, baseL, rowL)
	out.WriteString("// haAtlasItems are the words and glyphs: x, y and width of the cell\n// (padding included) and the advance in atlas pixels. Number glyphs are\n// keyed \"r\" (regular), \"s\" (semibold) or \"b\" (large semibold) + the\n// character, words \"w\" + the text (\"w*\" + the text when bold).\nvar haAtlasItems = map[string]haAtlasItem{\n")
	keys := make([]string, 0, len(items))
	byKey := map[string]item{}
	for _, it := range items {
		keys = append(keys, it.key)
		byKey[it.key] = it
	}
	sort.Strings(keys)
	for _, k := range keys {
		it := byKey[k]
		fmt.Fprintf(&out, "\t%q: {%d, %d, %d, %.3f},\n", k, it.x, it.y, it.w, float64(it.adv)/64)
	}
	out.WriteString("}\n\n// haAtlasData is the atlas, zlib-compressed and base64-encoded.\nconst haAtlasData = \"\" +\n")
	for i := 0; i < len(enc); i += 96 {
		e := min(i+96, len(enc))
		sep := " +"
		if e == len(enc) {
			sep = ""
		}
		fmt.Fprintf(&out, "\t%q%s\n", enc[i:e], sep)
	}
	src, err := format.Source([]byte(out.String()))
	if err != nil {
		panic(err)
	}
	if err := os.WriteFile("hdr_atlas.go", src, 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("atlas %dx%d, %d items, %d bytes compressed\n", atlasW, atlasH, len(items), z.Len())
}
