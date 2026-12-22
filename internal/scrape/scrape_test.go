package scrape

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

const (
	keyV3 = "0123456789abcdef0123456789abcdef"
	keyV4 = "eyJhbGciOiJIUzI1NiJ9.fake.token"
)

// fakeTMDB serves the TMDB endpoints the scraper uses plus an image host.
type fakeTMDB struct {
	t        *testing.T
	key      string
	api, img *httptest.Server
	apiCalls atomic.Int64
	imgCalls atomic.Int64

	mu       sync.Mutex
	hits     map[string]int // API path -> requests
	imgHits  map[string]int // image path -> requests
	search   map[string][]tmdbResult
	objects  map[string]any // API path -> JSON body
	status   int            // forced status for API calls
	authSeen string         // "bearer" or "api_key"
}

func newFake(t *testing.T, key string) *fakeTMDB {
	f := &fakeTMDB{t: t, key: key, hits: map[string]int{}, imgHits: map[string]int{},
		search: map[string][]tmdbResult{}, objects: map[string]any{}}
	f.api = httptest.NewServer(http.HandlerFunc(f.serveAPI))
	f.img = httptest.NewServer(http.HandlerFunc(f.serveImg))
	t.Cleanup(func() { f.api.Close(); f.img.Close() })
	seed(f)
	return f
}

func (f *fakeTMDB) serveAPI(w http.ResponseWriter, r *http.Request) {
	f.apiCalls.Add(1)
	q := r.URL.Query()
	f.mu.Lock()
	f.hits[r.URL.Path]++
	status := f.status
	auth := r.Header.Get("Authorization")
	ok := false
	if strings.HasPrefix(f.key, "eyJ") {
		ok = auth == "Bearer "+f.key && q.Get("api_key") == ""
		f.authSeen = "bearer"
	} else {
		ok = q.Get("api_key") == f.key && auth == ""
		f.authSeen = "api_key"
	}
	f.mu.Unlock()
	if !ok {
		http.Error(w, `{"status_code":7}`, http.StatusUnauthorized)
		return
	}
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if kind, isSearch := strings.CutPrefix(r.URL.Path, "/search/"); isSearch {
		f.mu.Lock()
		all := f.search[kind+"|"+q.Get("query")]
		f.mu.Unlock()
		year := q.Get("year")
		if kind == "tv" {
			year = q.Get("first_air_date_year")
		}
		res := []tmdbResult{}
		for _, x := range all {
			if year == "" || strings.HasPrefix(x.ReleaseDate+x.FirstAirDate, year) {
				res = append(res, x)
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"page": 1, "results": res})
		return
	}
	f.mu.Lock()
	obj, found := f.objects[r.URL.Path]
	f.mu.Unlock()
	if !found {
		http.Error(w, `{"status_code":34}`, http.StatusNotFound)
		return
	}
	json.NewEncoder(w).Encode(obj)
}

func (f *fakeTMDB) serveImg(w http.ResponseWriter, r *http.Request) {
	f.imgCalls.Add(1)
	if r.Header.Get("Authorization") != "" || r.URL.Query().Get("api_key") != "" {
		f.t.Errorf("credentials sent to image host: %s", r.URL)
	}
	f.mu.Lock()
	f.imgHits[r.URL.Path]++
	f.mu.Unlock()
	w.Write([]byte("\x89PNG fake " + r.URL.Path))
}

func (f *fakeTMDB) hit(p string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[p]
}

func (f *fakeTMDB) calls() int64 { return f.apiCalls.Load() + f.imgCalls.Load() }

func img(path, lang string, vote float64) map[string]any {
	var l any = lang
	if lang == "" {
		l = nil
	}
	return map[string]any{"file_path": path, "iso_639_1": l, "vote_average": vote, "width": 1000}
}

func detail(kind string, id int, title, orig, date string) map[string]any {
	cast := []map[string]any{}
	for i := range 25 {
		cast = append(cast, map[string]any{"name": fmt.Sprintf("Actor %d", i),
			"character": fmt.Sprintf("Role %d", i), "profile_path": fmt.Sprintf("/cast%d_%d.jpg", id, i)})
	}
	d := map[string]any{
		"id": id, "overview": "简介 " + title, "tagline": "标语", "vote_average": 7.9,
		"genres":        []map[string]any{{"id": 1, "name": "剧情"}, {"id": 2, "name": "动作"}},
		"poster_path":   fmt.Sprintf("/poster%d.jpg", id),
		"backdrop_path": fmt.Sprintf("/backdrop%d.jpg", id),
		"credits":       map[string]any{"cast": cast},
		"images": map[string]any{
			"posters":   []any{img("/p_en.jpg", "en", 9), img("/p_zh.jpg", "zh", 1), img("/p_null.jpg", "", 5)},
			"backdrops": []any{img("/b_en.jpg", "en", 9), img("/b_null.jpg", "", 2)},
			"logos":     []any{img("/logo_en.png", "en", 9), img("/logo_zh.svg", "zh", 9), img("/logo_zh.png", "zh", 3), img("/logo_null.png", "", 1)},
		},
	}
	if kind == "tv" {
		d["name"], d["original_name"], d["first_air_date"], d["episode_run_time"] = title, orig, date, []int{50}
	} else {
		d["title"], d["original_title"], d["release_date"], d["runtime"] = title, orig, date, 155
	}
	return d
}

func movie(id int, title, orig, date string, pop float64) tmdbResult {
	return tmdbResult{ID: id, Title: title, OriginalTitle: orig, ReleaseDate: date, Popularity: pop,
		PosterPath: fmt.Sprintf("/thumb%d.jpg", id), Overview: "o"}
}

func show(id int, name, orig, date string, pop float64) tmdbResult {
	return tmdbResult{ID: id, Name: name, OriginalName: orig, FirstAirDate: date, Popularity: pop}
}

func seed(f *fakeTMDB) {
	f.search["movie|F1 The Movie"] = []tmdbResult{
		movie(102, "F1 电影幕后", "F1: The Movie - Behind the Scenes", "2025-08-01", 2),
	}
	f.search["movie|F1狂飙飞车"] = []tmdbResult{
		movie(100, "F1：狂飙飞车", "F1", "2025-06-25", 300),
		movie(103, "F1狂飙飞车 特辑", "F1 Featurette", "2025-07-01", 1),
	}
	f.objects["/movie/100"] = detail("movie", 100, "F1：狂飙飞车", "F1", "2025-06-25")

	f.search["movie|La La Land"] = []tmdbResult{
		movie(9001, "Lala Land", "Lala Land", "2016-03-01", 0.4),
		movie(313369, "爱乐之城", "La La Land", "2016-11-29", 60),
		movie(9002, "La La Land: The Making Of", "La La Land: The Making Of", "2016-12-01", 3),
	}
	f.search["tv|La La Land"] = []tmdbResult{show(4000, "La La Land", "La La Land", "2010-01-01", 1)}
	f.objects["/movie/313369"] = detail("movie", 313369, "爱乐之城", "La La Land", "2016-11-29")

	f.search["movie|Dune"] = []tmdbResult{
		movie(841, "沙丘", "Dune", "1984-12-14", 30),
		movie(438631, "沙丘", "Dune", "2021-09-15", 60),
	}

	f.search["tv|The Last of Us"] = []tmdbResult{
		show(100088, "最后生还者", "The Last of Us", "2023-01-15", 400),
		show(555, "最后生还者：幕后", "The Last of Us: Inside the Episode", "2023-01-20", 3),
	}
	f.objects["/tv/100088"] = detail("tv", 100088, "最后生还者", "The Last of Us", "2023-01-15")
	for _, e := range []int{3, 4} {
		f.objects[fmt.Sprintf("/tv/100088/season/1/episode/%d", e)] = map[string]any{
			"name": fmt.Sprintf("第%d集", e), "overview": "集简介", "still_path": fmt.Sprintf("/still%d.jpg", e), "runtime": 60 + e}
	}

	// The romaji title shares nothing with TMDB's titles; only TMDB ranking
	// it first for both the romaji and the Chinese query confirms it.
	f.search["tv|Sono Bisque Doll wa Koi wo Suru"] = []tmdbResult{
		show(123249, "恋爱中的换装娃娃", "その着せ替え人形は恋をする", "2022-01-09", 80),
	}
	f.search["tv|更衣人偶"] = []tmdbResult{
		show(123249, "恋爱中的换装娃娃", "その着せ替え人形は恋をする", "2022-01-09", 80),
		show(777, "更衣人偶的秘密番外篇", "Dress-Up Extra", "2023-01-01", 1),
	}
	f.objects["/tv/123249"] = detail("tv", 123249, "恋爱中的换装娃娃", "その着せ替え人形は恋をする", "2022-01-09")
	f.objects["/tv/123249/season/2/episode/1"] = map[string]any{"name": "S2E1", "still_path": "/s2e1.jpg"}
}

func newTestScraper(f *fakeTMDB, dir, key string) *Scraper {
	return New(NewStore(dir), func() Config {
		return Config{TMDBKey: key, TMDBBase: f.api.URL, ImageBase: f.img.URL, Providers: []string{"tmdb"}}
	})
}

const f1Name = "【01 F1狂飙飞车】F1.The.Movie.2025.2160p.iTunes.WEB-DL.DDP.5.1.Atmos.DV.H.265-DreamHD.mkv"

func TestAutoPicksAmongDecoysAndCaches(t *testing.T) {
	f := newFake(t, keyV3)
	dir := t.TempDir()
	sc := newTestScraper(f, dir, keyV3)
	ctx := context.Background()

	m, err := sc.Auto(ctx, "nas/f1.mkv", f1Name)
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != 100 || m.Kind != "movie" || m.Title != "F1：狂飙飞车" || m.OriginalTitle != "F1" || m.Year != 2025 {
		t.Fatalf("wrong match: %+v", m)
	}
	if m.Source != "tmdb" || m.RuntimeMin != 155 || m.Rating != 7.9 || len(m.Genres) != 2 || m.Overview == "" || m.FetchedAt == 0 || m.Locked {
		t.Errorf("details: %+v", m)
	}
	if m.Poster != imageName("/p_zh.jpg", "w500") {
		t.Errorf("poster should prefer zh: %q", m.Poster)
	}
	if m.Backdrop != imageName("/b_null.jpg", "w1280") {
		t.Errorf("backdrop should prefer textless: %q", m.Backdrop)
	}
	if m.Logo != imageName("/logo_zh.png", "w500") {
		t.Errorf("logo should prefer zh raster: %q", m.Logo)
	}
	if len(m.Cast) != maxCast || m.Cast[0].Name != "Actor 0" || m.Cast[0].Role != "Role 0" {
		t.Fatalf("cast: %+v", m.Cast)
	}
	if m.Cast[castPhotos-1].Profile == "" || m.Cast[castPhotos].Profile != "" {
		t.Errorf("profiles should be fetched for the first %d only", castPhotos)
	}
	for _, n := range []string{m.Poster, m.Backdrop, m.Logo, m.Cast[0].Profile} {
		if b, err := os.ReadFile(sc.store.ImagePath(n)); err != nil || !strings.HasPrefix(string(b), "\x89PNG") {
			t.Errorf("image %s not cached: %v", n, err)
		}
	}
	if f.imgHits["/w500/p_zh.jpg"] != 1 || f.imgHits["/w1280/b_null.jpg"] != 1 || f.imgHits["/w300/cast100_0.jpg"] != 1 {
		t.Errorf("image requests: %v", f.imgHits)
	}

	// Cached: no network at all the second time.
	before := f.calls()
	m2, err := sc.Auto(ctx, "nas/f1.mkv", f1Name)
	if err != nil || m2.ID != 100 {
		t.Fatalf("cached Auto: %v %+v", err, m2)
	}
	if f.calls() != before {
		t.Errorf("cached Auto made %d requests", f.calls()-before)
	}

	// Persisted across a reload.
	m3, ok := NewStore(dir).Get("nas/f1.mkv")
	if !ok || m3.ID != 100 || m3.Poster != m.Poster || len(m3.Cast) != maxCast || m3.Cast[0].Profile != m.Cast[0].Profile {
		t.Errorf("reloaded: %v %+v", ok, m3)
	}
}

func TestAutoPrefersPopularOverSameNameObscure(t *testing.T) {
	f := newFake(t, keyV3)
	sc := newTestScraper(f, t.TempDir(), keyV3)
	m, err := sc.Auto(context.Background(), "k", "【爱乐之城】La.La.Land.2016.V2.Bluray.2160p.TrueHD7.1.HDR.x265.10bit-DreamHD.mkv")
	if err != nil || m.ID != 313369 {
		t.Fatalf("got %v %+v", err, m)
	}
}

func TestAutoAmbiguousAndFailureBackoff(t *testing.T) {
	f := newFake(t, keyV3)
	dir := t.TempDir()
	sc := newTestScraper(f, dir, keyV3)
	ctx := context.Background()

	if _, err := sc.Auto(ctx, "dune", "Dune.mkv"); !errors.Is(err, ErrNoMatch) {
		t.Fatalf("want ErrNoMatch, got %v", err)
	}
	before := f.calls()
	if _, err := sc.Auto(ctx, "dune", "Dune.mkv"); !errors.Is(err, ErrNoMatch) || f.calls() != before {
		t.Errorf("failure not remembered: %v, %d requests", err, f.calls()-before)
	}

	// Persisted: a fresh store and scraper still back off.
	sc2 := newTestScraper(f, dir, keyV3)
	if _, err := sc2.Auto(ctx, "dune", "Dune.mkv"); !errors.Is(err, ErrNoMatch) || f.calls() != before {
		t.Errorf("failure not persisted: %v, %d requests", err, f.calls()-before)
	}

	// After 24h it tries again.
	sc2.now = func() time.Time { return time.Now().Add(failTTL + time.Hour) }
	if _, err := sc2.Auto(ctx, "dune", "Dune.mkv"); !errors.Is(err, ErrNoMatch) || f.calls() == before {
		t.Errorf("should retry after 24h: %v", err)
	}

	// With the year it is unambiguous; a manual Search still lists both.
	cs, err := sc.Search(ctx, "Dune", 0, "movie", "")
	if err != nil || len(cs) != 2 || cs[0].ID != 438631 || cs[0].Score < cs[1].Score {
		t.Errorf("search: %v %+v", err, cs)
	}
}

func TestAutoSeriesSharesShowFetch(t *testing.T) {
	f := newFake(t, keyV4)
	sc := newTestScraper(f, t.TempDir(), keyV4)
	ctx := context.Background()

	var wg sync.WaitGroup
	res := make([]Meta, 2)
	errs := make([]error, 2)
	for i, e := range []int{3, 4} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res[i], errs[i] = sc.Auto(ctx, fmt.Sprintf("tlou%d", e), fmt.Sprintf("The.Last.of.Us.S01E0%d.1080p.WEB.mkv", e))
		}()
	}
	wg.Wait()
	for i, e := range []int{3, 4} {
		m := res[i]
		if errs[i] != nil || m.ID != 100088 || m.Kind != "tv" || m.Season != 1 || m.Episode != e {
			t.Fatalf("episode %d: %v %+v", e, errs[i], m)
		}
		if m.EpisodeTitle != fmt.Sprintf("第%d集", e) || m.EpisodeOverview != "集简介" || m.RuntimeMin != 60+e ||
			m.Still != imageName(fmt.Sprintf("/still%d.jpg", e), "w780") {
			t.Errorf("episode fields: %+v", m)
		}
		if m.Title != "最后生还者" || m.Poster == "" || len(m.Cast) != maxCast {
			t.Errorf("show fields: %+v", m)
		}
	}
	if n := f.hit("/tv/100088"); n != 1 {
		t.Errorf("show fetched %d times, want 1", n)
	}
	if f.hit("/tv/100088/season/1/episode/3") != 1 || f.hit("/tv/100088/season/1/episode/4") != 1 {
		t.Errorf("episode calls: %v", f.hits)
	}
}

func TestAutoConfirmedByBothTitles(t *testing.T) {
	f := newFake(t, keyV3)
	sc := newTestScraper(f, t.TempDir(), keyV3)
	m, err := sc.Auto(context.Background(), "bisque",
		"【03 更衣人偶S02E01】[Nekomoe kissaten&LoliHouse] Sono Bisque Doll wa Koi wo Suru - 13 [WebRip 1080p HEVC-10bit AAC ASSx2].mkv")
	if err != nil || m.ID != 123249 || m.Season != 2 || m.Episode != 1 || m.EpisodeTitle != "S2E1" {
		t.Fatalf("got %v %+v", err, m)
	}
}

func TestAutoMissingEpisodeKeepsShow(t *testing.T) {
	f := newFake(t, keyV3)
	sc := newTestScraper(f, t.TempDir(), keyV3)
	m, err := sc.Auto(context.Background(), "k", "The.Last.of.Us.S01E09.mkv")
	if err != nil || m.ID != 100088 || m.Episode != 9 || m.EpisodeTitle != "" || m.Title == "" {
		t.Fatalf("got %v %+v", err, m)
	}
}

func TestApplyLocked(t *testing.T) {
	f := newFake(t, keyV3)
	dir := t.TempDir()
	sc := newTestScraper(f, dir, keyV3)
	ctx := context.Background()

	m, err := sc.Apply(ctx, "k", "tmdb", "movie", 313369, 0, 0)
	if err != nil || !m.Locked || m.ID != 313369 {
		t.Fatalf("apply: %v %+v", err, m)
	}
	before := f.calls()
	got, err := newTestScraper(f, dir, keyV3).Auto(ctx, "k", f1Name)
	if err != nil || got.ID != 313369 || !got.Locked || f.calls() != before {
		t.Errorf("locked choice not respected: %v %+v (%d requests)", err, got, f.calls()-before)
	}

	// Apply replaces an automatic match and clears a remembered failure.
	if _, err := sc.Auto(ctx, "dune", "Dune.mkv"); !errors.Is(err, ErrNoMatch) {
		t.Fatal(err)
	}
	if m, err := sc.Apply(ctx, "dune", "", "movie", 100, 0, 0); err != nil || !m.Locked {
		t.Fatal(err)
	}
	if m, err := sc.Auto(ctx, "dune", "Dune.mkv"); err != nil || m.ID != 100 {
		t.Errorf("after apply: %v %+v", err, m)
	}
	if _, err := sc.Apply(ctx, "x", "tmdb", "movie", 999, 0, 0); err == nil {
		t.Error("apply of an unknown id should fail")
	}
}

func TestAuthModes(t *testing.T) {
	for _, tc := range []struct{ key, mode string }{{keyV3, "api_key"}, {keyV4, "bearer"}} {
		f := newFake(t, tc.key)
		sc := newTestScraper(f, t.TempDir(), tc.key)
		cs, err := sc.Search(context.Background(), "La La Land", 2016, "", "tmdb")
		if err != nil {
			t.Fatalf("%s: %v", tc.mode, err)
		}
		if f.authSeen != tc.mode {
			t.Errorf("auth mode %q, want %q", f.authSeen, tc.mode)
		}
		if f.hit("/search/movie") != 1 || f.hit("/search/tv") != 1 {
			t.Errorf("kind \"\" should search tv too")
		}
		if len(cs) == 0 || cs[0].ID != 313369 || cs[0].PosterURL != f.img.URL+"/w185/thumb313369.jpg" {
			t.Errorf("search: %+v", cs)
		}
		for i := 1; i < len(cs); i++ {
			if cs[i].Score > cs[i-1].Score {
				t.Errorf("not sorted: %+v", cs)
			}
		}
		// Images carry no credentials (serveImg checks).
		if _, err := sc.Fetch(context.Background(), "tmdb", "movie", 313369, 0, 0); err != nil {
			t.Fatal(err)
		}
	}

	f := newFake(t, keyV3)
	sc := newTestScraper(f, t.TempDir(), "ffffffffffffffffffffffffffffffff")
	if _, err := sc.Search(context.Background(), "Dune", 0, "movie", ""); !errors.Is(err, errBadKey) {
		t.Errorf("wrong key: %v", err)
	}
}

func TestErrorsHideKeyAndBackOff(t *testing.T) {
	f := newFake(t, keyV3)
	f.status = http.StatusInternalServerError
	sc := newTestScraper(f, t.TempDir(), keyV3)
	ctx := context.Background()
	_, err := sc.Auto(ctx, "k", "Gravity.2013.BluRay.1080p.x265.2Audio-MiniHD.mkv")
	if err == nil || !strings.Contains(err.Error(), "500") || strings.Contains(err.Error(), keyV3) {
		t.Fatalf("got %v", err)
	}
	before := f.calls()
	if _, err2 := sc.Auto(ctx, "k", "Gravity.2013.mkv"); err2 == nil || f.calls() != before {
		t.Errorf("transient failure should back off: %v", err2)
	}
	if _, ok := sc.store.Get("k"); ok || sc.store.failedSince("k") != 0 {
		t.Error("server errors must not be stored as no-match")
	}

	f.api.Close()
	sc = newTestScraper(f, t.TempDir(), keyV3)
	_, err = sc.Auto(ctx, "k", "Gravity.2013.mkv")
	if err == nil || strings.Contains(err.Error(), keyV3) {
		t.Errorf("network error leaks key or is nil: %v", err)
	}
}

func TestNoKey(t *testing.T) {
	f := newFake(t, keyV3)
	sc := newTestScraper(f, t.TempDir(), "  ")
	ctx := context.Background()
	if _, err := sc.Auto(ctx, "k", f1Name); !errors.Is(err, ErrNoKey) {
		t.Errorf("Auto: %v", err)
	}
	if _, err := sc.Search(ctx, "x", 0, "", ""); !errors.Is(err, ErrNoKey) {
		t.Errorf("Search: %v", err)
	}
	if _, err := sc.Fetch(ctx, "tmdb", "movie", 1, 0, 0); !errors.Is(err, ErrNoKey) {
		t.Errorf("Fetch: %v", err)
	}
	called := make(chan string, 1)
	sc.OnUpdate = func(k string, m Meta) { called <- k }
	sc.Enqueue("k", f1Name)
	select {
	case <-called:
		t.Error("Enqueue without key ran")
	case <-time.After(100 * time.Millisecond):
	}
	if f.calls() != 0 {
		t.Errorf("%d requests without a key", f.calls())
	}
	if ErrNoKey.Error() != "请先在设置里填写 TMDB API Key" || ErrNoMatch.Error() != "没有找到可靠的匹配" {
		t.Error("error texts")
	}
}

func TestEnqueue(t *testing.T) {
	f := newFake(t, keyV3)
	sc := newTestScraper(f, t.TempDir(), keyV3)
	got := make(chan string, 4)
	sc.OnUpdate = func(k string, m Meta) {
		if m.ID != 100 {
			t.Errorf("OnUpdate %s: %+v", k, m)
		}
		got <- k
	}
	sc.Enqueue("f1", f1Name)
	sc.Enqueue("f1", f1Name)
	select {
	case k := <-got:
		if k != "f1" {
			t.Errorf("key %q", k)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("OnUpdate not called")
	}
	sc.Enqueue("f1", f1Name) // cached now: ignored
	select {
	case <-got:
		t.Error("OnUpdate called twice")
	case <-time.After(300 * time.Millisecond):
	}
	if n := f.hit("/movie/100"); n != 1 {
		t.Errorf("details fetched %d times", n)
	}
}

func TestStore(t *testing.T) {
	dir := t.TempDir()
	s := NewStore(dir)
	if _, ok := s.Get("a"); ok {
		t.Fatal("empty store has a")
	}
	m := Meta{Source: "tmdb", ID: 7, Kind: "movie", Title: "T", Cast: []Person{{Name: "N"}}, Locked: true}
	if err := s.Put("a", m); err != nil {
		t.Fatal(err)
	}
	if err := s.writeImage("abc_w500.jpg", []byte("x")); err != nil {
		t.Fatal(err)
	}
	if err := s.markFailed("b", 1); err != nil {
		t.Fatal(err)
	}

	s2 := NewStore(dir)
	if got, ok := s2.Get("a"); !ok || got.ID != 7 || !got.Locked || got.Cast[0].Name != "N" {
		t.Errorf("reload: %v %+v", ok, got)
	}
	if s2.failedSince("b") != 1 {
		t.Error("failure not persisted")
	}
	if b, n := s2.Size(); b == 0 || n != 3 {
		t.Errorf("size %d bytes %d files", b, n)
	}

	for _, bad := range []string{"", ".", "..", "a/b", `a\b`, "c:x", "../x", ".tmp-1"} {
		if p := s2.ImagePath(bad); p != "" {
			t.Errorf("ImagePath(%q) = %q", bad, p)
		}
	}
	if p := s2.ImagePath("abc_w500.jpg"); !strings.HasSuffix(p, "abc_w500.jpg") || !strings.HasPrefix(p, dir) {
		t.Errorf("ImagePath = %q", p)
	}

	if err := s2.Forget("a"); err != nil {
		t.Fatal(err)
	}
	if _, ok := NewStore(dir).Get("a"); ok {
		t.Error("forgotten key still there")
	}
	if err := s2.Clear(); err != nil {
		t.Fatal(err)
	}
	if b, n := s2.Size(); b != 0 || n != 0 {
		t.Errorf("after Clear: %d bytes %d files", b, n)
	}
	if s2.failedSince("b") != 0 {
		t.Error("Clear kept failures")
	}
	if err := s2.Put("c", m); err != nil {
		t.Fatal(err)
	}
	if _, ok := NewStore(dir).Get("c"); !ok {
		t.Error("Put after Clear lost")
	}
}

func TestPickImage(t *testing.T) {
	list := []tmdbImage{{FilePath: "/a.svg", Lang: "zh", Vote: 9}, {FilePath: "/b.png", Lang: "en", Vote: 1}}
	if p := pickImage(list, true, []string{"zh"}, []string{"en"}); p != "/b.png" {
		t.Errorf("raster preference: %s", p)
	}
	if p := pickImage(list[:1], true, []string{"zh"}); p != "/a.svg" {
		t.Errorf("svg fallback: %s", p)
	}
	if n := imageName("/x/y.PNG", "w500"); !strings.HasSuffix(n, "_w500.png") || n != imageName("/x/y.PNG", "w500") || !validImageName(n) {
		t.Errorf("imageName: %s", n)
	}
}

// A romaji name finds a show TMDB lists under its Chinese and Japanese
// names: its alternative titles make the match (before, the similarity was
// 0 and Bangumi took the file).
func TestTMDBAlternativeTitlesMatchRomaji(t *testing.T) {
	f := newFake(t, keyV3)
	f.search["tv|Adachi to Shimamura"] = []tmdbResult{{ID: 104955, Name: "安达与岛村", OriginalName: "安達としまむら", FirstAirDate: "2020-10-09", Popularity: 20}}
	f.objects["/tv/104955/alternative_titles"] = map[string]any{"id": 104955, "results": []map[string]any{
		{"iso_3166_1": "JP", "title": "Adachi to Shimamura", "type": "Romaji"},
		{"iso_3166_1": "US", "title": "Adachi and Shimamura", "type": ""},
	}}
	f.objects["/tv/104955"] = detail("tv", 104955, "安达与岛村", "安達としまむら", "2020-10-09")
	f.objects["/tv/104955/season/1/episode/1"] = map[string]any{"name": "E1"}
	sc := newTestScraper(f, t.TempDir(), keyV3)
	m, err := sc.Auto(context.Background(), "nas|/Anime/[Group] Adachi to Shimamura - 01 [1080p].mkv", "[Group] Adachi to Shimamura - 01 [1080p].mkv")
	if err != nil || m.Source != "tmdb" || m.ID != 104955 {
		t.Fatalf("got %+v, %v", m, err)
	}
	if f.hit("/tv/104955/alternative_titles") != 1 {
		t.Errorf("alternative titles asked %d times", f.hit("/tv/104955/alternative_titles"))
	}
	// A Latin title needs no lookup.
	if _, err := sc.Auto(context.Background(), "nas|/Movies/Inception (2010)/Inception.mkv", "Inception.mkv"); err != nil && !errors.Is(err, ErrNoMatch) {
		t.Fatal(err)
	}
	for p, n := range f.hits {
		if strings.HasSuffix(p, "/alternative_titles") && p != "/tv/104955/alternative_titles" && n > 0 {
			t.Errorf("looked up %s for a Latin-titled result", p)
		}
	}
}

func TestFullBackdrop(t *testing.T) {
	f := newFake(t, keyV3)
	sc := newTestScraper(f, t.TempDir(), keyV3)
	ctx := context.Background()
	if _, err := sc.Auto(ctx, "nas/f1.mkv", f1Name); err != nil {
		t.Fatal(err)
	}
	want := imageName("/b_null.jpg", "original")
	for range 2 {
		if n := sc.FullBackdrop(ctx, "nas/f1.mkv"); n != want || !sc.store.hasImage(n) {
			t.Fatalf("full backdrop %q, want %q", n, want)
		}
	}
	if f.imgHits["/original/b_null.jpg"] != 1 {
		t.Errorf("fetched %d times", f.imgHits["/original/b_null.jpg"])
	}
	if n := sc.FullBackdrop(ctx, "nas/unknown.mkv"); n != "" {
		t.Errorf("no match, yet %q", n)
	}
}
