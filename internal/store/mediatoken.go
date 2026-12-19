package store

import (
	"net/url"
	"regexp"
	"strings"
)

// A Jellyfin/Emby stream address: /Videos/<id>/… or /Audio/<id>/….
var mediaStreamPath = regexp.MustCompile(`(?i)/(?:Videos|Audio)/[^/]+/`)

// IsMediaStream reports whether p is a Jellyfin/Emby stream address.
func IsMediaStream(p string) bool {
	u, err := url.Parse(p)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && mediaStreamPath.MatchString(u.Path)
}

// StripMediaToken drops the access token (api_key) from a Jellyfin/Emby
// stream address. The history keeps addresses without it, so the token is
// never synced and a replay is signed with the session current at the time
// (the player adds it back). Other addresses come back unchanged.
func StripMediaToken(p string) string {
	if !strings.Contains(p, "api_key=") {
		return p
	}
	u, err := url.Parse(p)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !mediaStreamPath.MatchString(u.Path) {
		return p
	}
	q := u.Query()
	if !q.Has("api_key") {
		return p
	}
	q.Del("api_key")
	u.RawQuery = q.Encode()
	return u.String()
}

// stripHistoryTokens upgrades a history saved with tokens in its addresses,
// keeping the newest entry where two then name the same address.
func stripHistoryTokens(hist []HistoryEntry) []HistoryEntry {
	seen := map[string]bool{}
	out := hist[:0]
	for _, h := range hist {
		h.Path = StripMediaToken(h.Path)
		if seen[h.Path] {
			continue
		}
		seen[h.Path] = true
		out = append(out, h)
	}
	return out
}
