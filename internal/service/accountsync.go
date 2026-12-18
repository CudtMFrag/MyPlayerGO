package service

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// The account's sync file and its merge.
//
// Every synced thing is an item with a key that means the same on every
// PC (a server's address, not its local ID), a value and a time: the last
// change wins, item by item. A removal is kept as a tombstone (time, no
// value) so it can win over an older copy elsewhere. Times come from the
// ledger (data/sync/ledger.json), which notes when this PC's items change;
// items already here when the ledger began have time 0 (unknown), so on
// a PC that joins an account the account's copy wins over its defaults.

const (
	accountFormat  = "myplayergo-account"
	accountVersion = 2
	// tombstoneKeep: removals older than this are forgotten.
	tombstoneKeep = 180 * 24 * time.Hour
	// syncHistoryMax matches the history's own limit (store.UpsertHistory).
	syncHistoryMax = 100
)

// syncRec is one item: its value, when it last changed, or its removal.
type syncRec struct {
	T   int64           `json:"t"`
	Del bool            `json:"del,omitempty"`
	V   json.RawMessage `json:"v,omitempty"`
}

type syncSection map[string]syncRec

// accountDoc is the account's file in the sync folder.
type accountDoc struct {
	Format  string `json:"format"`
	Version int    `json:"version"`
	ID      string `json:"id"`
	// Username is the account's 用户名 (absent in files of earlier
	// versions: the file name's part then).
	Username  string `json:"username,omitempty"`
	UpdatedAt int64  `json:"updatedAt"`
	// Profile is the display name, avatar and signature (syncProfileRec).
	Profile  syncRec                `json:"profile"`
	Sections map[string]syncSection `json:"sections"`
	// Logins: how the "logins" section's key is derived (同步登录信息,
	// accountcreds.go); absent when the account doesn't sync logins.
	Logins *loginHeader `json:"logins,omitempty"`
}

// pickRec is the merge of one item: the later change wins; on a tie the
// account's copy (remote) does, so a PC never pushes unknown-age data
// over what the account already has.
func pickRec(local syncRec, hasLocal bool, remote syncRec, hasRemote bool) syncRec {
	switch {
	case !hasRemote:
		return local
	case !hasLocal:
		return remote
	case local.T > remote.T:
		return local
	}
	return remote
}

// mergeSection merges one section item by item.
func mergeSection(local, remote syncSection) syncSection {
	out := syncSection{}
	for k, l := range local {
		r, ok := remote[k]
		out[k] = pickRec(l, true, r, ok)
	}
	for k, r := range remote {
		if _, ok := local[k]; !ok {
			out[k] = r
		}
	}
	return out
}

// pruneSection drops tombstones older than tombstoneKeep and keeps only the
// newest syncHistoryMax live items of the history.
func pruneSection(name string, s syncSection, now int64) {
	for k, r := range s {
		if r.Del && now-r.T > tombstoneKeep.Milliseconds() {
			delete(s, k)
		}
	}
	if name != "history" {
		return
	}
	var live []string
	for k, r := range s {
		if !r.Del {
			live = append(live, k)
		}
	}
	if len(live) <= syncHistoryMax {
		return
	}
	sort.Slice(live, func(i, j int) bool {
		if s[live[i]].T != s[live[j]].T {
			return s[live[i]].T > s[live[j]].T
		}
		return live[i] < live[j]
	})
	for _, k := range live[syncHistoryMax:] {
		delete(s, k)
	}
}

// canonical re-encodes JSON with sorted object keys, so equal values hash
// alike whichever PC wrote them.
func canonical(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 {
		return raw
	}
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return raw
	}
	b, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return b
}

func hashValue(raw json.RawMessage) string {
	sum := sha1.Sum(canonical(raw))
	return hex.EncodeToString(sum[:12])
}

// localItem is one of this PC's items as a section collects it: its value
// and its own time when it has one (a history entry's PlayedAt).
type localItem struct {
	V json.RawMessage
	N int64
}

// ledgerRec is what the ledger remembers of an item: a hash of its value,
// when it changed, or its removal.
type ledgerRec struct {
	H   string `json:"h,omitempty"`
	T   int64  `json:"t"`
	Del bool   `json:"del,omitempty"`
}

type syncLedger struct {
	Version  int                             `json:"version"`
	Sections map[string]map[string]ledgerRec `json:"sections"`
}

func loadLedger(path string) (syncLedger, bool) {
	l := syncLedger{Version: 1, Sections: map[string]map[string]ledgerRec{}}
	raw, err := os.ReadFile(path)
	if err != nil {
		return l, false
	}
	if json.Unmarshal(raw, &l) != nil || l.Sections == nil {
		return syncLedger{Version: 1, Sections: map[string]map[string]ledgerRec{}}, false
	}
	return l, true
}

func (l *syncLedger) save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(l)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// observe brings one section of the ledger up to date with this PC's items
// and reports whether anything changed. A new or changed item gets its own
// time if it has one, else now; one that disappeared becomes a tombstone,
// unless vanishOK says it just fell off (the history's oldest entries).
// The first look at a section (fresh) dates what is there with its own
// time or 0.
func (l *syncLedger) observe(name string, items map[string]localItem, now int64, vanishOK func(key string, rec ledgerRec) bool) bool {
	sec, seen := l.Sections[name]
	if !seen {
		sec = map[string]ledgerRec{}
		l.Sections[name] = sec
	}
	changed := !seen
	for k, it := range items {
		h := hashValue(it.V)
		prev, ok := sec[k]
		if ok && !prev.Del && prev.H == h {
			continue
		}
		t := it.N
		if seen {
			if t <= 0 {
				t = now
			}
			if ok && t <= prev.T {
				t = prev.T + 1
			}
		}
		sec[k] = ledgerRec{H: h, T: t}
		changed = true
	}
	for k, prev := range sec {
		if _, ok := items[k]; ok || prev.Del {
			continue
		}
		if vanishOK != nil && vanishOK(k, prev) {
			delete(sec, k)
		} else {
			sec[k] = ledgerRec{T: max(now, prev.T+1), Del: true}
		}
		changed = true
	}
	return changed
}

// localSection is this PC's side of a section for the merge: the ledger's
// times with the items' values.
func (l *syncLedger) localSection(name string, items map[string]localItem) syncSection {
	out := syncSection{}
	for k, r := range l.Sections[name] {
		if r.Del {
			out[k] = syncRec{T: r.T, Del: true}
		} else if it, ok := items[k]; ok {
			out[k] = syncRec{T: r.T, V: canonical(it.V)}
		}
	}
	return out
}

// record notes the merged result of an item as this PC's state.
func (l *syncLedger) record(name, key string, r syncRec) {
	sec := l.Sections[name]
	if sec == nil {
		sec = map[string]ledgerRec{}
		l.Sections[name] = sec
	}
	if r.Del {
		sec[key] = ledgerRec{T: r.T, Del: true}
	} else {
		sec[key] = ledgerRec{H: hashValue(r.V), T: r.T}
	}
}

// syncChanges is what applying a merged section to this PC means: values
// to set and keys to remove.
type syncChanges struct {
	Set map[string]json.RawMessage
	Del []string
}

func (c syncChanges) empty() bool { return len(c.Set) == 0 && len(c.Del) == 0 }

// diffSection compares the merged section with this PC's side.
func diffSection(local, merged syncSection) syncChanges {
	c := syncChanges{Set: map[string]json.RawMessage{}}
	for k, m := range merged {
		l, ok := local[k]
		switch {
		case m.Del:
			if ok && !l.Del {
				c.Del = append(c.Del, k)
			}
		case !ok || l.Del || hashValue(l.V) != hashValue(m.V):
			c.Set[k] = m.V
		}
	}
	// Items that fell out of the merge (the history's oldest) are left to
	// the section's own limit.
	sort.Strings(c.Del)
	return c
}

// sameSections reports whether two documents carry the same items.
func sameSections(a, b accountDoc) bool {
	ja, _ := json.Marshal(struct {
		P syncRec
		S map[string]syncSection
		L *loginHeader
	}{a.Profile, a.Sections, a.Logins})
	jb, _ := json.Marshal(struct {
		P syncRec
		S map[string]syncSection
		L *loginHeader
	}{b.Profile, b.Sections, b.Logins})
	return hashValue(ja) == hashValue(jb)
}
