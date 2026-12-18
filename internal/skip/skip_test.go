package skip

import (
	"math"
	"testing"
)

func chs(pairs ...any) []Chapter {
	var out []Chapter
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, Chapter{Time: toF(pairs[i]), Title: pairs[i+1].(string)})
	}
	return out
}

func toF(v any) float64 {
	switch x := v.(type) {
	case int:
		return float64(x)
	case float64:
		return x
	}
	panic("bad")
}

func find(segs []Segment, kind string) (Segment, bool) {
	for _, s := range segs {
		if s.Kind == kind {
			return s, true
		}
	}
	return Segment{}, false
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.6 }

// Chapter lists as a typical Jellyfin library has them.
func TestFromChaptersNamed(t *testing.T) {
	cases := []struct {
		name        string
		dur         float64
		chs         []Chapter
		intro       [2]float64 // zero: none
		outro       [2]float64
		preview     [2]float64
		noIntro     bool
		noOutro     bool
		wantPreview bool
	}{
		{name: "GitS SAC", dur: 1536, chs: chs(0, "Opening", 90, "A Part", 763, "B Part", 1380, "Ending", 1470, "Section 9 Science File"), intro: [2]float64{0, 90}, outro: [2]float64{1380, 1470}},
		{name: "Oregairu prologue", dur: 1422, chs: chs(0, "Prologue", 52.1, "Opening", 142.1, "Part A", 937.1, "Break", 942.1, "Part B", 1331.2, "Ending", 1420.1, "Preview"), intro: [2]float64{52.1, 142.1}, outro: [2]float64{1331.2, 1420.1}},
		{name: "Nichijou kana", dur: 1534, chs: chs(0, "アバン", 87, "オープニング", 177.1, "日常の６８", 444.9, "ラブ的", 1373, "こたつ"), intro: [2]float64{87, 177.1}, noOutro: true},
		{name: "Adachi kana", dur: 1446, chs: chs(0, "アバン", 142, "オープニング", 232.1, "Aパート", 736.1, "Bパート", 1340.1, "エンディング", 1430.1, "予告"), intro: [2]float64{142, 232.1}, outro: [2]float64{1340.1, 1430.1}, preview: [2]float64{1430.1, 1446}, wantPreview: true},
		// "Intro" before "Opening" is the cold open, not the OP.
		{name: "Hyouka", dur: 1543, chs: chs(0, "Intro", 58.1, "Opening", 148, "Part A", 780, "Part B", 1444.7, "Ending", 1534, "Preview"), intro: [2]float64{58.1, 148}, outro: [2]float64{1444.7, 1534}},
		// The C part after the ED is story: the outro stops before it.
		{name: "SPYxFAMILY", dur: 1450, chs: chs(0, "Avant", 251.9, "APart", 643.3, "BPart", 1311.9, "Ending", 1367.5, "Cpart", 1439.9, "Yokoku"), noIntro: true, outro: [2]float64{1311.9, 1367.5}, preview: [2]float64{1439.9, 1450}, wantPreview: true},
		{name: "Tensei avant", dur: 1420, chs: chs(0, "Avant", 32, "Opening", 122, "A Part", 749.7, "B Part", 1415, "Yokoku"), intro: [2]float64{32, 122}, noOutro: true},
		{name: "OP/ED abbreviations", dur: 1440, chs: chs(0, "Prologue", 60, "OP", 150, "Part A", 800, "Part B", 1320, "ED", 1410, "次回予告"), intro: [2]float64{60, 150}, outro: [2]float64{1320, 1410}},
		{name: "Chinese names", dur: 2700, chs: chs(0, "片头", 120, "正片", 2580, "片尾"), intro: [2]float64{0, 120}, outro: [2]float64{2580, 2700}},
		{name: "full-width OP", dur: 1440, chs: chs(0, "ＯＰ", 89, "本編", 1350, "ＥＤ"), intro: [2]float64{0, 89}, outro: [2]float64{1350, 1440}},
		// A plain-named episode with no OP/ED marks: nothing.
		{name: "scene names", dur: 2600, chs: chs(0, "The Heist", 95, "The Escape", 1400, "Aftermath"), noIntro: true, noOutro: true},
	}
	for _, c := range cases {
		segs := FromChapters(c.chs, c.dur)
		in, ok := find(segs, Intro)
		if c.noIntro {
			if ok {
				t.Errorf("%s: unexpected intro %v", c.name, in)
			}
		} else if !ok || !near(in.Start, c.intro[0]) || !near(in.End, c.intro[1]) {
			t.Errorf("%s: intro %v (ok=%v), want %v", c.name, in, ok, c.intro)
		}
		out, ok := find(segs, Outro)
		if c.noOutro {
			if ok {
				t.Errorf("%s: unexpected outro %v", c.name, out)
			}
		} else if !ok || !near(out.Start, c.outro[0]) || !near(out.End, c.outro[1]) {
			t.Errorf("%s: outro %v (ok=%v), want %v", c.name, out, ok, c.outro)
		}
		if c.wantPreview {
			pv, ok := find(segs, Preview)
			if !ok || !near(pv.Start, c.preview[0]) || !near(pv.End, c.preview[1]) {
				t.Errorf("%s: preview %v (ok=%v), want %v", c.name, pv, ok, c.preview)
			}
		}
		for _, s := range segs {
			if s.Source != SrcChapters {
				t.Errorf("%s: source %q", c.name, s.Source)
			}
		}
	}
}

// Unnamed chapters ("Chapter 01"…): the OP/ED are found by length and place.
func TestFromChaptersGeneric(t *testing.T) {
	gen := func(times ...float64) []Chapter {
		var out []Chapter
		for i, tm := range times {
			out = append(out, Chapter{Time: tm, Title: "Chapter " + string(rune('0'+(i+1)/10)) + string(rune('0'+(i+1)%10))})
		}
		return out
	}
	cases := []struct {
		name         string
		dur          float64
		times        []float64
		intro, outro [2]float64
		noIntro      bool
		noOutro      bool
	}{
		{name: "Made in Abyss", dur: 1423, times: []float64{0, 41, 131, 698, 1321, 1411}, intro: [2]float64{41, 131}, outro: [2]float64{1321, 1411}},
		{name: "Amagi", dur: 1452, times: []float64{0, 128, 217.8, 616.8, 1330.8, 1420.8, 1451.7}, intro: [2]float64{128, 217.8}, outro: [2]float64{1330.8, 1420.8}},
		{name: "White Album", dur: 1476, times: []float64{0, 62, 162, 807, 1360, 1460}, intro: [2]float64{62, 162}, outro: [2]float64{1360, 1460}},
		{name: "Tenshi", dur: 1420, times: []float64{0, 30, 120, 483, 1293, 1382, 1404}, intro: [2]float64{30, 120}, outro: [2]float64{1293, 1382}},
		// No chapter of an OP's length early on (Monogatari); its ED is the last chapter.
		{name: "Monogatari", dur: 1418, times: []float64{0, 61.1, 580.2, 756.1, 917.9, 1263, 1326.1}, noIntro: true, outro: [2]float64{1326.1, 1418}},
		// Too short to be an episode with an OP.
		{name: "short", dur: 433, times: []float64{0, 90, 200}, noIntro: true, noOutro: true},
	}
	for _, c := range cases {
		segs := FromChapters(gen(c.times...), c.dur)
		in, ok := find(segs, Intro)
		if c.noIntro {
			if ok {
				t.Errorf("%s: unexpected intro %v", c.name, in)
			}
		} else if !ok || !near(in.Start, c.intro[0]) || !near(in.End, c.intro[1]) {
			t.Errorf("%s: intro %v (ok=%v), want %v", c.name, in, ok, c.intro)
		}
		out, ok := find(segs, Outro)
		if c.noOutro {
			if ok {
				t.Errorf("%s: unexpected outro %v", c.name, out)
			}
		} else if !ok || !near(out.Start, c.outro[0]) || !near(out.End, c.outro[1]) {
			t.Errorf("%s: outro %v (ok=%v), want %v", c.name, out, ok, c.outro)
		}
	}
}

func TestNameKind(t *testing.T) {
	for title, want := range map[string]string{
		"Opening": Intro, "OP1": Intro, "op": Intro, "Opening Credits": Intro, "オープニング": Intro, "片头曲": Intro,
		"Ending": Outro, "ED2": Outro, "End Credits": Outro, "エンディング": Outro, "片尾": Outro, "Staff Roll": Outro,
		"Preview": Preview, "次回予告": Preview, "Yokoku": Preview, "下集预告": Preview,
		"Recap": Recap, "前回のあらすじ": Recap,
		"Intro": "weak-intro", "Chapter 01": "generic", "第3章": "generic", "07": "generic", "00:01:30.000": "generic", "": "generic",
		"Avant": "", "Part A": "", "Operation Overlord": "", "Bedtime": "",
	} {
		if got := nameKind(title); got != want {
			t.Errorf("nameKind(%q) = %q, want %q", title, got, want)
		}
	}
}

func TestMergePriority(t *testing.T) {
	got := Merge(1440,
		[]Segment{{Kind: Intro, Start: 30, End: 120, Source: SrcChapters}, {Kind: Outro, Start: 1300, End: 1390, Source: SrcChapters}},
		[]Segment{{Kind: Intro, Start: 0, End: 95, Source: SrcServer}},
	)
	if len(got) != 2 || got[0].Source != SrcServer || got[1].Source != SrcChapters {
		t.Fatalf("merge: %v", got)
	}
}