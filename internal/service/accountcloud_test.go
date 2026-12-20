package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// newNamedLocalPC is a PC whose default account is a local one with a
// name (and the username made from it).
func newNamedLocalPC(t *testing.T, name string) *testPC {
	pc := newLocalPC(t)
	pc.run(func(a *AppAPI) {
		if _, err := a.AccountNameDefault(store.LocalProfile{Name: name}); err != nil {
			t.Fatal(err)
		}
	})
	return pc
}

func historyPaths(st store.State) map[string]bool {
	out := map[string]bool{}
	for _, h := range st.History {
		out[h.Path] = true
	}
	return out
}

// 开启云同步 never merges silently: a username already in the folder is
// refused until the page says 合并 or 另存为新账户 with a free username
// (compared as the folder does, ignoring case).
func TestCloudEnableUsernameConflict(t *testing.T) {
	dav, port := testDav(t)
	pcA := newTestPC(t, "Alice", port)
	_ = pcA.a.store.Update(func(s *store.State) {
		s.History = []store.HistoryEntry{{MediaID: "a", Title: "A", Path: localFile(`a.mkv`), ServerID: "local", PlayedAt: 1000}}
	})
	pcA.sync(t)

	pcL := newNamedLocalPC(t, "alice")
	pcL.run(func(a *AppAPI) {
		if p, _ := a.activeProfile(); p.Username != "alice" {
			t.Fatalf("username from the name: %+v", p)
		}
		for _, u := range []string{"", "ALICE"} {
			_, err := a.AccountCloudEnable(davLoc(port), cloudNew, u)
			if err == nil || !strings.Contains(err.Error(), "Alice") {
				t.Errorf("username %q in use was taken: %v", u, err)
			}
		}
		if p, _ := a.activeProfile(); p.SyncEnabled || p.SyncID != "" {
			t.Errorf("a refused upload changed the account: %+v", p)
		}
		if files := accountFiles(t, dav); len(files) != 1 {
			t.Errorf("a refused upload wrote a file: %v", files)
		}
		if _, err := a.AccountCloudEnable(davLoc(port), cloudNew, "  Alice 2 "); err != nil {
			t.Fatal(err)
		}
		p, _ := a.activeProfile()
		if p.Username != "Alice_2" || !p.SyncEnabled || p.SyncID == "" || p.SyncError != "" || p.Name != "alice" {
			t.Errorf("saved as a new account: %+v", p)
		}
	})
	files := accountFiles(t, dav)
	if all := strings.Join(files, " "); len(files) != 2 || !strings.Contains(all, "MyPlayerGO-Alice-") || !strings.Contains(all, "MyPlayerGO-Alice_2-") {
		t.Errorf("files after 另存为新账户: %v", files)
	}
	if st := pcA.a.store.Snapshot(); len(st.History) != 1 {
		t.Errorf("Alice changed")
	}
	pcA.sync(t)
	if st := pcA.a.store.Snapshot(); len(st.History) != 1 {
		t.Errorf("the new account's records reached Alice: %d", len(st.History))
	}

	// The username is fixed: a page can't change it.
	pcL.run(func(a *AppAPI) {
		st := a.store.Snapshot()
		ps := append([]store.LocalProfile(nil), st.Profiles...)
		ps[0].Username, ps[0].Name, ps[0].SyncID, ps[0].SyncHost = "Mallory", "Alice the second", "", "elsewhere"
		_ = a.SaveProfiles(ps, st.ActiveProfileID)
		p, _ := a.activeProfile()
		if p.Username != "Alice_2" || p.Name != "Alice the second" || p.SyncID == "" || p.SyncHost != "127.0.0.1" {
			t.Errorf("a page's copy changed what it can't: %+v", p)
		}
	})
}

// 合并 (after the page asked): the local account takes the folder's
// account of its username, and both sides end with both records.
func TestCloudEnableMerge(t *testing.T) {
	dav, port := testDav(t)
	pcA := newTestPC(t, "Alice", port)
	_ = pcA.a.store.Update(func(s *store.State) {
		s.History = []store.HistoryEntry{{MediaID: "a", Title: "A", Path: localFile(`from-cloud.mkv`), ServerID: "local", PlayedAt: 1000}}
		s.FavoriteIDs = []string{"fav-cloud"}
	})
	pcA.sync(t)
	aliceID := remoteIDOf(t, pcA.a, port, "Alice")

	pcL := newNamedLocalPC(t, "Alice")
	_ = pcL.a.store.Update(func(s *store.State) {
		s.History = []store.HistoryEntry{{MediaID: "l", Title: "L", Path: localFile(`from-local.mkv`), ServerID: "local", PlayedAt: 2000}}
		s.FavoriteIDs = []string{"fav-local"}
	})
	pcL.run(func(a *AppAPI) {
		if _, err := a.AccountCloudEnable(davLoc(port), cloudMerge, ""); err != nil {
			t.Fatal(err)
		}
		p, _ := a.activeProfile()
		if p.SyncID != aliceID || p.Username != "Alice" || p.SyncError != "" || !p.SyncEnabled {
			t.Errorf("merged profile: %+v", p)
		}
		st := a.store.Snapshot()
		if h := historyPaths(st); !h[localFile(`from-cloud.mkv`)] || !h[localFile(`from-local.mkv`)] || len(st.FavoriteIDs) != 2 {
			t.Errorf("local after merging: %v %v", h, st.FavoriteIDs)
		}
	})
	if files := accountFiles(t, dav); len(files) != 1 {
		t.Errorf("merging made another file: %v", files)
	}
	pcA.sync(t)
	st := pcA.a.store.Snapshot()
	if h := historyPaths(st); !h[localFile(`from-local.mkv`)] || len(st.FavoriteIDs) != 2 {
		t.Errorf("cloud side after merging: %v %v", h, st.FavoriteIDs)
	}

	// Merging with an account that isn't there is refused.
	pcM := newNamedLocalPC(t, "Nobody")
	pcM.run(func(a *AppAPI) {
		if _, err := a.AccountCloudEnable(davLoc(port), cloudMerge, ""); err == nil {
			t.Errorf("merged with a missing account")
		}
	})
}

// 从云端添加 makes a separate account folder on this PC: the current
// account keeps its own data; adding the same account twice is refused.
// 停止云同步 turns it local again, keeping its data and the cloud file.
func TestAddFromCloudSeparateAccount(t *testing.T) {
	dav, port := testDav(t)
	pcA := newTestPC(t, "Alice", port)
	_ = pcA.a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{vfs.NormalizeServer(store.MountServer{ID: "srv-a1", Name: "NAS", Protocol: "SMB", Host: "nas", Path: "movies"})}
		s.History = []store.HistoryEntry{{MediaID: "a", Title: "A", Path: localFile(`cloud.mkv`), ServerID: "local", PlayedAt: 1000}}
		s.Settings.Theme = "dark"
		s.Profiles[0].Signature = "周末电影院"
	})
	pcA.sync(t)

	pcX := newNamedLocalPC(t, "Alice") // same username here: still separate
	_ = pcX.a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{vfs.NormalizeServer(store.MountServer{ID: "srv-x1", Name: "Mine", Protocol: "SMB", Host: "x-nas", Path: "x"})}
		s.History = []store.HistoryEntry{{MediaID: "x", Title: "X", Path: localFile(`mine.mkv`), ServerID: "local", PlayedAt: 5}}
	})
	pcX.run(func(a *AppAPI) {
		home := a.store.ActiveAccountID()
		id := remoteIDOf(t, a, port, "Alice")
		st, err := a.AccountAddFromCloud(davLoc(port), id, "")
		if err != nil {
			t.Fatal(err)
		}
		added := st.ActiveProfileID
		if added == home || len(st.Profiles) != 2 {
			t.Fatalf("not a new account: %s %+v", added, st.Profiles)
		}
		if _, err := os.Stat(filepath.Join(a.store.AccountDirOf(added), "state.json")); err != nil {
			t.Errorf("no folder for the added account: %v", err)
		}
		p, _ := a.activeProfile()
		if p.Username != "Alice" || p.Name != "Alice" || p.SyncID != id || p.Signature != "周末电影院" || p.Emoji != "🦦" {
			t.Errorf("added profile: %+v", p)
		}
		cur := a.store.Snapshot()
		if len(cur.Servers) != 1 || cur.Servers[0].Host != "nas" || !historyPaths(cur)[localFile(`cloud.mkv`)] || historyPaths(cur)[localFile(`mine.mkv`)] || cur.Settings.Theme != "dark" {
			t.Errorf("added account's data: %+v %+v", cur.Servers, cur.History)
		}
		if _, err := a.AccountAddFromCloud(davLoc(port), id, ""); err == nil {
			t.Errorf("added the same account twice")
		}
		st, _ = a.AccountSwitch(home)
		if len(st.Servers) != 1 || st.Servers[0].Host != "x-nas" || len(st.History) != 1 || st.History[0].Path != localFile(`mine.mkv`) {
			t.Errorf("the current account changed: %+v %+v", st.Servers, st.History)
		}
		_, _ = a.AccountSwitch(added)
		st, err = a.AccountCloudDisable(added)
		if err != nil {
			t.Fatal(err)
		}
		p, _ = a.activeProfile()
		if p.SyncEnabled || p.SyncID != "" || len(st.Servers) != 1 || len(st.History) != 1 {
			t.Errorf("after 停止云同步: %+v servers %d history %d", p, len(st.Servers), len(st.History))
		}
		if _, err := a.AccountSyncNow(); err == nil {
			t.Errorf("a local account synced")
		}
	})
	if files := accountFiles(t, dav); len(files) != 1 {
		t.Errorf("cloud file after adding and stopping: %v", files)
	}
}

// The signature and the display name sync like the avatar; the username
// and the file's name stay.
func TestSignatureSync(t *testing.T) {
	dav, port := testDav(t)
	pcA := newTestPC(t, "Alice", port)
	pcA.sync(t)
	pcB := newLocalPC(t)
	pcB.run(func(a *AppAPI) {
		if _, err := a.AccountAddFromCloud(davLoc(port), remoteIDOf(t, a, port, "Alice"), ""); err != nil {
			t.Fatal(err)
		}
	})
	before := accountFiles(t, dav)
	pcA.run(func(a *AppAPI) {
		st := a.store.Snapshot()
		ps := append([]store.LocalProfile(nil), st.Profiles...)
		ps[0].Signature = "  今晚   看什么？这是一句非常非常长的签名，应该被截断到三十个字以内才对吧  "
		ps[0].Name = "爱丽丝"
		_ = a.SaveProfiles(ps, st.ActiveProfileID)
		p, _ := a.activeProfile()
		if n := len([]rune(p.Signature)); n != signatureMax || strings.Contains(p.Signature, "  ") {
			t.Errorf("signature not cut to one short line: %q (%d)", p.Signature, n)
		}
		a.accountTick(false)
	})
	pcA.sync(t)
	pcB.sync(t)
	pA, _ := pcA.a.activeProfile()
	var pB store.LocalProfile
	pcB.run(func(a *AppAPI) { pB, _ = a.activeProfile() })
	if pB.Signature != pA.Signature || pB.Name != "爱丽丝" || pB.Username != "Alice" {
		t.Errorf("B's profile: %+v", pB)
	}
	if after := accountFiles(t, dav); len(after) != 1 || after[0] != before[0] {
		t.Errorf("file renamed: %v → %v", before, after)
	}
	// Cleared on B: A follows.
	pcB.run(func(a *AppAPI) {
		st := a.store.Snapshot()
		ps := append([]store.LocalProfile(nil), st.Profiles...)
		for i := range ps {
			if ps[i].ID == st.ActiveProfileID {
				ps[i].Signature = ""
			}
		}
		_ = a.SaveProfiles(ps, st.ActiveProfileID)
		a.accountTick(false)
	})
	pcB.sync(t)
	pcA.sync(t)
	if p, _ := pcA.a.activeProfile(); p.Signature != "" {
		t.Errorf("cleared signature didn't reach A: %q", p.Signature)
	}
}

// Accounts synced before usernames keep their files: the username comes
// from the name the file is named after, the file gains it inside, nothing
// is renamed or lost, and a second PC adopts the file's username.
func TestUsernameMigrationKeepsSyncFile(t *testing.T) {
	dav, port := testDav(t)
	_ = os.MkdirAll(filepath.Join(dav, "shared"), 0o755)
	old := accountDoc{Format: accountFormat, Version: accountVersion, ID: "abcd1234", UpdatedAt: 1,
		Profile:  syncRec{T: 1, V: mustJSON(map[string]string{"name": "Alice Liddell", "emoji": "🦦"})},
		Sections: map[string]syncSection{"favorites": {"fav-old": {T: 1, V: json.RawMessage("true")}}}}
	raw, _ := json.Marshal(old)
	const file = "MyPlayerGO-Alice_Liddell-abcd1234.json"
	_ = os.WriteFile(filepath.Join(dav, "shared", file), raw, 0o644)

	pc := newTestPC(t, "Alice", port)
	_ = pc.a.store.Update(func(s *store.State) {
		s.Profiles[0].Name, s.Profiles[0].Username, s.Profiles[0].SyncID, s.Profiles[0].LastSynced = "Alice Liddell", "", "abcd1234", "2026-12-17 10:00"
	})
	if p, _ := pc.a.activeProfile(); p.Username != "Alice_Liddell" {
		t.Fatalf("username from the name: %+v", p)
	}
	pc.sync(t)
	if files := accountFiles(t, dav); len(files) != 1 || files[0] != file {
		t.Fatalf("file after migrating: %v", files)
	}
	doc := readDoc(t, dav)
	if doc.Username != "Alice_Liddell" || doc.ID != "abcd1234" {
		t.Errorf("doc after migrating: %q %q", doc.Username, doc.ID)
	}
	if st := pc.a.store.Snapshot(); len(st.FavoriteIDs) != 1 || st.FavoriteIDs[0] != "fav-old" {
		t.Errorf("records lost: %v", st.FavoriteIDs)
	}
	// A PC whose name gave another username adopts the file's.
	pc2 := newTestPC(t, "Other", port)
	_ = pc2.a.store.Update(func(s *store.State) {
		s.Profiles[0].SyncID, s.Profiles[0].Username = "abcd1234", "Someone"
	})
	pc2.sync(t)
	if p, _ := pc2.a.activeProfile(); p.Username != "Alice_Liddell" || p.Name != "Alice Liddell" {
		t.Errorf("second PC's profile: %+v", p)
	}
	if files := accountFiles(t, dav); len(files) != 1 || files[0] != file {
		t.Errorf("file renamed by the second PC: %v", files)
	}
}

// newFreshPC is a first launch: a new data folder, nothing chosen yet (the
// default account is unnamed and accounts are hidden).
func newFreshPC(t *testing.T) *testPC {
	dir := t.TempDir()
	st := store.NewManagerAt(dir, dir)
	gw, err := vfs.StartGateway(st)
	if err != nil {
		t.Fatal(err)
	}
	return &testPC{a: &AppAPI{store: st, gateway: gw, mpv: mpv.NewController(dir, st, nil)}}
}

// aliceInCloud is a cloud account with records, settings and an 账户密码.
func aliceInCloud(t *testing.T, port int, pass string) *testPC {
	pcA := newTestPC(t, "Alice", port)
	_ = pcA.a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{vfs.NormalizeServer(store.MountServer{ID: "srv-a1", Name: "NAS", Protocol: "SMB", Host: "nas", Path: "movies", Username: "nasuser", Password: "smb-secret"})}
		s.History = []store.HistoryEntry{{MediaID: "a", Title: "A", Path: localFile(`from-cloud.mkv`), ServerID: "local", PlayedAt: 1000}}
		s.FavoriteIDs = []string{"fav-cloud"}
		s.Settings.Theme, s.Settings.SeekForwardSec = "dark", 30
		s.Profiles[0].Signature = "周末电影院"
	})
	pcA.sync(t)
	if pass != "" {
		pcA.run(func(a *AppAPI) {
			if _, err := a.AccountPasswordSet("", pass); err != nil {
				t.Fatal(err)
			}
		})
	}
	return pcA
}

// 登录云端账户 on a fresh install: the empty default account becomes the
// cloud account (one account, its identity, servers with their logins,
// records and settings: the cloud's win over the appearance picked during
// the 引导); a wrong password changes nothing; the cloud keeps one file.
func TestSignInFreshInstallBecomesAccount(t *testing.T) {
	cheapLogins(t)
	dav, port := testDav(t)
	const pass = "correct horse battery"
	aliceInCloud(t, port, pass)

	pc := newFreshPC(t)
	_ = pc.a.store.Update(func(s *store.State) { s.Settings.Theme, s.Settings.Language = "light", "en-US" })
	pc.run(func(a *AppAPI) {
		home := a.store.ActiveAccountID()
		if !a.accountEmpty("") {
			t.Fatalf("a fresh install with an appearance picked is not empty")
		}
		id := remoteIDOf(t, a, port, "Alice")
		for _, wrong := range []string{"", "not the password"} {
			if res, err := a.AccountSignIn(davLoc(port), id, wrong, ""); err == nil || res.Ask {
				t.Errorf("signed in with password %q: %v", wrong, err)
			}
		}
		if p, _ := a.activeProfile(); p.SyncID != "" || p.SyncEnabled || a.store.Snapshot().Settings.AccountEnabled {
			t.Fatalf("a refused sign-in changed the account: %+v", p)
		}
		res, err := a.AccountSignIn(davLoc(port), id, pass, "")
		if err != nil || res.Ask {
			t.Fatalf("sign-in: ask %v, %v", res.Ask, err)
		}
		if len(res.Profiles) != 1 || res.ActiveProfileID != home {
			t.Fatalf("not one account: active %s %+v", res.ActiveProfileID, res.Profiles)
		}
		p, _ := a.activeProfile()
		if p.SyncID != id || p.Username != "Alice" || p.Name != "Alice" || p.Emoji != "🦦" || p.Signature != "周末电影院" || !p.SyncEnabled || p.SyncError != "" || !p.LoginSync {
			t.Errorf("signed-in account: %+v", p)
		}
		st := a.store.Snapshot()
		nas, ok := serverByHost(st, "nas")
		if !ok || nas.Password != "smb-secret" || nas.Username != "nasuser" || len(st.Servers) != 1 {
			t.Errorf("servers: %+v", st.Servers)
		}
		if h := historyPaths(st); !h[localFile(`from-cloud.mkv`)] || len(st.FavoriteIDs) != 1 {
			t.Errorf("records: %v %v", h, st.FavoriteIDs)
		}
		if st.Settings.Theme != "dark" || st.Settings.SeekForwardSec != 30 || !st.Settings.AccountEnabled {
			t.Errorf("settings: theme %q seek %d accounts %v", st.Settings.Theme, st.Settings.SeekForwardSec, st.Settings.AccountEnabled)
		}
		if ents, _ := os.ReadDir(filepath.Join(a.store.DataDir, "accounts")); len(ents) != 2 { // accounts.json + the one folder
			t.Errorf("account folders: %d", len(ents))
		}
	})
	if files := accountFiles(t, dav); len(files) != 1 {
		t.Errorf("cloud files after signing in: %v", files)
	}
}

// 登录云端账户 with data here: nothing changes until the page has asked;
// 合并到这个账户 joins the cloud account (both sides end with both
// records), 添加为新账户 adds it beside the local one. A changed setting
// counts as data too.
func TestSignInWithLocalDataAsks(t *testing.T) {
	dav, port := testDav(t)
	pcA := aliceInCloud(t, port, "")

	pcL := newFreshPC(t)
	_ = pcL.a.store.Update(func(s *store.State) {
		s.History = []store.HistoryEntry{{MediaID: "l", Title: "L", Path: localFile(`from-local.mkv`), ServerID: "local", PlayedAt: 2000}}
	})
	pcL.run(func(a *AppAPI) {
		home := a.store.ActiveAccountID()
		id := remoteIDOf(t, a, port, "Alice")
		res, err := a.AccountSignIn(davLoc(port), id, "", "")
		if err != nil || !res.Ask {
			t.Fatalf("with local data: ask %v, %v", res.Ask, err)
		}
		if p, _ := a.activeProfile(); p.SyncID != "" || p.SyncEnabled || len(a.store.Snapshot().Profiles) != 1 {
			t.Fatalf("asking changed the account: %+v", p)
		}
		res, err = a.AccountSignIn(davLoc(port), id, "", cloudMerge)
		if err != nil || res.Ask {
			t.Fatalf("merge: %v", err)
		}
		p, _ := a.activeProfile()
		if len(res.Profiles) != 1 || p.ID != home || p.SyncID != id || p.Name != "Alice" || p.SyncError != "" {
			t.Errorf("merged account: %+v", res.Profiles)
		}
		if h := historyPaths(a.store.Snapshot()); !h[localFile(`from-cloud.mkv`)] || !h[localFile(`from-local.mkv`)] {
			t.Errorf("local after merging: %v", h)
		}
	})
	pcA.sync(t)
	if h := historyPaths(pcA.a.store.Snapshot()); !h[localFile(`from-local.mkv`)] {
		t.Errorf("cloud side after merging: %v", h)
	}

	pcN := newFreshPC(t)
	_ = pcN.a.store.Update(func(s *store.State) { s.Settings.SeekForwardSec = 15 })
	pcN.run(func(a *AppAPI) {
		home := a.store.ActiveAccountID()
		id := remoteIDOf(t, a, port, "Alice")
		if res, err := a.AccountSignIn(davLoc(port), id, "", ""); err != nil || !res.Ask {
			t.Fatalf("a changed setting didn't ask: %v %v", res.Ask, err)
		}
		res, err := a.AccountSignIn(davLoc(port), id, "", cloudNew)
		if err != nil || res.Ask {
			t.Fatalf("new: %v", err)
		}
		if len(res.Profiles) != 2 || res.ActiveProfileID == home || !historyPaths(a.store.Snapshot())[localFile(`from-cloud.mkv`)] {
			t.Errorf("added as a new account: %s %+v", res.ActiveProfileID, res.Profiles)
		}
		st, _ := a.AccountSwitch(home)
		if len(st.History) != 0 || st.Settings.SeekForwardSec != 15 {
			t.Errorf("the local account changed: %+v %d", st.History, st.Settings.SeekForwardSec)
		}
	})
	if files := accountFiles(t, dav); len(files) != 1 {
		t.Errorf("cloud files: %v", files)
	}
}
