package store

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
)

// 账号: every account is a folder of data, and the app works on the active
// one. What belongs to this computer is shared by all its accounts.
//
//	<DataDir>/state.json                      this PC (machine scope below)
//	<DataDir>/accounts/accounts.json          the accounts and the active one
//	<DataDir>/accounts/<id>/state.json        the account (account scope)
//	<DataDir>/accounts/<id>/tickets/          its 观影票根
//	<DataDir>/accounts/<id>/iptv/             its 电视直播 playlists
//	<DataDir>/accounts/<id>/search/prefs.json its recent searches
//	<DataDir>/accounts/<id>/library-cache.json, sync/ledger.json, and
//	corrections.json (its 修正匹配, while another account is active)
//
// Caches (scraped data, thumbnails, facts, the file index) stay in DataDir:
// they are keyed by server ID and path, and every account's servers have
// IDs of their own. The Manager presents the active account merged with
// this PC's part as one State, and splits it again on every save.

// Scope says where a part of the state is kept.
type Scope int

const (
	// ScopeMachine: this PC's, shared by every account.
	ScopeMachine Scope = iota
	// ScopeAccount: the account's (and synced with a cloud account).
	ScopeAccount
)

// settingScopes places every SoftwareSettings field (JSON name). A field
// missing here is kept per PC (TestSettingScopesCoverEverySetting fails).
var settingScopes = map[string]Scope{
	// Appearance and language: the person's.
	"theme": ScopeAccount, "accent": ScopeAccount, "motion": ScopeAccount, "language": ScopeAccount,
	"homeStyle": ScopeAccount, "hiddenTips": ScopeAccount, "windowFrameMode": ScopeAccount,
	// How the window is drawn and what a slow GPU can afford: this PC's.
	"windowMaterial": ScopeMachine, "blurOff": ScopeMachine,
	// Playback preferences.
	"audioLangs": ScopeAccount, "subLangs": ScopeAccount, "preferredAudioLang": ScopeAccount, "preferredSubLang": ScopeAccount,
	"autoLoadExternalSub": ScopeAccount, "rememberProgress": ScopeAccount, "endAction": ScopeAccount,
	"seekForwardSec": ScopeAccount, "seekBackSec": ScopeAccount, "seekShortSec": ScopeAccount, "seekLongSec": ScopeAccount, "keyframeSeek": ScopeAccount,
	"skipAutoIntro": ScopeAccount, "skipAutoOutro": ScopeAccount, "skipNext": ScopeAccount,
	"scrubPreview": ScopeAccount, "frameThumbs": ScopeAccount, "showNetSpeed": ScopeAccount, "hideHdrSplash": ScopeAccount, "ticketPromptOff": ScopeAccount,
	"screenshotButton": ScopeAccount, "fullscreenHideChrome": ScopeAccount, "screenshotMode": ScopeAccount, "screenshotCopy": ScopeAccount,
	"subTransLang": ScopeAccount, "subTransBoth": ScopeAccount,
	"subFindSource": ScopeAccount, "danmakuOff": ScopeAccount, "danmaku": ScopeAccount,
	"blurayMenuEnabled": ScopeAccount, "discMenuKeep": ScopeAccount,
	// Scraping and search preferences (their caches are this PC's).
	"scrapeEnabled": ScopeAccount, "scrapeAuto": ScopeAccount, "scrapeNfoOnline": ScopeAccount, "scrapeProviders": ScopeAccount, "scrapeLanguage": ScopeAccount, "scrapeRegion": ScopeAccount,
	"showScrapedTitle": ScopeAccount, "scraperSource": ScopeAccount, "writeNfo": ScopeAccount,
	"searchIndexOff": ScopeAccount, "searchExclude": ScopeAccount, "searchOnlineOff": ScopeAccount, "searchHistoryOff": ScopeAccount,
	// This machine: Windows integration, decoding, caches, paths on its
	// disks, its own processes and updates, the TMDB key of its cache.
	"fileAssociation": ScopeMachine, "standaloneOnOpen": ScopeMachine, "hwdecMode": ScopeMachine,
	"cacheSizeMb": ScopeMachine, "prefetchThreads": ScopeMachine, "fallbackFont": ScopeMachine, "javaHomePath": ScopeMachine,
	"screenshotFolder": ScopeMachine, "closeToTray": ScopeMachine, "multiInstance": ScopeMachine, "tmdbKey": ScopeMachine,
	"assrtKey": ScopeMachine, "openSubKey": ScopeMachine,
	"danmakuServer":  ScopeMachine, // its address holds a token
	"subTransEngine": ScopeMachine, "subTransProtocol": ScopeMachine, "subTransBaseUrl": ScopeMachine, "subTransModel": ScopeMachine, "subTransKey": ScopeMachine,
	"updateCheckOff": ScopeMachine, "updateCheckDays": ScopeMachine, "updateDownloadOff": ScopeMachine, "extAutoUpdateOff": ScopeMachine,
	"downloadDir": ScopeMachine, "downloadConcurrency": ScopeMachine, "downloadLimitMBps": ScopeMachine,
	"downloadKeepWhilePlaying": ScopeMachine, "downloadDeleteWatched": ScopeMachine,
	// Whether this PC shows accounts at all (on once one is created), and
	// whether it has been through the first-launch 引导.
	"accountEnabled": ScopeMachine, "onboarding": ScopeMachine,
}

// stateScopes places the State's other parts. "settings" and
// "defaultHdrMap" are split field by field; "profiles" and
// "activeProfileId" live in accounts.json; "schemaVersion" in both files.
var stateScopes = map[string]Scope{
	"servers": ScopeAccount, "shortcuts": ScopeAccount, "favoriteIds": ScopeAccount, "history": ScopeAccount, "pins": ScopeAccount, "msFavorites": ScopeAccount, "sidebarOrder": ScopeAccount, "watched": ScopeAccount,
	"defaultSubtitleStyle": ScopeAccount,
	"fontFolders":          ScopeMachine, "extensions": ScopeMachine,
}

// hdrMachine are the HDR fields of this PC's display; the rest is the
// account's HDR look.
var hdrMachine = map[string]bool{"targetPeak": true}

// SettingScope says where a setting (JSON name) is kept.
func SettingScope(key string) Scope {
	if s, ok := settingScopes[key]; ok {
		return s
	}
	return ScopeMachine
}

// AccountSettingKeys lists the settings that belong to the account.
func AccountSettingKeys() []string {
	var out []string
	for k, s := range settingScopes {
		if s == ScopeAccount {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

func scopeOfTop(key string) (Scope, bool) {
	s, ok := stateScopes[key]
	return s, ok
}

// accountsFile is accounts/accounts.json.
type accountsFile struct {
	Version  int            `json:"version"`
	Active   string         `json:"active"`
	Profiles []LocalProfile `json:"profiles"`
	// Backup is the folder that received the single-state files when the
	// data was moved into accounts (cleanup finishes there).
	Backup string `json:"backup,omitempty"`
}

const accountsVersion = 1

var accountIDRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// ValidAccountID: an ID that can name the account's folder.
func ValidAccountID(id string) bool { return accountIDRe.MatchString(id) }

// NewAccountID makes an ID for a new account.
func NewAccountID() string {
	const abc = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	for i := range b {
		b[i] = abc[int(b[i])%len(abc)]
	}
	return "acct-" + string(b)
}

// CleanUsername turns typed text into a 用户名: letters (any script),
// digits, - and _, a run of anything else as one _, at most 40 characters
// ("" when nothing is left). It is also how a name appears in a sync file's
// name, so an account migrated from its name keeps its file.
func CleanUsername(s string) string {
	var b strings.Builder
	n := 0
	under := false
	for _, r := range strings.TrimSpace(s) {
		if n >= 40 {
			break
		}
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_') {
			if !under && b.Len() > 0 {
				b.WriteByte('_')
				under = true
				n++
			}
			continue
		}
		b.WriteRune(r)
		under = false
		n++
	}
	return strings.Trim(b.String(), "_-")
}

// UsernameFromName is the 用户名 an account without one gets: its name,
// cleaned ("account" when nothing is left, as in older sync file names).
func UsernameFromName(name string) string {
	if u := CleanUsername(name); u != "" {
		return u
	}
	return "account"
}

// fillUsernames gives accounts made before usernames existed theirs (from
// the name, which their sync file is already named after). Deterministic,
// so every PC and read-only player derives the same one.
func fillUsernames(ps []LocalProfile) bool {
	changed := false
	for i := range ps {
		if ps[i].Username == "" {
			ps[i].Username = UsernameFromName(ps[i].Name)
			changed = true
		}
	}
	return changed
}

func (m *Manager) accountsRoot() string { return filepath.Join(m.DataDir, "accounts") }
func (m *Manager) accountsPath() string { return filepath.Join(m.accountsRoot(), "accounts.json") }
func (m *Manager) accountStatePath(id string) string {
	return filepath.Join(m.accountsRoot(), id, "state.json")
}

// AccountDirOf is an account's folder.
func (m *Manager) AccountDirOf(id string) string { return filepath.Join(m.accountsRoot(), id) }

// AccountDir is the active account's folder (DataDir itself while the
// data is still in the single-state layout, which only happens when moving
// it into accounts failed).
func (m *Manager) AccountDir() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.legacy {
		return m.DataDir
	}
	return m.AccountDirOf(m.state.ActiveProfileID)
}

// ActiveAccountID is the active account's ID.
func (m *Manager) ActiveAccountID() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state.ActiveProfileID
}

// Legacy: the data is still one state file (moving it failed); accounts
// can't be added or switched.
func (m *Manager) Legacy() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.legacy
}

/* ---------- Splitting and merging ---------- */

func fieldsMap(v any) (map[string]json.RawMessage, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	return out, json.Unmarshal(raw, &out)
}

// splitObject divides a JSON object's fields by scope.
func splitObject(raw json.RawMessage, scope func(string) Scope) (machine, account map[string]json.RawMessage, err error) {
	all := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &all); err != nil {
		return nil, nil, err
	}
	machine, account = map[string]json.RawMessage{}, map[string]json.RawMessage{}
	for k, v := range all {
		if scope(k) == ScopeAccount {
			account[k] = v
		} else {
			machine[k] = v
		}
	}
	return machine, account, nil
}

func hdrScope(k string) Scope {
	if hdrMachine[k] {
		return ScopeMachine
	}
	return ScopeAccount
}

// partOf keeps the parts of a state file (or a whole State as JSON) that
// belong to scope. Unknown top-level fields stay with this PC.
func partOf(raw []byte, scope Scope) (map[string]json.RawMessage, error) {
	top := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &top); err != nil {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	for k, v := range top {
		switch k {
		case "profiles", "activeProfileId":
		case "schemaVersion":
			out[k] = v
		case "settings", "defaultHdrMap":
			f := SettingScope
			if k == "defaultHdrMap" {
				f = hdrScope
			}
			mach, acc, err := splitObject(v, f)
			if err != nil {
				return nil, err
			}
			pick := mach
			if scope == ScopeAccount {
				pick = acc
			}
			b, err := json.Marshal(pick)
			if err != nil {
				return nil, err
			}
			out[k] = b
		default:
			s, ok := scopeOfTop(k)
			if !ok {
				s = ScopeMachine
			}
			if s == scope {
				out[k] = v
			}
		}
	}
	return out, nil
}

func marshalPart(st State, scope Scope) ([]byte, error) {
	raw, err := json.Marshal(st)
	if err != nil {
		return nil, err
	}
	part, err := partOf(raw, scope)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(part, "", "  ")
}

// schemaOf reads a file's schemaVersion (0: none, it predates versioning).
func schemaOf(part map[string]json.RawMessage) int {
	var v int
	if raw, ok := part["schemaVersion"]; ok {
		_ = json.Unmarshal(raw, &v)
	}
	return v
}

// overlay decodes a part into st (fields it lacks keep their values).
func overlay(st *State, part map[string]json.RawMessage) error {
	b, err := json.Marshal(part)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, st)
}

/* ---------- Files ---------- */

func readAccounts(path string) (accountsFile, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return accountsFile{}, false
	}
	var af accountsFile
	if json.Unmarshal(raw, &af) != nil || len(af.Profiles) == 0 {
		return accountsFile{}, false
	}
	return af, true
}

// writeFileAtomic writes through a temporary file (flushed to disk) and a
// rename, so a crash leaves the old file or the new one.
func writeFileAtomic(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// writeIfChanged writes a file unless it already holds data (as far as
// this Manager wrote or read it).
func (m *Manager) writeIfChanged(path string, data []byte) error {
	if m.written == nil {
		m.written = map[string][]byte{}
	}
	if prev, ok := m.written[path]; ok && bytes.Equal(prev, data) {
		return nil
	}
	if err := writeFileAtomic(path, data); err != nil {
		return err
	}
	m.written[path] = data
	return nil
}

// keepCorrupt moves a state file that can't be read aside, so saving the
// defaults never overwrites what someone may still recover.
func keepCorrupt(path string) {
	_ = os.Rename(path, path+".corrupt-"+time.Now().Format("20060102-150405"))
}

/* ---------- Loading and saving ---------- */

// loadAccountsLocked reads this PC's file and the active account's into
// one State. ok false: no accounts here (the single-state layout).
func (m *Manager) loadAccountsLocked() bool {
	af, ok := readAccounts(m.accountsPath())
	if !ok {
		return false
	}
	if !slices.ContainsFunc(af.Profiles, func(p LocalProfile) bool { return p.ID == af.Active }) {
		af.Active = af.Profiles[0].ID
	}
	st := DefaultState()
	st.SchemaVersion = 0
	// json reuses a slice's elements (see loadLegacy).
	st.Extensions = nil
	versions := []int{}
	missing := false
	for _, f := range []struct {
		path  string
		scope Scope
	}{{m.StatePath, ScopeMachine}, {m.accountStatePath(af.Active), ScopeAccount}} {
		raw, err := os.ReadFile(f.path)
		if err != nil {
			// A new account (or a lost file): its part is the defaults.
			missing = true
			continue
		}
		part, err := partOf(raw, f.scope)
		if err == nil {
			err = overlay(&st, part)
		}
		if err != nil {
			if !m.ReadOnly {
				keepCorrupt(f.path)
			}
			missing = true
			continue
		}
		versions = append(versions, schemaOf(part))
	}
	if len(versions) > 0 {
		st.SchemaVersion = slices.Min(versions)
	} else {
		st.SchemaVersion = currentSchema
	}
	if st.Extensions == nil {
		st.Extensions = DefaultState().Extensions
	}
	normalizeState(&st)
	// Accounts from before usernames: theirs comes from the name (the list
	// is rewritten atomically below; until then every load derives the
	// same, so a crash in between changes nothing).
	if fillUsernames(af.Profiles) {
		missing = true
	}
	st.Profiles, st.ActiveProfileID = af.Profiles, af.Active
	m.state = st
	m.legacy = false
	m.backup = af.Backup
	if missing && !m.ReadOnly {
		_ = m.saveLocked()
	}
	return true
}

// saveAccountsLocked writes this PC's file, the active account's and the
// account list (each only when it changed).
func (m *Manager) saveAccountsLocked() error {
	mach, err := marshalPart(m.state, ScopeMachine)
	if err != nil {
		return err
	}
	acc, err := marshalPart(m.state, ScopeAccount)
	if err != nil {
		return err
	}
	list, err := json.MarshalIndent(accountsFile{Version: accountsVersion, Active: m.state.ActiveProfileID, Profiles: m.state.Profiles, Backup: m.backup}, "", "  ")
	if err != nil {
		return err
	}
	return errors.Join(
		m.writeIfChanged(m.accountStatePath(m.state.ActiveProfileID), acc),
		m.writeIfChanged(m.StatePath, mach),
		m.writeIfChanged(m.accountsPath(), list),
	)
}

// reconcileLocked keeps an Update from doing what only the account
// methods may: an Update never switches the active account (its data would
// land in the other one) and never removes an account. Replacing the active
// account by a new ID renames its folder (as tests set up their accounts);
// new accounts get their folder when they are first saved or switched to.
func (m *Manager) reconcileLocked(before State) {
	st := &m.state
	has := func(list []LocalProfile, id string) bool {
		return slices.ContainsFunc(list, func(p LocalProfile) bool { return p.ID == id })
	}
	// Accounts with an ID that can't name a folder (or twice the same) go.
	seen := map[string]bool{}
	st.Profiles = slices.DeleteFunc(slices.Clone(st.Profiles), func(p LocalProfile) bool {
		bad := !ValidAccountID(p.ID) || seen[p.ID]
		seen[p.ID] = true
		return bad
	})
	renamedFrom := ""
	if st.ActiveProfileID != before.ActiveProfileID {
		to := st.ActiveProfileID
		ok := !m.ReadOnly && has(st.Profiles, to) && !has(st.Profiles, before.ActiveProfileID)
		if ok {
			if _, err := os.Stat(m.AccountDirOf(to)); err == nil {
				ok = false
			}
		}
		if ok {
			if _, err := os.Stat(m.AccountDirOf(before.ActiveProfileID)); err == nil {
				ok = os.Rename(m.AccountDirOf(before.ActiveProfileID), m.AccountDirOf(to)) == nil
			}
		}
		if ok {
			renamedFrom = before.ActiveProfileID
			delete(m.written, m.accountStatePath(before.ActiveProfileID))
		} else {
			st.ActiveProfileID = before.ActiveProfileID
		}
	}
	for _, p := range before.Profiles {
		if p.ID != renamedFrom && !has(st.Profiles, p.ID) {
			st.Profiles = append(st.Profiles, p)
		}
	}
	if !has(st.Profiles, st.ActiveProfileID) {
		// Only possible when the active account had a bad ID.
		st.Profiles = append(st.Profiles, before.Profiles...)
		st.ActiveProfileID = before.ActiveProfileID
	}
	fillUsernames(st.Profiles)
}

/* ---------- Account operations ---------- */

var (
	ErrLegacyLayout   = errors.New("accounts unavailable: the data is still in the single-state layout")
	ErrNoSuchAccount  = errors.New("no such account")
	ErrActiveAccount  = errors.New("the active account can't be removed")
	ErrReadOnlyStore  = errors.New("read-only state")
	ErrAccountExists  = errors.New("an account with this ID exists")
	errBadAccountName = errors.New("bad account ID")
)

func (m *Manager) accountOpsAllowedLocked() error {
	if m.ReadOnly {
		return ErrReadOnlyStore
	}
	if m.legacy {
		return ErrLegacyLayout
	}
	return nil
}

// CreateAccount adds an account (it doesn't switch to it). copyPrefs gives
// it the active account's preferences (settings, subtitle style, HDR
// look); otherwise it starts from the defaults. Its records (servers,
// history, favourites, pins, folders) start empty either way. An empty or
// unusable p.ID gets a new one; the account is returned as saved.
func (m *Manager) CreateAccount(p LocalProfile, copyPrefs bool) (LocalProfile, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.accountOpsAllowedLocked(); err != nil {
		return p, err
	}
	if !ValidAccountID(p.ID) {
		p.ID = NewAccountID()
	}
	if p.Username == "" {
		p.Username = UsernameFromName(p.Name)
	}
	for _, x := range m.state.Profiles {
		if x.ID == p.ID {
			return p, ErrAccountExists
		}
	}
	if _, err := os.Stat(m.AccountDirOf(p.ID)); err == nil {
		// A folder left behind by an account removed earlier.
		if err := os.RemoveAll(m.AccountDirOf(p.ID)); err != nil {
			return p, err
		}
	}
	fresh := DefaultState()
	if copyPrefs {
		fresh.Settings = m.state.Settings
		fresh.DefaultSubtitleStyle = m.state.DefaultSubtitleStyle
		fresh.DefaultHdrMap = m.state.DefaultHdrMap
	}
	acc, err := marshalPart(fresh, ScopeAccount)
	if err != nil {
		return p, err
	}
	if err := writeFileAtomic(m.accountStatePath(p.ID), acc); err != nil {
		return p, err
	}
	m.state.Profiles = append(slices.Clone(m.state.Profiles), p)
	return p, m.saveLocked()
}

// SwitchAccount makes another account the active one: the current one is
// saved first, then the other's data replaces it (this PC's part stays).
func (m *Manager) SwitchAccount(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.accountOpsAllowedLocked(); err != nil {
		return err
	}
	if id == m.state.ActiveProfileID {
		return nil
	}
	if !slices.ContainsFunc(m.state.Profiles, func(p LocalProfile) bool { return p.ID == id }) {
		return ErrNoSuchAccount
	}
	if err := m.saveLocked(); err != nil {
		return err
	}
	list, err := json.MarshalIndent(accountsFile{Version: accountsVersion, Active: id, Profiles: m.state.Profiles, Backup: m.backup}, "", "  ")
	if err != nil {
		return err
	}
	if err := m.writeIfChanged(m.accountsPath(), list); err != nil {
		return err
	}
	if !m.loadAccountsLocked() {
		return ErrLegacyLayout
	}
	return nil
}

// RemoveAccount deletes an account that isn't active, with its folder.
func (m *Manager) RemoveAccount(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.accountOpsAllowedLocked(); err != nil {
		return err
	}
	if id == m.state.ActiveProfileID {
		return ErrActiveAccount
	}
	i := slices.IndexFunc(m.state.Profiles, func(p LocalProfile) bool { return p.ID == id })
	if i < 0 {
		return ErrNoSuchAccount
	}
	m.state.Profiles = slices.Delete(slices.Clone(m.state.Profiles), i, i+1)
	// The list first: a crash leaves an unused folder, never an account
	// without its data.
	if err := m.saveLocked(); err != nil {
		return err
	}
	if !ValidAccountID(id) || strings.ContainsAny(id, `/\.`) {
		return errBadAccountName
	}
	delete(m.written, m.accountStatePath(id))
	return os.RemoveAll(m.AccountDirOf(id))
}

// AccountFileOf reads another account's saved state (its account part over
// the defaults), e.g. to look at it without switching.
func (m *Manager) AccountFileOf(id string) (State, error) {
	st := DefaultState()
	raw, err := os.ReadFile(m.accountStatePath(id))
	if err != nil {
		return st, err
	}
	part, err := partOf(raw, ScopeAccount)
	if err != nil {
		return st, err
	}
	return st, overlay(&st, part)
}
