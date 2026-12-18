//go:build live

// Live checks against the real keyless APIs: go test -tags live -run Live -v ./internal/scrape/
package scrape

import (
	"context"
	"os"
	"testing"
	"time"
)

func liveScraper(t *testing.T, providers ...string) *Scraper {
	t.Helper()
	return New(NewStore(t.TempDir()), func() Config { return Config{Providers: providers} })
}

func logMeta(t *testing.T, m Meta) {
	t.Helper()
	t.Logf("%s %s #%d %q / %q (%d) rating %.1f genres %v cast %d poster %v backdrop %v | S%dE%d %q runtime %d | %.60q",
		m.Source, m.Kind, m.ID, m.Title, m.OriginalTitle, m.Year, m.Rating, m.Genres, len(m.Cast),
		m.Poster != "", m.Backdrop != "", m.Season, m.Episode, m.EpisodeTitle, m.RuntimeMin, m.Overview)
}

func TestLiveAutoWithoutKey(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	sc := liveScraper(t, "tmdb", "bangumi", "tvmaze", "itunes") // no TMDB key: skipped
	for _, c := range []struct {
		name, src string
		id        int
	}{
		{"[Nekomoe kissaten] Shingeki no Kyojin - 01 [1080p].mkv", "bangumi", 55770},
		{"【进击的巨人】[Group] Shingeki no Kyojin S2 - 05 [1080p].mkv", "bangumi", 118335},
		{"Breaking.Bad.S01E01.1080p.mkv", "tvmaze", 169},
	} {
		m, err := sc.Auto(ctx, c.name, c.name)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		logMeta(t, m)
		if m.Source != c.src || m.ID != c.id || m.EpisodeTitle == "" || m.Poster == "" {
			t.Errorf("%s: got %s #%d", c.name, m.Source, m.ID)
		}
		if _, err := os.Stat(sc.store.ImagePath(m.Poster)); err != nil {
			t.Errorf("poster not cached: %v", err)
		}
	}
}

func TestLiveSearch(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	sc := liveScraper(t, "bangumi", "tvmaze", "itunes")
	for _, q := range []struct{ query, kind, src string }{
		{"进击的巨人", "", "bangumi"},
		{"Breaking Bad", "tv", ""},
		{"Inception", "movie", ""},
	} {
		cs, err := sc.Search(ctx, q.query, 0, q.kind, q.src)
		if err != nil {
			t.Errorf("%q: %v", q.query, err)
			continue
		}
		for i, c := range cs {
			if i < 5 {
				t.Logf("%q -> %s %s #%d %q / %q (%d) score %.3f", q.query, c.Source, c.Kind, c.ID, c.Title, c.OriginalTitle, c.Year, c.Score)
			}
		}
		if q.query != "Inception" && len(cs) == 0 {
			t.Errorf("%q: no results", q.query)
		}
	}
}

func TestLiveITunes(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	sc := liveScraper(t, "itunes")
	// Lookups by id (search is spotty for films).
	m, err := sc.Fetch(ctx, "itunes", "movie", 400763833, 0, 0)
	if err != nil || m.Title != "Inception" || m.Year != 2010 || m.Poster == "" {
		t.Errorf("movie lookup: %v %+v", err, m)
	} else {
		logMeta(t, m)
	}
	m, err = sc.Fetch(ctx, "itunes", "tv", 271382034, 1, 1)
	if err != nil || m.Title != "Breaking Bad" || m.EpisodeTitle == "" {
		t.Errorf("series lookup: %v %+v", err, m)
	} else {
		logMeta(t, m)
	}
	for _, name := range []string{"Breaking.Bad.S01E01.1080p.mkv", "Inception.2010.1080p.mkv"} {
		m, err := sc.Auto(ctx, name, name)
		if err != nil {
			t.Logf("iTunes Auto %s: %v", name, err)
			continue
		}
		logMeta(t, m)
	}
}

func TestLiveChainsawManAndJunk(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	sc := liveScraper(t, "tmdb", "bangumi", "tvmaze", "itunes") // no TMDB key: skipped
	name := "【电锯人蕾赛篇】Chainsaw.Man.The.Movie.Reze.Arc.2025.2160p.WEB-DL.CLEAN.Japanese+English.DUAL.DDP5.1.DV.HDR10.x265.CHS.MULTISUB-PiPiXia.mkv"
	m, err := sc.Auto(ctx, "srv|/Movies/"+name, name)
	if err != nil {
		t.Fatalf("Chainsaw Man: %v", err)
	}
	logMeta(t, m)
	if m.Kind != "movie" || m.Year != 2025 || m.Source != "bangumi" || m.ID != 470660 {
		t.Errorf("Chainsaw Man matched %s %s #%d %q (%d)", m.Source, m.Kind, m.ID, m.Title, m.Year)
	}
	g, cs, err := sc.Suggest(ctx, "srv|/Movies/"+name, name)
	if err != nil || len(cs) == 0 || cs[0].ID != 470660 {
		t.Errorf("suggest: %v %+v first of %d", err, g, len(cs))
	}
	for i, c := range cs {
		if i < 4 {
			t.Logf("suggest %d: %s %s #%d %q (%d) %.3f", i, c.Source, c.Kind, c.ID, c.Title, c.Year, c.Score)
		}
	}
	for _, junk := range []string{"【影之刃零4K120 2】实机.mp4", "样张6 动效测试 网格.mp4", "28dbc179672f0e0a9d4c1e7b3a.mp4", "Apex Legends 录像.mp4", "瓦.mp4", "三角洲行动 2025-01-03 22-11-05.mp4"} {
		if m, err := sc.Auto(ctx, "srv|/v/"+junk, junk); err == nil {
			t.Errorf("%s matched %s #%d %q", junk, m.Source, m.ID, m.Title)
		}
	}
}
