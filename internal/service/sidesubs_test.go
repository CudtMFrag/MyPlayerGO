package service

import (
	"strings"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// A remote video's subtitles are the files named after it with a
// subtitle extension, whatever comes between (a language, a group's tag).
func TestPickSideSubs(t *testing.T) {
	video := "[Airota&Nekomoe kissaten&LoliHouse] Adachi to Shimamura - 01 [BDRip 1080p HEVC-10bit FLAC].mkv"
	base := "[Airota&Nekomoe kissaten&LoliHouse] Adachi to Shimamura - 01 [BDRip 1080p HEVC-10bit FLAC]"
	other := "[Airota&Nekomoe kissaten&LoliHouse] Adachi to Shimamura - 02 [BDRip 1080p HEVC-10bit FLAC]"
	entries := []vfs.RemoteFile{
		{Rel: video},
		{Rel: base + ".TC.ass"},
		{Rel: base + ".SC.ass"},
		{Rel: base + ".srt"},
		{Rel: base + ".idx"},                     // VobSub: not through the gateway
		{Rel: base + ".nfo"},                     // not a subtitle
		{Rel: base + "-extra.ass"},               // another file whose name starts alike
		{Rel: other + ".SC.ass"},                 // the next episode's
		{Rel: base + ".sc.ASS", Dir: true},       // a folder
		{Rel: strings.ToUpper(base) + ".zh.vtt"}, // case doesn't matter
	}
	got := pickSideSubs(entries, video)
	var names []string
	for _, e := range got {
		names = append(names, e.Rel)
	}
	want := []string{strings.ToUpper(base) + ".zh.vtt", base + ".SC.ass", base + ".TC.ass", base + ".srt"}
	if len(names) != len(want) {
		t.Fatalf("got %q", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("%d: %q, want %q", i, names[i], want[i])
		}
	}
	if pickSideSubs(entries, ".mkv") != nil {
		t.Error("a nameless video matched")
	}
}
