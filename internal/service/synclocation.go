package service

import (
	"errors"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// Where an account's sync file lives: a folder on one of the account's own
// servers (any that can hold files: WebDAV, SMB, SFTP, NFS, FTP), or — the
// first way, still read — a WebDAV folder given by its address.

// hasSyncLocation: p names a folder to sync with.
func hasSyncLocation(p store.LocalProfile) bool { return p.SyncServerID != "" || p.SyncHost != "" }

func serverIn(st store.State, id string) (store.MountServer, bool) {
	for _, s := range st.Servers {
		if s.ID == id {
			return s, true
		}
	}
	return store.MountServer{}, false
}

// syncStore is p's folder as a file store, its server taken from st (the
// state of p's account).
func syncStore(st store.State, p store.LocalProfile) (vfs.FileStore, error) {
	if p.SyncServerID != "" {
		srv, ok := serverIn(st, p.SyncServerID)
		if !ok {
			return vfs.FileStore{}, errors.New(i18n.T("svc.err.syncServerGone"))
		}
		if !vfs.CanStoreFiles(srv.Protocol) {
			return vfs.FileStore{}, errors.New(i18n.T("svc.err.syncServerKind"))
		}
		return vfs.FileStore{Server: srv, Dir: p.SyncFolder}, nil
	}
	if p.SyncHost == "" {
		return vfs.FileStore{}, errors.New(i18n.T("svc.err.syncHostRequired"))
	}
	return vfs.FileStore{Server: syncServer(p)}, nil
}

// syncStoreOf is the folder of p, an account of this PC: its servers are
// the active account's, or read from its own saved state.
func (a *AppAPI) syncStoreOf(p store.LocalProfile) (vfs.FileStore, error) {
	st := a.store.Snapshot()
	if p.ID != "" && p.ID != st.ActiveProfileID && p.SyncServerID != "" {
		if other, err := a.store.AccountFileOf(p.ID); err == nil {
			st = other
		}
	}
	return syncStore(st, p)
}

// cleanFolder is a folder as browsing names it, without stray spaces or a
// trailing slash ("" or "/" = the server's root).
func cleanFolder(f string) string {
	f = strings.TrimSpace(f)
	if len(f) > 1 {
		f = strings.TrimRight(f, "/")
	}
	return f
}

// setSyncLocation makes loc's folder p's (one way or the other: the other
// way's fields are cleared, so a gone server never falls back to an old
// address).
func setSyncLocation(p *store.LocalProfile, loc store.LocalProfile, st store.State) {
	p.SyncScheme, p.SyncHost, p.SyncPort, p.SyncPath = loc.SyncScheme, loc.SyncHost, loc.SyncPort, loc.SyncPath
	p.SyncUser, p.SyncPassword, p.SyncSkipTLS = loc.SyncUser, loc.SyncPassword, loc.SyncSkipTLS
	p.SyncServerID, p.SyncFolder = loc.SyncServerID, loc.SyncFolder
	p.SyncTarget = syncTargetOf(loc, st)
}

// ServerMakeFolder makes a folder on one of the active account's servers
// (新建文件夹 in the sync folder picker). path is as browsing names folders.
func (a *AppAPI) ServerMakeFolder(serverID, path string) error {
	srv, ok := serverIn(a.store.Snapshot(), serverID)
	if !ok {
		return errors.New(i18n.T("svc.err.serverNotFound"))
	}
	if !vfs.CanStoreFiles(srv.Protocol) {
		return errors.New(i18n.T("svc.err.syncServerKind"))
	}
	return vfs.MakeFolder(srv, cleanFolder(path))
}

// syncServerInUse: the active account syncs through server id.
func (a *AppAPI) syncServerInUse(id string) bool {
	p, ok := a.activeProfile()
	return ok && p.SyncServerID != "" && p.SyncServerID == id
}

// syncServerGone turns the active account back into a local one when the
// server holding its sync folder was removed here (its data stays, the
// cloud file stays as it was). A removal synced from another PC is
// different: that PC's choice, this one just reports the folder is gone.
func (a *AppAPI) syncServerGone() {
	st := a.store.Snapshot()
	p, ok := a.activeProfile()
	if !ok || p.SyncServerID == "" {
		return
	}
	if _, ok := serverIn(st, p.SyncServerID); ok {
		return
	}
	_, _ = a.AccountCloudDisable(p.ID)
	_ = a.store.Update(func(st *store.State) {
		for i := range st.Profiles {
			if st.Profiles[i].ID == p.ID {
				st.Profiles[i].SyncServerID, st.Profiles[i].SyncFolder, st.Profiles[i].SyncTarget = "", "", ""
			}
		}
	})
	AccountSyncedEvent.Broadcast(AccountSyncState{Profiles: a.store.Snapshot().Profiles})
}
