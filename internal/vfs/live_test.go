//go:build live

package vfs

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// go test -tags live -run TestLive -v ./internal/vfs
// with MPG_STATE pointing at a state.json. Credentials are never printed.
func TestLive(t *testing.T) {
	raw, err := os.ReadFile(os.Getenv("MPG_STATE"))
	if err != nil {
		t.Skip("MPG_STATE not set")
	}
	var st store.State
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	for _, srv := range st.Servers {
		migrateServer(&srv)
		t.Logf("server %q protocol=%s host=%s port=%d path=%q display=%s", srv.Name, srv.Protocol, srv.Host, srv.Port, srv.Path, srv.Address)
		r := TestServer(srv)
		t.Logf("  test: ok=%v %dms %s | %s shares=%v", r.OK, r.LatencyMs, r.Message, r.Detail, r.Shares)
		if len(r.Shares) > 0 && srv.Path == "" {
			srv.Path = r.Shares[0]
			t.Logf("  browsing first share %q", srv.Path)
		}
		start := time.Now()
		l, err := ListDir(srv, "http://127.0.0.1:1", "/")
		if err != nil {
			t.Logf("  list: error %v", err)
			continue
		}
		t.Logf("  list %s: %d entries in %v", l.Path, len(l.Entries), time.Since(start))
		for i, e := range l.Entries {
			if i >= 12 {
				break
			}
			t.Logf("    [%s] %s", e.Kind, e.Name)
		}
		// Throughput: read 64 MiB of the first video found within 3 levels.
		var find func(p string, depth int) *Entry
		find = func(p string, depth int) *Entry {
			l, err := ListDir(srv, "http://127.0.0.1:1", p)
			if err != nil {
				return nil
			}
			for _, e := range l.Entries {
				if e.Media != nil && e.Size > 64<<20 {
					return &e
				}
			}
			if depth >= 3 {
				return nil
			}
			for _, e := range l.Entries {
				if e.Kind == "folder" || e.Kind == "share" {
					if f := find(e.Path, depth+1); f != nil {
						return f
					}
				}
			}
			return nil
		}
		if srv.Protocol != "SMB" {
			continue
		}
		v := find("/", 0)
		if v == nil {
			t.Logf("  no large video found for throughput test")
			continue
		}
		share, rel := smbLocate(srv, v.Path)
		f, err := OpenSMBFile(srv, share+"/"+rel)
		if err != nil {
			t.Logf("  open: %v", err)
			continue
		}
		for _, workers := range []int{1, 8} {
			start = time.Now()
			buf := make([]byte, 64<<20)
			done := make(chan struct{})
			// emulate copyParallel's read pattern
			sem := make(chan struct{}, workers)
			for off := 0; off < len(buf); off += chunkSize {
				sem <- struct{}{}
				go func(off int) {
					_, _ = f.f.ReadAt(buf[off:off+chunkSize], int64(off))
					<-sem
				}(off)
			}
			for i := 0; i < workers; i++ {
				sem <- struct{}{}
			}
			close(done)
			el := time.Since(start)
			t.Logf("  read 64 MiB with %d workers: %v (%.1f MB/s)", workers, el, 64/el.Seconds())
		}
		f.f.Close()
	}
}
