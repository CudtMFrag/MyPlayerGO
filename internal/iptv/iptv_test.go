package iptv

import (
	"bytes"
	"compress/gzip"
	"context"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var trickyM3U = string(rune(0xFEFF)) + "#EXTM3U url-tvg=\"http://a.example/epg.xml.gz,http://b.example/epg.xml\" x-tvg-url=\"http://a.example/epg.xml.gz\"\r\n" +
	"#EXTINF:-1 tvg-id=\"cctv1.cn\" tvg-name=\"CCTV-1\" tvg-logo=\"http://logo/cctv1.png\" group-title=\"央视, 综合\",CCTV-1 综合, 高清\r\n" +
	"#EXTVLCOPT:http-user-agent=Mozilla/5.0 (Windows NT 10.0; Win64; x64)\r\n" +
	"#EXTVLCOPT:http-referrer=http://ref.example/\r\n" +
	"#KODIPROP:inputstream.adaptive.manifest_type=hls\r\n" +
	"http://stream.example/cctv1.m3u8\r\n" +
	"\r\n" +
	"#EXTINF:0 tvg-id='bbc.uk' group-title=News tvg-logo=http://logo/bbc.png,BBC News\n" +
	"#EXTGRP:Ignored because group-title set\n" +
	"https://stream.example/bbc.m3u8|User-Agent=Kodi%2F20&Referer=http://kodi.example/\n" +
	"#EXTINF:-1,No Attributes Channel\n" +
	"#EXTGRP:Misc\n" +
	"rtmp://stream.example/live/plain\n" +
	"# a comment line\n" +
	"http://bare.example/path/bare_stream.ts\n" +
	"#EXTINF:-1 tvg-name=\"Dup\" group-title=\"G\",Dup\n" +
	"http://d.example/1\n" +
	"#EXTINF:-1 tvg-name=\"Dup\" group-title=\"G\",Dup\n" +
	"http://d.example/2\n" +
	"#EXTINF:-1 tvg-id=\"\" group-title=\"\",\n" +
	"#EXTINF:-1 tvg-name=\"Second header wins\",Second\n" +
	"http://e.example/x\n"

func TestParseM3UTricky(t *testing.T) {
	pl, err := ParseM3U(strings.NewReader(trickyM3U), "src1")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(pl.EpgURLs, " "); got != "http://a.example/epg.xml.gz http://b.example/epg.xml" {
		t.Fatalf("epg urls = %q", got)
	}
	if len(pl.Channels) != 7 {
		for _, c := range pl.Channels {
			t.Logf("%+v", c)
		}
		t.Fatalf("channels = %d, want 7", len(pl.Channels))
	}
	c := pl.Channels[0]
	if c.Name != "CCTV-1 综合, 高清" || c.Group != "央视, 综合" || c.TvgID != "cctv1.cn" || c.Logo != "http://logo/cctv1.png" {
		t.Fatalf("cctv1 = %+v", c)
	}
	if c.UserAgent != "Mozilla/5.0 (Windows NT 10.0; Win64; x64)" || c.Referrer != "http://ref.example/" {
		t.Fatalf("cctv1 headers = %q %q", c.UserAgent, c.Referrer)
	}
	if c.Number != 1 || c.URL != "http://stream.example/cctv1.m3u8" || c.SourceID != "src1" {
		t.Fatalf("cctv1 = %+v", c)
	}
	b := pl.Channels[1]
	if b.Name != "BBC News" || b.Group != "News" || b.TvgID != "bbc.uk" || b.Logo != "http://logo/bbc.png" {
		t.Fatalf("bbc = %+v", b)
	}
	if b.URL != "https://stream.example/bbc.m3u8" || b.UserAgent != "Kodi/20" || b.Referrer != "http://kodi.example/" {
		t.Fatalf("bbc pipe headers = %+v", b)
	}
	if n := pl.Channels[2]; n.Name != "No Attributes Channel" || n.Group != "Misc" {
		t.Fatalf("plain = %+v", n)
	}
	if n := pl.Channels[3]; n.Name != "bare_stream" || n.Group != "" || n.Number != 4 {
		t.Fatalf("bare = %+v", n)
	}
	if pl.Channels[4].ID == pl.Channels[5].ID {
		t.Fatal("duplicate channels share an ID")
	}
	if s := pl.Channels[6]; s.Name != "Second" || s.TvgName != "Second header wins" {
		t.Fatalf("second header = %+v", s)
	}
	// IDs are stable across parses.
	again, _ := ParseM3U(strings.NewReader(trickyM3U), "src1")
	if again.Channels[0].ID != c.ID {
		t.Fatal("channel ID changed between parses")
	}
}

func TestParseM3UChannelNumbers(t *testing.T) {
	src := "#EXTM3U\n#EXTINF:-1 tvg-chno=\"101\",A\nhttp://a\n#EXTINF:-1,B\nhttp://b\n#EXTINF:-1 tvg-chno=\"5\",C\nhttp://c\n"
	pl, err := ParseM3U(strings.NewReader(src), "s")
	if err != nil {
		t.Fatal(err)
	}
	got := []int{pl.Channels[0].Number, pl.Channels[1].Number, pl.Channels[2].Number}
	if got[0] != 101 || got[1] != 102 || got[2] != 5 {
		t.Fatalf("numbers = %v", got)
	}
}

func TestParseM3UNoHeaderAndEmpty(t *testing.T) {
	pl, err := ParseM3U(strings.NewReader("http://x.example/a.m3u8\nhttp://x.example/b.m3u8\n"), "s")
	if err != nil || len(pl.Channels) != 2 || pl.Channels[0].Name != "a" {
		t.Fatalf("plain list = %+v, %v", pl, err)
	}
	pl, err = ParseM3U(strings.NewReader("#EXTM3U\n"), "s")
	if err != nil || pl.Channels == nil || len(pl.Channels) != 0 {
		t.Fatalf("empty = %+v, %v", pl, err)
	}
}

func TestParseAttrsEdge(t *testing.T) {
	a, title := parseAttrs(`tvg-id="x" tvg-name="A, B" bare group-title='Q',Title, with comma`)
	if a["tvg-id"] != "x" || a["tvg-name"] != "A, B" || a["group-title"] != "Q" || title != "Title, with comma" {
		t.Fatalf("attrs=%v title=%q", a, title)
	}
	a, title = parseAttrs(`-1,Only Title`)
	if len(a) != 0 || title != "Only Title" {
		t.Fatalf("attrs=%v title=%q", a, title)
	}
}

func guideXML(now time.Time) string {
	f := func(t time.Time) string { return t.UTC().Format("20060102150405") + " +0000" }
	cst := time.FixedZone("CST", 8*3600)
	return `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE tv SYSTEM "xmltv.dtd">
<tv generator-info-name="test">
  <channel id="CCTV1.cn"><display-name lang="zh">CCTV-1</display-name></channel>
  <channel id="bbcnews"><display-name>BBC News</display-name><icon src="x"/></channel>
  <channel id="unused"><display-name>Unused</display-name></channel>
  <programme start="` + f(now.Add(-3*time.Hour)) + `" stop="` + f(now.Add(-150*time.Minute)) + `" channel="CCTV1.cn"><title>Too old</title></programme>
  <programme start="` + now.Add(-30*time.Minute).In(cst).Format("20060102150405") + ` +0800" stop="` + now.Add(30*time.Minute).In(cst).Format("20060102150405") + ` +0800" channel="CCTV1.cn">
    <title lang="en">News Hour</title><title lang="zh">新闻联播</title>
    <desc lang="zh">今日要闻 &amp; 天气</desc><category>新闻</category>
  </programme>
  <programme start="` + f(now.Add(30*time.Minute)) + `" stop="` + f(now.Add(90*time.Minute)) + `" channel="CCTV1.cn"><title>焦点访谈</title></programme>
  <programme start="` + f(now.Add(-10*time.Minute)) + `" stop="` + f(now.Add(20*time.Minute)) + `" channel="bbcnews"><title>World</title></programme>
  <programme start="` + f(now.Add(-10*time.Minute)) + `" stop="` + f(now.Add(20*time.Minute)) + `" channel="unused"><title>Skip me</title></programme>
  <programme start="` + f(now.Add(30*time.Hour)) + `" stop="` + f(now.Add(31*time.Hour)) + `" channel="CCTV1.cn"><title>Too far</title></programme>
  <programme start="garbage" channel="CCTV1.cn"><title>Bad time</title></programme>
</tv>`
}

func TestParseXMLTV(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	chs := []Channel{
		{Name: "CCTV-1 综合", TvgID: "cctv1.cn"},
		{Name: "BBC News"}, // no tvg-id: matched by display name
	}
	want := WantFor(chs)
	for _, gz := range []bool{false, true} {
		var r *bytes.Reader
		if gz {
			var buf bytes.Buffer
			zw := gzip.NewWriter(&buf)
			_, _ = zw.Write([]byte(guideXML(now)))
			_ = zw.Close()
			r = bytes.NewReader(buf.Bytes())
		} else {
			r = bytes.NewReader([]byte(guideXML(now)))
		}
		g, err := ParseXMLTV(r, want, now.Add(-2*time.Hour), now.Add(24*time.Hour))
		if err != nil {
			t.Fatalf("gz=%v: %v", gz, err)
		}
		if len(g.Programmes) != 2 {
			t.Fatalf("gz=%v: keys = %v", gz, g.Programmes)
		}
		list := g.Programmes["id:cctv1.cn"]
		if len(list) != 2 {
			t.Fatalf("gz=%v: cctv1 = %+v", gz, list)
		}
		cur, next := NowNext(list, now.UnixMilli())
		if cur == nil || cur.Title != "新闻联播" || cur.Desc != "今日要闻 & 天气" || cur.Category != "新闻" {
			t.Fatalf("gz=%v: now = %+v", gz, cur)
		}
		if cur.Start != now.Add(-30*time.Minute).UnixMilli() {
			t.Fatalf("gz=%v: timezone wrong: %d vs %d", gz, cur.Start, now.Add(-30*time.Minute).UnixMilli())
		}
		if next == nil || next.Title != "焦点访谈" {
			t.Fatalf("gz=%v: next = %+v", gz, next)
		}
		bbc := g.Programmes["nm:bbcnews"]
		if len(bbc) != 1 || bbc[0].Title != "World" {
			t.Fatalf("gz=%v: bbc = %+v", gz, bbc)
		}
	}
}

func TestFeedSuffixAndGroups(t *testing.T) {
	now := time.Now().Truncate(time.Minute)
	f := func(t time.Time) string { return t.UTC().Format("20060102150405") + " +0000" }
	xml := `<tv><programme start="` + f(now.Add(-5*time.Minute)) + `" stop="` + f(now.Add(25*time.Minute)) + `" channel="Wonder.uk"><title>Sewers</title></programme></tv>`
	c := Channel{ID: "w", SourceID: "s", Name: "Wonder (1080p)", TvgID: "Wonder.uk@SD", Group: "Science; News;Science"}
	g, err := ParseXMLTV(strings.NewReader(xml), WantFor([]Channel{c}), now.Add(-time.Hour), now.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	m := &Manager{guides: map[string]Guide{"s": g}}
	if list := m.guideForLocked(c); len(list) != 1 || list[0].Title != "Sewers" {
		t.Fatalf("feed suffix not matched: %+v", g.Programmes)
	}
	if got := strings.Join(GroupsOf(c.Group), "|"); got != "Science|News" {
		t.Fatalf("groups = %q", got)
	}
	if got := GroupsOf("  "); len(got) != 1 || got[0] != "" {
		t.Fatalf("empty groups = %q", got)
	}
}

// A source that fails is not retried on every reload (each attempt
// announces a change, which reloads the page, which asks again).
func TestRefreshStaleBackoff(t *testing.T) {
	m := NewManager(t.TempDir())
	m.state.Sources = []Source{{ID: "bad", URL: filepath.Join(t.TempDir(), "missing.m3u")}}
	var mu sync.Mutex
	changes := 0
	m.OnChange = func() {
		mu.Lock()
		changes++
		mu.Unlock()
	}
	count := func() int {
		time.Sleep(150 * time.Millisecond)
		mu.Lock()
		defer mu.Unlock()
		return changes
	}
	m.RefreshStale()
	first := count()
	if first == 0 {
		t.Fatal("stale source not refreshed")
	}
	for i := 0; i < 5; i++ {
		m.RefreshStale()
	}
	if got := count(); got != first {
		t.Fatalf("failing source retried: %d changes after %d", got, first)
	}
	if s, _ := m.source("bad"); s.LastError == "" {
		t.Fatal("error not kept")
	}
}

func TestParseXMLTVTime(t *testing.T) {
	cases := map[string]string{
		"20240115183000 +0800": "2024-01-15T10:30:00Z",
		"20240115183000":       "2024-01-15T18:30:00Z",
		"20240115183000+0100":  "2024-01-15T17:30:00Z",
		"202401151830 -0500":   "2024-01-15T23:30:00Z",
	}
	for in, want := range cases {
		ms, ok := parseXMLTVTime(in)
		if !ok {
			t.Fatalf("%q not parsed", in)
		}
		if got := time.UnixMilli(ms).UTC().Format(time.RFC3339); got != want {
			t.Fatalf("%q = %s, want %s", in, got, want)
		}
	}
	if _, ok := parseXMLTVTime("2024"); ok {
		t.Fatal("short time accepted")
	}
}

func TestNowNextGap(t *testing.T) {
	list := []Programme{{Title: "a", Start: 0, Stop: 10}, {Title: "b", Start: 20, Stop: 30}}
	if n, x := NowNext(list, 15); n != nil || x == nil || x.Title != "b" {
		t.Fatalf("gap: %v %v", n, x)
	}
	if n, x := NowNext(list, 40); n != nil || x != nil {
		t.Fatal("after end")
	}
}

func TestManagerLocalFile(t *testing.T) {
	dir := t.TempDir()
	now := time.Now().Truncate(time.Minute)
	epg := filepath.Join(dir, "guide.xml")
	if err := os.WriteFile(epg, []byte(guideXML(now)), 0o644); err != nil {
		t.Fatal(err)
	}
	m3u := filepath.Join(dir, "list.m3u")
	body := "#EXTM3U x-tvg-url=\"" + epg + "\"\n#EXTINF:-1 tvg-id=\"cctv1.cn\" group-title=\"央视\",CCTV-1\nhttp://a/1.m3u8\n#EXTINF:-1 group-title=\"News\",BBC News\nhttp://a/2.m3u8\n#EXTINF:-1 group-title=\"News\",Other\nhttp://a/3.m3u8\n"
	if err := os.WriteFile(m3u, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager(filepath.Join(dir, "data"))
	src, err := m.SaveSource(context.Background(), Source{URL: m3u})
	if err != nil {
		t.Fatal(err)
	}
	if src.ChannelCount != 3 || src.GroupCount != 2 || src.Name != "list" {
		t.Fatalf("source = %+v", src)
	}
	// The guide loads after the form is answered.
	for i := 0; i < 100; i++ {
		if s, _ := m.source(src.ID); s.EpgChannels == 2 {
			src = s
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if src.EpgChannels != 2 {
		t.Fatalf("guide not loaded: %+v", src)
	}
	chs := m.Channels()
	if chs[0].Now == nil || chs[0].Now.Title != "新闻联播" || chs[1].Now == nil || chs[2].Now != nil {
		t.Fatalf("now/next = %+v", chs)
	}
	// Channel up/down within a group, wrapping.
	m.MarkWatched(chs[1].ID, "grp:"+src.ID+"\x00News")
	if c, _ := m.Adjacent(chs[1].ID, 1); c.ID != chs[2].ID {
		t.Fatalf("next in group = %s", c.Name)
	}
	if c, _ := m.Adjacent(chs[2].ID, 1); c.ID != chs[1].ID {
		t.Fatalf("wrap = %s", c.Name)
	}
	if _, err := m.SetFavorite(chs[0].ID, true); err != nil {
		t.Fatal(err)
	}
	// Reload from disk: caches and state survive.
	m2 := NewManager(filepath.Join(dir, "data"))
	st := m2.Snapshot()
	if len(st.Sources) != 1 || len(st.Favorites) != 1 || st.Recent[0] != chs[1].ID || len(m2.Channels()) != 3 {
		t.Fatalf("reloaded = %+v", st)
	}
	if m2.Channels()[0].Now == nil {
		t.Fatal("guide cache not reloaded")
	}
	if err := m2.RemoveSource(src.ID); err != nil {
		t.Fatal(err)
	}
	if st := m2.Snapshot(); len(st.Sources) != 0 || len(st.Favorites) != 0 || len(st.Recent) != 0 {
		t.Fatalf("after remove = %+v", st)
	}
}

func TestToneOf(t *testing.T) {
	mk := func(bg color.NRGBA, ink color.NRGBA) image.Image {
		img := image.NewNRGBA(image.Rect(0, 0, 100, 40))
		for y := 0; y < 40; y++ {
			for x := 0; x < 100; x++ {
				c := bg
				if x > 20 && x < 80 && y > 10 && y < 30 {
					c = ink
				}
				img.SetNRGBA(x, y, c)
			}
		}
		return img
	}
	clear := color.NRGBA{}
	cases := []struct {
		img  image.Image
		want string
	}{
		{mk(clear, color.NRGBA{255, 255, 255, 255}), ToneLight},
		{mk(clear, color.NRGBA{10, 10, 12, 255}), ToneDark},
		{mk(clear, color.NRGBA{200, 30, 40, 255}), ToneMixed},
		{mk(color.NRGBA{0, 60, 140, 255}, color.NRGBA{255, 255, 255, 255}), ToneOpaque},
		{mk(clear, clear), ""},
	}
	for i, c := range cases {
		if got := ToneOf(c.img); got != c.want {
			t.Errorf("case %d: %q, want %q", i, got, c.want)
		}
	}
}

func TestExportImport(t *testing.T) {
	dir := t.TempDir()
	m3u := filepath.Join(dir, "list.m3u")
	if err := os.WriteFile(m3u, []byte("#EXTM3U\n#EXTINF:-1,A\nhttp://a/1.m3u8\n#EXTINF:-1,B\nhttp://a/2.m3u8\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := NewManager(filepath.Join(dir, "a"))
	src, err := m.SaveSource(context.Background(), Source{URL: m3u, UserAgent: "UA/1"})
	if err != nil {
		t.Fatal(err)
	}
	chs := m.Channels()
	_, _ = m.SetFavorite(chs[1].ID, true)
	ex := m.ExportState()
	if len(ex.Sources) != 1 || ex.Sources[0].ChannelCount != 0 || ex.Sources[0].UpdatedAt != 0 || ex.Sources[0].UserAgent != "UA/1" || len(ex.Favorites) != 1 {
		t.Fatalf("export = %+v", ex)
	}
	// Into an empty manager: the playlist loads, favourites carry over.
	ex.Sources = append(ex.Sources, Source{ID: "../evil", URL: m3u}, Source{ID: "x"})
	m2 := NewManager(filepath.Join(dir, "b"))
	m2.ImportState(ex)
	st := m2.Snapshot()
	if len(st.Sources) != 2 || st.Sources[0].ID != src.ID || !validID(st.Sources[1].ID) || st.Favorites[0] != chs[1].ID {
		t.Fatalf("import = %+v", st)
	}
	for i := 0; i < 100 && len(m2.Channels()) < 4; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if len(m2.Channels()) != 4 {
		t.Fatalf("channels after import = %d", len(m2.Channels()))
	}
	// Importing nothing drops the sources and their caches.
	m2.ImportState(State{})
	if st := m2.Snapshot(); len(st.Sources) != 0 {
		t.Fatalf("after empty import = %+v", st)
	}
	if _, err := os.Stat(m2.cachePath(src.ID, "playlist")); !os.IsNotExist(err) {
		t.Fatal("cache kept")
	}
}
