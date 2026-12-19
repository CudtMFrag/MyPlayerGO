package service

import (
	"strings"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// History and favourites of the Windows NFS client's UNC paths move to the
// built-in client's addresses; other entries stay as they were.
func TestMigrateNFSPaths(t *testing.T) {
	a := newTestAPI(t)
	old := `\\nas\volume1\media\Movies\Dune.mkv`
	oldID := vfs.MediaIDForPath(old)
	_ = a.store.Update(func(st *store.State) {
		st.Servers = []store.MountServer{vfs.NormalizeServer(store.MountServer{ID: "n1", Name: "NAS", Protocol: "NFS", Host: "nas", Path: "/volume1/media"})}
		st.History = []store.HistoryEntry{
			{MediaID: oldID, Title: "Dune", Path: old, ServerID: "n1", PlayedAt: 2},
			{MediaID: "keep", Title: "Other", Path: `D:\Films\x.mkv`, ServerID: "local", PlayedAt: 1},
		}
		st.FavoriteIDs = []string{oldID, "keep"}
	})
	a.migrateNFSPaths()
	st := a.store.Snapshot()
	h := st.History[0]
	if !strings.HasPrefix(h.Path, "nfs://nas/") || !strings.HasSuffix(h.Path, "/Movies/Dune.mkv") || h.MediaID != vfs.MediaIDForPath(h.Path) {
		t.Fatalf("migrated entry: %+v", h)
	}
	if st.History[1].Path != `D:\Films\x.mkv` || st.FavoriteIDs[0] != h.MediaID || st.FavoriteIDs[1] != "keep" {
		t.Fatalf("history %+v favourites %v", st.History, st.FavoriteIDs)
	}
	// Run again: nothing more changes.
	a.migrateNFSPaths()
	if a.store.Snapshot().History[0].Path != h.Path {
		t.Fatal("second run changed the path")
	}
}
