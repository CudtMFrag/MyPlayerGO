package store

import "testing"

func TestStripMediaToken(t *testing.T) {
	for in, want := range map[string]string{
		"http://nas:8096/Videos/abc/stream?static=true&api_key=TOK&MediaSourceId=s1": "http://nas:8096/Videos/abc/stream?MediaSourceId=s1&static=true",
		"https://nas/jf/Audio/abc/universal?api_key=TOK":                             "https://nas/jf/Audio/abc/universal",
		"http://nas:8096/Videos/abc/stream?static=true":                              "http://nas:8096/Videos/abc/stream?static=true",
		"http://cdn/live.m3u8?api_key=KEEP":                                          "http://cdn/live.m3u8?api_key=KEEP",
		"smb://nas/share/Videos/a/b.mkv":                                             "smb://nas/share/Videos/a/b.mkv",
		`D:\Videos\x\api_key=1.mkv`:                                                  `D:\Videos\x\api_key=1.mkv`,
	} {
		if got := StripMediaToken(in); got != want {
			t.Errorf("StripMediaToken(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStripHistoryTokensDedupes(t *testing.T) {
	h := stripHistoryTokens([]HistoryEntry{
		{Path: "http://nas/Videos/a/stream?static=true&api_key=new", PlayedAt: 2},
		{Path: "http://nas/Videos/a/stream?static=true&api_key=old", PlayedAt: 1},
		{Path: "smb://nas/share/b.mkv", PlayedAt: 0},
	})
	if len(h) != 2 || h[0].PlayedAt != 2 || h[0].Path != "http://nas/Videos/a/stream?static=true" {
		t.Fatalf("got %+v", h)
	}
}
