package vfs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// strmFake is an Emby server with one .strm item and the drive it points at.
type strmFake struct {
	emby, drive *httptest.Server
	stream      func(w http.ResponseWriter, r *http.Request) // the plain stream address
	direct      string                                       // DirectStreamUrl
	path        string                                       // MediaSource.Path
	driveUA     []string
}

const mkvHead = "\x1aE\xdf\xa3\x01\x00\x00\x00matroska"

func newStrmFake(t *testing.T) (*strmFake, store.MountServer) {
	f := &strmFake{}
	f.drive = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.driveUA = append(f.driveUA, r.UserAgent())
		if r.Header.Get("X-Emby-Token") != "" || r.URL.Query().Get("api_key") != "" {
			t.Errorf("the server's token went to the drive: %s", r.URL)
		}
		if r.URL.Path == "/expired" {
			w.WriteHeader(403)
			return
		}
		fmt.Fprint(w, mkvHead)
	}))
	t.Cleanup(f.drive.Close)
	f.path = f.drive.URL + "/film.mkv"
	mux := http.NewServeMux()
	mux.HandleFunc("/emby/Users/AuthenticateByName", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"AccessToken":"tok","User":{"Id":"u1"}}`)
	})
	mux.HandleFunc("/emby/Users/u1/Items/7", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"Path": "/strm/film.strm", "MediaSources": []any{map[string]any{"Id": "ms7", "Path": f.path, "Protocol": "Http"}}})
	})
	mux.HandleFunc("/emby/Users/u1/Items/8", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"Path":"/films/a.mkv","MediaSources":[{"Id":"ms8","Path":"/films/a.mkv","Protocol":"File","Container":"mkv"}]}`)
	})
	mux.HandleFunc("/emby/Items/7/PlaybackInfo", func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"MediaSources": []any{map[string]any{"Id": "ms7", "Path": f.path, "Protocol": "Http", "DirectStreamUrl": f.direct}}})
	})
	mux.HandleFunc("/emby/Videos/7/stream", func(w http.ResponseWriter, r *http.Request) { f.stream(w, r) })
	mux.HandleFunc("/emby/videos/7/original.mkv", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "tok" {
			w.WriteHeader(401)
			return
		}
		fmt.Fprint(w, mkvHead)
	})
	f.emby = httptest.NewServer(mux)
	t.Cleanup(f.emby.Close)
	u, _ := url.Parse(f.emby.URL)
	port, _ := strconv.Atoi(u.Port())
	srv := store.MountServer{ID: t.Name(), Protocol: "Emby", Username: "a", Password: "b", Scheme: "http", Host: u.Hostname(), Port: port, Path: "/emby"}
	return f, srv
}

func TestResolveStrm(t *testing.T) {
	fail := func(code int) func(http.ResponseWriter, *http.Request) {
		return func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(code) }
	}
	cases := []struct {
		name  string
		setup func(f *strmFake)
		want  func(f *strmFake, stream string) string
		err   string
	}{
		{"redirected by a proxy", func(f *strmFake) {
			f.stream = func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, f.path, 302) }
		}, func(f *strmFake, s string) string { return s }, ""},
		{"the server's own direct address", func(f *strmFake) {
			f.stream, f.direct = fail(500), "/videos/7/original.mkv?MediaSourceId=ms7"
		}, func(f *strmFake, s string) string {
			return f.emby.URL + "/emby/videos/7/original.mkv?MediaSourceId=ms7&api_key=tok"
		}, ""},
		{"the stream is refused, the link plays", func(f *strmFake) { f.stream = fail(500) },
			func(f *strmFake, s string) string { return f.path }, ""},
		{"the .strm's own text", func(f *strmFake) {
			link := f.path
			f.path = "/strm/film.strm"
			f.stream = func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, link+"\n") }
		}, func(f *strmFake, s string) string { return f.drive.URL + "/film.mkv" }, ""},
		{"a dead link says why", func(f *strmFake) {
			f.path = f.drive.URL + "/expired"
			f.stream = func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, f.path, 302) }
		}, nil, "HTTP 403"},
		{"an error page", func(f *strmFake) {
			f.path = "/strm/film.strm"
			f.stream = func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, "<html>oops</html>") }
		}, nil, ""},
	}
	for _, c := range cases {
		t.Run(strings.ReplaceAll(c.name, " ", "_"), func(t *testing.T) {
			f, srv := newStrmFake(t)
			c.setup(f)
			stream := mbStreamURL(srv, mbSession{token: "tok"}, "7", "ms7")
			got, ok, err := ResolveStrm(context.Background(), srv, stream)
			if !ok {
				t.Fatal("not seen as a .strm")
			}
			if c.want == nil {
				ue, is := err.(*UserError)
				if !is || !strings.Contains(ue.Detail, c.err) || strings.Contains(ue.Detail, "tok") {
					t.Fatalf("error: %#v", err)
				}
				return
			}
			if want := c.want(f, stream); err != nil || got.URL != want {
				t.Fatalf("got %q %v, want %q", got.URL, err, want)
			}
			for _, ua := range f.driveUA {
				if ua != PlayerUserAgent {
					t.Errorf("asked the drive as %q", ua)
				}
			}
		})
	}
	// An ordinary file isn't touched.
	_, srv := newStrmFake(t)
	if _, ok, err := ResolveStrm(context.Background(), srv, mbStreamURL(srv, mbSession{token: "tok"}, "8", "ms8")); ok || err != nil {
		t.Fatalf("a file was taken for a .strm: %v", err)
	}
}
