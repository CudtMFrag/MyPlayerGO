package vfs

import (
	"bytes"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type davRec struct {
	mu     sync.Mutex
	ranges []string
}

func (d *davRec) add(s string) { d.mu.Lock(); d.ranges = append(d.ranges, s); d.mu.Unlock() }
func (d *davRec) list() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.ranges...)
}

func davTestData(n int) []byte {
	b := make([]byte, n)
	rand.New(rand.NewSource(1)).Read(b)
	return b
}

// davGet asks the gateway handler (through a real loopback server) for rng.
func davGet(t *testing.T, upstream string, rng string) (*http.Response, []byte) {
	t.Helper()
	srv := serverFor("WebDAV", upstream)
	gw := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !serveDAVChunked(w, r, srv, upstream+"/f.mp4") {
			w.WriteHeader(599) // not taken: the caller would proxy it whole
		}
	}))
	t.Cleanup(gw.Close)
	req, _ := http.NewRequest("GET", gw.URL, nil)
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	return resp, body
}

// An open range is answered whole, from growing bounded ranges of the
// server, so a seek that reads a few KB costs the server 256 KB.
func TestDAVChunkedOpenRange(t *testing.T) {
	data := davTestData(30 << 20)
	rec := &davRec{}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec.add(r.Header.Get("Range"))
		http.ServeContent(w, r, "f.mp4", time.Unix(1700000000, 0), bytes.NewReader(data))
	}))
	defer ts.Close()

	resp, body := davGet(t, ts.URL, "bytes=100-")
	if resp.StatusCode != 206 || !bytes.Equal(body, data[100:]) {
		t.Fatalf("status %d, %d bytes, equal %v", resp.StatusCode, len(body), bytes.Equal(body, data[100:]))
	}
	if cr := resp.Header.Get("Content-Range"); cr != "bytes 100-"+strconv.Itoa(len(data)-1)+"/"+strconv.Itoa(len(data)) {
		t.Errorf("Content-Range %q", cr)
	}
	got := rec.list()
	want := []string{"bytes=100-262243", "bytes=262244-1310819", "bytes=1310820-31457279"}
	if len(got) != len(want) {
		t.Fatalf("server ranges %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("range %d: %q, want %q", i, got[i], want[i])
		}
	}

	// A closed range is kept to its end.
	resp, body = davGet(t, ts.URL, "bytes=1000-2000999")
	if resp.StatusCode != 206 || !bytes.Equal(body, data[1000:2001000]) {
		t.Fatalf("closed range: %d, %d bytes", resp.StatusCode, len(body))
	}
}

// What doesn't fit is left to the plain proxy, with nothing written: no
// range, several ranges, a small range, a server that ignores ranges.
func TestDAVChunkedDeclines(t *testing.T) {
	data := davTestData(2 << 20)
	ranges := true
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !ranges {
			_, _ = w.Write(data)
			return
		}
		http.ServeContent(w, r, "f.mp4", time.Unix(1700000000, 0), bytes.NewReader(data))
	}))
	defer ts.Close()
	for _, rng := range []string{"", "bytes=0-10,20-30", "bytes=0-1000", "bytes=-500"} {
		if resp, _ := davGet(t, ts.URL, rng); resp.StatusCode != 599 {
			t.Errorf("%q taken: %d", rng, resp.StatusCode)
		}
	}
	ranges = false
	if resp, _ := davGet(t, ts.URL, "bytes=0-"); resp.StatusCode != 599 {
		t.Errorf("a server without ranges was taken: %d", resp.StatusCode)
	}
}

// A range the server drops halfway is asked for again from where it
// stopped: the player gets every byte (a cut would read as the end).
func TestDAVChunkedResumesDroppedRange(t *testing.T) {
	data := davTestData(3 << 20)
	var n atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if n.Add(1) == 2 { // the second range: headers, some bytes, then gone
			s, e, _ := parseOneRange(r.Header.Get("Range"))
			w.Header().Set("Content-Range", "bytes "+strconv.FormatInt(s, 10)+"-"+strconv.FormatInt(e, 10)+"/"+strconv.Itoa(len(data)))
			w.Header().Set("Content-Length", strconv.FormatInt(e-s+1, 10))
			w.WriteHeader(206)
			_, _ = w.Write(data[s : s+1000])
			w.(http.Flusher).Flush()
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		http.ServeContent(w, r, "f.mp4", time.Unix(1700000000, 0), bytes.NewReader(data))
	}))
	defer ts.Close()
	resp, body := davGet(t, ts.URL, "bytes=0-")
	if resp.StatusCode != 206 || !bytes.Equal(body, data) {
		t.Fatalf("status %d, %d of %d bytes", resp.StatusCode, len(body), len(data))
	}
	if n.Load() < 4 {
		t.Errorf("only %d requests: the dropped range wasn't asked for again", n.Load())
	}
}

// A server that drops the long last range again and again, each time after
// some of it (a pause longer than it waits), still gives the whole file.
func TestDAVChunkedOutlastsManyDrops(t *testing.T) {
	data := davTestData(4 << 20)
	var n atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s, e, _ := parseOneRange(r.Header.Get("Range"))
		if n.Add(1) > 2 && e-s+1 > 600<<10 {
			w.Header().Set("Content-Range", "bytes "+strconv.FormatInt(s, 10)+"-"+strconv.FormatInt(e, 10)+"/"+strconv.Itoa(len(data)))
			w.Header().Set("Content-Length", strconv.FormatInt(e-s+1, 10))
			w.WriteHeader(206)
			_, _ = w.Write(data[s : s+(500<<10)])
			w.(http.Flusher).Flush()
			conn, _, _ := w.(http.Hijacker).Hijack()
			conn.Close()
			return
		}
		http.ServeContent(w, r, "f.mp4", time.Unix(1700000000, 0), bytes.NewReader(data))
	}))
	defer ts.Close()
	resp, body := davGet(t, ts.URL, "bytes=0-")
	if resp.StatusCode != 206 || !bytes.Equal(body, data) {
		t.Fatalf("status %d, %d of %d bytes", resp.StatusCode, len(body), len(data))
	}
	if n.Load() < 2+davChunkTries+1 {
		t.Errorf("only %d requests: too few drops to prove it", n.Load())
	}
}

// A file that changes on the server between ranges ends the answer rather
// than splicing two versions (If-Range gets the whole new file).
func TestDAVChunkedStopsWhenFileChanges(t *testing.T) {
	data := davTestData(3 << 20)
	var n atomic.Int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mod := time.Unix(1700000000, 0)
		if n.Add(1) > 1 {
			mod = mod.Add(time.Hour)
		}
		http.ServeContent(w, r, "f.mp4", mod, bytes.NewReader(data))
	}))
	defer ts.Close()
	_, body := davGet(t, ts.URL, "bytes=0-")
	if len(body) != int(davChunkSteps[0]) {
		t.Errorf("%d bytes, want only the first range (%d)", len(body), davChunkSteps[0])
	}
}
