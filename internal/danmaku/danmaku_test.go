package danmaku

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCleanServer(t *testing.T) {
	for in, want := range map[string]string{
		"nas:9321/tok/":                   "http://nas:9321/tok",
		" https://x.workers.dev/api/v2 ":  "https://x.workers.dev",
		"http://nas:9321/tok/api/v2/?a=1": "http://nas:9321/tok",
		"":                                "",
		"ftp://x":                         "",
	} {
		if got := CleanServer(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

func TestClient(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/tok/api/v2/match", func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		if b["fileName"] != "剧 S01E02" {
			_, _ = w.Write([]byte(`{"isMatched":false,"matches":[]}`))
			return
		}
		_, _ = w.Write([]byte(`{"isMatched":true,"matches":[{"episodeId":10002,"animeId":7,"animeTitle":"剧(2024)","episodeTitle":"【qq】 第2集","shift":0}]}`))
	})
	mux.HandleFunc("/tok/api/v2/search/anime", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"success":true,"animes":[{"animeId":7,"bangumiId":"7","animeTitle":"剧(2024)","typeDescription":"电视剧","episodeCount":2}]}`))
	})
	mux.HandleFunc("/tok/api/v2/bangumi/7", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"bangumi":{"episodes":[{"episodeId":10001,"episodeTitle":"【qq】 第1集","episodeNumber":"1"},{"episodeId":10002,"episodeTitle":"【qq】 第2集","episodeNumber":"2"}]}}`))
	})
	mux.HandleFunc("/tok/api/v2/comment/10002", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"count":5,"comments":[{"cid":1,"p":"9.5,1,16777215,[qq]","m":"后"},{"cid":2,"p":"1.234,5,255,[qq]","m":" 先\n"},{"cid":3,"p":"2,4,25,65280,1751533608,0,u,1","m":"底"},{"cid":4,"p":"3,7,1,[qq]","m":"脚本"},{"cid":5,"p":"x,1,1,a","m":"坏"}]}`))
	})
	mux.HandleFunc("/tok/api/v2/comment/9", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) })
	s := httptest.NewServer(mux)
	defer s.Close()
	c := Client{Base: s.URL + "/tok/api/v2/"}
	ctx := context.Background()

	m, err := c.MatchFile(ctx, "剧 S01E02", 2700)
	if err != nil || m == nil || m.EpisodeID != 10002 || m.Anime != "剧(2024)" {
		t.Fatalf("match %+v %v", m, err)
	}
	if m, err := c.MatchFile(ctx, "别的", 0); err != nil || m != nil {
		t.Errorf("no match: %+v %v", m, err)
	}
	l, err := c.Search(ctx, "剧")
	if err != nil || len(l) != 1 || l[0].Bangumi != "7" || l[0].Episodes != 2 {
		t.Fatalf("search %+v %v", l, err)
	}
	eps, err := c.EpisodesOf(ctx, "7")
	if err != nil || len(eps) != 2 {
		t.Fatalf("episodes %+v %v", eps, err)
	}
	if e := PickEpisode(eps, "", 2); e == nil || e.ID != 10002 {
		t.Errorf("episode 2: %+v", e)
	}
	if PickEpisode(eps, "", 3) != nil || PickEpisode(eps, "", 0) != nil {
		t.Error("picked an episode that isn't it")
	}
	cs, err := c.Comments(ctx, 10002)
	if err != nil || len(cs) != 3 {
		t.Fatalf("comments %+v %v", cs, err)
	}
	if cs[0] != (Comment{T: 1.23, M: 5, C: 255, S: "先"}) || cs[1].C != 65280 || cs[1].M != 4 || cs[2].S != "后" {
		t.Errorf("comments %+v", cs)
	}
	if _, err := c.Comments(ctx, 9); !errors.Is(err, ErrBusy) {
		t.Errorf("429: %v", err)
	}
	if _, err := c.Comments(ctx, 404); !errors.Is(err, ErrNotFound) {
		t.Errorf("404: %v", err)
	}
	s.Close()
	if _, err := c.Search(ctx, "剧"); err == nil || strings.Contains(err.Error(), "tok") {
		t.Errorf("the error tells the token: %v", err)
	}
}

func TestParseXML(t *testing.T) {
	l, err := ParseXML([]byte("<?xml version=\"1.0\" encoding=\"UTF-8\"?><i><chatid>1</chatid><d p=\"5.5,1,25,16777215,1,0,a,1\">b &amp; c\x01</d><d p=\"1,5,25,255,1,0,a,2\">a</d><d p=\"2,8,25,1,1,0,a,3\">code</d></i>"))
	if err != nil || len(l) != 2 || l[0].S != "a" || l[1].S != "b & c" {
		t.Fatalf("%+v %v", l, err)
	}
	if _, err := ParseXML([]byte("no xml at all")); err != nil {
		t.Log(err)
	}
}

func TestEpisodeNumber(t *testing.T) {
	for title, want := range map[string]int{"【bilibili1】 第12话 名字": 12, "EP03": 3, "【qq】 05": 5, "20240101期": 0, "正片": 0} {
		if got := EpisodeNumber(Episode{Title: title}); got != want {
			t.Errorf("%q: %d, want %d", title, got, want)
		}
	}
	if EpisodeNumber(Episode{Title: "正片", Number: "4"}) != 4 {
		t.Error("the server's number isn't used")
	}
}
