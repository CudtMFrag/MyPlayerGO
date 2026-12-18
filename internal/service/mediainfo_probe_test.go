package service

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
)

func TestMediaDisplayPathHidesCredentials(t *testing.T) {
	host := func(id string) string {
		if id == "srv1" {
			return "nas"
		}
		return ""
	}
	cases := map[string]string{
		"smb://nas/movies/4K/Dune.ts":                                                `\\nas\movies\4K\Dune.ts`,
		"smb://user:secret@nas/movies/a%20b.mkv":                                     `\\nas\movies\a b.mkv`,
		"http://127.0.0.1:5173/stream/smb/srv1?path=movies%2F4K%2FDune.ts":           `\\nas\movies\4K\Dune.ts`,
		"https://bob:pw@dav.example.com/films/x.mkv?token=abc#t":                     "https://dav.example.com/films/x.mkv",
		"http://nas:8096/Videos/123/stream?static=true&api_key=TOKEN":                "http://nas:8096/Videos/123/stream",
		`D:\Movies\film.mkv`:                                                         `D:\Movies\film.mkv`,
		"http://127.0.0.1:1/stream/webdav/d1?target=https%3A%2F%2Fu%3Ap%40h%2Fa.mkv": "https://h/a.mkv",
	}
	for in, want := range cases {
		if got := mediaDisplayPath(in, host); got != want {
			t.Errorf("mediaDisplayPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestFFMetadataChapters(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c.ffmetadata")
	_ = os.WriteFile(p, []byte(";FFMETADATA1\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=0\nEND=61000\n[CHAPTER]\nTIMEBASE=1/1000\nSTART=61000\nEND=90000\ntitle=Two\n"), 0o644)
	ch := readFFMetadataChapters(p)
	if len(ch) != 2 || ch[1].Start != 61 || ch[1].Title != "Two" {
		t.Fatalf("chapters %+v", ch)
	}
}

func TestMediaInfoSource(t *testing.T) {
	edl := "edl://!no_chapters;%43%http://127.0.0.1:9/stream/x?path=00075.m2ts,0,10;"
	if got := mediaInfoSource(edl); got != "http://127.0.0.1:9/stream/x?path=00075.m2ts" {
		t.Errorf("edl source %q", got)
	}
	if got := mediaInfoSource("bd://1"); got != "" {
		t.Errorf("bd source %q", got)
	}
	if clipName("http://127.0.0.1:9/stream/smb/s?dovi=1&path=Disc%2FBDMV%2FSTREAM%2F00800.m2ts") != "00800.m2ts" {
		t.Error("clip name")
	}
	for s, ts := range map[string]bool{
		"http://127.0.0.1:9/stream/smb/s?dovi=1&path=Disc%2FBDMV%2FSTREAM%2F00800.m2ts": true,
		"http://127.0.0.1:9/stream/smb/s?path=a%2FChasing.the.Light.ts":                 true,
		"http://127.0.0.1:9/stream/smb/s?path=a%2FFoundation.ts.S02E04.mkv":             false,
		"http://nas:8096/Videos/1/stream?static=true&api_key=x":                         false,
	} {
		if transportStream.MatchString(unescaped(s)) != ts {
			t.Errorf("transport stream %q: want %v", s, ts)
		}
	}
	if discLangs([]mpv.DiscStreamMeta{{PID: 4352, Lang: "eng"}})[4352] != "eng" {
		t.Error("disc langs")
	}
}
