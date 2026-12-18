package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Moving the single state of earlier versions into accounts (first launch
// of a version with accounts). Nothing is lost and it can't be half done:
//
//  1. state.json is copied into a new backup-<date>-<time> folder;
//  2. accounts.tmp/ is built from copies: the active profile becomes the
//     default account with everything (servers, history, favourites, pins,
//     folders, preferences, tickets, IPTV, the sync ledger, the library
//     index, recent searches); every other profile becomes an account with
//     a copy of the preferences and no records (its cloud copy, if any,
//     comes back with its next sync; nothing is pushed into it);
//  3. accounts.tmp/ is renamed to accounts/: the commit;
//  4. state.json is rewritten with this PC's part only;
//  5. the old files (tickets/, iptv/, sync/, library-cache.json,
//     search/prefs.json) move into the backup folder.
//
// A crash before 3 leaves the old layout (redone next launch); after it,
// 4 and 5 are finished by every launch (finishAccountsMove).

// movedToAccounts are the single-state files (relative to DataDir) that an
// account now keeps, with where they go in the account's folder.
var movedToAccounts = []struct{ from, to string }{
	{"tickets", "tickets"},
	{"iptv", "iptv"},
	{filepath.Join("sync", "ledger.json"), filepath.Join("sync", "ledger.json")},
	{"library-cache.json", "library-cache.json"},
	{filepath.Join("search", "prefs.json"), filepath.Join("search", "prefs.json")},
}

// migrateToAccounts moves the single-state layout into accounts, when this
// data folder has none yet. A fresh folder just gets the default account.
func (m *Manager) migrateToAccounts() error {
	if _, ok := readAccounts(m.accountsPath()); ok {
		return m.finishAccountsMove()
	}
	root := m.accountsRoot()
	tmp := root + ".tmp"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if _, err := os.Stat(root); err == nil {
		// accounts/ without its list: not ours to trust or to delete.
		if err := os.Rename(root, root+".unknown-"+time.Now().Format("20060102-150405")); err != nil {
			return err
		}
	}

	// The old state, read (and upgraded) as before.
	legacy := &Manager{PortableRoot: m.PortableRoot, DataDir: m.DataDir, StatePath: m.StatePath, state: DefaultState(), ReadOnly: true}
	_, statErr := os.Stat(m.StatePath)
	fresh := errors.Is(statErr, os.ErrNotExist)
	if !fresh {
		legacy.loadLegacy()
	}
	st := legacy.state

	backup := ""
	if !fresh {
		backup = "backup-" + time.Now().Format("20060102-150405")
		for i := 2; ; i++ {
			if _, err := os.Stat(filepath.Join(m.DataDir, backup)); errors.Is(err, os.ErrNotExist) {
				break
			}
			backup = fmt.Sprintf("backup-%s-%d", time.Now().Format("20060102-150405"), i)
		}
		if err := copyFileSync(m.StatePath, filepath.Join(m.DataDir, backup, "state.json")); err != nil {
			return err
		}
	}

	// The accounts: profiles with IDs that can name a folder.
	profiles, active := migrateProfiles(st.Profiles, st.ActiveProfileID)
	if !fresh && !st.Settings.AccountEnabled && len(profiles) > 1 {
		// Accounts were made, then hidden: they exist now, so show them.
		st.Settings.AccountEnabled = true
	}

	defAcc, err := marshalPart(st, ScopeAccount)
	if err != nil {
		return err
	}
	prefs := DefaultState()
	prefs.Settings, prefs.DefaultSubtitleStyle, prefs.DefaultHdrMap = st.Settings, st.DefaultSubtitleStyle, st.DefaultHdrMap
	prefsAcc, err := marshalPart(prefs, ScopeAccount)
	if err != nil {
		return err
	}
	for _, p := range profiles {
		data := prefsAcc
		if p.ID == active {
			data = defAcc
		}
		if err := writeFileAtomic(filepath.Join(tmp, p.ID, "state.json"), data); err != nil {
			return err
		}
	}
	for _, f := range movedToAccounts {
		src := filepath.Join(m.DataDir, f.from)
		fi, err := os.Stat(src)
		if err != nil {
			continue
		}
		dst := filepath.Join(tmp, active, f.to)
		if fi.IsDir() {
			err = CopyTree(src, dst, nil, nil)
			if err == nil {
				err = Verify(src, dst, nil)
			}
		} else {
			err = copyFileSync(src, dst)
		}
		if err != nil {
			return err
		}
	}
	list, err := json.MarshalIndent(accountsFile{Version: accountsVersion, Active: active, Profiles: profiles, Backup: backup}, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(tmp, "accounts.json"), list); err != nil {
		return err
	}
	if err := os.Rename(tmp, root); err != nil {
		return err
	}
	// Committed: this PC's part of state.json, then the old files.
	mach, err := marshalPart(st, ScopeMachine)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(m.StatePath, mach); err != nil {
		return err
	}
	return m.finishAccountsMove()
}

// finishAccountsMove moves single-state files still in DataDir (a move
// interrupted after its commit) into the backup folder.
func (m *Manager) finishAccountsMove() error {
	af, ok := readAccounts(m.accountsPath())
	if !ok || af.Backup == "" {
		return nil
	}
	var errs []error
	for _, f := range movedToAccounts {
		src := filepath.Join(m.DataDir, f.from)
		if _, err := os.Stat(src); err != nil {
			continue
		}
		dst := filepath.Join(m.DataDir, af.Backup, f.from)
		if _, err := os.Stat(dst); err == nil {
			// Already kept: what is left is a second copy made since (by an
			// older version run on this folder); keep it beside.
			dst += ".later-" + time.Now().Format("20060102-150405")
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			errs = append(errs, err)
			continue
		}
		errs = append(errs, os.Rename(src, dst))
	}
	return errors.Join(errs...)
}

// migrateProfiles gives every profile an ID that can name its folder
// (keeping the ones that can) and returns the active one's.
func migrateProfiles(in []LocalProfile, activeID string) ([]LocalProfile, string) {
	if len(in) == 0 {
		in = DefaultState().Profiles
	}
	out := make([]LocalProfile, 0, len(in))
	seen := map[string]bool{}
	active := ""
	for i, p := range in {
		old := p.ID
		if !ValidAccountID(p.ID) || seen[p.ID] {
			p.ID = NewAccountID()
		}
		seen[p.ID] = true
		if old == activeID && active == "" {
			active = p.ID
		}
		if i == 0 && activeID == "" {
			active = p.ID
		}
		out = append(out, p)
	}
	if active == "" || !slices.ContainsFunc(out, func(p LocalProfile) bool { return p.ID == active }) {
		active = out[0].ID
	}
	return out, active
}

// copyFileSync copies a file and flushes it to disk.
func copyFileSync(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeFileAtomic(dst, data)
}
