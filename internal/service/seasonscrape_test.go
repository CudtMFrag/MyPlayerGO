package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
)

// A show kept as "Show/Season 1/…" read through the app's own folders:
// comparing two of them used to panic and take the app down.
func TestScrapeSeasonFolder(t *testing.T) {
	root := t.TempDir()
	season := filepath.Join(root, "Show", "Season 1")
	os.MkdirAll(season, 0o755)
	os.WriteFile(filepath.Join(root, "Show", "tvshow.nfo"), []byte("<tvshow><title>Show</title></tvshow>"), 0o644)
	ep := filepath.Join(season, "S01E01.mkv")
	os.WriteFile(ep, []byte("v"), 0o644)

	a := newTestAPI(t)
	sc := scrape.New(scrape.NewStore(t.TempDir()), func() scrape.Config { return scrape.Config{Providers: []string{"bangumi"}} })
	sc.Locate = a.locateMeta
	m, err := sc.Auto(context.Background(), "local|"+ep, "S01E01.mkv")
	if err != nil || m.Title != "Show" || m.Season != 1 || m.Episode != 1 {
		t.Fatalf("%v %+v", err, m)
	}
}
