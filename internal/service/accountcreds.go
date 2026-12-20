package service

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/chacha20poly1305"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// The 账户密码 (optional, cloud accounts only): an account with one carries
// its servers' logins (user names and passwords) in its sync file,
// encrypted on the PC with a key derived from it; one without never syncs
// logins (its servers show 需要登录 on other PCs):
//
//   - the key: Argon2id(账户密码, salt) → 32 bytes; the salt, the Argon2
//     parameters and a check value (a known text sealed with the key) sit in
//     the file's "logins" header, so a wrong password is told apart cleanly;
//   - every login is sealed with XChaCha20-Poly1305 under its server's
//     identity (the additional data), with a nonce derived from the key, the
//     identity and the login (synthetic, so the same login gives the same
//     ciphertext and the merge sees no change);
//   - the file holds the header and the ciphertexts only: never the
//     password, the key or a login in the clear. Each PC keeps the key (not
//     the password) in its account folder (sync/logins.json), as it keeps
//     the servers' passwords themselves; a new PC asks for the password once.
//
// Removing the password on one PC removes the header and the logins from
// the file, and the other PCs forget their key at their next sync (keeping
// their own logins). A changed password (a new salt and key, the logins
// sealed again) makes the other PCs' keys fail the check: they forget it
// and ask for the new one. Accounts that had 同步登录信息 on (its 同步密码)
// use exactly this header, so that password is now the 账户密码.

const (
	loginsSection  = "logins"
	loginCheckText = "myplayergo-logins-v1"
	loginKDF       = "argon2id"
	loginMinPass   = 6
)

// loginKDFParams are the Argon2id costs of a new 账户密码 (tests lower them).
var loginKDFParams = struct {
	Time, Memory uint32
	Threads      uint8
}{3, 64 * 1024, 4}

// ErrLoginPass: the 账户密码 does not open the account's logins.
var ErrLoginPass = errors.New("wrong account password")

// loginHeader is the account file's "logins": how its key is derived and
// a check value.
type loginHeader struct {
	KDF     string `json:"kdf"`
	Salt    string `json:"salt"`
	Time    uint32 `json:"t"`
	Memory  uint32 `json:"m"`
	Threads uint8  `json:"p"`
	Check   string `json:"check"`
}

// loginKeyFile is this PC's side, in the account's folder.
type loginKeyFile struct {
	Header *loginHeader `json:"header,omitempty"`
	Key    string       `json:"key,omitempty"`
	// Seen: the header was in the account's file once (so its absence
	// means another PC turned the logins off).
	Seen bool `json:"seen,omitempty"`
	// Drop: the password was removed here; the next sync removes the
	// header and the logins from the file.
	Drop bool `json:"drop,omitempty"`
	// Replace: a new password was set here; the next sync writes its header
	// and this PC's logins over the old ones.
	Replace bool `json:"replace,omitempty"`
}

// loginKeys are the keys derived from the 账户密码's key.
type loginKeys struct {
	header *loginHeader
	enc    []byte
	nonce  []byte
}

func subKey(master []byte, label string) []byte {
	m := hmac.New(sha256.New, master)
	m.Write([]byte(label))
	return m.Sum(nil)
}

func newLoginKeys(h *loginHeader, master []byte) *loginKeys {
	return &loginKeys{header: h, enc: subKey(master, "myplayergo-logins-enc"), nonce: subKey(master, "myplayergo-logins-nonce")}
}

// deriveLoginKey runs Argon2id with the header's parameters (bounded, as a
// file someone else wrote names them).
func deriveLoginKey(h *loginHeader, pass string) ([]byte, error) {
	salt, err := base64.RawStdEncoding.DecodeString(h.Salt)
	if err != nil || h.KDF != loginKDF || len(salt) < 16 || len(salt) > 64 || h.Time < 1 || h.Time > 10 || h.Memory < 8*1024 || h.Memory > 1024*1024 || h.Threads < 1 || h.Threads > 16 {
		return nil, errors.New(i18n.T("svc.err.loginsHeaderBad"))
	}
	return argon2.IDKey([]byte(pass), salt, h.Time, h.Memory, h.Threads, 32), nil
}

// newLoginHeader starts the logins of an account: a new salt, the check.
func newLoginHeader(pass string) (*loginHeader, []byte, error) {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, nil, err
	}
	p := loginKDFParams
	h := &loginHeader{KDF: loginKDF, Salt: base64.RawStdEncoding.EncodeToString(salt), Time: p.Time, Memory: p.Memory, Threads: p.Threads}
	master, err := deriveLoginKey(h, pass)
	if err != nil {
		return nil, nil, err
	}
	k := newLoginKeys(h, master)
	aead, err := chacha20poly1305.NewX(k.enc)
	if err != nil {
		return nil, nil, err
	}
	nonce := make([]byte, chacha20poly1305.NonceSizeX)
	if _, err := rand.Read(nonce); err != nil {
		return nil, nil, err
	}
	h.Check = base64.RawStdEncoding.EncodeToString(append(nonce, aead.Seal(nil, nonce, []byte(loginCheckText), []byte("check"))...))
	return h, master, nil
}

// opens reports whether master is the key of h.
func (h *loginHeader) opens(master []byte) bool {
	raw, err := base64.RawStdEncoding.DecodeString(h.Check)
	if err != nil || len(raw) < chacha20poly1305.NonceSizeX {
		return false
	}
	aead, err := chacha20poly1305.NewX(newLoginKeys(h, master).enc)
	if err != nil {
		return false
	}
	plain, err := aead.Open(nil, raw[:chacha20poly1305.NonceSizeX], raw[chacha20poly1305.NonceSizeX:], []byte("check"))
	return err == nil && string(plain) == loginCheckText
}

func (h *loginHeader) same(o *loginHeader) bool {
	return h != nil && o != nil && *h == *o
}

// syncLogin is a server's login as sealed in the file.
type syncLogin struct {
	User     string `json:"u,omitempty"`
	Password string `json:"p,omitempty"`
	// An SFTP private key (or its file's path) and its passphrase.
	Key           string `json:"k,omitempty"`
	KeyPassphrase string `json:"kp,omitempty"`
}

func (k *loginKeys) seal(identity string, l syncLogin) (json.RawMessage, error) {
	plain, err := json.Marshal(l)
	if err != nil {
		return nil, err
	}
	aead, err := chacha20poly1305.NewX(k.enc)
	if err != nil {
		return nil, err
	}
	m := hmac.New(sha256.New, k.nonce)
	m.Write([]byte(identity))
	m.Write([]byte{0})
	m.Write(plain)
	nonce := m.Sum(nil)[:chacha20poly1305.NonceSizeX]
	out := append(nonce, aead.Seal(nil, nonce, plain, []byte("login|"+identity))...)
	return json.Marshal(base64.RawStdEncoding.EncodeToString(out))
}

func (k *loginKeys) open(identity string, v json.RawMessage) (syncLogin, error) {
	var s string
	var l syncLogin
	if err := json.Unmarshal(v, &s); err != nil {
		return l, err
	}
	raw, err := base64.RawStdEncoding.DecodeString(s)
	if err != nil || len(raw) < chacha20poly1305.NonceSizeX {
		return l, errors.New("bad login")
	}
	aead, err := chacha20poly1305.NewX(k.enc)
	if err != nil {
		return l, err
	}
	plain, err := aead.Open(nil, raw[:chacha20poly1305.NonceSizeX], raw[chacha20poly1305.NonceSizeX:], []byte("login|"+identity))
	if err != nil {
		return l, err
	}
	return l, json.Unmarshal(plain, &l)
}

/* ---------- This PC's key ---------- */

func (a *AppAPI) loginKeyPath() string { return loginKeyPathOf(a.store.AccountDir()) }

// loginKeyPathOf is an account's key file.
func loginKeyPathOf(accountDir string) string {
	return filepath.Join(accountDir, "sync", "logins.json")
}

func (a *AppAPI) readLoginKeyFile() loginKeyFile {
	var f loginKeyFile
	if raw, err := os.ReadFile(a.loginKeyPath()); err == nil {
		_ = json.Unmarshal(raw, &f)
	}
	return f
}

func (a *AppAPI) writeLoginKeyFile(f loginKeyFile) error {
	if f.Header == nil && f.Key == "" && !f.Drop {
		err := os.Remove(a.loginKeyPath())
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	return writeJSONAtomic(a.loginKeyPath(), f)
}

// loginKeysOf turns the key file into keys (nil: none, or turned off).
func loginKeysOf(f loginKeyFile) *loginKeys {
	if f.Drop || f.Header == nil || f.Key == "" {
		return nil
	}
	master, err := base64.RawStdEncoding.DecodeString(f.Key)
	if err != nil || len(master) != 32 {
		return nil
	}
	return newLoginKeys(f.Header, master)
}

/* ---------- The section ---------- */

func collectLogins(c *syncCtx) (map[string]localItem, bool) {
	if c.logins == nil {
		return nil, false // left as the account has it
	}
	out := map[string]localItem{}
	for _, s := range c.st.Servers {
		id := serverIdentity(s)
		if id == "" || (s.Username == "" && s.Password == "" && s.PrivateKey == "" && s.KeyPassphrase == "") {
			continue
		}
		if _, dup := out[id]; dup {
			continue
		}
		v, err := c.logins.seal(id, syncLogin{User: s.Username, Password: s.Password, Key: s.PrivateKey, KeyPassphrase: s.KeyPassphrase})
		if err != nil {
			return nil, false
		}
		out[id] = localItem{V: v}
	}
	return out, true
}

func applyLogins(c *syncCtx, ch syncChanges) map[string]bool {
	if c.logins == nil {
		return nil
	}
	failed := map[string]bool{}
	set := map[string]syncLogin{}
	for k, v := range ch.Set {
		l, err := c.logins.open(k, v)
		if err != nil {
			failed[k] = true
			continue
		}
		set[k] = l
	}
	gone := map[string]bool{}
	for _, k := range ch.Del {
		gone[k] = true
	}
	_ = c.a.store.Update(func(st *store.State) {
		for i := range st.Servers {
			s := &st.Servers[i]
			id := serverIdentity(*s)
			if l, ok := set[id]; ok {
				s.Username, s.Password = l.User, l.Password
				s.PrivateKey, s.KeyPassphrase = l.Key, l.KeyPassphrase
				if s.NeedsLogin && (l.User != "" || l.Password != "" || l.Key != "") {
					s.NeedsLogin, s.Status, s.LastError = false, "idle", ""
				}
			} else if gone[id] {
				s.Username, s.Password = "", ""
				s.PrivateKey, s.KeyPassphrase = "", ""
			}
		}
	})
	c.refresh()
	return failed
}

/* ---------- The header during a sync ---------- */

// loginPlan is what a sync does with the logins.
type loginPlan struct {
	keys    *loginKeys
	header  *loginHeader // the file's header after this sync
	drop    bool         // remove the logins from the file
	replace bool         // this PC's logins replace the file's (new password)
	file    loginKeyFile // this PC's key file after the sync
}

// planLogins decides, from this PC's key file and the file's header,
// whether this sync carries logins. Callers hold the sync lock.
func planLogins(f loginKeyFile, remote *loginHeader) loginPlan {
	switch keys := loginKeysOf(f); {
	case f.Drop:
		return loginPlan{drop: true, file: loginKeyFile{}}
	case keys == nil:
		return loginPlan{header: remote, file: f}
	case f.Replace:
		f.Replace, f.Seen = false, true
		return loginPlan{keys: keys, header: f.Header, replace: true, file: f}
	case remote == nil && f.Seen:
		// Turned off on another PC.
		return loginPlan{file: loginKeyFile{}}
	case remote == nil:
		f.Seen = true
		return loginPlan{keys: keys, header: f.Header, file: f}
	case !remote.same(f.Header):
		master, _ := base64.RawStdEncoding.DecodeString(f.Key)
		if !remote.opens(master) {
			// Another password was set elsewhere: this key no longer opens it.
			return loginPlan{header: remote, file: loginKeyFile{}}
		}
		f.Header, f.Seen = remote, true
		return loginPlan{keys: newLoginKeys(remote, master), header: remote, file: f}
	default:
		f.Seen = true
		return loginPlan{keys: keys, header: remote, file: f}
	}
}

/* ---------- The account's header ---------- */

// remoteAccountHeader reads the logins header of the account's file (nil:
// none, or the account has no file yet).
func (a *AppAPI) remoteAccountHeader(prof store.LocalProfile) (*loginHeader, error) {
	fs, err := a.syncStoreOf(prof)
	if err != nil {
		return nil, err
	}
	names, err := fs.List("")
	if err != nil {
		return nil, err
	}
	sort.Strings(names)
	file, _, _ := findAccountFile(names, prof)
	if file == "" {
		return nil, nil
	}
	raw, err := fs.Get(file)
	if err != nil {
		if errors.Is(err, vfs.ErrFileNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var doc accountDoc
	if json.Unmarshal(raw, &doc) != nil || doc.Format != accountFormat {
		return nil, errors.New(i18n.T("svc.err.syncFileBad", file))
	}
	return doc.Logins, nil
}

/* ---------- Setting, changing, removing and entering it ---------- */

func checkNewPassword(pass string) error {
	if utf8.RuneCountInString(strings.TrimSpace(pass)) < loginMinPass {
		return errors.New(i18n.T("svc.err.loginsPassShort", loginMinPass))
	}
	return nil
}

// openHeader checks a password against an account's header: its key, or
// the wrong-password error.
func openHeader(h *loginHeader, pass string) ([]byte, error) {
	master, err := deriveLoginKey(h, pass)
	if err != nil {
		return nil, err
	}
	if !h.opens(master) {
		return nil, errors.New(i18n.T("svc.err.loginsPassWrong"))
	}
	return master, nil
}

// activeCloud is the active account when it is a cloud one (the password
// belongs to cloud accounts).
func (a *AppAPI) activeCloud() (store.LocalProfile, error) {
	prof, ok := a.activeProfile()
	if !ok || !prof.SyncEnabled || !hasSyncLocation(prof) || a.isInstance() {
		return prof, errors.New(i18n.T("svc.err.syncNotConfigured"))
	}
	return prof, nil
}

// AccountPasswordSet sets, changes or removes the active cloud account's
// 账户密码. Without one, next becomes it. With one, current must open it;
// then next replaces it (the logins are sealed again with the new key and
// the other PCs ask for it) or, empty, removes it (the logins leave the
// file; every PC keeps its own). A sync follows. The passwords are used
// here only: never stored, logged or sent.
func (a *AppAPI) AccountPasswordSet(current, next string) (SyncResult, error) {
	prof, err := a.activeCloud()
	if err != nil {
		return SyncResult{}, err
	}
	if next != "" {
		if err := checkNewPassword(next); err != nil {
			return SyncResult{}, err
		}
	}
	s := a.acct()
	s.mu.Lock()
	if cur, err := a.activeCloud(); err != nil || cur.ID != prof.ID {
		s.mu.Unlock() // switched to another account meanwhile
		return SyncResult{}, errors.New(i18n.T("svc.err.accountNotFound"))
	}
	remote, err := a.remoteAccountHeader(prof)
	if err != nil {
		s.mu.Unlock()
		return SyncResult{}, errors.New(i18n.T("svc.err.syncFailed", errText(err)))
	}
	var f loginKeyFile
	switch {
	case remote == nil && next == "":
		s.mu.Unlock()
		return SyncResult{}, nil
	case remote == nil:
		h, master, err := newLoginHeader(next)
		if err != nil {
			s.mu.Unlock()
			return SyncResult{}, err
		}
		f = loginKeyFile{Header: h, Key: base64.RawStdEncoding.EncodeToString(master)}
	default:
		if _, err := openHeader(remote, current); err != nil {
			s.mu.Unlock()
			return SyncResult{}, err
		}
		if next == "" {
			f = loginKeyFile{Drop: true}
		} else {
			h, master, err := newLoginHeader(next)
			if err != nil {
				s.mu.Unlock()
				return SyncResult{}, err
			}
			f = loginKeyFile{Header: h, Key: base64.RawStdEncoding.EncodeToString(master), Replace: true}
		}
	}
	// Times start fresh with the new key (its ciphertexts differ).
	if s.loaded {
		delete(s.led.Sections, loginsSection)
	}
	err = a.writeLoginKeyFile(f)
	s.mu.Unlock()
	if err != nil {
		return SyncResult{}, err
	}
	if f.Drop {
		_ = a.store.Update(func(st *store.State) {
			for i := range st.Profiles {
				if st.Profiles[i].ID == prof.ID {
					st.Profiles[i].LoginSync = false
				}
			}
		})
	}
	return a.syncAccount(prof)
}

// AccountPasswordEnter gives this PC the active account's 账户密码 (set on
// another PC): a wrong one fails with nothing saved; the right one lets the
// sync that follows sign the servers in.
func (a *AppAPI) AccountPasswordEnter(pass string) (SyncResult, error) {
	prof, err := a.activeCloud()
	if err != nil {
		return SyncResult{}, err
	}
	s := a.acct()
	s.mu.Lock()
	if cur, err := a.activeCloud(); err != nil || cur.ID != prof.ID {
		s.mu.Unlock() // switched to another account meanwhile
		return SyncResult{}, errors.New(i18n.T("svc.err.accountNotFound"))
	}
	remote, err := a.remoteAccountHeader(prof)
	if err != nil {
		s.mu.Unlock()
		return SyncResult{}, errors.New(i18n.T("svc.err.syncFailed", errText(err)))
	}
	if remote == nil {
		s.mu.Unlock()
		return a.syncAccount(prof)
	}
	master, err := openHeader(remote, pass)
	if err != nil {
		s.mu.Unlock()
		return SyncResult{}, err
	}
	if s.loaded {
		delete(s.led.Sections, loginsSection)
	}
	err = a.writeLoginKeyFile(loginKeyFile{Header: remote, Key: base64.RawStdEncoding.EncodeToString(master), Seen: true})
	s.mu.Unlock()
	if err != nil {
		return SyncResult{}, err
	}
	return a.syncAccount(prof)
}
