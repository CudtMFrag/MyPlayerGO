//go:build live

package vfs

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// go test -tags live -run TestLiveSMB -v ./internal/vfs with MPG_STATE (a
// state.json), MPG_SMB_HOST (the server's host) and MPG_SMB_FILE (share/path):
// reconnecting under a stream, and one file's layout and throughput.
// Credentials are never printed.
func liveSMBServer(t *testing.T) store.MountServer {
	raw, err := os.ReadFile(os.Getenv("MPG_STATE"))
	if err != nil {
		t.Skip("MPG_STATE not set")
	}
	var st store.State
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	host := os.Getenv("MPG_SMB_HOST")
	for _, srv := range st.Servers {
		migrateServer(&srv)
		if srv.Protocol == "SMB" && EndpointOf(srv).Host == host {
			return srv
		}
	}
	t.Skip("no SMB server for host")
	return store.MountServer{}
}

// The session dies under a stream (NAS reboot, reaper, Wi-Fi): reads go on
// after a reopen instead of failing.
func TestLiveSMBReconnect(t *testing.T) {
	srv := liveSMBServer(t)
	h, err := AcquireSMBHandle(srv, os.Getenv("MPG_SMB_FILE"))
	if err != nil {
		t.Fatal(err)
	}
	defer h.Release()
	buf := make([]byte, 3*chunkSize)
	if _, err := h.ReadAt(buf, 0); err != nil {
		t.Fatal(err)
	}
	ref := append([]byte(nil), buf...)
	o, _ := h.current()
	_ = o.conn.tcp.Close() // the connection drops
	start := time.Now()
	n, err := h.ReadAt(buf, 0)
	t.Logf("after drop: n=%d err=%v in %v", n, err, time.Since(start))
	if err != nil || string(buf[:n]) != string(ref) {
		t.Fatal("read after reconnect failed or differs")
	}
	o2, _ := h.current()
	if o2 == o {
		t.Fatal("not reopened")
	}
}

func TestLiveSMBPerf(t *testing.T) {
	srv := liveSMBServer(t)
	file := os.Getenv("MPG_SMB_FILE")
	f, err := OpenSMBFile(srv, file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.f.Close()
	t.Logf("size %d", f.size)

	// MP4 top-level boxes.
	var off int64
	hdr := make([]byte, 16)
	for off < f.size {
		if _, err := f.f.ReadAt(hdr, off); err != nil && err != io.EOF {
			t.Fatal(err)
		}
		sz := int64(binary.BigEndian.Uint32(hdr))
		typ := string(hdr[4:8])
		if sz == 1 {
			sz = int64(binary.BigEndian.Uint64(hdr[8:]))
		} else if sz == 0 {
			sz = f.size - off
		}
		t.Logf("box %s at %d size %d", typ, off, sz)
		if sz < 8 {
			break
		}
		off += sz
	}

	// Short reads: 1 MiB reads across the file.
	short := 0
	buf := make([]byte, chunkSize)
	start := time.Now()
	for o := int64(0); o < f.size; o += chunkSize {
		want := min(int64(chunkSize), f.size-o)
		n, err := f.f.ReadAt(buf[:want], o)
		if int64(n) != want {
			short++
			t.Logf("short read at %d: %d of %d err=%v", o, n, want, err)
		}
	}
	el := time.Since(start)
	t.Logf("sequential 1 worker: %.1f MB/s, %d short reads", float64(f.size)/1e6/el.Seconds(), short)

	for _, workers := range []int{1, 4, 8, 16} {
		start := time.Now()
		var wg sync.WaitGroup
		sem := make(chan struct{}, workers)
		var mu sync.Mutex
		shortN := 0
		for o := int64(0); o < f.size; o += chunkSize {
			sem <- struct{}{}
			wg.Add(1)
			go func(o int64) {
				defer wg.Done()
				defer func() { <-sem }()
				b := make([]byte, min(int64(chunkSize), f.size-o))
				n, _ := f.f.ReadAt(b, o)
				if n != len(b) {
					mu.Lock()
					shortN++
					mu.Unlock()
				}
			}(o)
		}
		wg.Wait()
		el := time.Since(start)
		t.Logf("parallel %2d workers: %.1f MB/s short=%d", workers, float64(f.size)/1e6/el.Seconds(), shortN)
	}

	// Through the HTTP range server, like mpv.
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g, err := OpenSMBFile(srv, file)
		if err != nil {
			http.Error(w, err.Error(), 502)
			return
		}
		defer g.f.Close()
		serveRanges(w, r, "x.mp4", g.size, g.f, 8)
	}))
	defer ts.Close()
	for _, rng := range []string{"", fmt.Sprintf("bytes=%d-", f.size-200000), fmt.Sprintf("bytes=%d-", f.size/2)} {
		req, _ := http.NewRequest("GET", ts.URL, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		start := time.Now()
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		n, err := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		t.Logf("http %q: %d %s len=%s got=%d err=%v %.1f MB/s", rng, resp.StatusCode, resp.Header.Get("Content-Range"), resp.Header.Get("Content-Length"), n, err, float64(n)/1e6/time.Since(start).Seconds())
	}
}
