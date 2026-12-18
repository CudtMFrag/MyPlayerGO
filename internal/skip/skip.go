// Package skip finds an episode's intro (片头) and outro (片尾): from the
// media server's marks and from its chapters (by name, or by the typical
// place and length of an anime OP/ED when chapters are unnamed). Only these
// two: manual per-season rules and audio fingerprinting cost too much for
// what they gave. Films never get any of this: package service only asks
// for episodes.
package skip

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Kinds of segment.
const (
	Intro   = "intro"
	Recap   = "recap"
	Outro   = "outro"
	Preview = "preview"
)

// Sources of a segment, most trusted first.
const (
	SrcServer   = "server"
	SrcChapters = "chapters"
)

// Segment is a part of the episode that can be skipped, in seconds.
type Segment struct {
	Kind   string  `json:"kind"`
	Start  float64 `json:"start"`
	End    float64 `json:"end"`
	Source string  `json:"source"`
}

// Len is the segment's length.
func (s Segment) Len() float64 { return s.End - s.Start }

// Chapter is a chapter of the file: its title and start.
type Chapter struct {
	Title string
	Time  float64
}

/* ---------- Chapters by name ---------- */

var (
	// A strong opening name: OP, OP1, Opening, オープニング, 片头…
	reIntro = regexp.MustCompile(`(^|[^a-z])op(\d+|[^a-z]|$)|opening|オープニング|片头|片頭|主题曲|title sequence|main titles?|theme song`)
	// "Intro" alone: the OP on some releases, the cold open before it on
	// others (冰菓: Intro, Opening, Part A…).
	reIntroWeak = regexp.MustCompile(`^(the )?intro(duction)?\b`)
	reRecap     = regexp.MustCompile(`recap|previously|前情提要|前情回顾|前回のあらすじ|あらすじ|上集回顾|剧情回顾`)
	reOutro     = regexp.MustCompile(`(^|[^a-z])ed(\d+|[^a-z]|$)|ending|エンディング|片尾|credits|staff ?roll|end ?roll|エンドロール|スタッフ|演职员|职员表|outro`)
	rePreview   = regexp.MustCompile(`preview|next (episode|time)|予告|次回|yokoku|预告|下集|下回|下期`)
	// Names that say nothing: "Chapter 01", "第3章", "07", "00:01:30.000".
	reGeneric = regexp.MustCompile(`^((chapter|chap|ch|capitulo|chapitre|kapitel|scene|章节|チャプター)\s*)?[#№]?\s*\d+\s*(章|話|话|节)?$|^第\s*[\d一二三四五六七八九十]+\s*(章|話|话|节)$|^\d{1,2}:\d{2}(:\d{2})?([.,]\d+)?$`)
)

// fold lowercases and turns full-width forms into ASCII ("ＯＰ" → "op").
func fold(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if r >= 0xFF01 && r <= 0xFF5E {
			r -= 0xFEE0
		} else if r == 0x3000 {
			r = ' '
		}
		b.WriteRune(unicode.ToLower(r))
	}
	return b.String()
}

// nameKind says what a chapter's name calls it: a kind, "weak-intro",
// "generic" (a name that says nothing) or "" (a real name of something else).
func nameKind(title string) string {
	t := fold(title)
	switch {
	case t == "" || reGeneric.MatchString(t):
		return "generic"
	case rePreview.MatchString(t):
		return Preview
	case reRecap.MatchString(t):
		return Recap
	case reIntro.MatchString(t):
		return Intro
	case reOutro.MatchString(t):
		return Outro
	case reIntroWeak.MatchString(t):
		return "weak-intro"
	}
	return ""
}

type span struct {
	start, end float64
	kind       string
}

// FromChapters finds the intro, recap, outro and preview of an episode of
// length dur from its chapters.
func FromChapters(chs []Chapter, dur float64) []Segment {
	if len(chs) < 2 || dur <= 0 {
		return nil
	}
	sorted := append([]Chapter(nil), chs...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Time < sorted[j].Time })
	spans := make([]span, 0, len(sorted))
	for i, c := range sorted {
		end := dur
		if i+1 < len(sorted) {
			end = sorted[i+1].Time
		}
		if c.Time >= dur || end <= c.Time {
			continue
		}
		spans = append(spans, span{start: math.Max(0, c.Time), end: math.Min(end, dur), kind: nameKind(c.Title)})
	}
	if len(spans) < 2 {
		return nil
	}

	var out []Segment
	named := false
	for _, s := range spans {
		if s.kind == Intro || s.kind == Outro {
			named = true
		}
	}
	// "Intro" is the opening only when nothing else is called that.
	hasStrongIntro := false
	for _, s := range spans {
		if s.kind == Intro {
			hasStrongIntro = true
		}
	}
	for i := range spans {
		if spans[i].kind == "weak-intro" {
			l := spans[i].end - spans[i].start
			if !hasStrongIntro && l >= 20 && l <= 150 && spans[i].start <= dur*0.3 {
				spans[i].kind = Intro
				named = true
			} else {
				spans[i].kind = ""
			}
		}
	}
	// Consecutive chapters of one kind make one segment (OP split in two).
	for i := 0; i < len(spans); i++ {
		k := spans[i].kind
		if k != Intro && k != Outro && k != Recap && k != Preview {
			continue
		}
		j := i
		for j+1 < len(spans) && spans[j+1].kind == k {
			j++
		}
		seg := Segment{Kind: k, Start: spans[i].start, End: spans[j].end, Source: SrcChapters}
		i = j
		if valid(seg, dur) {
			out = append(out, seg)
		}
	}
	if named {
		return firstOfKind(out)
	}

	// Unnamed chapters: only when every name says nothing (real scene
	// names are a film's or a special's, not an episode's OP/ED marks).
	for _, s := range spans {
		if s.kind != "generic" {
			return firstOfKind(out)
		}
	}
	if dur < 10*60 {
		return firstOfKind(out)
	}
	if seg, ok := guessIntro(spans, dur); ok {
		out = append(out, seg)
	}
	if seg, ok := guessOutro(spans, dur); ok {
		out = append(out, seg)
	}
	return firstOfKind(out)
}

// guessIntro: a chapter as long as an anime OP (75–115 s, ideally 90) early
// in the episode, followed by a longer one (the A part).
func guessIntro(spans []span, dur float64) (Segment, bool) {
	best, bestD := -1, math.MaxFloat64
	limit := math.Min(dur*0.3, 7*60)
	for i, s := range spans {
		l := s.end - s.start
		if s.start > limit || l < 75 || l > 115 {
			continue
		}
		if i+1 >= len(spans) || spans[i+1].end-spans[i+1].start < 120 {
			continue
		}
		if d := math.Abs(l - 90); d < bestD {
			best, bestD = i, d
		}
	}
	if best < 0 {
		return Segment{}, false
	}
	return Segment{Kind: Intro, Start: spans[best].start, End: spans[best].end, Source: SrcChapters}, true
}

// guessOutro: a chapter as long as an ED (70–115 s) near the end, after
// which at most a preview's worth (≤ 75 s) is left.
func guessOutro(spans []span, dur float64) (Segment, bool) {
	best, bestD := -1, math.MaxFloat64
	for i, s := range spans {
		l := s.end - s.start
		if s.start < dur*0.7 || l < 70 || l > 115 || dur-s.end > 75 {
			continue
		}
		if d := math.Abs(l - 90); d < bestD {
			best, bestD = i, d
		}
	}
	if best < 0 {
		return Segment{}, false
	}
	return Segment{Kind: Outro, Start: spans[best].start, End: spans[best].end, Source: SrcChapters}, true
}

// valid: a believable length and place for its kind.
func valid(s Segment, dur float64) bool {
	l := s.Len()
	switch s.Kind {
	case Intro, Recap:
		return l >= 5 && l <= 300 && s.Start < dur*0.5
	case Outro:
		return l >= 5 && l <= 600 && s.End > dur*0.5
	case Preview:
		return l >= 3 && l <= 180 && s.Start > dur*0.5
	}
	return false
}

// firstOfKind keeps one segment per kind (the first), in time order.
func firstOfKind(in []Segment) []Segment {
	seen := map[string]bool{}
	var out []Segment
	for _, s := range in {
		if seen[s.Kind] {
			continue
		}
		seen[s.Kind] = true
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

/* ---------- Putting the sources together ---------- */

// Merge picks, for each kind, the segment of the most trusted source that
// has one: the media server, then the chapters. Segments are clipped to
// [0, dur] and sorted.
func Merge(dur float64, sources ...[]Segment) []Segment {
	rank := map[string]int{SrcServer: 0, SrcChapters: 1}
	best := map[string]Segment{}
	for _, list := range sources {
		for _, s := range list {
			if dur > 0 {
				s.Start = math.Max(0, s.Start)
				s.End = math.Min(dur, s.End)
			}
			if s.End-s.Start < 2 {
				continue
			}
			cur, ok := best[s.Kind]
			if !ok || rank[s.Source] < rank[cur.Source] {
				best[s.Kind] = s
			}
		}
	}
	out := make([]Segment, 0, len(best))
	for _, s := range best {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}
