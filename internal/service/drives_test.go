package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/drives"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// A drive goes to another computer of the account by its address, asks for a
// sign-in there, and keeps its records; nothing of the sign-in goes along.
func TestDriveSyncs(t *testing.T) {
	host := drives.NewHost("quark")
	srv := vfs.NormalizeServer(store.MountServer{ID: "a", Name: "夸克网盘", Protocol: "WebDAV", Scheme: "http", Host: host, Path: drives.DavPath(host), LibraryPaths: []string{"/电影"}})
	if !vfs.IsDrive(srv) || vfs.IsDrive(store.MountServer{Protocol: "WebDAV", Host: "nas.local"}) {
		t.Fatal("IsDrive")
	}
	one := newTestAPI(t)
	file := "http://" + host + drives.DavPath(host) + "/film.mkv"
	_ = one.store.Update(func(st *store.State) {
		st.Servers = []store.MountServer{srv}
		st.History = []store.HistoryEntry{{MediaID: "m", Title: "Film", Path: file, ServerID: "a", PlayedAt: 5, PositionSec: 60}}
	})
	c1 := newSyncCtx(one)
	servers, _ := collectServers(c1)
	history, _ := collectHistory(c1)
	if len(servers) != 1 || len(history) != 1 {
		t.Fatalf("%d servers, %d records", len(servers), len(history))
	}

	two := newTestAPI(t)
	c2 := newSyncCtx(two)
	set := func(items map[string]localItem) syncChanges {
		ch := syncChanges{Set: map[string]json.RawMessage{}}
		for k, v := range items {
			ch.Set[k] = v.V
		}
		return ch
	}
	applyServers(c2, set(servers))
	applyHistory(c2, set(history))
	st := two.store.Snapshot()
	if len(st.Servers) != 1 || len(st.History) != 1 {
		t.Fatalf("%+v %+v", st.Servers, st.History)
	}
	got := st.Servers[0]
	if got.Host != host || !got.NeedsLogin || got.LastError != needsLoginText(got) || !strings.Contains(got.LastError, "网盘") || len(got.LibraryPaths) != 1 {
		t.Fatalf("%+v", got)
	}
	if st.History[0].ServerID != got.ID || st.History[0].Path != file {
		t.Fatalf("%+v", st.History[0])
	}
	// Signed in there: the same server, no longer asking.
	got.NeedsLogin = false
	if saved, err := two.UpsertServer(got); err != nil || saved.NeedsLogin || serverIdentity(saved) != serverIdentity(srv) {
		t.Fatalf("%+v %v", saved, err)
	}
}

// Without the extension a sign-in says what is missing.
func TestDriveNeedsExtension(t *testing.T) {
	a := newTestAPI(t)
	if _, err := a.DriveSignInStart("quark", ""); err == nil || !strings.Contains(err.Error(), "网盘") {
		t.Fatal(err)
	}
	if _, err := a.DriveSignInStart("other", ""); err == nil {
		t.Fatal("an unknown drive")
	}
	if a.driveName("quark") != "夸克网盘" {
		t.Fatal(a.driveName("quark"))
	}
	_ = a.store.Update(func(st *store.State) { st.Servers = []store.MountServer{{ID: "x", Name: "夸克网盘"}} })
	if a.driveName("quark") != "夸克网盘 2" {
		t.Fatal(a.driveName("quark"))
	}
}
