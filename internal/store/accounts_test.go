package store

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Every setting is placed on purpose: per account or per PC.
func TestSettingScopesCoverEverySetting(t *testing.T) {
	typ := reflect.TypeOf(SoftwareSettings{})
	fields := map[string]bool{}
	for i := 0; i < typ.NumField(); i++ {
		k := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
		fields[k] = true
		if _, ok := settingScopes[k]; !ok {
			t.Errorf("setting %s has no scope (add it to settingScopes: account or machine)", k)
		}
	}
	for k := range settingScopes {
		if !fields[k] {
			t.Errorf("scoped key %s is not a setting", k)
		}
	}
	// The State's own fields too.
	st := reflect.TypeOf(State{})
	for i := 0; i < st.NumField(); i++ {
		k := strings.Split(st.Field(i).Tag.Get("json"), ",")[0]
		switch k {
		case "settings", "defaultHdrMap", "profiles", "activeProfileId", "schemaVersion":
			continue
		}
		if _, ok := stateScopes[k]; !ok {
			t.Errorf("state field %s has no scope (add it to stateScopes)", k)
		}
	}
	for k := range hdrMachine {
		if _, ok := fieldsOfType(HdrToneMappingSettings{})[k]; !ok {
			t.Errorf("hdr key %s is not an HDR field", k)
		}
	}
	// Secrets and this PC's things never follow an account.
	for _, k := range []string{"tmdbKey", "fileAssociation", "hwdecMode", "cacheSizeMb", "windowMaterial", "closeToTray", "multiInstance", "updateCheckOff", "screenshotFolder", "javaHomePath", "fallbackFont"} {
		if SettingScope(k) != ScopeMachine {
			t.Errorf("%s should be this PC's", k)
		}
	}
	for _, k := range []string{"theme", "accent", "language", "homeStyle", "seekForwardSec", "skipAutoIntro", "searchExclude", "ticketPromptOff"} {
		if SettingScope(k) != ScopeAccount {
			t.Errorf("%s should be the account's", k)
		}
	}
}

func fieldsOfType(v any) map[string]bool {
	out := map[string]bool{}
	t := reflect.TypeOf(v)
	for i := 0; i < t.NumField(); i++ {
		out[strings.Split(t.Field(i).Tag.Get("json"), ",")[0]] = true
	}
	return out
}

func writeJSONFile(t *testing.T, path string, v any) {
	t.Helper()
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeRaw(t, path, raw)
}

func writeRaw(t *testing.T, path string, raw []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// legacyDir is a data folder of the single-state layout with something in
// every part.
func legacyDir(t *testing.T) (string, State) {
	t.Helper()
	dir := t.TempDir()
	st := DefaultState()
	st.Servers = []MountServer{
		{ID: "srv-1", Name: "NAS", Protocol: "SMB", Host: "nas", Path: "movies", Username: "u", Password: "smb-pass"},
		{ID: "srv-2", Name: "Jelly", Protocol: "Jellyfin", Scheme: "http", Host: "jf", Port: 8096, Username: "me", Password: "jf-pass"},
	}
	st.Shortcuts = []FolderShortcut{{ID: "sc-1", Name: "Films", SourceLabel: "本地", Path: `D:\Films`}}
	st.History = []HistoryEntry{{MediaID: "m1", Title: "A", Path: "smb://nas/movies/a.mkv", ServerID: "srv-1", PlayedAt: 10}, {MediaID: "m2", Title: "B", Path: `D:\Films\b.mkv`, ServerID: "local", PlayedAt: 5}}
	st.FavoriteIDs = []string{"m1", "m9"}
	st.Pins = []SidebarPin{{ID: "p1", ServerID: "srv-1", Kind: "server", Path: "/Films", Name: "Films"}}
	st.FontFolders = []FontFolder{{ID: "ff-1", Path: `D:\Fonts`, Enabled: true}}
	st.Settings.Theme, st.Settings.Accent, st.Settings.Language = "dark", "#ff8800", "en-US"
	st.Settings.HwdecMode, st.Settings.TmdbKey, st.Settings.CacheSizeMb, st.Settings.AccountEnabled = "no", "tmdb-key", 2048, true
	st.DefaultSubtitleStyle.FontSize = 52
	st.DefaultHdrMap.ToneMode, st.DefaultHdrMap.TargetPeak = "bright", 1000
	st.Profiles = []LocalProfile{
		{ID: "prof-local", Name: "本地档案", LastSynced: "未启用"},
		{ID: "prof-1765", Name: "Alice", Emoji: "🦦", SyncEnabled: true, SyncHost: "dav", SyncPassword: "dav-pass", SyncID: "abcd1234"},
		{ID: "bad id/../x", Name: "Bob"},
	}
	st.ActiveProfileID = "prof-1765"
	writeJSONFile(t, filepath.Join(dir, "state.json"), st)
	writeRaw(t, filepath.Join(dir, "tickets", "tickets.json"), []byte(`[{"id":"t1","title":"A"}]`))
	writeRaw(t, filepath.Join(dir, "tickets", "t1.jpg"), []byte("jpeg"))
	writeRaw(t, filepath.Join(dir, "iptv", "iptv.json"), []byte(`{"sources":[{"id":"tv-1","name":"S","url":"http://x/a.m3u"}]}`))
	writeRaw(t, filepath.Join(dir, "iptv", "tv-1.playlist.json"), []byte(`{"channels":[]}`))
	writeRaw(t, filepath.Join(dir, "sync", "ledger.json"), []byte(`{"version":1,"sections":{}}`))
	writeRaw(t, filepath.Join(dir, "library-cache.json"), []byte(`{"version":2,"items":[]}`))
	writeRaw(t, filepath.Join(dir, "search", "prefs.json"), []byte(`{"recent":["dune"],"scope":"all"}`))
	writeRaw(t, filepath.Join(dir, "search", "files.json"), []byte(`{"files":[]}`))
	writeRaw(t, filepath.Join(dir, "meta", "index.json"), []byte(`{"version":2,"items":{}}`))
	return dir, st
}

func backups(t *testing.T, dir string) []string {
	t.Helper()
	ents, _ := os.ReadDir(dir)
	var out []string
	for _, e := range ents {
		if strings.HasPrefix(e.Name(), "backup-") {
			out = append(out, e.Name())
		}
	}
	return out
}

func assertRecords(t *testing.T, got State, want State) {
	t.Helper()
	if !reflect.DeepEqual(got.Servers, want.Servers) {
		t.Errorf("servers: %+v", got.Servers)
	}
	if !reflect.DeepEqual(got.Shortcuts, want.Shortcuts) || !reflect.DeepEqual(got.History, want.History) || !reflect.DeepEqual(got.FavoriteIDs, want.FavoriteIDs) || !reflect.DeepEqual(got.Pins, want.Pins) || !reflect.DeepEqual(got.FontFolders, want.FontFolders) {
		t.Errorf("records changed: %+v", got)
	}
	// The data of an earlier version has been through the 引导 (settled when
	// the main process opens it; a read-only open leaves it).
	wantSettings := want.Settings
	if wantSettings.Onboarding == "" && got.Settings.Onboarding == "done" {
		wantSettings.Onboarding = "done"
	}
	if !reflect.DeepEqual(got.Settings, wantSettings) {
		t.Errorf("settings changed:\n got %+v\nwant %+v", got.Settings, wantSettings)
	}
	if got.DefaultSubtitleStyle != want.DefaultSubtitleStyle || got.DefaultHdrMap != want.DefaultHdrMap {
		t.Errorf("subtitle/HDR changed")
	}
}

func TestMigrateToAccounts(t *testing.T) {
	dir, want := legacyDir(t)
	orig, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	m := NewManagerAt(dir, dir)
	if m.MigrateErr != nil || m.Legacy() {
		t.Fatalf("migration failed: %v", m.MigrateErr)
	}
	got := m.Snapshot()
	assertRecords(t, got, want)
	if got.ActiveProfileID != "prof-1765" || len(got.Profiles) != 3 {
		t.Fatalf("accounts: %s %+v", got.ActiveProfileID, got.Profiles)
	}
	if got.Profiles[1].SyncPassword != "dav-pass" || got.Profiles[1].SyncID != "abcd1234" {
		t.Errorf("profile fields lost: %+v", got.Profiles[1])
	}
	bob := got.Profiles[2]
	if !ValidAccountID(bob.ID) || bob.Name != "Bob" {
		t.Errorf("a bad ID gets a usable one: %+v", bob)
	}
	acct := m.AccountDir()
	if acct != filepath.Join(dir, "accounts", "prof-1765") {
		t.Fatalf("account dir %s", acct)
	}
	// The account's files moved in; caches stayed.
	for _, f := range []string{"state.json", "tickets/tickets.json", "tickets/t1.jpg", "iptv/iptv.json", "iptv/tv-1.playlist.json", "sync/ledger.json", "library-cache.json", "search/prefs.json"} {
		if _, err := os.Stat(filepath.Join(acct, f)); err != nil {
			t.Errorf("account lacks %s", f)
		}
	}
	for _, f := range []string{"search/files.json", "meta/index.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("cache %s should stay in the data folder", f)
		}
	}
	for _, f := range []string{"tickets", "iptv", "sync/ledger.json", "library-cache.json", "search/prefs.json"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			t.Errorf("old %s left in the data folder", f)
		}
	}
	// The backup: the original state file, byte for byte, and the old files.
	bk := backups(t, dir)
	if len(bk) != 1 {
		t.Fatalf("backups: %v", bk)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, bk[0], "state.json")); !bytes.Equal(b, orig) {
		t.Errorf("backup state.json differs from the original")
	}
	for _, f := range []string{"tickets/t1.jpg", "iptv/iptv.json", "sync/ledger.json", "library-cache.json", "search/prefs.json"} {
		if _, err := os.Stat(filepath.Join(dir, bk[0], f)); err != nil {
			t.Errorf("backup lacks %s", f)
		}
	}
	// This PC's file has no account data (and no server passwords).
	mach, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	for _, s := range []string{"smb-pass", "jf-pass", `"servers"`, `"history"`, `"theme"`, "dav-pass"} {
		if strings.Contains(string(mach), s) {
			t.Errorf("state.json still holds %s", s)
		}
	}
	for _, s := range []string{`"hwdecMode"`, "tmdb-key", `"fontFolders"`, `"targetPeak"`} {
		if !strings.Contains(string(mach), s) {
			t.Errorf("state.json lacks %s", s)
		}
	}
	accRaw, _ := os.ReadFile(filepath.Join(acct, "state.json"))
	for _, s := range []string{`"hwdecMode"`, "tmdb-key", `"fontFolders"`, `"targetPeak"`, `"profiles"`} {
		if strings.Contains(string(accRaw), s) {
			t.Errorf("account file holds this PC's %s", s)
		}
	}
	// The other accounts: the preferences, no records.
	alice := got
	for _, p := range got.Profiles {
		if p.ID == "prof-local" {
			other, err := m.AccountFileOf(p.ID)
			if err != nil {
				t.Fatal(err)
			}
			if len(other.Servers) != 0 || len(other.History) != 0 || len(other.FavoriteIDs) != 0 || len(other.Shortcuts) != 0 {
				t.Errorf("another profile got records: %+v", other)
			}
			if other.Settings.Theme != "dark" || other.DefaultSubtitleStyle.FontSize != 52 {
				t.Errorf("another profile lacks the preferences")
			}
		}
	}

	// Idempotent: opening again changes nothing and makes no new backup.
	m2 := NewManagerAt(dir, dir)
	if m2.MigrateErr != nil {
		t.Fatal(m2.MigrateErr)
	}
	assertRecords(t, m2.Snapshot(), alice)
	if bk2 := backups(t, dir); len(bk2) != 1 {
		t.Errorf("second open made a backup: %v", bk2)
	}
}

func TestMigrateFreshFolder(t *testing.T) {
	dir := t.TempDir()
	m := NewManagerAt(dir, dir)
	if m.MigrateErr != nil || m.Legacy() {
		t.Fatal(m.MigrateErr)
	}
	st := m.Snapshot()
	if len(st.Profiles) != 1 || st.ActiveProfileID != "prof-local" || st.Settings.AccountEnabled {
		t.Errorf("fresh folder: %+v", st.Profiles)
	}
	if len(backups(t, dir)) != 0 {
		t.Errorf("nothing to back up in a fresh folder")
	}
	if _, err := os.Stat(filepath.Join(dir, "accounts", "prof-local", "state.json")); err != nil {
		t.Errorf("default account file missing")
	}
}

// The first-launch 引导 shows on a fresh data folder only: never after an
// upgrade from a version that already had data (in either layout), and once
// done it stays done; a read-only player never settles it.
func TestOnboardingFirstLaunchOnly(t *testing.T) {
	dir := t.TempDir()
	if got := NewManagerAt(dir, dir).Snapshot().Settings.Onboarding; got != "pending" {
		t.Errorf("fresh folder: %q, want pending", got)
	}
	// Still pending on the next launch (closed before finishing it).
	m := NewManagerAt(dir, dir)
	if got := m.Snapshot().Settings.Onboarding; got != "pending" {
		t.Errorf("second launch: %q, want pending", got)
	}
	_ = m.Update(func(s *State) { s.Settings.Onboarding = "done" })
	if got := NewManagerAt(dir, dir).Snapshot().Settings.Onboarding; got != "done" {
		t.Errorf("after finishing: %q", got)
	}

	// An earlier version's single state file (with data): done.
	legacy, _ := legacyDir(t)
	if got := NewManagerAt(legacy, legacy).Snapshot().Settings.Onboarding; got != "done" {
		t.Errorf("upgrade from the single-file layout: %q, want done", got)
	}
	// An earlier version's accounts layout (no onboarding field): done.
	acc := t.TempDir()
	m = NewManagerAt(acc, acc)
	_ = m.Update(func(s *State) { s.Settings.Onboarding = "" })
	raw, _ := os.ReadFile(filepath.Join(acc, "state.json"))
	if bytes.Contains(raw, []byte(`"onboarding"`)) {
		t.Fatalf("an empty onboarding was written: %s", raw)
	}
	ro := OpenManager(acc, acc, true)
	if got := ro.Snapshot().Settings.Onboarding; got != "" {
		t.Errorf("a read-only open settled it: %q", got)
	}
	if after, _ := os.ReadFile(filepath.Join(acc, "state.json")); !bytes.Equal(after, raw) {
		t.Errorf("a read-only open wrote the state")
	}
	if got := NewManagerAt(acc, acc).Snapshot().Settings.Onboarding; got != "done" {
		t.Errorf("upgrade from the accounts layout: %q, want done", got)
	}
}

// A crash while building accounts.tmp leaves the old layout: the next
// launch starts over.
func TestMigrateCrashBeforeCommit(t *testing.T) {
	dir, want := legacyDir(t)
	writeRaw(t, filepath.Join(dir, "accounts.tmp", "prof-1765", "state.json"), []byte(`{"servers":[]}`))
	writeRaw(t, filepath.Join(dir, "accounts.tmp", "half.json"), []byte(`{`))
	m := NewManagerAt(dir, dir)
	if m.MigrateErr != nil {
		t.Fatal(m.MigrateErr)
	}
	assertRecords(t, m.Snapshot(), want)
	if _, err := os.Stat(filepath.Join(dir, "accounts.tmp")); err == nil {
		t.Errorf("accounts.tmp left behind")
	}
}

// A crash after the commit (state.json not yet rewritten, old files not
// yet moved): the next launch reads the accounts and finishes.
func TestMigrateCrashAfterCommit(t *testing.T) {
	dir, want := legacyDir(t)
	full, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	m := NewManagerAt(dir, dir)
	bk := backups(t, dir)[0]
	// Undo steps 4 and 5.
	writeRaw(t, filepath.Join(dir, "state.json"), full)
	if err := os.Rename(filepath.Join(dir, bk, "tickets"), filepath.Join(dir, "tickets")); err != nil {
		t.Fatal(err)
	}
	_ = m
	m2 := NewManagerAt(dir, dir)
	if m2.MigrateErr != nil {
		t.Fatal(m2.MigrateErr)
	}
	assertRecords(t, m2.Snapshot(), want)
	if _, err := os.Stat(filepath.Join(dir, "tickets")); err == nil {
		t.Errorf("old tickets not moved")
	}
	if _, err := os.Stat(filepath.Join(dir, bk, "tickets", "t1.jpg")); err != nil {
		t.Errorf("tickets not in the backup")
	}
	// The next save leaves this PC's part only.
	_ = m2.Update(func(s *State) { s.Settings.CacheSizeMb = 4096 })
	mach, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	if strings.Contains(string(mach), "smb-pass") {
		t.Errorf("state.json still holds passwords after a save")
	}
}

func TestSwitchAccounts(t *testing.T) {
	dir, want := legacyDir(t)
	m := NewManagerAt(dir, dir)
	a := m.ActiveAccountID()

	fresh, err := m.CreateAccount(LocalProfile{Name: "Kid", Emoji: "🐣"}, false)
	if err != nil {
		t.Fatal(err)
	}
	copied, err := m.CreateAccount(LocalProfile{Name: "Partner"}, true)
	if err != nil {
		t.Fatal(err)
	}
	if m.ActiveAccountID() != a {
		t.Fatalf("creating switched")
	}
	if err := m.SwitchAccount(fresh.ID); err != nil {
		t.Fatal(err)
	}
	st := m.Snapshot()
	def := DefaultState()
	if len(st.Servers) != 0 || len(st.History) != 0 || len(st.FavoriteIDs) != 0 || len(st.Pins) != 0 || len(st.Shortcuts) != 0 {
		t.Errorf("fresh account has records: %+v", st)
	}
	if st.Settings.Theme != def.Settings.Theme || st.DefaultSubtitleStyle.FontSize != def.DefaultSubtitleStyle.FontSize || st.DefaultHdrMap.ToneMode != def.DefaultHdrMap.ToneMode {
		t.Errorf("fresh account should have the default preferences")
	}
	// This PC's part is shared.
	if st.Settings.HwdecMode != "no" || st.Settings.TmdbKey != "tmdb-key" || st.Settings.CacheSizeMb != 2048 || len(st.FontFolders) != 1 || st.DefaultHdrMap.TargetPeak != 1000 {
		t.Errorf("machine settings not shared: %+v", st.Settings)
	}
	if m.AccountDir() != filepath.Join(dir, "accounts", fresh.ID) {
		t.Errorf("account dir %s", m.AccountDir())
	}
	// Writes go to this account.
	_ = m.Update(func(s *State) {
		s.Servers = []MountServer{{ID: "srv-k", Name: "Kid NAS", Protocol: "SMB", Host: "kid"}}
		s.Settings.Theme = "light"
		s.Settings.HwdecMode = "auto"
	})

	if err := m.SwitchAccount(copied.ID); err != nil {
		t.Fatal(err)
	}
	st = m.Snapshot()
	if len(st.Servers) != 0 || st.Settings.Theme != "dark" || st.DefaultSubtitleStyle.FontSize != 52 || st.Settings.HwdecMode != "auto" {
		t.Errorf("copied account: servers %d theme %s font %d hwdec %s", len(st.Servers), st.Settings.Theme, st.DefaultSubtitleStyle.FontSize, st.Settings.HwdecMode)
	}

	if err := m.SwitchAccount(a); err != nil {
		t.Fatal(err)
	}
	back := m.Snapshot()
	want.Settings.HwdecMode = "auto" // changed on this PC meanwhile
	assertRecords(t, back, want)

	// Reopening keeps the active account and every account's data.
	m2 := NewManagerAt(dir, dir)
	if m2.ActiveAccountID() != a {
		t.Errorf("active account not kept")
	}
	if err := m2.SwitchAccount(fresh.ID); err != nil {
		t.Fatal(err)
	}
	if s := m2.Snapshot(); len(s.Servers) != 1 || s.Servers[0].ID != "srv-k" || s.Settings.Theme != "light" {
		t.Errorf("kid's data lost: %+v", s.Servers)
	}

	// Removing: never the active one; the folder goes.
	if err := m2.RemoveAccount(fresh.ID); err != ErrActiveAccount {
		t.Errorf("removed the active account: %v", err)
	}
	_ = m2.SwitchAccount(a)
	if err := m2.RemoveAccount(fresh.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "accounts", fresh.ID)); err == nil {
		t.Errorf("removed account's folder left")
	}
	if slices.ContainsFunc(m2.Snapshot().Profiles, func(p LocalProfile) bool { return p.ID == fresh.ID }) {
		t.Errorf("removed account still listed")
	}
}

// An Update can't switch or remove accounts; replacing the active one by a
// new ID renames its folder.
func TestUpdateKeepsAccounts(t *testing.T) {
	dir := t.TempDir()
	m := NewManagerAt(dir, dir)
	b, _ := m.CreateAccount(LocalProfile{Name: "B"}, false)
	_ = m.Update(func(s *State) {
		s.Servers = []MountServer{{ID: "srv-a"}}
		s.ActiveProfileID = b.ID
	})
	if m.ActiveAccountID() != "prof-local" {
		t.Errorf("an Update switched accounts")
	}
	_ = m.Update(func(s *State) { s.Profiles = s.Profiles[:1] })
	if len(m.Snapshot().Profiles) != 2 {
		t.Errorf("an Update removed an account")
	}
	_ = m.Update(func(s *State) {
		s.Profiles[0].Name = "Renamed"
		s.Profiles = append(s.Profiles, LocalProfile{ID: "bad/id", Name: "X"})
	})
	if p := m.Snapshot().Profiles; len(p) != 2 || p[0].Name != "Renamed" {
		t.Errorf("profile edit: %+v", p)
	}
	_ = m.Update(func(s *State) {
		s.Profiles = []LocalProfile{{ID: "prof-Alice", Name: "Alice"}, s.Profiles[1]}
		s.ActiveProfileID = "prof-Alice"
	})
	if m.ActiveAccountID() != "prof-Alice" {
		t.Fatalf("rename: active %s", m.ActiveAccountID())
	}
	if _, err := os.Stat(filepath.Join(dir, "accounts", "prof-Alice", "state.json")); err != nil {
		t.Errorf("renamed folder missing")
	}
	if _, err := os.Stat(filepath.Join(dir, "accounts", "prof-local")); err == nil {
		t.Errorf("old folder left")
	}
	if s := m.Snapshot(); len(s.Servers) != 1 {
		t.Errorf("rename lost the data")
	}
}

// An extra player reads the active account and follows a switch on Reload.
func TestReadOnlyFollowsSwitch(t *testing.T) {
	dir, _ := legacyDir(t)
	m := NewManagerAt(dir, dir)
	ro := OpenManager(dir, dir, true)
	if len(ro.Snapshot().Servers) != 2 {
		t.Fatalf("read-only sees %d servers", len(ro.Snapshot().Servers))
	}
	b, _ := m.CreateAccount(LocalProfile{Name: "B"}, false)
	_ = m.SwitchAccount(b.ID)
	ro.Reload()
	if len(ro.Snapshot().Servers) != 0 || ro.ActiveAccountID() != b.ID {
		t.Errorf("read-only didn't follow the switch")
	}
	_ = ro.Update(func(s *State) { s.Servers = []MountServer{{ID: "x"}} })
	if err := ro.SwitchAccount("prof-local"); err == nil {
		t.Errorf("read-only switched")
	}
	m.Reload()
	if len(m.Snapshot().Servers) != 0 {
		t.Errorf("read-only wrote")
	}
}

// A read-only process (an extra player) never moves the data itself.
func TestReadOnlyDoesNotMigrate(t *testing.T) {
	dir, want := legacyDir(t)
	ro := OpenManager(dir, dir, true)
	if !ro.Legacy() {
		t.Errorf("read-only should read the single state")
	}
	assertRecords(t, ro.Snapshot(), want)
	if _, err := os.Stat(filepath.Join(dir, "accounts")); err == nil {
		t.Errorf("read-only migrated")
	}
}

// Accounts made before usernames get theirs from the name (as their sync
// file is named): read-only players derive it without writing, the main
// process writes it once (atomically, nothing else changes), later loads
// change nothing, and a crash leftover of that write is ignored.
func TestUsernameMigration(t *testing.T) {
	dir, want := legacyDir(t)
	m := NewManagerAt(dir, dir) // the morning's move into accounts
	if m.MigrateErr != nil {
		t.Fatal(m.MigrateErr)
	}
	// Today's files, as written before usernames existed.
	listPath := filepath.Join(dir, "accounts", "accounts.json")
	var af accountsFile
	raw, _ := os.ReadFile(listPath)
	_ = json.Unmarshal(raw, &af)
	names := map[string]string{"prof-local": "深夜的 海獭", "prof-1765": "Alice Liddell"}
	for i := range af.Profiles {
		af.Profiles[i].Username = ""
		if n, ok := names[af.Profiles[i].ID]; ok {
			af.Profiles[i].Name = n
		} else {
			af.Profiles[i].Name = "🦦"
		}
	}
	writeJSONFile(t, listPath, af)
	oldList, _ := os.ReadFile(listPath)
	accState := filepath.Join(dir, "accounts", af.Active, "state.json")
	oldAcc, _ := os.ReadFile(accState)
	oldMach, _ := os.ReadFile(filepath.Join(dir, "state.json"))
	writeRaw(t, listPath+".tmp", []byte(`{"version":1,"act`)) // a crash mid-write

	wantUser := map[string]string{"prof-local": "深夜的_海獭", "prof-1765": "Alice_Liddell"}
	check := func(step string, ps []LocalProfile) {
		t.Helper()
		if len(ps) != len(af.Profiles) {
			t.Fatalf("%s: %d accounts", step, len(ps))
		}
		for _, p := range ps {
			u, ok := wantUser[p.ID]
			if !ok {
				u = "account"
			}
			if p.Username != u || p.Name != names[p.ID] && ok {
				t.Errorf("%s: %s username %q name %q", step, p.ID, p.Username, p.Name)
			}
		}
	}

	ro := OpenManager(dir, dir, true)
	check("read-only", ro.Snapshot().Profiles)
	if now, _ := os.ReadFile(listPath); !bytes.Equal(now, oldList) {
		t.Errorf("read-only wrote the list")
	}

	m = NewManagerAt(dir, dir)
	check("main", m.Snapshot().Profiles)
	assertRecords(t, m.Snapshot(), want)
	list1, _ := os.ReadFile(listPath)
	if !strings.Contains(string(list1), `"username": "Alice_Liddell"`) {
		t.Errorf("usernames not written: %s", list1)
	}
	if now, _ := os.ReadFile(accState); !bytes.Equal(now, oldAcc) {
		t.Errorf("the account's data changed")
	}
	if now, _ := os.ReadFile(filepath.Join(dir, "state.json")); !bytes.Equal(now, oldMach) {
		t.Errorf("this PC's data changed")
	}

	// Again: nothing to do. Renaming keeps the username.
	m = NewManagerAt(dir, dir)
	if list2, _ := os.ReadFile(listPath); !bytes.Equal(list1, list2) {
		t.Errorf("second load rewrote the list")
	}
	_ = m.Update(func(s *State) {
		for i := range s.Profiles {
			s.Profiles[i].Name = "Renamed"
		}
	})
	m = NewManagerAt(dir, dir)
	for _, p := range m.Snapshot().Profiles {
		if p.Name != "Renamed" || p.Username == "" || p.Username == "Renamed" {
			t.Errorf("rename touched the username: %+v", p)
		}
	}
	if got := CleanUsername("  a b//c__-d  "); got != "a_b_c__-d" {
		t.Errorf("CleanUsername: %q", got)
	}
}
