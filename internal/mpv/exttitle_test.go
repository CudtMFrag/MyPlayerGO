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
