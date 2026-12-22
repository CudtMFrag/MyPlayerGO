package subfind

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSearch(t *testing.T) {
	type d = map[string]any
	var asked string
	mux := http.NewServeMux()
	s := httptest.NewServer(mux)
	defer s.Close()
	mux.HandleFunc("/q", func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query().Get("name")
		_ = json.NewEncoder(w).Encode(d{"code": 0, "data": []d{
			{"gcid": "far", "url": s.URL + "/s", "ext": "srt", "name": "Show.S01E02.720p.srt", "duration": 1500000, "languages": []string{"简体"}},
			{"gcid": "other", "url": s.URL + "/s", "ext": "srt", "name": "Show.S01E03.1080p.WEB-GRP.srt", "duration": 2900000, "languages": []string{"简体"}},
			{"gcid": "good", "url": s.URL + "/s", "ext": "ass", "name": "Show.S01E02.1080p.WEB-GRP.chs.ass", "duration": 2900000, "languages": []string{"简体"}},
			{"gcid": "good", "url": s.URL + "/s", "ext": "ass", "name": "the same again", "duration": 2900000},
			{"gcid": "pic", "url": s.URL + "/s", "ext": "sup", "name": "Show.S01E02.sup"},
			{"gcid": "html", "url": s.URL + "/html", "ext": "srt", "name": "Show.S01E02.cht.srt", "duration": 2890000, "languages": []string{"简体"}},
		}})
	})
	mux.HandleFunc("/s", func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("1\n00:00:01,000 --> 00:00:02,000\nhi\n"))
	})
	mux.HandleFunc("/html", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>gone</html>")) })
	old := Endpoint
	Endpoint = s.URL + "/q"
	defer func() { Endpoint = old }()

	list, err := Search(context.Background(), Xunlei, "", Query{Text: "剧名 S01E02"}, Film{File: "Show.S01E02.1080p.WEB-GRP.mkv", Season: 1, Episode: 2, DurationSec: 3000})
	if err != nil || asked != "剧名 S01E02" {
		t.Fatalf("asked %q: %v", asked, err)
	}
	var ids []string
	for _, r := range list {
		ids = append(ids, strings.TrimPrefix(r.ID, "xunlei:"))
	}
	if len(ids) != 3 || ids[0] != "good" || ids[1] != "html" || ids[2] != "far" {
		t.Fatalf("order %v", ids)
	}
	if !list[0].Best || list[2].Best || list[0].Lang != "zh-Hans" || list[1].Lang != "zh-Hant" {
		t.Errorf("%+v", list)
	}
	if _, _, err := Fetch(context.Background(), list[0]); err != nil {
		t.Error(err)
	}
	if _, _, err := Fetch(context.Background(), list[1]); err != ErrNotSubtitle {
		t.Errorf("a web page was taken for a subtitle: %v", err)
	}
}

func TestAssrt(t *testing.T) {
	mux := http.NewServeMux()
	s := httptest.NewServer(mux)
	defer s.Close()
	auth := func(w http.ResponseWriter, r *http.Request) bool {
		if r.Header.Get("Authorization") != "Bearer key" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(`{"status":20001,"errmsg":"invalid token"}`))
			return false
		}
		return true
	}
	mux.HandleFunc("/v1/sub/search", func(w http.ResponseWriter, r *http.Request) {
		if auth(w, r) {
			_, _ = w.Write([]byte(`{"status":0,"sub":{"subs":[{"id":602333,"native_name":"剧名","videoname":"Show.S01E01-E03.WEB-GRP","subtype":"Subrip(srt)","lang":{"desc":"简 英","langlist":{"langchs":true,"langeng":true}}}]}}`))
		}
	})
	mux.HandleFunc("/v1/sub/detail", func(w http.ResponseWriter, r *http.Request) {
		if auth(w, r) {
			_, _ = w.Write([]byte(strings.ReplaceAll(`{"status":0,"sub":{"subs":[{"id":602333,"filename":"all.rar","url":"@/rar","filelist":[{"url":"@/1","f":"Show.S01E01.chs.srt"},{"url":"@/2t","f":"Show.S01E02.cht.srt"},{"url":"@/2","f":"Show.S01E02.chs.srt"},{"url":"@/x","f":"Show.S01E02.chs.idx"}]}]}}`, "@", s.URL)))
		}
	})
	got := ""
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Path
		_, _ = w.Write([]byte("00:00:01,000 --> 00:00:02,000"))
	})
	old := AssrtAPI
	AssrtAPI = s.URL
	defer func() { AssrtAPI = old }()
	f := Film{Season: 1, Episode: 2}
	if _, err := Search(context.Background(), Assrt, "bad", Query{Text: "剧名"}, f); !errors.Is(err, ErrKey) {
		t.Errorf("a refused key: %v", err)
	}
	if _, err := Search(context.Background(), Assrt, "", Query{Text: "剧名"}, f); !errors.Is(err, ErrNoKey) {
		t.Errorf("no key: %v", err)
	}
	l, err := Search(context.Background(), Assrt, "key", Query{Text: "剧名"}, f)
	if err != nil || len(l) != 1 || l[0].Lang != "zh-Hans" {
		t.Fatalf("%+v %v", l, err)
	}
	r, _, err := Fetch(context.Background(), l[0])
	if err != nil || got != "/2" || r.Ext != "srt" {
		t.Errorf("took %s as %s: %v", got, r.Ext, err)
	}
}

func TestOpenSubtitles(t *testing.T) {
	mux := http.NewServeMux()
	s := httptest.NewServer(mux)
	defer s.Close()
	query, left := "", true
	mux.HandleFunc("/subtitles", func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		if r.Header.Get("Api-Key") != "key" || !strings.HasPrefix(r.UserAgent(), "MyPlayerGO") {
			w.WriteHeader(403)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"attributes":{"language":"en","release":"Show.S01E02.WEB-GRP","files":[{"file_id":11,"file_name":"a"}]}},{"attributes":{"language":"zh-CN","release":"Show.S01E02.WEB-GRP","files":[{"file_id":12}]}},{"attributes":{"language":"zh-CN","release":"none","files":[]}}]}`))
	})
	mux.HandleFunc("/download", func(w http.ResponseWriter, r *http.Request) {
		if !left {
			w.WriteHeader(406)
			return
		}
		var b struct {
			ID int `json:"file_id"`
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		if b.ID != 12 {
			t.Errorf("asked for %d", b.ID)
		}
		_, _ = w.Write([]byte(`{"link":"` + s.URL + `/f","remaining":4}`))
	})
	mux.HandleFunc("/f", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("1 --> 2")) })
	old := OpenSubAPI
	OpenSubAPI = s.URL
	defer func() { OpenSubAPI = old }()
	l, err := Search(context.Background(), OpenSub, "key", Query{Text: "剧名 S01E02", Title: "Show"}, Film{Season: 1, Episode: 2})
	if err != nil || len(l) != 2 || l[0].Lang != "zh-Hans" {
		t.Fatalf("%+v %v", l, err)
	}
	if query != "episode_number=2&languages=en%2Czh-cn%2Czh-tw&query=show&season_number=1" {
		t.Errorf("query %s", query)
	}
	if _, _, err := Fetch(context.Background(), l[0]); err != nil {
		t.Error(err)
	}
	left = false
	if _, _, err := Fetch(context.Background(), l[0]); !errors.Is(err, ErrQuota) {
		t.Errorf("no downloads left: %v", err)
	}
	if _, err := Search(context.Background(), OpenSub, "bad", Query{Text: "x"}, Film{}); !errors.Is(err, ErrKey) {
		t.Errorf("a refused key: %v", err)
	}
}
