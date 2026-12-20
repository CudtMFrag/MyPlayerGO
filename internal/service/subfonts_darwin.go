//go:build darwin

package service

import (
	"os"
	"path/filepath"
)

func systemSubtitleFonts(en bool) []SubtitleFont {
	dirs := []string{
		"/System/Library/Fonts",
		"/System/Library/Fonts/Supplemental",
		"/Library/Fonts",
	}
	if h, err := os.UserHomeDir(); err == nil && h != "" {
		dirs = append(dirs, filepath.Join(h, "Library", "Fonts"))
	}
	// Recent macOS releases store downloadable/system CJK fonts (such as
	// PingFang.ttc and Kaiti.ttc) under MobileAsset font bundles.
	if assets, _ := filepath.Glob("/System/Library/AssetsV2/com_apple_MobileAsset_Font*/*/AssetData"); len(assets) > 0 {
		dirs = append(dirs, assets...)
	}
	has := func(patterns ...string) bool {
		for _, d := range dirs {
			for _, p := range patterns {
				if m, _ := filepath.Glob(filepath.Join(d, p)); len(m) > 0 {
					return true
				}
			}
		}
		return false
	}
	common := []struct {
		files         []string
		family, label string
	}{
		{[]string{"PingFang.ttc"}, "PingFang SC", "苹方-简"},
		{[]string{"Hiragino Sans GB.ttc"}, "Hiragino Sans GB", "冬青黑体简体中文"},
		{[]string{"STHeiti Light.ttc", "STHeiti Medium.ttc"}, "STHeiti", "华文黑体"},
		{[]string{"Songti.ttc"}, "Songti SC", "宋体-简"},
		{[]string{"Kaiti.ttc", "Kai.ttf"}, "Kaiti SC", "楷体-简"},
		{[]string{"Yuanti.ttc"}, "Yuanti SC", "圆体-简"},
		{[]string{"STFangsong.ttf", "FangSong*.ttf"}, "STFangsong", "华文仿宋"},
		{[]string{"NotoSansSC-*.*", "NotoSansCJK*.*"}, "Noto Sans SC", "Noto Sans SC"},
		{[]string{"SourceHanSansSC-*.*", "SourceHanSans-*.*"}, "Source Han Sans SC", "思源黑体"},
		{[]string{"NotoSerifSC-*.*"}, "Noto Serif SC", "Noto Serif SC"},
		{[]string{"SourceHanSerifSC-*.*"}, "Source Han Serif SC", "思源宋体"},
		{[]string{"LXGWWenKai-*.*"}, "LXGW WenKai", "霞鹜文楷"},
		{[]string{"PingFang.ttc"}, "PingFang TC", "蘋方-繁"},
		{[]string{"ヒラギノ角ゴシック*.ttc", "Hiragino Sans*.ttc"}, "Hiragino Sans", "ヒラギノ角ゴシック"},
		{[]string{"HelveticaNeue.ttc"}, "Helvetica Neue", "Helvetica Neue"},
		{[]string{"Arial.ttf"}, "Arial", "Arial"},
		{[]string{"Verdana.ttf"}, "Verdana", "Verdana"},
		{[]string{"Georgia.ttf"}, "Georgia", "Georgia"},
	}
	out := make([]SubtitleFont, 0, len(common))
	for _, f := range common {
		if has(f.files...) {
			lbl := f.label
			if en {
				lbl = f.family
			}
			out = append(out, SubtitleFont{Family: f.family, Label: lbl})
		}
	}
	return out
}
