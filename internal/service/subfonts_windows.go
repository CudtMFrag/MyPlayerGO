//go:build windows

package service

import (
	"os"
	"path/filepath"
)

func systemSubtitleFonts(en bool) []SubtitleFont {
	dirs := []string{
		filepath.Join(os.Getenv("WINDIR"), "Fonts"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Microsoft", "Windows", "Fonts"),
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
		{[]string{"msyh.ttc"}, "Microsoft YaHei", "微软雅黑"},
		{[]string{"Deng.ttf"}, "DengXian", "等线"},
		{[]string{"simhei.ttf"}, "SimHei", "黑体"},
		{[]string{"simsun.ttc"}, "SimSun", "宋体"},
		{[]string{"simkai.ttf"}, "KaiTi", "楷体"},
		{[]string{"simfang.ttf"}, "FangSong", "仿宋"},
		{[]string{"NotoSansSC-*.*", "NotoSansCJK*.*"}, "Noto Sans SC", "Noto Sans SC"},
		{[]string{"SourceHanSansSC-*.*", "SourceHanSans-*.*"}, "Source Han Sans SC", "思源黑体"},
		{[]string{"NotoSerifSC-*.*"}, "Noto Serif SC", "Noto Serif SC"},
		{[]string{"SourceHanSerifSC-*.*"}, "Source Han Serif SC", "思源宋体"},
		{[]string{"LXGWWenKai-*.*"}, "LXGW WenKai", "霞鹜文楷"},
		{[]string{"msjh.ttc"}, "Microsoft JhengHei", "微軟正黑體"},
		{[]string{"YuGothR.ttc", "YuGothM.ttc"}, "Yu Gothic", "游ゴシック"},
		{[]string{"segoeui.ttf"}, "Segoe UI", "Segoe UI"},
		{[]string{"arial.ttf"}, "Arial", "Arial"},
		{[]string{"verdana.ttf"}, "Verdana", "Verdana"},
		{[]string{"georgia.ttf"}, "Georgia", "Georgia"},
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
