package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A server that stops sending mid-file: the download gives up after the
// idle timeout (keeping what it got for the retry) instead of hanging.
func TestDownloadStalledServer(t *testing.T) {
	old := idleTimeout
	idleTimeout = 200 * time.Millisecond
	defer func() { idleTimeout = old }()
	release := make(chan struct{})
	defer close(release)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000")
		_, _ = w.Write([]byte(strings.Repeat("x", 100)))
		w.(http.Flusher).Flush()
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	dst := filepath.Join(t.TempDir(), "setup.exe")
	start := time.Now()
	err := Download(context.Background(), &http.Client{}, srv.URL, dst, 1000, strings.Repeat("0", 64), nil)
	if err == nil {
		t.Fatal("a stalled download should fail")
	}
	if d := time.Since(start); d > 3*time.Second {
		t.Fatalf("gave up after %v", d)
	}
	if fi, err := os.Stat(dst + ".part"); err != nil || fi.Size() != 100 {
		t.Fatalf("the part should keep the 100 bytes received: %v %v", fi, err)
	}
}
