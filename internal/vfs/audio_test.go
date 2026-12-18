package vfs

import "testing"

func TestIsAudioFile(t *testing.T) {
	cases := map[string]bool{
		`D:\Music\Album\01 Song.FLAC`: true,
		"smb://nas/music/a/b.mp3":     true,
		"http://127.0.0.1:5000/stream/smb/srv-1?path=music%2Fa%2F03+x.m4a": true,
		"http://127.0.0.1:5000/stream/webdav/srv-2?target=https%3A%2F%2Fdav%2Fm%2Fx.opus": true,
		"https://dav.example/m/x.dsf": true,
		`D:\Films\Movie.2025.mkv`:     false,
		"http://127.0.0.1:5000/stream/smb/srv-1?path=films%2Fx.mkv": false,
		`D:\Music\cover.jpg`:              false,
		`D:\Discs\Name.TrueHD.7.1.Atmos`: false,
	}
	for in, want := range cases {
		if got := IsAudioFile(in); got != want {
			t.Errorf("IsAudioFile(%q) = %v, want %v", in, got, want)
		}
	}
	if !IsMediaFile("x.mkv") || !IsMediaFile("x.wv") || IsMediaFile("x.txt") {
		t.Error("IsMediaFile")
	}
}

func TestAudioItem(t *testing.T) {
	m := BuildMediaItemFromPath(`D:\Music\A\01 Song. Live_2019.flac`, "01 Song. Live_2019.flac", 1<<20, "local", "", "", false)
	if m.Kind != "music" || m.Container != "FLAC" || m.AudioCodec != "FLAC" || m.HdrFormat != "" {
		t.Fatalf("audio item: %+v", m)
	}
	if m.Title != "01 Song. Live 2019" {
		t.Errorf("title %q", m.Title)
	}
	if kindForExt(".flac") != "audio" || kindForExt(".mkv") != "video" || kindForExt(".iso") != "disc" {
		t.Error("kindForExt")
	}
}
