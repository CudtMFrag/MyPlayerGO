package service

import (
	"encoding/base64"
	"errors"
	"os"
	"strconv"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// An account and the cloud, always on purpose:
//
//   - 开启云同步 / 更改位置 (AccountCloudEnable): the active account goes to a
//     WebDAV folder. When the folder has no account of its username, it is
//     uploaded as a new one; when it has, the page asks first and calls again
//     with "merge" (the two records are merged item by item, as two PCs of
//     one account are) or "new" with another username (另存为新账户).
//   - 停止云同步 (AccountCloudDisable): back to a local account; its data
//     stays here and the cloud file stays as it is.
//   - 从云端添加 (AccountAddFromCloud): an account of the folder is
//     downloaded as a new account on this PC, never merged into another.

const (
	cloudNew   = "new"
	cloudMerge = "merge"
)

// cloudLocation keeps only the WebDAV folder of what a page sent.
func cloudLocation(p store.LocalProfile) store.LocalProfile {
	scheme := p.SyncScheme
	if scheme != "http" {
		scheme = "https"
	}
	return store.LocalProfile{
		SyncScheme: scheme, SyncHost: strings.TrimSpace(p.SyncHost), SyncPort: p.SyncPort, SyncPath: strings.Trim(strings.TrimSpace(p.SyncPath), "/"),
		SyncUser: p.SyncUser, SyncPassword: p.SyncPassword, SyncSkipTLS: p.SyncSkipTLS && scheme == "https",
	}
}

// syncTargetOf is the folder in one line (as the page shows it).
func syncTargetOf(p store.LocalProfile) string {
	if p.SyncHost == "" {
		return ""
	}
	t := p.SyncScheme + "://" + p.SyncHost
	if p.SyncPort > 0 {
		t += ":" + strconv.Itoa(p.SyncPort)
	}
	if p.SyncPath != "" {
		t += "/" + p.SyncPath
	}
	return t
}

// sameFolder: two accounts sync through the same WebDAV folder.
func sameFolder(a, b store.LocalProfile) bool {
	return strings.EqualFold(a.SyncHost, b.SyncHost) && a.SyncPort == b.SyncPort && strings.Trim(a.SyncPath, "/") == strings.Trim(b.SyncPath, "/")
}

// AccountCloudEnable makes the active account a cloud account in loc's
// folder, or moves it to another folder. mode "new" uploads it as a new
// account (with username, when given, as its 用户名: 另存为新账户), which
// fails when the folder already has an account of that username; "merge"
// joins the folder's account of its username. A sync follows (how it went
// is on the account).
func (a *AppAPI) AccountCloudEnable(loc store.LocalProfile, mode, username string) (BackendStatePayload, error) {
	if err := a.accountsWritable(); err != nil {
		return a.GetState(), err
	}
	prof, ok := a.activeProfile()
	if !ok {
		return a.GetState(), errors.New(i18n.T("svc.err.accountNotFound"))
	}
	loc = cloudLocation(loc)
	if loc.SyncHost == "" {
		return a.GetState(), errors.New(i18n.T("svc.err.syncHostRequired"))
	}
	want := prof.Username
	if mode == cloudNew && strings.TrimSpace(username) != "" {
		if want = store.CleanUsername(username); want == "" {
			return a.GetState(), errors.New(i18n.T("svc.err.usernameRequired"))
		}
	}
	list, err := remoteAccounts(syncServer(loc), false)
	if err != nil {
		return a.GetState(), errors.New(i18n.T("svc.err.syncFailed", errText(err)))
	}
	var match *remoteEntry
	ids := map[string]bool{}
	for i := range list {
		ids[list[i].ID] = true
		if match == nil && sameUsername(list[i].Username, want) {
			match = &list[i]
		}
	}
	syncID := ""
	switch mode {
	case cloudMerge:
		if match == nil {
			return a.GetState(), errors.New(i18n.T("svc.err.cloudAccountGone"))
		}
		syncID, want = match.ID, store.UsernameFromName(match.Username)
	case cloudNew:
		if match != nil {
			return a.GetState(), errors.New(i18n.T("svc.err.usernameTaken", match.Username))
		}
		for syncID = newSyncID(); ids[syncID]; syncID = newSyncID() {
		}
	default:
		return a.GetState(), errors.New("bad mode")
	}

	s := a.acct()
	s.mu.Lock()
	// The password: a new cloud account keeps this one's (its header goes up
	// with the first sync); a merged one has its own (asked for here when it
	// has one).
	f := a.readLoginKeyFile()
	if mode == cloudMerge || f.Drop || loginKeysOf(f) == nil {
		f = loginKeyFile{}
	} else {
		f.Seen, f.Replace = false, false
	}
	if s.loaded {
		delete(s.led.Sections, loginsSection)
	}
	err = a.writeLoginKeyFile(f)
	if err == nil {
		err = a.store.Update(func(st *store.State) {
			for i := range st.Profiles {
				p := &st.Profiles[i]
				if p.ID != prof.ID {
					continue
				}
				p.SyncScheme, p.SyncHost, p.SyncPort, p.SyncPath = loc.SyncScheme, loc.SyncHost, loc.SyncPort, loc.SyncPath
				p.SyncUser, p.SyncPassword, p.SyncSkipTLS = loc.SyncUser, loc.SyncPassword, loc.SyncSkipTLS
				p.SyncEnabled, p.SyncTarget, p.SyncID, p.Username = true, syncTargetOf(loc), syncID, want
				p.LastSynced, p.SyncError = "未启用", ""
				p.LoginSync, p.LoginRemote = f.Key != "", false
			}
		})
	}
	s.mu.Unlock()
	if err != nil {
		return a.GetState(), err
	}
	if p, ok := a.activeProfile(); ok && p.ID == prof.ID {
		_, _ = a.syncAccount(p)
	}
	return a.GetState(), nil
}

// AccountCloudDisable turns a cloud account back into a local one (停止云
// 同步): its data stays here, its file in the folder is left alone, and
// this PC forgets the password's key. The folder stays filled in for later.
func (a *AppAPI) AccountCloudDisable(id string) (BackendStatePayload, error) {
	if err := a.accountsWritable(); err != nil {
		return a.GetState(), err
	}
	st := a.store.Snapshot()
	if _, ok := profileByID(st, id); !ok {
		return a.GetState(), errors.New(i18n.T("svc.err.accountNotFound"))
	}
	s := a.acct()
	s.mu.Lock()
	err := os.Remove(loginKeyPathOf(a.store.AccountDirOf(id)))
	if os.IsNotExist(err) {
		err = nil
	}
	if id == st.ActiveProfileID && s.loaded {
		if _, had := s.led.Sections[loginsSection]; had {
			delete(s.led.Sections, loginsSection)
			_ = s.led.save(s.path)
		}
	}
	err = errors.Join(err, a.store.Update(func(st *store.State) {
		for i := range st.Profiles {
			p := &st.Profiles[i]
			if p.ID == id {
				p.SyncEnabled, p.SyncID, p.LastSynced, p.SyncError = false, "", "未启用", ""
				p.LoginSync, p.LoginRemote = false, false
			}
		}
	}))
	s.mu.Unlock()
	AccountSyncedEvent.Broadcast(AccountSyncState{Profiles: a.store.Snapshot().Profiles})
	return a.GetState(), err
}

// AccountAddFromCloud downloads an account of loc's folder as a new
// account on this PC (从云端添加) and switches to it. An account with an
// 账户密码 needs it: a wrong one fails before anything is saved; with the
// right one its servers sign in with the first sync.
func (a *AppAPI) AccountAddFromCloud(loc store.LocalProfile, remoteID, pass string) (BackendStatePayload, error) {
	if err := a.accountsWritable(); err != nil {
		return a.GetState(), err
	}
	loc = cloudLocation(loc)
	if loc.SyncHost == "" {
		return a.GetState(), errors.New(i18n.T("svc.err.syncHostRequired"))
	}
	list, err := remoteAccounts(syncServer(loc), true)
	if err != nil {
		return a.GetState(), errors.New(i18n.T("svc.err.syncFailed", errText(err)))
	}
	var r *remoteEntry
	for i := range list {
		if list[i].ID == remoteID && list[i].ok {
			r = &list[i]
		}
	}
	if r == nil {
		return a.GetState(), errors.New(i18n.T("svc.err.cloudAccountGone"))
	}
	if r.doc.Version > accountVersion {
		return a.GetState(), errors.New(i18n.T("svc.err.syncFileNewer"))
	}
	for _, p := range a.store.Snapshot().Profiles {
		if p.SyncEnabled && p.SyncID == remoteID && sameFolder(p, loc) {
			return a.GetState(), errors.New(i18n.T("svc.err.accountAlreadyHere", p.Name))
		}
	}
	var key loginKeyFile
	if r.doc.Logins != nil {
		if pass == "" {
			return a.GetState(), errors.New(i18n.T("svc.err.accountPassRequired"))
		}
		master, err := openHeader(r.doc.Logins, pass)
		if err != nil {
			return a.GetState(), err
		}
		key = loginKeyFile{Header: r.doc.Logins, Key: base64.RawStdEncoding.EncodeToString(master), Seen: true}
	}

	p := loc
	p.Username, p.Name, p.Emoji, p.Avatar, p.Signature = store.UsernameFromName(r.Username), r.Name, r.Emoji, r.Avatar, r.Signature
	p.SyncEnabled, p.SyncTarget, p.SyncID, p.LastSynced = true, syncTargetOf(loc), remoteID, "未启用"
	p.LoginSync, p.LoginRemote = key.Key != "", r.doc.Logins != nil
	p = tidyProfile(p)
	if p.Name == "" {
		p.Name = p.Username
		p = tidyProfile(p)
	}
	created, err := a.store.CreateAccount(p, false)
	if err != nil {
		return a.GetState(), err
	}
	if key.Key != "" {
		if err := writeJSONAtomic(loginKeyPathOf(a.store.AccountDirOf(created.ID)), key); err != nil {
			_ = a.store.RemoveAccount(created.ID)
			return a.GetState(), err
		}
	}
	if !a.store.Snapshot().Settings.AccountEnabled {
		_ = a.store.Update(func(st *store.State) { st.Settings.AccountEnabled = true })
	}
	if _, err := a.AccountSwitch(created.ID); err != nil {
		return a.GetState(), err
	}
	// The first sync now, so the page opens on the account's data.
	if cur, ok := a.activeProfile(); ok && cur.ID == created.ID {
		_, _ = a.syncAccount(cur)
	}
	return a.GetState(), nil
}
