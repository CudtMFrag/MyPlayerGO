// Package iptv reads IPTV playlists (M3U/M3U8) and XMLTV programme guides
// and keeps the user's live-TV sources, favourites and last channels.
package iptv

import (
	"bufio"
	"crypto/sha1"
	"encoding/hex"
	"io"
	"net/url"
	"path"
	"strconv"
	"strings"
)

// Channel is one entry of a playlist.
type Channel struct {
	ID       string `json:"id"`
	SourceID string `json:"sourceId"`
	// Number is the channel's number: tvg-chno when the playlist gives it,
	// else its position in the playlist (from 1).
	Number    int    `json:"number"`
	Name      string `json:"name"`
	TvgID     string `json:"tvgId,omitempty"`
	TvgName   string `json:"tvgName,omitempty"`
	Logo      string `json:"logo,omitempty"`
	Group     string `json:"group,omitempty"`
	URL       string `json:"url"`
	UserAgent string `json:"userAgent,omitempty"`
	Referrer  string `json:"referrer,omitempty"`
}

// Playlist is a parsed M3U file.
type Playlist struct {
	// EpgURLs are the guides the playlist's header names (url-tvg,
	// x-tvg-url, tvg-url; each may list several, comma separated).
	EpgURLs  []string  `json:"epgUrls,omitempty"`
	Channels []Channel `json:"channels"`
}

// ParseM3U reads an M3U/M3U8 playlist. sourceID seeds the channels' IDs,
// which stay the same across refreshes as long as a channel keeps its
// tvg-id (or name) and group. A file that is not an extended M3U still
// gives one channel per URL line.
func ParseM3U(r io.Reader, sourceID string) (Playlist, error) {
	var pl Playlist
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)

	var cur *Channel
	seen := map[string]int{}
	first := true
	explicitNo := false
	for sc.Scan() {
		line := sc.Text()
		if first {
			line = strings.TrimPrefix(line, string(rune(0xFEFF)))
			first = false
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if line[0] == '#' {
			tag, rest := splitTag(line)
			switch tag {
			case "#EXTM3U":
				attrs, _ := parseAttrs(rest)
				for _, k := range []string{"url-tvg", "x-tvg-url", "tvg-url"} {
					for _, u := range strings.Split(attrs[k], ",") {
						if u = strings.TrimSpace(u); u != "" && !containsStr(pl.EpgURLs, u) {
							pl.EpgURLs = append(pl.EpgURLs, u)
						}
					}
				}
			case "#EXTINF":
				attrs, title := parseAttrs(rest)
				c := Channel{
					TvgID:   strings.TrimSpace(attrs["tvg-id"]),
					TvgName: strings.TrimSpace(attrs["tvg-name"]),
					Logo:    strings.TrimSpace(firstNonEmpty(attrs["tvg-logo"], attrs["logo"])),
					Group:   strings.TrimSpace(attrs["group-title"]),
					Name:    strings.TrimSpace(title),
				}
				if n, err := strconv.Atoi(strings.TrimSpace(firstNonEmpty(attrs["tvg-chno"], attrs["channel-number"]))); err == nil && n > 0 {
					c.Number = n
					explicitNo = true
				}
				if c.Name == "" {
					c.Name = c.TvgName
				}
				if ua := attrs["http-user-agent"]; ua != "" {
					c.UserAgent = ua
				}
				if ref := firstNonEmpty(attrs["http-referrer"], attrs["http-referer"]); ref != "" {
					c.Referrer = ref
				}
				cur = &c
			case "#EXTGRP":
				if cur != nil && cur.Group == "" {
					cur.Group = strings.TrimSpace(rest)
				}
			case "#EXTVLCOPT":
				if cur == nil {
					cur = &Channel{}
				}
				k, v, ok := strings.Cut(rest, "=")
				if !ok {
					break
				}
				switch strings.ToLower(strings.TrimSpace(k)) {
				case "http-user-agent":
					cur.UserAgent = strings.TrimSpace(v)
				case "http-referrer", "http-referer":
					cur.Referrer = strings.TrimSpace(v)
				}
			}
			// #KODIPROP, #EXT-X-*, #PLAYLIST and other comments: ignored.
			continue
		}

		// A URL line closes the entry.
		c := Channel{}
		if cur != nil {
			c = *cur
		}
		cur = nil
		u, ua, ref := splitPipeHeaders(line)
		if u == "" {
			continue
		}
		c.URL = u
		if c.UserAgent == "" {
			c.UserAgent = ua
		}
		if c.Referrer == "" {
			c.Referrer = ref
		}
		if c.Name == "" {
			c.Name = nameFromURL(u)
		}
		c.SourceID = sourceID
		base := sourceID + "\x00" + firstNonEmpty(c.TvgID, c.Name) + "\x00" + c.Group
		seen[base]++
		if n := seen[base]; n > 1 {
			base += "\x00" + strconv.Itoa(n)
		}
		c.ID = channelID(base)
		pl.Channels = append(pl.Channels, c)
	}
	if err := sc.Err(); err != nil {
		return pl, err
	}
	if !explicitNo {
		for i := range pl.Channels {
			pl.Channels[i].Number = i + 1
		}
	} else {
		// Entries without tvg-chno follow the highest number so far.
		next := 1
		for i := range pl.Channels {
			if pl.Channels[i].Number > 0 {
				next = pl.Channels[i].Number + 1
				continue
			}
			pl.Channels[i].Number = next
			next++
		}
	}
	if pl.Channels == nil {
		pl.Channels = []Channel{}
	}
	return pl, nil
}

func channelID(base string) string {
	h := sha1.Sum([]byte(base))
	return "ch-" + hex.EncodeToString(h[:8])
}

// splitTag splits "#EXTINF:-1 a=b,Title" into "#EXTINF" and "-1 a=b,Title".
func splitTag(line string) (string, string) {
	i := strings.IndexAny(line, ": ")
	if i < 0 {
		return strings.ToUpper(line), ""
	}
	return strings.ToUpper(line[:i]), strings.TrimSpace(line[i+1:])
}

// parseAttrs reads `-1 key="value" key2=value2,Title`: the attributes and
// the title after the first comma outside quotes. Keys are lower-cased.
func parseAttrs(s string) (map[string]string, string) {
	attrs := map[string]string{}
	i := 0
	n := len(s)
	// The duration ("-1", "0") before the attributes.
	for i < n && s[i] != ' ' && s[i] != '\t' && s[i] != ',' {
		if s[i] == '=' {
			// No duration: the first token is already an attribute.
			i = 0
			break
		}
		i++
	}
	for i < n {
		for i < n && (s[i] == ' ' || s[i] == '\t') {
			i++
		}
		if i >= n {
			break
		}
		if s[i] == ',' {
			return attrs, strings.TrimSpace(s[i+1:])
		}
		ks := i
		for i < n && s[i] != '=' && s[i] != ' ' && s[i] != '\t' && s[i] != ',' {
			i++
		}
		key := strings.ToLower(s[ks:i])
		if i >= n || s[i] != '=' {
			// A bare word: skip it.
			continue
		}
		i++ // '='
		var val string
		if i < n && (s[i] == '"' || s[i] == '\'') {
			q := s[i]
			i++
			vs := i
			for i < n && s[i] != q {
				i++
			}
			val = s[vs:i]
			if i < n {
				i++
			}
		} else {
			vs := i
			for i < n && s[i] != ' ' && s[i] != '\t' && s[i] != ',' {
				i++
			}
			val = s[vs:i]
		}
		if key != "" {
			attrs[key] = val
		}
	}
	return attrs, ""
}

// splitPipeHeaders reads Kodi's `URL|User-Agent=x&Referer=y` form.
func splitPipeHeaders(line string) (u, ua, ref string) {
	u, rest, ok := strings.Cut(line, "|")
	u = strings.TrimSpace(u)
	if !ok {
		return u, "", ""
	}
	for _, kv := range strings.Split(rest, "&") {
		k, v, _ := strings.Cut(kv, "=")
		if dv, err := url.QueryUnescape(v); err == nil {
			v = dv
		}
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "user-agent":
			ua = v
		case "referer", "referrer":
			ref = v
		}
	}
	return u, ua, ref
}

func nameFromURL(u string) string {
	if pu, err := url.Parse(u); err == nil && pu.Path != "" {
		b := path.Base(pu.Path)
		if b != "/" && b != "." {
			return strings.TrimSuffix(b, path.Ext(b))
		}
		return pu.Host
	}
	return u
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
