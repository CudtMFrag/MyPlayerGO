package service

import (
	"encoding/base64"
	"encoding/json"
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
//   - 登录云端账户 (AccountSignIn): on a fresh install the empty default
//     account becomes the cloud account; with data of its own the page asks
//     first (合并到这个账户, or 添加为新账户 = 从云端添加).

const (
	cloudNew   = "new"
	cloudMerge = "merge"
)

// cloudLocation keeps only the folder of what a page sent: a server of the
// account and a folder on it, or a WebDAV address.
func cloudLocation(p store.LocalProfile) store.LocalProfile {
	if id := strings.TrimSpace(p.SyncServerID); id != "" {
		return store.LocalProfile{SyncServerID: id, SyncFolder: cleanFolder(p.SyncFolder)}
	}
	scheme := p.SyncScheme
	if scheme != "http" {
		scheme = "https"
	}
	return store.LocalProfile{
		SyncScheme: scheme, SyncHost: strings.TrimSpace(p.SyncHost), SyncPort: p.SyncPort, SyncPath: strings.Trim(strings.TrimSpace(p.SyncPath), "/"),
		SyncUser: p.SyncUser, SyncPassword: p.SyncPassword, SyncSkipTLS: p.SyncSkipTLS && scheme == "https",
	}
}

// syncTargetOf is the folder in one line (as the page shows it): the
// server's name and the folder, or the WebDAV address.
func syncTargetOf(p store.LocalProfile, st store.State) string {
	if p.SyncServerID != "" {
		name := p.SyncServerID
		if srv, ok := serverIn(st, p.SyncServerID); ok && srv.Name != "" {
			name = srv.Name
		}
		return name + " › /" + strings.Trim(p.SyncFolder, "/")
	}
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

// sameFolder: two accounts sync through the same folder.
func sameFolder(a, b store.LocalProfile) bool {
	if a.SyncServerID != "" || b.SyncServerID != "" {
		return a.SyncServerID == b.SyncServerID && strings.Trim(a.SyncFolder, "/") == strings.Trim(b.SyncFolder, "/")
	}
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
	fs, err := a.syncStoreOf(loc)
	if err != nil {
		return a.GetState(), err
	}
	want := prof.Username
	if mode == cloudNew && strings.TrimSpace(username) != "" {
		if want = store.CleanUsername(username); want == "" {
			return a.GetState(), errors.New(i18n.T("svc.err.usernameRequired"))
		}
	}
	list, err := remoteAccounts(fs, false)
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
				setSyncLocation(p, loc, *st)
				p.SyncEnabled, p.SyncID, p.Username = true, syncID, want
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
	r, key, err := a.cloudAccountFor(loc, remoteID, pass)
	if err != nil {
		return a.GetState(), err
	}

	// A folder on a server: the new account gets that server too (servers
	// are each account's own), so it can reach its folder; the first sync
	// merges it with the cloud's copy of the same server.
	cur := a.store.Snapshot()
	var carry *store.MountServer
	if loc.SyncServerID != "" {
		if srv, ok := serverIn(cur, loc.SyncServerID); ok {
			carry = &srv
		}
	}
	p := loc
	p.Username, p.Name, p.Emoji, p.Avatar, p.Signature = store.UsernameFromName(r.Username), r.Name, r.Emoji, r.Avatar, r.Signature
	p.SyncEnabled, p.SyncTarget, p.SyncID, p.LastSynced = true, syncTargetOf(loc, cur), remoteID, "未启用"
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
	if carry != nil {
		_ = a.store.Update(func(st *store.State) {
			if _, ok := serverIn(*st, carry.ID); !ok {
				st.Servers = append(st.Servers, *carry)
			}
		})
	}
	// The first sync now, so the page opens on the account's data.
	if cur, ok := a.activeProfile(); ok && cur.ID == created.ID {
		_, _ = a.syncAccount(cur)
	}
	return a.GetState(), nil
}

// cloudAccountFor finds remoteID in loc's folder (loc cleaned already) for
// adding it here, and opens its 账户密码 when it has one: the key file this
// PC then keeps. A wrong password, an account already here or a file of a
// newer version fail before anything changes.
func (a *AppAPI) cloudAccountFor(loc store.LocalProfile, remoteID, pass string) (*remoteEntry, loginKeyFile, error) {
	fs, err := a.syncStoreOf(loc)
	if err != nil {
		return nil, loginKeyFile{}, err
	}
	list, err := remoteAccounts(fs, true)
	if err != nil {
		return nil, loginKeyFile{}, errors.New(i18n.T("svc.err.syncFailed", errText(err)))
	}
	var r *remoteEntry
	for i := range list {
		if list[i].ID == remoteID && list[i].ok {
			r = &list[i]
		}
	}
	if r == nil {
		return nil, loginKeyFile{}, errors.New(i18n.T("svc.err.cloudAccountGone"))
	}
	if r.doc.Version > accountVersion {
		return nil, loginKeyFile{}, errors.New(i18n.T("svc.err.syncFileNewer"))
	}
	for _, p := range a.store.Snapshot().Profiles {
		if p.SyncEnabled && p.SyncID == remoteID && sameFolder(p, loc) {
			return nil, loginKeyFile{}, errors.New(i18n.T("svc.err.accountAlreadyHere", p.Name))
		}
	}
	var key loginKeyFile
	if r.doc.Logins != nil {
		if pass == "" {
			return nil, loginKeyFile{}, errors.New(i18n.T("svc.err.accountPassRequired"))
		}
		master, err := openHeader(r.doc.Logins, pass)
		if err != nil {
			return nil, loginKeyFile{}, err
		}
		key = loginKeyFile{Header: r.doc.Logins, Key: base64.RawStdEncoding.EncodeToString(master), Seen: true}
	}
	return r, key, nil
}

/* ---------- 登录云端账户 ---------- */

// SignInResult is what 登录云端账户 did: the state, or Ask when the active
// account has data of its own (nothing changed; the page asks 合并到这个账户
// or 添加为新账户 and signs in again with "merge" or "new").
type SignInResult struct {
	BackendStatePayload
	Ask bool `json:"ask,omitempty"`
}

// AccountSignIn signs this PC in to an account of loc's folder. mode "":
// when the active account is still empty (a fresh install), it becomes the
// cloud account (its identity, and every item from the cloud), so the PC
// has one account rather than an empty one beside the signed-in one; when
// it has data, nothing changes and Ask is set. "merge": the active account
// joins the cloud account, records merged item by item (as 合并). "new":
// added as another account (从云端添加), which is also what a cloud account
// being active means. A wrong 账户密码 fails before anything else.
func (a *AppAPI) AccountSignIn(loc store.LocalProfile, remoteID, pass, mode string) (SignInResult, error) {
	fail := func(err error) (SignInResult, error) { return SignInResult{BackendStatePayload: a.GetState()}, err }
	if err := a.accountsWritable(); err != nil {
		return fail(err)
	}
	prof, ok := a.activeProfile()
	if !ok {
		return fail(errors.New(i18n.T("svc.err.accountNotFound")))
	}
	if mode != "" && mode != cloudMerge && mode != cloudNew {
		return fail(errors.New("bad mode"))
	}
	if mode == cloudNew || prof.SyncID != "" || (prof.SyncEnabled && hasSyncLocation(prof)) {
		st, err := a.AccountAddFromCloud(loc, remoteID, pass)
		return SignInResult{BackendStatePayload: st}, err
	}
	loc = cloudLocation(loc)
	r, key, err := a.cloudAccountFor(loc, remoteID, pass)
	if err != nil {
		return fail(err)
	}
	empty := a.accountEmpty(loc.SyncServerID)
	if mode == "" && !empty {
		return SignInResult{BackendStatePayload: a.GetState(), Ask: true}, nil
	}
	if err := a.joinCloudAccount(prof.ID, loc, r, key, empty); err != nil {
		return fail(err)
	}
	return SignInResult{BackendStatePayload: a.GetState()}, nil
}

// joinCloudAccount makes the local account id the cloud account r (its
// folder, ID, username and password key), then syncs: as an account that
// joins, the cloud's profile wins and items merge by time, this account's
// counting as older than any change in the cloud. adopt (the account was
// empty) also takes the cloud's identity at once and forgets this PC's
// ledger, so the cloud's copy of every item wins.
func (a *AppAPI) joinCloudAccount(id string, loc store.LocalProfile, r *remoteEntry, key loginKeyFile, adopt bool) error {
	s := a.acct()
	s.mu.Lock()
	err := a.writeLoginKeyFile(key)
	if err == nil {
		s.retarget(a.store.AccountDir())
		if adopt {
			if e := os.Remove(s.path); e != nil && !os.IsNotExist(e) {
				err = e
			}
		} else if led, ok := loadLedger(s.path); ok {
			if _, had := led.Sections[loginsSection]; had {
				delete(led.Sections, loginsSection)
				err = led.save(s.path)
			}
		}
	}
	if err == nil {
		err = a.store.Update(func(st *store.State) {
			for i := range st.Profiles {
				p := &st.Profiles[i]
				if p.ID != id {
					continue
				}
				setSyncLocation(p, loc, *st)
				p.SyncEnabled, p.SyncID, p.Username = true, r.ID, store.UsernameFromName(r.Username)
				p.LastSynced, p.SyncError = "未启用", ""
				p.LoginSync, p.LoginRemote = key.Key != "", r.doc.Logins != nil
				if adopt && strings.TrimSpace(r.Name) != "" {
					p.Name, p.Emoji, p.Avatar, p.Signature = r.Name, r.Emoji, r.Avatar, cutSignature(r.Signature)
					p.Initials = strings.ToUpper(string([]rune(strings.TrimSpace(r.Name))[0]))
				}
			}
			st.Settings.AccountEnabled = true
		})
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	a.settingsChanged("")
	if p, ok := a.activeProfile(); ok && p.ID == id {
		_, _ = a.syncAccount(p)
	}
	return nil
}

// signInKeptSettings may differ from the defaults in an empty account: a
// first start's appearance and language (chosen before signing in), the
// window frame and dismissed hints.
var signInKeptSettings = map[string]bool{"app.theme": true, "app.accent": true, "app.motion": true, "app.language": true, "app.hiddenTips": true, "app.windowFrameMode": true}

// accountEmpty: the active account holds nothing of its own yet: no
// servers (but syncSrvID, the one just added to reach the sync folder),
// folders, history, favourites, pins, tickets or IPTV playlists, and its
// preferences are the defaults (but for signInKeptSettings).
func (a *AppAPI) accountEmpty(syncSrvID string) bool {
	st := a.store.Snapshot()
	servers := len(st.Servers)
	if _, ok := serverIn(st, syncSrvID); ok && syncSrvID != "" {
		servers--
	}
	if servers+len(st.Shortcuts)+len(st.History)+len(st.FavoriteIDs)+len(st.Pins) > 0 {
		return false
	}
	c := newSyncCtx(a)
	for _, collect := range []func(*syncCtx) (map[string]localItem, bool){collectTickets, collectIptv} {
		if items, ok := collect(c); !ok || len(items) > 0 {
			return false
		}
	}
	mine, _ := collectSettings(c)
	def := map[string]localItem{}
	d := store.DefaultState()
	pickFields("app.", d.Settings, syncedAppSettings, def)
	pickFields("sub.", d.DefaultSubtitleStyle, subtitleFields(), def)
	pickFields("hdr.", d.DefaultHdrMap, syncedHdrSettings, def)
	for k, v := range mine {
		if !signInKeptSettings[k] && !sameSetting(v.V, def[k].V) {
			return false
		}
	}
	return true
}

// sameSetting: two values of a setting are the same, an empty list or
// object counting as none (a page saves [] where the defaults have null).
func sameSetting(a, b json.RawMessage) bool {
	norm := func(r json.RawMessage) string {
		switch strings.TrimSpace(string(r)) {
		case "", "null", "[]", "{}":
			return "null"
		}
		return hashValue(r)
	}
	return norm(a) == norm(b)
}
