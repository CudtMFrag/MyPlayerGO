package scrape

import (
	"context"
	"errors"
	"os"
	"path"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// memFS is a folder tree in memory: path -> file content.
type memFS struct {
	files map[string]string
	lists atomic.Int64
}

type memFolder struct {
	fs  *memFS
	dir string
}

func (f memFolder) ID() string   { return "mem:" + f.dir }
func (f memFolder) Name() string { return path.Base(f.dir) }
func (f memFolder) Parent() Folder {
	if f.dir == "/" {
		return nil
	}
	return memFolder{f.fs, path.Dir(f.dir)}
}

func (f memFolder) Sub(name string) Folder { return memFolder{f.fs, path.Join(f.dir, name)} }

func (f memFolder) List() ([]DirEntry, error) {
	f.fs.lists.Add(1)
	seen := map[string]bool{}
	var out []DirEntry
	prefix := strings.TrimSuffix(f.dir, "/") + "/"
	for p, body := range f.fs.files {
		rest, ok := strings.CutPrefix(p, prefix)
		if !ok {
			continue
		}
		name, more, _ := strings.Cut(rest, "/")
		if seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, DirEntry{Name: name, Dir: more != "", Size: int64(len(body))})
	}
	return out, nil
}

func (f memFolder) Read(name string) ([]byte, error) {
	if b, ok := f.fs.files[path.Join(f.dir, name)]; ok {
		return []byte(b), nil
	}
	return nil, os.ErrNotExist
}

func (m *memFS) locate(key string) (Folder, string, bool) {
	_, p, ok := strings.Cut(key, "|")
	if !ok {
		return nil, "", false
	}
	if !isVideoName(p) { // a disc folder
		return memFolder{m, p}, "", true
	}
	return memFolder{m, path.Dir(p)}, path.Base(p), true
}

const movieNFO = `<?xml version="1.0" encoding="UTF-8" standalone="yes" ?>
<movie>
  <title>盗梦空间</title>
  <originaltitle>Inception</originaltitle>
  <ratings><rating name="imdb" max="10" default="true"><value>8.8</value><votes>2000000</votes></rating></ratings>
  <outline>短简介</outline>
  <plot>道姆·柯布是一名盗贼。</plot>
  <tagline>梦境即现实</tagline>
  <runtime>148</runtime>
  <mpaa>PG-13</mpaa>
  <genre>科幻</genre>
  <genre>动作 / 悬疑</genre>
  <studio>Warner Bros.</studio>
  <director>克里斯托弗·诺兰</director>
  <credits>克里斯托弗·诺兰</credits>
  <premiered>2010-07-16</premiered>
  <uniqueid type="imdb" default="true">tt1375666</uniqueid>
  <actor><name>莱昂纳多·迪卡普里奥</name><role>柯布</role><order>0</order></actor>
  <actor><name>约瑟夫·高登-莱维特</name><role>亚瑟</role><order>1</order></actor>
</movie>
https://www.imdb.com/title/tt1375666/`

func TestParseNFO(t *testing.T) {
	d := parseNFO([]byte("\xef\xbb\xbf" + movieNFO))
	if d == nil || d.root() != "movie" || d.title() != "盗梦空间" || d.OriginalTitle != "Inception" || d.year() != 2010 {
		t.Fatalf("movie: %+v", d)
	}
	if d.rating() != 8.8 || d.runtime() != 148 || d.id("imdb") != "tt1375666" || d.id("tmdb") != "" {
		t.Errorf("numbers: rating %v runtime %v imdb %q", d.rating(), d.runtime(), d.id("imdb"))
	}
	if g := cleanList(d.Genre); !slices.Equal(g, []string{"科幻", "动作", "悬疑"}) {
		t.Errorf("genres %q", g)
	}
	if len(d.Actor) != 2 || d.Actor[1].Role != "亚瑟" {
		t.Errorf("actors %+v", d.Actor)
	}

	old := parseNFO([]byte(`<tvshow><title>Show</title><id>81189</id><rating>9.1</rating><year>2008</year></tvshow>`))
	if old == nil || old.root() != "tvshow" || old.id("tvdb") != "81189" || old.rating() != 9.1 || old.year() != 2008 {
		t.Errorf("old tvshow: %+v", old)
	}
	ep := parseNFO([]byte(`<episodedetails><title>Pilot</title><season>1</season><episode>1</episode><aired>2008-01-20</aired></episodedetails>`))
	if ep == nil || ep.root() != "episodedetails" || ep.title() != "Pilot" || ep.Episode != "1" {
		t.Errorf("episode: %+v", ep)
	}
	link := parseNFO([]byte("https://www.themoviedb.org/movie/27205-inception\n"))
	if link == nil || link.id("tmdb") != "27205" || link.linkKind != "movie" {
		t.Errorf("link: %+v", link)
	}
	if parseNFO([]byte("just some notes")) != nil {
		t.Error("text without XML or ids should be nil")
	}
	tenScale := parseNFO([]byte(`<movie><ratings><rating name="x" max="5"><value>4</value></rating></ratings></movie>`))
	if tenScale.rating() != 8 {
		t.Errorf("max=5 rating: %v", tenScale.rating())
	}
}

func TestAutoFromNFOWithoutSources(t *testing.T) {
	f := newFakeOpen(t)
	fs := &memFS{files: map[string]string{
		"/Movies/Inception (2010)/Inception.2010.1080p.mkv": "v",
		"/Movies/Inception (2010)/Inception.2010.1080p.nfo": movieNFO,
		"/Movies/Inception (2010)/poster.jpg":               "POSTER",
		"/Movies/Inception (2010)/fanart.png":               "FANART",
		"/Movies/Inception (2010)/clearlogo.png":            "LOGO",
	}}
	sc := newOpenScraper(f, t.TempDir(), "bangumi")
	sc.Locate = fs.locate
	key := "srv|/Movies/Inception (2010)/Inception.2010.1080p.mkv"
	m, err := sc.Auto(context.Background(), key, "Inception.2010.1080p.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if m.Source != "nfo" || m.Kind != "movie" || m.Title != "盗梦空间" || m.OriginalTitle != "Inception" || m.Year != 2010 ||
		m.Overview != "道姆·柯布是一名盗贼。" || m.Tagline != "梦境即现实" || m.Rating != 8.8 || m.RuntimeMin != 148 ||
		m.OfficialRating != "PG-13" || !slices.Equal(m.Studios, []string{"Warner Bros."}) || len(m.Cast) != 2 || !m.Local {
		t.Fatalf("nfo meta: %+v", m)
	}
	for name, want := range map[string]string{m.Poster: "POSTER", m.Backdrop: "FANART", m.Logo: "LOGO"} {
		if b, err := os.ReadFile(sc.store.ImagePath(name)); err != nil || string(b) != want {
			t.Errorf("artwork %q: %q %v", name, b, err)
		}
	}
	if n := f.count("bgm /v0/search/subjects"); n != 0 {
		t.Errorf("an NFO should spare the network: %d searches", n)
	}
	// The second file of the folder reuses the cached listing.
	before := fs.lists.Load()
	sc.store.Forget(key)
	if _, err := sc.Auto(context.Background(), key, "Inception.2010.1080p.mkv"); err != nil {
		t.Fatal(err)
	}
	if fs.lists.Load() != before {
		t.Error("folder listed again within the cache time")
	}
}

func TestAutoEpisodeNFOAndShowFolder(t *testing.T) {
	f := newFakeOpen(t)
	fs := &memFS{files: map[string]string{
		"/TV/Breaking Bad/tvshow.nfo":                `<tvshow><title>绝命毒师</title><originaltitle>Breaking Bad</originaltitle><year>2008</year><plot>化学老师。</plot><genre>剧情</genre></tvshow>`,
		"/TV/Breaking Bad/poster.jpg":                "SHOWPOSTER",
		"/TV/Breaking Bad/season02-poster.jpg":       "S2POSTER",
		"/TV/Breaking Bad/fanart.jpg":                "SHOWFANART",
		"/TV/Breaking Bad/Season 2/S02E03.mkv":       "v",
		"/TV/Breaking Bad/Season 2/S02E03.nfo":       `<episodedetails><title>一点点</title><season>2</season><episode>3</episode><plot>本集简介</plot></episodedetails>`,
		"/TV/Breaking Bad/Season 2/S02E03-thumb.jpg": "STILL",
		"/TV/Breaking Bad/Season 2/S02E04.mkv":       "v",
	}}
	sc := newOpenScraper(f, t.TempDir(), "bangumi")
	sc.Locate = fs.locate
	m, err := sc.Auto(context.Background(), "srv|/TV/Breaking Bad/Season 2/S02E03.mkv", "S02E03.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if m.Kind != "tv" || m.Title != "绝命毒师" || m.Year != 2008 || m.Season != 2 || m.Episode != 3 ||
		m.EpisodeTitle != "一点点" || m.EpisodeOverview != "本集简介" || m.Overview != "化学老师。" {
		t.Fatalf("episode: %+v", m)
	}
	read := func(n string) string { b, _ := os.ReadFile(sc.store.ImagePath(n)); return string(b) }
	if read(m.Poster) != "S2POSTER" || read(m.Backdrop) != "SHOWFANART" || read(m.Still) != "STILL" {
		t.Errorf("artwork: poster %q backdrop %q still %q", read(m.Poster), read(m.Backdrop), read(m.Still))
	}
	// An episode without its own NFO still takes the show's.
	m, err = sc.Auto(context.Background(), "srv|/TV/Breaking Bad/Season 2/S02E04.mkv", "S02E04.mkv")
	if err != nil || m.Title != "绝命毒师" || m.Season != 2 || m.Episode != 4 || m.EpisodeTitle != "" {
		t.Fatalf("episode without nfo: %v %+v", err, m)
	}
}

func TestAutoNFOIDFetchesTMDB(t *testing.T) {
	f := newFake(t, keyV3)
	fs := &memFS{files: map[string]string{
		"/m/Some Film/film.mkv":  "v",
		"/m/Some Film/movie.nfo": `<movie><uniqueid type="tmdb">100</uniqueid><tagline>NFO 的标语</tagline></movie>`,
	}}
	sc := newTestScraper(f, t.TempDir(), keyV3)
	sc.Locate = fs.locate
	m, err := sc.Auto(context.Background(), "srv|/m/Some Film/film.mkv", "film.mkv")
	if err != nil {
		t.Fatal(err)
	}
	if m.Source != "tmdb" || m.ID != 100 || m.Tagline != "NFO 的标语" || m.Title == "" || !m.Local {
		t.Fatalf("id nfo: %+v", m)
	}
	if f.hit("/search/movie") != 0 {
		t.Error("an NFO id should not search")
	}
}

func TestLocalArtOverOnlineMatch(t *testing.T) {
	f := newFakeOpen(t)
	fs := &memFS{files: map[string]string{
		"/anime/你的名字.mkv":        "v",
		"/anime/你的名字-poster.jpg": "OWN",
		"/anime/other.mkv":       "v",
		"/anime/poster.jpg":      "NOT MINE", // a folder of many films: not this one's
		"/anime/fanart.jpg":      "NOT MINE",
	}}
	sc := newOpenScraper(f, t.TempDir(), "bangumi")
	sc.Locate = fs.locate
	m, err := sc.Auto(context.Background(), "srv|/anime/你的名字.mkv", "你的名字.mkv")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(sc.store.ImagePath(m.Poster))
	if m.Source != "bangumi" || m.ID != 160209 || string(b) != "OWN" || !m.Local {
		t.Fatalf("got %+v poster %q", m, b)
	}
	if bb, _ := os.ReadFile(sc.store.ImagePath(m.Backdrop)); string(bb) == "NOT MINE" {
		t.Error("a shared folder's fanart was used")
	}
}

func TestAutoChainsawManFilm(t *testing.T) {
	f := newFakeOpen(t)
	sc := newOpenScraper(f, t.TempDir(), "tmdb", "bangumi", "tvmaze", "itunes")
	name := "【电锯人蕾赛篇】Chainsaw.Man.The.Movie.Reze.Arc.2025.2160p.WEB-DL.CLEAN.Japanese+English.DUAL.DDP5.1.DV.HDR10.x265.CHS.MULTISUB-PiPiXia.mkv"
	m, err := sc.Auto(context.Background(), "srv|/Movies/"+name, name)
	if err != nil {
		t.Fatal(err)
	}
	if m.Source != "bangumi" || m.ID != 470660 || m.Kind != "movie" {
		t.Fatalf("got %s %s #%d %q", m.Source, m.Kind, m.ID, m.Title)
	}
	// The picker's first search ranks the film first too.
	g, cs, err := sc.Suggest(context.Background(), "srv|/Movies/"+name, name)
	if err != nil || len(cs) == 0 || cs[0].ID != 470660 || g.Kind != "movie" || !g.KindSure {
		t.Fatalf("suggest: %v %+v %+v", err, g, cs)
	}
}

func TestJunkIsNotSearched(t *testing.T) {
	f := newFakeOpen(t)
	sc := newOpenScraper(f, t.TempDir(), "bangumi", "tvmaze", "itunes")
	for _, name := range []string{"Apex Legends 录像 2025.03.02.mp4", "28dbc179672f0e0a9d4c1e7b3a.mp4", "瓦.mp4", "样张6 动效测试 网格.mp4"} {
		if _, err := sc.Auto(context.Background(), "srv|/v/"+name, name); !errors.Is(err, ErrNoMatch) {
			t.Errorf("%s: %v", name, err)
		}
	}
	f.mu.Lock()
	n := len(f.seq)
	f.mu.Unlock()
	if n != 0 {
		t.Errorf("junk names reached the network %d times", n)
	}
}

func TestCustomSurvivesRescrape(t *testing.T) {
	f := newFakeOpen(t)
	sc := newOpenScraper(f, t.TempDir(), "bangumi")
	key := "srv|/anime/你的名字.mkv"
	if _, err := sc.Auto(context.Background(), key, "你的名字.mkv"); err != nil {
		t.Fatal(err)
	}
	img := t.TempDir() + "/p.png"
	os.WriteFile(img, []byte("MYPOSTER"), 0o644)
	m, err := sc.SaveCustom(context.Background(), key, Custom{Title: "我的标题", Year: 2017, Kind: "movie", Overview: "自己写的", Poster: img})
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(sc.store.ImagePath(m.Poster)); string(b) != "MYPOSTER" || !m.Custom {
		t.Fatalf("custom: %+v %q", m, b)
	}
	if _, err := sc.SaveCustom(context.Background(), key, Custom{Title: " "}); err == nil {
		t.Error("an empty title should be refused")
	}
	m, err = sc.auto(context.Background(), key, "你的名字.mkv", true)
	if err != nil || m.Title != "我的标题" || m.Year != 2017 || !m.Custom {
		t.Fatalf("re-scrape replaced the user's data: %v %+v", err, m)
	}
	if n := sc.RescrapeAll(); n != 0 {
		t.Errorf("RescrapeAll queued %d custom files", n)
	}
	// An explicit match replaces it.
	m, err = sc.Apply(context.Background(), key, "bangumi", "movie", 160209, 0, 0)
	if err != nil || m.Custom || m.Title != "你的名字。" {
		t.Fatalf("apply: %v %+v", err, m)
	}
}

func TestRescrapeDropsWrongMatch(t *testing.T) {
	f := newFakeOpen(t)
	sc := newOpenScraper(f, t.TempDir(), "bangumi")
	key := "srv|/v/瓦.mp4"
	sc.store.Put(key, Meta{Source: "bangumi", ID: 1, Kind: "tv", Title: "错误的匹配"})
	if _, err := sc.auto(context.Background(), key, "瓦.mp4", true); !errors.Is(err, ErrNoMatch) {
		t.Fatalf("err %v", err)
	}
	if _, ok := sc.store.Get(key); ok {
		t.Error("the wrong match is still cached")
	}
	if n, _ := sc.store.ClearFailures(); n != 1 {
		t.Errorf("ClearFailures: %d", n)
	}
}

func TestQueueStatusAndStop(t *testing.T) {
	f := newFakeOpen(t)
	sc := newOpenScraper(f, t.TempDir(), "bangumi")
	statuses := make(chan Status, 64)
	sc.OnStatus = func(s Status) { statuses <- s }
	updates := make(chan string, 8)
	sc.OnUpdate = func(k string, _ Meta) { updates <- k }
	n := sc.Add([]Job{
		{Key: "srv|/a/你的名字.mkv", Name: "你的名字.mkv"},
		{Key: "srv|/a/[Nekomoe kissaten] Shingeki no Kyojin - 01 [1080p].mkv", Name: "[Nekomoe kissaten] Shingeki no Kyojin - 01 [1080p].mkv"},
		{Key: "srv|/a/瓦.mp4", Name: "瓦.mp4"},
		{Key: "srv|/a/瓦.mp4", Name: "瓦.mp4"}, // queued once
	})
	if n != 3 {
		t.Fatalf("queued %d", n)
	}
	deadline := time.After(10 * time.Second)
	var last Status
	for !(last.Done == 3 && !last.Running) {
		select {
		case last = <-statuses:
		case <-deadline:
			t.Fatalf("queue did not finish: %+v", sc.Status())
		}
	}
	if last.Total != 3 || last.Matched != 2 || last.Unmatched != 1 || last.Current != "" {
		t.Errorf("status %+v", last)
	}
	if len(updates) != 2 {
		t.Errorf("updates %d", len(updates))
	}
	// Cached files aren't queued again unless forced.
	if n := sc.Add([]Job{{Key: "srv|/a/你的名字.mkv", Name: "你的名字.mkv"}}); n != 0 {
		t.Errorf("cached queued: %d", n)
	}
	if n := sc.Add([]Job{{Key: "srv|/a/你的名字.mkv", Name: "你的名字.mkv", Force: true}}); n != 1 {
		t.Errorf("forced: %d", n)
	}
	sc.Stop()
	if st := sc.Status(); st.Total != st.Done && st.Running {
		t.Errorf("after stop: %+v", st)
	}
}
