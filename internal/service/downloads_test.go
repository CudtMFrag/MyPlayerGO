package service

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// dlTestServer is a small WebDAV share (under /dav) and Jellyfin server
// (/Items/<id>/Download): Range requests, optionally slow, recording the
// Range header of every download request.
type dlTestServer struct {
	*httptest.Server
	mu     sync.Mutex
	files  map[string][]byte // decoded path → content
	ranges []string
	chunk  int
	delay  time.Duration
	status int // forced status for downloads
}

func newDLTestServer(t *testing.T) *dlTestServer {
	t.Helper()
	s := &dlTestServer{files: map[string][]byte{}, chunk: 64 << 10}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	return s
}

func (s *dlTestServer) put(p string, data []byte) {
	s.mu.Lock()
	s.files[p] = data
	s.mu.Unlock()
}

func (s *dlTestServer) port() int {
	_, p, _ := net.SplitHostPort(s.Listener.Addr().String())
	n, _ := strconv.Atoi(p)
	return n
}

func (s *dlTestServer) rangesSeen() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.ranges...)
}

func escapePath(p string) string {
	parts := strings.Split(p, "/")
	for i, x := range parts {
		parts[i] = url.PathEscape(x)
	}
	return strings.Join(parts, "/")
}

func (s *dlTestServer) serve(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	if r.Method == "PROPFIND" {
		s.propfind(w, r)
		return
	}
	if p == "/art.jpg" {
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write([]byte("jpegdata"))
		return
	}
	if strings.HasPrefix(p, "/Items/") {
		if r.URL.Query().Get("api_key") != "tok" {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		id := strings.TrimSuffix(strings.TrimPrefix(p, "/Items/"), "/Download")
		p = "/items/" + id
	}
	s.mu.Lock()
	data, ok := s.files[p]
	status := s.status
	s.ranges = append(s.ranges, r.Header.Get("Range"))
	chunk, delay := s.chunk, s.delay
	s.mu.Unlock()
	if status != 0 {
		http.Error(w, "forced", status)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	start := 0
	if rg := r.Header.Get("Range"); rg != "" {
		n, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(rg, "bytes="), "-"))
		if err != nil || n >= len(data) {
			w.Header().Set("Content-Range", fmt.Sprintf("bytes */%d", len(data)))
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
			return
		}
		start = n
		w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, len(data)-1, len(data)))
		w.Header().Set("Content-Length", strconv.Itoa(len(data)-start))
		w.WriteHeader(http.StatusPartialContent)
	} else {
		w.Header().Set("Content-Length", strconv.Itoa(len(data)))
		w.WriteHeader(http.StatusOK)
	}
	fl, _ := w.(http.Flusher)
	for off := start; off < len(data); off += chunk {
		end := min(off+chunk, len(data))
		if _, err := w.Write(data[off:end]); err != nil {
			return
		}
		if fl != nil {
			fl.Flush()
		}
		if delay > 0 {
			select {
			case <-time.After(delay):
			case <-r.Context().Done():
				return
			}
		}
	}
}

func (s *dlTestServer) propfind(w http.ResponseWriter, r *http.Request) {
	p := strings.TrimRight(r.URL.Path, "/")
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="utf-8"?><d:multistatus xmlns:d="DAV:">`)
	resp := func(href string, size int, dir bool) {
		b.WriteString("<d:response><d:href>" + escapePath(href) + "</d:href><d:propstat><d:prop>")
		if dir {
			b.WriteString("<d:resourcetype><d:collection/></d:resourcetype>")
		} else {
			b.WriteString("<d:resourcetype/><d:getcontentlength>" + strconv.Itoa(size) + "</d:getcontentlength>")
		}
		b.WriteString("</d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>")
	}
	if data, ok := s.files[p]; ok {
		resp(p, len(data), false)
	} else {
		children := map[string]bool{}
		for f := range s.files {
			if rest, ok := strings.CutPrefix(f, p+"/"); ok {
				name, _, sub := strings.Cut(rest, "/")
				children[name] = children[name] || sub
			}
		}
		if len(children) == 0 {
			http.NotFound(w, r)
			return
		}
		resp(p+"/", 0, true)
		names := make([]string, 0, len(children))
		for n := range children {
			names = append(names, n)
		}
		sort.Strings(names)
		for _, n := range names {
			if children[n] {
				resp(p+"/"+n+"/", 0, true)
			} else {
				resp(p+"/"+n, len(s.files[p+"/"+n]), false)
			}
		}
	}
	b.WriteString("</d:multistatus>")
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(207)
	_, _ = w.Write([]byte(b.String()))
}

func (s *dlTestServer) davServer() store.MountServer {
	return store.MountServer{ID: "dav", Name: "dav", Protocol: "WebDAV", Scheme: "http", Host: "127.0.0.1", Port: s.port(), Path: "/dav"}
}

func (s *dlTestServer) jfServer() store.MountServer {
	return store.MountServer{ID: "jf", Name: "jf", Protocol: "Jellyfin", Scheme: "http", Host: "127.0.0.1", Port: s.port()}
}

// davURL is the WebDAV address of a decoded path below /dav.
func (s *dlTestServer) davURL(p string) string { return s.URL + escapePath(p) }

func randBytes(n int) []byte {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return b
}

type dlTest struct {
	d     *downloads
	st    *store.Manager
	dir   string
	data  string
	emits chan DownloadsState
}

// newDLTest makes a download queue over servers, with plenty of disk space
// and short retry waits. The queue isn't running until d.start().
func newDLTest(t *testing.T, servers ...store.MountServer) *dlTest {
	t.Helper()
	oldFree, oldBackoff, oldToken, oldUnit := dlFreeSpace, dlBackoff, dlMediaToken, dlMBUnit
	dlFreeSpace = func(string) (int64, bool) { return 1 << 42, true }
	dlBackoff = []time.Duration{20 * time.Millisecond, 20 * time.Millisecond}
	dlMediaToken = func(store.MountServer) (string, error) { return "tok", nil }
	t.Cleanup(func() { dlFreeSpace, dlBackoff, dlMediaToken, dlMBUnit = oldFree, oldBackoff, oldToken, oldUnit })
	dt := &dlTest{dir: t.TempDir(), data: t.TempDir(), emits: make(chan DownloadsState, 256)}
	dt.st = store.NewManagerAt(t.TempDir(), dt.data)
	_ = dt.st.Update(func(st *store.State) {
		st.Servers = servers
		st.Settings.DownloadDir = dt.dir
	})
	dt.d = dt.open()
	return dt
}

func (dt *dlTest) open() *downloads {
	return newDownloads(dlDeps{
		dataDir:  dt.data,
		settings: func() store.SoftwareSettings { return dt.st.Snapshot().Settings },
		server: func(id string) (store.MountServer, bool) {
			for _, s := range dt.st.Snapshot().Servers {
				if s.ID == id {
					return s, true
				}
			}
			return store.MountServer{}, false
		},
		gatewayBase: func() string { return "http://gw" },
		emit: func(st DownloadsState) {
			select {
			case dt.emits <- st:
			default:
			}
		},
	})
}

// stop ends every transfer and waits for them (the temp folders go next).
func stopDownloads(t *testing.T, d *downloads) {
	t.Helper()
	d.shutdown()
	d.mu.Lock()
	var runs []*dlRun
	for _, r := range d.runs {
		runs = append(runs, r)
	}
	d.mu.Unlock()
	for _, r := range runs {
		select {
		case <-r.done:
		case <-time.After(10 * time.Second):
			t.Error("a transfer did not stop")
		}
	}
	select {
	case <-d.stop:
	default:
		close(d.stop)
	}
}

func itemOf(d *downloads, id string) (DownloadItem, bool) {
	for _, it := range d.state().Items {
		if it.ID == id {
			return it, true
		}
	}
	return DownloadItem{}, false
}

func waitFor(t *testing.T, what string, timeout time.Duration, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func waitState(t *testing.T, d *downloads, id, state string) DownloadItem {
	t.Helper()
	var it DownloadItem
	waitFor(t, id+" to be "+state, 15*time.Second, func() bool {
		var ok bool
		it, ok = itemOf(d, id)
		return ok && it.State == state
	})
	return it
}

func noPartials(t *testing.T, dir string) {
	t.Helper()
	_ = filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err == nil && strings.HasSuffix(p, dlPartSuffix) {
			t.Errorf("partial file left: %s", p)
		}
		return nil
	})
}

// A WebDAV film lands in "<Title> (<Year>)" under its own name, with its
// subtitle (named after it) and its poster kept for offline use.
func TestDownloadLayoutAndSidecar(t *testing.T) {
	srv := newDLTestServer(t)
	film, sub := randBytes(300<<10), []byte("[Script Info]")
	srv.put("/dav/Movies/Film 2020.mkv", film)
	srv.put("/dav/Movies/Film 2020.zh.ass", sub)
	srv.put("/dav/Movies/Other.srt", []byte("other"))
	dt := newDLTest(t, srv.davServer())
	t.Cleanup(func() { stopDownloads(t, dt.d) })
	dt.d.start()

	req := DownloadRequest{ServerID: "dav", Path: srv.davURL("/dav/Movies/Film 2020.mkv"), Title: "Film: Part", Year: 2020, PosterURL: srv.URL + "/art.jpg"}
	st, err := dt.d.add([]DownloadRequest{req})
	if err != nil {
		t.Fatal(err)
	}
	id := dlID("dav", req.Path)
	if len(st.Items) != 1 || st.Items[0].ID != id || st.Dir != dt.dir {
		t.Fatalf("state after start: %+v", st)
	}
	it := waitState(t, dt.d, id, "done")
	want := filepath.Join(dt.dir, "Film - Part (2020)", "Film 2020.mkv")
	if it.LocalPath != want {
		t.Fatalf("local path %s, want %s", it.LocalPath, want)
	}
	if got, _ := os.ReadFile(want); !bytes.Equal(got, film) {
		t.Fatal("film content differs")
	}
	if got, _ := os.ReadFile(filepath.Join(dt.dir, "Film - Part (2020)", "Film 2020.zh.ass")); !bytes.Equal(got, sub) {
		t.Fatal("subtitle not downloaded next to the film")
	}
	if _, err := os.Stat(filepath.Join(dt.dir, "Film - Part (2020)", "Other.srt")); err == nil {
		t.Fatal("another file's subtitle was downloaded")
	}
	if it.Bytes != int64(len(film)+len(sub)) || it.Total != it.Bytes || it.DoneAt == 0 {
		t.Fatalf("sizes: %+v", it)
	}
	noPartials(t, dt.dir)
	waitFor(t, "the poster", 5*time.Second, func() bool {
		it, _ := itemOf(dt.d, id)
		return it.PosterURL == "http://gw/downloads/art/"+id+"-poster.jpg"
	})
	if _, err := os.Stat(filepath.Join(dt.data, "downloads", "art", id+"-poster.jpg")); err != nil {
		t.Fatal("poster not saved")
	}
	// The same item again is skipped.
	if st, err := dt.d.add([]DownloadRequest{req}); err != nil || len(st.Items) != 1 {
		t.Fatalf("second start: %v, %d items", err, len(st.Items))
	}
	// The pages hear about it.
	select {
	case <-dt.emits:
	case <-time.After(2 * time.Second):
		t.Fatal("no downloads event")
	}
}

// Pausing keeps the partial file; resuming asks for the rest with Range.
func TestDownloadPauseResume(t *testing.T) {
	srv := newDLTestServer(t)
	data := randBytes(2 << 20)
	srv.put("/dav/big.mkv", data)
	srv.chunk, srv.delay = 16<<10, 5*time.Millisecond
	dt := newDLTest(t, srv.davServer())
	t.Cleanup(func() { stopDownloads(t, dt.d) })
	dt.d.start()
	req := DownloadRequest{ServerID: "dav", Path: srv.davURL("/dav/big.mkv"), Title: "Big"}
	if _, err := dt.d.add([]DownloadRequest{req}); err != nil {
		t.Fatal(err)
	}
	id := dlID("dav", req.Path)
	waitFor(t, "some bytes", 10*time.Second, func() bool {
		it, _ := itemOf(dt.d, id)
		return it.Bytes > 256<<10
	})
	if err := dt.d.pause(id); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the transfer to stop", 10*time.Second, func() bool {
		dt.d.mu.Lock()
		defer dt.d.mu.Unlock()
		return len(dt.d.runs) == 0
	})
	it, _ := itemOf(dt.d, id)
	partial := it.LocalPath + dlPartSuffix
	fi, err := os.Stat(partial)
	if err != nil || it.State != "paused" {
		t.Fatalf("paused: %+v, %v", it, err)
	}
	offset := fi.Size()
	if offset <= 0 || offset >= int64(len(data)) {
		t.Fatalf("partial size %d", offset)
	}
	if err := dt.d.resume(id); err != nil {
		t.Fatal(err)
	}
	it = waitState(t, dt.d, id, "done")
	if got, _ := os.ReadFile(it.LocalPath); !bytes.Equal(got, data) {
		t.Fatal("content differs after resuming")
	}
	rs := srv.rangesSeen()
	if len(rs) != 2 || rs[0] != "" || rs[1] != fmt.Sprintf("bytes=%d-", offset) {
		t.Fatalf("ranges %q, want the second from %d", rs, offset)
	}
}

// Cancelling stops the transfer, deletes the partial file and its folder,
// and forgets the download.
func TestDownloadCancel(t *testing.T) {
	srv := newDLTestServer(t)
	srv.put("/dav/slow.mkv", randBytes(2<<20))
	srv.chunk, srv.delay = 16<<10, 10*time.Millisecond
	dt := newDLTest(t, srv.davServer())
	t.Cleanup(func() { stopDownloads(t, dt.d) })
	dt.d.start()
	req := DownloadRequest{ServerID: "dav", Path: srv.davURL("/dav/slow.mkv"), Title: "Slow", Year: 1999}
	if _, err := dt.d.add([]DownloadRequest{req}); err != nil {
		t.Fatal(err)
	}
	id := dlID("dav", req.Path)
	waitFor(t, "some bytes", 10*time.Second, func() bool {
		it, _ := itemOf(dt.d, id)
		return it.Bytes > 0
	})
	it, _ := itemOf(dt.d, id)
	if err := dt.d.remove(id); err != nil {
		t.Fatal(err)
	}
	if _, ok := itemOf(dt.d, id); ok {
		t.Fatal("cancelled download still listed")
	}
	if _, err := os.Stat(it.LocalPath + dlPartSuffix); err == nil {
		t.Fatal("partial file left")
	}
	if _, err := os.Stat(filepath.Dir(it.LocalPath)); err == nil {
		t.Fatal("empty folder left")
	}
	if _, err := os.Stat(dt.dir); err != nil {
		t.Fatal("the download folder itself went")
	}
	if err := dt.d.remove(id); err == nil {
		t.Fatal("cancelling twice should fail")
	}
}

// An episode goes to "<Series>\Season NN"; deleting it removes its file
// and the folders it leaves empty, nothing else.
func TestDownloadEpisodeDelete(t *testing.T) {
	srv := newDLTestServer(t)
	data := randBytes(100 << 10)
	srv.put("/items/ep1", data)
	dt := newDLTest(t, srv.jfServer())
	t.Cleanup(func() { stopDownloads(t, dt.d) })
	other := filepath.Join(dt.dir, "Other", "keep.mkv")
	_ = os.MkdirAll(filepath.Dir(other), 0o755)
	_ = os.WriteFile(other, []byte("x"), 0o644)
	dt.d.start()
	req := DownloadRequest{ServerID: "jf", Path: "/media/shows/Show/S01/Show.S01E02.mkv", RemoteID: "ep1", Title: "Pilot", OriginalTitle: "Show", Kind: "series", EpisodeLabel: "S01E02", SizeBytes: int64(len(data))}
	if _, err := dt.d.add([]DownloadRequest{req}); err != nil {
		t.Fatal(err)
	}
	id := dlID("jf", req.Path)
	it := waitState(t, dt.d, id, "done")
	want := filepath.Join(dt.dir, "Show", "Season 01", "Show.S01E02.mkv")
	if it.LocalPath != want || it.SeriesName != "Show" || it.RemoteID != "ep1" {
		t.Fatalf("episode: %+v", it)
	}
	if got, _ := os.ReadFile(want); !bytes.Equal(got, data) {
		t.Fatal("episode content differs")
	}
	if err := dt.d.remove(id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dt.dir, "Show")); err == nil {
		t.Fatal("series folder left")
	}
	if _, err := os.Stat(other); err != nil {
		t.Fatal("an unrelated file was deleted")
	}
}

// A folder download keeps the remote structure.
func TestDownloadFolder(t *testing.T) {
	srv := newDLTestServer(t)
	srv.put("/dav/Disc/BDMV/index.bdmv", []byte("INDX0200"))
	srv.put("/dav/Disc/BDMV/STREAM/00001.m2ts", randBytes(50<<10))
	dt := newDLTest(t, srv.davServer())
	t.Cleanup(func() { stopDownloads(t, dt.d) })
	dt.d.start()
	req := DownloadRequest{ServerID: "dav", Path: srv.davURL("/dav/Disc"), Title: "Disc", Folder: true}
	if _, err := dt.d.add([]DownloadRequest{req}); err != nil {
		t.Fatal(err)
	}
	it := waitState(t, dt.d, dlID("dav", req.Path), "done")
	if it.LocalPath != filepath.Join(dt.dir, "Disc") || it.Files != 2 || it.FilesDone != 2 || it.Total != 8+50<<10 {
		t.Fatalf("folder: %+v", it)
	}
	if _, err := os.Stat(filepath.Join(dt.dir, "Disc", "BDMV", "STREAM", "00001.m2ts")); err != nil {
		t.Fatal("structure not kept")
	}
	// Playing the disc (or a file in it) finds the local copy.
	p, _, ok := matchLocalCopy(dt.d.doneItems(), mpv.PlayRequest{ServerID: "dav", Path: srv.davURL("/dav/Disc")}, fileExists)
	if !ok || p != filepath.Join(dt.dir, "Disc") {
		t.Fatalf("disc local copy: %s %v", p, ok)
	}
	if !it.Disc {
		t.Fatal("a folder with BDMV is a disc")
	}

	// A plain folder: not a disc; its videos are listed with their remote
	// addresses, which play the local files.
	srv.put("/dav/Pack/E10.mkv", randBytes(4<<10))
	srv.put("/dav/Pack/E2.mkv", randBytes(4<<10))
	srv.put("/dav/Pack/E2.srt", []byte("1"))
	req2 := DownloadRequest{ServerID: "dav", Path: srv.davURL("/dav/Pack"), Title: "Pack", Folder: true}
	if _, err := dt.d.add([]DownloadRequest{req2}); err != nil {
		t.Fatal(err)
	}
	if it2 := waitState(t, dt.d, dlID("dav", req2.Path), "done"); it2.Disc {
		t.Fatal("a plain folder is not a disc")
	}
	e, err := dt.d.entryCopy(dlID("dav", req2.Path))
	if err != nil {
		t.Fatal(err)
	}
	files := downloadFiles(e)
	if len(files) != 2 || files[0].Name != "E2.mkv" || files[1].Name != "E10.mkv" {
		t.Fatalf("files: %+v", files)
	}
	p, _, ok = matchLocalCopy(dt.d.doneItems(), mpv.PlayRequest{ServerID: "dav", Path: files[0].Path}, fileExists)
	if !ok || p != files[0].LocalPath {
		t.Fatalf("file of a folder: %s %v (want %s)", p, ok, files[0].LocalPath)
	}
}

// After a restart, downloads that were running are queued (and resume);
// paused ones stay paused.
func TestDownloadRestart(t *testing.T) {
	srv := newDLTestServer(t)
	srv.put("/dav/a.mkv", randBytes(10<<10))
	srv.put("/dav/b.mkv", randBytes(10<<10))
	dt := newDLTest(t, srv.davServer())
	a := DownloadRequest{ServerID: "dav", Path: srv.davURL("/dav/a.mkv"), Title: "A"}
	b := DownloadRequest{ServerID: "dav", Path: srv.davURL("/dav/b.mkv"), Title: "B"}
	if _, err := dt.d.add([]DownloadRequest{a, b}); err != nil {
		t.Fatal(err)
	}
	idA, idB := dlID("dav", a.Path), dlID("dav", b.Path)
	if err := dt.d.pause(idB); err != nil {
		t.Fatal(err)
	}
	dt.d.mu.Lock()
	dt.d.find(idA).State = "downloading" // as the app left it when it quit
	dt.d.saveLocked()
	dt.d.mu.Unlock()
	stopDownloads(t, dt.d)

	d2 := dt.open()
	t.Cleanup(func() { stopDownloads(t, d2) })
	if it, _ := itemOf(d2, idA); it.State != "queued" {
		t.Fatalf("running download after restart: %s", it.State)
	}
	if it, _ := itemOf(d2, idB); it.State != "paused" {
		t.Fatalf("paused download after restart: %s", it.State)
	}
	d2.start()
	waitState(t, d2, idA, "done")
	time.Sleep(50 * time.Millisecond)
	if it, _ := itemOf(d2, idB); it.State != "paused" {
		t.Fatalf("paused download started: %s", it.State)
	}

	// Files deleted in Explorer: the finished download leaves the list.
	fin, _ := itemOf(d2, idA)
	if err := os.Remove(fin.LocalPath); err != nil {
		t.Fatal(err)
	}
	d2.mu.Lock()
	d2.lastPrune = time.Time{}
	d2.mu.Unlock()
	for _, it := range d2.state().Items {
		if it.ID == idA {
			t.Fatal("a download whose file is gone is still listed")
		}
	}
}

func TestDownloadEstimate(t *testing.T) {
	srv := newDLTestServer(t)
	srv.put("/dav/Show/a.mkv", make([]byte, 100))
	srv.put("/dav/Show/sub/b.mkv", make([]byte, 200))
	srv.put("/dav/film.mkv", make([]byte, 50))
	dt := newDLTest(t, srv.davServer(), srv.jfServer())
	have := DownloadRequest{ServerID: "dav", Path: srv.davURL("/dav/film.mkv"), Title: "Film"}
	if _, err := dt.d.add([]DownloadRequest{have}); err != nil {
		t.Fatal(err)
	}
	est, err := dt.d.estimate([]DownloadRequest{
		{ServerID: "dav", Path: srv.davURL("/dav/Show"), Folder: true, Title: "Show"},
		have,
		{ServerID: "jf", Path: "/x/y.mkv", RemoteID: "y", Title: "Y"},
		{ServerID: "jf", Path: "/x/z.mkv", RemoteID: "z", Title: "Z", SizeBytes: 1000},
	})
	if err != nil {
		t.Fatal(err)
	}
	if est.Count != 3 || est.Already != 1 || est.TotalBytes != 1300 || est.Unknown != 1 || est.Dir != dt.dir || est.FreeBytes != 1<<42 {
		t.Fatalf("estimate %+v", est)
	}
	// Local folders and live channels can't be downloaded.
	for _, bad := range []DownloadRequest{{ServerID: "local", Path: `C:\x.mkv`}, {ServerID: "nope", Path: "smb://h/s/x.mkv"}, {ServerID: "jf", Path: "/x/y.mkv"}} {
		if _, err := dt.d.estimate([]DownloadRequest{bad}); err == nil {
			t.Errorf("%+v accepted", bad)
		}
	}
}

func TestMatchLocalCopy(t *testing.T) {
	dir := t.TempDir()
	film := filepath.Join(dir, "Film (2020)", "film.mkv")
	ep := filepath.Join(dir, "Show", "Season 01", "ep.mkv")
	inFolder := filepath.Join(dir, "Pack", "My Film", "a.mkv")
	for _, p := range []string{film, ep, inFolder} {
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte("x"), 0o644)
	}
	items := []dlEntry{
		{DownloadItem: DownloadItem{ID: "1", ServerID: "s", Path: "smb://nas/share/Film.mkv", LocalPath: film, State: "done"}},
		{DownloadItem: DownloadItem{ID: "2", ServerID: "jf", Path: "/srv/ep.mkv", RemoteID: "abc", LocalPath: ep, State: "done"}},
		{DownloadItem: DownloadItem{ID: "3", ServerID: "dav", Path: "/Pack", Folder: true, LocalPath: filepath.Join(dir, "Pack"), State: "done"}, Addr: "http://h/dav/Pack"},
		{DownloadItem: DownloadItem{ID: "4", ServerID: "s", Path: "smb://nas/share/Queued.mkv", LocalPath: film, State: "queued"}},
		{DownloadItem: DownloadItem{ID: "5", ServerID: "s", Path: "smb://nas/share/Gone.mkv", LocalPath: filepath.Join(dir, "gone.mkv"), State: "done"}},
	}
	cases := []struct {
		name string
		req  mpv.PlayRequest
		want string
		id   string
	}{
		{"same address", mpv.PlayRequest{ServerID: "s", Path: "smb://nas/share/Film.mkv"}, film, "1"},
		{"smb case", mpv.PlayRequest{ServerID: "s", Path: "smb://NAS/share/film.mkv"}, film, "1"},
		{"display path", mpv.PlayRequest{ServerID: "s", Path: "http://127.0.0.1:1/stream/smb/s?path=x", DisplayPath: "smb://nas/share/Film.mkv"}, film, "1"},
		{"media server item", mpv.PlayRequest{ServerID: "jf", Path: "http://jf/Videos/abc/stream?static=true", ReportItemID: "abc"}, ep, "2"},
		{"file in a folder", mpv.PlayRequest{ServerID: "dav", Path: "http://h/dav/Pack/My%20Film/a.mkv"}, inFolder, "3"},
		{"other server", mpv.PlayRequest{ServerID: "t", Path: "smb://nas/share/Film.mkv"}, "", ""},
		{"not finished", mpv.PlayRequest{ServerID: "s", Path: "smb://nas/share/Queued.mkv"}, "", ""},
		{"file deleted", mpv.PlayRequest{ServerID: "s", Path: "smb://nas/share/Gone.mkv"}, "", ""},
		{"live", mpv.PlayRequest{ServerID: "s", Path: "smb://nas/share/Film.mkv", Live: true}, "", ""},
		{"missing in folder", mpv.PlayRequest{ServerID: "dav", Path: "http://h/dav/Pack/b.mkv"}, "", ""},
	}
	for _, c := range cases {
		p, id, ok := matchLocalCopy(items, c.req, fileExists)
		if p != c.want || id != c.id || ok != (c.want != "") {
			t.Errorf("%s: got %q %q %v, want %q %q", c.name, p, id, ok, c.want, c.id)
		}
	}
}

func TestSanitizeAndCollisions(t *testing.T) {
	cases := map[string]string{
		"Mission: Impossible":    "Mission - Impossible",
		"AC/DC":                  "AC-DC",
		`a<b>c|d?e*f`:            "a_b_c_d_e_f",
		`Say "Hi"`:               "Say 'Hi'",
		"name. ":                 "name",
		"CON":                    "CON_",
		"con.txt":                "con_.txt",
		"LPT1.mkv":               "LPT1_.mkv",
		"":                       "_",
		"...":                    "_",
		"tab\there":              "tabhere",
		"Console.mkv":            "Console.mkv",
		"  spaced   out  name  ": "spaced out name",
	}
	for in, want := range cases {
		if got := sanitizeName(in); got != want {
			t.Errorf("sanitizeName(%q) = %q, want %q", in, got, want)
		}
	}
	long := strings.Repeat("长", 300) + ".mkv"
	if got := sanitizeName(long); len([]rune(got)) > 150 || !strings.HasSuffix(got, ".mkv") {
		t.Errorf("long name: %d runes, %q", len([]rune(got)), got[len(got)-8:])
	}
	if got := sanitizeRel("a:b/../c?/d"); got != "a -b/c_/d" {
		t.Errorf("sanitizeRel = %q", got)
	}

	dir := t.TempDir()
	p := filepath.Join(dir, "x.mkv")
	if got := uniquePath(p, nil); got != p {
		t.Fatalf("free name changed: %s", got)
	}
	_ = os.WriteFile(p, nil, 0o644)
	if got := uniquePath(p, nil); got != filepath.Join(dir, "x (2).mkv") {
		t.Fatalf("collision: %s", got)
	}
	taken := func(c string) bool { return c == filepath.Join(dir, "x (2).mkv") }
	_ = os.WriteFile(filepath.Join(dir, "x (3).mkv"+dlPartSuffix), nil, 0o644)
	if got := uniquePath(p, taken); got != filepath.Join(dir, "x (4).mkv") {
		t.Fatalf("claimed and partial names: %s", got)
	}

	smb := store.MountServer{Protocol: "SMB"}
	root, local := dlLayout(dir, smb, DownloadRequest{Path: "smb://h/s/Movies/film.mkv", Title: "Film"}, nil)
	if root != filepath.Join(dir, "Film") || local != filepath.Join(dir, "Film", "film.mkv") {
		t.Errorf("movie without year: %s %s", root, local)
	}
	_, local = dlLayout(dir, smb, DownloadRequest{Path: "smb://h/s/x/e.mkv", Title: "E", OriginalTitle: "Show?", Kind: "series", EpisodeLabel: "E05"}, nil)
	if local != filepath.Join(dir, "Show_", "e.mkv") {
		t.Errorf("episode without season: %s", local)
	}
	if root, _ = dlLayout(dir, smb, DownloadRequest{Path: "smb://h/s/Movies/b.mkv", Title: "Big Film (2023)", Year: 2023}, nil); root != filepath.Join(dir, "Big Film (2023)") {
		t.Errorf("title with its year: %s", root)
	}
	root, _ = dlLayout(dir, smb, DownloadRequest{Path: "smb://h/s/Packs/x", Folder: true}, nil)
	if root != filepath.Join(dir, "x") {
		t.Errorf("folder: %s", root)
	}
	_ = os.Mkdir(filepath.Join(dir, "x"), 0o755)
	if root, _ = dlLayout(dir, smb, DownloadRequest{Path: "smb://h/s/Other/x", Folder: true}, nil); root != filepath.Join(dir, "x (2)") {
		t.Errorf("folder collision: %s", root)
	}
}

// A media server that doesn't let the user download fails with a message
// saying what to change on the server.
func TestDownloadMediaServerForbidden(t *testing.T) {
	srv := newDLTestServer(t)
	srv.status = http.StatusForbidden
	dt := newDLTest(t, srv.jfServer())
	t.Cleanup(func() { stopDownloads(t, dt.d) })
	dt.d.start()
	req := DownloadRequest{ServerID: "jf", Path: "/m/film.mkv", RemoteID: "f1", Title: "Film"}
	if _, err := dt.d.add([]DownloadRequest{req}); err != nil {
		t.Fatal(err)
	}
	it := waitState(t, dt.d, dlID("jf", req.Path), "failed")
	if it.Error != i18n.T("dl.err.mbForbidden") {
		t.Fatalf("error %q", it.Error)
	}
	if n := len(srv.rangesSeen()); n != 1 {
		t.Fatalf("a forbidden download was retried: %d requests", n)
	}
	noPartials(t, dt.dir)
}

// An expired media-server token signs in again once and the download goes
// on; a token refused even after that is "downloads not allowed".
func TestDownloadMediaServerTokenRefresh(t *testing.T) {
	srv := newDLTestServer(t)
	srv.put("/items/f1", randBytes(20<<10))
	dt := newDLTest(t, srv.jfServer())
	t.Cleanup(func() { stopDownloads(t, dt.d) })
	var mu sync.Mutex
	token, refreshes := "expired", 0
	oldRefresh, oldLimit := dlRefreshToken, dlTokenRefreshes
	dlTokenRefreshes = &tokenRefreshes{last: map[string]time.Time{}}
	dlMediaToken = func(store.MountServer) (string, error) {
		mu.Lock()
		defer mu.Unlock()
		return token, nil
	}
	dlRefreshToken = func(store.MountServer) error {
		mu.Lock()
		defer mu.Unlock()
		refreshes++
		token = "tok"
		return nil
	}
	t.Cleanup(func() { dlRefreshToken, dlTokenRefreshes = oldRefresh, oldLimit })
	dt.d.start()
	req := DownloadRequest{ServerID: "jf", Path: "/m/film.mkv", RemoteID: "f1", Title: "Film"}
	if _, err := dt.d.add([]DownloadRequest{req}); err != nil {
		t.Fatal(err)
	}
	waitState(t, dt.d, dlID("jf", req.Path), "done")
	if refreshes != 1 {
		t.Fatalf("signed in again %d times", refreshes)
	}

	// Still refused after signing in again: not retried forever.
	mu.Lock()
	token = "bad"
	mu.Unlock()
	dlRefreshToken = func(store.MountServer) error { return nil }
	dlTokenRefreshes = &tokenRefreshes{last: map[string]time.Time{}}
	srv.put("/items/f2", randBytes(10<<10))
	req2 := DownloadRequest{ServerID: "jf", Path: "/m/film2.mkv", RemoteID: "f2", Title: "Film 2"}
	if _, err := dt.d.add([]DownloadRequest{req2}); err != nil {
		t.Fatal(err)
	}
	if it := waitState(t, dt.d, dlID("jf", req2.Path), "failed"); it.Error != i18n.T("dl.err.mbForbidden") {
		t.Fatalf("error %q", it.Error)
	}
}

// Too little disk space: refused at the start, or failing while running.
func TestDownloadFreeSpace(t *testing.T) {
	srv := newDLTestServer(t)
	srv.put("/dav/film.mkv", randBytes(10<<10))
	dt := newDLTest(t, srv.davServer())
	t.Cleanup(func() { stopDownloads(t, dt.d) })
	var mu sync.Mutex
	free := int64(5 << 30)
	dlFreeSpace = func(string) (int64, bool) {
		mu.Lock()
		defer mu.Unlock()
		return free, true
	}
	req := DownloadRequest{ServerID: "dav", Path: srv.davURL("/dav/film.mkv"), Title: "Film", SizeBytes: 10 << 30}
	if _, err := dt.d.add([]DownloadRequest{req}); err == nil || !strings.Contains(err.Error(), humanBytes(free)) {
		t.Fatalf("not enough space accepted: %v", err)
	}
	if st := dt.d.state(); len(st.Items) != 0 {
		t.Fatal("a refused download was queued")
	}
	req.SizeBytes = 0
	if _, err := dt.d.add([]DownloadRequest{req}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	free = 100 << 20 // under the reserve
	mu.Unlock()
	dt.d.start()
	it := waitState(t, dt.d, dlID("dav", req.Path), "failed")
	if it.Error != i18n.T("dl.err.diskFull", humanBytes(10<<10), humanBytes(100<<20)) {
		t.Fatalf("error %q", it.Error)
	}
}

// The speed limit holds every transfer to the rate set.
func TestDownloadSpeedLimit(t *testing.T) {
	srv := newDLTestServer(t)
	data := randBytes(192 << 10)
	srv.put("/dav/film.mkv", data)
	srv.chunk = 16 << 10
	dt := newDLTest(t, srv.davServer())
	t.Cleanup(func() { stopDownloads(t, dt.d) })
	dlMBUnit = 64 << 10 // "2 MB/s" is 128 KB/s here
	_ = dt.st.Update(func(st *store.State) { st.Settings.DownloadLimitMBps = 2 })
	dt.d.prefsChanged()
	req := DownloadRequest{ServerID: "dav", Path: srv.davURL("/dav/film.mkv"), Title: "Film"}
	if _, err := dt.d.add([]DownloadRequest{req}); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	dt.d.start()
	waitState(t, dt.d, dlID("dav", req.Path), "done")
	// 192 KB at 128 KB/s with a 32 KB burst: about 1.25 s.
	if el := time.Since(start); el < 900*time.Millisecond || el > 8*time.Second {
		t.Fatalf("took %v", el)
	}
}

// A remote source playing pauses the downloads until it stops; a local copy
// watched to the end is deleted once the player leaves it.
func TestDownloadPlayback(t *testing.T) {
	srv := newDLTestServer(t)
	srv.put("/dav/a.mkv", randBytes(1<<20))
	srv.chunk, srv.delay = 16<<10, 5*time.Millisecond
	dt := newDLTest(t, srv.davServer())
	t.Cleanup(func() { stopDownloads(t, dt.d) })
	_ = dt.st.Update(func(st *store.State) { st.Settings.DownloadDeleteWatched = true })
	dt.d.start()
	req := DownloadRequest{ServerID: "dav", Path: srv.davURL("/dav/a.mkv"), Title: "A"}
	if _, err := dt.d.add([]DownloadRequest{req}); err != nil {
		t.Fatal(err)
	}
	id := dlID("dav", req.Path)
	waitFor(t, "some bytes", 10*time.Second, func() bool {
		it, _ := itemOf(dt.d, id)
		return it.Bytes > 0
	})
	remote := func() (bool, string) { return true, "" }
	dt.d.observe(mpv.LiveSnapshot{Running: true, Path: "http://nas/x.mkv"}, remote)
	waitFor(t, "playback to pause the download", 10*time.Second, func() bool {
		dt.d.mu.Lock()
		defer dt.d.mu.Unlock()
		return len(dt.d.runs) == 0
	})
	st := dt.d.state()
	if !st.PausedForPlayback || st.Items[0].State != "queued" {
		t.Fatalf("while playing: %+v", st)
	}
	// Kept running when the setting says so.
	_ = dt.st.Update(func(st *store.State) { st.Settings.DownloadKeepWhilePlaying = true })
	dt.d.prefsChanged()
	if dt.d.state().PausedForPlayback {
		t.Fatal("still paused with 下载 kept while playing")
	}
	_ = dt.st.Update(func(st *store.State) { st.Settings.DownloadKeepWhilePlaying = false })
	dt.d.prefsChanged()
	if !dt.d.state().PausedForPlayback {
		t.Fatal("not paused again")
	}
	dt.d.observe(mpv.LiveSnapshot{}, remote)
	it := waitState(t, dt.d, id, "done")

	// Now the local copy plays to the end.
	local := func() (bool, string) { return false, id }
	for pos := 80.0; pos <= 96; pos++ {
		dt.d.observe(mpv.LiveSnapshot{Running: true, Playing: true, Path: it.LocalPath, TimePos: pos, Duration: 100}, local)
	}
	if dt.d.state().PausedForPlayback {
		t.Fatal("a local copy paused the downloads")
	}
	if _, ok := itemOf(dt.d, id); !ok {
		t.Fatal("deleted while still playing")
	}
	dt.d.observe(mpv.LiveSnapshot{}, local)
	waitFor(t, "the watched download to be deleted", 10*time.Second, func() bool {
		_, ok := itemOf(dt.d, id)
		return !ok
	})
	if _, err := os.Stat(it.LocalPath); err == nil {
		t.Fatal("watched file left")
	}
}
