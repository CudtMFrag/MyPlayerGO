package vfs

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/streamua"
)

// Gateway is a loopback HTTP server that turns SMB, NFS, SFTP, FTP and authenticated
// WebDAV files into plain range-capable URLs for mpv, and proxies media
// server posters for the page.
type Gateway struct {
	BaseURL string
	store   *store.Manager
	ln      net.Listener
	srv     *http.Server
	mux     *http.ServeMux
}

// HandleFunc serves more paths from the gateway (e.g. frame thumbnails,
// which package service makes).
func (g *Gateway) HandleFunc(pattern string, h http.HandlerFunc) { g.mux.HandleFunc(pattern, h) }

func StartGateway(st *store.Manager) (*Gateway, error) { return startGateway(st, "127.0.0.1:0") }

// startGateway listens on addr (tests reach it from a container).
func startGateway(st *store.Manager, addr string) (*Gateway, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	g := &Gateway{
		BaseURL: "http://" + ln.Addr().String(),
		store:   st,
		ln:      ln,
	}
	streamua.SetLookup(g.serverUA)
	mux := http.NewServeMux()
	g.mux = mux
	mux.HandleFunc("/stream/smb/", g.handleSMB)
	mux.HandleFunc("/stream/webdav/", g.handleWebDAV)
	mux.HandleFunc("/stream/rfs/", g.handleRFS)
	mux.HandleFunc("/stream/iso/", g.handleISO)
	mux.HandleFunc("/stream/image/", g.handleHTTPImage)
	mux.HandleFunc("/stream/m2ts", g.handleLocalClip)
	mux.HandleFunc("/proxy/image/", g.handleImageProxy)
	mux.HandleFunc("/bdfs/", g.handleBDFS)
	g.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		_ = g.srv.Serve(ln)
	}()
	return g, nil
}

// serverUA is the User-Agent of the server target belongs to, "" for none.
func (g *Gateway) serverUA(target string) string {
	for _, s := range g.store.Snapshot().Servers {
		if s.UserAgent != "" && OnHTTPServer(s, target) {
			return streamua.Clean(s.UserAgent)
		}
	}
	return ""
}

func (g *Gateway) Close() {
	if g.srv != nil {
		_ = g.srv.Close()
	}
}

func (g *Gateway) findServer(id string) (store.MountServer, bool) {
	snap := g.store.Snapshot()
	for _, s := range snap.Servers {
		if s.ID == id {
			return s, true
		}
	}
	return store.MountServer{}, false
}

func (g *Gateway) handleSMB(w http.ResponseWriter, r *http.Request) {
	srvID, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/stream/smb/"))
	relPath := r.URL.Query().Get("path")
	srv, ok := g.findServer(srvID)
	if !ok || relPath == "" {
		http.NotFound(w, r)
		return
	}
	h, err := AcquireSMBHandle(srv, relPath)
	if err != nil {
		code := http.StatusBadGateway
		if IsNotFound(err) {
			code = http.StatusNotFound
		}
		http.Error(w, Humanize(err, 0).Error(), code)
		return
	}
	defer h.Release()
	workers := g.store.Snapshot().Settings.PrefetchThreads
	if workers <= 0 {
		workers = 6
	}
	w.Header().Set("Last-Modified", h.ModTime().UTC().Format(http.TimeFormat))
	src := h.Cached()
	if r.URL.Query().Get("dovi") == "1" {
		src = DoviTS{R: src, Size: h.Size()} // a disc clip: declare its Dolby Vision EL
	}
	serveRanges(w, r, path.Base(relPath), h.Size(), src, workers)
}

func (g *Gateway) handleWebDAV(w http.ResponseWriter, r *http.Request) {
	srvID, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/stream/webdav/"))
	target := r.URL.Query().Get("target")
	srv, ok := g.findServer(srvID)
	if !ok || target == "" {
		http.NotFound(w, r)
		return
	}
	// Only proxy to the server's own host.
	if !OnHTTPServer(srv, target) {
		http.Error(w, "forbidden target", http.StatusForbidden)
		return
	}
	if serveDAVChunked(w, r, srv, target) {
		return
	}
	upReq, err := http.NewRequestWithContext(r.Context(), r.Method, target, nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	for _, hk := range []string{"Range", "If-Range", "If-Modified-Since", "If-None-Match"} {
		if v := r.Header.Get(hk); v != "" {
			upReq.Header.Set(hk, v)
		}
	}
	if srv.Username != "" {
		upReq.SetBasicAuth(srv.Username, srv.Password)
	}
	resp, err := streamClientFor(srv).Do(upReq)
	if err != nil {
		http.Error(w, Humanize(err, 0).Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for _, hk := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "Last-Modified", "ETag"} {
		if v := resp.Header.Get(hk); v != "" {
			w.Header().Set(hk, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	buf := make([]byte, 1<<20)
	_, _ = io.CopyBuffer(w, resp.Body, buf)
}

func (g *Gateway) handleImageProxy(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/proxy/image/")
	parts := strings.SplitN(rest, "/", 2)
	if len(parts) != 2 {
		http.NotFound(w, r)
		return
	}
	srvID, _ := url.PathUnescape(parts[0])
	srv, ok := g.findServer(srvID)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	if srv.Protocol == "Plex" {
		g.servePlexImage(w, r, srv, parts[1])
		return
	}
	token := q.Get("token")
	kind := q.Get("type")
	width := "480"
	switch kind {
	case "Backdrop", "Thumb":
		width = "1920"
	case "Logo":
		width = "800"
	default:
		kind = "Primary"
	}
	if w := q.Get("w"); w != "" {
		if n, err := strconv.Atoi(w); err == nil && n >= 64 && n <= 3840 {
			width = strconv.Itoa(n)
		}
	}
	target := fmt.Sprintf("%s/Items/%s/Images/%s?maxWidth=%s&quality=90", mbBase(srv), parts[1], kind, width)
	if q.Get("owner") == "user" {
		// A user's avatar.
		target = fmt.Sprintf("%s/Users/%s/Images/Primary?maxWidth=%s&quality=90", mbBase(srv), parts[1], width)
		if tag := q.Get("tag"); tag != "" {
			target += "&tag=" + url.QueryEscape(tag)
		}
	}
	req, err := http.NewRequestWithContext(r.Context(), "GET", target, nil)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	if token != "" {
		req.Header.Set("X-Emby-Token", token)
	}
	resp, err := clientFor(srv).Do(req)
	if err != nil || resp.StatusCode >= 400 {
		if resp != nil {
			resp.Body.Close()
		}
		http.NotFound(w, r)
		return
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = io.Copy(w, resp.Body)
}

// servePlexImage resizes one of a Plex server's images with its photo
// transcoder: ".../plex?p=<path>&w=<width>", or ".../<ratingKey>?type=
// Primary|Backdrop|Thumb|Logo" (the item's own, looked up). The token never
// leaves the gateway.
func (g *Gateway) servePlexImage(w http.ResponseWriter, r *http.Request, srv store.MountServer, id string) {
	q := r.URL.Query()
	width := 480
	if n, err := strconv.Atoi(q.Get("w")); err == nil && n >= 64 && n <= 3840 {
		width = n
	}
	p := q.Get("p")
	png := q.Get("png") == "1"
	if id != "plex" {
		m, err := plexMetaCached(srv, id)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		switch q.Get("type") {
		case "Backdrop":
			p = firstNonEmptyStr(m.Art, m.GrandparentArt)
			if q.Get("w") == "" {
				width = 1920
			}
		case "Thumb":
			p = firstNonEmptyStr(m.Thumb, m.Art, m.GrandparentArt)
			if q.Get("w") == "" {
				width = 720
			}
		case "Logo":
			p, png = m.logo(), true
			if q.Get("w") == "" {
				width = 800
			}
		default:
			p = m.Thumb
			if m.Type == "episode" && m.GrandparentThumb != "" {
				p = m.GrandparentThumb
			}
		}
	}
	if p == "" || srv.Password == "" {
		http.NotFound(w, r)
		return
	}
	tq := url.Values{}
	tq.Set("width", strconv.Itoa(width))
	tq.Set("height", strconv.Itoa(width*2))
	tq.Set("minSize", "0")
	tq.Set("upscale", "0")
	tq.Set("url", p)
	if png {
		tq.Set("format", "png")
	}
	req, err := http.NewRequestWithContext(r.Context(), "GET", plexBase(srv)+"/photo/:/transcode?"+tq.Encode(), nil)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	plexHeaders(req, srv.Password)
	req.Header.Set("Accept", "image/*")
	resp, err := clientFor(srv).Do(req)
	if err != nil || resp.StatusCode >= 400 {
		if resp != nil {
			resp.Body.Close()
		}
		http.NotFound(w, r)
		return
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Cache-Control", "public, max-age=86400")
	_, _ = io.Copy(w, resp.Body)
}
