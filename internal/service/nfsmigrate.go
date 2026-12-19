package service

import (
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// Earlier versions read NFS through Windows' own NFS client, so the
// history named NFS files by UNC path (\\host\export\…) and the favourites
// by IDs made from it. The built-in client names them nfs://host/…: the
// old entries are moved over once, so they still meet their files.
func (a *AppAPI) migrateNFSPaths() {
	if a.store.ReadOnly {
		return
	}
	st := a.store.Snapshot()
	nfs := map[string]store.MountServer{}
	for _, s := range st.Servers {
		if s.Protocol == "NFS" {
			nfs[s.ID] = s
		}
	}
	if len(nfs) == 0 {
		return
	}
	ids := map[string]string{} // old media ID -> new
	changed := false
	hist := make([]store.HistoryEntry, len(st.History))
	copy(hist, st.History)
	for i, h := range hist {
		srv, ok := nfs[h.ServerID]
		if !ok {
			continue
		}
		addr, ok := vfs.NFSFromUNC(srv, h.Path)
		if !ok {
			continue
		}
		oldID, newID := vfs.MediaIDForPath(h.Path), vfs.MediaIDForPath(addr)
		ids[oldID] = newID
		if h.MediaID == oldID || h.MediaID == "" {
			hist[i].MediaID = newID
		}
		hist[i].Path = addr
		changed = true
	}
	if !changed {
		return
	}
	_ = a.store.Update(func(s *store.State) {
		s.History = hist
		for i, id := range s.FavoriteIDs {
			if n, ok := ids[id]; ok {
				s.FavoriteIDs[i] = n
			}
		}
	})
}
