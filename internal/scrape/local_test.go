package scrape

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"
)

// A film as tinyMediaManager leaves it: ids and picture links in the NFO,
// the pictures and the actors' photos next to it, and a trailer.
const tmmNFO = `<movie><title>本地片名</title><year>2010</year><plot>本地简介</plot>
<uniqueid default="true" type="tmdb">100</uniqueid>
<thumb aspect="poster">https://image.example/p.jpg</thumb>
<actor><name>Tom Hanks</name><role>A</role><thumb>https://image.example/a.jpg</thumb></actor>
<actor><name>No Photo</name><role>B</role><thumb>https://image.example/b.jpg</thumb></actor></movie>`

func tmmFS() *memFS {
	return &memFS{files: map[string]string{
		"/m/Film (2010)/Film (2010).mkv":           "v",
		"/m/Film (2010)/Film (2010)-trailer.mp4":   "t",
		"/m/Film (2010)/movie.nfo":                 tmmNFO,
		"/m/Film (2010)/poster.jpg":                "POSTER",
		"/m/Film (2010)/.actors/Tom_Hanks.jpg":     "TOM",
		"/m/Pair/A.mkv":                            "v",
		"/m/Pair/B.mkv":                            "v",
		"/m/Bare (2011)/Bare.2011.1080p.mkv":       "v",
		"/m/Named (2012)/Named.2012.mkv":           "v",
		"/m/Named (2012)/Named.2012-poster.jpg":    "NAMED",
		"/m/Album/01.flac":                         "a",
		"/m/Album/cover.jpg":                       "ALBUM",
		"/m/Show/tvshow.nfo":                       "<tvshow><title>Show</title></tvshow>",
		"/m/Show/poster.jpg":                       "SHOW",
		"/m/Show/Season 1/S01E01.mkv":              "v",
		"/m/哪吒之魔童降世.2019/qqqq.mkv":                 "v",
		"/m/One Episode/One.Episode.S01E01.mkv":    "v",
		"/m/Only Art/zz-7f3a9c0b1d2e4f56.mkv":      "v",
		"/m/Only Art/poster.jpg":                   "ART",
		"/m/Only Art/zz-7f3a9c0b1d2e4f56-junk.txt": "x",
	}}
}

func TestNamedNFOStaysOffline(t *testing.T) {
	f := newFake(t, keyV3)
	sc := newTestScraper(f, t.TempDir(), keyV3)
	sc.Locate = tmmFS().locate
	key := "srv|/m/Film (2010)/Film (2010).mkv"
	m, err := sc.Auto(context.Background(), key, "Film (2010).mkv")
	if err != nil {
		t.Fatal(err)
	}
	if m.Source != "nfo" || m.ID != 100 || m.Title != "本地片名" || m.Overview != "本地简介" || !m.Local {
		t.Fatalf("meta: %+v", m)
	}
	if n := f.calls(); n != 0 {
		t.Errorf("%d requests for a complete NFO", n)
	}
	read := func(n string) string { b, _ := os.ReadFile(sc.store.ImagePath(n)); return string(b) }
	if read(m.Poster) != "POSTER" {
		t.Errorf("poster %q: a trailer next to the film hid it", read(m.Poster))
	}
	if len(m.Cast) != 2 || read(m.Cast[0].Profile) != "TOM" || m.Cast[1].Profile != "" {
		t.Errorf("cast %+v", m.Cast)
	}
}

func TestNFOOnlineFillsGaps(t *testing.T) {
	f := newFake(t, keyV3)
	sc := newTestScraper(f, t.TempDir(), keyV3)
	cfg := sc.cfg
	sc.cfg = func() Config { c := cfg(); c.NFOOnline = true; return c }
	fs := tmmFS()
	sc.Locate = fs.locate
	m, err := sc.Auto(context.Background(), "srv|/m/Film (2010)/Film (2010).mkv", "Film (2010).mkv")
	if err != nil {
		t.Fatal(err)
	}
	if m.Source != "tmdb" || m.ID != 100 || m.Title != "本地片名" || f.calls() == 0 {
		t.Fatalf("not filled online: %+v", m)
	}
	if b, _ := os.ReadFile(sc.store.ImagePath(m.Poster)); string(b) != "POSTER" {
		t.Errorf("the local poster should win, got %q", b)
	}
}

func TestReadLocal(t *testing.T) {
	f := newFake(t, keyV3)
	sc := newTestScraper(f, t.TempDir(), keyV3)
	sc.Locate = tmmFS().locate
	got := make(chan Meta, 4)
	sc.OnUpdate = func(_ string, m Meta) { got <- m }
	wait := func() Meta {
		select {
		case m := <-got:
			return m
		case <-time.After(5 * time.Second):
			t.Fatal("no update")
		}
		return Meta{}
	}
	key := "srv|/m/Film (2010)/Film (2010).mkv"
	sc.ReadLocal(key, "Film (2010).mkv")
	if m := wait(); m.Source != "nfo" || m.Title != "本地片名" {
		t.Errorf("nfo: %+v", m)
	}
	if _, ok := sc.store.Get(key); !ok {
		t.Error("an NFO's data should be kept")
	}
	// A poster without an NFO shows, and the file still counts as unmatched.
	named := "srv|/m/Named (2012)/Named.2012.mkv"
	sc.ReadLocal(named, "Named.2012.mkv")
	if m := wait(); m.Poster == "" || m.Source != "local" || m.Title != "Named" || m.Year != 2012 {
		t.Errorf("poster only: %+v", m)
	}
	if _, ok := sc.store.Get(named); ok {
		t.Error("artwork alone is not a match")
	}
	if st := sc.Status(); st.Total != 0 || f.calls() != 0 {
		t.Errorf("reading locally: status %+v, %d requests", st, f.calls())
	}
}

func TestUnmatchedFileKeepsItsPoster(t *testing.T) {
	f := newFakeOpen(t)
	sc := newOpenScraper(f, t.TempDir(), "bangumi")
	sc.Locate = tmmFS().locate
	name := "zz-7f3a9c0b1d2e4f56.mkv"
	key := "srv|/m/Only Art/" + name
	for i := range 2 { // the second time from the remembered failure
		sc.ClearPartial()
		if _, err := sc.Auto(context.Background(), key, name); err == nil {
			t.Skip("the name matched something")
		} else if !errors.Is(err, ErrNoMatch) {
			t.Fatal(err)
		}
		if m, ok := sc.Partial(key); !ok || m.Poster == "" {
			t.Errorf("round %d: poster lost: %+v", i, m)
		}
	}
}

func TestFolderCover(t *testing.T) {
	f := newFake(t, keyV3)
	sc := newTestScraper(f, t.TempDir(), keyV3)
	fs := tmmFS()
	isAudio := func(n string) bool { return strings.HasSuffix(n, ".flac") }
	for _, c := range []struct {
		dir, poster, film string
		series            bool
	}{
		{"Film (2010)", "POSTER", "Film (2010).mkv", false},
		{"Pair", "", "", false},
		{"Bare (2011)", "", "Bare.2011.1080p.mkv", false},
		{"Named (2012)", "NAMED", "Named.2012.mkv", false},
		{"Album", "", "", false},
		{"Show", "SHOW", "", true},
		{"Show/Season 1", "", "", false},
		{"One Episode", "", "", false},
	} {
		got, err := sc.FolderCover(memFolder{fs, "/m/" + c.dir}, isAudio, false)
		if err != nil {
			t.Fatal(err)
		}
		b := []byte{}
		if got.Poster != "" {
			b, _ = os.ReadFile(sc.store.ImagePath(got.Poster))
		}
		if string(b) != c.poster || got.Film != c.film || got.Series != c.series {
			t.Errorf("%s: poster %q film %q series %v", c.dir, b, got.Film, got.Series)
		}
	}
	if f.calls() != 0 {
		t.Error("folder covers reached the network")
	}
	// A replaced poster is picked up on a fresh read.
	fs.files["/m/Film (2010)/poster.jpg"] = "ANOTHER"
	got, _ := sc.FolderCover(memFolder{fs, "/m/Film (2010)"}, isAudio, true)
	if b, _ := os.ReadFile(sc.store.ImagePath(got.Poster)); string(b) != "ANOTHER" {
		t.Errorf("replaced poster: %q", b)
	}
}

func TestIsExtra(t *testing.T) {
	for name, want := range map[string]bool{
		"Film (2010)-trailer.mp4": true, "trailer.mkv": true, "Film.sample.mkv": true, "Film-behindthescenes.mkv": true, "Film-trailer2.mp4": true,
		"Trailer Park Boys.mkv": false, "The Interview.mkv": false, "Interview (2007).mkv": false, "Film.mkv": false, "The Big Short.mkv": false,
	} {
		if isExtra(name) != want {
			t.Errorf("%s: %v", name, !want)
		}
	}
}

func TestDecomposedFilenames(t *testing.T) {
	// macOS HFS+/APFS file names can be stored in NFD while NFOs and other
	// sidecars use NFC.
	nfdAmelie := "Ame\u0301lie (2001)"
	nfdZoe := "Zoe\u0308_Laurent.jpg"
	nfdCafe := "Cafe\u0301 Noir (2020)"
	nfcCafe := "Caf\u00e9 Noir (2020)"
	fs := &memFS{files: map[string]string{
		"/m/" + nfdAmelie + "/" + nfdAmelie + ".mkv":        "v",
		"/m/" + nfdAmelie + "/" + nfdAmelie + ".nfo":        `<movie><title>Amélie</title><year>2001</year><plot>Paris</plot><actor><name>Zoë Laurent</name><role>Lead</role></actor></movie>`,
		"/m/" + nfdAmelie + "/.actors/" + nfdZoe:            "ZOE",
		"/m/" + nfdCafe + "/" + nfdCafe + ".mkv":            "v",
		"/m/" + nfdCafe + "/" + nfcCafe + ".nfo":            `<movie><title>Café Noir</title><year>2020</year><plot>Noir</plot><actor><name>Zoë Laurent</name><role>Det</role></actor></movie>`,
		"/m/" + nfdCafe + "/" + nfcCafe + "-poster.jpg":     "CAFEPOSTER",
		"/m/" + nfdCafe + "/.actors/" + nfdZoe:              "ZOE2",
	}}
	f := newFake(t, keyV3)
	sc := newTestScraper(f, t.TempDir(), keyV3)
	sc.Locate = fs.locate
	read := func(n string) string { b, _ := os.ReadFile(sc.store.ImagePath(n)); return string(b) }

	m1, err := sc.Auto(context.Background(), "srv|/m/"+nfdAmelie+"/"+nfdAmelie+".mkv", nfdAmelie+".mkv")
	if err != nil || m1.Source != "nfo" || m1.Title != "Amélie" || len(m1.Cast) != 1 || read(m1.Cast[0].Profile) != "ZOE" {
		t.Fatalf("Amélie NFD actor photo missed: err=%v meta=%+v", err, m1)
	}
	m2, err := sc.Auto(context.Background(), "srv|/m/"+nfdCafe+"/"+nfdCafe+".mkv", nfdCafe+".mkv")
	if err != nil || m2.Source != "nfo" || m2.Title != "Café Noir" || read(m2.Poster) != "CAFEPOSTER" || len(m2.Cast) != 1 || read(m2.Cast[0].Profile) != "ZOE2" {
		t.Fatalf("Café NFD/NFC sidecars missed: err=%v meta=%+v", err, m2)
	}
	cov, err := sc.FolderCover(memFolder{fs, "/m/" + nfdCafe}, func(string) bool { return false }, false)
	if err != nil || cov.Film != nfdCafe+".mkv" || read(cov.Poster) != "CAFEPOSTER" {
		t.Fatalf("FolderCover NFD/NFC poster missed: err=%v cov=%+v", err, cov)
	}
	if f.calls() != 0 {
		t.Errorf("%d unexpected online requests", f.calls())
	}
}
