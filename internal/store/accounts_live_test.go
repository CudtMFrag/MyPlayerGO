//go:build live

package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// TestLiveMigrateCopy moves a COPY of a real data folder into accounts and
// checks that nothing changed: counts and hashes only, never a value (the
// state holds server passwords).
//
//	MPG_MIGRATE_DIR=<copy of data> go test -tags live -run TestLiveMigrateCopy ./internal/store
func TestLiveMigrateCopy(t *testing.T) {
	dir := os.Getenv("MPG_MIGRATE_DIR")
	if dir == "" {
		t.Skip("MPG_MIGRATE_DIR not set")
	}
	if _, err := os.Stat(filepath.Join(dir, "accounts", "accounts.json")); err == nil {
		t.Fatal("this folder already has accounts: use a fresh copy")
	}
	before := &Manager{DataDir: dir, StatePath: filepath.Join(dir, "state.json"), state: DefaultState(), ReadOnly: true}
	before.loadLegacy()
	want := before.state
	countFiles := func(d string) int {
		n := 0
		_ = filepath.Walk(d, func(_ string, fi os.FileInfo, err error) error {
			if err == nil && !fi.IsDir() {
				n++
			}
			return nil
		})
		return n
	}
	tickets, iptvFiles := countFiles(filepath.Join(dir, "tickets")), countFiles(filepath.Join(dir, "iptv"))
	var iptvBefore struct {
		Sources   []json.RawMessage `json:"sources"`
		Favorites []string          `json:"favorites"`
	}
	if raw, err := os.ReadFile(filepath.Join(dir, "iptv", "iptv.json")); err == nil {
		_ = json.Unmarshal(raw, &iptvBefore)
	}

	m := NewManagerAt(dir, dir)
	if m.MigrateErr != nil || m.Legacy() {
		t.Fatalf("migration failed: %v", m.MigrateErr)
	}
	got := m.Snapshot()
	hash := func(v any) string {
		b, _ := json.Marshal(v)
		s := sha256.Sum256(b)
		return hex.EncodeToString(s[:8])
	}
	check := func(name string, a, b any) {
		ok := reflect.DeepEqual(a, b)
		t.Logf("%-22s %-5v %s", name, ok, hash(a))
		if !ok {
			t.Errorf("%s changed", name)
		}
	}
	t.Logf("servers %d, history %d, favourites %d, pins %d, shortcuts %d, font folders %d, accounts %d", len(got.Servers), len(got.History), len(got.FavoriteIDs), len(got.Pins), len(got.Shortcuts), len(got.FontFolders), len(got.Profiles))
	check("servers", got.Servers, want.Servers)
	check("history", got.History, want.History)
	check("favourites", got.FavoriteIDs, want.FavoriteIDs)
	check("pins", got.Pins, want.Pins)
	check("shortcuts", got.Shortcuts, want.Shortcuts)
	check("font folders", got.FontFolders, want.FontFolders)
	check("extensions", got.Extensions, want.Extensions)
	check("settings", got.Settings, want.Settings)
	check("subtitle style", got.DefaultSubtitleStyle, want.DefaultSubtitleStyle)
	check("hdr", got.DefaultHdrMap, want.DefaultHdrMap)
	check("profiles (count)", len(got.Profiles), len(want.Profiles))
	acct := m.AccountDir()
	if n := countFiles(filepath.Join(acct, "tickets")); n != tickets {
		t.Errorf("tickets: %d files, want %d", n, tickets)
	}
	if n := countFiles(filepath.Join(acct, "iptv")); n != iptvFiles {
		t.Errorf("iptv: %d files, want %d", n, iptvFiles)
	}
	var iptvAfter struct {
		Sources   []json.RawMessage `json:"sources"`
		Favorites []string          `json:"favorites"`
	}
	if raw, err := os.ReadFile(filepath.Join(acct, "iptv", "iptv.json")); err == nil {
		_ = json.Unmarshal(raw, &iptvAfter)
	}
	t.Logf("tickets %d files, iptv %d files, %d sources, %d favourite channels", tickets, iptvFiles, len(iptvAfter.Sources), len(iptvAfter.Favorites))
	if len(iptvAfter.Sources) != len(iptvBefore.Sources) || len(iptvAfter.Favorites) != len(iptvBefore.Favorites) {
		t.Errorf("iptv sources/favourites changed")
	}
	// Reopening changes nothing.
	again := NewManagerAt(dir, dir).Snapshot()
	check("reopened", hash(again), hash(got))
}

// TestLiveUsernameCopy opens a COPY of a real data folder that already has
// accounts (made before usernames) and checks that only the usernames were
// added: every account file byte for byte, the records by hash, the list
// otherwise equal, and a second open writes nothing.
//
//	MPG_USERNAME_DIR=<copy of data> go test -tags live -run TestLiveUsernameCopy ./internal/store
func TestLiveUsernameCopy(t *testing.T) {
	dir := os.Getenv("MPG_USERNAME_DIR")
	if dir == "" {
		t.Skip("MPG_USERNAME_DIR not set")
	}
	listPath := filepath.Join(dir, "accounts", "accounts.json")
	var before accountsFile
	raw, err := os.ReadFile(listPath)
	if err != nil || json.Unmarshal(raw, &before) != nil {
		t.Fatalf("no accounts list in the copy: %v", err)
	}
	files := map[string][]byte{}
	_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err == nil && !fi.IsDir() && p != listPath {
			files[p], _ = os.ReadFile(p)
		}
		return nil
	})
	ro := OpenManager(dir, dir, true)
	want := ro.Snapshot()

	m := NewManagerAt(dir, dir)
	if m.MigrateErr != nil || m.Legacy() {
		t.Fatalf("open failed: %v", m.MigrateErr)
	}
	got := m.Snapshot()
	hash := func(v any) string {
		b, _ := json.Marshal(v)
		s := sha256.Sum256(b)
		return hex.EncodeToString(s[:8])
	}
	t.Logf("servers %d, history %d, favourites %d, pins %d, accounts %d", len(got.Servers), len(got.History), len(got.FavoriteIDs), len(got.Pins), len(got.Profiles))
	for name, ab := range map[string][2]any{"servers": {got.Servers, want.Servers}, "history": {got.History, want.History}, "favourites": {got.FavoriteIDs, want.FavoriteIDs}, "pins": {got.Pins, want.Pins}, "shortcuts": {got.Shortcuts, want.Shortcuts}, "settings": {got.Settings, want.Settings}, "subtitle": {got.DefaultSubtitleStyle, want.DefaultSubtitleStyle}, "hdr": {got.DefaultHdrMap, want.DefaultHdrMap}} {
		ok := reflect.DeepEqual(ab[0], ab[1])
		t.Logf("%-12s %-5v %s", name, ok, hash(ab[0]))
		if !ok {
			t.Errorf("%s changed", name)
		}
	}
	changed := 0
	_ = filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() || p == listPath {
			return nil
		}
		if old, ok := files[p]; ok {
			if now, _ := os.ReadFile(p); string(now) != string(old) {
				changed++
				t.Errorf("file changed: %s", filepath.Base(p))
			}
		}
		return nil
	})
	t.Logf("other files %d, changed %d", len(files), changed)
	var after accountsFile
	raw, _ = os.ReadFile(listPath)
	_ = json.Unmarshal(raw, &after)
	if len(after.Profiles) != len(before.Profiles) || after.Active != before.Active {
		t.Fatalf("accounts list changed: %d → %d", len(before.Profiles), len(after.Profiles))
	}
	for i, p := range after.Profiles {
		b := before.Profiles[i]
		if p.Username == "" || (b.Username != "" && b.Username != p.Username) {
			t.Errorf("account %d: username missing or changed", i)
		}
		b.Username = p.Username
		if !reflect.DeepEqual(b, p) {
			t.Errorf("account %d changed beyond the username", i)
		}
		t.Logf("account %d: username set %v, cloud %v, same as file name %v", i, p.Username != "", p.SyncEnabled, p.Username == UsernameFromName(p.Name))
	}
	list1, _ := os.ReadFile(listPath)
	NewManagerAt(dir, dir)
	if list2, _ := os.ReadFile(listPath); string(list1) != string(list2) {
		t.Errorf("second open rewrote the list")
	}
}
