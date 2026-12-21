package mpv

import (
	"net/url"
	"path"
	"strings"
)

// externalTitle names an external track. mpv names one after the end of
// its address, which for a subtitle opened through the gateway is
// "srv-1?target=https://…/film.SC.ass": such a track gets the file's name,
// as a local one has.
func externalTitle(title, file string, external bool) string {
	if !external || file == "" || !strings.Contains(file, "/stream/") || (title != "" && !strings.Contains(title, "?")) {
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
		name := path.Base(strings.ReplaceAll(v, "\\", "/"))
		if dec, err := url.PathUnescape(name); err == nil {
			name = dec
		}
		if name != "" && name != "." && name != "/" {
			return name
		}
	}
	return title
}
