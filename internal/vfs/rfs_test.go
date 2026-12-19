package vfs

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/rfstest"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

func TestRemoteAddressParsing(t *testing.T) {
	cases := []struct {
		proto, in          string
		scheme, host, path string
		port               int
		display            string
	}{
		{"SFTP", "sftp://alice@nas.local:2222/home/alice/media/", "", "nas.local", "/home/alice/media", 2222, "sftp://nas.local:2222/home/alice/media"},
		{"SFTP", "alice@nas:/srv/media", "", "nas", "/srv/media", 0, "sftp://nas/srv/media"},
		{"SFTP", "nas.local", "", "nas.local", "", 0, "sftp://nas.local"},
		{"FTP", "ftp://192.168.1.5/Movies", "", "192.168.1.5", "/Movies", 0, "ftp://192.168.1.5/Movies"},
		{"FTP", "ftps://[fe80::1]:990/", "ftps", "fe80::1", "", 990, "ftps://[fe80::1]:990"},
		{"NFS", "nfs://nas:2050/volume1/video", "", "nas", "/volume1/video", 2050, "nfs://nas:2050/volume1/video"},
		{"NFS", "nas:/volume1/video", "", "nas", "/volume1/video", 0, "nfs://nas/volume1/video"},
	}
	for _, c := range cases {
		scheme, host, port, p := ParseAddress(c.proto, c.in)
		if scheme != c.scheme || host != c.host || port != c.port || p != c.path {
			t.Errorf("%s %q: got %q %q %d %q", c.proto, c.in, scheme, host, port, p)
			continue
		}
		s := NormalizeServer(store.MountServer{Protocol: c.proto, Scheme: scheme, Host: host, Port: port, Path: p})
		if s.Address != c.display {
			t.Errorf("%s %q: display %q, want %q", c.proto, c.in, s.Address, c.display)
		}
		// The display form parses back to the same fields.
		s2, h2, p2, path2 := ParseAddress(c.proto, s.Address)
		if s2 != scheme || h2 != host || p2 != port || path2 != s.Path {
			t.Errorf("%s %q: round trip %q %q %d %q", c.proto, s.Address, s2, h2, p2, path2)
		}
	}
	if DefaultPort("SFTP", "") != 22 || DefaultPort("FTP", "ftps") != 21 || DefaultPort("NFS", "") != 2049 {
		t.Error("default ports")
	}
}

// NFS servers saved by earlier versions (protocol, host and export, or
// only the one-line address) keep working.
func TestExistingNFSRecord(t *testing.T) {
	old := store.MountServer{ID: "n1", Protocol: "NFS", Address: "nfs://nas/volume1/video"}
	store.MigrateServer(&old)
	if old.Host != "nas" || old.Path != "/volume1/video" || old.Port != 0 {
		t.Fatalf("migrated: %+v", old)
	}
	srv := store.MountServer{ID: "n1", Protocol: "NFS", Host: "nas", Path: "/volume1/video"}
	if DisplayAddress(srv) != "nfs://nas/volume1/video" || NormalizeServer(srv).Path != "/volume1/video" {
		t.Fatalf("display %q", DisplayAddress(srv))
	}
	addr := RemoteAddress(srv, "/Movies/Film.mkv")
	if addr != "nfs://nas/volume1/video/Movies/Film.mkv" {
		t.Fatalf("address %q", addr)
	}
	if cp, ok := rfsConnPathOf(srv, addr); !ok || cp != "/Movies/Film.mkv" {
		t.Fatalf("conn path %q %v", cp, ok)
	}
	if _, ok := rfsConnPathOf(srv, "nfs://nas/volume2/x.mkv"); ok {
		t.Fatal("an address outside the export was accepted")
	}
	// History of earlier versions kept the UNC path of Windows' NFS client.
	if a, ok := NFSFromUNC(srv, `\\nas\volume1\video\Movies\Film.mkv`); !ok || a != addr {
		t.Fatalf("from UNC: %q %v", a, ok)
	}
	if _, ok := NFSFromUNC(srv, `\\other\volume1\video\x.mkv`); ok {
		t.Fatal("another host's UNC path was mapped")
	}
}

func filmData(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*31 + i>>11)
	}
	return b
}

type rfsCase struct {
	name string
	srv  store.MountServer
	base string // the address of the server's folder
	drop func()
}

func startRemotes(t *testing.T, files rfstest.Files) []rfsCase {
	t.Helper()
	// The servers' folder is /media; NFS exports it as /export.
	nfsFiles := rfstest.Files{}
	for k, v := range files {
		nfsFiles[strings.TrimPrefix(k, "/media")] = v
	}
	n := rfstest.StartNFS(t, "/export", nfsFiles)
	s := rfstest.StartSFTP(t, "alice", "pw", nil, files)
	f := rfstest.StartFTP(t, "bob", "secret", files)
	return []rfsCase{
		{"NFS", store.MountServer{ID: "t-nfs", Name: "NFS", Protocol: "NFS", Host: n.Host, Port: n.Port, MountPort: n.Port, Path: "/export"},
			fmt.Sprintf("nfs://%s:%d/export", n.Host, n.Port), n.Drop},
		{"SFTP", store.MountServer{ID: "t-sftp", Name: "SFTP", Protocol: "SFTP", Host: s.Host, Port: s.Port, Path: "/media", Username: "alice", Password: "pw", HostKey: s.Fingerprint},
			fmt.Sprintf("sftp://%s:%d/media", s.Host, s.Port), s.Drop},
		{"FTP", store.MountServer{ID: "t-ftp", Name: "FTP", Protocol: "FTP", Host: f.Host, Port: f.Port, Path: "/media", Username: "bob", Password: "secret"},
			fmt.Sprintf("ftp://%s:%d/media", f.Host, f.Port), f.Drop},
	}
}

func TestRemoteServers(t *testing.T) {
	film := filmData(5<<20 + 4321)
	files := rfstest.Files{
		"/media/Movies/Film (2024).mkv":      film,
		"/media/Movies/Film (2024).zh.srt":   []byte("1\n00:00:01,000 --> 00:00:02,000\n你好\n"),
		"/media/Movies/notes.txt":            []byte("x"),
		"/media/Movies/.hidden.mkv":          []byte("x"),
		"/media/Disc/BDMV/index.bdmv":        []byte("INDX0200"),
		"/media/Disc/BDMV/STREAM/00000.m2ts": []byte("clip"),
	}
	cases := startRemotes(t, files)

	st := store.NewManagerAt(t.TempDir(), t.TempDir())
	var servers []store.MountServer
	for _, c := range cases {
		servers = append(servers, c.srv)
	}
	_ = st.Update(func(s *store.State) { s.Servers = servers })
	gw, err := StartGateway(st)
	if err != nil {
		t.Fatal(err)
	}
	defer gw.Close()

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := NormalizeServer(c.srv)
			if r := TestServer(srv); !r.OK {
				t.Fatalf("connection test: %s (%s)", r.Message, r.Detail)
			}

			root, err := ListDir(srv, gw.BaseURL, "/")
			if err != nil {
				t.Fatal(err)
			}
			kinds := map[string]string{}
			for _, e := range root.Entries {
				kinds[e.Name] = e.Kind
			}
			if kinds["Movies"] != "folder" || kinds["Disc"] != "disc" {
				t.Fatalf("root: %v", kinds)
			}
			for _, e := range root.Entries {
				if e.Name == "Disc" && (e.Media == nil || e.Media.Path != c.base+"/Disc") {
					t.Fatalf("disc item: %+v", e.Media)
				}
			}

			l, err := ListDir(srv, gw.BaseURL, "/Movies")
			if err != nil {
				t.Fatal(err)
			}
			if len(l.Entries) != 1 {
				t.Fatalf("Movies: %+v", l.Entries)
			}
			m := l.Entries[0].Media
			wantAddr := c.base + "/Movies/Film (2024).mkv"
			if m == nil || m.Path != wantAddr || l.Entries[0].Size != int64(len(film)) || !strings.Contains(m.StreamURL, "/stream/rfs/") {
				t.Fatalf("film: %+v", m)
			}

			// Scanning finds the film and the disc.
			scanSrv := srv
			scanSrv.LibraryPaths = []string{"/"}
			items, err := Scan(scanSrv, gw.BaseURL, 100)
			if err != nil || len(items) != 2 {
				t.Fatalf("scan: %d items, %v", len(items), err)
			}

			// Ranged reads through the gateway, back and forth.
			for _, rg := range [][2]int{{3 << 20, 3<<20 + 99999}, {0, 1000}, {len(film) - 500, len(film) - 1}, {1<<20 - 7, 2<<20 + 5}} {
				req, _ := http.NewRequest("GET", m.StreamURL, nil)
				req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", rg[0], rg[1]))
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Fatal(err)
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != 206 || !bytes.Equal(body, film[rg[0]:rg[1]+1]) {
					t.Fatalf("range %v: status %d, %d bytes", rg, resp.StatusCode, len(body))
				}
			}

			// The server drops every connection: an open handle and the pool
			// reconnect.
			cp, _ := rfsConnPathOf(srv, wantAddr)
			h, err := AcquireRFSHandle(srv, cp)
			if err != nil {
				t.Fatal(err)
			}
			buf := make([]byte, 300<<10)
			if _, err := h.ReadAt(buf, 4<<20); err != nil || !bytes.Equal(buf, film[4<<20:4<<20+len(buf)]) {
				t.Fatalf("handle read: %v", err)
			}
			c.drop()
			if _, err := h.ReadAt(buf, 2<<20+12345); err != nil || !bytes.Equal(buf, film[2<<20+12345:2<<20+12345+len(buf)]) {
				t.Fatalf("read after the connections dropped: %v", err)
			}
			h.Release()
			c.drop()
			if _, err := ListDir(srv, gw.BaseURL, "/Movies"); err != nil {
				t.Fatalf("listing after the connections dropped: %v", err)
			}

			// Sidecar files next to the film (subtitles, NFOs).
			sf, name, err := SideFolderOf(srv, wantAddr)
			if err != nil || name != "Film (2024).mkv" {
				t.Fatalf("side folder: %q %v", name, err)
			}
			ents, err := sf.List()
			found := false
			for _, e := range ents {
				found = found || e.Name == "Film (2024).zh.srt"
			}
			if err != nil || !found {
				t.Fatalf("side list: %+v %v", ents, err)
			}
			if b, err := sf.Read("Film (2024).zh.srt"); err != nil || !bytes.Contains(b, []byte("你好")) {
				t.Fatalf("side read: %q %v", b, err)
			}
			if p, ok := sf.Parent(); !ok || p.Name() != "media" && c.name != "NFS" {
				t.Fatalf("parent: %+v %v", p, ok)
			}

			// Download helpers.
			dir, err := FolderAddress(srv, "/Movies")
			if err != nil || dir != c.base+"/Movies" {
				t.Fatalf("folder address %q %v", dir, err)
			}
			if again, _ := FolderAddress(srv, dir); again != dir {
				t.Fatalf("folder address of an address: %q", again)
			}
			all, err := WalkRemote(context.Background(), srv, c.base)
			if err != nil || len(all) != len(files) {
				t.Fatalf("walk: %d files, %v", len(all), err)
			}
			if size, err := StatRemote(srv, wantAddr); err != nil || size != int64(len(film)) {
				t.Fatalf("stat: %d %v", size, err)
			}
			if _, err := StatRemote(srv, c.base+"/Movies/none.mkv"); !IsNotFound(err) {
				t.Fatalf("missing file: %v", err)
			}

			// The disc folder reads as a disc.
			dcp, _ := rfsConnPathOf(srv, c.base+"/Disc")
			if b, err := (RFSDiscFS{Srv: srv, Dir: dcp}).ReadFile("BDMV/index.bdmv"); err != nil || string(b) != "INDX0200" {
				t.Fatalf("disc file: %q %v", b, err)
			}
		})
	}
}

// FTP reads that continue where the last stopped keep one transfer; a
// short jump forward reads through; a jump back starts a new transfer.
func TestFTPSequentialReads(t *testing.T) {
	film := filmData(8 << 20)
	f := rfstest.StartFTP(t, "", "", rfstest.Files{"/a.mkv": film})
	srv := store.MountServer{ID: "t-ftp-seq", Protocol: "FTP", Host: f.Host, Port: f.Port}
	o, err := openRFS(srv, "/a.mkv")
	if err != nil {
		t.Fatal(err)
	}
	defer o.close()
	buf := make([]byte, chunkSize)
	read := func(off int64) {
		t.Helper()
		n, err := o.f.ReadAt(buf, off)
		if err != nil || n != len(buf) || !bytes.Equal(buf, film[off:off+int64(n)]) {
			t.Fatalf("read at %d: %d %v", off, n, err)
		}
	}
	read(0)
	read(1 << 20)
	read(3 << 20) // skips one block, kept
	read(2 << 20) // from what was kept
	read(4 << 20)
	read(1 << 20) // back: a new transfer
	if got := f.Retrs(); len(got) != 2 || got[0] != 0 || got[1] != 1<<20 {
		t.Fatalf("transfers at %v", got)
	}
}

// SFTP remembers the host key on first use and refuses another one; keys
// (also encrypted ones) sign in.
func TestSFTPHostKeyAndKeys(t *testing.T) {
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	sshPub, _ := ssh.NewPublicKey(pub)
	s := rfstest.StartSFTP(t, "alice", "pw", sshPub, rfstest.Files{"/x/a.mkv": []byte("abc")})
	srv := store.MountServer{ID: "t-sftp-key", Protocol: "SFTP", Host: s.Host, Port: s.Port, Username: "alice", Password: "pw", Path: "/x"}

	r := TestServer(srv)
	if !r.OK || r.HostKey != s.Fingerprint {
		t.Fatalf("first test: %+v", r)
	}
	var learned []string
	HostKeyLearned = func(id, fp string) { learned = append(learned, id+"="+fp) }
	defer func() { HostKeyLearned = nil }()
	if _, err := ListDir(srv, "http://gw", "/"); err != nil {
		t.Fatal(err)
	}
	if len(learned) != 1 || learned[0] != "t-sftp-key="+s.Fingerprint {
		t.Fatalf("learned %v", learned)
	}

	bad := srv
	bad.ID = "t-sftp-bad"
	bad.HostKey = "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	r = TestServer(bad)
	if r.OK || !strings.Contains(r.Detail, s.Fingerprint) {
		t.Fatalf("changed key accepted: %+v", r)
	}
	if _, err := ListDir(bad, "http://gw", "/"); err == nil {
		t.Fatal("listing with a changed host key worked")
	}

	block, _ := ssh.MarshalPrivateKey(priv, "")
	keySrv := srv
	keySrv.ID, keySrv.Password, keySrv.HostKey = "t-sftp-k2", "", s.Fingerprint
	keySrv.PrivateKey = string(pem.EncodeToMemory(block))
	if r := TestServer(keySrv); !r.OK {
		t.Fatalf("key login: %+v", r)
	}
	enc, _ := ssh.MarshalPrivateKeyWithPassphrase(priv, "", []byte("open sesame"))
	keySrv.PrivateKey = string(pem.EncodeToMemory(enc))
	if r := TestServer(keySrv); r.OK || r.Message == "" {
		t.Fatalf("encrypted key without passphrase: %+v", r)
	}
	keySrv.KeyPassphrase = "open sesame"
	if r := TestServer(keySrv); !r.OK {
		t.Fatalf("encrypted key: %+v", r)
	}
	wrong := srv
	wrong.Password = "nope"
	if r := TestServer(wrong); r.OK {
		t.Fatal("wrong password accepted")
	}
}

func TestFTPLoginAndNFSExport(t *testing.T) {
	f := rfstest.StartFTP(t, "bob", "secret", rfstest.Files{"/a.mkv": []byte("x")})
	bad := store.MountServer{Protocol: "FTP", Host: f.Host, Port: f.Port, Username: "bob", Password: "nope"}
	if r := TestServer(bad); r.OK {
		t.Fatal("wrong FTP password accepted")
	}
	n := rfstest.StartNFS(t, "/export", rfstest.Files{"/a.mkv": []byte("x")})
	other := store.MountServer{Protocol: "NFS", Host: n.Host, Port: n.Port, Path: "/elsewhere"}
	if r := TestServer(other); r.OK {
		t.Fatal("a missing export mounted")
	}
}
