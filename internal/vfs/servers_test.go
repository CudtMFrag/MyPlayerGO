package vfs

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/net/webdav"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

func serverFor(protocol, rawURL string) store.MountServer {
	u, _ := url.Parse(rawURL)
	port, _ := strconv.Atoi(u.Port())
	return store.MountServer{ID: "s1", Name: "Test", Protocol: protocol, Scheme: u.Scheme, Host: u.Hostname(), Port: port, Path: u.Path}
}

// A fake MediaBrowser (Jellyfin/Emby) API.
func fakeMediaServer(t *testing.T, product string) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/System/Info/Public", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"ServerName": "Living Room", "Version": "10.10.3", "ProductName": product})
	})
	mux.HandleFunc("/Users/AuthenticateByName", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["Username"] != "alice" || body["Pw"] != "secret" {
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"AccessToken": "tok123", "User": map[string]string{"Id": "u1"}})
	})
	auth := func(r *http.Request) bool { return r.Header.Get("X-Emby-Token") == "tok123" }
	mux.HandleFunc("/Users/u1/Views", func(w http.ResponseWriter, r *http.Request) {
		if !auth(r) {
			w.WriteHeader(401)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{
			{"Id": "lib-movies", "Name": "电影", "CollectionType": "movies", "IsFolder": true, "ImageTags": map[string]string{"Primary": "x"}},
			{"Id": "lib-tv", "Name": "剧集", "CollectionType": "tvshows", "IsFolder": true},
		}})
	})
	mux.HandleFunc("/Users/u1/Items/", func(w http.ResponseWriter, r *http.Request) {
		names := map[string]string{"s1": "Severance", "lib-tv": "剧集", "lib-movies": "电影"}
		id := strings.TrimPrefix(r.URL.Path, "/Users/u1/Items/")
		_ = json.NewEncoder(w).Encode(map[string]any{"Id": id, "Name": names[id]})
	})
	mux.HandleFunc("/Users/u1/Items", func(w http.ResponseWriter, r *http.Request) {
		if !auth(r) {
			w.WriteHeader(401)
			return
		}
		switch r.URL.Query().Get("ParentId") {
		case "lib-movies":
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{
				{"Id": "m1", "Name": "Dune Part Two", "Type": "Movie", "ProductionYear": 2024, "RunTimeTicks": int64(9960) * 10_000_000,
					"UserData":     map[string]any{"PlaybackPositionTicks": int64(4980) * 10_000_000},
					"MediaSources": []map[string]any{{"Id": "ms1", "Size": 60_000_000_000, "Container": "mkv", "Bitrate": 72_000_000}},
					"ImageTags":    map[string]string{"Primary": "p"}},
			}})
		case "lib-tv":
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{
				{"Id": "s1", "Name": "Severance", "Type": "Series", "IsFolder": true, "ChildCount": 2},
			}})
		case "s1":
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{
				{"Id": "season2", "Name": "第 2 季", "Type": "Season", "IsFolder": true},
			}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{}})
		}
	})
	return httptest.NewServer(mux)
}

func TestMediaServerBrowse(t *testing.T) {
	ts := fakeMediaServer(t, "Jellyfin Server")
	defer ts.Close()
	srv := serverFor("Jellyfin", ts.URL)
	srv.Username, srv.Password = "alice", "secret"

	r := TestServer(srv)
	if !r.OK || r.ServerName != "Living Room" {
		t.Fatalf("TestServer: %+v", r)
	}
	bad := srv
	bad.Password = "nope"
	if r := TestServer(bad); r.OK || !strings.Contains(r.Message, "密码") {
		t.Fatalf("wrong password should fail clearly: %+v", r)
	}
	emby := serverFor("Emby", ts.URL)
	if r := TestServer(emby); r.OK || !strings.Contains(r.Message, "Jellyfin") {
		t.Fatalf("protocol mismatch should be explained: %+v", r)
	}

	root, err := ListDir(srv, "http://gw", "/")
	if err != nil || len(root.Entries) != 2 || root.Entries[0].Kind != "library" {
		t.Fatalf("views: %v %+v", err, root.Entries)
	}
	movies, err := ListDir(srv, "http://gw", "/lib-movies")
	if err != nil || len(movies.Entries) != 1 {
		t.Fatalf("movies: %v %+v", err, movies)
	}
	m := movies.Entries[0].Media
	if m == nil || !strings.Contains(m.StreamURL, "/Videos/m1/stream?static=true&api_key=tok123") || !strings.Contains(m.StreamURL, "MediaSourceId=ms1") {
		t.Fatalf("stream url: %+v", m)
	}
	if m.Progress < 0.49 || m.Progress > 0.51 || m.RemoteID != "m1" || !strings.HasPrefix(m.PosterURL, "http://gw/proxy/image/s1/m1") {
		t.Fatalf("media fields: progress=%v remote=%s poster=%s", m.Progress, m.RemoteID, m.PosterURL)
	}
	if movies.Crumbs[1].Name != "电影" {
		t.Fatalf("crumbs: %+v", movies.Crumbs)
	}
	seasons, err := ListDir(srv, "http://gw", "/lib-tv/s1")
	if err != nil || len(seasons.Entries) != 1 || seasons.Entries[0].Kind != "season" || seasons.Crumbs[2].Name != "Severance" {
		t.Fatalf("seasons: %v %+v", err, seasons)
	}
}

func TestWebDAVBrowse(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "电影", "2024"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "电影", "Dune.Part.Two.2024.2160p.mkv"), []byte("x"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "电影", "notes.txt"), []byte("x"), 0o644)
	h := &webdav.Handler{FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "bob" || p != "pw" {
			w.Header().Set("WWW-Authenticate", `Basic realm="dav"`)
			w.WriteHeader(401)
			return
		}
		h.ServeHTTP(w, r)
	}))
	defer ts.Close()
	srv := serverFor("WebDAV", ts.URL)
	srv.Username, srv.Password = "bob", "pw"

	if r := TestServer(srv); !r.OK {
		t.Fatalf("TestServer: %+v", r)
	}
	bad := srv
	bad.Password = "x"
	if r := TestServer(bad); r.OK || !strings.Contains(r.Message, "密码") {
		t.Fatalf("bad auth: %+v", r)
	}
	root, err := ListDir(srv, "http://gw", "/")
	if err != nil || len(root.Entries) != 1 || root.Entries[0].Name != "电影" {
		t.Fatalf("root: %v %+v", err, root.Entries)
	}
	l, err := ListDir(srv, "http://gw", "/电影")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Entries) != 2 || l.Entries[0].Kind != "folder" || l.Entries[1].Media == nil {
		t.Fatalf("entries: %+v", l.Entries)
	}
	m := l.Entries[1].Media
	if m.Title != "Dune Part Two (2024)" || !strings.HasPrefix(m.StreamURL, "http://gw/stream/webdav/s1?target=") {
		t.Fatalf("media: %s %s", m.Title, m.StreamURL)
	}
	// Nothing reaches the home page until the user adds a folder.
	if items, err := Scan(srv, "http://gw", 50); err != nil || len(items) != 0 {
		t.Fatalf("scan without library folders: %v %d", err, len(items))
	}
	srv.LibraryPaths = []string{"/电影"}
	items, err := Scan(srv, "http://gw", 50)
	if err != nil || len(items) != 1 || items[0].Library != "电影" || items[0].LibraryPath != "/电影" {
		t.Fatalf("scan: %v %d %+v", err, len(items), items)
	}
}
