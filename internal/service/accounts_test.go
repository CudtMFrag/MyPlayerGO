package service

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/iptv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// newLocalPC is a PC whose default account is a named local one.
func newLocalPC(t *testing.T) *testPC {
	dir := t.TempDir()
	st := store.NewManagerAt(dir, dir)
	gw, err := vfs.StartGateway(st)
	if err != nil {
		t.Fatal(err)
	}
	pc := &testPC{a: &AppAPI{store: st, gateway: gw, mpv: mpv.NewController(dir, st, nil)}}
	_ = st.Update(func(s *store.State) {
		s.Settings.AccountEnabled = true
		s.Profiles[0].Name = "Home"
	})
	return pc
}

func writeIptv(t *testing.T, a *AppAPI, src ...iptv.Source) {
	t.Helper()
	raw, _ := json.Marshal(iptv.State{Sources: src})
	_ = os.MkdirAll(filepath.Join(a.store.AccountDir(), "iptv"), 0o755)
	if err := os.WriteFile(filepath.Join(a.store.AccountDir(), "iptv", "iptv.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// Switching re-points everything that keeps an account's data: the 票夹,
// IPTV, recent searches, the library index and the corrections.
func TestAccountSwitchFollowsServices(t *testing.T) {
	pc := newLocalPC(t)
	film := localFile(`Films\Dune.mkv`)
	var home, kid string
	pc.run(func(a *AppAPI) {
		home = a.store.ActiveAccountID()
		_ = a.store.Update(func(s *store.State) {
			s.Servers = []store.MountServer{{ID: "srv-1", Name: "NAS", Protocol: "SMB", Host: "nas", Path: "movies", Password: "pw"}}
			s.History = []store.HistoryEntry{{MediaID: "m1", Path: film, ServerID: "local", PlayedAt: 1}}
			s.Settings.Theme, s.Settings.HwdecMode = "dark", "no"
		})
		ts := a.tickets()
		ts.list = []Ticket{{ID: "t-home", Title: "Dune", Path: film}}
		_ = ts.saveLocked()
		writeIptv(t, a, iptv.Source{ID: "tv-1", Name: "Home TV", URL: "http://127.0.0.1:1/a.m3u"})
		_ = a.meta().store.Put("local|"+film, scrape.Meta{Source: "custom", Custom: true, Locked: true, Kind: "movie", Title: "沙丘（家）"})
		_ = a.meta().store.Put("local|D:\\Films\\Other.mkv", scrape.Meta{Source: "tmdb", Kind: "movie", ID: 7, Title: "Auto"})
		_ = a.SearchSavePrefs(SearchPrefsData{Recent: []string{"dune"}, Scope: "all"})
		a.saveLibraryCache([]vfs.MediaItem{{ID: "m1", Title: "Dune"}})

		st, err := a.AccountCreate(store.LocalProfile{Name: "Kid", Emoji: "🐣"}, false)
		if err != nil {
			t.Fatal(err)
		}
		kid = st.ActiveProfileID
		if kid == home || len(st.Profiles) != 2 {
			t.Fatalf("create: %s %+v", kid, st.Profiles)
		}
		if len(st.Servers) != 0 || len(st.History) != 0 || st.Settings.Theme != store.DefaultState().Settings.Theme || st.Settings.HwdecMode != "no" {
			t.Errorf("kid's state: servers %d history %d theme %s hwdec %s", len(st.Servers), len(st.History), st.Settings.Theme, st.Settings.HwdecMode)
		}
		if n := len(a.tickets().list); n != 0 {
			t.Errorf("kid sees %d tickets", n)
		}
		if s := a.iptv().Snapshot().Sources; len(s) != 0 {
			t.Errorf("kid sees IPTV %+v", s)
		}
		if c := a.meta().store.Corrections(); len(c) != 0 {
			t.Errorf("kid sees corrections %+v", c)
		}
		if _, ok := a.meta().store.Get("local|D:\\Films\\Other.mkv"); !ok {
			t.Errorf("the scrape cache is this PC's: an automatic match should stay")
		}
		if p := a.SearchPrefs(); len(p.Recent) != 0 {
			t.Errorf("kid sees searches %v", p.Recent)
		}
		if l := a.GetCachedLibrary(); len(l) != 0 {
			t.Errorf("kid sees the library index")
		}
		// Kid's own things.
		ts = a.tickets()
		ts.list = []Ticket{{ID: "t-kid", Title: "Cars"}}
		_ = ts.saveLocked()
		_ = a.meta().store.Put("local|"+film, scrape.Meta{Source: "custom", Custom: true, Locked: true, Kind: "movie", Title: "沙丘（孩子）"})

		st, err = a.AccountSwitch(home)
		if err != nil {
			t.Fatal(err)
		}
		if len(st.Servers) != 1 || st.Servers[0].Password != "pw" || len(st.History) != 1 || st.Settings.Theme != "dark" {
			t.Errorf("home's state not back: %+v", st.Servers)
		}
		if l := a.tickets().list; len(l) != 1 || l[0].ID != "t-home" {
			t.Errorf("home's tickets: %+v", l)
		}
		if s := a.iptv().Snapshot().Sources; len(s) != 1 || s[0].Name != "Home TV" {
			t.Errorf("home's IPTV: %+v", s)
		}
		if m, ok := a.meta().store.Get("local|" + film); !ok || m.Title != "沙丘（家）" {
			t.Errorf("home's correction: %+v", m)
		}
		if p := a.SearchPrefs(); len(p.Recent) != 1 {
			t.Errorf("home's searches lost")
		}
		if _, err := os.Stat(filepath.Join(a.store.AccountDirOf(kid), correctionsFile)); err != nil {
			t.Errorf("kid's corrections not kept in its folder")
		}

		// And back to the kid once more: its correction returns.
		_, _ = a.AccountSwitch(kid)
		if m, _ := a.meta().store.Get("local|" + film); m.Title != "沙丘（孩子）" {
			t.Errorf("kid's correction: %+v", m)
		}
		if l := a.tickets().list; len(l) != 1 || l[0].ID != "t-kid" {
			t.Errorf("kid's tickets: %+v", l)
		}

		// Removing the active account switches first and deletes its folder.
		st, err = a.AccountRemove(kid, false)
		if err != nil {
			t.Fatal(err)
		}
		if st.ActiveProfileID != home || len(st.Profiles) != 1 {
			t.Errorf("after removing: %s %+v", st.ActiveProfileID, st.Profiles)
		}
		if _, err := os.Stat(a.store.AccountDirOf(kid)); err == nil {
			t.Errorf("removed account's folder left")
		}
		if _, err := a.AccountRemove(home, false); err == nil {
			t.Errorf("removed the last account")
		}
	})
}

// A crash halfway through handing the corrections over is finished on the
// next start, without losing any.
func TestCorrectionsClaimResumes(t *testing.T) {
	pc := newLocalPC(t)
	pc.run(func(a *AppAPI) {
		home := a.store.ActiveAccountID()
		_ = a.meta().store.Put("local|a.mkv", scrape.Meta{Source: "custom", Custom: true, Kind: "movie", Title: "A"})
		_ = a.meta().store.Put("local|b.mkv", scrape.Meta{Source: "custom", Custom: true, Kind: "movie", Title: "B"})
		kid, _ := a.store.CreateAccount(store.LocalProfile{Name: "Kid"}, false)
		// The switch happened and the corrections were written out, then
		// the process died after forgetting one of them.
		_ = a.store.SwitchAccount(kid.ID)
		all := a.meta().store.Corrections()
		_ = writeJSONAtomic(filepath.Join(a.store.AccountDirOf(home), correctionsFile), all)
		_ = a.meta().store.Forget("local|a.mkv")
		a.claimCorrections(a.meta())
		if n := len(a.meta().store.Corrections()); n != 0 {
			t.Errorf("kid has %d corrections", n)
		}
		_ = a.store.SwitchAccount(home)
		a.claimCorrections(a.meta())
		if n := len(a.meta().store.Corrections()); n != 2 {
			t.Errorf("home has %d corrections, want 2", n)
		}
	})
}

// cheapLogins lowers Argon2's costs for the tests.
func cheapLogins(t *testing.T) {
	old := loginKDFParams
	loginKDFParams.Time, loginKDFParams.Memory, loginKDFParams.Threads = 1, 8*1024, 1
	t.Cleanup(func() { loginKDFParams = old })
}

// noSecretsIn fails when the account's sync file carries any secret in a
// readable form.
func noSecretsIn(t *testing.T, step, dav string, secrets []string) {
	t.Helper()
	for _, f := range accountFiles(t, dav) {
		raw, _ := os.ReadFile(filepath.Join(dav, "shared", f))
		for _, s := range secrets {
			if s != "" && strings.Contains(string(raw), s) {
				t.Errorf("%s: sync file carries %q", step, s)
			}
		}
	}
}

func keySecrets(t *testing.T, a *AppAPI) []string {
	t.Helper()
	f := a.readLoginKeyFile()
	if f.Key == "" {
		return nil
	}
	master, _ := base64.RawStdEncoding.DecodeString(f.Key)
	k := newLoginKeys(f.Header, master)
	out := []string{f.Key, hex.EncodeToString(master), base64.StdEncoding.EncodeToString(master)}
	for _, b := range [][]byte{k.enc, k.nonce} {
		out = append(out, hex.EncodeToString(b), base64.StdEncoding.EncodeToString(b), base64.RawStdEncoding.EncodeToString(b))
	}
	return out
}

func serverByHost(st store.State, host string) (store.MountServer, bool) {
	for _, s := range st.Servers {
		if s.Host == host {
			return s, true
		}
	}
	return store.MountServer{}, false
}

// davLoc is the test WebDAV folder as a page sends it.
func davLoc(port int) store.LocalProfile {
	return store.LocalProfile{SyncScheme: "http", SyncHost: "127.0.0.1", SyncPort: port, SyncPath: "dav/shared", SyncUser: testDavUser, SyncPassword: testDavPass}
}

// remoteIDOf is the folder's account of a username.
func remoteIDOf(t *testing.T, a *AppAPI, port int, username string) string {
	t.Helper()
	list, err := a.AccountListRemote(davLoc(port))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range list {
		if sameUsername(r.Username, username) {
			return r.ID
		}
	}
	t.Fatalf("no remote account %q in %+v", username, list)
	return ""
}

func readDoc(t *testing.T, dav string) accountDoc {
	t.Helper()
	files := accountFiles(t, dav)
	if len(files) != 1 {
		t.Fatalf("account files: %v", files)
	}
	var doc accountDoc
	raw, _ := os.ReadFile(filepath.Join(dav, "shared", files[0]))
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	return doc
}

// The 账户密码 decides whether logins sync: none → never (servers need a
// login elsewhere); set → sealed with its key; entered, changed, removed;
// a wrong one never saves anything; the file never holds a secret.
func TestAccountPasswordLogins(t *testing.T) {
	cheapLogins(t)
	dav, port := testDav(t)
	const pass, pass2 = "correct horse battery", "a brand new password"
	secrets := []string{"smb-secret", "nasuser", "jf-secret", "jfuser", pass, pass2}
	pcA := newTestPC(t, "Alice", port)
	_ = pcA.a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{
			vfs.NormalizeServer(store.MountServer{ID: "srv-a1", Name: "NAS", Protocol: "SMB", Host: "nas", Path: "movies", Username: "nasuser", Password: "smb-secret"}),
			vfs.NormalizeServer(store.MountServer{ID: "srv-a2", Name: "Jelly", Protocol: "Jellyfin", Scheme: "http", Host: "jf", Port: 8096, Username: "jfuser", Password: "jf-secret"}),
		}
	})
	// No password (the default): no logins, no header.
	pcA.sync(t)
	noSecretsIn(t, "no password", dav, secrets)
	if doc := readDoc(t, dav); doc.Logins != nil || len(doc.Sections[loginsSection]) != 0 {
		t.Errorf("logins in the file without a password")
	}
	aliceID := ""
	// A PC adding the account now gets servers that need a login.
	pcD := newLocalPC(t)
	pcD.run(func(a *AppAPI) {
		aliceID = remoteIDOf(t, a, port, "Alice")
		if _, err := a.AccountAddFromCloud(davLoc(port), aliceID, "ignored"); err != nil {
			t.Fatal(err)
		}
		nas, ok := serverByHost(a.store.Snapshot(), "nas")
		if !ok || !nas.NeedsLogin || nas.Password != "" || nas.Username != "" {
			t.Errorf("server of an account without password: %+v", nas)
		}
	})

	// Set: the header and ciphertexts only.
	pcA.run(func(a *AppAPI) {
		if _, err := a.AccountPasswordSet("", "short"); err == nil {
			t.Errorf("a short password was taken")
		}
		if _, err := a.AccountPasswordSet("", pass); err != nil {
			t.Fatal(err)
		}
		secrets = append(secrets, keySecrets(t, a)...)
		if p, _ := a.activeProfile(); !p.LoginSync || !p.LoginRemote {
			t.Errorf("profile status after setting: %+v", p)
		}
	})
	noSecretsIn(t, "set", dav, secrets)
	if doc := readDoc(t, dav); doc.Logins == nil || len(doc.Sections[loginsSection]) != 2 {
		t.Fatalf("logins in the file: %+v %d", doc.Logins, len(doc.Sections[loginsSection]))
	}

	// 从云端添加 asks for it: none or a wrong one saves nothing.
	pcC := newLocalPC(t)
	pcC.run(func(a *AppAPI) {
		before := a.store.Snapshot().Profiles
		ents, _ := os.ReadDir(filepath.Join(a.store.DataDir, "accounts"))
		for _, pw := range []string{"", "not the password"} {
			_, err := a.AccountAddFromCloud(davLoc(port), aliceID, pw)
			if err == nil {
				t.Fatalf("added with password %q", pw)
			}
			if pw != "" && !strings.Contains(err.Error(), "账户密码不正确") && !strings.Contains(err.Error(), "Wrong account password") {
				t.Errorf("wrong password: %v", err)
			}
		}
		after, _ := os.ReadDir(filepath.Join(a.store.DataDir, "accounts"))
		if len(a.store.Snapshot().Profiles) != len(before) || len(after) != len(ents) {
			t.Errorf("a failed add left an account behind")
		}
		if _, err := a.AccountAddFromCloud(davLoc(port), aliceID, pass); err != nil {
			t.Fatal(err)
		}
		st := a.store.Snapshot()
		nas, _ := serverByHost(st, "nas")
		jf, _ := serverByHost(st, "jf")
		if nas.Username != "nasuser" || nas.Password != "smb-secret" || nas.NeedsLogin || jf.Password != "jf-secret" {
			t.Errorf("servers not signed in on adding with the password: %+v %+v", nas, jf)
		}
		if p, _ := a.activeProfile(); !p.LoginSync || !p.LoginRemote {
			t.Errorf("added profile: %+v", p)
		}
	})
	noSecretsIn(t, "added", dav, secrets)

	// The PC that added it without a password sees that it has one now.
	pcD.sync(t)
	pcD.run(func(a *AppAPI) {
		if p, _ := a.activeProfile(); p.LoginSync || !p.LoginRemote {
			t.Errorf("D should need the password: %+v", p)
		}
		if _, err := a.AccountPasswordEnter("not the password"); err == nil {
			t.Errorf("a wrong password was entered")
		}
		if f := a.readLoginKeyFile(); f.Key != "" {
			t.Errorf("a wrong password left a key")
		}
		if nas, _ := serverByHost(a.store.Snapshot(), "nas"); nas.Password != "" {
			t.Errorf("a wrong password applied logins")
		}
		if _, err := a.AccountPasswordEnter(pass); err != nil {
			t.Fatal(err)
		}
		nas, _ := serverByHost(a.store.Snapshot(), "nas")
		if nas.Password != "smb-secret" || nas.NeedsLogin {
			t.Errorf("logins not applied after entering: %+v", nas)
		}
		// A change here reaches A.
		_ = a.store.Update(func(s *store.State) {
			for i := range s.Servers {
				if s.Servers[i].Host == "nas" {
					s.Servers[i].Password = "smb-new-secret"
				}
			}
		})
	})
	secrets = append(secrets, "smb-new-secret")
	pcD.sync(t)
	noSecretsIn(t, "login changed", dav, secrets)
	pcA.sync(t)
	pcA.run(func(a *AppAPI) {
		if nas, _ := serverByHost(a.store.Snapshot(), "nas"); nas.Password != "smb-new-secret" {
			t.Errorf("A didn't get the new login: %q", nas.Password)
		}
	})
	pcC.sync(t)

	// Changed: needs the current one; the logins are sealed again with the
	// new key; the other PCs forget theirs and ask, keeping their logins.
	pcA.run(func(a *AppAPI) {
		old := a.readLoginKeyFile()
		if _, err := a.AccountPasswordSet("wrong current", pass2); err == nil {
			t.Errorf("changed without the current password")
		}
		if f := a.readLoginKeyFile(); f.Key != old.Key {
			t.Errorf("a failed change touched the key")
		}
		if _, err := a.AccountPasswordSet(pass, pass2); err != nil {
			t.Fatal(err)
		}
		secrets = append(secrets, keySecrets(t, a)...)
		f := a.readLoginKeyFile()
		if f.Key == old.Key || f.Replace {
			t.Errorf("key file after the change: replace %v same key %v", f.Replace, f.Key == old.Key)
		}
		doc := readDoc(t, dav)
		if doc.Logins == nil || doc.Logins.same(old.Header) || len(doc.Sections[loginsSection]) != 2 {
			t.Fatalf("file after the change: %+v %d", doc.Logins, len(doc.Sections[loginsSection]))
		}
		k := loginKeysOf(f)
		for id, r := range doc.Sections[loginsSection] {
			if _, err := k.open(id, r.V); err != nil {
				t.Errorf("login %s not sealed with the new key: %v", id, err)
			}
		}
	})
	noSecretsIn(t, "changed", dav, secrets)
	for name, pc := range map[string]*testPC{"C": pcC, "D": pcD} {
		pc.sync(t)
		pc.run(func(a *AppAPI) {
			if f := a.readLoginKeyFile(); f.Key != "" {
				t.Errorf("%s kept the old key", name)
			}
			if p, _ := a.activeProfile(); p.LoginSync || !p.LoginRemote {
				t.Errorf("%s should ask for the new password: %+v", name, p)
			}
			if nas, _ := serverByHost(a.store.Snapshot(), "nas"); nas.Password != "smb-new-secret" {
				t.Errorf("%s lost its login: %q", name, nas.Password)
			}
		})
	}
	pcC.run(func(a *AppAPI) {
		if _, err := a.AccountPasswordEnter(pass); err == nil {
			t.Errorf("the old password still opens it")
		}
		if _, err := a.AccountPasswordEnter(pass2); err != nil {
			t.Fatal(err)
		}
		if p, _ := a.activeProfile(); !p.LoginSync {
			t.Errorf("C after the new password: %+v", p)
		}
	})
	noSecretsIn(t, "entered new", dav, secrets)

	// Removed: the logins leave the file; every PC keeps its own.
	pcA.run(func(a *AppAPI) {
		if _, err := a.AccountPasswordSet("wrong current", ""); err == nil {
			t.Errorf("removed without the current password")
		}
		if _, err := a.AccountPasswordSet(pass2, ""); err != nil {
			t.Fatal(err)
		}
		if nas, _ := serverByHost(a.store.Snapshot(), "nas"); nas.Password != "smb-new-secret" {
			t.Errorf("removing the password removed this PC's login")
		}
		if f := a.readLoginKeyFile(); f.Key != "" || f.Drop {
			t.Errorf("key file after removing: %+v", f)
		}
		if p, _ := a.activeProfile(); p.LoginSync || p.LoginRemote {
			t.Errorf("A's status after removing: %+v", p)
		}
	})
	noSecretsIn(t, "removed", dav, secrets)
	if doc := readDoc(t, dav); doc.Logins != nil || len(doc.Sections[loginsSection]) != 0 {
		t.Errorf("logins still in the file after removing the password")
	}
	pcC.sync(t)
	pcC.run(func(a *AppAPI) {
		if f := a.readLoginKeyFile(); f.Key != "" {
			t.Errorf("C kept its key")
		}
		if p, _ := a.activeProfile(); p.LoginSync || p.LoginRemote {
			t.Errorf("C's status: %+v", p)
		}
		if nas, _ := serverByHost(a.store.Snapshot(), "nas"); nas.Password != "smb-new-secret" {
			t.Errorf("C lost its login")
		}
	})
	noSecretsIn(t, "after all", dav, secrets)
}

// An account that had 同步登录信息 on (the same header, written by the old
// switch) needs nothing migrated: its 同步密码 is the 账户密码.
func TestOldSyncPasswordIsAccountPassword(t *testing.T) {
	cheapLogins(t)
	dav, port := testDav(t)
	const old = "old sync password"
	pcA := newTestPC(t, "Alice", port)
	_ = pcA.a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{vfs.NormalizeServer(store.MountServer{ID: "srv-a1", Name: "NAS", Protocol: "SMB", Host: "nas", Path: "movies", Username: "nasuser", Password: "smb-secret"})}
	})
	pcA.run(func(a *AppAPI) {
		// What AccountLoginsEnable used to write for a first 同步密码.
		h, master, err := newLoginHeader(old)
		if err != nil {
			t.Fatal(err)
		}
		_ = a.writeLoginKeyFile(loginKeyFile{Header: h, Key: base64.RawStdEncoding.EncodeToString(master)})
	})
	pcA.sync(t)
	pcA.run(func(a *AppAPI) {
		if p, _ := a.activeProfile(); !p.LoginSync || !p.LoginRemote {
			t.Errorf("old state as a password: %+v", p)
		}
	})
	noSecretsIn(t, "old", dav, []string{old, "smb-secret", "nasuser"})
	pcB := newLocalPC(t)
	pcB.run(func(a *AppAPI) {
		if _, err := a.AccountAddFromCloud(davLoc(port), remoteIDOf(t, a, port, "Alice"), old); err != nil {
			t.Fatal(err)
		}
		if nas, _ := serverByHost(a.store.Snapshot(), "nas"); nas.Password != "smb-secret" {
			t.Errorf("the old sync password didn't open the logins: %+v", nas)
		}
	})
	pcA.run(func(a *AppAPI) {
		if _, err := a.AccountPasswordSet(old, ""); err != nil {
			t.Errorf("the old sync password isn't the current password: %v", err)
		}
	})
}

// Servers belong to the account: two PCs of one account merge them item by
// item; another account (on the same PC) has its own; a PC joining with a
// new account folder gets the account's servers and keeps its own apart.
func TestAccountServersMerge(t *testing.T) {
	dav, port := testDav(t)
	pcA := newTestPC(t, "Alice", port)
	_ = pcA.a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{vfs.NormalizeServer(store.MountServer{ID: "srv-a1", Name: "NAS", Protocol: "SMB", Host: "nas", Path: "movies"})}
		s.Shortcuts = []store.FolderShortcut{{ID: "sc-1", Name: "Films", SourceLabel: "本地", Path: localFile(`Films`)}}
		s.Pins = []store.SidebarPin{{ID: "p1", ServerID: "sc-1", Kind: "shortcut", Path: "/4K", Name: "4K"}}
	})
	pcA.sync(t)

	pcB := newTestPC(t, "Alice", port)
	_ = pcB.a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{vfs.NormalizeServer(store.MountServer{ID: "srv-b1", Name: "Office", Protocol: "WebDAV", Scheme: "https", Host: "dav.office", Path: "media"})}
	})
	pcB.sync(t)
	pcA.sync(t)
	for name, pc := range map[string]*testPC{"A": pcA, "B": pcB} {
		st := pc.a.store.Snapshot()
		if len(st.Servers) != 2 {
			t.Errorf("%s has %d servers", name, len(st.Servers))
		}
		if len(st.Shortcuts) != 1 || st.Shortcuts[0].Path != localFile(`Films`) {
			t.Errorf("%s shortcuts: %+v", name, st.Shortcuts)
		}
		if len(st.Pins) != 1 || st.Pins[0].Kind != "shortcut" || st.Pins[0].ServerID != st.Shortcuts[0].ID {
			t.Errorf("%s pins: %+v", name, st.Pins)
		}
	}
	// A renames NAS while B removes Office: both changes win.
	_ = pcA.a.store.Update(func(s *store.State) {
		for i := range s.Servers {
			if s.Servers[i].Host == "nas" {
				s.Servers[i].Name = "家里的 NAS"
			}
		}
	})
	pcA.run(func(a *AppAPI) { a.accountTick(false) }) // the ledger dates the rename
	_ = pcB.a.store.Update(func(s *store.State) {
		out := s.Servers[:0]
		for _, x := range s.Servers {
			if x.Host != "dav.office" {
				out = append(out, x)
			}
		}
		s.Servers = out
	})
	pcB.run(func(a *AppAPI) { a.accountTick(false) })
	pcA.sync(t)
	pcB.sync(t)
	pcA.sync(t)
	for name, pc := range map[string]*testPC{"A": pcA, "B": pcB} {
		st := pc.a.store.Snapshot()
		if len(st.Servers) != 1 || st.Servers[0].Name != "家里的 NAS" {
			t.Errorf("%s after edits: %+v", name, st.Servers)
		}
	}

	// Another (local) account on A has no servers; A's stay.
	pcA.run(func(a *AppAPI) {
		alice := a.store.ActiveAccountID()
		st, err := a.AccountCreate(store.LocalProfile{Name: "Bob"}, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(st.Servers) != 0 || len(st.Shortcuts) != 0 {
			t.Errorf("Bob got Alice's servers")
		}
		st, _ = a.AccountSwitch(alice)
		if len(st.Servers) != 1 {
			t.Errorf("Alice lost servers: %+v", st.Servers)
		}
	})

	// A third PC with its own data adds Alice from the cloud: a new account.
	pcC := newLocalPC(t)
	_ = pcC.a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{vfs.NormalizeServer(store.MountServer{ID: "srv-c1", Name: "C's own", Protocol: "SMB", Host: "c-nas", Path: "x"})}
	})
	pcC.run(func(a *AppAPI) {
		home := a.store.ActiveAccountID()
		if _, err := a.AccountAddFromCloud(davLoc(port), remoteIDOf(t, a, port, "Alice"), ""); err != nil {
			t.Fatal(err)
		}
		st := a.store.Snapshot()
		if len(st.Servers) != 1 || st.Servers[0].Host != "nas" || len(st.Shortcuts) != 1 {
			t.Errorf("C's Alice: %+v", st.Servers)
		}
		_, _ = a.AccountSwitch(home)
		if st := a.store.Snapshot(); len(st.Servers) != 1 || st.Servers[0].Host != "c-nas" {
			t.Errorf("C's own account changed: %+v", st.Servers)
		}
	})
	if files := accountFiles(t, dav); len(files) != 1 {
		t.Errorf("joining made another file: %v", files)
	}
	noSecretsIn(t, "merge", dav, []string{"c-nas"})

	// Removing the active cloud account with its cloud file: the sync of
	// switching away must not bring the file back.
	pcC.run(func(a *AppAPI) {
		var alice string
		for _, p := range a.store.Snapshot().Profiles {
			if p.Name == "Alice" {
				alice = p.ID
			}
		}
		if _, err := a.AccountSwitch(alice); err != nil {
			t.Fatal(err)
		}
		if _, err := a.AccountRemove(alice, true); err != nil {
			t.Fatal(err)
		}
	})
	if files := accountFiles(t, dav); len(files) != 0 {
		t.Errorf("cloud file left after removing with it: %v", files)
	}
}
