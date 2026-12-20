package service

import (
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/rfstest"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// davServer is the test WebDAV folder as a server of the account.
func davServer(id string, port int) store.MountServer {
	return vfs.NormalizeServer(store.MountServer{ID: id, Name: "DAV", Protocol: "WebDAV", Scheme: "http", Host: "127.0.0.1", Port: port, Path: "dav/shared", Username: testDavUser, Password: testDavPass})
}

// A cloud account in a folder of one of its own servers: 开启云同步 there,
// a second PC that adds the same server signs in through it (the server it
// added doesn't count as data of its own, and the account's copy of the
// server merges with it), and removing that server ends the cloud sync.
func TestSyncOnServerFolder(t *testing.T) {
	dav, port := testDav(t)
	pcA := newNamedLocalPC(t, "alice")
	_ = pcA.a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{davServer("srv-a-dav", port)}
		s.History = []store.HistoryEntry{{MediaID: "a", Title: "A", Path: "smb://nas/movies/A.mkv", ServerID: "srv-a-dav", PlayedAt: 1000}}
	})
	loc := func(id string) store.LocalProfile { return store.LocalProfile{SyncServerID: id, SyncFolder: "/"} }
	pcA.run(func(a *AppAPI) {
		if r := a.AccountTestSync(loc("srv-a-dav")); !r.OK {
			t.Fatalf("test: %+v", r)
		}
		if r := a.AccountTestSync(loc("srv-nope")); r.OK {
			t.Fatalf("a server not in the account passed the test")
		}
		if _, err := a.AccountCloudEnable(loc("srv-a-dav"), cloudNew, ""); err != nil {
			t.Fatal(err)
		}
		p, _ := a.activeProfile()
		if !p.SyncEnabled || p.SyncError != "" || p.SyncServerID != "srv-a-dav" || p.SyncHost != "" || p.SyncTarget != "DAV › /" {
			t.Fatalf("profile after 开启云同步: %+v", p)
		}
	})
	if files := accountFiles(t, dav); len(files) != 1 {
		t.Fatalf("cloud files: %v", files)
	}

	pcB := newFreshPC(t)
	var bDav store.MountServer
	pcB.run(func(a *AppAPI) {
		var err error
		if bDav, err = a.UpsertServer(davServer("", port)); err != nil {
			t.Fatal(err)
		}
		// A page that saved the settings once writes empty lists where
		// the defaults have none: still an empty account.
		_ = a.store.Update(func(st *store.State) { st.Settings.SearchExclude = []string{} })
		list, err := a.AccountListRemote(loc(bDav.ID))
		if err != nil || len(list) != 1 || list[0].Username != "alice" {
			t.Fatalf("remote accounts: %+v %v", list, err)
		}
		res, err := a.AccountSignIn(loc(bDav.ID), list[0].ID, "", "")
		if err != nil || res.Ask {
			t.Fatalf("sign-in: ask %v, %v", res.Ask, err)
		}
		st := a.store.Snapshot()
		p, _ := a.activeProfile()
		if !p.SyncEnabled || p.SyncError != "" || p.SyncServerID != bDav.ID {
			t.Fatalf("signed-in profile: %+v", p)
		}
		if len(st.Servers) != 1 || st.Servers[0].ID != bDav.ID || st.Servers[0].Password != testDavPass {
			t.Fatalf("servers after sign-in (the added one and the account's copy are one): %+v", st.Servers)
		}
		if h := historyPaths(st); !h["smb://nas/movies/A.mkv"] {
			t.Fatalf("history: %v", h)
		}

		// Removing the server the account syncs through: a local account again.
		if err := a.DeleteServer(bDav.ID); err != nil {
			t.Fatal(err)
		}
		p, _ = a.activeProfile()
		if p.SyncEnabled || p.SyncServerID != "" || p.SyncTarget != "" {
			t.Fatalf("after removing the sync server: %+v", p)
		}
		if _, err := a.AccountSyncNow(); err == nil {
			t.Fatal("synced without a location")
		}
	})
	if files := accountFiles(t, dav); len(files) != 1 {
		t.Fatalf("the cloud file must stay when a PC stops syncing: %v", files)
	}
}

// 从云端添加 through a folder of a server: the new account gets that server
// too, so it reaches its folder on its own.
func TestAddFromCloudCarriesServer(t *testing.T) {
	_, port := testDav(t)
	pcA := newNamedLocalPC(t, "alice")
	_ = pcA.a.store.Update(func(s *store.State) { s.Servers = []store.MountServer{davServer("srv-a-dav", port)} })
	pcA.run(func(a *AppAPI) {
		if _, err := a.AccountCloudEnable(store.LocalProfile{SyncServerID: "srv-a-dav", SyncFolder: "/"}, cloudNew, ""); err != nil {
			t.Fatal(err)
		}
	})
	pcB := newNamedLocalPC(t, "bob")
	_ = pcB.a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{davServer("srv-b-dav", port)}
		s.History = []store.HistoryEntry{{MediaID: "b", Title: "B", Path: "smb://nas/movies/B.mkv", ServerID: "srv-b-dav", PlayedAt: 1000}}
	})
	pcB.run(func(a *AppAPI) {
		loc := store.LocalProfile{SyncServerID: "srv-b-dav", SyncFolder: "/"}
		list, err := a.AccountListRemote(loc)
		if err != nil || len(list) != 1 {
			t.Fatalf("remote: %+v %v", list, err)
		}
		if _, err := a.AccountAddFromCloud(loc, list[0].ID, ""); err != nil {
			t.Fatal(err)
		}
		p, _ := a.activeProfile()
		st := a.store.Snapshot()
		if p.Username != "alice" || !p.SyncEnabled || p.SyncError != "" || p.SyncServerID != "srv-b-dav" {
			t.Fatalf("added account: %+v", p)
		}
		if _, ok := serverIn(st, "srv-b-dav"); !ok || len(st.Servers) != 1 {
			t.Fatalf("servers of the added account: %+v", st.Servers)
		}
		if len(st.Profiles) != 2 {
			t.Fatalf("profiles: %d", len(st.Profiles))
		}
	})
}

// The same over SFTP, in a folder made from the picker (新建文件夹), which
// browsing then names: two PCs, one account.
func TestSyncOnSFTPFolder(t *testing.T) {
	s := rfstest.StartSFTP(t, "alice", "pw", nil, rfstest.Files{"/media/readme.txt": []byte("x")})
	sftpSrv := func(id string) store.MountServer {
		return vfs.NormalizeServer(store.MountServer{ID: id, Name: "Box", Protocol: "SFTP", Host: s.Host, Port: s.Port, Path: "/media", Username: "alice", Password: "pw", HostKey: s.Fingerprint})
	}
	pcA := newNamedLocalPC(t, "alice")
	_ = pcA.a.store.Update(func(st *store.State) {
		st.Servers = []store.MountServer{sftpSrv("srv-a-box")}
		st.History = []store.HistoryEntry{{MediaID: "a", Title: "A", Path: "sftp-film", ServerID: "srv-a-box", PlayedAt: 1000}}
	})
	var folder string
	pcA.run(func(a *AppAPI) {
		if err := a.ServerMakeFolder("srv-a-box", "/MyPlayerGO"); err != nil {
			t.Fatal(err)
		}
		l, err := vfs.ListDir(sftpSrv("srv-a-box"), "", "/")
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range l.Entries {
			if e.Name == "MyPlayerGO" {
				folder = e.Path
			}
		}
		if folder == "" {
			t.Fatalf("made folder not listed: %+v", l.Entries)
		}
		if _, err := a.AccountCloudEnable(store.LocalProfile{SyncServerID: "srv-a-box", SyncFolder: folder}, cloudNew, ""); err != nil {
			t.Fatal(err)
		}
		if p, _ := a.activeProfile(); p.SyncError != "" || p.SyncTarget != "Box › /MyPlayerGO" {
			t.Fatalf("profile: %+v", p)
		}
	})
	pcB := newFreshPC(t)
	pcB.run(func(a *AppAPI) {
		srv, err := a.UpsertServer(sftpSrv(""))
		if err != nil {
			t.Fatal(err)
		}
		loc := store.LocalProfile{SyncServerID: srv.ID, SyncFolder: folder}
		list, err := a.AccountListRemote(loc)
		if err != nil || len(list) != 1 {
			t.Fatalf("remote: %+v %v", list, err)
		}
		if res, err := a.AccountSignIn(loc, list[0].ID, "", ""); err != nil || res.Ask {
			t.Fatalf("sign-in: %v %v", res.Ask, err)
		}
		st := a.store.Snapshot()
		if h := historyPaths(st); !h["sftp-film"] || len(st.Servers) != 1 {
			t.Fatalf("after sign-in: history %v servers %+v", h, st.Servers)
		}
		// A change here reaches the other PC through the folder.
		_ = a.store.Update(func(st *store.State) {
			st.History = append(st.History, store.HistoryEntry{MediaID: "b", Title: "B", Path: "from-b", ServerID: srv.ID, PlayedAt: 2000})
		})
		if _, err := a.AccountSyncNow(); err != nil {
			t.Fatal(err)
		}
	})
	pcA.sync(t)
	if h := historyPaths(pcA.a.store.Snapshot()); !h["from-b"] {
		t.Fatalf("PC A did not get B's entry: %v", h)
	}
}
