package service

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"golang.org/x/net/webdav"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// The film a folder's cover stands for is the very item its listing has
// (the same path, so the same match and history), and its poster is served.
func TestFolderCover(t *testing.T) {
	root := t.TempDir()
	film := filepath.Join(root, "Film (2010)")
	os.MkdirAll(film, 0o755)
	os.WriteFile(filepath.Join(film, "Film.2010.mkv"), []byte("v"), 0o644)
	os.WriteFile(filepath.Join(film, "Film.2010-trailer.mp4"), []byte("t"), 0o644)
	os.WriteFile(filepath.Join(film, "poster.jpg"), []byte("POSTER"), 0o644)

	a := newTestAPI(t)
	gw, err := vfs.StartGateway(a.store)
	if err != nil {
		t.Fatal(err)
	}
	a.gateway = gw
	_ = a.store.Update(func(st *store.State) {
		st.Settings.SearchIndexOff = true
		st.Servers = []store.MountServer{{ID: "srv", Name: "srv", Protocol: "本地", Path: root}, {ID: "jf", Name: "jf", Protocol: "Jellyfin"}}
		st.Shortcuts = []store.FolderShortcut{{ID: "sc", Name: "sc", Path: root}}
	})
	for kind, id := range map[string]string{"server": "srv", "shortcut": "sc"} {
		c, err := a.FolderCover(kind, id, "/Film (2010)", false)
		if err != nil {
			t.Fatal(err)
		}
		_, list, _ := a.browsed(kind, id)
		l, err := list("/Film (2010)")
		if err != nil {
			t.Fatal(err)
		}
		var want vfs.MediaItem
		for _, e := range l.Entries {
			if e.Name == "Film.2010.mkv" {
				want = *e.Media
			}
		}
		if c.Film == nil || c.Film.Path != want.Path || c.Film.ServerID != want.ServerID || c.Film.ID != want.ID {
			t.Fatalf("%s: film %+v, listed %+v", kind, c.Film, want)
		}
		if c.PosterURL == "" {
			t.Fatalf("%s: no poster", kind)
		}
	}
	for _, n := range []string{"Show.S01E01.mkv", "Show.S01E02.mkv"} {
		os.MkdirAll(filepath.Join(root, "Show", "Season 1"), 0o755)
		os.WriteFile(filepath.Join(root, "Show", "Season 1", n), []byte("v"), 0o644)
	}
	if s, err := a.FolderCover("server", "srv", "/Show", false); err != nil || s.Film != nil || s.Show == nil || len(s.Show.IDs) != 2 || s.Show.Sample.ID != s.Show.IDs[0] {
		t.Errorf("a show's folder: %v %+v", err, s)
	}
	c, _ := a.FolderCover("server", "srv", "/Film (2010)", false)
	resp, err := http.Get(c.PosterURL)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if b, _ := io.ReadAll(resp.Body); resp.StatusCode == http.StatusOK && string(b) != "POSTER" {
		t.Errorf("served %d %q", resp.StatusCode, b)
	}
	if _, err := a.FolderCover("server", "jf", "/", false); err == nil {
		t.Error("a media server has its own covers")
	}
}

// The same over WebDAV: names with blanks and brackets, and a film whose
// key from the cover finds the NFO, the poster and the actors next to it.
func TestFolderCoverWebDAV(t *testing.T) {
	root := t.TempDir()
	film := filepath.Join(root, "电影", "远山 来信 (2001)")
	os.MkdirAll(filepath.Join(film, ".actors"), 0o755)
	os.WriteFile(filepath.Join(film, "远山 来信 (2001).mkv"), []byte("v"), 0o644)
	os.WriteFile(filepath.Join(film, "远山 来信 (2001).nfo"), []byte("<movie><title>远山来信</title><tmdbid>5</tmdbid><actor><name>张 三</name></actor></movie>"), 0o644)
	os.WriteFile(filepath.Join(film, "poster.jpg"), []byte("POSTER"), 0o644)
	os.WriteFile(filepath.Join(film, ".actors", "张_三.jpg"), []byte("ACTOR"), 0o644)
	dav := httptest.NewServer(&webdav.Handler{Prefix: "/dav", FileSystem: webdav.Dir(root), LockSystem: webdav.NewMemLS()})
	defer dav.Close()
	u, _ := url.Parse(dav.URL)
	port, _ := strconv.Atoi(u.Port())

	a := newTestAPI(t)
	gw, err := vfs.StartGateway(a.store)
	if err != nil {
		t.Fatal(err)
	}
	a.gateway = gw
	_ = a.store.Update(func(st *store.State) {
		st.Settings.SearchIndexOff = true
		st.Servers = []store.MountServer{{ID: "dav", Name: "dav", Protocol: "WebDAV", Scheme: "http", Host: u.Hostname(), Port: port, Path: "/dav"}}
	})
	c, err := a.FolderCover("server", "dav", "/电影/远山 来信 (2001)", false)
	if err != nil || c.PosterURL == "" || c.Film == nil {
		t.Fatalf("cover: %v %+v", err, c)
	}
	st := scrape.NewStore(t.TempDir())
	sc := scrape.New(st, func() scrape.Config { return scrape.Config{Providers: []string{"bangumi"}} })
	sc.Locate = a.locateMeta
	m, err := sc.Auto(context.Background(), "dav|"+c.Film.Path, "x.mkv")
	if err != nil || m.Source != "nfo" || m.ID != 5 || m.Title != "远山来信" || m.Poster == "" || len(m.Cast) != 1 || m.Cast[0].Profile == "" {
		t.Fatalf("meta: %v %+v", err, m)
	}
}
