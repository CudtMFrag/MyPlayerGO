package subfind

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

	list, err := Search(context.Background(), "剧名 S01E02", Film{File: "Show.S01E02.1080p.WEB-GRP.mkv", Season: 1, Episode: 2, DurationSec: 3000})
	if err != nil || asked != "剧名 S01E02" {
		t.Fatalf("asked %q: %v", asked, err)
	}
	var ids []string
	for _, r := range list {
		ids = append(ids, r.ID)
	}
	if len(ids) != 3 || ids[0] != "good" || ids[1] != "html" || ids[2] != "far" {
		t.Fatalf("order %v", ids)
	}
	if !list[0].Best || list[2].Best || list[0].Lang != "zh-Hans" || list[1].Lang != "zh-Hant" {
		t.Errorf("%+v", list)
	}
	if _, err := Fetch(context.Background(), list[0]); err != nil {
		t.Error(err)
	}
	if _, err := Fetch(context.Background(), list[1]); err != ErrNotSubtitle {
		t.Errorf("a web page was taken for a subtitle: %v", err)
	}
}
