package vfs

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// A fake Plex Media Server: two libraries (films, shows), a film with a
// logo and streams, a show with one season of two episodes, markers.
type fakePlex struct {
	*httptest.Server
	mu    sync.Mutex
	calls []string // "<path>?<query>" of every request
}

const plexTok = "tok-plex"

func (f *fakePlex) log() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func newFakePlex(t *testing.T) *fakePlex {
	t.Helper()
	f := &fakePlex{}
	film := map[string]any{
		"ratingKey": "101", "key": "/library/metadata/101", "type": "movie", "title": "Arrival", "originalTitle": "Arrival",
		"year": 2016, "summary": " A linguist. ", "thumb": "/library/metadata/101/thumb/1", "art": "/library/metadata/101/art/1",
		"duration": 6960000, "viewOffset": 1200000, "addedAt": 1700000000, "originallyAvailableAt": "2016-11-11",
		"contentRating": "PG-13", "audienceRating": 8.2, "rating": 9.4, "ratingImage": "rottentomatoes://image.rating.ripe", "studio": "Lava Bear",
		"Genre": []any{map[string]any{"tag": "Sci-Fi"}}, "Role": []any{map[string]any{"id": 7, "tag": "Amy Adams", "role": "Louise", "thumb": "https://metadata-static.plex.tv/p/amy.jpg"}},
		"Director": []any{map[string]any{"id": "8", "tag": "Denis Villeneuve"}},
		"Image":    []any{map[string]any{"type": "clearLogo", "url": "/library/metadata/101/clearLogo/1"}},
		"Guid":     []any{map[string]any{"id": "imdb://tt2543164"}, map[string]any{"id": "tmdb://329865"}},
		"Media": []any{map[string]any{"id": 501, "duration": 6960000, "bitrate": 24000, "container": "mkv", "Part": []any{map[string]any{
			"id": 601, "key": "/library/parts/601/1700000000/file.mkv", "file": "/data/movies/Arrival (2016)/Arrival.mkv", "size": 20000000000, "container": "mkv",
			"Stream": []any{
				map[string]any{"streamType": 1, "index": 0, "codec": "hevc", "width": 3840, "height": 2160, "bitDepth": 10, "colorTrc": "smpte2084", "DOVIPresent": true, "DOVIProfile": 8, "frameRate": 23.976},
				map[string]any{"streamType": 2, "index": 1, "codec": "truehd", "channels": 8, "languageCode": "eng", "default": true, "displayTitle": "English (TRUEHD 7.1)"},
				map[string]any{"streamType": 3, "index": 2, "codec": "srt", "languageCode": "chi", "key": "/library/streams/9"},
			},
		}}}},
	}
	show := map[string]any{"ratingKey": "200", "key": "/library/metadata/200/children", "type": "show", "title": "Severance", "thumb": "/library/metadata/200/thumb/1", "art": "/library/metadata/200/art/1", "childCount": 1, "leafCount": 2, "viewedLeafCount": 1,
		"Image": []any{map[string]any{"type": "clearLogo", "url": "/library/metadata/200/clearLogo/1"}}}
	season := map[string]any{"ratingKey": "210", "type": "season", "title": "Season 1", "index": 1, "parentRatingKey": "200", "parentTitle": "Severance", "leafCount": 2, "viewedLeafCount": 1}
	ep := func(rk string, idx int, watched bool) map[string]any {
		m := map[string]any{"ratingKey": rk, "type": "episode", "title": "Episode " + strconv.Itoa(idx), "index": idx, "parentIndex": 1, "parentRatingKey": "210", "parentTitle": "Season 1",
			"grandparentRatingKey": "200", "grandparentTitle": "Severance", "grandparentThumb": "/library/metadata/200/thumb/1", "thumb": "/library/metadata/" + rk + "/thumb/1", "duration": 3000000,
			"Media":  []any{map[string]any{"id": 700 + idx, "Part": []any{map[string]any{"id": 800 + idx, "key": fmt.Sprintf("/library/parts/%d/1/file.mkv", 800+idx), "file": fmt.Sprintf("/data/tv/Severance/S01E0%d.mkv", idx), "size": 1000}}}},
			"Marker": []any{map[string]any{"type": "intro", "startTimeOffset": 60000, "endTimeOffset": 120000}, map[string]any{"type": "credits", "startTimeOffset": 2900000, "endTimeOffset": 3000000}}}
		if watched {
			m["viewCount"] = 1
		}
		return m
	}
	e1, e2 := ep("211", 1, true), ep("212", 2, false)
	meta := map[string]map[string]any{"101": film, "200": show, "210": season, "211": e1, "212": e2}
	mc := func(w http.ResponseWriter, v map[string]any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"MediaContainer": v})
	}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls = append(f.calls, r.URL.Path+"?"+r.URL.RawQuery)
		f.mu.Unlock()
		if r.URL.Path == "/identity" {
			mc(w, map[string]any{"machineIdentifier": "abc", "version": "1.41.0"})
			return
		}
		if r.Header.Get("X-Plex-Token") != plexTok || r.Header.Get("X-Plex-Client-Identifier") == "" {
			http.Error(w, "no", 401)
			return
		}
		p := r.URL.Path
		q := r.URL.Query()
		switch {
		case p == "/":
			mc(w, map[string]any{"machineIdentifier": "abc", "version": "1.41.0", "friendlyName": "Living Room"})
		case p == "/library/sections":
			mc(w, map[string]any{"Directory": []any{
				map[string]any{"key": "1", "type": "movie", "title": "Films", "composite": "/library/sections/1/composite/1"},
				map[string]any{"key": "2", "type": "show", "title": "Shows", "art": "/library/sections/2/art/1"},
			}})
		case p == "/library/sections/1/all":
			if q.Get("X-Plex-Container-Size") == "0" {
				mc(w, map[string]any{"totalSize": 1})
				return
			}
			mc(w, map[string]any{"totalSize": 1, "Metadata": []any{film}})
		case p == "/library/sections/2/all":
			if q.Get("X-Plex-Container-Size") == "0" {
				n := 1
				if q.Get("type") == "4" {
					n = 2
				}
				mc(w, map[string]any{"totalSize": n})
				return
			}
			if q.Get("type") == "4" {
				mc(w, map[string]any{"totalSize": 2, "Metadata": []any{e2, e1}})
				return
			}
			mc(w, map[string]any{"totalSize": 1, "Metadata": []any{show}})
		case p == "/library/sections/1/genre":
			mc(w, map[string]any{"Directory": []any{map[string]any{"key": "55", "title": "Sci-Fi"}}})
		case p == "/library/sections/2/genre":
			mc(w, map[string]any{"Directory": []any{map[string]any{"key": "66", "title": "Drama"}}})
		case p == "/library/onDeck":
			mc(w, map[string]any{"Metadata": []any{film, e2}})
		case p == "/hubs/search":
			mc(w, map[string]any{"Hub": []any{map[string]any{"type": "movie", "Metadata": []any{film}}, map[string]any{"type": "show", "Metadata": []any{show}}}})
		case p == "/library/metadata/200/children":
			mc(w, map[string]any{"Metadata": []any{map[string]any{"title": "All episodes", "type": "season"}, season}})
		case p == "/library/metadata/210/children", p == "/library/metadata/200/allLeaves":
			mc(w, map[string]any{"Metadata": []any{e1, e2}})
		case strings.HasPrefix(p, "/library/metadata/"):
			var out []any
			for _, id := range strings.Split(strings.TrimPrefix(p, "/library/metadata/"), ",") {
				if m, ok := meta[id]; ok {
					out = append(out, m)
				}
			}
			if out == nil {
				http.NotFound(w, r)
				return
			}
			mc(w, map[string]any{"Metadata": out})
		case p == "/:/timeline", p == "/:/scrobble", p == "/:/unscrobble":
			mc(w, map[string]any{})
		case p == "/photo/:/transcode":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("img:" + q.Get("url") + ":" + q.Get("width") + ":" + q.Get("format")))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	// plex.tv too: no test leaves the machine.
	oldTV, oldClients := plexTVBase, plexClientsBase
	plexTVBase, plexClientsBase = f.URL, f.URL
	t.Cleanup(func() { plexTVBase, plexClientsBase = oldTV, oldClients })
	return f
}

func plexServer(t *testing.T, f *fakePlex) store.MountServer {
	u, _ := url.Parse(f.URL)
	port, _ := strconv.Atoi(u.Port())
	return store.MountServer{ID: "px", Name: "Plex Home", Protocol: "Plex", Scheme: "http", Host: u.Hostname(), Port: port, Username: "me", Password: plexTok}
}

func TestPlexTestServer(t *testing.T) {
	f := newFakePlex(t)
	srv := plexServer(t, f)
	if r := TestServer(srv); !r.OK || r.ServerName != "Living Room" || r.Version != "1.41.0" {
		t.Fatalf("with token: %+v", r)
	}
	srv.Password = ""
	if r := TestServer(srv); !r.OK || !strings.Contains(r.Message, "Plex") {
		t.Fatalf("no token: %+v", r)
	}
	srv.Password = "wrong"
	if r := TestServer(srv); r.OK {
		t.Fatalf("bad token passed: %+v", r)
	}
}

func TestPlexHomeAndItems(t *testing.T) {
	f := newFakePlex(t)
	srv := plexServer(t, f)
	gw := "http://gw"
	old := PlexFavorites
	PlexFavorites = func(id string) []string {
		if id == "px" {
			return []string{"101"}
		}
		return nil
	}
	t.Cleanup(func() { PlexFavorites = old })

	h, err := MediaServerHome(srv, gw)
	if err != nil {
		t.Fatal(err)
	}
	if h.Product != "Plex" || len(h.Views) != 2 || h.Views[0].ID != "s1" || h.Views[0].CollectionType != "movies" || h.Views[1].CollectionType != "tvshows" {
		t.Fatalf("views: %+v", h.Views)
	}
	if h.Views[0].ItemCount != 1 || h.Views[1].ItemCount != 1 || h.Views[1].EpisodeCount != 2 {
		t.Fatalf("counts: %+v", h.Views)
	}
	if len(h.Resume) != 1 || h.Resume[0].ID != "101" || h.Resume[0].PositionSec != 1200 {
		t.Fatalf("resume: %+v", h.Resume)
	}
	if len(h.NextUp) != 1 || h.NextUp[0].ID != "212" || h.NextUp[0].EpisodeLabel != "S01E02" || h.NextUp[0].SeriesID != "200" {
		t.Fatalf("next up: %+v", h.NextUp)
	}
	if len(h.Latest) != 2 || len(h.Favorites) != 1 || !h.Favorites[0].Favorite {
		t.Fatalf("latest %d, favourites %+v", len(h.Latest), h.Favorites)
	}
	film := h.Resume[0]
	if film.Media == nil || !strings.HasSuffix(film.Media.StreamURL, "/library/parts/601/1700000000/file.mkv?X-Plex-Token="+plexTok) || film.Media.RemoteID != "101" || film.Media.ID != "px-101" {
		t.Fatalf("film media: %+v", film.Media)
	}
	if film.LogoURL == "" || !strings.Contains(film.PosterURL, "/proxy/image/px/plex?p=%2Flibrary%2Fmetadata%2F101%2Fthumb%2F1") {
		t.Fatalf("film images: %q %q", film.PosterURL, film.LogoURL)
	}

	// One library, filtered by genre and sorted.
	page, err := MediaServerItems(srv, gw, MSQuery{ParentID: "s1", Types: []string{"Movie"}, SortBy: "added", SortOrder: "desc", Genres: []string{"Sci-Fi"}, Filters: []string{"unplayed"}, Limit: 50})
	if err != nil || page.Total != 1 || page.Items[0].Name != "Arrival" {
		t.Fatalf("library page: %+v %v", page, err)
	}
	found := false
	for _, c := range f.log() {
		if strings.HasPrefix(c, "/library/sections/1/all?") && strings.Contains(c, "genre=55") && strings.Contains(c, "sort=addedAt%3Adesc") && strings.Contains(c, "unwatched=1") && strings.Contains(c, "type=1") {
			found = true
		}
	}
	if !found {
		t.Fatalf("library query not sent as expected: %v", f.log())
	}
	// A genre the library lacks: nothing, not an error.
	if page, err := MediaServerItems(srv, gw, MSQuery{ParentID: "s1", Types: []string{"Movie"}, Genres: []string{"Western"}}); err != nil || len(page.Items) != 0 {
		t.Fatalf("missing genre: %+v %v", page, err)
	}
	// The whole server, films and shows merged by name.
	page, err = MediaServerItems(srv, gw, MSQuery{Recursive: true, Types: []string{"Movie", "Series"}, SortBy: "name"})
	if err != nil || page.Total != 2 || len(page.Items) != 2 || page.Items[0].Name != "Arrival" || page.Items[1].Type != "Series" {
		t.Fatalf("merged: %+v %v", page, err)
	}
	// Search, favourites, children.
	if page, _ := MediaServerItems(srv, gw, MSQuery{Search: "a", Types: []string{"Movie"}}); len(page.Items) != 1 || page.Items[0].ID != "101" {
		t.Fatalf("search: %+v", page)
	}
	if page, _ := MediaServerItems(srv, gw, MSQuery{Filters: []string{"favorite"}, Types: []string{"Movie", "Series"}}); len(page.Items) != 1 || page.Items[0].ID != "101" {
		t.Fatalf("favourites: %+v", page)
	}
	seasons, err := MediaServerSeasons(srv, gw, "200")
	if err != nil || len(seasons) != 1 || seasons[0].ID != "210" || seasons[0].UnplayedCount != 1 {
		t.Fatalf("seasons: %+v %v", seasons, err)
	}
	eps, _ := MediaServerEpisodes(srv, gw, "200", "210")
	if len(eps) != 2 || !eps[0].Played || eps[1].Played {
		t.Fatalf("episodes: %+v", eps)
	}
	next, _ := MediaServerNextUp(srv, gw, "200")
	if next == nil || next.ID != "212" {
		t.Fatalf("next up of the show: %+v", next)
	}
	if c, _ := MediaServerCounts(srv); c.Movies != 1 || c.Series != 1 || c.Episodes != 2 {
		t.Fatalf("counts: %+v", c)
	}
	if g, _ := MediaServerGenres(srv, ""); len(g) != 2 {
		t.Fatalf("genres: %v", g)
	}
}

func TestPlexDetailSkipAndReport(t *testing.T) {
	f := newFakePlex(t)
	srv := plexServer(t, f)
	d, err := MediaServerDetail(srv, "http://gw", "101")
	if err != nil {
		t.Fatal(err)
	}
	if d.Type != "Movie" || d.Overview != "A linguist." || d.CriticRating != 94 || d.Rating != 8.2 || d.Studios[0] != "Lava Bear" || d.PositionSec != 1200 {
		t.Fatalf("detail: %+v", d)
	}
	if len(d.ExternalLinks) != 2 || d.LogoURL == "" || len(d.People) != 2 || d.People[0].ID != "a7" || d.People[1].ID != "d8" {
		t.Fatalf("links/logo/people: %+v %q %+v", d.ExternalLinks, d.LogoURL, d.People)
	}
	if len(d.Sources) != 1 || len(d.Sources[0].Streams) != 3 || d.Sources[0].Name != "Arrival.mkv" {
		t.Fatalf("sources: %+v", d.Sources)
	}
	v, a, s := d.Sources[0].Streams[0], d.Sources[0].Streams[1], d.Sources[0].Streams[2]
	if v.Type != "Video" || v.VideoRangeType != "DOVI" || v.DvProfile != 8 || a.Type != "Audio" || a.Channels != 8 || !a.IsDefault || s.Type != "Subtitle" || !s.IsExternal {
		t.Fatalf("streams: %+v", d.Sources[0].Streams)
	}
	if p, _ := MediaServerPerson(srv, "http://gw", "a7"); p.Name != "Amy Adams" {
		t.Fatalf("person: %+v", p)
	}
	// An episode carries its show's logo.
	if d, _ := MediaServerDetail(srv, "http://gw", "212"); d.LogoURL == "" || d.EpisodeLabel != "S01E02" || d.SeriesName != "Severance" {
		t.Fatalf("episode detail: %+v", d)
	}

	ep, err := MediaServerEpisodeSkip(srv, "212")
	if err != nil || ep.Type != "Episode" || ep.SeriesID != "200" || ep.Season != 1 || ep.Episode != 2 || ep.Source != "plex-markers" || len(ep.Segments) != 2 {
		t.Fatalf("skip: %+v %v", ep, err)
	}
	if ep.Segments[0].Type != "intro" || ep.Segments[0].Start != 60 || ep.Segments[1].Type != "outro" {
		t.Fatalf("segments: %+v", ep.Segments)
	}
	if list, _ := MediaServerSeasonEpisodes(srv, "200", "210"); len(list) != 2 || !strings.Contains(list[1].URL, "/library/parts/802/") {
		t.Fatalf("season episodes: %+v", list)
	}

	if err := ReportPlayback(srv, "101", 600, false); err != nil {
		t.Fatal(err)
	}
	if err := ReportPlayback(srv, "101", 6950, true); err != nil {
		t.Fatal(err)
	}
	var timeline, scrobble bool
	for _, c := range f.log() {
		if strings.HasPrefix(c, "/:/timeline?") && strings.Contains(c, "state=playing") && strings.Contains(c, "time=600000") && strings.Contains(c, "duration=6960000") {
			timeline = true
		}
		if strings.HasPrefix(c, "/:/scrobble?") && strings.Contains(c, "key=101") {
			scrobble = true
		}
	}
	if !timeline || !scrobble {
		t.Fatalf("reports: %v", f.log())
	}
	if u, err := PlexDownloadURL(srv, "101"); err != nil || !strings.Contains(u, "/library/parts/601/") || !strings.HasSuffix(u, "&download=1") {
		t.Fatalf("download url %q %v", u, err)
	}
	if _, err := PlexDownloadURL(srv, "999"); !IsNotFound(err) {
		t.Fatalf("missing item: %v", err)
	}
}

func TestPlexFoldersAndImages(t *testing.T) {
	f := newFakePlex(t)
	srv := plexServer(t, f)
	st := store.NewManager(t.TempDir())
	_ = st.Update(func(s *store.State) { s.Servers = []store.MountServer{srv} })
	gw, err := StartGateway(st)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gw.Close)

	l, err := ListDir(srv, gw.BaseURL, "/")
	if err != nil || len(l.Entries) != 2 || l.Entries[0].Path != "/s1" || l.Entries[0].Kind != "library" {
		t.Fatalf("root: %+v %v", l, err)
	}
	l, err = ListDir(srv, gw.BaseURL, "/s2/200")
	if err != nil || len(l.Entries) != 1 || l.Entries[0].Kind != "season" || l.Crumbs[1].Name != "Shows" || l.Crumbs[2].Name != "Severance" {
		t.Fatalf("show: %+v %v", l, err)
	}
	l, _ = ListDir(srv, gw.BaseURL, "/s2/200/210")
	if len(l.Entries) != 2 || l.Entries[0].Media == nil || l.Entries[0].Media.EpisodeLabel != "S01E01" {
		t.Fatalf("season: %+v", l)
	}
	items, err := Scan(store.MountServer{ID: srv.ID, Name: srv.Name, Protocol: "Plex", Scheme: srv.Scheme, Host: srv.Host, Port: srv.Port, Password: plexTok, LibraryPaths: []string{"/s1", "/s2"}}, gw.BaseURL, 200)
	if err != nil || len(items) != 3 || items[0].Library != "Films" {
		t.Fatalf("scan: %d %v %+v", len(items), err, items)
	}

	get := func(u string) string {
		resp, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var b strings.Builder
		buf := make([]byte, 512)
		for {
			n, err := resp.Body.Read(buf)
			b.Write(buf[:n])
			if err != nil {
				break
			}
		}
		if resp.StatusCode != 200 {
			return fmt.Sprintf("HTTP %d", resp.StatusCode)
		}
		return b.String()
	}
	if got := get(plexImage(gw.BaseURL, srv, "/library/metadata/101/thumb/1", 480)); got != "img:/library/metadata/101/thumb/1:480:" {
		t.Fatalf("image by path: %q", got)
	}
	if got := get(gw.BaseURL + "/proxy/image/px/101?type=Backdrop"); got != "img:/library/metadata/101/art/1:1920:" {
		t.Fatalf("image by item: %q", got)
	}
	if got := get(gw.BaseURL + "/proxy/image/px/101?type=Logo"); got != "img:/library/metadata/101/clearLogo/1:800:png" {
		t.Fatalf("logo by item: %q", got)
	}
}

func TestPlexSignIn(t *testing.T) {
	f := newFakePlex(t)
	u, _ := url.Parse(f.URL)
	var polls int
	tv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/pins":
			_, _ = w.Write([]byte(`{"id":42,"code":"abcd1234"}`))
		case r.URL.Path == "/api/v2/pins/42":
			polls++
			if polls < 2 {
				_, _ = w.Write([]byte(`{"id":42,"authToken":null}`))
				return
			}
			_, _ = w.Write([]byte(`{"id":42,"authToken":"acct-token"}`))
		case r.URL.Path == "/api/v2/user":
			_, _ = w.Write([]byte(`{"username":"alice"}`))
		case r.URL.Path == "/api/v2/resources":
			if r.Header.Get("X-Plex-Token") != "acct-token" {
				http.Error(w, "no", 401)
				return
			}
			res := []map[string]any{
				{"name": "Living Room", "provides": "server", "owned": true, "accessToken": plexTok, "clientIdentifier": "abc", "connections": []any{
					map[string]any{"protocol": "https", "address": "203.0.113.9", "port": 32400, "uri": "https://203-0-113-9.x.plex.direct:32400", "local": false, "relay": false},
					map[string]any{"protocol": "http", "address": u.Hostname(), "port": mustPort(u), "uri": "http://" + u.Host, "local": true, "relay": false},
				}},
				{"name": "A player", "provides": "client,player"},
			}
			_ = json.NewEncoder(w).Encode(res)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(tv.Close)
	oldTV, oldClients := plexTVBase, plexClientsBase
	plexTVBase, plexClientsBase = tv.URL, tv.URL
	t.Cleanup(func() { plexTVBase, plexClientsBase = oldTV, oldClients })

	pin, err := PlexStartSignIn()
	if err != nil || pin.ID != 42 || !strings.Contains(pin.AuthURL, "code=abcd1234") || !strings.Contains(pin.AuthURL, "clientID=") {
		t.Fatalf("pin: %+v %v", pin, err)
	}
	if a, err := PlexCheckSignIn(42); err != nil || a.Token != "" {
		t.Fatalf("still waiting: %+v %v", a, err)
	}
	a, err := PlexCheckSignIn(42)
	if err != nil || a.Token != "acct-token" || a.Username != "alice" {
		t.Fatalf("signed in: %+v %v", a, err)
	}
	servers, err := PlexServers(a.Token)
	if err != nil || len(servers) != 1 {
		t.Fatalf("servers: %+v %v", servers, err)
	}
	s := servers[0]
	if !s.Online || !s.Local || s.Host != u.Hostname() || s.Port != mustPort(u) || s.Token != plexTok || s.Name != "Living Room" {
		t.Fatalf("server: %+v", s)
	}
}

func mustPort(u *url.URL) int {
	n, _ := strconv.Atoi(u.Port())
	return n
}

func TestStripPlexToken(t *testing.T) {
	in := "http://nas:32400/library/parts/601/1700000000/file.mkv?X-Plex-Token=SECRET"
	if got := store.StripMediaToken(in); got != "http://nas:32400/library/parts/601/1700000000/file.mkv" {
		t.Fatalf("strip: %q", got)
	}
	if !store.IsMediaStream(in) || store.MediaTokenParam("Plex") != "X-Plex-Token" {
		t.Fatal("plex stream address not recognised")
	}
}
