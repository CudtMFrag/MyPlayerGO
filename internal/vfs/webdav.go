package vfs

import (
	"crypto/tls"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/drives"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/streamua"
)

var (
	httpStrict   = &http.Client{Timeout: 15 * time.Second, Transport: newTransport(false), CheckRedirect: keepTokensHome}
	httpInsecure = &http.Client{Timeout: 15 * time.Second, Transport: newTransport(true), CheckRedirect: keepTokensHome}
	// Streaming clients have no overall timeout: a film streams for hours.
	streamStrict   = &http.Client{Transport: newTransport(false), CheckRedirect: keepTokensHome}
	streamInsecure = &http.Client{Transport: newTransport(true), CheckRedirect: keepTokensHome}
)

// tokenHeaders are the media servers' own login headers; Go drops only
// Authorization and cookies on a redirect to another host.
var tokenHeaders = []string{"X-Plex-Token", "X-Emby-Token", "X-MediaBrowser-Token", "X-Emby-Authorization"}

// keepTokensHome follows redirects (at most 10, as Go does) but sends no
// login header to another host, nor over plain HTTP after HTTPS.
func keepTokensHome(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return errors.New("stopped after 10 redirects")
	}
	first := via[0].URL
	if !strings.EqualFold(req.URL.Host, first.Host) || (first.Scheme == "https" && req.URL.Scheme != "https") {
		for _, h := range tokenHeaders {
			req.Header.Del(h)
		}
		req.Header.Del("Authorization")
	}
	return nil
}

func newTransport(insecure bool) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConnsPerHost = 8
	t.ResponseHeaderTimeout = 15 * time.Second
	if insecure {
		t.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // user opted in for self-signed NAS certificates
	}
	return t
}

func clientFor(srv store.MountServer) *http.Client {
	if srv.SkipTLSVerify {
		return asUA(httpInsecure, srv)
	}
	return asUA(httpStrict, srv)
}

func streamClientFor(srv store.MountServer) *http.Client {
	if srv.SkipTLSVerify {
		return asUA(streamInsecure, srv)
	}
	return asUA(streamStrict, srv)
}

// driveTimeout is how long a cloud drive's answer may take: OpenList may
// have to start first, and the drive itself is slow at times.
const driveTimeout = 60 * time.Second

// IsDrive says srv is a cloud drive (package drives).
func IsDrive(srv store.MountServer) bool { return srv.Protocol == "WebDAV" && drives.IsHost(EndpointOf(srv).Host) }

// asUA is c asking under srv's own User-Agent (same connections); for a
// cloud drive it is one that reaches it.
func asUA(c *http.Client, srv store.MountServer) *http.Client {
	if IsDrive(srv) {
		own := *c
		own.Transport = drives.Transport{Base: c.Transport}
		if own.Timeout > 0 {
			own.Timeout = driveTimeout
		}
		return &own
	}
	ua := streamua.Clean(srv.UserAgent)
	if ua == "" {
		return c
	}
	own := *c
	own.Transport = streamua.Transport{Base: c.Transport, UA: ua}
	return &own
}

type davMultistatus struct {
	Responses []davResponse `xml:"response"`
}

type davResponse struct {
	Href     string        `xml:"href"`
	Propstat []davPropstat `xml:"propstat"`
}

type davPropstat struct {
	Prop   davProp `xml:"prop"`
	Status string  `xml:"status"`
}

type davProp struct {
	DisplayName   string `xml:"displayname"`
	ContentLength string `xml:"getcontentlength"`
	LastModified  string `xml:"getlastmodified"`
	ResourceType  struct {
		Collection *struct{} `xml:"collection"`
	} `xml:"resourcetype"`
}

const propfindBody = `<?xml version="1.0" encoding="utf-8"?><d:propfind xmlns:d="DAV:"><d:prop><d:displayname/><d:getcontentlength/><d:getlastmodified/><d:resourcetype/></d:prop></d:propfind>`

func webdavURL(srv store.MountServer, p string) string {
	base := EndpointOf(srv).BaseURL("WebDAV")
	u := base
	for _, part := range strings.Split(strings.Trim(p, "/"), "/") {
		if part != "" {
			u += "/" + url.PathEscape(part)
		}
	}
	return u + "/"
}

func propfind(srv store.MountServer, target, depth string) (*davMultistatus, error) {
	req, err := http.NewRequest("PROPFIND", target, strings.NewReader(propfindBody))
	if err != nil {
		return nil, userErr(i18n.T("vfs.err.badAddress"), err)
	}
	req.Header.Set("Depth", depth)
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	davAuth(req, srv)
	resp, err := clientFor(srv).Do(req)
	if err != nil {
		return nil, Humanize(err, EndpointOf(srv).Port)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, httpStatusErr(resp.StatusCode, "WebDAV")
	}
	if resp.StatusCode != 207 {
		return nil, &UserError{Message: i18n.T("vfs.err.notWebdav"), Detail: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, Humanize(err, 0)
	}
	var ms davMultistatus
	if err := xml.Unmarshal(body, &ms); err != nil {
		return nil, userErr(i18n.T("vfs.err.badWebdavData"), err)
	}
	return &ms, nil
}

func listWebDAV(srv store.MountServer, gatewayBase, p string) ([]Entry, error) {
	target := webdavURL(srv, p)
	ms, err := propfind(srv, target, "1")
	if err != nil {
		return nil, err
	}
	self, _ := url.Parse(target)
	type davDirCand struct {
		idx   int
		name  string
		child string
		abs   string
		mod   int64
	}
	var out []Entry
	var dirs []davDirCand
	for _, r := range ms.Responses {
		href, err := url.Parse(strings.TrimSpace(r.Href))
		if err != nil {
			continue
		}
		abs := self.ResolveReference(href)
		if strings.TrimRight(abs.Path, "/") == strings.TrimRight(self.Path, "/") {
			continue
		}
		var prop davProp
		for _, ps := range r.Propstat {
			if ps.Status == "" || strings.Contains(ps.Status, " 200") {
				prop = ps.Prop
				break
			}
		}
		name := prop.DisplayName
		if name == "" {
			name = path.Base(strings.TrimRight(abs.Path, "/"))
			if dec, err := url.PathUnescape(name); err == nil {
				name = dec
			}
		}
		if strings.HasPrefix(name, ".") {
			continue
		}
		var mod int64
		if t, err := http.ParseTime(prop.LastModified); err == nil {
			mod = t.UnixMilli()
		}
		child := joinPath(p, name)
		if prop.ResourceType.Collection != nil || strings.HasSuffix(href.Path, "/") {
			if strings.EqualFold(name, "BDMV") {
				// Current folder itself is a Blu-ray disc root.
				discURL := strings.TrimRight(target, "/")
				discName := path.Base(strings.TrimRight(self.Path, "/"))
				if dec, err := url.PathUnescape(discName); err == nil {
					discName = dec
				}
				m := BuildMediaItemFromPath(discURL, discName, 0, srv.ID, "", "", true)
				return []Entry{{Name: discName, Path: p, Kind: "disc", ModTime: mod, Media: &m}}, nil
			}
			if strings.EqualFold(name, "CERTIFICATE") {
				continue
			}
			dirs = append(dirs, davDirCand{idx: len(out), name: name, child: child, abs: strings.TrimRight(abs.String(), "/"), mod: mod})
			out = append(out, Entry{Name: name, Path: child, Kind: "folder", ModTime: mod})
			continue
		}
		ext := strings.ToLower(path.Ext(name))
		if !videoExts[ext] && !audioExts[ext] {
			continue
		}
		size, _ := strconv.ParseInt(strings.TrimSpace(prop.ContentLength), 10, 64)
		stream := fmt.Sprintf("%s/stream/webdav/%s?target=%s", gatewayBase, url.PathEscape(srv.ID), url.QueryEscape(abs.String()))
		m := BuildMediaItemFromPath(abs.String(), name, size, srv.ID, "", stream, false)
		out = append(out, Entry{Name: name, Path: child, Kind: kindForExt(ext), Size: size, ModTime: mod, Media: &m})
	}
	// Probe likely Blu-ray disc folders (or small listings) concurrently.
	if len(dirs) > 0 {
		var wg sync.WaitGroup
		sem := make(chan struct{}, 6)
		for _, d := range dirs {
			// Each look is a request to the drive's own service.
			if (len(dirs) > 16 || IsDrive(srv)) && !looksLikeDiscFolder(d.name) {
				continue
			}
			wg.Add(1)
			go func(d davDirCand) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if isDAVBdmv(srv, d.abs) {
					m := BuildMediaItemFromPath(d.abs, d.name, 0, srv.ID, "", "", true)
					out[d.idx] = Entry{Name: d.name, Path: d.child, Kind: "disc", ModTime: d.mod, Media: &m}
				}
			}(d)
		}
		wg.Wait()
	}
	return out, nil
}

func looksLikeDiscFolder(name string) bool {
	l := strings.ToLower(name)
	for _, kw := range []string{"bdmv", "bluray", "blu-ray", "uhd", "complete", "原盘", "蓝光"} {
		if strings.Contains(l, kw) {
			return true
		}
	}
	return false
}

func isDAVBdmv(srv store.MountServer, baseURL string) bool {
	key := "dav|" + srv.ID + "|" + baseURL
	bdmvDirCache.Lock()
	if c, ok := bdmvDirCache.m[key]; ok && time.Since(c.at) < 2*time.Minute {
		bdmvDirCache.Unlock()
		return c.isBDMV
	}
	bdmvDirCache.Unlock()

	found := false
	req, err := http.NewRequest(http.MethodHead, strings.TrimRight(baseURL, "/")+"/BDMV/index.bdmv", nil)
	if err == nil {
		davAuth(req, srv)
		if resp, err := clientFor(srv).Do(req); err == nil {
			resp.Body.Close()
			found = resp.StatusCode >= 200 && resp.StatusCode < 300
		}
	}
	bdmvDirCache.Lock()
	bdmvDirCache.m[key] = bdmvCacheItem{isBDMV: found, at: time.Now()}
	bdmvDirCache.Unlock()
	return found
}

// ListWebDAV is the flat scan used by the library wall.
func ListWebDAV(srv store.MountServer, gatewayBase string) ([]MediaItem, error) {
	return Scan(srv, gatewayBase, 300)
}

func checkWebDAV(srv store.MountServer) error {
	_, err := propfind(srv, webdavURL(srv, "/"), "0")
	return err
}
