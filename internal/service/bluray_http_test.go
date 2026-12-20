package service

import (
	"bytes"
	"encoding/binary"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/rfstest"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// minimalMPLS is a playlist of one 10-second item of clip 00800.
func minimalMPLS() []byte {
	pi := make([]byte, 34)
	binary.BigEndian.PutUint16(pi[0:], 32)
	copy(pi[2:7], "00800")
	copy(pi[7:11], "M2TS")
	binary.BigEndian.PutUint32(pi[14:], 45000)
	binary.BigEndian.PutUint32(pi[18:], 45000*11)
	pl := make([]byte, 10+len(pi))
	binary.BigEndian.PutUint32(pl[0:], uint32(len(pl)-4))
	binary.BigEndian.PutUint16(pl[6:], 1)
	copy(pl[10:], pi)
	mk := make([]byte, 6)
	binary.BigEndian.PutUint32(mk[0:], 2)
	plStart, markStart := 40, 40+len(pl)
	buf := make([]byte, markStart+len(mk))
	copy(buf[0:8], "MPLS0200")
	binary.BigEndian.PutUint32(buf[8:], uint32(plStart))
	binary.BigEndian.PutUint32(buf[12:], uint32(markStart))
	copy(buf[plStart:], pl)
	copy(buf[markStart:], mk)
	return buf
}

// A disc folder on an SFTP server: with an mpv that opens discs over HTTP,
// the menu is the gateway's disc route (which really serves the disc);
// with another mpv, the main feature plays as before.
func TestDiscMenuOverGateway(t *testing.T) {
	sv := rfstest.StartSFTP(t, "u", "p", nil, rfstest.Files{
		"/media/Film/BDMV/index.bdmv":          []byte("INDX0300"),
		"/media/Film/BDMV/PLAYLIST/00800.mpls": minimalMPLS(),
		"/media/Film/BDMV/STREAM/00800.m2ts":   []byte(strings.Repeat("\x47", 192*10)),
		"/media/Film/BDMV/JAR/03000/menu.jar":  []byte("jar"),
		"/media/Film/CERTIFICATE/id.bdmv":      []byte("id"),
	})
	a := newTestAPI(t)
	srv := vfs.NormalizeServer(store.MountServer{ID: "s1", Name: "S", Protocol: "SFTP", Host: sv.Host, Port: sv.Port, Username: "u", Password: "p", HostKey: sv.Fingerprint})
	_ = a.store.Update(func(st *store.State) { st.Servers = []store.MountServer{srv} })
	gw, err := vfs.StartGateway(a.store)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gw.Close)
	a.gateway = gw
	// The 蓝光菜单 extension, as installed files.
	installFakeBDJ(t, a)
	disc := vfs.RemoteAddress(srv, "/media/Film")

	yes, no := true, false
	t.Cleanup(func() { mpv.SetHTTPDiscsForTest(nil) })

	mpv.SetHTTPDiscsForTest(&yes)
	out, handled, err := a.resolveDiscPlayable(mpv.PlayRequest{Path: disc, ServerID: "s1", BlurayMenu: true})
	if err != nil || !handled || !out.BlurayMenu || !out.HasBlurayMenu || !strings.HasPrefix(out.DiscDevice, gw.BaseURL+"/bdfs/") || !strings.HasSuffix(out.DiscDevice, "/") {
		t.Fatalf("menu over the gateway: %+v %v", out, err)
	}
	get := func(u string) string {
		resp, err := http.Get(u)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if got := get(out.DiscDevice + "BDMV/?list"); !strings.Contains(got, "PLAYLIST/\n") || !strings.Contains(got, "index.bdmv\n") {
		t.Fatalf("listing through the route: %q", got)
	}
	if got := get(out.DiscDevice + "BDMV/index.bdmv"); got != "INDX0300" {
		t.Fatalf("file through the route: %q", got)
	}
	// Direct play still plays the clips.
	if out, _, err := a.resolveDiscPlayable(mpv.PlayRequest{Path: disc, ServerID: "s1", ForceDirect: true}); err != nil || out.BlurayMenu || out.DiscDevice != "" {
		t.Fatalf("direct: %+v %v", out, err)
	}

	mpv.SetHTTPDiscsForTest(&no)
	out, _, err = a.resolveDiscPlayable(mpv.PlayRequest{Path: disc, ServerID: "s1", BlurayMenu: true})
	if err != nil || out.BlurayMenu || out.DiscDevice != "" || out.HasBlurayMenu || out.DiscNotice == "" {
		t.Fatalf("an mpv without the patch: %+v %v", out, err)
	}
}

func installFakeBDJ(t *testing.T, a *AppAPI) {
	t.Helper()
	dir := mpv.BDJDir(a.store.DataDir)
	for n, c := range map[string]string{"libbluray-j2se-1.5.1.jar": "jar", testJVMLibRel(): "jvm"} {
		p := filepath.Join(dir, filepath.FromSlash(n))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a.syncExtensions()
	if a.discMenuMissing() != "" {
		t.Fatalf("fake BD-J not taken: %q", a.discMenuMissing())
	}
}

// A Blu-ray ISO on a WebDAV server: without menus (or when direct play /
// FromMenu handoff is requested), resolveDiscPlayable opens the UDF image via
// playISODirect and serves its main title .m2ts clips through /stream/iso/http/
// rather than falling back to the raw .iso stream.
func TestWebDAVISODirectPlay(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("hdiutil UDF image creation is darwin-only")
	}
	discDir := t.TempDir()
	files := map[string][]byte{
		"BDMV/index.bdmv":          []byte("INDX0300"),
		"BDMV/PLAYLIST/00800.mpls": minimalMPLS(),
		"BDMV/STREAM/00800.m2ts":   []byte(strings.Repeat("\x47", 192*10)),
	}
	for rel, data := range files {
		dst := filepath.Join(discDir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	isoPath := filepath.Join(t.TempDir(), "test-bd.iso")
	if out, err := exec.Command("/usr/bin/hdiutil", "makehybrid", "-udf", "-o", isoPath, discDir).CombinedOutput(); err != nil {
		t.Fatalf("hdiutil makehybrid: %v (%s)", err, string(out))
	}
	isoBytes, err := os.ReadFile(isoPath)
	if err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "davuser" || p != "davpass" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		http.ServeContent(w, r, "test-bd.iso", time.Time{}, bytes.NewReader(isoBytes))
	}))
	t.Cleanup(ts.Close)

	u, err := url.Parse(ts.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(u.Port())
	a := newTestAPI(t)
	srv := vfs.NormalizeServer(store.MountServer{
		ID:       "dav1",
		Name:     "DAV",
		Protocol: "WebDAV",
		Scheme:   u.Scheme,
		Host:     u.Hostname(),
		Port:     port,
		Username: "davuser",
		Password: "davpass",
	})
	_ = a.store.Update(func(st *store.State) {
		st.Servers = []store.MountServer{srv}
		st.Settings.BlurayMenuEnabled = false
	})
	gw, err := vfs.StartGateway(a.store)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(gw.Close)
	a.gateway = gw

	isoURL := ts.URL + "/movies/test-bd.iso"
	out, handled, err := a.resolveDiscPlayable(mpv.PlayRequest{Path: isoURL, ServerID: "dav1"})
	if err != nil || !handled || out.BlurayMenu || !out.HasBlurayMenu {
		t.Fatalf("webdav iso direct play: out=%+v handled=%v err=%v", out, handled, err)
	}
	if !strings.Contains(out.Path, "/stream/iso/dav1") || !strings.Contains(out.Path, "src=http") || !strings.Contains(out.Path, "00800.m2ts") {
		t.Fatalf("unexpected direct play path: %q", out.Path)
	}
	// Verify the gateway serves the clip inside the WebDAV ISO.
	clipTarget := out.Path
	if first := mpv.EDLFirstTarget(clipTarget); first != "" {
		clipTarget = first
	}
	resp, err := http.Get(clipTarget)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || len(body) != 192*10 {
		t.Fatalf("clip response: status=%d len=%d", resp.StatusCode, len(body))
	}
}
