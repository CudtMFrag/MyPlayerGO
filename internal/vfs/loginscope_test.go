package vfs

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

func TestOnHTTPServer(t *testing.T) {
	srv := store.MountServer{ID: "d", Protocol: "WebDAV", Scheme: "https", Host: "nas.example", Port: 5005, Path: "/dav"}
	cases := map[string]bool{
		"https://nas.example:5005/dav/Films/x.mkv": true,
		"https://NAS.example:5005/other":           true,
		"https://nas.example/dav/x.mkv":            false, // another port
		"http://nas.example:5005/dav/x.mkv":        false, // plain HTTP
		"https://evil.example:5005/dav/x.mkv":      false,
		"smb://nas.example/share":                  false,
	}
	for u, want := range cases {
		if got := OnHTTPServer(srv, u); got != want {
			t.Errorf("%s: got %v", u, got)
		}
	}
	def := store.MountServer{ID: "d", Protocol: "WebDAV", Scheme: "https", Host: "nas.example"}
	if !OnHTTPServer(def, "https://nas.example:443/x") || !OnHTTPServer(def, "https://nas.example/x") {
		t.Error("default port")
	}
}

// A WebDAV server's login goes to that server only, whatever address a
// request names (a disc probe of another host).
func TestDAVLoginStaysHome(t *testing.T) {
	got := make(chan bool, 4)
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _, ok := r.BasicAuth()
		got <- ok
		w.WriteHeader(404)
	}))
	defer other.Close()
	srv := serverFor("WebDAV", "http://nas.invalid:8080/dav")
	srv.Username, srv.Password = "bob", "pw"
	_, _ = propfind(srv, other.URL+"/Disc/", "1")
	if <-got {
		t.Fatal("the login went to another host")
	}
}

// A redirect to another host drops the media servers' login headers.
func TestTokensStayHome(t *testing.T) {
	seen := make(chan string, 1)
	far := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Get("X-Plex-Token")
	}))
	defer far.Close()
	near := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, far.URL+"/x", http.StatusFound)
	}))
	defer near.Close()
	// The two servers differ in port: another origin.
	req, _ := http.NewRequest("GET", near.URL, nil)
	req.Header.Set("X-Plex-Token", "tok")
	resp, err := httpStrict.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if tok := <-seen; tok != "" {
		t.Fatalf("token sent across the redirect: %q", tok)
	}
}

func TestCacheSpace(t *testing.T) {
	a := store.MountServer{ID: "s", Protocol: "FTP", Host: "a.example", Path: "/"}
	b := a
	b.Host = "b.example"
	if cacheSpace(a) == cacheSpace(b) {
		t.Error("a server pointed elsewhere keeps its cache")
	}
	c := a
	c.Password = "changed"
	if cacheSpace(a) != cacheSpace(c) {
		t.Error("a new password needn't drop the cache")
	}
}

// A link inside a local disc that leads out of it isn't followed.
func TestBDFSLocalLinkStaysInside(t *testing.T) {
	dir := t.TempDir()
	disc := filepath.Join(dir, "Disc")
	_ = os.MkdirAll(filepath.Join(disc, "BDMV"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("outside"), 0o644)
	if err := os.Symlink(filepath.Join(dir, "secret.txt"), filepath.Join(disc, "BDMV", "index.bdmv")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	gw, err := StartGateway(store.NewManager(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer gw.Close()
	base := gw.RegisterDisc(store.MountServer{ID: "local"}, disc)
	resp, err := http.Get(base + "BDMV/index.bdmv")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode == 200 {
		t.Fatal("followed a link out of the disc")
	}
}
