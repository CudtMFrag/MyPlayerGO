package service

import (
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mediainfo"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
)

func TestRatesOf(t *testing.T) {
	track := func(kind string, kv ...string) mediainfo.Track {
		f := map[string]string{}
		for i := 0; i < len(kv); i += 2 {
			f[kv[i]] = kv[i+1]
		}
		return mediainfo.Track{Type: kind, F: f}
	}
	g := track("General", "OverallBitRate", "10000000")
	for _, c := range []struct {
		name   string
		tracks []mediainfo.Track
		video  float64
		about  bool
	}{
		{"written", []mediainfo.Track{g, track("Video", "BitRate", "9000000"), track("Audio", "BitRate", "640000")}, 9000000, false},
		{"the rest", []mediainfo.Track{g, track("Video"), track("Audio", "BitRate", "640000")}, 9360000, true},
		{"encoder's target", []mediainfo.Track{g, track("Video", "BitRate_Nominal", "8000000"), track("Audio")}, 8000000, true},
		{"unknown", []mediainfo.Track{g, track("Video"), track("Audio")}, 0, true},
	} {
		r := ratesOf(&mediainfo.File{Tracks: c.tracks})
		if r.Video != c.video || r.VideoAbout != c.about || len(r.Audio) != 1 {
			t.Errorf("%s: %+v", c.name, r)
		}
	}
}

func TestBuffered(t *testing.T) {
	s := mpv.LiveSnapshot{Running: true, TimePos: 100, CacheEnd: 104, Duration: 6000}
	if buffered(s) {
		t.Error("4 s ahead is not enough")
	}
	s.CacheEnd = 112
	if !buffered(s) {
		t.Error("12 s ahead is enough")
	}
	s.Buffering = true
	if buffered(s) {
		t.Error("never while buffering")
	}
	if !buffered(mpv.LiveSnapshot{Running: true, TimePos: 5996, CacheEnd: 6000, Duration: 6000}) {
		t.Error("the rest of the file is enough")
	}
}
