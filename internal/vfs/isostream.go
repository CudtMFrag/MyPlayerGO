package vfs

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// Files inside Blu-ray ISOs, for the gateway and the disc reader: an ISO on
// a share or this PC is opened, its UDF read once and kept (the volume
// structure, and each file's extents), and a file inside it is served
// with ranged reads like any other stream.

type isoKey struct{ src, id, path string }

type isoEntry struct {
	size  int64
	mod   time.Time
	files map[string]*UDFFile // extents, keyed by path inside the image
	disc  *UDF
	at    time.Time
}

var (
	isoMu    sync.Mutex
	isoCache = map[isoKey]*isoEntry{}
)

// isoSource opens the image itself: an SMB file (share/path), a file of the
// remote file layer, one a server serves over HTTP (its URL), or a local one.
func isoSource(srv store.MountServer, src, p string) (io.ReaderAt, func(), int64, time.Time, error) {
	switch src {
	case "smb":
		h, err := AcquireSMBHandle(srv, p)
		if err != nil {
			return nil, nil, 0, time.Time{}, err
		}
		return h.Cached(), h.Release, h.Size(), h.ModTime(), nil
	case "rfs":
		h, err := AcquireRFSHandle(srv, p)
		if err != nil {
			return nil, nil, 0, time.Time{}, err
		}
		return h.Cached(), h.Release, h.Size(), h.ModTime(), nil
	case "http":
		ra, size, mod, err := openHTTPImage(srv, p)
		if err != nil {
			return nil, nil, 0, time.Time{}, err
		}
		return ra, func() {}, size, mod, nil
	case "local":
		f, err := os.Open(p)
		if err != nil {
			return nil, nil, 0, time.Time{}, err
		}
		st, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return nil, nil, 0, time.Time{}, err
		}
		return f, func() { _ = f.Close() }, st.Size(), st.ModTime(), nil
	}
	return nil, nil, 0, time.Time{}, fmt.Errorf("unsupported ISO source %q", src)
}

// OpenISODisc reads an ISO's volume structure for ReadDisc. The returned
// close releases the image; the parsed structure stays cached.
func OpenISODisc(srv store.MountServer, src, p string) (*UDF, func(), error) {
	r, closer, size, mod, err := isoSource(srv, src, p)
	if err != nil {
		return nil, nil, err
	}
	u, err := OpenUDF(r)
	if err != nil {
		closer()
		return nil, nil, err
	}
	isoMu.Lock()
	isoCache[isoKey{src, srv.ID, p}] = &isoEntry{size: size, mod: mod, files: map[string]*UDFFile{}, disc: u, at: time.Now()}
	isoMu.Unlock()
	return u, closer, nil
}

// ISOStreamURL is the gateway address of a file inside an ISO.
func ISOStreamURL(gatewayBase, src, serverID, isoPath, inner string) string {
	return fmt.Sprintf("%s/stream/iso/%s?src=%s&path=%s&file=%s", gatewayBase, url.PathEscape(serverID), src, url.QueryEscape(isoPath), url.QueryEscape(inner))
}

func (g *Gateway) handleISO(w http.ResponseWriter, r *http.Request) {
	srvID, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/stream/iso/"))
	q := r.URL.Query()
	src, p, inner := q.Get("src"), q.Get("path"), q.Get("file")
	if p == "" || inner == "" {
		http.NotFound(w, r)
		return
	}
	var srv store.MountServer
	if src == "smb" || src == "rfs" || src == "http" {
		s, ok := g.findServer(srvID)
		if !ok || (src == "http" && !OnHTTPServer(s, p)) {
			http.NotFound(w, r)
			return
		}
		srv = s
	} else if src != "local" {
		http.NotFound(w, r)
		return
	}
	ra, closer, size, mod, err := isoSource(srv, src, p)
	if err != nil {
		http.Error(w, Humanize(err, 0).Error(), http.StatusBadGateway)
		return
	}
	defer closer()
	key := isoKey{src, srv.ID, p}
	isoMu.Lock()
	e := isoCache[key]
	if e != nil && (e.size != size || !e.mod.Equal(mod)) {
		e = nil // the image changed
	}
	var cached *UDFFile
	if e != nil {
		cached = e.files[inner]
	}
	isoMu.Unlock()
	if cached == nil {
		u, err := OpenUDF(ra)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadGateway)
			return
		}
		f, err := u.Open(inner)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		cached = f
		isoMu.Lock()
		if e == nil {
			e = &isoEntry{size: size, mod: mod, files: map[string]*UDFFile{}, disc: u}
			isoCache[key] = e
		}
		e.files[inner] = f
		e.at = time.Now()
		isoMu.Unlock()
	}
	// The cached extents, read through this request's own handle.
	file := &UDFFile{r: ra, ext: cached.ext, size: cached.size}
	workers := g.store.Snapshot().Settings.PrefetchThreads
	if workers <= 0 {
		workers = 6
	}
	w.Header().Set("Last-Modified", mod.UTC().Format(http.TimeFormat))
	var body io.ReaderAt = file
	if strings.EqualFold(path.Ext(inner), ".m2ts") {
		body = DoviTS{R: file, Size: file.size} // declare a dual-layer Dolby Vision EL
	}
	serveRanges(w, r, path.Base(inner), file.size, body, workers)
}

// handleLocalClip serves a Blu-ray clip (.m2ts) of a folder on this PC with
// its Dolby Vision EL declared (see DoviTS). Only .m2ts files are served.
func (g *Gateway) handleLocalClip(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Query().Get("path")
	if p == "" || !strings.EqualFold(path.Ext(strings.ReplaceAll(p, "\\", "/")), ".m2ts") {
		http.NotFound(w, r)
		return
	}
	f, err := os.Open(p)
	if err != nil {
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Last-Modified", st.ModTime().UTC().Format(http.TimeFormat))
	serveRanges(w, r, path.Base(strings.ReplaceAll(p, "\\", "/")), st.Size(), DoviTS{R: f, Size: st.Size()}, 4)
}

// LocalClipURL is the gateway address of a disc clip on this PC.
func LocalClipURL(gatewayBase, p string) string {
	return gatewayBase + "/stream/m2ts?path=" + url.QueryEscape(p)
}
