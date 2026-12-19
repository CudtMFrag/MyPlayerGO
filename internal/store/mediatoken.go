package store

import (
	"net/url"
	"regexp"
	"strings"
)

// A media server's stream address: Jellyfin/Emby /Videos/<id>/… or
// /Audio/<id>/…, Plex /library/parts/<id>/….
var mediaStreamPath = regexp.MustCompile(`(?i)/(?:Videos|Audio)/[^/]+/|/library/parts/\d+/`)

// mediaTokenParams are the query parameters that carry a media server's
// access token.
var mediaTokenParams = []string{"api_key", "X-Plex-Token"}

// IsMediaStream reports whether p is a media server's stream address.
func IsMediaStream(p string) bool {
	u, err := url.Parse(p)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && mediaStreamPath.MatchString(u.Path)
}

// MediaTokenParam is the parameter that signs a stream address of the
// protocol.
func MediaTokenParam(protocol string) string {
	if protocol == "Plex" {
		return "X-Plex-Token"
	}
	return "api_key"
}

// StripMediaToken drops the access token (api_key, X-Plex-Token) from a
// media server's stream address. The history keeps addresses without it, so
// the token is never synced and a replay is signed with the session current
// at the time (the player adds it back). Other addresses come back unchanged.
func StripMediaToken(p string) string {
	if !strings.Contains(p, "api_key=") && !strings.Contains(p, "X-Plex-Token=") {
		return p
	}
	u, err := url.Parse(p)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !mediaStreamPath.MatchString(u.Path) {
		return p
	}
	q := u.Query()
	found := false
	for _, k := range mediaTokenParams {
		if q.Has(k) {
			q.Del(k)
			found = true
		}
	}
	if !found {
		return p
	}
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
