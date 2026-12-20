package vfs

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// Disc images a server hands out whole over HTTP (a media server's original
// file, a WebDAV file), read with ranged GETs through the block cache: the
// ISO reader parses their UDF and serves the clips inside, and the gateway
// serves the whole image to the player's disc reader (menus).

// httpSourceAuth adds srv's login to req. It refuses addresses of any other
// server, so a login never leaves its own server.
func httpSourceAuth(req *http.Request, srv store.MountServer) error {
	if !OnHTTPServer(srv, req.URL.String()) {
		return errors.New("not an address of this server")
	}
	switch srv.Protocol {
	case "WebDAV":
		davAuth(req, srv)
	case "Jellyfin", "Emby":
		tok, _, err := MediaServerToken(srv)
		if err != nil {
			return err
		}
		req.Header.Set("X-Emby-Token", tok)
	case "Plex":
		if srv.Password == "" {
			return plexNeedLogin()
		}
		req.Header.Set("X-Plex-Token", srv.Password)
	default:
		return fmt.Errorf("no HTTP images on %s servers", srv.Protocol)
	}
	return nil
}

// httpImage reads one file of srv by ranges.
type httpImage struct {
	srv  store.MountServer
	url  string
	size int64
}

func (h httpImage) get(off, n int64) (*http.Response, error) {
	req, err := http.NewRequest(http.MethodGet, h.url, nil)
	if err != nil {
		return nil, err
	}
	if err := httpSourceAuth(req, h.srv); err != nil {
		return nil, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+n-1))
	resp, err := streamClientFor(h.srv).Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			return nil, errors.New("the server doesn't read files by ranges")
		}
		return nil, httpStatusErr(resp.StatusCode, h.srv.Protocol)
	}
	return resp, nil
}

func (h httpImage) ReadAt(p []byte, off int64) (int, error) {
	if off >= h.size {
		return 0, io.EOF
	}
	n := min(int64(len(p)), h.size-off)
	var last error
	for attempt := 0; attempt < 2; attempt++ {
		resp, err := h.get(off, n)
		if err != nil {
			last = err
			continue
		}
		m, err := io.ReadFull(resp.Body, p[:n])
		resp.Body.Close()
		if err == nil {
			if n < int64(len(p)) {
				return m, io.EOF
			}
			return m, nil
		}
		last = err
	}
	return 0, last
}

// httpImageInfo remembers an image's size and date for a minute: a disc
// reader seeks thousands of times, each a new request to the gateway, and
// asking the server again each time doubled the round trips.
var httpImageInfo = struct {
	sync.Mutex
	m map[string]httpImageStat
}{m: map[string]httpImageStat{}}

type httpImageStat struct {
	size int64
	mod  time.Time
	at   time.Time
}

const httpImageInfoTTL = time.Minute

// openHTTPImage learns the image's size (and date) and returns a cached
// reader of it.
func openHTTPImage(srv store.MountServer, rawURL string) (io.ReaderAt, int64, time.Time, error) {
	if !OnHTTPServer(srv, rawURL) {
		return nil, 0, time.Time{}, errors.New("not an address of this server")
	}
	space := cacheSpace(srv)
	infoKey := space + "\x00" + rawURL
	httpImageInfo.Lock()
	st, ok := httpImageInfo.m[infoKey]
	httpImageInfo.Unlock()
	if ok && time.Since(st.at) < httpImageInfoTTL {
		return httpImageReader(srv, space, rawURL, st.size, st.mod), st.size, st.mod, nil
	}
	h := httpImage{srv: srv, url: rawURL, size: 1}
	resp, err := h.get(0, 1)
	if err != nil {
		return nil, 0, time.Time{}, err
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 16))
	resp.Body.Close()
	cr := resp.Header.Get("Content-Range")
	_, total, ok := strings.Cut(cr, "/")
	size, perr := strconv.ParseInt(strings.TrimSpace(total), 10, 64)
	if !ok || perr != nil || size <= 0 {
		return nil, 0, time.Time{}, fmt.Errorf("no file size in %q", cr)
	}
	mod, _ := http.ParseTime(resp.Header.Get("Last-Modified"))
	httpImageInfo.Lock()
	if len(httpImageInfo.m) > 256 {
		httpImageInfo.m = map[string]httpImageStat{}
	}
	httpImageInfo.m[infoKey] = httpImageStat{size: size, mod: mod, at: time.Now()}
	httpImageInfo.Unlock()
	return httpImageReader(srv, space, rawURL, size, mod), size, mod, nil
}

func httpImageReader(srv store.MountServer, space, rawURL string, size int64, mod time.Time) io.ReaderAt {
	key := fmt.Sprintf("http\x00%s\x00%s\x00%d\x00%d", space, rawURL, size, mod.UnixNano())
	return blockReader{file: key, src: httpImage{srv: srv, url: rawURL, size: size}, size: size}
}

// HTTPImageURL is the gateway address of a whole disc image served over
// HTTP by srv (the player's disc reader opens it for menus).
func HTTPImageURL(gatewayBase, serverID, rawURL string) string {
	return fmt.Sprintf("%s/stream/image/%s?url=%s", gatewayBase, url.PathEscape(serverID), url.QueryEscape(rawURL))
}

func (g *Gateway) handleHTTPImage(w http.ResponseWriter, r *http.Request) {
	srvID, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/stream/image/"))
	target := r.URL.Query().Get("url")
	srv, ok := g.findServer(srvID)
	if !ok || target == "" || !OnHTTPServer(srv, target) {
		http.NotFound(w, r)
		return
	}
	ra, size, mod, err := openHTTPImage(srv, target)
	if err != nil {
		http.Error(w, Humanize(err, 0).Error(), http.StatusBadGateway)
		return
	}
	if !mod.IsZero() {
		w.Header().Set("Last-Modified", mod.UTC().Format(http.TimeFormat))
	}
	workers := g.store.Snapshot().Settings.PrefetchThreads
	if workers <= 0 {
		workers = 6
	}
	serveRanges(w, r, "disc.iso", size, ra, workers)
}
