package vfs

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A file a server hands out by ranges reads like a local one, through the
// block cache, with the server's login sent to it and to no one else.
func TestHTTPImage(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 1<<17) // 2 MiB: two cache blocks
	var gets atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "bob" || p != "pw" {
			w.WriteHeader(401)
			return
		}
		gets.Add(1)
		http.ServeContent(w, r, "disc.iso", time.Unix(1700000000, 0), bytes.NewReader(data))
	}))
	defer ts.Close()
	srv := serverFor("WebDAV", ts.URL)
	srv.Username, srv.Password = "bob", "pw"

	ra, size, mod, err := openHTTPImage(srv, ts.URL+"/disc.iso")
	if err != nil || size != int64(len(data)) || mod.Unix() != 1700000000 {
		t.Fatalf("open: %v %d %v", err, size, mod)
	}
	buf := make([]byte, 40)
	if n, err := ra.ReadAt(buf, 1<<20-20); n != 40 || err != nil || !bytes.Equal(buf, data[1<<20-20:1<<20+20]) {
		t.Fatalf("read across blocks: %d %v", n, err)
	}
	before := gets.Load()
	if _, err := ra.ReadAt(buf, 100); err != nil {
		t.Fatal(err)
	}
	if gets.Load() != before {
		t.Error("a cached block was read again")
	}
	if n, _ := ra.ReadAt(buf, size-10); n != 10 {
		t.Errorf("tail: %d", n)
	}

	// Another server's address: refused before anything is sent.
	if _, _, _, err := openHTTPImage(srv, strings.Replace(ts.URL, "127.0.0.1", "localhost", 1)+"/disc.iso"); err == nil {
		t.Error("opened an address of another server")
	}
}

// A server that ignores ranges can't serve disc images (every read would
// download the whole file).
func TestHTTPImageNeedsRanges(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("whole file"))
	}))
	defer ts.Close()
	if _, _, _, err := openHTTPImage(serverFor("WebDAV", ts.URL), ts.URL+"/x.iso"); err == nil {
		t.Fatal("accepted a server without ranges")
	}
}

func TestMediaServerDiscSource(t *testing.T) {
	cases := []struct {
		vt, path string
		want     bool
	}{
		{"Iso", "/media/x.iso", true},
		{"BluRay", "/media/Disc", true},
		{"VideoFile", "/media/x - 2160p.ISO", true},
		{"VideoFile", "/media/x.mkv", false},
	}
	for _, c := range cases {
		if got := mbDiscSource(c.vt, c.path); got != c.want {
			t.Errorf("%s %s: %v", c.vt, c.path, got)
		}
	}
}
