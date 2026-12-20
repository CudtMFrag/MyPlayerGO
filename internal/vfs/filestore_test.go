package vfs

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/hirochachacha/go-smb2"
	"golang.org/x/net/webdav"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/rfstest"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// startDAV serves a temp folder over WebDAV under /dav with Basic auth;
// the server is set up with the folder /dav/root.
func startDAV(t *testing.T) (store.MountServer, string) {
	t.Helper()
	dir := t.TempDir()
	h := &webdav.Handler{Prefix: "/dav", FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()}
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "bob" || p != "pw" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	srv := serverFor("WebDAV", ts.URL+"/dav/root")
	srv.Username, srv.Password = "bob", "pw"
	return srv, filepath.Join(dir, "root")
}

// rawNames lists every file in browsing folder p, temp files included.
func rawNames(t *testing.T, srv store.MountServer, p string) []string {
	t.Helper()
	var names []string
	switch srv.Protocol {
	case "WebDAV":
		n, err := davListAt(srv, webdavURL(srv, p))
		if err != nil {
			t.Fatal(err)
		}
		names = n
	case "SMB":
		share, rel := smbLocate(srv, p)
		if rel == "" {
			rel = "."
		}
		err := withSMBShare(srv, share, func(sh *smb2.Share) error {
			infos, err := sh.ReadDir(rel)
			for _, fi := range infos {
				if !fi.IsDir() {
					names = append(names, fi.Name())
				}
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	default:
		infos, err := rfsList(srv, rfsBrowse(srv, p))
		if err != nil {
			t.Fatal(err)
		}
		for _, fi := range infos {
			if !fi.IsDir() {
				names = append(names, fi.Name())
			}
		}
	}
	slices.Sort(names)
	return names
}

func sameNames(got []string, want ...string) bool {
	got = slices.Clone(got)
	slices.Sort(got)
	slices.Sort(want)
	return slices.Equal(got, want)
}

func TestFileStore(t *testing.T) {
	const sub = "同步 文件夹" // an existing folder below the server's own
	files := rfstest.Files{
		"/media/root.txt":             []byte("r"),
		"/media/" + sub + "/keep.txt": []byte("k"),
	}
	type tcase struct {
		name string
		srv  store.MountServer
	}
	var cases []tcase
	dav, davDir := startDAV(t)
	_ = os.MkdirAll(filepath.Join(davDir, sub), 0o755)
	_ = os.WriteFile(filepath.Join(davDir, "root.txt"), []byte("r"), 0o644)
	_ = os.WriteFile(filepath.Join(davDir, sub, "keep.txt"), []byte("k"), 0o644)
	cases = append(cases, tcase{"WebDAV", dav})
	for _, c := range startRemotes(t, files) {
		cases = append(cases, tcase{c.name, c.srv})
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := NormalizeServer(c.srv)
			if !CanStoreFiles(srv.Protocol) {
				t.Fatal("CanStoreFiles")
			}
			// The sub-folder as browsing names it.
			root, err := ListDir(srv, "http://gw", "")
			if err != nil {
				t.Fatal(err)
			}
			subPath := ""
			for _, e := range root.Entries {
				if e.Kind == "folder" && e.Name == sub {
					subPath = e.Path
				}
			}
			if subPath == "" {
				t.Fatalf("no %q in %+v", sub, root.Entries)
			}
			for _, dir := range []struct{ path, existing string }{{"", "root.txt"}, {subPath, "keep.txt"}} {
				t.Run("dir="+dir.path, func(t *testing.T) { exerciseFileStore(t, srv, dir.path, dir.existing) })
			}
		})
	}
}

// exerciseFileStore runs the store's whole contract in folder dir, which
// holds the files existing and nothing named a.json, up.txt, tickets or 新建.
func exerciseFileStore(t *testing.T, srv store.MountServer, dir string, existing ...string) {
	s := FileStore{Server: srv, Dir: dir}
	for _, missing := range []string{"nope", "nope/deeper"} {
		if names, err := s.List(missing); err != nil || names != nil {
			t.Fatalf("list %s: %v %v", missing, names, err)
		}
	}
	if _, err := s.Get("missing.json"); !errors.Is(err, ErrFileNotFound) || !errors.Is(err, ErrDavNotFound) {
		t.Fatalf("get missing: %v", err)
	}
	if _, err := s.Get("no folder/missing.json"); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("get missing in missing folder: %v", err)
	}

	// New files at the root and in a folder that doesn't exist yet.
	v1, v2 := []byte(`{"v":1}`), bytes.Repeat([]byte("二"), 70<<10)
	ticket := "tickets/新 票 1.png"
	if err := s.Put("a.json", v1); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ticket, []byte("png")); err != nil {
		t.Fatal(err)
	}
	if b, err := s.Get("a.json"); err != nil || !bytes.Equal(b, v1) {
		t.Fatalf("get a.json: %q %v", b, err)
	}
	if b, err := s.Get(ticket); err != nil || string(b) != "png" {
		t.Fatalf("get ticket: %q %v", b, err)
	}

	// Overwrite: replaced, no temp file left behind.
	if err := s.Put("a.json", v2); err != nil {
		t.Fatal(err)
	}
	if err := s.Put(ticket, []byte("png 2")); err != nil {
		t.Fatal(err)
	}
	if b, err := s.Get("a.json"); err != nil || !bytes.Equal(b, v2) {
		t.Fatalf("get a.json after overwrite: %d bytes, %v", len(b), err)
	}
	if b, err := s.Get(ticket); err != nil || string(b) != "png 2" {
		t.Fatalf("get ticket after overwrite: %q %v", b, err)
	}
	if names, err := s.List(""); err != nil || !sameNames(names, append([]string{"a.json"}, existing...)...) {
		t.Fatalf("list: %v %v", names, err)
	}
	if names, err := s.List("tickets"); err != nil || !sameNames(names, "新 票 1.png") {
		t.Fatalf("list tickets: %v %v", names, err)
	}
	if raw := rawNames(t, srv, dir); !sameNames(raw, append([]string{"a.json"}, existing...)...) {
		t.Fatalf("raw listing: %v", raw)
	}
	if raw := rawNames(t, srv, joinPath(dir, "tickets")); !sameNames(raw, "新 票 1.png") {
		t.Fatalf("raw tickets listing: %v", raw)
	}
	// ".." can't leave the store's folder.
	if err := s.Put("../up.txt", []byte("u")); err != nil {
		t.Fatal(err)
	}
	if b, err := s.Get("up.txt"); err != nil || string(b) != "u" {
		t.Fatalf("get up.txt: %q %v", b, err)
	}

	// Delete: existing, then gone, then never there.
	for _, n := range []string{"a.json", "up.txt", ticket} {
		if err := s.Delete(n); err != nil {
			t.Fatalf("delete %s: %v", n, err)
		}
	}
	if _, err := s.Get("a.json"); !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("get deleted: %v", err)
	}
	if err := s.Delete("a.json"); err != nil {
		t.Fatalf("delete again: %v", err)
	}
	if err := s.Delete("never/there.json"); err != nil {
		t.Fatalf("delete never there: %v", err)
	}
	if names, err := s.List(""); err != nil || !sameNames(names, existing...) {
		t.Fatalf("list after delete: %v %v", names, err)
	}
	if names, err := s.List("tickets"); err != nil || names != nil {
		t.Fatalf("list tickets after delete: %v %v", names, err)
	}

	// New folders: nested, then again (exists).
	nested := joinPath(dir, "新建/子 文件夹")
	for i := 0; i < 2; i++ {
		if err := MakeFolder(srv, nested); err != nil {
			t.Fatalf("make folder (%d): %v", i, err)
		}
	}
	l, err := ListDir(srv, "http://gw", joinPath(dir, "新建"))
	if err != nil || len(l.Entries) != 1 || l.Entries[0].Kind != "folder" || l.Entries[0].Name != "子 文件夹" || l.Entries[0].Path != nested {
		t.Fatalf("new folder: %v %+v", err, l.Entries)
	}
	// A store in the new folder works.
	ns := FileStore{Server: srv, Dir: nested}
	if err := ns.Put("x.json", v1); err != nil {
		t.Fatal(err)
	}
	if names, err := ns.List(""); err != nil || !sameNames(names, "x.json") {
		t.Fatalf("list new folder: %v %v", names, err)
	}
}

func TestFileStoreUnsupported(t *testing.T) {
	for _, p := range []string{"本地", "Jellyfin", "Emby", "Plex", ""} {
		if CanStoreFiles(p) {
			t.Errorf("CanStoreFiles(%q)", p)
		}
		s := FileStore{Server: store.MountServer{Protocol: p}}
		if _, err := s.Get("a"); err == nil || errors.Is(err, ErrFileNotFound) {
			t.Errorf("%q: get %v", p, err)
		}
		if err := s.Put("a", nil); err == nil {
			t.Errorf("%q: put", p)
		}
	}
	// A name that is the store's folder itself.
	s := FileStore{Server: store.MountServer{Protocol: "WebDAV"}, Dir: "/x"}
	if err := s.Put("../", []byte("x")); err == nil {
		t.Error("put of the folder itself")
	}
	if err := s.Delete(""); err != nil {
		t.Errorf("delete of the folder itself: %v", err)
	}
	// An SMB store at the share list level: a clear error, no connection.
	smb := store.MountServer{ID: "s", Protocol: "SMB", Host: "127.0.0.1", Port: 1}
	for _, err := range []error{
		FileStore{Server: smb}.Put("a.json", nil),
		FileStore{Server: smb, Dir: "/"}.Delete("a.json"),
		MakeFolder(smb, "/"),
	} {
		var ue *UserError
		if !errors.As(err, &ue) || !strings.Contains(ue.Message, "共享") {
			t.Errorf("SMB share list: %v", err)
		}
	}
	if _, err := (FileStore{Server: smb}).List(""); err == nil {
		t.Error("SMB share list: list")
	}
}

// The legacy helpers address names inside the server's own folder, and
// keep doing so.
func TestDavHelpers(t *testing.T) {
	srv, dir := startDAV(t)
	if err := DavPut(srv, "accounts/a%20b.json", []byte("1")); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "accounts", "a b.json")); err != nil || string(b) != "1" {
		t.Fatalf("on disk: %q %v", b, err)
	}
	if err := DavPut(srv, "accounts/a%20b.json", []byte("2")); err != nil {
		t.Fatal(err)
	}
	if b, err := DavGet(srv, "accounts/a%20b.json"); err != nil || string(b) != "2" {
		t.Fatalf("get: %q %v", b, err)
	}
	if names, err := DavList(srv, "accounts"); err != nil || !sameNames(names, "a b.json") {
		t.Fatalf("list: %v %v", names, err)
	}
	if names, err := DavList(srv, "none"); err != nil || names != nil {
		t.Fatalf("list missing: %v %v", names, err)
	}
	if err := DavDelete(srv, "accounts/a%20b.json"); err != nil {
		t.Fatal(err)
	}
	if err := DavDelete(srv, "accounts/a%20b.json"); err != nil {
		t.Fatal(err)
	}
	if _, err := DavGet(srv, "accounts/a%20b.json"); !errors.Is(err, ErrDavNotFound) || !errors.Is(err, ErrFileNotFound) {
		t.Fatalf("get deleted: %v", err)
	}
	// The same file through a FileStore at the server's own folder.
	if err := (FileStore{Server: srv}).Put("accounts/a b.json", []byte("3")); err != nil {
		t.Fatal(err)
	}
	if b, err := DavGet(srv, "accounts/a%20b.json"); err != nil || string(b) != "3" {
		t.Fatalf("get via helper: %q %v", b, err)
	}
}

// Writing an NFS file that exists replaces it whole (no old tail left).
func TestNFSWriteReplaces(t *testing.T) {
	n := rfstest.StartNFS(t, "/export", rfstest.Files{"/f.txt": bytes.Repeat([]byte("x"), 100<<10)})
	srv := store.MountServer{ID: "t-nfs-w", Protocol: "NFS", Host: n.Host, Port: n.Port, MountPort: n.Port, Path: "/export"}
	err := withRFS(srv, func(c rfsConn) error { return c.(rfsWriter).WriteFile("/f.txt", []byte("short")) })
	if err != nil {
		t.Fatal(err)
	}
	if b, err := rfsRead(srv, "/f.txt", 1<<20); err != nil || string(b) != "short" {
		t.Fatalf("read: %q %v", b, err)
	}
}
