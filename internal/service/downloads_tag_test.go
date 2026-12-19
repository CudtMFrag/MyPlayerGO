package service

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A resume sends the version it has (If-Range); a server whose file changed
// answers with the whole new file, which replaces the old part.
func TestFetchHTTPResumeAfterFileChanged(t *testing.T) {
	body := strings.Repeat("B", 10)
	var gotIfRange string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotIfRange = r.Header.Get("If-Range")
		w.Header().Set("ETag", `"v2"`)
		// The stored tag names v1: per RFC 9110 the server sends it all.
		w.Header().Set("Content-Length", "10")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	partial := filepath.Join(t.TempDir(), "a.mkv"+dlPartSuffix)
	if err := os.WriteFile(partial, []byte("AAAA"), 0o644); err != nil {
		t.Fatal(err)
	}
	writePartialTag(partial, `"v1"`)
	d := &downloads{}
	n, err := d.fetchHTTP(context.Background(), srv.Client(), srv.URL, func(*http.Request) {}, partial, 10, nil, func(int64, int64) error { return nil })
	if err != nil || n != 10 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if gotIfRange != `"v1"` {
		t.Errorf("If-Range = %q", gotIfRange)
	}
	if b, _ := os.ReadFile(partial); string(b) != body {
		t.Errorf("part holds %q, want the new file only", b)
	}
	if readPartialTag(partial) != `"v2"` {
		t.Errorf("tag = %q", readPartialTag(partial))
	}
}
