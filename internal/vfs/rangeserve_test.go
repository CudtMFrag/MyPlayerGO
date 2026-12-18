package vfs

import (
	"bytes"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

type countingReaderAt struct {
	data  []byte
	reads atomic.Int64
}

func (c *countingReaderAt) ReadAt(p []byte, off int64) (int, error) {
	c.reads.Add(1)
	if off >= int64(len(c.data)) {
		return 0, io.EOF
	}
	n := copy(p, c.data[off:])
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// Ranged responses through the block cache carry exactly the asked bytes,
// and a file read back and forth (mpv seeking between interleaved audio and
// video) reads each block from the source once.
func TestServeRangesCached(t *testing.T) {
	data := make([]byte, 5*chunkSize+12345)
	rand.New(rand.NewSource(1)).Read(data)
	src := &countingReaderAt{data: data}
	br := blockReader{file: "test\x00rangeserve", src: src, size: int64(len(data))}
	defer dropCachedFile(br.file)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveRanges(w, r, "x.mp4", br.size, br, 8)
	}))
	defer ts.Close()
	get := func(rng string) []byte {
		req, _ := http.NewRequest("GET", ts.URL, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	if b := get(""); !bytes.Equal(b, data) {
		t.Fatalf("full body: got %d bytes", len(b))
	}
	full := src.reads.Load()
	r := rand.New(rand.NewSource(2))
	for i := 0; i < 200; i++ {
		s := r.Int63n(int64(len(data)))
		e := s + r.Int63n(3*chunkSize)
		if e >= int64(len(data)) {
			e = int64(len(data)) - 1
		}
		if b := get(fmt.Sprintf("bytes=%d-%d", s, e)); !bytes.Equal(b, data[s:e+1]) {
			t.Fatalf("range %d-%d: wrong body (%d bytes)", s, e, len(b))
		}
	}
	if b := get(fmt.Sprintf("bytes=-%d", 1000)); !bytes.Equal(b, data[len(data)-1000:]) {
		t.Fatal("suffix range")
	}
	if extra := src.reads.Load() - full; extra != 0 {
		t.Fatalf("cached blocks were read again %d times", extra)
	}
}

// A file bigger than the cache, read by many requests at once: evicted
// blocks' buffers are reused, and no reader may see another block's bytes.
func TestBlockCacheEvictionConcurrent(t *testing.T) {
	data := make([]byte, blockCacheBytes+9*chunkSize+777)
	rand.New(rand.NewSource(3)).Read(data)
	br := blockReader{file: "test\x00evict", src: &countingReaderAt{data: data}, size: int64(len(data))}
	defer dropCachedFile(br.file)
	errs := make(chan error, 8)
	for g := 0; g < 8; g++ {
		go func(seed int64) {
			r := rand.New(rand.NewSource(seed))
			buf := make([]byte, 3*chunkSize)
			for i := 0; i < 150; i++ {
				off := r.Int63n(int64(len(data)))
				n := 1 + r.Intn(len(buf))
				got, err := br.ReadAt(buf[:n], off)
				if err != nil && err != io.EOF {
					errs <- err
					return
				}
				if !bytes.Equal(buf[:got], data[off:off+int64(got)]) {
					errs <- fmt.Errorf("wrong bytes at %d (+%d)", off, got)
					return
				}
			}
			errs <- nil
		}(int64(10 + g))
	}
	for g := 0; g < 8; g++ {
		if err := <-errs; err != nil {
			t.Fatal(err)
		}
	}
}
