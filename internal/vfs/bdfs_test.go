package vfs

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/net/webdav"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// The disc route lists a disc's folders, serves its files with ranges and
// nothing outside it.
func TestBDFSRoute(t *testing.T) {
	dir := t.TempDir()
	disc := filepath.Join(dir, "Disc")
	_ = os.MkdirAll(filepath.Join(disc, "BDMV", "STREAM"), 0o755)
	_ = os.WriteFile(filepath.Join(disc, "BDMV", "index.bdmv"), []byte("INDX0300-payload"), 0o644)
	_ = os.WriteFile(filepath.Join(disc, "BDMV", "STREAM", "00800.m2ts"), []byte(strings.Repeat("x", 1000)), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("outside"), 0o644)
	gw, err := StartGateway(store.NewManager(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	defer gw.Close()
	base := gw.RegisterDisc(store.MountServer{ID: "local"}, disc)
	if again := gw.RegisterDisc(store.MountServer{ID: "local"}, disc+`\`); again != base {
		t.Fatalf("same disc, new token: %s %s", base, again)
	}
	get := func(rel string, rng string) (int, string) {
		req, _ := http.NewRequest("GET", base+rel, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := get("", ""); code != 200 || body != "BDMV/\n" {
		t.Fatalf("root: %d %q", code, body)
	}
	if code, body := get("BDMV/?list", ""); code != 200 || body != "STREAM/\nindex.bdmv\n" {
		t.Fatalf("BDMV: %d %q", code, body)
	}
	if code, body := get("BDMV/index.bdmv", "bytes=4-7"); code != 206 || body != "0300" {
		t.Fatalf("range: %d %q", code, body)
	}
	if code, _ := get("BDMV/missing.bdmv", ""); code != 404 {
		t.Fatalf("missing file: %d", code)
	}
	for _, bad := range []string{"../secret.txt", "BDMV/../../secret.txt", "%2e%2e/secret.txt"} {
		if code, body := get(bad, ""); code == 200 && strings.Contains(body, "outside") {
			t.Fatalf("%s escaped the disc", bad)
		}
	}
	if code, _ := get("BDMV/index.bdmv/", ""); code != 404 {
		t.Fatalf("a file listed as a folder: %d", code)
	}
	resp, err := http.Get(gw.BaseURL + "/bdfs/unknown-token/BDMV/index.bdmv")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("unknown token: %d", resp.StatusCode)
	}
}

// A WebDAV disc: a file asked for as a folder is missing, not an empty
// folder (libbluray would make a folder of that name in its BD-J cache and
// the disc's menu program could no longer read the file), and so is a
// folder that isn't there.
func TestBDFSWebDAV(t *testing.T) {
	dir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(dir, "影片", "Disc", "BDMV", "JAR", "03000"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "影片", "Disc", "BDMV", "JAR", "03000", "bluray_project.bin"), []byte("project"), 0o644)
	h := &webdav.Handler{FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()}
	ts := httptest.NewServer(h)
	defer ts.Close()
	srv := serverFor("WebDAV", ts.URL)
	m := store.NewManager(t.TempDir())
	_ = m.Update(func(s *store.State) { s.Servers = []store.MountServer{srv} })
	gw, err := StartGateway(m)
	if err != nil {
		t.Fatal(err)
	}
	defer gw.Close()
	base := gw.RegisterDisc(srv, ts.URL+"/"+url.PathEscape("影片")+"/Disc")
	get := func(rel string) (int, string) {
		resp, err := http.Get(base + rel)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	if code, body := get("BDMV/JAR/03000/"); code != 200 || body != "bluray_project.bin\n" {
		t.Fatalf("folder: %d %q", code, body)
	}
	if code, body := get("BDMV/JAR/03000/bluray_project.bin"); code != 200 || body != "project" {
		t.Fatalf("file: %d %q", code, body)
	}
	if code, body := get("BDMV/JAR/03000/bluray_project.bin/"); code != 404 {
		t.Fatalf("a file listed as a folder: %d %q", code, body)
	}
	if code, _ := get("BDMV/JAR/03001/"); code != 404 {
		t.Fatalf("missing folder: %d", code)
	}
}
