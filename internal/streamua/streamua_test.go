package streamua

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTransport(t *testing.T) {
	var got []string
	mux := http.NewServeMux()
	mux.HandleFunc("/a", func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.UserAgent())
		http.Redirect(w, r, "/b", http.StatusFound)
	})
	mux.HandleFunc("/b", func(w http.ResponseWriter, r *http.Request) { got = append(got, r.UserAgent()) })
	s := httptest.NewServer(mux)
	defer s.Close()
	get := func(c *http.Client, own string) {
		req, _ := http.NewRequest("GET", s.URL+"/a", nil)
		if own != "" {
			req.Header.Set("User-Agent", own)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	get(&http.Client{Transport: Transport{UA: "Fixed/1"}}, "")
	get(&http.Client{Transport: Transport{UA: "Fixed/1"}}, "Own/1")
	Note(s.URL+"/a", "Noted/1")
	get(&http.Client{Transport: Transport{}}, "")
	want := []string{"Fixed/1", "Fixed/1", "Own/1", "Own/1", "Noted/1", "Noted/1"}
	if len(got) != len(want) {
		t.Fatalf("got %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("request %d asked as %q, want %q", i, got[i], want[i])
		}
	}
}

func TestFor(t *testing.T) {
	SetLookup(func(u string) string { return "Srv/1" })
	defer SetLookup(nil)
	if For(`D:\film.mkv`) != "" || For("smb://nas/film.mkv") != "" {
		t.Error("only http addresses have a User-Agent")
	}
	if For("https://nas/film.mkv") != "Srv/1" {
		t.Error("the server's User-Agent is not used")
	}
	if Clean(" A/1\r\nX: y ") != "A/1  X: y" {
		t.Errorf("Clean = %q", Clean(" A/1\r\nX: y "))
	}
}
