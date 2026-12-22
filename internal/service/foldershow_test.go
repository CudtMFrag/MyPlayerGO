package service

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

func TestShowEpisodes(t *testing.T) {
	root := t.TempDir()
	put := func(names ...string) {
		for _, n := range names {
			p := filepath.Join(root, filepath.FromSlash(n))
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, []byte("v"), 0o644)
		}
	}
	put("大江大河(2018)/Season 1/Like.a.Flowing.River.S01E02.mkv", "大江大河(2018)/Season 1/Like.a.Flowing.River.S01E01.mkv", "大江大河(2018)/第二季/01.mkv",
		"大江大河(2018)/Specials/S00E01.mkv", "大江大河(2018)/花絮/making.mkv", "大江大河(2018)/Season 1/x-trailer.mkv")
	put("大宅门(2001)/01.mp4", "大宅门(2001)/02.mp4", "大宅门(2001)/03.mp4")
	put("Peaky/Peaky.Blinders.S01.1080p.BluRay/Peaky.Blinders.S01E01.mkv", "Peaky/Peaky.Blinders.S02.1080p.BluRay/Peaky.Blinders.S02E01.mkv")
	put("是，大臣系列/是，大臣/Yes.Minister.S01E01.mkv", "是，大臣系列/是，大臣/Yes.Minister.S01E02.mkv", "是，大臣系列/是，首相/Yes.Prime.Minister.S01E01.mkv", "是，大臣系列/是，首相/Yes.Prime.Minister.S01E02.mkv")
	put("Packs/Show.A.S01.1080p/Show.A.S01E01.mkv", "Packs/Show.B.S01.1080p/Show.B.S01E01.mkv")
	put("进击的巨人/[VCB] Attack on Titan/[VCB] Attack on Titan [01].mkv", "进击的巨人/[VCB] Attack on Titan/[VCB] Attack on Titan [02].mkv")
	put("Trilogy/Film One (2001).mkv", "Trilogy/Film Two (2003).mkv")
	put("New Show/Season 1/New.Show.S01E01.mkv")
	put("Many/a/x.S01E01.mkv", "Many/b/x.S01E02.mkv", "Many/c/x.S01E03.mkv", "Many/d/x.S01E04.mkv")
	calls := 0
	list := func(p string) (vfs.Listing, error) { calls++; return vfs.ListLocalFolder("r", root, p) }
	for dir, want := range map[string]string{
		"/大江大河(2018)":  "1x1 1x2 2x1 0x1",
		"/大宅门(2001)":   "1x1 1x2 1x3",
		"/Peaky":       "1x1 2x1",
		"/是，大臣系列":      "",
		"/是，大臣系列/是，大臣": "1x1 1x2",
		"/Packs":       "",
		"/进击的巨人":       "1x1 1x2",
		"/Trilogy":     "",
		"/New Show":    "1x1",
		"/Many":        "",
		"/":            "",
	} {
		eps, err := showEpisodes(list, dir)
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		for i, e := range eps {
			if i > 0 {
				got += " "
			}
			got += fmt.Sprintf("%dx%d", e.Season, e.Episode)
		}
		if got != want {
			t.Errorf("%s: %q, want %q", dir, got, want)
		}
	}
	// A folder of many folders isn't opened folder by folder.
	calls = 0
	if _, err := showEpisodes(list, "/Many"); err != nil || calls != 1 {
		t.Errorf("%d listings for a collection (%v)", calls, err)
	}
}
