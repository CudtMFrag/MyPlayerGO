package scrape

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// fakeOpen serves recorded-shape replies of Bangumi (/bgm), TVmaze (/tvm),
// iTunes (/it) and an image host (/img).
type fakeOpen struct {
	t    *testing.T
	srv  *httptest.Server
	mu   sync.Mutex
	hits map[string]int // "<prefix> <path>" -> requests, plus "img"
	seq  []string       // API prefixes in request order
	fail map[string]int // prefix -> forced status
}

func newFakeOpen(t *testing.T) *fakeOpen {
	f := &fakeOpen{t: t, hits: map[string]int{}, fail: map[string]int{}}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeOpen) img(name string) string { return f.srv.URL + "/img/" + name }

func (f *fakeOpen) count(k string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[k]
}

func (f *fakeOpen) serve(w http.ResponseWriter, r *http.Request) {
	prefix, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	rest = "/" + rest
	f.mu.Lock()
	f.hits[prefix+" "+rest]++
	if prefix != "img" {
		f.seq = append(f.seq, prefix)
	}
	status := f.fail[prefix]
	f.mu.Unlock()
	if prefix == "img" {
		w.Write([]byte("\xff\xd8 fake " + rest))
		return
	}
	if r.Header.Get("User-Agent") != userAgent {
		f.t.Errorf("%s %s: User-Agent %q", prefix, rest, r.Header.Get("User-Agent"))
	}
	if status != 0 {
		w.WriteHeader(status)
		return
	}
	q := r.URL.Query()
	var body any
	switch prefix {
	case "bgm":
		body = f.bangumi(r, rest)
	case "tvm":
		body = f.tvmaze(rest, q.Get("q"), q.Get("season"), q.Get("number"))
	case "it":
		body = f.itunes(rest, q)
	}
	if body == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(body)
}

func bgmSubj(f *fakeOpen, id int, name, cn, date, platform string, votes int, aliases ...string) map[string]any {
	al := []map[string]string{}
	for _, a := range aliases {
		al = append(al, map[string]string{"v": a})
	}
	return map[string]any{
		"id": id, "type": 2, "name": name, "name_cn": cn, "date": date, "platform": platform,
		"summary": "自从人类的和平\r\n被打破的那天起", "rating": map[string]any{"score": 8.2, "total": votes},
		"meta_tags": []string{"TV", "日本", "奇幻", "漫画改", "战斗", "2013"},
		"images":    map[string]string{"large": f.img("l.jpg"), "medium": f.img("m.jpg"), "small": f.img("s.jpg")},
		"infobox": []map[string]any{
			{"key": "中文名", "value": cn}, {"key": "别名", "value": al}, {"key": "话数", "value": "25"},
		},
	}
}

func (f *fakeOpen) bangumi(r *http.Request, p string) any {
	switch p {
	case "/v0/search/subjects":
		var req struct {
			Keyword string `json:"keyword"`
			Filter  struct {
				Type []int `json:"type"`
			} `json:"filter"`
		}
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&req) != nil || !slices.Equal(req.Filter.Type, []int{2, 6}) {
			f.t.Errorf("bangumi search request: %s %+v", r.Method, req)
		}
		data := []any{}
		switch req.Keyword {
		case "Shingeki no Kyojin", "Shingeki no Kyojin Season 2":
			data = []any{
				bgmSubj(f, 118335, "進撃の巨人 Season 2", "进击的巨人 第二季", "2017-04-01", "TV", 22791, "Shingeki no Kyojin Season 2", "Attack on Titan Season 2"),
				bgmSubj(f, 55770, "進撃の巨人", "进击的巨人", "2013-04-06", "TV", 32427, "Attack on Titan", "Shingeki no Kyojin"),
				bgmSubj(f, 141781, "進撃！巨人中学校", "进击！巨人中学校", "2015-10-03", "TV", 1581, "Shingeki! Kyojin Chuugakkou"),
			}
		case "你的名字":
			data = []any{bgmSubj(f, 160209, "君の名は。", "你的名字。", "2016-08-26", "剧场版", 30000)}
		case "Chainsaw Man The Movie Reze Arc", "电锯人蕾赛篇", "Chainsaw Man Reze Arc":
			// Recorded from api.bgm.tv (2026-12): the TV recap ranks above the film for some queries.
			recap := bgmSubj(f, 580872, "チェンソーマン 総集篇", "链锯人 总集篇", "2025-01-01", "TV", 1233, "链锯人 总集篇", "Chainsaw Man Recap", "Chainsaw Man: The Compilation", "电锯人 总集篇")
			film := bgmSubj(f, 470660, "劇場版 チェンソーマン レゼ篇", "剧场版 链锯人 蕾塞篇", "2025-09-19", "剧场版", 14506, "剧场版 链锯人 蕾塞篇", "Chainsaw Man: Reze-hen", "Chainsaw Man – The Movie: Reze Arc", "劇場版 鏈鋸人 蕾潔篇", "剧场版 链锯人 雷赛篇", "剧场版 电锯人 蕾塞篇", "剧场版 电锯人 雷赛篇")
			tv := bgmSubj(f, 321885, "チェンソーマン", "链锯人", "2022-10-11", "TV", 19625, "链锯人", "Chainsaw Man", "电锯人")
			stage := bgmSubj(f, 643083, "「チェンソーマン」ザ・ステージ レゼ篇", "电锯人 舞台剧 蕾塞篇", "2026-03-01", "TV", 3, "电锯人 舞台剧 蕾塞篇")
			if req.Keyword == "电锯人蕾赛篇" {
				data = []any{film, stage, tv, recap}
			} else {
				data = []any{tv, recap, film, stage}
			}
		}
		return map[string]any{"data": data, "total": len(data)}
	case "/v0/subjects/470660":
		return bgmSubj(f, 470660, "劇場版 チェンソーマン レゼ篇", "剧场版 链锯人 蕾塞篇", "2025-09-19", "剧场版", 14506)
	case "/v0/subjects/160209":
		return bgmSubj(f, 160209, "君の名は。", "你的名字。", "2016-08-26", "剧场版", 30000)
	case "/v0/subjects/470660/characters", "/v0/subjects/160209/characters":
		return []any{}
	case "/v0/subjects/55770", "/v0/subjects/118335":
		if p == "/v0/subjects/55770" {
			return bgmSubj(f, 55770, "進撃の巨人", "进击的巨人", "2013-04-06", "TV", 32427)
		}
		return bgmSubj(f, 118335, "進撃の巨人 Season 2", "进击的巨人 第二季", "2017-04-01", "TV", 22791)
	case "/v0/subjects/55770/characters", "/v0/subjects/118335/characters":
		return []any{map[string]any{
			"name": "エレン・イェーガー", "relation": "主角",
			"images": map[string]string{"medium": f.img("eren.jpg")},
			"actors": []any{map[string]any{"name": "梶裕貴", "images": map[string]string{"medium": f.img("kaji.jpg")}}},
		}}
	case "/v0/episodes":
		sid := r.URL.Query().Get("subject_id")
		if r.URL.Query().Get("type") != "0" || (sid != "55770" && sid != "118335") {
			return nil
		}
		prefix := map[string]string{"55770": "S1", "118335": "S2"}[sid]
		return map[string]any{"total": 2, "data": []any{
			map[string]any{"ep": 1, "sort": 1, "name": "二千年後の君へ", "name_cn": prefix + " 致两千年后的你",
				"desc": "脚本：小林靖子 / 絵コンテ：荒木哲郎\r\n\r\n四方を壁に囲まれた街。", "duration_seconds": 1446},
			map[string]any{"ep": 5, "sort": 30, "name": "初陣", "name_cn": "", "desc": "", "duration_seconds": 1469},
		}}
	}
	return nil
}

func (f *fakeOpen) tvmaze(p, q, season, number string) any {
	switch p {
	case "/search/shows":
		if q != "Breaking Bad" {
			return []any{}
		}
		return []any{
			map[string]any{"score": 1.17, "show": map[string]any{"id": 169, "name": "Breaking Bad", "premiered": "2008-01-20", "weight": 100,
				"summary": "<p><b>Breaking Bad</b> follows Walter White.</p>", "image": map[string]string{"medium": f.img("bb_m.jpg")}}},
			map[string]any{"score": 0.88, "show": map[string]any{"id": 27845, "name": "Breaking Bad: Original Minisodes", "premiered": "2009-02-17", "weight": 92}},
			map[string]any{"score": 0.51, "show": map[string]any{"id": 1003, "name": "Talking Bad", "premiered": "2013-08-11", "weight": 82}},
		}
	case "/shows/169":
		res := func(u string, w int) map[string]any {
			return map[string]any{"original": map[string]any{"url": u, "width": w}}
		}
		return map[string]any{"id": 169, "name": "Breaking Bad", "premiered": "2008-01-20", "genres": []string{"Drama", "Crime", "Oddity"},
			"runtime": 60, "averageRuntime": 47, "rating": map[string]any{"average": 9.2}, "weight": 100,
			"summary": "<p><b>Breaking Bad</b> follows &amp; teaches.</p>",
			"image":   map[string]string{"medium": f.img("bb_m.jpg"), "original": f.img("bb_o.jpg")},
			"_embedded": map[string]any{
				"cast": []any{map[string]any{"person": map[string]any{"name": "Bryan Cranston", "image": map[string]string{"medium": f.img("bc.jpg")}},
					"character": map[string]any{"name": "Walter White"}}},
				"images": []any{
					map[string]any{"type": "poster", "main": true, "resolutions": res(f.img("poster.jpg"), 680)},
					map[string]any{"type": "background", "main": false, "resolutions": res(f.img("bg_wide.jpg"), 3840)},
					map[string]any{"type": "background", "main": true, "resolutions": res(f.img("bg_main.jpg"), 1920)},
				},
			}}
	case "/shows/169/episodebynumber":
		if season != "1" || number != "1" {
			return nil
		}
		return map[string]any{"name": "Pilot", "season": 1, "number": 1, "runtime": 58,
			"summary": "<p>A chemistry teacher is diagnosed.</p>", "image": map[string]string{"original": f.img("pilot.jpg")}}
	}
	return nil
}

func (f *fakeOpen) itunes(p string, q map[string][]string) any {
	get := func(k string) string {
		if v := q[k]; len(v) > 0 {
			return v[0]
		}
		return ""
	}
	art := f.img("art/100x100bb.jpg")
	switch p {
	case "/search":
		var res []any
		switch {
		case get("term") == "Inception" && get("entity") == "movie" && get("country") == "us":
			res = []any{
				map[string]any{"wrapperType": "track", "kind": "feature-movie", "trackId": 400763833, "trackName": "Inception",
					"artistName": "Christopher Nolan", "releaseDate": "2010-07-16T07:00:00Z", "artworkUrl100": art,
					"longDescription": "Dom Cobb is a thief.", "primaryGenreName": "Sci-Fi & Fantasy", "trackTimeMillis": 8880000},
				map[string]any{"wrapperType": "track", "kind": "feature-movie", "trackId": 1, "trackName": "Inception of Chaos",
					"releaseDate": "2019-01-01T07:00:00Z"},
			}
		case get("term") == "Breaking Bad" && get("entity") == "tvSeason":
			res = []any{
				map[string]any{"wrapperType": "collection", "collectionType": "TV Season", "artistId": 271382034, "collectionId": 533936970,
					"artistName": "Breaking Bad", "collectionName": "Breaking Bad, Season 5", "releaseDate": "2012-07-15T07:00:00Z", "artworkUrl100": art},
				map[string]any{"wrapperType": "collection", "collectionType": "TV Season", "artistId": 271382034, "collectionId": 271383858,
					"artistName": "Breaking Bad", "collectionName": "Breaking Bad, Season 1", "releaseDate": "2008-01-20T08:00:00Z",
					"artworkUrl100": art, "longDescription": "Season one."},
			}
		}
		return map[string]any{"resultCount": len(res), "results": append([]any{}, res...)}
	case "/lookup":
		var res []any
		switch get("id") + "|" + get("entity") {
		case "400763833|":
			res = []any{map[string]any{"wrapperType": "track", "kind": "feature-movie", "trackId": 400763833, "trackName": "Inception",
				"artistName": "Christopher Nolan", "releaseDate": "2010-07-16T07:00:00Z", "artworkUrl100": art,
				"longDescription": "Dom Cobb is a thief.", "primaryGenreName": "Sci-Fi & Fantasy", "trackTimeMillis": 8880000}}
		case "271382034|tvSeason":
			res = []any{
				map[string]any{"wrapperType": "artist", "artistType": "TV Show", "artistId": 271382034, "artistName": "Breaking Bad", "primaryGenreName": "Drama"},
				map[string]any{"wrapperType": "collection", "artistId": 271382034, "collectionId": 665386598, "artistName": "Breaking Bad",
					"collectionName": "Breaking Bad, Deluxe Edition: The Final Season", "releaseDate": "2013-08-11T07:00:00Z", "artworkUrl100": art},
				map[string]any{"wrapperType": "collection", "artistId": 271382034, "collectionId": 533936970, "artistName": "Breaking Bad",
					"collectionName": "Breaking Bad, Season 5", "releaseDate": "2012-07-15T07:00:00Z", "artworkUrl100": art, "longDescription": "Season five."},
				map[string]any{"wrapperType": "collection", "artistId": 271382034, "collectionId": 271383858, "artistName": "Breaking Bad",
					"collectionName": "Breaking Bad, Season 1", "releaseDate": "2008-01-20T08:00:00Z", "artworkUrl100": art, "longDescription": "Season one."},
			}
		case "271383858|tvEpisode":
			res = []any{
				map[string]any{"wrapperType": "collection", "collectionId": 271383858},
				map[string]any{"wrapperType": "track", "kind": "tv-episode", "trackNumber": 2, "trackName": "Cat's in the Bag..."},
				map[string]any{"wrapperType": "track", "kind": "tv-episode", "trackNumber": 1, "trackName": "Pilot",
					"longDescription": "Walter White learns he has cancer.", "trackTimeMillis": 3480000},
			}
		}
		return map[string]any{"resultCount": len(res), "results": append([]any{}, res...)}
	}
	return nil
}

// newOpenScraper uses only the fake keyless sources (no TMDB key, no pacing).
func newOpenScraper(f *fakeOpen, dir string, providers ...string) *Scraper {
	if providers == nil {
		providers = DefaultProviders
	}
	sc := New(NewStore(dir), func() Config {
		return Config{Providers: providers, TMDBBase: "http://127.0.0.1:1/never",
			BangumiBase: f.srv.URL + "/bgm", TVmazeBase: f.srv.URL + "/tvm", ITunesBase: f.srv.URL + "/it"}
	})
	for id := range providerGaps {
		sc.limits[id] = &limiter{}
	}
	return sc
}

func TestAutoBangumiWithoutKey(t *testing.T) {
	f := newFakeOpen(t)
	sc := newOpenScraper(f, t.TempDir())
	m, err := sc.Auto(context.Background(), "aot", "[Nekomoe kissaten] Shingeki no Kyojin - 01 [1080p].mkv")
	if err != nil {
		t.Fatal(err)
	}
	if m.Source != "bangumi" || m.ID != 55770 || m.Kind != "tv" || m.Title != "进击的巨人" || m.OriginalTitle != "進撃の巨人" || m.Year != 2013 {
		t.Fatalf("match: %+v", m)
	}
	if m.Rating != 8.2 || !slices.Equal(m.Genres, []string{"奇幻", "战斗"}) || m.Overview != "自从人类的和平\n被打破的那天起" {
		t.Errorf("details: %+v", m)
	}
	if m.Episode != 1 || m.EpisodeTitle != "S1 致两千年后的你" || m.EpisodeOverview != "四方を壁に囲まれた街。" || m.RuntimeMin != 24 {
		t.Errorf("episode: %+v", m)
	}
	if len(m.Cast) != 1 || m.Cast[0].Name != "梶裕貴" || m.Cast[0].Role != "エレン・イェーガー" || m.Cast[0].Profile != urlImageName(f.img("eren.jpg"), "bgmp") {
		t.Errorf("cast: %+v", m.Cast)
	}
	if m.Poster != urlImageName(f.img("m.jpg"), "bgm") {
		t.Errorf("poster %q", m.Poster)
	}
	if b, err := os.ReadFile(sc.store.ImagePath(m.Poster)); err != nil || !strings.Contains(string(b), "/m.jpg") {
		t.Errorf("poster not cached: %v", err)
	}
	if f.count("tvm /search/shows") != 0 || f.count("it /search") != 0 {
		t.Error("anime name should try Bangumi before TVmaze/iTunes")
	}
	if _, ok := sc.store.getDetail("bangumi", "tv", 55770, 0); !ok {
		t.Error("details not cached under the bangumi key")
	}
}

func TestAutoBangumiLaterSeason(t *testing.T) {
	f := newFakeOpen(t)
	sc := newOpenScraper(f, t.TempDir(), "bangumi")
	m, err := sc.Auto(context.Background(), "aot2", "[Group] Shingeki no Kyojin S2 - 01 [1080p].mkv")
	if err != nil || m.ID != 118335 || m.Season != 2 || m.Episode != 1 || m.EpisodeTitle != "S2 致两千年后的你" {
		t.Fatalf("got %v %+v", err, m)
	}
}

func TestAutoTVmazeWithoutKey(t *testing.T) {
	f := newFakeOpen(t)
	sc := newOpenScraper(f, t.TempDir())
	m, err := sc.Auto(context.Background(), "bb", "Breaking.Bad.S01E01.1080p.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if m.Source != "tvmaze" || m.ID != 169 || m.Kind != "tv" || m.Title != "Breaking Bad" || m.Year != 2008 || m.Rating != 9.2 {
		t.Fatalf("match: %+v", m)
	}
	if m.Overview != "Breaking Bad follows & teaches." || !slices.Equal(m.Genres, []string{"剧情", "犯罪", "Oddity"}) {
		t.Errorf("details: %+v", m)
	}
	if m.Poster != urlImageName(f.img("bb_o.jpg"), "tvm") || m.Backdrop != urlImageName(f.img("bg_main.jpg"), "tvmb") {
		t.Errorf("artwork: %q %q", m.Poster, m.Backdrop)
	}
	if m.EpisodeTitle != "Pilot" || m.EpisodeOverview != "A chemistry teacher is diagnosed." || m.RuntimeMin != 58 ||
		m.Still != urlImageName(f.img("pilot.jpg"), "tvms") {
		t.Errorf("episode: %+v", m)
	}
	if len(m.Cast) != 1 || m.Cast[0].Name != "Bryan Cranston" || m.Cast[0].Role != "Walter White" || m.Cast[0].Profile == "" {
		t.Errorf("cast: %+v", m.Cast)
	}
	if f.count("bgm /v0/search/subjects") != 0 {
		t.Error("a Latin live-action name should try TVmaze before Bangumi")
	}
}

func TestAutoITunes(t *testing.T) {
	f := newFakeOpen(t)
	sc := newOpenScraper(f, t.TempDir(), "itunes")
	m, err := sc.Auto(context.Background(), "inc", "Inception.2010.1080p.BluRay.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if m.Source != "itunes" || m.ID != 400763833 || m.Kind != "movie" || m.Title != "Inception" || m.Year != 2010 ||
		m.RuntimeMin != 148 || !slices.Equal(m.Genres, []string{"科幻奇幻"}) || m.Overview != "Dom Cobb is a thief." {
		t.Fatalf("movie: %+v", m)
	}
	if m.Poster != urlImageName(f.img("art/1000x1000bb.jpg"), "itp") || f.count("img /art/1000x1000bb.jpg") != 1 {
		t.Errorf("poster should be the large artwork: %q", m.Poster)
	}
	if len(m.Cast) != 1 || m.Cast[0].Role != "导演" {
		t.Errorf("cast: %+v", m.Cast)
	}
	if n := f.count("it /search"); n != 1 {
		t.Errorf("iTunes ignores the year: want 1 search, got %d", n)
	}

	// A series: the show is found through its seasons, the episode by track number.
	sc2 := newOpenScraper(f, t.TempDir(), "itunes")
	m, err = sc2.Auto(context.Background(), "bb", "Breaking.Bad.S01E01.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if m.ID != 271382034 || m.Kind != "tv" || m.Title != "Breaking Bad" || m.Year != 2008 || m.Overview != "Season one." ||
		m.EpisodeTitle != "Pilot" || m.EpisodeOverview != "Walter White learns he has cancer." || m.RuntimeMin != 58 {
		t.Fatalf("series: %+v", m)
	}
}

func TestAutoSourceErrorsAndNoMatch(t *testing.T) {
	f := newFakeOpen(t)
	f.fail["tvm"] = http.StatusInternalServerError
	dir := t.TempDir()
	sc := newOpenScraper(f, dir, "tvmaze", "itunes")
	ctx := context.Background()

	// TVmaze failing doesn't stop iTunes.
	m, err := sc.Auto(ctx, "bb", "Breaking.Bad.S01E01.mkv")
	if err != nil || m.Source != "itunes" {
		t.Fatalf("fallback: %v %+v", err, m)
	}

	// Nothing found and one source down: a transient error, not "no match".
	_, err = sc.Auto(ctx, "x", "Nothing.Here.S01E01.mkv")
	if err == nil || errors.Is(err, ErrNoMatch) || !strings.Contains(err.Error(), "TVmaze") {
		t.Fatalf("want the TVmaze error, got %v", err)
	}
	if sc.store.failedSince("x") != 0 {
		t.Error("a network failure was stored as no match")
	}

	// Every source answered and none matched: no match, remembered.
	f.mu.Lock()
	delete(f.fail, "tvm")
	f.mu.Unlock()
	sc = newOpenScraper(f, dir, "tvmaze", "itunes")
	if _, err := sc.Auto(ctx, "y", "Nothing.Here.S01E01.mkv"); !errors.Is(err, ErrNoMatch) {
		t.Fatalf("want ErrNoMatch, got %v", err)
	}
	if sc.store.failedSince("y") == 0 {
		t.Error("no match not remembered")
	}
}

func TestSearchAcrossSources(t *testing.T) {
	f := newFakeOpen(t)
	sc := newOpenScraper(f, t.TempDir())
	ctx := context.Background()
	cs, err := sc.Search(ctx, "Breaking Bad", 0, "", "")
	if err != nil {
		t.Fatal(err)
	}
	srcs := map[string]bool{}
	for i, c := range cs {
		srcs[c.Source] = true
		if i > 0 && c.Score > cs[i-1].Score {
			t.Errorf("not sorted: %+v", cs)
		}
	}
	if !srcs["tvmaze"] || !srcs["itunes"] || srcs["tmdb"] {
		t.Errorf("sources: %v", srcs)
	}
	if cs[0].Title != "Breaking Bad" {
		t.Errorf("best: %+v", cs[0])
	}

	// One source; a kind filter applies to sources that ignore kind.
	cs, err = sc.Search(ctx, "Shingeki no Kyojin", 0, "movie", "bangumi")
	if err != nil || len(cs) != 0 {
		t.Errorf("kind filter: %v %+v", err, cs)
	}
	cs, err = sc.Search(ctx, "你的名字", 0, "movie", "bangumi")
	if err != nil || len(cs) != 1 || cs[0].Source != "bangumi" || cs[0].Kind != "movie" || cs[0].PosterURL != f.img("s.jpg") {
		t.Errorf("bangumi movie: %v %+v", err, cs)
	}
	if _, err := sc.Search(ctx, "x", 0, "", "tmdb"); !errors.Is(err, ErrNoKey) {
		t.Errorf("tmdb without key: %v", err)
	}
	if _, err := sc.Search(ctx, "x", 0, "", "nope"); err == nil {
		t.Error("unknown source accepted")
	}

	// Apply from a keyless source.
	m, err := sc.Apply(ctx, "k", "tvmaze", "tv", 169, 1, 1)
	if err != nil || !m.Locked || m.Source != "tvmaze" || m.EpisodeTitle != "Pilot" {
		t.Errorf("apply: %v %+v", err, m)
	}
}

func TestOrder(t *testing.T) {
	all := DefaultProviders
	cases := []struct {
		name string
		want []string
	}{
		{"[Nekomoe kissaten] Shingeki no Kyojin - 01 [1080p].mkv", []string{"tmdb", "bangumi", "tvmaze", "itunes"}},
		{"Breaking.Bad.S01E01.1080p.mkv", []string{"tmdb", "tvmaze", "itunes", "bangumi"}},
		{"某剧.第05集.mp4", []string{"tmdb", "bangumi", "tvmaze", "itunes"}},
		{"Inception.2010.mkv", []string{"tmdb", "tvmaze", "itunes", "bangumi"}},
		{"すずめの戸締まり.mkv", []string{"tmdb", "bangumi", "tvmaze", "itunes"}},
	}
	for _, c := range cases {
		if got := order(all, ParseName(c.name), c.name); !slices.Equal(got, c.want) {
			t.Errorf("order(%q) = %v, want %v", c.name, got, c.want)
		}
	}
	anime := "[G] X - 01.mkv"
	if got := order([]string{"tvmaze", "tmdb", "bangumi"}, ParseName(anime), anime); !slices.Equal(got, []string{"bangumi", "tvmaze", "tmdb"}) {
		t.Errorf("custom order, anime: %v", got)
	}
	if got := order([]string{"bangumi", "itunes"}, ParseName("Film.2020.mkv"), "Film.2020.mkv"); !slices.Equal(got, []string{"itunes", "bangumi"}) {
		t.Errorf("custom order, Latin: %v", got)
	}
	if got := order([]string{"tmdb", "itunes"}, Guess{}, "x"); !slices.Equal(got, []string{"tmdb", "itunes"}) {
		t.Errorf("without bangumi: %v", got)
	}
	if looksAnime("Show・Name.S01E01.mkv") {
		t.Error("・ alone is not kana")
	}
}

func TestProvidersAndBuiltinKey(t *testing.T) {
	f := newFakeOpen(t)
	sc := newOpenScraper(f, t.TempDir(), "tmdb")
	if sc.Usable() {
		t.Error("TMDB alone without a key should not be usable")
	}
	if _, err := sc.Auto(context.Background(), "k", "Inception.2010.mkv"); !errors.Is(err, ErrNoKey) {
		t.Errorf("Auto: %v", err)
	}
	info := sc.Providers()
	if len(info) != 4 || info[0].ID != "tmdb" || info[0].Ready || !info[0].NeedsKey || info[0].BuiltinKey || !info[1].Ready || info[1].NeedsKey {
		t.Errorf("info: %+v", info)
	}

	old := BuiltinTMDBKey
	BuiltinTMDBKey = keyV3
	defer func() { BuiltinTMDBKey = old }()
	if !sc.Usable() || sc.config().TMDBKey != keyV3 || !HasBuiltinKey() {
		t.Error("builtin key not used")
	}
	info = sc.Providers()
	if !info[0].Ready || !info[0].BuiltinKey || info[1].BuiltinKey {
		t.Errorf("info with builtin key: %+v", info)
	}
	b, _ := json.Marshal(info[0])
	if strings.Contains(string(b), keyV3) {
		t.Error("provider info leaks the key")
	}
	// A user key wins over the builtin one.
	sc2 := New(NewStore(t.TempDir()), func() Config { return Config{TMDBKey: " user "} })
	if sc2.config().TMDBKey != "user" {
		t.Errorf("user key: %q", sc2.config().TMDBKey)
	}
	// No sources at all.
	sc3 := New(NewStore(t.TempDir()), func() Config { return Config{Providers: []string{}} })
	if _, err := sc3.Search(context.Background(), "x", 0, "", ""); !errors.Is(err, ErrNoProvider) {
		t.Errorf("no sources: %v", err)
	}
}

func TestDetailCacheKeys(t *testing.T) {
	if detailFile("tmdb", "movie", 100) != "tmdb-movie-100.json" || detailFile("", "movie", 100) != "tmdb-movie-100.json" ||
		detailFile("bangumi", "tv", 100) == detailFile("tvmaze", "tv", 100) {
		t.Error("detail file names")
	}
	// Details and items cached before sources existed (no Source field) still load as TMDB.
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "items"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := `{"ID":100,"Kind":"movie","Title":"F1","FetchedAt":1}`
	if err := os.WriteFile(filepath.Join(dir, "items", "tmdb-movie-100.json"), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	item := itemFile("k")
	if err := os.WriteFile(filepath.Join(dir, "items", item), []byte(old), 0o644); err != nil {
		t.Fatal(err)
	}
	idx := `{"version":1,"items":{"k":{"file":"` + item + `","kind":"movie","id":100}}}`
	if err := os.WriteFile(filepath.Join(dir, "index.json"), []byte(idx), 0o644); err != nil {
		t.Fatal(err)
	}
	st := NewStore(dir)
	if m, ok := st.getDetail("tmdb", "movie", 100, 0); !ok || m.Source != "tmdb" || m.Title != "F1" {
		t.Errorf("old detail: %v %+v", ok, m)
	}
	if _, ok := st.getDetail("bangumi", "movie", 100, 0); ok {
		t.Error("ids of different sources collide")
	}
	if m, ok := st.Get("k"); !ok || m.Source != "tmdb" {
		t.Errorf("old item: %v %+v", ok, m)
	}
}

func TestPlainText(t *testing.T) {
	if s := plainText("<p><b>A</b> &amp; B</p><p>C<br>D</p>"); s != "A & B\n\nC\nD" {
		t.Errorf("plainText: %q", s)
	}
	if n := seasonOf("Breaking Bad, Season 12"); n != 12 {
		t.Errorf("seasonOf: %d", n)
	}
	if n := seasonOf("Breaking Bad, Deluxe Edition: Season 5"); n != 0 {
		t.Errorf("deluxe: %d", n)
	}
	if g := seasonGuess(Guess{Title: "X", AltTitle: "某剧", Season: 2}); g.Title != "X Season 2" || g.AltTitle != "某剧 第二季" {
		t.Errorf("seasonGuess: %+v", g)
	}
}
