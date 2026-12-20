package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// Switching between accounts (each a folder of data, store/accounts.go).
// A switch stops playback, gives a cloud account being left its last sync,
// saves it, loads the other one, and re-points everything that keeps an
// account's data in memory: the 票夹, IPTV, the sync ledger, the scraped
// corrections and the scraping queue. Every window then reloads from
// AccountSwitchedEvent; extra players reload on their "account" command.

// AccountSwitchedEvent carries the whole state of the account switched to.
var AccountSwitchedEvent = mygo.NewEvent[BackendStatePayload]("myplayergo:account-switched")

// acctSwitchMu: one account operation at a time.
var acctSwitchMu sync.Mutex

func (a *AppAPI) accountsWritable() error {
	if a.isInstance() {
		return errors.New(i18n.T("svc.err.accountInPlayer"))
	}
	if a.store.Legacy() {
		return errors.New(i18n.T("svc.err.accountsUnavailable"))
	}
	return nil
}

func profileByID(st store.State, id string) (store.LocalProfile, bool) {
	for _, p := range st.Profiles {
		if p.ID == id {
			return p, true
		}
	}
	return store.LocalProfile{}, false
}

// signatureMax is the 自定义签名's length limit (characters).
const signatureMax = 30

// cutSignature trims a signature to one short line.
func cutSignature(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > signatureMax {
		s = strings.TrimSpace(string(r[:signatureMax]))
	}
	return s
}

// tidyProfile fills what a page may leave out.
func tidyProfile(p store.LocalProfile) store.LocalProfile {
	p.Name = strings.TrimSpace(p.Name)
	if r := []rune(p.Name); len(r) > 0 {
		p.Initials = strings.ToUpper(string(r[0]))
	}
	p.Username = store.CleanUsername(p.Username)
	p.Signature = cutSignature(p.Signature)
	if p.LastSynced == "" {
		p.LastSynced = "未启用"
	}
	p.SyncEnabled = p.SyncEnabled && hasSyncLocation(p)
	return p
}

// newLocalProfile is what a page may choose for a new account: who it is,
// never a sync folder (an account goes to the cloud by 开启云同步, which
// asks before merging with an account found there).
func newLocalProfile(p store.LocalProfile) (store.LocalProfile, error) {
	p = tidyProfile(store.LocalProfile{Username: p.Username, Name: p.Name, Emoji: p.Emoji, Avatar: p.Avatar, Signature: p.Signature})
	if p.Name == "" {
		return p, errors.New(i18n.T("svc.err.accountNameRequired"))
	}
	if p.Username == "" {
		p.Username = store.UsernameFromName(p.Name)
	}
	p.LastSynced = "未启用"
	return p, nil
}

// AccountNameDefault is the first 创建账户: the default account (which has
// held everything since the first launch) gets a name, a username and an
// avatar, and accounts become visible.
func (a *AppAPI) AccountNameDefault(p store.LocalProfile) (BackendStatePayload, error) {
	if err := a.accountsWritable(); err != nil {
		return a.GetState(), err
	}
	p, err := newLocalProfile(p)
	if err != nil {
		return a.GetState(), err
	}
	err = a.store.Update(func(st *store.State) {
		for i := range st.Profiles {
			if st.Profiles[i].ID != st.ActiveProfileID {
				continue
			}
			o := &st.Profiles[i]
			o.Name, o.Initials, o.Emoji, o.Avatar, o.Signature = p.Name, p.Initials, p.Emoji, p.Avatar, p.Signature
			if o.SyncID == "" {
				// Still nobody's in the cloud: the username is chosen now.
				o.Username = p.Username
			}
		}
		st.Settings.AccountEnabled = true
	})
	a.settingsChanged("")
	return a.GetState(), err
}

// AccountCreate adds a local account and switches to it (添加账户):
// copyPrefs gives it this account's preferences (从当前账户复制设置),
// otherwise it starts from the defaults (从头开始).
func (a *AppAPI) AccountCreate(p store.LocalProfile, copyPrefs bool) (BackendStatePayload, error) {
	if err := a.accountsWritable(); err != nil {
		return a.GetState(), err
	}
	p, err := newLocalProfile(p)
	if err != nil {
		return a.GetState(), err
	}
	created, err := a.store.CreateAccount(p, copyPrefs)
	if err != nil {
		return a.GetState(), err
	}
	if !a.store.Snapshot().Settings.AccountEnabled {
		_ = a.store.Update(func(st *store.State) { st.Settings.AccountEnabled = true })
	}
	return a.AccountSwitch(created.ID)
}

// AccountSwitch makes another account the active one.
func (a *AppAPI) AccountSwitch(id string) (BackendStatePayload, error) {
	if err := a.accountsWritable(); err != nil {
		return a.GetState(), err
	}
	acctSwitchMu.Lock()
	defer acctSwitchMu.Unlock()
	if id == a.store.ActiveAccountID() {
		return a.GetState(), nil
	}
	if _, ok := profileByID(a.store.Snapshot(), id); !ok {
		return a.GetState(), errors.New(i18n.T("svc.err.accountNotFound"))
	}
	a.stopAllPlayback()
	// The account being left syncs once more. The wait below only stops
	// waiting for its result; the switch still takes the sync lock after
	// it, so a slow sync finishes on the old account's data first.
	if p, ok := a.autoSyncProfile(); ok {
		done := make(chan struct{})
		go func() {
			_, _ = a.syncAccount(p)
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(quitSyncWait):
		}
	}
	// No sync or ledger scan while the data changes under it.
	s := a.acct()
	s.mu.Lock()
	if ms := metaLoaded(); ms != nil {
		ms.sc.Stop()
	}
	err := a.store.SwitchAccount(id)
	if err == nil {
		s.retarget(a.store.AccountDir())
	}
	s.mu.Unlock()
	if err != nil {
		return a.GetState(), err
	}
	a.afterAccountChange()
	return a.GetState(), nil
}

// afterAccountChange re-points this process at the active account and
// tells every window and extra player.
func (a *AppAPI) afterAccountChange() {
	st := a.store.Snapshot()
	i18n.SetLang(st.Settings.Language)
	a.mu.Lock()
	windowed := a.mainWin != nil || a.instance
	a.mu.Unlock()
	if windowed {
		a.SetTheme(st.Settings.Theme) // needs the app's main loop
	}
	a.tickets().retarget(filepath.Join(a.store.AccountDir(), "tickets"))
	a.iptvRetarget()
	if ms := metaLoaded(); ms != nil {
		a.claimCorrections(ms)
	}
	if a.isInstance() {
		a.emitPlayerPrefs()
		SettingsChangedEvent.Broadcast(a.settingsState())
		TicketsChangedEvent.Broadcast(0)
		return
	}
	AccountSwitchedEvent.Broadcast(a.GetState())
	TicketsChangedEvent.Broadcast(0)
	broadcastHistory(a, st.History)
	if h := theHubLoaded(); h != nil {
		h.broadcast("account", "")
	}
	if p, ok := a.autoSyncProfile(); ok && p.ID == st.ActiveProfileID {
		a.accountSyncSoon()
	}
}

// accountReload follows a switch made by the main process (an extra
// player).
func (a *AppAPI) accountReload() {
	a.store.Reload()
	a.afterAccountChange()
}

// stopAllPlayback closes the players (this one and the extra ones) and
// waits briefly for them, so what they record (history, a finished film)
// still lands in the account being left.
func (a *AppAPI) stopAllPlayback() {
	h := theHubLoaded()
	if h != nil {
		for _, p := range h.list() {
			h.send(p.ID, "stop")
		}
	}
	if a.mpv.IsRunning() {
		a.StopMpv()
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		busy := a.mpv.IsRunning()
		if h != nil && len(h.list()) > 0 {
			busy = true
		}
		if !busy {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// AccountRemove deletes an account and its folder on this PC (删除账户).
// deleteCloud also deletes its file in the sync folder; otherwise the
// cloud copy stays and another PC (or a new account here) can join it.
// Removing the active account switches to another one first.
func (a *AppAPI) AccountRemove(id string, deleteCloud bool) (BackendStatePayload, error) {
	if err := a.accountsWritable(); err != nil {
		return a.GetState(), err
	}
	st := a.store.Snapshot()
	p, ok := profileByID(st, id)
	if !ok {
		return a.GetState(), errors.New(i18n.T("svc.err.accountNotFound"))
	}
	if len(st.Profiles) < 2 {
		return a.GetState(), errors.New(i18n.T("svc.err.accountLast"))
	}
	// The folder of its cloud file, found while its servers are at hand.
	var cloud vfs.FileStore
	var cloudErr error
	if deleteCloud && hasSyncLocation(p) && p.SyncID != "" {
		cloud, cloudErr = a.syncStoreOf(p)
	}
	if id == st.ActiveProfileID {
		next := ""
		for _, x := range st.Profiles {
			if x.ID != id {
				next = x.ID
				break
			}
		}
		if _, err := a.AccountSwitch(next); err != nil {
			return a.GetState(), err
		}
	}
	// After switching away: leaving a cloud account syncs it once more.
	if deleteCloud && hasSyncLocation(p) && p.SyncID != "" {
		err := cloudErr
		if err == nil {
			err = deleteAccountFiles(cloud, p.SyncID)
		}
		if err != nil {
			return a.GetState(), errors.New(i18n.T("svc.err.accountCloudDelete", errText(err)))
		}
	}
	acctSwitchMu.Lock()
	err := a.store.RemoveAccount(id)
	acctSwitchMu.Unlock()
	AccountSyncedEvent.Broadcast(AccountSyncState{Profiles: a.store.Snapshot().Profiles})
	return a.GetState(), err
}

// deleteAccountFiles removes an account's file and pictures (syncID's)
// from its sync folder.
func deleteAccountFiles(fs vfs.FileStore, syncID string) error {
	names, err := fs.List("")
	if err != nil {
		return err
	}
	for _, n := range names {
		if m := accountFileRe.FindStringSubmatch(n); m != nil && m[2] == syncID {
			if err := fs.Delete(n); err != nil {
				return err
			}
		}
	}
	dir := "MyPlayerGO-" + syncID + "-images"
	if imgs, err := fs.List(dir); err == nil {
		for _, n := range imgs {
			_ = fs.Delete(dir + "/" + n)
		}
		_ = fs.Delete(dir)
	}
	return nil
}

/* ---------- 修正匹配 follow the account ---------- */

// The scraped data is this PC's cache, shared by its accounts; the
// corrections in it (matches chosen by hand, text written by the user) are
// the active account's. meta/owner.json names that account. When another
// account becomes active, the corrections go to the old account's
// corrections.json, leave the cache (those files are matched again on
// their own), and the new account's come in. Each step can be redone after
// a crash: an existing corrections.json of the owner is the complete set.

const correctionsFile = "corrections.json"

type correctionsOwner struct {
	Account string `json:"account"`
}

func (a *AppAPI) correctionsOwnerPath() string {
	return filepath.Join(a.store.DataDir, "meta", "owner.json")
}

func writeJSONAtomic(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// claimCorrections makes the cache's corrections the active account's.
func (a *AppAPI) claimCorrections(ms *metaService) {
	if a.isInstance() || a.store.ReadOnly || a.store.Legacy() {
		return
	}
	active := a.store.ActiveAccountID()
	activeFile := filepath.Join(a.store.AccountDirOf(active), correctionsFile)
	var owner correctionsOwner
	if raw, err := os.ReadFile(a.correctionsOwnerPath()); err == nil {
		_ = json.Unmarshal(raw, &owner)
	}
	if owner.Account == active {
		// A leftover of a claim that finished (it is in the cache now).
		_ = os.Remove(activeFile)
		return
	}
	if owner.Account == "" {
		// The first look: the corrections made so far belong to the account
		// that holds everything since the data moved into accounts.
		_ = writeJSONAtomic(a.correctionsOwnerPath(), correctionsOwner{Account: active})
		return
	}
	have := ms.store.Corrections()
	ownerDir := a.store.AccountDirOf(owner.Account)
	if _, err := os.Stat(ownerDir); err == nil {
		out := filepath.Join(ownerDir, correctionsFile)
		if _, err := os.Stat(out); err != nil {
			if err := writeJSONAtomic(out, have); err != nil {
				return // keep them in the cache rather than lose them
			}
		}
	}
	for key := range have {
		_ = ms.store.Forget(key)
		MetaEvent.Broadcast(MetaChange{Key: key})
	}
	var mine map[string]scrape.Meta
	if raw, err := os.ReadFile(activeFile); err == nil {
		_ = json.Unmarshal(raw, &mine)
	}
	for key, m := range mine {
		if ms.store.Put(key, m) == nil {
			v := ms.view(a, key, m)
			MetaEvent.Broadcast(MetaChange{Key: key, Meta: &v})
		}
	}
	if writeJSONAtomic(a.correctionsOwnerPath(), correctionsOwner{Account: active}) == nil {
		_ = os.Remove(activeFile)
	}
}

// metaLoaded is the scraping service when it has started (nil otherwise).
func metaLoaded() *metaService { return metaSvc }
