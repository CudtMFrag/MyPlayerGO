package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"golang.org/x/net/webdav"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/iptv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

func TestPickRecLastWriterWins(t *testing.T) {
	l := syncSection{
		"a": {T: 20, V: json.RawMessage(`1`)},
		"b": {T: 5, V: json.RawMessage(`1`)},
		"c": {T: 30, Del: true},
		"d": {T: 0, V: json.RawMessage(`"local"`)},
	}
	r := syncSection{
		"a": {T: 10, V: json.RawMessage(`2`)},
		"b": {T: 9, Del: true},
		"c": {T: 25, V: json.RawMessage(`3`)},
		"d": {T: 0, V: json.RawMessage(`"remote"`)},
		"e": {T: 1, V: json.RawMessage(`4`)},
	}
	m := mergeSection(l, r)
	if string(m["a"].V) != "1" {
		t.Errorf("newer local value should win: %+v", m["a"])
	}
	if !m["b"].Del {
		t.Errorf("newer remote removal should win: %+v", m["b"])
	}
	if !m["c"].Del {
		t.Errorf("newer local removal should win over an older copy: %+v", m["c"])
	}
	if string(m["d"].V) != `"remote"` {
		t.Errorf("a tie (unknown age) keeps the account's copy: %+v", m["d"])
	}
	if string(m["e"].V) != "4" {
		t.Errorf("remote-only item kept: %+v", m["e"])
	}
	ch := diffSection(l, m)
	if _, ok := ch.Set["e"]; !ok || len(ch.Del) != 1 || ch.Del[0] != "b" {
		t.Errorf("changes to apply: %+v", ch)
	}
	if _, ok := ch.Set["a"]; ok {
		t.Errorf("unchanged local item re-applied: %+v", ch)
	}
}

func TestLedgerDatesChanges(t *testing.T) {
	l := syncLedger{Sections: map[string]map[string]ledgerRec{}}
	items := map[string]localItem{"x": {V: json.RawMessage(`1`)}, "h": {V: json.RawMessage(`2`), N: 77}}
	l.observe("s", items, 1000, nil)
	if l.Sections["s"]["x"].T != 0 || l.Sections["s"]["h"].T != 77 {
		t.Fatalf("first look dates items with their own time or 0: %+v", l.Sections["s"])
	}
	items["x"] = localItem{V: json.RawMessage(`5`)}
	items["y"] = localItem{V: json.RawMessage(`6`)}
	delete(items, "h")
	if !l.observe("s", items, 2000, nil) {
		t.Fatal("changes not reported")
	}
	s := l.Sections["s"]
	if s["x"].T != 2000 || s["y"].T != 2000 || !s["h"].Del || s["h"].T != 2000 {
		t.Fatalf("change, addition and removal dated now: %+v", s)
	}
	if l.observe("s", items, 3000, nil) {
		t.Fatal("nothing changed but reported")
	}
	// An entry that fell off a full list is no removal.
	delete(items, "y")
	l.observe("s", items, 4000, func(string, ledgerRec) bool { return true })
	if _, ok := l.Sections["s"]["y"]; ok {
		t.Fatal("vanished item should leave the ledger without a tombstone")
	}
}

func TestServerIdentity(t *testing.T) {
	a := store.MountServer{ID: "srv-a", Protocol: "SMB", Host: "NAS", Path: "Movies/"}
	b := store.MountServer{ID: "srv-b", Protocol: "SMB", Host: "nas", Port: 445, Path: "movies", Username: "x", Password: "y"}
	if serverIdentity(a) == "" || serverIdentity(a) != serverIdentity(b) {
		t.Fatalf("same share on two PCs: %q vs %q", serverIdentity(a), serverIdentity(b))
	}
	c := b
	c.Path = "tv"
	if serverIdentity(c) == serverIdentity(b) {
		t.Fatal("another share must differ")
	}
	j1 := store.MountServer{Protocol: "Jellyfin", Scheme: "http", Host: "media.lan"}
	j2 := store.MountServer{Protocol: "Jellyfin", Scheme: "http", Host: "media.lan", Port: 8096}
	if serverIdentity(j1) != serverIdentity(j2) {
		t.Fatal("default port must not matter")
	}
	if serverIdentity(store.MountServer{Protocol: "本地", Path: `D:\Films`}) != "" {
		t.Fatal("a local folder has no identity")
	}
	if strings.Contains(serverIdentity(b), "y") && strings.Contains(serverIdentity(b), "x:") {
		t.Fatal("identity must not carry credentials")
	}
}

func TestURLSecrets(t *testing.T) {
	for _, u := range []string{"http://u:p@h/x.m3u", "http://h/get.php?username=a&password=b", "https://h/x.m3u?token=1", "http://h/x?api_key=1"} {
		if !urlHasSecret(u) {
			t.Errorf("%s should count as carrying a secret", u)
		}
	}
	for _, u := range []string{"https://iptv-org.github.io/iptv/categories/science.m3u", "http://h/list.m3u?group=news"} {
		if urlHasSecret(u) {
			t.Errorf("%s has no secret", u)
		}
	}
}

func TestAccountFileNames(t *testing.T) {
	if got := accountSlug(" 深夜的 海獭/?* "); got != "深夜的_海獭" {
		t.Errorf("slug: %q", got)
	}
	names := []string{"MyPlayerGO-Bob-aaaaaaaa.json", "MyPlayerGO-深夜的_海獭-bbbbbbbb.json", "other.json"}
	f, id, linked := findAccountFile(names, store.LocalProfile{Name: "深夜的 海獭"})
	if f != names[1] || id != "bbbbbbbb" || !linked {
		t.Errorf("join by name: %q %q %v", f, id, linked)
	}
	f, id, linked = findAccountFile(names, store.LocalProfile{Name: "Renamed", SyncID: "aaaaaaaa"})
	if f != names[0] || id != "aaaaaaaa" || linked {
		t.Errorf("find by ID after a rename: %q %q %v", f, id, linked)
	}
}

func TestCorrectionRec(t *testing.T) {
	if _, ok := correctionRec(scrape.Meta{Source: "tmdb", ID: 1, Kind: "movie"}); ok {
		t.Error("an automatic match is no correction")
	}
	r, ok := correctionRec(scrape.Meta{Source: "tmdb", ID: 27205, Kind: "movie", Locked: true, Season: 3})
	if !ok || r.ID != 27205 || r.Season != 0 {
		t.Errorf("a match by hand: %+v", r)
	}
	r, ok = correctionRec(scrape.Meta{Custom: true, Locked: true, Title: "我的片", Kind: "movie", Poster: "x.jpg"})
	if !ok || r.Custom == nil || r.Custom.Title != "我的片" {
		t.Errorf("user's own data: %+v", r)
	}
}

/* ---------- End to end: two PCs sharing one WebDAV folder ---------- */

const (
	testDavUser = "davuser"
	testDavPass = "secret-dav-pass"
)

// testDav is a throwaway WebDAV folder in a temp dir.
func testDav(t *testing.T) (dir string, port int) {
	dir = t.TempDir()
	h := &webdav.Handler{Prefix: "/dav", FileSystem: webdav.Dir(dir), LockSystem: webdav.NewMemLS()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != testDavUser || p != testDavPass {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	u, _ := url.Parse(srv.URL)
	port, _ = strconv.Atoi(u.Port())
	return dir, port
}

// testPC is one PC: its own data folder and the package's per-process
// services (tickets, scraping, IPTV, sync), swapped in while it runs.
type testPC struct {
	a  *AppAPI
	ts *ticketService
	ms *metaService
	im *iptv.Manager
	ac *accountSync
}

var pcMu sync.Mutex

func newTestPC(t *testing.T, name string, port int) *testPC {
	dir := t.TempDir()
	st := store.NewManagerAt(dir, dir)
	gw, err := vfs.StartGateway(st)
	if err != nil {
		t.Fatal(err)
	}
	pc := &testPC{a: &AppAPI{store: st, gateway: gw, mpv: mpv.NewController(dir, st, nil)}}
	_ = st.Update(func(s *store.State) {
		s.Settings.AccountEnabled = true
		s.Profiles = []store.LocalProfile{{
			ID: "prof-" + name, Name: name, Initials: "A", Emoji: "🦦", SyncEnabled: true, LastSynced: "未启用",
			SyncScheme: "http", SyncHost: "127.0.0.1", SyncPort: port, SyncPath: "dav/shared", SyncUser: testDavUser, SyncPassword: testDavPass,
		}}
		s.ActiveProfileID = "prof-" + name
	})
	return pc
}

// run runs f with this PC's services in place.
func (pc *testPC) run(f func(a *AppAPI)) {
	pcMu.Lock()
	defer pcMu.Unlock()
	ticketOnce, metaOnce, acctOnce = sync.Once{}, sync.Once{}, sync.Once{}
	ticketSvc, metaSvc, iptvMgr, acctSvc = pc.ts, pc.ms, pc.im, pc.ac
	if pc.ts != nil {
		ticketOnce.Do(func() {})
	}
	if pc.ms != nil {
		metaOnce.Do(func() {})
	}
	if pc.ac != nil {
		acctOnce.Do(func() {})
	}
	f(pc.a)
	pc.ts, pc.ms, pc.im, pc.ac = ticketSvc, metaSvc, iptvMgr, acctSvc
}

func (pc *testPC) sync(t *testing.T) SyncResult {
	t.Helper()
	var res SyncResult
	var err error
	pc.run(func(a *AppAPI) { res, err = a.AccountSyncNow() })
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	return res
}

func accountFiles(t *testing.T, dir string) []string {
	t.Helper()
	ents, _ := os.ReadDir(filepath.Join(dir, "shared"))
	var out []string
	for _, e := range ents {
		if accountFileRe.MatchString(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestAccountSyncTwoPCs(t *testing.T) {
	dav, port := testDav(t)
	smb := store.MountServer{ID: "srv-a1", Name: "家里的 NAS", Protocol: "SMB", Host: "nas", Path: "movies", Username: "nasuser", Password: "smb-secret", Pinned: true, LibraryPaths: []string{"/Films"}}
	film := "smb://nas/movies/Films/Inception.mkv"

	pcA := newTestPC(t, "Alice", port)
	_ = pcA.a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{vfs.NormalizeServer(smb)}
		s.History = []store.HistoryEntry{{MediaID: "media-1", Title: "Inception", Path: film, ServerID: "srv-a1", PositionSec: 600, DurationSec: 8880, PlayedAt: 1000}}
		s.FavoriteIDs = []string{"media-1", "media-2"}
		s.Pins = []store.SidebarPin{{ID: "p1", ServerID: "srv-a1", Kind: "server", Path: "/Films", Name: "Films"}, {ID: "p2", ServerID: "sc-1", Kind: "shortcut", Path: "/", Name: "Local"}}
		s.Settings.Theme = "dark"
		s.Settings.TmdbKey = "tmdb-secret-key"
		s.Settings.HwdecMode = "no"
		s.DefaultSubtitleStyle.FontSize = 44
	})
	// 观影票根 with a poster, an IPTV list (and two that must stay), a correction.
	pcA.run(func(a *AppAPI) {
		ts := a.tickets()
		_ = os.MkdirAll(ts.dir, 0o755)
		_ = os.WriteFile(filepath.Join(ts.dir, "t1-1.jpg"), []byte("\xff\xd8\xff\xe0\x00\x10JFIF\x00fake"), 0o644)
		ts.list = []Ticket{{ID: "t1-1", No: 1, Title: "Inception", Path: film, ServerID: "srv-a1", Poster: "t1-1.jpg", CreatedAt: 5, EndedAt: 6}}
		_ = ts.saveLocked()
		_ = os.MkdirAll(filepath.Join(a.store.AccountDir(), "iptv"), 0o755)
		raw, _ := json.Marshal(iptv.State{Sources: []iptv.Source{
			{ID: "tv-1", Name: "Science", URL: "http://127.0.0.1:1/science.m3u"},
			{ID: "tv-2", Name: "Paid", URL: "http://127.0.0.1:1/get.php?username=me&password=iptv-secret"},
			{ID: "tv-3", Name: "File", URL: localFile(`lists\mine.m3u`)},
		}})
		_ = os.WriteFile(filepath.Join(a.store.AccountDir(), "iptv", "iptv.json"), raw, 0o644)
		_ = a.meta().store.Put("srv-a1|"+film, scrape.Meta{Source: "custom", Custom: true, Locked: true, Kind: "movie", Title: "盗梦空间（我的版本）", Year: 2010})
	})

	pcA.sync(t)
	files := accountFiles(t, dav)
	if len(files) != 1 || !strings.HasPrefix(files[0], "MyPlayerGO-Alice-") {
		t.Fatalf("account file: %v", files)
	}
	raw, _ := os.ReadFile(filepath.Join(dav, "shared", files[0]))
	for _, secret := range []string{"smb-secret", "nasuser", "tmdb-secret-key", testDavPass, testDavUser, "iptv-secret", "mine.m3u", `"hwdecMode"`, "srv-a1"} {
		if strings.Contains(string(raw), secret) {
			t.Errorf("sync file carries %q", secret)
		}
	}
	var aID string
	pcA.run(func(a *AppAPI) { p, _ := a.activeProfile(); aID = p.SyncID })
	if _, err := os.Stat(filepath.Join(dav, "shared", "MyPlayerGO-"+aID+"-images", "t1-1.jpg")); err != nil {
		t.Errorf("ticket poster not uploaded: %v", err)
	}

	// A second PC joins the account by its name.
	pcB := newTestPC(t, "Alice", port)
	_ = pcB.a.store.Update(func(s *store.State) {
		s.Profiles[0].Emoji = "🐧"
		s.History = []store.HistoryEntry{{MediaID: "media-9", Title: "Home video", Path: localFile(`v.mkv`), ServerID: "local", PlayedAt: 2000}}
	})
	pcB.sync(t)
	stB := pcB.a.store.Snapshot()
	if len(stB.Servers) != 1 {
		t.Fatalf("server not synced: %+v", stB.Servers)
	}
	sb := stB.Servers[0]
	if sb.Password != "" || sb.Username != "" || !sb.NeedsLogin || sb.Host != "nas" || sb.Path != "movies" || !sb.Pinned || len(sb.LibraryPaths) != 1 || sb.ID == "srv-a1" {
		t.Errorf("synced server: %+v", sb)
	}
	var h *store.HistoryEntry
	for i := range stB.History {
		if stB.History[i].Path == film {
			h = &stB.History[i]
		}
	}
	if h == nil || h.ServerID != sb.ID || h.PositionSec != 600 {
		t.Fatalf("history must point at this PC's server: %+v", stB.History)
	}
	if len(stB.History) != 2 || stB.History[0].Path != localFile(`v.mkv`) {
		t.Errorf("own history kept, newest first: %+v", stB.History)
	}
	if len(stB.FavoriteIDs) != 2 {
		t.Errorf("favourites: %v", stB.FavoriteIDs)
	}
	if len(stB.Pins) != 1 || stB.Pins[0].ServerID != sb.ID || stB.Pins[0].Path != "/Films" {
		t.Errorf("pins: %+v", stB.Pins)
	}
	if stB.Settings.Theme != "dark" || stB.DefaultSubtitleStyle.FontSize != 44 {
		t.Errorf("preferences not synced: theme %q size %d", stB.Settings.Theme, stB.DefaultSubtitleStyle.FontSize)
	}
	if stB.Settings.TmdbKey != "" || stB.Settings.HwdecMode == "no" {
		t.Errorf("this PC's own settings were overwritten: %+v", stB.Settings)
	}
	p := stB.Profiles[0]
	if p.SyncID != aID || p.Emoji != "🦦" || p.SyncError != "" {
		t.Errorf("joined profile: %+v", p)
	}
	pcB.run(func(a *AppAPI) {
		ts := a.tickets()
		if len(ts.list) != 1 || ts.list[0].ServerID != sb.ID {
			t.Errorf("tickets: %+v", ts.list)
		}
		if _, err := os.Stat(filepath.Join(ts.dir, "t1-1.jpg")); err != nil {
			t.Errorf("poster not downloaded: %v", err)
		}
		src := a.iptv().ExportState().Sources
		if len(src) != 1 || src[0].Name != "Science" {
			t.Errorf("iptv lists: %+v", src)
		}
		if m, ok := a.meta().store.Get(sb.ID + "|" + film); !ok || !m.Custom || m.Title != "盗梦空间（我的版本）" {
			t.Errorf("correction: %+v %v", m, ok)
		}
	})

	// B removes a favourite and changes the theme; A follows. A renames.
	pcB.run(func(a *AppAPI) {
		_ = a.SaveFavorites([]string{"media-2"})
		s := a.store.Snapshot().Settings
		s.Theme = "light"
		_ = a.store.Update(func(st *store.State) { st.Settings = s })
	})
	pcB.sync(t)
	pcA.sync(t)
	stA := pcA.a.store.Snapshot()
	if len(stA.FavoriteIDs) != 1 || stA.FavoriteIDs[0] != "media-2" {
		t.Errorf("removal did not reach A: %v", stA.FavoriteIDs)
	}
	if stA.Settings.Theme != "light" {
		t.Errorf("newer theme did not reach A: %q", stA.Settings.Theme)
	}
	if stA.Servers[0].Password != "smb-secret" || stA.Servers[0].ID != "srv-a1" {
		t.Errorf("A's own server login must stay: %+v", stA.Servers[0])
	}
	if len(stA.History) != 2 || stA.History[0].ServerID != "local" {
		t.Errorf("B's history on A: %+v", stA.History)
	}

	pcA.run(func(a *AppAPI) {
		st := a.store.Snapshot()
		ps := append([]store.LocalProfile(nil), st.Profiles...)
		ps[0].Name = "Alice Liddell"
		ps[0].SyncID = "" // a page's older copy: the ID must survive
		_ = a.SaveProfiles(ps, st.ActiveProfileID)
	})
	pcA.sync(t)
	// The display name changed; the username (and the file's name) didn't.
	files = accountFiles(t, dav)
	if len(files) != 1 || files[0] != "MyPlayerGO-Alice-"+aID+".json" {
		t.Fatalf("account file after a display name change: %v", files)
	}
	pcB.sync(t)
	if n := pcB.a.store.Snapshot().Profiles[0].Name; n != "Alice Liddell" {
		t.Errorf("rename did not reach B: %q", n)
	}

	// Another person in the same folder gets a file of their own.
	pcC := newTestPC(t, "Bob", port)
	pcC.sync(t)
	if files = accountFiles(t, dav); len(files) != 2 {
		t.Fatalf("second account: %v", files)
	}
	if len(pcC.a.store.Snapshot().FavoriteIDs) != 0 {
		t.Error("Bob got Alice's favourites")
	}
	var list []RemoteAccount
	pcC.run(func(a *AppAPI) { p, _ := a.activeProfile(); list, _ = a.AccountListRemote(p) })
	if len(list) != 2 {
		t.Errorf("remote accounts: %+v", list)
	}
}

func TestAccountSyncMigratesOldFile(t *testing.T) {
	dav, port := testDav(t)
	_ = os.MkdirAll(filepath.Join(dav, "shared"), 0o755)
	old := map[string]any{
		"version": 1,
		"history": []store.HistoryEntry{
			{MediaID: "m-old", Title: "Old", Path: "smb://nas/movies/Old.mkv", ServerID: "srv-other-pc", PlayedAt: 500},
			{MediaID: "m-gone", Title: "Gone", Path: "smb://elsewhere/x/y.mkv", ServerID: "srv-unknown", PlayedAt: 400},
		},
		"favorites": []string{"m-old"},
		"pins":      []store.SidebarPin{},
	}
	raw, _ := json.Marshal(old)
	_ = os.WriteFile(filepath.Join(dav, "shared", legacySyncFile), raw, 0o644)

	pc := newTestPC(t, "Alice", port)
	_ = pc.a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{vfs.NormalizeServer(store.MountServer{ID: "srv-mine", Name: "NAS", Protocol: "SMB", Host: "nas", Path: "movies"})}
		s.FavoriteIDs = []string{"m-new"}
	})
	pc.sync(t)
	st := pc.a.store.Snapshot()
	if len(st.History) != 1 || st.History[0].ServerID != "srv-mine" || st.History[0].Path != "smb://nas/movies/Old.mkv" {
		t.Errorf("old history should land on this PC's server: %+v", st.History)
	}
	if len(st.FavoriteIDs) != 2 {
		t.Errorf("favourites merged: %v", st.FavoriteIDs)
	}
	if _, err := os.Stat(filepath.Join(dav, "shared", legacySyncFile)); err == nil {
		t.Error("old file should be renamed")
	}
	kept, err := os.ReadFile(filepath.Join(dav, "shared", legacyMigratedFile))
	if err != nil || string(kept) != string(raw) {
		t.Errorf("old file must be kept intact as %s: %v", legacyMigratedFile, err)
	}
	if len(accountFiles(t, dav)) != 1 {
		t.Error("account file missing")
	}
}

// NFS, SFTP and FTP servers match across PCs by address; their logins
// (an SFTP key and passphrase too) only travel sealed, never with the
// server's record.
func TestRemoteServerSync(t *testing.T) {
	sftpA := store.MountServer{ID: "a", Protocol: "SFTP", Host: "nas", Path: "/srv/media", Username: "u", PrivateKey: "-----BEGIN OPENSSH PRIVATE KEY-----\nk\n", KeyPassphrase: "pp", HostKey: "SHA256:x"}
	sftpB := store.MountServer{ID: "b", Protocol: "SFTP", Host: "NAS", Port: 22, Path: "/srv/media/"}
	if serverIdentity(sftpA) == "" || serverIdentity(sftpA) != serverIdentity(sftpB) {
		t.Fatalf("same SFTP folder: %q vs %q", serverIdentity(sftpA), serverIdentity(sftpB))
	}
	nfs := store.MountServer{ID: "n", Protocol: "NFS", Host: "nas", Path: "/volume1/video", UID: 1000, GID: 100}
	ftp := store.MountServer{ID: "f", Protocol: "FTP", Scheme: "ftps", Host: "nas", Port: 2121, Path: "/pub"}
	c := &syncCtx{st: store.State{Servers: []store.MountServer{sftpA, nfs, ftp}}}
	for p, want := range map[string]string{
		"sftp://nas/srv/media/Film.mkv":           serverIdentity(sftpA),
		"nfs://nas/volume1/video/Movies/Film.mkv": serverIdentity(nfs),
		"ftp://nas:2121/pub/a/b.mkv":              serverIdentity(ftp),
		"ftp://nas/pub/a.mkv":                     "",
	} {
		if got := c.sidByPath(p); got != want {
			t.Errorf("%s: %q, want %q", p, got, want)
		}
	}

	c.st.Servers = []store.MountServer{sftpA, nfs}
	recs, _ := collectServers(c)
	for _, v := range recs {
		s := string(v.V)
		if strings.Contains(s, "PRIVATE KEY") || strings.Contains(s, "pp") || strings.Contains(s, "SHA256") {
			t.Fatalf("server record carries a secret: %s", s)
		}
	}
	if !strings.Contains(string(recs[serverIdentity(nfs)].V), `"uid":1000`) {
		t.Fatalf("NFS record lacks its UID: %s", recs[serverIdentity(nfs)].V)
	}
	master := make([]byte, 32)
	c.logins = newLoginKeys(&loginHeader{KDF: "argon2id"}, master)
	logins, ok := collectLogins(c)
	if !ok || len(logins) != 1 {
		t.Fatalf("logins: %d %v", len(logins), ok)
	}
	v := logins[serverIdentity(sftpA)].V
	if strings.Contains(string(v), "PRIVATE") {
		t.Fatal("the key isn't sealed")
	}
	l, err := c.logins.open(serverIdentity(sftpA), v)
	if err != nil || l.Key != sftpA.PrivateKey || l.KeyPassphrase != "pp" || l.User != "u" {
		t.Fatalf("opened login: %+v %v", l, err)
	}
}
