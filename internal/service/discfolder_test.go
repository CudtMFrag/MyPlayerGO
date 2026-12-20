package service

import (
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// The menu started a title direct playback doesn't list (a short extra):
// the handover fails, so the menu goes on, instead of opening the film.
func TestHandoffToUnlistedTitle(t *testing.T) {
	info := &vfs.DiscInfo{Titles: []vfs.DiscTitle{{Playlist: "00800", Duration: 7200, Main: true, Clips: []vfs.DiscClip{{}}}}}
	clip := func(string) string { return "http://gw/x.m2ts" }
	if _, err := applyDirectDisc(mpv.PlayRequest{FromMenu: true, DiscPlaylist: "00100"}, info, clip); err == nil {
		t.Fatal("handed over to the main feature")
	}
	out, err := applyDirectDisc(mpv.PlayRequest{DiscPlaylist: "00100"}, info, clip)
	if err != nil || out.DiscPlaylist != "00800" {
		t.Fatalf("a direct play of an unknown playlist still plays the film: %v %s", err, out.DiscPlaylist)
	}
}

func TestMayBeDiscFolder(t *testing.T) {
	cases := map[string]bool{
		"smb://nas/share/Films/F1.The.Movie.2025.2160p.UHD.Blu-ray.TrueHD.7.1.Atmos-TMT": true,
		"https://nas:5245/dav/Films/F1.2025.2160p.Atmos-TMT/":                            true,
		"sftp://nas/films/Disc":                                                            true,
		"smb://nas/share/Films/Dune.2021.2160p.mkv":                                        false,
		"smb://nas/share/Films/Disc.iso":                                                   false,
		"smb://nas/share/Music/01 Track.flac":                                              false,
		"http://127.0.0.1:1234/stream/smb/srv?path=Films%2FDisc":                           false,
		"https://jf.example/Videos/0123456789abcdef0123/stream?static=true&api_key=secret": false,
	}
	for p, want := range cases {
		if got := mayBeDiscFolder(p); got != want {
			t.Errorf("%s: got %v", p, got)
		}
	}
}
