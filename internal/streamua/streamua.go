// Package streamua knows the User-Agent an address has to be asked with: a
// media server's own (its 自定义 User-Agent), or one a server said a link
// needs. Everything that opens a stream outside package vfs (mpv, the
// preview mpv, MediaInfo, the tag reader, the speed test) asks here, so a
// drive that ties a link to the client sees one and the same client.
package streamua

import (
	"net/http"
	"strings"
	"sync"
)

var (
	mu     sync.RWMutex
	lookup func(url string) string
	noted  = map[string]string{}
	order  []string
)

const keepNoted = 64

// SetLookup sets what finds the server an address belongs to and returns
// its User-Agent ("" for none).
func SetLookup(f func(url string) string) {
	mu.Lock()
	lookup = f
	mu.Unlock()
}

// Note remembers that url has to be asked as ua (a .strm's link).
func Note(url, ua string) {
	if url == "" || ua == "" {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if _, ok := noted[url]; !ok {
		order = append(order, url)
		if len(order) > keepNoted {
			delete(noted, order[0])
			order = order[1:]
		}
	}
	noted[url] = ua
}

// For is the User-Agent to ask url with, "" for the caller's own.
func For(url string) string {
	l := strings.ToLower(url)
	if !strings.HasPrefix(l, "http://") && !strings.HasPrefix(l, "https://") {
		return ""
	}
	mu.RLock()
	ua, f := noted[url], lookup
	mu.RUnlock()
	if ua == "" && f != nil {
		ua = f(url)
	}
	return ua
}

// Clean makes ua fit for a header: one line, trimmed.
func Clean(ua string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, ua))
}

// Transport asks as UA (or, when it is empty, as For says) unless the
// request names a User-Agent itself. Redirects go through it too.
type Transport struct {
	Base http.RoundTripper
	UA   string
}

func (t Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	base := t.Base
	if base == nil {
		base = http.DefaultTransport
	}
	if r.Header.Get("User-Agent") == "" {
		ua := t.UA
		if ua == "" {
			// A redirect is asked as the address it came from was.
			first := r
			for first.Response != nil && first.Response.Request != nil {
				first = first.Response.Request
			}
			ua = For(first.URL.String())
		}
		if ua != "" {
			r = r.Clone(r.Context())
			r.Header.Set("User-Agent", ua)
		}
	}
	return base.RoundTrip(r)
}
