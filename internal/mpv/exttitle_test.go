package mpv

import "testing"

func TestExternalTitle(t *testing.T) {
	cases := []struct {
		title, file string
		ext         bool
		want        string
	}{
		{"srv-1?target=https://h/a b.SC.ass", "http://127.0.0.1:5000/stream/webdav/srv-1?target=https%3A%2F%2Fh%2Fdav%2Fa%2520b.SC.ass", true, "a b.SC.ass"},
		{"", "http://127.0.0.1:5000/stream/smb/s?path=share%2Fdir%2Ff.srt", true, "f.srt"},
		{"x?path=…", "http://127.0.0.1:5000/stream/rfs/s?path=%2Fm%2Fg.zh.ass", true, "g.zh.ass"},
		// What mpv really gives: the address unescaped once, cut at its last
		// slash, so the WebDAV listing's escapes remain (seen on macOS).
		{"%5BAirota&Nekomoe%20kissaten&LoliHouse%5D%20Adachi%20to%20Shimamura%20-%2001%20%5BBDRip%201080p%20HEVC-10bit%20FLAC%5D.SC.ass",
			"https://127.0.0.1:5000/stream/webdav/srv-1?target=https%3A%2F%2Fh%2Fdav%2Flocal%2FMedia%2F3%2520Anime%2F%255BAirota%26Nekomoe%2520kissaten%26LoliHouse%255D%2520Adachi%2520to%2520Shimamura%2520-%252001%2520%255BBDRip%25201080p%2520HEVC-10bit%2520FLAC%255D.SC.ass",
			true, "[Airota&Nekomoe kissaten&LoliHouse] Adachi to Shimamura - 01 [BDRip 1080p HEVC-10bit FLAC].SC.ass"},
		{"Signs", "http://127.0.0.1:5000/stream/webdav/s?target=https%3A%2F%2Fh%2Fx.ass", true, "Signs"}, // a real title stays
		{"local.ass", `D:\v\local.ass`, true, "local.ass"},
		{"Track", "", false, "Track"},
	}
	for _, c := range cases {
		if got := externalTitle(c.title, c.file, c.ext); got != c.want {
			t.Errorf("externalTitle(%q, %q) = %q, want %q", c.title, c.file, got, c.want)
		}
	}
	if o := subFileOpts([]string{"http://g/a?target=x%2Cy,z"}); len(o) != 1 || o[0] != "sub-files-append=%25%http://g/a?target=x%2Cy,z" {
		t.Errorf("subFileOpts: %q", o)
	}
}
