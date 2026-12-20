package service

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// 账号: a local account (本地账户: a name and an avatar) or a cloud account
// (云端账户: the same, synced through a WebDAV folder). Several people can
// share one folder: each account has its own file there,
//
//	MyPlayerGO-<username>-<id>.json  the account (accountDoc)
//	MyPlayerGO-<id>-images/          its 观影票根 posters and logos
//
// <id> and the 用户名 never change (the 显示名称 is synced inside). An
// account goes to the cloud explicitly (accountcloud.go): as a new account,
// merged with the one of its username after asking, or downloaded as a new
// account here (从云端添加). The old single file of earlier versions
// (myplayergo-sync.json) is merged into the first account synced to its
// folder, then kept as myplayergo-sync.migrated.json.
//
// What syncs is in accountsections.go, how it merges in accountsync.go.

const (
	legacySyncFile     = "myplayergo-sync.json"
	legacyMigratedFile = "myplayergo-sync.migrated.json"
	// autoSyncEvery: a cloud account syncs on start, this often while the
	// app runs, and on quit.
	autoSyncEvery = 10 * time.Minute
	// ledgerEvery: how often this PC's changes are noted (and dated).
	ledgerEvery = time.Minute
	// quitSyncWait: how long quitting waits for the last sync.
	quitSyncWait = 6 * time.Second
)

var accountFileRe = regexp.MustCompile(`^MyPlayerGO-(.*)-([a-z0-9]{8})\.json$`)

// SyncResult tells the page what a sync did.
type SyncResult struct {
	LastSynced string `json:"lastSynced"`
	// Changed: something on this PC changed (the page reloads its lists).
	Changed bool `json:"changed"`
	// The logins' state after the sync (accountcreds.go).
	loginSync, loginRemote bool
	// username: the account's 用户名 as its file has it.
	username string
}

// AccountSyncState is sent after every sync (also the automatic ones):
// the accounts with their sync status, and whether this PC's data changed.
type AccountSyncState struct {
	Profiles []store.LocalProfile `json:"profiles"`
	Changed  bool                 `json:"changed"`
}

var AccountSyncedEvent = mygo.NewEvent[AccountSyncState]("myplayergo:account-synced")

// RemoteAccount is an account found in a sync folder.
type RemoteAccount struct {
	ID        string `json:"id"`
	Username  string `json:"username"`
	Name      string `json:"name"`
	Emoji     string `json:"emoji,omitempty"`
	Avatar    string `json:"avatar,omitempty"`
	Signature string `json:"signature,omitempty"`
	// HasPassword: it has an 账户密码 (adding it here asks for it).
	HasPassword bool `json:"hasPassword,omitempty"`
}

type accountSync struct {
	// mu: one sync or ledger update at a time.
	mu     sync.Mutex
	path   string
	led    syncLedger
	loaded bool
}

var (
	acctOnce sync.Once
	acctSvc  *accountSync
)

func (a *AppAPI) acct() *accountSync {
	acctOnce.Do(func() {
		acctSvc = &accountSync{path: ledgerPath(a.store.AccountDir())}
	})
	return acctSvc
}

// ledgerPath is an account's ledger: when this PC's items changed.
func ledgerPath(accountDir string) string { return filepath.Join(accountDir, "sync", "ledger.json") }

// retarget uses another account's ledger (after a switch). Callers hold s.mu.
func (s *accountSync) retarget(accountDir string) {
	s.path = ledgerPath(accountDir)
	s.loaded = false
	s.led = syncLedger{}
}

// syncServer is the account's WebDAV folder as a server the WebDAV client
// understands.
func syncServer(p store.LocalProfile) store.MountServer {
	return vfs.NormalizeServer(store.MountServer{
		ID: "sync-" + p.ID, Name: "sync", Protocol: "WebDAV",
		Scheme: p.SyncScheme, Host: p.SyncHost, Port: p.SyncPort, Path: p.SyncPath,
		Username: p.SyncUser, Password: p.SyncPassword, SkipTLSVerify: p.SyncSkipTLS,
	})
}

func (a *AppAPI) activeProfile() (store.LocalProfile, bool) {
	st := a.store.Snapshot()
	for _, p := range st.Profiles {
		if p.ID == st.ActiveProfileID {
			return p, true
		}
	}
	return store.LocalProfile{}, false
}

// AccountTestSync checks a sync folder before it is saved.
func (a *AppAPI) AccountTestSync(p store.LocalProfile) vfs.TestResult {
	if p.SyncServerID != "" {
		fs, err := a.syncStoreOf(cloudLocation(p))
		if err == nil {
			_, err = fs.List("")
		}
		if err != nil {
			return vfs.TestResult{OK: false, Message: errText(err)}
		}
		return vfs.TestResult{OK: true}
	}
	if p.SyncHost == "" {
		return vfs.TestResult{OK: false, Message: i18n.T("svc.err.syncHostRequired")}
	}
	return vfs.TestServer(syncServer(p))
}

// AccountListRemote lists the accounts already in a sync folder, so a PC
// can join one.
func (a *AppAPI) AccountListRemote(p store.LocalProfile) ([]RemoteAccount, error) {
	p = cloudLocation(p)
	if !hasSyncLocation(p) {
		return []RemoteAccount{}, nil
	}
	fs, err := a.syncStoreOf(p)
	if err != nil {
		return []RemoteAccount{}, err
	}
	list, err := remoteAccounts(fs, false)
	out := make([]RemoteAccount, 0, len(list))
	for _, r := range list {
		out = append(out, r.RemoteAccount)
	}
	return out, err
}

// remoteEntry is an account file in a sync folder.
type remoteEntry struct {
	RemoteAccount
	file string
	doc  accountDoc
	ok   bool // its file was read
}

// remoteAccounts lists the accounts in a sync folder, each with its file
// read (keepDoc keeps the documents, for the caller to use).
func remoteAccounts(fs vfs.FileStore, keepDoc bool) ([]remoteEntry, error) {
	names, err := fs.List("")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	out := []remoteEntry{}
	for _, n := range names {
		m := accountFileRe.FindStringSubmatch(n)
		if m == nil || len(out) >= 50 {
			continue
		}
		r := remoteEntry{RemoteAccount: RemoteAccount{ID: m[2], Username: store.UsernameFromName(m[1]), Name: m[1]}, file: n}
		if raw, err := fs.Get(n); err == nil {
			var doc accountDoc
			if json.Unmarshal(raw, &doc) == nil && doc.Format == accountFormat {
				r.ok = true
				if doc.Username != "" {
					r.Username = doc.Username
				}
				var pr syncProfileRec
				if json.Unmarshal(doc.Profile.V, &pr) == nil && pr.Name != "" {
					r.Name, r.Emoji, r.Avatar, r.Signature = pr.Name, pr.Emoji, pr.Avatar, pr.Signature
				}
				r.HasPassword = doc.Logins != nil
				if keepDoc {
					r.doc = doc
				}
			}
		}
		out = append(out, r)
	}
	return out, nil
}

// AccountSyncNow syncs the active account (立即同步).
func (a *AppAPI) AccountSyncNow() (SyncResult, error) {
	prof, ok := a.activeProfile()
	if !ok || !prof.SyncEnabled || !hasSyncLocation(prof) {
		return SyncResult{}, errors.New(i18n.T("svc.err.syncNotConfigured"))
	}
	return a.syncAccount(prof)
}

// syncAccount syncs one account and records how it went on the account.
func (a *AppAPI) syncAccount(prof store.LocalProfile) (SyncResult, error) {
	s := a.acct()
	s.mu.Lock()
	// The account may have been switched while this waited for the lock:
	// the sync reads the active account's data, so it must still be prof's.
	cur, ok := a.activeProfile()
	if !ok || cur.ID != prof.ID {
		s.mu.Unlock()
		return SyncResult{}, errors.New(i18n.T("svc.err.accountNotFound"))
	}
	if !cur.SyncEnabled || !hasSyncLocation(cur) {
		s.mu.Unlock()
		return SyncResult{}, errors.New(i18n.T("svc.err.syncNotConfigured"))
	}
	prof = cur
	res, id, prec, err := a.syncAccountLocked(s, prof)
	s.mu.Unlock()
	stamp := time.Now().Format("2006-01-02 15:04")
	_ = a.store.Update(func(st *store.State) {
		for i := range st.Profiles {
			p := &st.Profiles[i]
			if p.ID != prof.ID {
				continue
			}
			if prec != nil {
				p.Name, p.Emoji, p.Avatar, p.Signature = prec.Name, prec.Emoji, prec.Avatar, cutSignature(prec.Signature)
				if r := []rune(p.Name); len(r) > 0 {
					p.Initials = strings.ToUpper(string(r[0]))
				}
			}
			if err != nil {
				p.SyncError = errText(err)
				return
			}
			p.SyncID, p.LastSynced, p.SyncError = id, stamp, ""
			p.LoginSync, p.LoginRemote = res.loginSync, res.loginRemote
			if res.username != "" {
				p.Username = res.username
			}
		}
	})
	AccountSyncedEvent.Broadcast(AccountSyncState{Profiles: a.store.Snapshot().Profiles, Changed: res.Changed})
	if err != nil {
		return res, errors.New(i18n.T("svc.err.syncFailed", errText(err)))
	}
	res.LastSynced = stamp
	return res, nil
}

func errText(err error) string {
	var ue *vfs.UserError
	if errors.As(err, &ue) {
		return ue.Message
	}
	return err.Error()
}

// syncedBefore: the account has synced from this PC (with this folder).
func syncedBefore(p store.LocalProfile) bool {
	return p.SyncID != "" && p.LastSynced != "" && p.LastSynced != "未启用"
}

// syncAccountLocked does the sync: read the account's file, merge it with
// this PC item by item, apply what the merge changed here, write the file
// back when it changed. It returns the account's ID and, when the merge
// changed them, its name and avatar.
func (a *AppAPI) syncAccountLocked(s *accountSync, prof store.LocalProfile) (res SyncResult, id string, prec *syncProfileRec, err error) {
	fs, err := a.syncStoreOf(prof)
	if err != nil {
		return res, "", nil, err
	}
	names, err := fs.List("")
	if err != nil {
		return res, "", nil, err
	}
	sort.Strings(names)
	file, id, linked := findAccountFile(names, prof)
	joined := file != "" && (linked || !syncedBefore(prof))

	var remote accountDoc
	var legacyRaw []byte
	if file != "" {
		raw, err := fs.Get(file)
		if err != nil && !errors.Is(err, vfs.ErrFileNotFound) {
			return res, "", nil, err
		}
		if err == nil {
			if json.Unmarshal(raw, &remote) != nil || remote.Format != accountFormat {
				return res, "", nil, errors.New(i18n.T("svc.err.syncFileBad", file))
			}
			if remote.Version > accountVersion {
				return res, "", nil, errors.New(i18n.T("svc.err.syncFileNewer"))
			}
		}
	} else if prof.SyncID == "" && containsName(names, legacySyncFile) {
		if raw, err := fs.Get(legacySyncFile); err == nil {
			legacyRaw = raw
		}
	}
	if id == "" {
		id = newSyncID()
	}

	now := time.Now().UnixMilli()
	plan := planLogins(a.readLoginKeyFile(), remote.Logins)
	c := newSyncCtx(a)
	c.logins = plan.keys
	items := s.scanLocked(c, now)
	if legacyRaw != nil {
		remote.Sections = legacySections(c, legacyRaw)
	}
	if remote.Sections == nil {
		remote.Sections = map[string]syncSection{}
	}
	if plan.replace {
		// A new 账户密码 set here: the old ciphertexts can't be opened with
		// it, so this PC's logins replace them.
		delete(remote.Sections, loginsSection)
	}

	merged := map[string]syncSection{}
	for _, def := range syncSections {
		its, ok := items[def.name]
		if !ok {
			if r, ok := remote.Sections[def.name]; ok {
				merged[def.name] = r
			}
			continue
		}
		local := s.led.localSection(def.name, its)
		m := mergeSection(local, remote.Sections[def.name])
		pruneSection(def.name, m, now)
		ch := diffSection(local, m)
		var failed map[string]bool
		if !ch.empty() {
			failed = def.apply(c, ch)
			res.Changed = true
		}
		for k, r := range m {
			if !failed[k] {
				s.led.record(def.name, k, r)
			}
		}
		for k, r := range s.led.Sections[def.name] {
			if _, ok := m[k]; !ok && r.Del {
				delete(s.led.Sections[def.name], k)
			}
		}
		merged[def.name] = m
	}
	if plan.header == nil {
		delete(merged, loginsSection)
	}

	// The name and avatar: on joining an account, the account's win.
	pl := s.led.localSection("profile", items["profile"])[prof.ID]
	if len(pl.V) == 0 {
		pl = syncRec{V: mustJSON(profileRec(prof))}
	}
	if joined {
		pl.T = 0
	}
	mp := pickRec(pl, true, remote.Profile, len(remote.Profile.V) > 0)
	if hashValue(mp.V) != hashValue(pl.V) {
		var r syncProfileRec
		if json.Unmarshal(mp.V, &r) == nil && strings.TrimSpace(r.Name) != "" {
			prec = &r
		} else {
			mp = pl
		}
	}
	s.led.record("profile", prof.ID, mp)
	if err := s.led.save(s.path); err != nil {
		return res, "", nil, err
	}

	a.syncTicketImages(fs, id, merged["tickets"])

	// The 用户名 is the account's: its file's when it has one (so two PCs
	// never rename the file back and forth), else this PC's.
	username := store.CleanUsername(remote.Username)
	if username == "" {
		username = store.UsernameFromName(prof.Username)
	}
	doc := accountDoc{Format: accountFormat, Version: accountVersion, ID: id, Username: username, UpdatedAt: now, Profile: mp, Sections: merged, Logins: plan.header}
	newFile := accountFileName(username, id)
	if file != newFile || remote.Username != username || !sameSections(doc, remote) {
		out, err := json.Marshal(doc)
		if err != nil {
			return res, id, prec, err
		}
		if err := fs.Put(newFile, out); err != nil {
			return res, id, prec, err
		}
		if file != "" && file != newFile {
			_ = fs.Delete(file)
		}
	}
	if legacyRaw != nil {
		if err := fs.Put(legacyMigratedFile, legacyRaw); err == nil {
			_ = fs.Delete(legacySyncFile)
		}
	}
	// The file is written: now this PC's key may follow (a removal done,
	// a key forgotten, the header seen).
	if err := a.writeLoginKeyFile(plan.file); err != nil {
		return res, id, prec, err
	}
	if plan.keys == nil {
		if _, had := s.led.Sections[loginsSection]; had {
			delete(s.led.Sections, loginsSection)
			_ = s.led.save(s.path)
		}
	}
	res.loginSync, res.loginRemote = plan.keys != nil, plan.header != nil
	res.username = username
	return res, id, prec, nil
}

// scanLocked notes this PC's changes in the ledger and returns its items
// by section. Callers hold s.mu.
func (s *accountSync) scanLocked(c *syncCtx, now int64) map[string]map[string]localItem {
	if !s.loaded {
		s.led, _ = loadLedger(s.path)
		s.loaded = true
	}
	items := map[string]map[string]localItem{}
	changed := false
	for _, def := range syncSections {
		its, ok := def.collect(c)
		if !ok {
			continue
		}
		items[def.name] = its
		var vanish func(string, ledgerRec) bool
		if def.vanishOK != nil {
			vanish = def.vanishOK(c, its)
		}
		changed = s.led.observe(def.name, its, now, vanish) || changed
	}
	items["profile"] = collectProfiles(c)
	changed = s.led.observe("profile", items["profile"], now, func(string, ledgerRec) bool { return true }) || changed
	if changed {
		_ = s.led.save(s.path)
	}
	return items
}

// findAccountFile picks the account's file in the folder: by its ID. A
// cloud account always has one now (it is set when the account goes to
// the cloud); one from before that never synced joins its username's file.
// linked: found by username.
func findAccountFile(names []string, prof store.LocalProfile) (file, id string, linked bool) {
	if prof.SyncID != "" {
		for _, n := range names {
			if m := accountFileRe.FindStringSubmatch(n); m != nil && m[2] == prof.SyncID {
				return n, m[2], false
			}
		}
		return "", prof.SyncID, false
	}
	want := store.UsernameFromName(prof.Username)
	if prof.Username == "" {
		want = accountSlug(prof.Name)
	}
	for _, n := range names {
		if m := accountFileRe.FindStringSubmatch(n); m != nil && strings.EqualFold(m[1], want) {
			return n, m[2], true
		}
	}
	return "", "", false
}

func containsName(names []string, n string) bool {
	for _, x := range names {
		if x == n {
			return true
		}
	}
	return false
}

// accountSlug is a username (or, before usernames, a name) as it appears
// in the file name.
func accountSlug(name string) string { return store.UsernameFromName(name) }

func accountFileName(username, id string) string {
	return "MyPlayerGO-" + accountSlug(username) + "-" + id + ".json"
}

// sameUsername compares usernames as the folder does (file names ignore
// case on many servers).
func sameUsername(a, b string) bool {
	return strings.EqualFold(accountSlug(a), accountSlug(b))
}

func newSyncID() string {
	const abc = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = abc[int(b[i])%len(abc)]
	}
	return string(b)
}

// legacySections reads the old single sync file (history, favourites and
// pinned folders, with the servers' IDs of whichever PC wrote them) as an
// account's sections.
func legacySections(c *syncCtx, raw []byte) map[string]syncSection {
	var old struct {
		History   []store.HistoryEntry `json:"history"`
		Favorites []string             `json:"favorites"`
		Pins      []store.SidebarPin   `json:"pins"`
	}
	out := map[string]syncSection{"history": {}, "favorites": {}, "pins": {}}
	if json.Unmarshal(raw, &old) != nil {
		return out
	}
	for _, h := range old.History {
		if h.Path == "" {
			continue
		}
		if sid, ok := c.sidFor(h.ServerID, h.Path); ok {
			k := sid + "|" + h.Path
			if cur, dup := out["history"][k]; !dup || cur.T < h.PlayedAt {
				out["history"][k] = syncRec{T: h.PlayedAt, V: canonical(mustJSON(historyRec(h, sid)))}
			}
		}
	}
	for _, f := range old.Favorites {
		if f != "" {
			out["favorites"][f] = syncRec{V: json.RawMessage("true")}
		}
	}
	for _, p := range old.Pins {
		if k := c.pinKey(p); k != "" {
			out["pins"][k] = syncRec{V: canonical(mustJSON(syncPinRec{Server: c.sidOf[p.ServerID], Path: p.Path, Name: p.Name}))}
		}
	}
	return out
}

// syncTicketImages keeps the passes' posters and logos in the account's
// images folder: missing ones go up, ones this PC lacks come down, those
// of removed passes go.
func (a *AppAPI) syncTicketImages(fs vfs.FileStore, id string, sec syncSection) {
	want := map[string]bool{}
	for _, r := range sec {
		var t Ticket
		if r.Del || json.Unmarshal(r.V, &t) != nil {
			continue
		}
		for _, f := range []string{t.Poster, t.Logo} {
			if f != "" && ticketFileName.MatchString(f) {
				want[f] = true
			}
		}
	}
	dir := "MyPlayerGO-" + id + "-images"
	remote, err := fs.List(dir)
	if err != nil {
		return
	}
	have := map[string]bool{}
	for _, n := range remote {
		have[n] = true
	}
	ts := a.tickets()
	got := false
	for f := range want {
		local := filepath.Join(ts.dir, f)
		_, lerr := os.Stat(local)
		switch {
		case lerr == nil && !have[f]:
			if data, err := os.ReadFile(local); err == nil {
				_ = fs.Put(dir+"/"+f, data)
			}
		case lerr != nil && have[f]:
			data, err := fs.Get(dir + "/" + f)
			if err != nil || !strings.HasPrefix(http.DetectContentType(data), "image/") {
				continue
			}
			if os.MkdirAll(ts.dir, 0o755) == nil && os.WriteFile(local, data, 0o644) == nil {
				got = true
			}
		}
	}
	for n := range have {
		if !want[n] && ticketFileName.MatchString(n) {
			_ = fs.Delete(dir + "/" + n)
		}
	}
	if got {
		a.ticketsChanged("")
	}
}

/* ---------- Automatic sync ---------- */

// autoSyncProfile is the account to sync on its own: the active one, when
// the account feature is on and it is a cloud account with 自动同步.
func (a *AppAPI) autoSyncProfile() (store.LocalProfile, bool) {
	if !a.store.Snapshot().Settings.AccountEnabled {
		return store.LocalProfile{}, false
	}
	p, ok := a.activeProfile()
	return p, ok && p.SyncEnabled && hasSyncLocation(p) && !p.AutoSyncOff
}

// tracking: this PC's changes are dated while any account syncs (or has).
func (a *AppAPI) accountTracking() bool {
	st := a.store.Snapshot()
	for _, p := range st.Profiles {
		if p.SyncID != "" || (st.Settings.AccountEnabled && p.SyncEnabled && hasSyncLocation(p)) {
			return true
		}
	}
	return false
}

var (
	autoSyncMu   sync.Mutex
	autoSyncLast time.Time
	autoSyncKick = make(chan struct{}, 1)
)

// StartAccountSync runs the automatic sync and the ledger (main process).
func (a *AppAPI) StartAccountSync() {
	if a.isInstance() {
		return
	}
	go func() {
		select {
		case <-time.After(15 * time.Second):
		case <-autoSyncKick:
		}
		a.accountTick(true)
		tick := time.NewTicker(ledgerEvery)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				a.accountTick(false)
			case <-autoSyncKick:
				a.accountTick(true)
			}
		}
	}()
}

// accountSyncSoon syncs the active account shortly (it was switched to, or
// its folder changed).
func (a *AppAPI) accountSyncSoon() {
	select {
	case autoSyncKick <- struct{}{}:
	default:
	}
}

func (a *AppAPI) accountTick(force bool) {
	autoSyncMu.Lock()
	due := force || time.Since(autoSyncLast) >= autoSyncEvery
	autoSyncMu.Unlock()
	if p, ok := a.autoSyncProfile(); ok && due {
		autoSyncMu.Lock()
		autoSyncLast = time.Now()
		autoSyncMu.Unlock()
		_, _ = a.syncAccount(p)
		return
	}
	if a.accountTracking() {
		s := a.acct()
		s.mu.Lock()
		s.scanLocked(newSyncCtx(a), time.Now().UnixMilli())
		s.mu.Unlock()
	}
}

// AccountSyncOnQuit gives the active cloud account a last sync as the app
// quits (bounded: quitting never hangs on a slow server).
func AccountSyncOnQuit(a *AppAPI) {
	if a.isInstance() {
		return
	}
	p, ok := a.autoSyncProfile()
	if !ok {
		return
	}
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
