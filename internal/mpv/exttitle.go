package mpv

import (
	"net/url"
	"path"
	"strings"
)

// externalTitle names an external track. mpv names one after the end of
// its address, unescaped once: for a subtitle opened through the gateway
// that is the file's name still escaped as the server lists it
// ("%5BGroup%5D%20Show%20-%2001.SC.ass"), or "srv-1?target=…" when the
// address had no slash to cut at. Such a track gets the file's name, as a
// local one has; a title of its own stays.
func externalTitle(title, file string, external bool) string {
	if !external || file == "" || !strings.Contains(file, "/stream/") {
		return title
	}
	u, err := url.Parse(file)
	if err != nil {
		return title
	}
	q := u.Query()
	for _, k := range []string{"target", "path"} {
		v := q.Get(k)
		if v == "" {
			continue
		}
		raw := path.Base(strings.ReplaceAll(v, "\\", "/"))
		name := raw
		if dec, err := url.PathUnescape(raw); err == nil {
			name = dec
		}
		if name == "" || name == "." || name == "/" {
			return title
		}
		if title == "" || strings.Contains(title, "?") || title == raw || title == name || unescaped(title) == name {
			return name
		}
		return title
	}
	return title
}

func unescaped(s string) string {
	if dec, err := url.PathUnescape(s); err == nil {
		return dec
	}
	return s
}
