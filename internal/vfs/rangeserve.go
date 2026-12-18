package vfs

import (
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
)

// serveRanges answers an HTTP request for a file the gateway reads with
// ReadAt (an SMB file), reading ahead with several requests in flight. A
// network share gives 4K remuxes their full bitrate this way, where one
// small read per round trip would not.
func serveRanges(w http.ResponseWriter, r *http.Request, name string, size int64, src io.ReaderAt, workers int) {
	start, end, partial, ok := parseRange(r.Header.Get("Range"), size)
	if !ok {
		w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", size))
		http.Error(w, "range not satisfiable", http.StatusRequestedRangeNotSatisfiable)
		return
	}
	ct := mime.TypeByExtension(strings.ToLower(path.Ext(name)))
	if ct == "" {
		ct = "application/octet-stream"
	}
	h := w.Header()
	h.Set("Accept-Ranges", "bytes")
	h.Set("Content-Type", ct)
	h.Set("Content-Length", strconv.FormatInt(end-start+1, 10))
	if partial {
		h.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, size))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.WriteHeader(http.StatusOK)
	}
	if r.Method == http.MethodHead || size == 0 {
		return
	}
	copyParallel(w, r, src, start, end+1, workers)
}

func parseRange(hdr string, size int64) (start, end int64, partial, ok bool) {
	if size <= 0 {
		return 0, -1, false, true
	}
	if hdr == "" || !strings.HasPrefix(hdr, "bytes=") {
		return 0, size - 1, false, true
	}
	spec := strings.TrimPrefix(hdr, "bytes=")
	if i := strings.IndexByte(spec, ','); i >= 0 {
		spec = spec[:i] // first range only; mpv asks for one
	}
	a, b, found := strings.Cut(strings.TrimSpace(spec), "-")
	if !found {
		return 0, 0, false, false
	}
	switch {
	case a == "": // suffix: last N bytes
		n, err := strconv.ParseInt(b, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false, false
		}
		if n > size {
			n = size
		}
		return size - n, size - 1, true, true
	default:
		s, err := strconv.ParseInt(a, 10, 64)
		if err != nil || s < 0 || s >= size {
			return 0, 0, false, false
		}
		e := size - 1
		if b != "" {
			if v, err := strconv.ParseInt(b, 10, 64); err == nil && v < e {
				e = v
			}
		}
		if e < s {
			return 0, 0, false, false
		}
		return s, e, true, true
	}
}

const chunkSize = 1 << 20

var chunkPool = sync.Pool{New: func() any { b := make([]byte, chunkSize); return &b }}

type chunkResult struct {
	buf *[]byte
	n   int
	err error
}

// copyParallel writes src[from:to) to w, keeping up to workers chunk reads
// in flight and writing them in order. Chunks are aligned to chunkSize (the
// block cache's blocks), and the read-ahead starts at two chunks and grows
// by one per chunk written: mpv opens a new request for every seek and
// often reads only a few hundred KB of it, and reading all workers' chunks
// up front made each seek wait for (and waste) 8 MB of reads.
func copyParallel(w io.Writer, r *http.Request, src io.ReaderAt, from, to int64, workers int) {
	if workers < 1 {
		workers = 1
	}
	if workers > 16 {
		workers = 16
	}
	ctx := r.Context()
	type job struct {
		off  int64
		size int
		out  chan chunkResult
	}
	jobs := make(chan job, workers)
	order := make(chan chan chunkResult, workers)
	stop := make(chan struct{})
	// Read-ahead tokens: one per chunk that may be scheduled.
	window := make(chan struct{}, workers+1)
	for i := 0; i < min(2, workers); i++ {
		window <- struct{}{}
	}
	grown := min(2, workers)

	// Workers read chunks.
	var wg sync.WaitGroup
	defer func() {
		close(stop)
		wg.Wait() // no read outlives the request (it may own the file)
	}()
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				bp := chunkPool.Get().(*[]byte)
				n, err := src.ReadAt((*bp)[:j.size], j.off)
				if err == io.EOF && n == j.size {
					err = nil
				}
				select {
				case j.out <- chunkResult{buf: bp, n: n, err: err}:
				case <-stop:
					chunkPool.Put(bp)
				}
			}
		}()
	}

	// The scheduler hands out chunks in order.
	go func() {
		defer close(order)
		defer close(jobs)
		for off := from; off < to; {
			size := chunkSize - int(off%chunkSize)
			if rem := to - off; rem < int64(size) {
				size = int(rem)
			}
			select {
			case <-window:
			case <-stop:
				return
			case <-ctx.Done():
				return
			}
			out := make(chan chunkResult, 1)
			jb := job{off: off, size: size, out: out}
			off += int64(size)
			select {
			case jobs <- jb:
			case <-stop:
				return
			case <-ctx.Done():
				return
			}
			select {
			case order <- out:
			case <-stop:
				return
			case <-ctx.Done():
				return
			}
		}
	}()

	flusher, _ := w.(http.Flusher)
	for out := range order {
		var res chunkResult
		select {
		case res = <-out:
		case <-ctx.Done():
			return
		}
		if res.n > 0 {
			if _, err := w.Write((*res.buf)[:res.n]); err != nil {
				chunkPool.Put(res.buf)
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		chunkPool.Put(res.buf)
		if res.err != nil {
			return
		}
		window <- struct{}{}
		if grown < workers {
			grown++
			window <- struct{}{}
		}
	}
}
