package mediainfo

import (
	"os"
	"strings"
	"testing"
)

func load(t *testing.T, name string) *File {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	f, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// row finds a section by title and a row by label.
func row(t *testing.T, r Report, section, label string) string {
	t.Helper()
	for _, s := range r.Sections {
		if s.Title != section {
			continue
		}
		for _, x := range s.Rows {
			if x.Label == label {
				return x.Value
			}
		}
		t.Fatalf("%s has no row %q (rows %+v)", section, label, s.Rows)
	}
	t.Fatalf("no section %q", section)
	return ""
}

func want(t *testing.T, r Report, section, label, value string) {
	t.Helper()
	if got := row(t, r, section, label); got != value {
		t.Errorf("%s / %s = %q, want %q", section, label, got, value)
	}
}

func chips(r Report) string {
	var s []string
	for _, c := range r.Chips {
		s = append(s, c.Text)
	}
	return strings.Join(s, "|")
}

func TestFormatters(t *testing.T) {
	cases := map[string]string{
		Pixels(3840):                             "3" + Thin + "840 像素",
		BitRate(66_900_000):                      "66.9 Mb/s",
		BitRate(109_000_000):                     "109 Mb/s",
		BitRate(5_547_000):                       "5" + Thin + "547 kb/s",
		BitRate(448_000):                         "448 kb/s",
		Duration(95):                             "1 分钟 35 秒",
		Duration(2*3600 + 35*60 + 12):            "2 小时 35 分钟",
		Duration(48.965):                         "48 秒 965 毫秒",
		Size(377487360):                          "360 MiB",
		Size(57627231):                           "55.0 MiB",
		Size(62914560000):                        "58.6 GiB",
		FrameRate(59.94, 60000, 1001, 0):         "59.940 (60000/1001) FPS",
		FrameRate(24, 24, 1, 0):                  "24.000 FPS",
		FrameRate(31.25, 0, 0, 1536):             "31.250 FPS (1536 SPF)",
		SampleRate(48000):                        "48.0 kHz",
		SampleRate(44100):                        "44.1 kHz",
		AspectRatio(1.778):                       "16:9",
		AspectRatio(2.4):                         "2.40:1",
		AspectRatio(1.85):                        "1.85:1",
		ChannelShort(8, "L R C LFE Ls Rs Lb Rb"): "7.1",
		ChannelShort(2, "L R"):                   "2.0",
		ChannelShort(6, "5.1(side)"):             "5.1",
		Clock(3725.5):                            "01:02:05.500",
	}
	for got, exp := range cases {
		if got != exp {
			t.Errorf("got %q, want %q", got, exp)
		}
	}
}

func TestBlurayClip(t *testing.T) {
	f := load(t, "bdav-dune.json")
	r := Build(f, Options{
		CompleteName: `\\nas\movies\Dune.Part.Two.2024.UHD.BluRay\BDMV\STREAM\00075.m2ts`,
		DoviProfile:  7, DoviEL: "FEL",
		DiscPlaylist: "00800", DiscDuration: 9960, DiscClip: "00075.m2ts", DiscClips: 1,
		StreamLangs: map[int]string{4352: "eng", 4768: "chi"},
	})
	if r.Engine != "MediaInfo 26.10" {
		t.Errorf("engine %q", r.Engine)
	}
	want(t, r, "通用", "格式", "BDAV")
	want(t, r, "通用", "格式/信息", "Blu-ray Video")
	want(t, r, "通用", "时长", "2 小时 46 分钟")
	want(t, r, "通用", "蓝光标题", "00800.mpls")
	want(t, r, "通用", "总体码率", "61.5 Mb/s")
	want(t, r, "通用", "最大总体码率", "109 Mb/s")
	want(t, r, "视频 #1", "ID", "4113 (0x1011)")
	want(t, r, "视频 #1", "菜单 ID", "1 (0x1)")
	want(t, r, "视频 #1", "格式配置", "Main 10@L5.1@High")
	// MediaInfo missed the cut clip's Dolby Vision; the RPU sniff adds it.
	want(t, r, "视频 #1", "HDR 格式", "Dolby Vision, Profile 7, BL+EL+RPU / SMPTE ST 2086, HDR10 compatible")
	want(t, r, "视频 #1", "杜比视界增强层", "FEL（完整增强层）")
	want(t, r, "视频 #1", "宽度", "3"+Thin+"840 像素")
	want(t, r, "视频 #1", "帧率", "23.976 (24000/1001) FPS")
	want(t, r, "视频 #1", "色度抽样", "4:2:0 (Type 2)")
	want(t, r, "视频 #1", "位深", "10 位")
	want(t, r, "视频 #1", "母带显示器亮度", "最低 0.0001 cd/m², 最高 1000 cd/m²")
	want(t, r, "视频 #1", "MaxCLL", "763 cd/m²")
	want(t, r, "音频 #1", "格式", "MLP FBA AC-3 16-ch")
	want(t, r, "音频 #1", "商业名称", "Dolby TrueHD with Dolby Atmos")
	want(t, r, "音频 #1", "混流模式", "流扩展 (Stream extension)")
	want(t, r, "音频 #1", "声道数", "8 声道")
	want(t, r, "音频 #1", "采样率", "48.0 kHz")
	want(t, r, "音频 #1", "帧率", "31.250 FPS (1536 SPF)")
	want(t, r, "音频 #1", "压缩模式", "无损")
	want(t, r, "音频 #1", "相对视频延迟", "-548 毫秒")
	want(t, r, "音频 #1", "语言", "英语")
	want(t, r, "音频 #1", "动态对象数", "11")
	want(t, r, "文本 #1", "语言", "中文")
	if c := chips(r); c != "4K|DV P7 FEL|HDR10|HEVC|TrueHD 7.1|Atmos|360 MiB|2 小时 46 分钟" {
		t.Errorf("chips %q", c)
	}
	if r.Sections[0].Rows[1].Key != "CompleteName" {
		t.Errorf("first general rows %+v", r.Sections[0].Rows[:2])
	}
}

func TestDolbyVisionTS(t *testing.T) {
	r := Build(load(t, "ts-dv-p7.json"), Options{CompleteName: "x.ts"})
	want(t, r, "视频", "HDR 格式", "Dolby Vision, Version 1.0, Profile 7.6, dvhe.07.06, BL+EL+RPU, Blu-ray compatible / SMPTE ST 2086, HDR10 compatible")
	want(t, r, "视频", "帧率", "59.940 (60000/1001) FPS")
	want(t, r, "通用", "总体码率", "66.9 Mb/s")
	want(t, r, "通用", "时长", "2 小时 35 分钟")
	want(t, r, "音频", "商业名称", "Dolby Digital Plus with Dolby Atmos")
	want(t, r, "音频", "相对视频延迟", "-21 毫秒")
	want(t, r, "菜单", "格式", "HEVC / E-AC-3 / PGS")
	if c := chips(r); c != "4K|DV P7|HDR10|HEVC|DD+ 5.1|Atmos|58.6 GiB|2 小时 35 分钟" {
		t.Errorf("chips %q", c)
	}
}

// A whole Blu-ray clip: MediaInfo puts the Dolby Vision configuration on
// the EL stream; the base layer shows it too.
func TestBlurayEnhancementLayerConfig(t *testing.T) {
	r := Build(load(t, "bdav-dv-el.json"), Options{DoviEL: "FEL"})
	want(t, r, "视频 #1", "HDR 格式", "Dolby Vision, Version 1.0, Profile 7.6, dvhe.07.06, BL+EL+RPU, Blu-ray compatible / SMPTE ST 2086, HDR10 compatible")
	want(t, r, "视频 #1", "杜比视界增强层", "FEL（完整增强层）")
	if c := chips(r); !strings.HasPrefix(c, "4K|DV P7 FEL|HDR10|HEVC") {
		t.Errorf("chips %q", c)
	}
}

func TestMatroskaChaptersAndLanguages(t *testing.T) {
	r := Build(load(t, "mkv-chapters.json"), Options{CompleteName: `D:\Movies\Test.mkv`})
	want(t, r, "通用", "格式", "Matroska")
	want(t, r, "通用", "格式版本", "版本 4")
	want(t, r, "视频", "格式设置", "CABAC / 4 参考帧")
	want(t, r, "视频", "格式配置", "High@L4")
	want(t, r, "音频 #1", "标题", "日语原声 5.1")
	want(t, r, "音频 #1", "语言", "日语")
	want(t, r, "音频 #1", "默认", "是")
	want(t, r, "音频 #2", "默认", "否")
	want(t, r, "文本", "标题", "简体中文")
	want(t, r, "菜单", "00:00:30.000", "追逐 The Chase")
	var menu Section
	for _, s := range r.Sections {
		if s.Kind == "menu" {
			menu = s
		}
	}
	if len(menu.Rows) != 3 || menu.Rows[0].Value != "序章 Opening" {
		t.Errorf("chapters %+v", menu.Rows)
	}
}

func TestHDR10(t *testing.T) {
	r := Build(load(t, "mkv-hdr10.json"), Options{})
	want(t, r, "视频", "HDR 格式", "SMPTE ST 2086, HDR10 compatible")
	want(t, r, "视频", "传输特性", "PQ")
	if c := chips(r); !strings.HasPrefix(c, "4K|HDR10|HEVC") {
		t.Errorf("chips %q", c)
	}
}
