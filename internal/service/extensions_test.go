package service

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/extcat"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/shaders"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

func find(list []store.ExtensionItem, id string) store.ExtensionItem {
	for _, e := range list {
		if e.ID == id {
			return e
		}
	}
	return store.ExtensionItem{}
}

// fakeAnime4KZip is a release-shaped zip: every shader the chains need
// plus one they don't.
func fakeAnime4KZip(t *testing.T, skip string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, n := range append(mpv.Anime4KFiles(), "Anime4K_Darken_HQ.glsl") {
		if n == skip {
			continue
		}
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("//!HOOK MAIN\n// " + n + "\n" + strings.Repeat("x", 4000)))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:])
}

func serveBytes(t *testing.T, data []byte, hits *atomic.Int32) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits != nil {
			hits.Add(1)
		}
		http.ServeContent(w, r, "a.zip", time.Time{}, bytes.NewReader(data))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func testSource(u, sum string) extSource {
	s := extSources[extEnhance]
	s.URL, s.SHA256, s.Size = u, sum, 1000
	return s
}

func TestInstallExtensionVerifiesAndExtracts(t *testing.T) {
	data, sum := fakeAnime4KZip(t, "")
	srv := serveBytes(t, data, nil)
	root := t.TempDir()
	var last ExtensionProgress
	var downloads int
	report := func(p ExtensionProgress) {
		last = p
		if p.Phase == "download" {
			downloads++
		}
	}
	if err := installExtension(context.Background(), srv.Client(), testSource(srv.URL, sum), root, report); err != nil {
		t.Fatal(err)
	}
	if !mpv.Anime4KInstalled(root) {
		t.Fatal("shaders should be in place")
	}
	dir := mpv.Anime4KDir(root)
	es, _ := os.ReadDir(dir)
	if len(es) != len(mpv.Anime4KFiles())+2 {
		t.Fatalf("want %d files + licence + marker, got %d", len(mpv.Anime4KFiles()), len(es))
	}
	if m, ok := extcat.ReadMarker(dir); !ok || m.ID != extEnhance || m.Version != "1.0" || m.SHA256 != sum {
		t.Fatalf("marker: %+v %v", m, ok)
	}
	if _, err := os.Stat(filepath.Join(dir, "Anime4K_Darken_HQ.glsl")); err == nil {
		t.Fatal("unused shader extracted")
	}
	if lic, err := os.ReadFile(filepath.Join(dir, "LICENSE.txt")); err != nil || !strings.Contains(string(lic), "MIT License") {
		t.Fatal("licence note missing")
	}
	if downloads == 0 || last.Phase != "extract" || last.Bytes != int64(len(data)) {
		t.Fatalf("progress: %d download reports, last %+v", downloads, last)
	}
	// No staging folders left beside it.
	if es, _ := os.ReadDir(filepath.Dir(dir)); len(es) != 1 {
		t.Fatalf("leftovers in extensions: %v", es)
	}
	// Installing again replaces the folder.
	if err := installExtension(context.Background(), srv.Client(), testSource(srv.URL, sum), root, func(ExtensionProgress) {}); err != nil {
		t.Fatal(err)
	}
	if es, _ := os.ReadDir(filepath.Dir(dir)); len(es) != 1 || !mpv.Anime4KInstalled(root) {
		t.Fatalf("reinstall: %v", es)
	}
}

func TestInstallExtensionRejectsBadHashAndMissingFiles(t *testing.T) {
	data, _ := fakeAnime4KZip(t, "")
	srv := serveBytes(t, data, nil)
	root := t.TempDir()
	err := installExtension(context.Background(), srv.Client(), testSource(srv.URL, strings.Repeat("0", 64)), root, func(ExtensionProgress) {})
	if err == nil || !strings.Contains(err.Error(), "校验") {
		t.Fatalf("bad hash: %v", err)
	}
	if es, _ := os.ReadDir(filepath.Join(root, "extensions")); len(es) != 0 {
		t.Fatalf("a failed install must leave nothing: %v", es)
	}
	short, sum := fakeAnime4KZip(t, "Anime4K_Restore_CNN_VL.glsl")
	srv2 := serveBytes(t, short, nil)
	if err := installExtension(context.Background(), srv2.Client(), testSource(srv2.URL, sum), root, func(ExtensionProgress) {}); err == nil || !strings.Contains(err.Error(), "Restore_CNN_VL") {
		t.Fatalf("missing file: %v", err)
	}
	if mpv.Anime4KInstalled(root) {
		t.Fatal("nothing should be installed")
	}
	srv3 := httptest.NewServer(http.NotFoundHandler())
	defer srv3.Close()
	if err := installExtension(context.Background(), srv3.Client(), testSource(srv3.URL, sum), root, func(ExtensionProgress) {}); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("404: %v", err)
	}
}

func newTestAPI(t *testing.T) *AppAPI {
	t.Helper()
	return &AppAPI{store: store.NewManager(t.TempDir())}
}

// useCatalog points the extension catalogue at feed (and forgets the cached
// one) for the test.
func useCatalog(t *testing.T, feed string) {
	t.Helper()
	t.Setenv("MPG_EXTENSIONS_FEED", feed)
	resetCatalog := func() {
		extCat.Lock()
		extCat.m, extCat.err, extCat.at = nil, nil, time.Time{}
		extCat.Unlock()
	}
	resetCatalog()
	t.Cleanup(resetCatalog)
}

// noCatalog: the catalogue isn't published (404).
func noCatalog(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	useCatalog(t, srv.URL+"/extensions.json")
}

func TestExtensionInstallAndUninstallRPC(t *testing.T) {
	noCatalog(t)
	data, sum := fakeAnime4KZip(t, "")
	var hits atomic.Int32
	srv := serveBytes(t, data, &hits)
	old, oldClient := extSources[extEnhance], extClient
	src := old
	src.URL, src.SHA256 = srv.URL, sum
	extSources[extEnhance] = src
	extClient = srv.Client
	t.Cleanup(func() { extSources[extEnhance], extClient = old, oldClient })

	a := newTestAPI(t)
	a.syncExtensions()
	parts := func(list []store.ExtensionItem) store.EnhanceFeatures {
		e := find(list, extEnhance)
		if e.Enhance == nil {
			t.Fatalf("no parts: %+v", e)
		}
		return *e.Enhance
	}
	// Not installed until downloaded; nothing of it applies meanwhile.
	if e := find(a.store.Snapshot().Extensions, extEnhance); e.Installed || e.Kind != "download" || e.Enhance.Anime4KInstalled {
		t.Fatalf("fresh: %+v %+v", e, e.Enhance)
	}
	if f := enhanceOn(a.store.Snapshot().Extensions); f != (store.EnhanceFeatures{}) {
		t.Fatalf("not installed, parts on: %+v", f)
	}
	// Switched off before the download: installing switches the part on.
	exts0 := a.store.Snapshot().Extensions
	for i := range exts0 {
		if exts0[i].ID == extEnhance {
			f := *exts0[i].Enhance
			f.Anime4K = false
			exts0[i].Enhance = &f
		}
	}
	if err := a.SaveExtensions(exts0); err != nil {
		t.Fatal(err)
	}
	// The id of builds up to 0.0.2 installs 画面增强.
	list, err := a.ExtensionInstall(extAnime4K)
	if err != nil {
		t.Fatal(err)
	}
	if f := parts(list); !f.Anime4KInstalled || !f.Anime4K {
		t.Fatalf("after install: %+v", f)
	}
	if e := find(list, extEnhance); !e.Installed || !e.Enabled || e.Version != "1.0" {
		t.Fatalf("after install: %+v", e)
	}
	if hits.Load() != 1 || a.ExtensionStatus(extAnime4K).Phase != "" {
		t.Fatalf("hits %d, status %+v", hits.Load(), a.ExtensionStatus(extAnime4K))
	}
	// The page can't claim it installed or not; the disk decides. Its
	// switches stay.
	exts := a.store.Snapshot().Extensions
	for i := range exts {
		if exts[i].ID == extEnhance {
			f := *exts[i].Enhance
			f.Anime4KInstalled, f.RTX = false, false
			exts[i].Enhance = &f
		}
	}
	if err := a.SaveExtensions(exts); err != nil {
		t.Fatal(err)
	}
	if f := parts(a.store.Snapshot().Extensions); !f.Anime4KInstalled || f.RTX {
		t.Fatalf("SaveExtensions: %+v", f)
	}
	// A list without the 画质增强 entries keeps them.
	if err := a.SaveExtensions(exts[:1]); err != nil {
		t.Fatal(err)
	}
	find(a.store.Snapshot().Extensions, extEnhance)

	list, err = a.ExtensionUninstall(extEnhance)
	if err != nil {
		t.Fatal(err)
	}
	if parts(list).Anime4KInstalled || find(list, extEnhance).Installed || mpv.Anime4KInstalled(a.store.PortableRoot) {
		t.Fatal("uninstall should remove the files")
	}
	if es, _ := os.ReadDir(filepath.Join(a.store.PortableRoot, "data", "extensions")); len(es) != 0 {
		t.Fatalf("leftovers: %v", es)
	}
}

func TestSyncExtensionsFollowsDisk(t *testing.T) {
	a := newTestAPI(t)
	root := a.store.DataDir
	dir := mpv.Anime4KDir(root)
	_ = os.MkdirAll(dir, 0o755)
	for _, f := range mpv.Anime4KFiles() {
		_ = os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644)
	}
	a.syncExtensions()
	if !enhanceOn(a.store.Snapshot().Extensions).Anime4KInstalled {
		t.Fatal("files on disk: installed")
	}
	_ = os.RemoveAll(dir)
	a.syncExtensions()
	if enhanceOn(a.store.Snapshot().Extensions).Anime4KInstalled {
		t.Fatal("files gone: not installed")
	}
}

func TestGateEnhance(t *testing.T) {
	root := t.TempDir()
	full := mpv.Enhance{Anime4K: "a", Anime4KHQ: true, SdrToHdr: true, SdrToHdrPeak: 600, HdrCurve: "spline", HdrContrast: 0.6, HdrHighlights: "keep", HdrSaturation: 10, NvidiaVSR: true, NvidiaHDR: true, IntelVSR: true}
	exts := store.DefaultState().Extensions
	var ext *store.ExtensionItem
	for i := range exts {
		if exts[i].ID == extEnhance {
			ext = &exts[i]
		}
	}
	// Not installed: nothing passes.
	if g := gateEnhance(full, exts, root); g != (mpv.Enhance{}) {
		t.Fatalf("not installed: %+v", g)
	}
	// Installed as the list says, the shaders missing on disk: the other
	// parts pass.
	ext.Installed = true
	g := gateEnhance(full, exts, root)
	if g.Anime4K != "" || g.Anime4KHQ || !g.SdrToHdr || g.HdrCurve != "spline" || !g.NvidiaVSR {
		t.Fatalf("defaults: %+v", g)
	}
	// Downloaded: Anime4K passes, but only while the entry says installed.
	dir := mpv.Anime4KDir(root)
	_ = os.MkdirAll(dir, 0o755)
	for _, f := range mpv.Anime4KFiles() {
		_ = os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644)
	}
	if g := gateEnhance(full, exts, root); g.Anime4K != "" {
		t.Fatalf("entry not installed: %+v", g)
	}
	ext.Enhance.Anime4KInstalled = true
	if g := gateEnhance(full, exts, root); g.Anime4K != "a" || !g.Anime4KHQ {
		t.Fatalf("installed: %+v", g)
	}
	// Each part's own switch.
	ext.Enhance.Anime4K, ext.Enhance.HdrToSdr = false, false
	g = gateEnhance(full, exts, root)
	if g.Anime4K != "" || g.HdrCurve != "" || g.HdrSaturation != 0 || !g.SdrToHdr || !g.NvidiaHDR {
		t.Fatalf("parts off: %+v", g)
	}
	ext.Enhance.Anime4K, ext.Enhance.HdrToSdr, ext.Enhance.SdrToHdr, ext.Enhance.RTX = true, true, false, false
	g = gateEnhance(full, exts, root)
	if g.Anime4K != "a" || g.SdrToHdr || g.SdrToHdrPeak != 0 || g.NvidiaVSR || g.NvidiaHDR || g.IntelVSR || g.HdrCurve != "spline" {
		t.Fatalf("sdr/rtx off: %+v", g)
	}
	// The extension switched off: nothing passes, whatever the parts say.
	ext.Enhance.SdrToHdr, ext.Enhance.RTX = true, true
	ext.Enabled = false
	g = gateEnhance(full, exts, root)
	if g.Anime4K != "" || g.SdrToHdr || g.SdrToHdrPeak != 0 || g.HdrCurve != "" || g.HdrContrast != 0 || g.HdrHighlights != "" || g.HdrSaturation != 0 || g.NvidiaVSR || g.NvidiaHDR || g.IntelVSR {
		t.Fatalf("all off: %+v", g)
	}
	// Missing entries count as off.
	if g := gateEnhance(full, nil, root); g != (mpv.Enhance{}) {
		t.Fatalf("no list: %+v", g)
	}
}

func TestPickProxy(t *testing.T) {
	gh, _ := url.Parse("https://github.com/x")
	cases := []struct{ server, bypass, want string }{
		{"127.0.0.1:7890", "", "http://127.0.0.1:7890"},
		{"http=10.0.0.1:8080;https=10.0.0.1:8443", "", "http://10.0.0.1:8443"},
		{"socks=127.0.0.1:1080", "", "socks5://127.0.0.1:1080"},
		{"127.0.0.1:7890", "*.github.com;github.com", ""},
		{"127.0.0.1:7890", "<local>", "http://127.0.0.1:7890"},
		{"", "", ""},
	}
	for _, c := range cases {
		got := ""
		if u := pickProxy(c.server, c.bypass, gh); u != nil {
			got = u.String()
		}
		if got != c.want {
			t.Errorf("pickProxy(%q, %q) = %q want %q", c.server, c.bypass, got, c.want)
		}
	}
}

// TestInstallRealAnime4KZip runs the official release zip (already
// downloaded; MPG_ANIME4K_ZIP points at it) through the installer, served
// locally: the pinned SHA-256 and the file list must match it.
func TestInstallRealAnime4KZip(t *testing.T) {
	p := os.Getenv("MPG_ANIME4K_ZIP")
	if p == "" {
		t.Skip("set MPG_ANIME4K_ZIP to the downloaded Anime4K_v4.0.zip")
	}
	data, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	srv := serveBytes(t, data, nil)
	src := extSources[extEnhance]
	if int64(len(data)) != src.Size {
		t.Fatalf("size %d, pinned %d", len(data), src.Size)
	}
	src.URL = srv.URL
	root := t.TempDir()
	if err := installExtension(context.Background(), srv.Client(), src, root, func(ExtensionProgress) {}); err != nil {
		t.Fatal(err)
	}
	if !mpv.Anime4KInstalled(root) {
		t.Fatal("not installed")
	}
	es, _ := os.ReadDir(mpv.Anime4KDir(root))
	for _, e := range es {
		t.Log(e.Name())
	}
}

// zipOf builds a zip of name → content (a name ending in / is a folder).
func zipOf(t *testing.T, files map[string]string) ([]byte, string) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range files {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(c))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(buf.Bytes())
	return buf.Bytes(), hex.EncodeToString(sum[:])
}

func testJVMLibRel() string {
	switch runtime.GOOS {
	case "windows":
		return "jre/bin/server/jvm.dll"
	case "darwin":
		return "jre/lib/server/libjvm.dylib"
	default:
		return "jre/lib/server/libjvm.so"
	}
}

// bdjZip is a BD-J runtime package as build/tools/extpack builds it.
func bdjZip(t *testing.T) ([]byte, string) {
	return zipOf(t, map[string]string{
		"libbluray-j2se-1.5.1.jar":    "jar",
		testJVMLibRel():               "jvm",
		"jre/release":                 "JAVA_VERSION=\"17.0.30\"\n",
		"jre/legal/java.base/LICENSE": "GPLv2+CE",
	})
}

// catalogServer serves extensions.json (entries pointing at zips beside it)
// and the zips.
func catalogServer(t *testing.T, zips map[string][]byte, entries []extcat.Entry, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	man, _ := json.Marshal(extcat.Manifest{Schema: 1, Extensions: entries})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(r.URL.Path, "/rel/")
		if name == extcat.ManifestName {
			_, _ = w.Write(man)
			return
		}
		if z, ok := zips[name]; ok {
			if hits != nil {
				hits.Add(1)
			}
			http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(z))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestExtensionCatalogInstallUpdateUninstallBDJ(t *testing.T) {
	z, sum := bdjZip(t)
	var hits atomic.Int32
	entries := []extcat.Entry{{ID: extBDJ, Platform: extcat.CurrentPlatform(), Version: "1.0", Category: "interact", Size: int64(len(z)), SHA256: sum, URL: "bdj-menu-1.0.zip"}}
	srv := catalogServer(t, map[string][]byte{"bdj-menu-1.0.zip": z}, entries, &hits)
	useCatalog(t, srv.URL+"/rel/extensions.json")
	oldClient := extClient
	extClient = srv.Client
	t.Cleanup(func() { extClient = oldClient })

	a := newTestAPI(t)
	a.syncExtensions()
	if a.extInstalled(extBDJ) || a.discMenuMissing() == "" {
		t.Fatal("fresh: not installed, menus unavailable")
	}
	c := a.ExtensionCatalog(false)
	if c.State != "ok" || len(c.Items) != 1 || c.Items[0].Newer || c.Installed[extBDJ] != "" {
		t.Fatalf("catalogue before install: %+v", c)
	}
	list, err := a.ExtensionInstall(extBDJ)
	if err != nil {
		t.Fatal(err)
	}
	var bdj store.ExtensionItem
	for _, e := range list {
		if e.ID == extBDJ {
			bdj = e
		}
	}
	if !bdj.Installed || !bdj.Enabled || bdj.Kind != "download" || bdj.Version != "1.0" || hits.Load() != 1 {
		t.Fatalf("after install: %+v, %d downloads", bdj, hits.Load())
	}
	dir := mpv.BDJDir(a.store.DataDir)
	if st := mpv.DetectBDJ(a.store.DataDir, a.store.PortableRoot, ""); !st.Ready || st.JavaVersion != "17.0.30" {
		t.Fatalf("runtime not usable: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(dir, "jre", "legal", "java.base", "LICENSE")); err != nil {
		t.Fatal("folders of the zip must be kept")
	}
	if a.discMenuMissing() != "" {
		t.Fatal("installed and on: menus available")
	}

	// A newer version in the catalogue: 更新.
	z2, sum2 := zipOf(t, map[string]string{"libbluray-j2se-1.5.2.jar": "jar2", testJVMLibRel(): "jvm"})
	entries2 := []extcat.Entry{{ID: extBDJ, Platform: extcat.CurrentPlatform(), Version: "1.1", Category: "interact", Size: int64(len(z2)), SHA256: sum2, URL: "bdj-menu-1.1.zip"}}
	srv2 := catalogServer(t, map[string][]byte{"bdj-menu-1.1.zip": z2}, entries2, nil)
	useCatalog(t, srv2.URL+"/rel/extensions.json")
	extClient = srv2.Client
	if c := a.ExtensionCatalog(true); len(c.Items) != 1 || !c.Items[0].Newer || c.Installed[extBDJ] != "1.0" {
		t.Fatalf("catalogue with an update: %+v", c)
	}
	if _, err := a.ExtensionInstall(extBDJ); err != nil {
		t.Fatal(err)
	}
	if m, _ := extcat.ReadMarker(dir); m.Version != "1.1" {
		t.Fatalf("updated marker: %+v", m)
	}
	if _, err := os.Stat(filepath.Join(dir, "libbluray-j2se-1.5.1.jar")); err == nil {
		t.Fatal("the old version's files must be gone")
	}
	if c := a.ExtensionCatalog(false); c.Items[0].Newer || c.Installed[extBDJ] != "1.1" {
		t.Fatalf("after the update: %+v", c)
	}

	// Switched off: menus fall back, with the other notice.
	exts := a.store.Snapshot().Extensions
	for i := range exts {
		if exts[i].ID == extBDJ {
			exts[i].Enabled = false
		}
	}
	if err := a.SaveExtensions(exts); err != nil {
		t.Fatal(err)
	}
	if got := a.discMenuMissing(); got != i18n.T("svc.disc.menuOff") {
		t.Fatalf("switched off: %q", got)
	}

	if _, err := a.ExtensionUninstall(extBDJ); err != nil {
		t.Fatal(err)
	}
	if a.extInstalled(extBDJ) || mpv.BDJValid(dir) {
		t.Fatal("uninstall should remove the runtime")
	}
}

func TestLegacyBDJCountsAsInstalledAndIsReplaced(t *testing.T) {
	a := newTestAPI(t)
	legacy := filepath.Join(a.store.PortableRoot, "runtime", "bdj")
	for n, c := range map[string]string{"libbluray-j2se-1.5.1.jar": "jar", testJVMLibRel(): "jvm"} {
		p := filepath.Join(legacy, filepath.FromSlash(n))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(c), 0o644)
	}
	a.syncExtensions()
	if !a.extInstalled(extBDJ) || a.extInstalledVersion(extBDJ) != "1.0" || a.discMenuMissing() != "" {
		t.Fatal("the bundled runtime of an older build counts as installed")
	}
	// Installing the catalogue's copy moves it into the data folder.
	z, sum := bdjZip(t)
	srv := catalogServer(t, map[string][]byte{"bdj-menu-1.0.zip": z}, []extcat.Entry{{ID: extBDJ, Platform: extcat.CurrentPlatform(), Version: "1.0", Size: int64(len(z)), SHA256: sum, URL: "bdj-menu-1.0.zip"}}, nil)
	useCatalog(t, srv.URL+"/rel/extensions.json")
	oldClient := extClient
	extClient = srv.Client
	t.Cleanup(func() { extClient = oldClient })
	if _, err := a.ExtensionInstall(extBDJ); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacy); err == nil {
		t.Fatal("the bundled copy should be removed once the download is in place")
	}
	if !mpv.BDJValid(mpv.BDJDir(a.store.DataDir)) {
		t.Fatal("downloaded copy missing")
	}
}

func TestExtensionInstallWithoutCatalog(t *testing.T) {
	noCatalog(t)
	a := newTestAPI(t)
	if _, err := a.ExtensionInstall(extBDJ); err == nil || !strings.Contains(err.Error(), "未发布") {
		t.Fatalf("no catalogue, no fallback: %v", err)
	}
	if c := a.ExtensionCatalog(false); c.State != "none" || len(c.Items) != 0 {
		t.Fatalf("catalogue: %+v", c)
	}
	// A catalogue entry for a newer app: refused.
	z, sum := bdjZip(t)
	srv := catalogServer(t, map[string][]byte{"b.zip": z}, []extcat.Entry{{ID: extBDJ, Platform: extcat.CurrentPlatform(), Version: "2.0", Size: int64(len(z)), SHA256: sum, URL: "b.zip", MinApp: "99.0.0"}}, nil)
	useCatalog(t, srv.URL+"/rel/extensions.json")
	oldClient, oldVer := extClient, buildinfo.Version
	extClient, buildinfo.Version = srv.Client, "0.0.1"
	t.Cleanup(func() { extClient, buildinfo.Version = oldClient, oldVer })
	if _, err := a.ExtensionInstall(extBDJ); err == nil || !strings.Contains(err.Error(), "99.0.0") {
		t.Fatalf("min app: %v", err)
	}
	if c := a.ExtensionCatalog(false); len(c.Items) != 1 || c.Items[0].Compatible {
		t.Fatalf("incompatible entry: %+v", c)
	}
}

// hdrZip is an HDR 分析 package stamped with abi.
func hdrZip(t *testing.T, abi int) ([]byte, string) {
	return zipOf(t, map[string]string{
		shaders.HDRAnalysisFile:  "//!HOOK MAIN\n// analysis\n",
		shaders.HDRAnalysisStamp: fmt.Sprintf(`{"abi": %d}`, abi),
		"LICENSE.txt":            "GPL",
	})
}

func TestHDRAnalysisExtensionABI(t *testing.T) {
	want := shaders.HDRAnalysisABI
	zOK, sumOK := hdrZip(t, want)
	zOld, sumOld := hdrZip(t, want+1)
	entry := func(v string, z []byte, sum, url string, abi int) extcat.Entry {
		return extcat.Entry{ID: extHDR, Version: v, Category: "pro", Size: int64(len(z)), SHA256: sum, URL: url, ABI: abi}
	}
	zips := map[string][]byte{"hdr-analysis-1.0.zip": zOK, "hdr-analysis-2.0.zip": zOld}
	oldClient := extClient
	t.Cleanup(func() { extClient = oldClient })
	a := newTestAPI(t)
	dir := mpv.HDRAnalysisDir(a.store.DataDir)

	// A catalogue whose version needs another ABI: refused, not offered.
	srv := catalogServer(t, zips, []extcat.Entry{entry("2.0", zOld, sumOld, "hdr-analysis-2.0.zip", want+1)}, nil)
	useCatalog(t, srv.URL+"/rel/extensions.json")
	extClient = srv.Client
	a.syncExtensions()
	if e := find(a.store.Snapshot().Extensions, extHDR); e.Installed || e.Kind != "download" {
		t.Fatalf("fresh: %+v", e)
	}
	if c := a.ExtensionCatalog(false); len(c.Items) != 1 || c.Items[0].Compatible {
		t.Fatalf("other ABI offered: %+v", c)
	}
	if _, err := a.ExtensionInstall(extHDR); err == nil {
		t.Fatal("a shader of another ABI must not install")
	}

	// The fitting one installs and is ready to load.
	srv2 := catalogServer(t, zips, []extcat.Entry{entry("1.0", zOK, sumOK, "hdr-analysis-1.0.zip", want)}, nil)
	useCatalog(t, srv2.URL+"/rel/extensions.json")
	extClient = srv2.Client
	list, err := a.ExtensionInstall(extHDR)
	if err != nil {
		t.Fatal(err)
	}
	if e := find(list, extHDR); !e.Installed || e.Outdated || e.Version != "1.0" || mpv.HDRAnalysisState(dir) != "ok" {
		t.Fatalf("installed: %+v, %q", e, mpv.HDRAnalysisState(dir))
	}

	// A copy of another ABI on disk (the app was updated): installed but
	// outdated, and the catalogue's fitting version is its update.
	_ = os.WriteFile(filepath.Join(dir, shaders.HDRAnalysisStamp), []byte(fmt.Sprintf(`{"abi": %d}`, want+1)), 0o644)
	a.syncExtensions()
	if e := find(a.store.Snapshot().Extensions, extHDR); !e.Installed || !e.Outdated {
		t.Fatalf("outdated: %+v", e)
	}
	if c := a.ExtensionCatalog(true); len(c.Items) != 1 || !c.Items[0].Newer || !c.Items[0].Compatible {
		t.Fatalf("update offered: %+v", c)
	}
	if _, err := a.ExtensionInstall(extHDR); err != nil {
		t.Fatal(err)
	}
	if e := find(a.store.Snapshot().Extensions, extHDR); e.Outdated || mpv.HDRAnalysisState(dir) != "ok" {
		t.Fatalf("after the update: %+v", e)
	}
	if _, err := a.ExtensionUninstall(extHDR); err != nil {
		t.Fatal(err)
	}
	if e := find(a.store.Snapshot().Extensions, extHDR); e.Installed || mpv.HDRAnalysisState(dir) != "" {
		t.Fatalf("uninstalled: %+v", e)
	}
}

func TestOLEDPresetExtension(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "build", "extensions", "oled-preset", mpv.HdrPresetFile))
	if err != nil {
		t.Fatal(err)
	}
	z, sum := zipOf(t, map[string]string{mpv.HdrPresetFile: string(raw)})
	srv := catalogServer(t, map[string][]byte{"oled-preset-1.0.zip": z}, []extcat.Entry{{ID: extOLED, Version: "1.0", Size: int64(len(z)), SHA256: sum, URL: "oled-preset-1.0.zip"}}, nil)
	useCatalog(t, srv.URL+"/rel/extensions.json")
	oldClient := extClient
	extClient = srv.Client
	t.Cleanup(func() { extClient = oldClient })
	a := newTestAPI(t)
	a.syncExtensions()
	if len(a.HdrPresets()) != 0 {
		t.Fatal("no preset before the download")
	}
	if _, err := a.ExtensionInstall(extOLED); err != nil {
		t.Fatal(err)
	}
	ps := a.HdrPresets()
	if len(ps) != 1 || ps[0].Hdr.Preset != ps[0].ID || ps[0].Hdr.TargetPeak < 600 || ps[0].Hdr.Algorithm == "" || !find(a.store.Snapshot().Extensions, extOLED).Installed {
		t.Fatalf("presets: %+v", ps)
	}
	if _, err := a.ExtensionUninstall(extOLED); err != nil {
		t.Fatal(err)
	}
	if len(a.HdrPresets()) != 0 {
		t.Fatal("preset left after uninstall")
	}
}

func TestExtractAllRejectsUnsafePaths(t *testing.T) {
	for _, name := range []string{"../evil.txt", "a/../../evil.txt", "C:/evil.txt", "a\\..\\..\\evil.txt"} {
		z, _ := zipOf(t, map[string]string{name: "x"})
		dir := t.TempDir()
		archive := filepath.Join(dir, "a.zip")
		_ = os.WriteFile(archive, z, 0o644)
		out := filepath.Join(dir, "out")
		_ = os.Mkdir(out, 0o755)
		if err := extractAll(archive, out); err == nil {
			t.Errorf("%q: should be refused", name)
		}
		if _, err := os.Stat(filepath.Join(dir, "evil.txt")); err == nil {
			t.Errorf("%q escaped", name)
		}
	}
}

func TestDiscMenuFallsBackWithoutBlurayMenu(t *testing.T) {
	a := newTestAPI(t)
	a.syncExtensions()
	// A BDMV folder (unreadable as a disc: only its index exists).
	disc := filepath.Join(t.TempDir(), "Film")
	_ = os.MkdirAll(filepath.Join(disc, "BDMV"), 0o755)
	_ = os.WriteFile(filepath.Join(disc, "BDMV", "index.bdmv"), []byte("INDX0200"), 0o644)

	// Not installed: the menu asked for is refused, with the notice.
	out, handled, _ := a.resolveDiscPlayable(mpv.PlayRequest{Path: disc, BlurayMenu: true})
	if !handled || out.BlurayMenu || out.DiscNotice != i18n.T("svc.disc.menuMissing") {
		t.Fatalf("not installed: %+v", out)
	}
	// The setting's default menu too.
	_ = a.store.Update(func(st *store.State) { st.Settings.BlurayMenuEnabled = true })
	if out, _, _ := a.resolveDiscPlayable(mpv.PlayRequest{Path: disc}); out.BlurayMenu || out.DiscNotice == "" {
		t.Fatalf("default menu, not installed: %+v", out)
	}
	// Direct play asked for: no notice.
	if out, _, _ := a.resolveDiscPlayable(mpv.PlayRequest{Path: disc, ForceDirect: true}); out.DiscNotice != "" {
		t.Fatalf("direct: %+v", out)
	}

	// Installed (the legacy runtime\bdj counts): the menu opens.
	legacy := filepath.Join(a.store.PortableRoot, "runtime", "bdj")
	for n, c := range map[string]string{"libbluray-j2se-1.5.1.jar": "jar", testJVMLibRel(): "jvm"} {
		p := filepath.Join(legacy, filepath.FromSlash(n))
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		_ = os.WriteFile(p, []byte(c), 0o644)
	}
	a.syncExtensions()
	out, handled, err := a.resolveDiscPlayable(mpv.PlayRequest{Path: disc, BlurayMenu: true})
	if err != nil || !handled || !out.BlurayMenu || out.DiscDevice != disc || out.DiscNotice != "" {
		t.Fatalf("installed: %+v %v", out, err)
	}
}

func TestCatalogPlatformUnavailable(t *testing.T) {
	a := newTestAPI(t)
	z, sum := bdjZip(t)
	srv := catalogServer(t, map[string][]byte{"bdj-menu-1.0.zip": z}, []extcat.Entry{
		{ID: extBDJ, Version: "1.0", Category: extcat.CatInteract, Platform: "plan9-386", Size: int64(len(z)), SHA256: sum, URL: "bdj-menu-1.0.zip"},
	}, nil)
	useCatalog(t, srv.URL+"/rel/extensions.json")
	cat := a.ExtensionCatalog(true)
	if cat.State != "ok" {
		t.Fatalf("state = %q, want ok", cat.State)
	}
	var found *ExtCatalogItem
	for i := range cat.Items {
		if cat.Items[i].ID == extBDJ {
			found = &cat.Items[i]
			break
		}
	}
	if found == nil || !found.PlatformUnavailable || found.Compatible || found.Newer {
		t.Fatalf("expected PlatformUnavailable for %s, got %+v", extBDJ, found)
	}
	if _, err := a.ExtensionInstall(extBDJ); err == nil || !strings.Contains(err.Error(), i18n.T("ext.err.platformUnavailable")) {
		t.Fatalf("expected platformUnavailable error, got %v", err)
	}
}
