package vfs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/streamua"
)

// A .strm item of Emby or Jellyfin is a text file with the address of the
// video, usually on a cloud drive, often behind a reverse proxy that sends
// players on to it. What the plain stream address answers for one differs
// from server to server (the video, a redirect, the text itself, an
// error), so before it plays the server is asked how, and the addresses it
// gives are tried until one answers with a video.

// PlayerUserAgent is what mpv calls itself. The addresses are tried under
// the same name: some drives tie a link to the client that asked for it.
const PlayerUserAgent = "libmpv"

// playerUA is what mpv calls itself to srv.
func playerUA(srv store.MountServer) string {
	if ua := streamua.Clean(srv.UserAgent); ua != "" {
		return ua
	}
	return PlayerUserAgent
}

// strmSources: "server\x00item\x00source" -> whether it is a .strm or
// another remote source, as the listings said.
var strmSources sync.Map

func noteSource(srv store.MountServer, itemID, sourceID, itemPath, srcPath, container, protocol string) {
	strmSources.Store(srv.ID+"\x00"+itemID+"\x00"+sourceID, isStrm(itemPath, srcPath, container, protocol))
}

func isStrm(itemPath, srcPath, container, protocol string) bool {
	return strings.HasSuffix(strings.ToLower(itemPath), ".strm") || strings.HasSuffix(strings.ToLower(srcPath), ".strm") ||
		strings.EqualFold(container, "strm") || strings.EqualFold(protocol, "Http") || isHTTP(srcPath)
}

func isHTTP(p string) bool {
	l := strings.ToLower(p)
	return strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://")
}

// mbStreamIDs reads the item and version out of a stream address.
func mbStreamIDs(stream string) (item, source string) {
	u, err := url.Parse(stream)
	if err != nil {
		return "", ""
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	for i := 0; i+2 < len(parts); i++ {
		if strings.EqualFold(parts[i], "Videos") && strings.EqualFold(parts[i+2], "stream") {
			return parts[i+1], u.Query().Get("MediaSourceId")
		}
	}
	return "", ""
}

type mbPlaySource struct {
	ID                  string            `json:"Id"`
	Path                string            `json:"Path"`
	Protocol            string            `json:"Protocol"`
	Container           string            `json:"Container"`
	DirectStreamURL     string            `json:"DirectStreamUrl"`
	RequiredHTTPHeaders map[string]string `json:"RequiredHttpHeaders"`
}

// mbPlaybackInfo asks the server how to play a version, as a player that
// plays everything as it is.
func mbPlaybackInfo(ctx context.Context, srv store.MountServer, s mbSession, itemID, sourceID string) ([]mbPlaySource, error) {
	q := url.Values{"UserId": {s.userID}, "IsPlayback": {"true"}, "AutoOpenLiveStream": {"true"}, "StartTimeTicks": {"0"}, "MaxStreamingBitrate": {"1000000000"}, "api_key": {s.token}}
	if sourceID != "" {
		q.Set("MediaSourceId", sourceID)
	}
	body, _ := json.Marshal(map[string]any{"DeviceProfile": map[string]any{
		"MaxStreamingBitrate": 1000000000, "MaxStaticBitrate": 1000000000,
		"DirectPlayProfiles":  []map[string]string{{"Type": "Video"}, {"Type": "Audio"}},
		"TranscodingProfiles": []any{}, "ContainerProfiles": []any{}, "CodecProfiles": []any{}, "SubtitleProfiles": []any{},
	}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/Items/%s/PlaybackInfo?%s", mbBase(srv), url.PathEscape(itemID), q.Encode()), bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", playerUA(srv))
	req.Header.Set("X-Emby-Token", s.token)
	req.Header.Set("X-Emby-Authorization", mbAuthHeader+`, Token="`+s.token+`"`)
	req.Header.Set("Authorization", mbAuthHeader+`, Token="`+s.token+`"`)
	resp, err := streamClientFor(srv).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, httpStatusErr(resp.StatusCode, srv.Protocol)
	}
	var out struct {
		MediaSources []mbPlaySource `json:"MediaSources"`
	}
	err = json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(&out)
	return out.MediaSources, err
}

// StrmTarget is where a .strm item plays from.
type StrmTarget struct {
	URL       string
	UserAgent string // when the server asks for one
	Referrer  string
}

// ResolveStrm finds the address that plays the .strm item behind stream (a
// stream address of an Emby or Jellyfin server, signed). ok is false when
// it isn't one, and stream plays as it is. An error says why none of the
// addresses gave a video.
func ResolveStrm(ctx context.Context, srv store.MountServer, stream string) (t StrmTarget, ok bool, err error) {
	if srv.Protocol != "Emby" && srv.Protocol != "Jellyfin" {
		return t, false, nil
	}
	itemID, sourceID := mbStreamIDs(stream)
	if itemID == "" {
		return t, false, nil
	}
	s, err := mbAuth(srv, false)
	if err != nil {
		return t, false, nil // the player says what is wrong
	}
	if known, seen := strmSources.Load(srv.ID + "\x00" + itemID + "\x00" + sourceID); seen {
		if !known.(bool) {
			return t, false, nil
		}
	} else if !lookupStrm(ctx, srv, s, itemID, sourceID) {
		return t, false, nil
	}

	var list []StrmTarget
	add := func(u string, h map[string]string) {
		for _, x := range list {
			if x.URL == u {
				return
			}
		}
		t := StrmTarget{URL: u}
		for k, v := range h {
			switch strings.ToLower(k) {
			case "user-agent":
				t.UserAgent = v
			case "referer", "referrer":
				t.Referrer = v
			}
		}
		list = append(list, t)
	}
	sources, infoErr := mbPlaybackInfo(ctx, srv, s, itemID, sourceID)
	var remote []mbPlaySource
	for _, src := range sources {
		if sourceID != "" && src.ID != sourceID && len(sources) > 1 {
			continue
		}
		if src.DirectStreamURL != "" {
			add(directStreamURL(srv, s, src.DirectStreamURL), nil)
		}
		if isHTTP(src.Path) {
			remote = append(remote, src)
		}
	}
	add(stream, nil)
	for _, src := range remote {
		add(src.Path, src.RequiredHTTPHeaders)
	}
	var last error
	for i := 0; i < len(list); i++ {
		link, err := tryVideo(ctx, srv, list[i])
		if err == nil && link == "" {
			if t = list[i]; t.UserAgent == "" {
				t.UserAgent = streamua.Clean(srv.UserAgent)
			}
			return t, true, nil
		}
		if link != "" {
			add(link, nil) // the server handed out the .strm's own text
			continue
		}
		last = err
		if ctx.Err() != nil {
			break
		}
	}
	if last == nil {
		last = infoErr
	}
	detail := ""
	if last != nil {
		detail = last.Error()
	}
	return t, true, &UserError{Message: i18n.T("vfs.err.strmNoVideo"), Detail: detail}
}

// lookupStrm asks the server about a version no listing told of (a replay
// from the history).
func lookupStrm(ctx context.Context, srv store.MountServer, s mbSession, itemID, sourceID string) bool {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/Users/%s/Items/%s?Fields=Path,MediaSources", mbBase(srv), s.userID, url.PathEscape(itemID)), nil)
	if err != nil {
		return false
	}
	req.Header.Set("X-Emby-Token", s.token)
	req.Header.Set("Authorization", mbAuthHeader+`, Token="`+s.token+`"`)
	resp, err := clientFor(srv).Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var it struct {
		Path         string         `json:"Path"`
		MediaSources []mbPlaySource `json:"MediaSources"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&it) != nil {
		return false
	}
	found := strings.HasSuffix(strings.ToLower(it.Path), ".strm")
	for _, src := range it.MediaSources {
		noteSource(srv, itemID, src.ID, it.Path, src.Path, src.Container, src.Protocol)
		if src.ID == sourceID || sourceID == "" {
			found = found || isStrm(it.Path, src.Path, src.Container, src.Protocol)
		}
	}
	return found
}

// directStreamURL makes a DirectStreamUrl (relative to the server's API)
// absolute and signs it when it goes to the server itself.
func directStreamURL(srv store.MountServer, s mbSession, d string) string {
	if !isHTTP(d) {
		base := mbBase(srv)
		d = "/" + strings.TrimLeft(d, "/")
		if b, err := url.Parse(base); err == nil && b.Path != "" && strings.HasPrefix(strings.ToLower(d), strings.ToLower(b.Path)+"/") {
			d = d[len(b.Path):]
		}
		d = base + d
	}
	u, err := url.Parse(d)
	if err != nil || !OnHTTPServer(srv, d) {
		return d
	}
	for k := range u.Query() {
		if strings.EqualFold(k, "api_key") || strings.EqualFold(k, "ApiKey") || strings.EqualFold(k, "X-Emby-Token") {
			return d
		}
	}
	q := u.Query()
	q.Set("api_key", s.token)
	u.RawQuery = q.Encode()
	return u.String()
}

// tryVideo asks an address for its first bytes, as mpv will. It returns
// the link when they are the text of a .strm, and an error when they are no
// video.
func tryVideo(ctx context.Context, srv store.MountServer, t StrmTarget) (link string, err error) {
	host := t.URL
	if u, e := url.Parse(t.URL); e == nil {
		host = u.Host
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.URL, nil)
	if err != nil {
		return "", fmt.Errorf("%s", host)
	}
	ua := t.UserAgent
	if ua == "" {
		ua = playerUA(srv)
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Range", "bytes=0-")
	if t.Referrer != "" {
		req.Header.Set("Referer", t.Referrer)
	}
	client := streamStrict
	if OnHTTPServer(srv, t.URL) {
		client = streamClientFor(srv)
	}
	resp, err := client.Do(req)
	if err != nil {
		if ue, ok := err.(*url.Error); ok {
			err = ue.Err // without the address, which holds the token
			if u, e := url.Parse(ue.URL); e == nil && u.Host != "" {
				host = u.Host
			}
		}
		return "", fmt.Errorf("%s: %w", host, err)
	}
	defer resp.Body.Close()
	host = resp.Request.URL.Host
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("%s: HTTP %d", host, resp.StatusCode)
	}
	head, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if len(head) == 0 {
		return "", fmt.Errorf("%s: %s", host, i18n.T("vfs.err.strmEmpty"))
	}
	text := strings.TrimSpace(strings.TrimPrefix(string(head), "\ufeff"))
	if !looksText(head) || strings.HasPrefix(text, "#EXTM3U") {
		return "", nil
	}
	first, _, _ := strings.Cut(text, "\n")
	if first = strings.TrimSpace(first); isHTTP(first) {
		return first, nil
	}
	return "", fmt.Errorf("%s: %s", host, i18n.T("vfs.err.strmText"))
}

// looksText: no control bytes, and UTF-8 (the cut end aside).
func looksText(b []byte) bool {
	for _, c := range b {
		if c < 0x20 && c != '\n' && c != '\r' && c != '\t' {
			return false
		}
	}
	for i := 0; i < 4 && len(b) > i; i++ {
		if utf8.Valid(b[:len(b)-i]) {
			return true
		}
	}
	return false
}
