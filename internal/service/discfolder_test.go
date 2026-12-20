package service

import "testing"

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
