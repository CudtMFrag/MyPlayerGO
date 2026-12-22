package service

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/iptv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// What an account syncs, section by section: how this PC's items are
// collected (with keys that mean the same on every PC) and how merged ones
// are applied here. Never synced: passwords, user names, tokens and keys,
// and everything that can be rebuilt (library index, scraped data other
// than the user's own corrections, thumbnails, search and skip indexes).

type syncSectionDef struct {
	name string
	// collect lists this PC's items; ok false: not available now (the
	// section is then left as the account has it).
	collect func(c *syncCtx) (items map[string]localItem, ok bool)
	// vanishOK tells an item that left this PC without being removed (it
	// fell off a list's limit) from a removal.
	vanishOK func(c *syncCtx, items map[string]localItem) func(key string, rec ledgerRec) bool
	// apply sets and removes merged items here, returning the keys that
	// could not be applied now (tried again next time).
	apply func(c *syncCtx, ch syncChanges) (failed map[string]bool)
}

// syncSections run in this order: servers and folders first, as the other
// sections name them.
var syncSections = []syncSectionDef{
	{name: "servers", collect: collectServers, apply: applyServers},
	{name: loginsSection, collect: collectLogins, apply: applyLogins},
	{name: "shortcuts", collect: collectShortcuts, apply: applyShortcuts},
	{name: "history", collect: collectHistory, vanishOK: historyVanishOK, apply: applyHistory},
	{name: "favorites", collect: collectFavorites, apply: applyFavorites},
	{name: "watched", collect: collectWatched, apply: applyWatched},
	{name: "pins", collect: collectPins, apply: applyPins},
	{name: "settings", collect: collectSettings, apply: applySettings},
	{name: "tickets", collect: collectTickets, apply: applyTickets},
	{name: "iptv", collect: collectIptv, apply: applyIptv},
	{name: "corrections", collect: collectCorrections, vanishOK: correctionsVanishOK, apply: applyCorrections},
	// After servers, folders and pins: it names them.
	{name: "sidebar", collect: collectSidebar, apply: applySidebar},
}

// syncCtx is one sync's view of this PC: the state and the servers' keys.
type syncCtx struct {
	a     *AppAPI
	st    store.State
	sidOf map[string]string // local server ID → server key
	idOf  map[string]string // server key → local server ID
	// Folder shortcuts likewise: local ID ↔ folder key.
	fkOf  map[string]string
	fidOf map[string]string
	// logins: the keys of 同步登录信息 (nil: logins aren't synced here).
	logins *loginKeys
}

func newSyncCtx(a *AppAPI) *syncCtx {
	c := &syncCtx{a: a, logins: loginKeysOf(a.readLoginKeyFile())}
	c.refresh()
	return c
}

func (c *syncCtx) refresh() {
	c.st = c.a.store.Snapshot()
	c.sidOf, c.idOf = map[string]string{}, map[string]string{}
	for _, s := range c.st.Servers {
		if id := serverIdentity(s); id != "" {
			c.sidOf[s.ID] = id
			if _, dup := c.idOf[id]; !dup {
				c.idOf[id] = s.ID
			}
		}
	}
	c.fkOf, c.fidOf = map[string]string{}, map[string]string{}
	for _, sc := range c.st.Shortcuts {
		if k := folderKey(sc.Path); k != "" {
			c.fkOf[sc.ID] = k
			if _, dup := c.fidOf[k]; !dup {
				c.fidOf[k] = sc.ID
			}
		}
	}
}

// serverIdentity is a server's key on every PC: protocol, host, port and
// share or path (not the local random ID). Local folders have none.
func serverIdentity(s store.MountServer) string {
	if s.Protocol == "" || s.Protocol == "本地" {
		return ""
	}
	e := vfs.EndpointOf(s)
	host := strings.ToLower(strings.Trim(strings.TrimSpace(e.Host), "[]"))
	if host == "" {
		return ""
	}
	p := strings.Trim(strings.ReplaceAll(strings.TrimSpace(e.Path), "\\", "/"), "/")
	if s.Protocol == "SMB" {
		p = strings.ToLower(p) // shares and Windows paths ignore case
	}
	return strings.ToLower(s.Protocol) + "://" + host + ":" + strconv.Itoa(e.Port) + "/" + p
}

// sidFor is the key of the server an item belongs to: a server's identity,
// or "@local" / "@url" / "@" for files that belong to no server. An ID this
// PC doesn't know (a server removed since, another PC's ID in the old sync
// file) is looked up from the item's address. ok false: unknown.
func (c *syncCtx) sidFor(serverID, path string) (string, bool) {
	switch serverID {
	case "local", "url", "":
		return "@" + serverID, true
	}
	if sid, ok := c.sidOf[serverID]; ok {
		return sid, true
	}
	if sid := c.sidByPath(path); sid != "" {
		return sid, true
	}
	return "", false
}

// sidByPath finds the server whose address starts the path (smb://host/
// share/…, a WebDAV URL, nfs://, sftp:// or ftp://…).
func (c *syncCtx) sidByPath(p string) string {
	low := strings.ToLower(p)
	best, bestLen := "", 0
	for _, s := range c.st.Servers {
		if s.Protocol != "SMB" && s.Protocol != "WebDAV" && !vfs.IsRemoteFS(s.Protocol) {
			continue
		}
		pre := strings.ToLower(strings.TrimRight(vfs.EndpointOf(s).BaseURL("WebDAV"), "/"))
		if s.Protocol == "SMB" {
			pre = strings.TrimRight("smb://"+strings.ToLower(vfs.EndpointOf(s).Host)+"/"+strings.ToLower(strings.Trim(s.Path, "/")), "/")
		} else if vfs.IsRemoteFS(s.Protocol) {
			pre = strings.ToLower(strings.TrimRight(vfs.RemoteRootAddress(s), "/"))
		}
		if pre != "" && strings.HasPrefix(low, pre+"/") && len(pre) > bestLen {
			if sid := serverIdentity(s); sid != "" {
				best, bestLen = sid, len(pre)
			}
		}
	}
	return best
}

// localID is this PC's server ID for a server key.
func (c *syncCtx) localID(sid string) (string, bool) {
	if strings.HasPrefix(sid, "@") {
		return sid[1:], true
	}
	id, ok := c.idOf[sid]
	return id, ok
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func newLocalID(prefix string, i int) string {
	return prefix + strconv.FormatInt(time.Now().UnixMilli(), 36) + "-s" + strconv.Itoa(i)
}

/* ---------- Servers: the address and name, never the login ---------- */

type syncServerRec struct {
	Name          string   `json:"name"`
	Remark        string   `json:"remark,omitempty"`
	Protocol      string   `json:"protocol"`
	Scheme        string   `json:"scheme,omitempty"`
	Host          string   `json:"host"`
	Port          int      `json:"port,omitempty"`
	Path          string   `json:"path,omitempty"`
	SkipTLSVerify bool     `json:"skipTlsVerify,omitempty"`
	UserAgent     string   `json:"userAgent,omitempty"`
	Pinned        bool     `json:"pinned,omitempty"`
	LibraryPaths  []string `json:"libraryPaths,omitempty"`
	// NFS identity and MOUNT port (not secrets).
	UID       int `json:"uid,omitempty"`
	GID       int `json:"gid,omitempty"`
	MountPort int `json:"mountPort,omitempty"`
}

func collectServers(c *syncCtx) (map[string]localItem, bool) {
	out := map[string]localItem{}
	for _, s := range c.st.Servers {
		id := serverIdentity(s)
		if id == "" {
			continue
		}
		if _, dup := out[id]; dup {
			continue
		}
		out[id] = localItem{V: mustJSON(syncServerRec{
			Name: s.Name, Remark: s.Remark, Protocol: s.Protocol, Scheme: s.Scheme, Host: s.Host, Port: s.Port, Path: s.Path,
			SkipTLSVerify: s.SkipTLSVerify, UserAgent: s.UserAgent, Pinned: s.Pinned, LibraryPaths: s.LibraryPaths,
			UID: s.UID, GID: s.GID, MountPort: s.MountPort,
		})}
	}
	return out, true
}

func applyServers(c *syncCtx, ch syncChanges) map[string]bool {
	gone := map[string]bool{}
	for _, k := range ch.Del {
		gone[k] = true
	}
	keys := make([]string, 0, len(ch.Set))
	for k := range ch.Set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	_ = c.a.store.Update(func(st *store.State) {
		out := st.Servers[:0:0]
		for _, s := range st.Servers {
			if !gone[serverIdentity(s)] {
				out = append(out, s)
			}
		}
		for i, k := range keys {
			var r syncServerRec
			if json.Unmarshal(ch.Set[k], &r) != nil {
				continue
			}
			found := false
			for j := range out {
				if serverIdentity(out[j]) != k {
					continue
				}
				s := out[j]
				s.Name, s.Remark, s.Protocol, s.Scheme, s.Host, s.Port, s.Path = r.Name, r.Remark, r.Protocol, r.Scheme, r.Host, r.Port, r.Path
				s.SkipTLSVerify, s.Pinned, s.LibraryPaths = r.SkipTLSVerify, r.Pinned, r.LibraryPaths
				s.UID, s.GID, s.MountPort = r.UID, r.GID, r.MountPort
				s.UserAgent = r.UserAgent
				s.Address = ""
				out[j] = vfs.NormalizeServer(s)
				found = true
				break
			}
			if !found {
				s := vfs.NormalizeServer(store.MountServer{
					ID: newLocalID("srv-", i), Name: r.Name, Remark: r.Remark, Protocol: r.Protocol, Scheme: r.Scheme, Host: r.Host, Port: r.Port, Path: r.Path,
					SkipTLSVerify: r.SkipTLSVerify, UserAgent: r.UserAgent, Pinned: r.Pinned, LibraryPaths: r.LibraryPaths,
					UID: r.UID, GID: r.GID, MountPort: r.MountPort,
					NeedsLogin: true, Status: "error", LastError: i18n.T("svc.err.needsLogin"),
				})
				out = append(out, s)
			}
		}
		st.Servers = out
	})
	c.refresh()
	return nil
}

/* ---------- Play history ---------- */

type syncHistoryRec struct {
	MediaID     string  `json:"mediaId"`
	Title       string  `json:"title"`
	Path        string  `json:"path"`
	Server      string  `json:"server"`
	Container   string  `json:"container,omitempty"`
	HdrFormat   string  `json:"hdrFormat,omitempty"`
	DurationSec float64 `json:"durationSec"`
	PositionSec float64 `json:"positionSec"`
	PlayedAt    int64   `json:"playedAt"`
	IsRealFile  bool    `json:"isRealFile,omitempty"`
	RemoteID    string  `json:"remoteId,omitempty"`
}

func historyRec(h store.HistoryEntry, sid string) syncHistoryRec {
	return syncHistoryRec{
		MediaID: h.MediaID, Title: h.Title, Path: h.Path, Server: sid, Container: h.Container, HdrFormat: h.HdrFormat,
		DurationSec: h.DurationSec, PositionSec: h.PositionSec, PlayedAt: h.PlayedAt, IsRealFile: h.IsRealFile, RemoteID: h.RemoteID,
	}
}

func collectHistory(c *syncCtx) (map[string]localItem, bool) {
	out := map[string]localItem{}
	for _, h := range c.st.History {
		if h.Path == "" {
			continue
		}
		sid, ok := c.sidFor(h.ServerID, h.Path)
		if !ok {
			continue
		}
		k := sid + "|" + h.Path
		if _, dup := out[k]; dup {
			continue
		}
		out[k] = localItem{V: mustJSON(historyRec(h, sid)), N: h.PlayedAt}
	}
	return out, true
}

// historyVanishOK: an entry older than everything left in a full history
// fell off its limit; it wasn't removed.
func historyVanishOK(c *syncCtx, _ map[string]localItem) func(string, ledgerRec) bool {
	if len(c.st.History) < syncHistoryMax {
		return nil
	}
	oldest := int64(0)
	for i, h := range c.st.History {
		if i == 0 || h.PlayedAt < oldest {
			oldest = h.PlayedAt
		}
	}
	return func(_ string, r ledgerRec) bool { return r.T <= oldest }
}

func applyHistory(c *syncCtx, ch syncChanges) map[string]bool {
	failed := map[string]bool{}
	gone := map[string]bool{}
	for _, k := range ch.Del {
		gone[k] = true
	}
	var hist []store.HistoryEntry
	_ = c.a.store.Update(func(st *store.State) {
		keyOf := func(h store.HistoryEntry) string {
			sid, ok := c.sidFor(h.ServerID, h.Path)
			if !ok {
				return ""
			}
			return sid + "|" + h.Path
		}
		out := make([]store.HistoryEntry, 0, len(st.History)+len(ch.Set))
		at := map[string]int{}
		for _, h := range st.History {
			k := keyOf(h)
			if k != "" && gone[k] {
				continue
			}
			if k != "" {
				at[k] = len(out)
			}
			out = append(out, h)
		}
		for k, raw := range ch.Set {
			var r syncHistoryRec
			if json.Unmarshal(raw, &r) != nil {
				continue
			}
			id, ok := c.localID(r.Server)
			if !ok {
				failed[k] = true
				continue
			}
			e := store.HistoryEntry{
				// Entries synced by earlier versions may carry a media server's token.
				MediaID: r.MediaID, Title: r.Title, Path: store.StripMediaToken(r.Path), ServerID: id, Container: r.Container, HdrFormat: r.HdrFormat,
				DurationSec: r.DurationSec, PositionSec: r.PositionSec, PlayedAt: r.PlayedAt, IsRealFile: r.IsRealFile, RemoteID: r.RemoteID,
			}
			if i, ok := at[k]; ok {
				if out[i].PlayedAt > e.PlayedAt {
					continue // played here meanwhile
				}
				out[i] = e
			} else {
				at[k] = len(out)
				out = append(out, e)
			}
		}
		sort.SliceStable(out, func(i, j int) bool { return out[i].PlayedAt > out[j].PlayedAt })
		if len(out) > syncHistoryMax {
			out = out[:syncHistoryMax]
		}
		st.History = out
		hist = out
	})
	broadcastHistory(c.a, hist)
	return failed
}

/* ---------- Favourites (media IDs come from the file's full address) ---------- */

func collectFavorites(c *syncCtx) (map[string]localItem, bool) {
	out := map[string]localItem{}
	for _, id := range c.st.FavoriteIDs {
		if id != "" {
			out[id] = localItem{V: json.RawMessage("true")}
		}
	}
	return out, true
}

func applyFavorites(c *syncCtx, ch syncChanges) map[string]bool {
	_ = c.a.store.Update(func(st *store.State) { st.FavoriteIDs = mergeIDs(st.FavoriteIDs, ch) })
	return nil
}

/* ---------- 已看 (media IDs, like the favourites) ---------- */

func collectWatched(c *syncCtx) (map[string]localItem, bool) {
	out := map[string]localItem{}
	for _, id := range c.st.Watched {
		out[id] = localItem{V: json.RawMessage("true")}
	}
	return out, true
}

func applyWatched(c *syncCtx, ch syncChanges) map[string]bool {
	_ = c.a.store.Update(func(st *store.State) { st.Watched = mergeIDs(st.Watched, ch) })
	broadcastHistory(c.a, c.a.store.Snapshot().History)
	return nil
}

// mergeIDs is a list of IDs with a sync's changes, as a new list.
func mergeIDs(list []string, ch syncChanges) []string {
	gone := map[string]bool{}
	for _, k := range ch.Del {
		gone[k] = true
	}
	add := make([]string, 0, len(ch.Set))
	for k := range ch.Set {
		add = append(add, k)
	}
	sort.Strings(add)
	out := []string{}
	have := map[string]bool{}
	for _, id := range list {
		if !gone[id] && !have[id] {
			have[id] = true
			out = append(out, id)
		}
	}
	for _, id := range add {
		if !have[id] {
			have[id] = true
			out = append(out, id)
		}
	}
	return out
}

/* ---------- Folders pinned to the sidebar (servers' folders only) ---------- */

type syncPinRec struct {
	Server string `json:"server"`
	Path   string `json:"path"`
	Name   string `json:"name"`
}

// pinOwner is the key of the server or folder shortcut a pin is in.
func (c *syncCtx) pinOwner(p store.SidebarPin) string {
	switch p.Kind {
	case "server":
		return c.sidOf[p.ServerID]
	case "shortcut":
		return c.fkOf[p.ServerID]
	}
	return ""
}

func (c *syncCtx) pinKey(p store.SidebarPin) string {
	owner := c.pinOwner(p)
	if owner == "" {
		return ""
	}
	return owner + "|" + p.Path
}

func collectPins(c *syncCtx) (map[string]localItem, bool) {
	out := map[string]localItem{}
	for _, p := range c.st.Pins {
		if k := c.pinKey(p); k != "" {
			out[k] = localItem{V: mustJSON(syncPinRec{Server: c.pinOwner(p), Path: p.Path, Name: p.Name})}
		}
	}
	return out, true
}

func applyPins(c *syncCtx, ch syncChanges) map[string]bool {
	failed := map[string]bool{}
	gone := map[string]bool{}
	for _, k := range ch.Del {
		gone[k] = true
	}
	keys := make([]string, 0, len(ch.Set))
	for k := range ch.Set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	_ = c.a.store.Update(func(st *store.State) {
		out := []store.SidebarPin{}
		for _, p := range st.Pins {
			if k := c.pinKey(p); k == "" || !gone[k] {
				out = append(out, p)
			}
		}
		for i, k := range keys {
			var r syncPinRec
			if json.Unmarshal(ch.Set[k], &r) != nil {
				continue
			}
			kind := "server"
			id, ok := c.idOf[r.Server]
			if strings.HasPrefix(r.Server, folderKeyPrefix) {
				kind = "shortcut"
				id, ok = c.fidOf[r.Server]
			}
			if !ok {
				failed[k] = true
				continue
			}
			found := false
			for j := range out {
				if c.pinKey(out[j]) == k {
					out[j].Name = r.Name
					found = true
				}
			}
			if !found {
				out = append(out, store.SidebarPin{ID: newLocalID("pin-", i), ServerID: id, Kind: kind, Path: r.Path, Name: r.Name})
			}
		}
		st.Pins = out
	})
	return failed
}

/* ---------- The sidebar's order ---------- */

// sidebarOrderKey is the section's one item: the whole order, the last
// one changed wins (two PCs' orders don't merge item by item).
const sidebarOrderKey = "order"

// sidebarSyncKey turns a local sidebar key into one that means the same
// on every PC: "srv|<server key>", "pin|<owner>|<path>", "dir|<folder key>".
func (c *syncCtx) sidebarSyncKey(st store.State, k string) string {
	kind, id, ok := strings.Cut(k, ":")
	if !ok {
		return ""
	}
	switch kind {
	case "server":
		if sid := c.sidOf[id]; sid != "" {
			return "srv|" + sid
		}
	case "pin":
		for _, p := range st.Pins {
			if p.ID == id {
				if pk := c.pinKey(p); pk != "" {
					return "pin|" + pk
				}
			}
		}
	case "shortcut":
		if fk := c.fkOf[id]; fk != "" {
			return "dir|" + fk
		}
	}
	return ""
}

func collectSidebar(c *syncCtx) (map[string]localItem, bool) {
	var keys []string
	for _, k := range c.st.SidebarOrder {
		if sk := c.sidebarSyncKey(c.st, k); sk != "" {
			keys = append(keys, sk)
		}
	}
	if len(keys) == 0 {
		return map[string]localItem{}, true // never arranged here
	}
	return map[string]localItem{sidebarOrderKey: {V: mustJSON(keys)}}, true
}

func applySidebar(c *syncCtx, ch syncChanges) map[string]bool {
	raw, ok := ch.Set[sidebarOrderKey]
	if !ok {
		return nil // a removal leaves this PC's order as it is
	}
	var keys []string
	if json.Unmarshal(raw, &keys) != nil {
		return nil
	}
	c.refresh()
	_ = c.a.store.Update(func(st *store.State) {
		local := map[string]string{} // sync key → local key
		for k := range sidebarKeys(*st) {
			if sk := c.sidebarSyncKey(*st, k); sk != "" {
				local[sk] = k
			}
		}
		var order []string
		for _, sk := range keys {
			if k, ok := local[sk]; ok {
				order = append(order, k)
			}
		}
		st.SidebarOrder = mergeSidebarOrder(*st, order)
	})
	return nil
}

/* ---------- Folder shortcuts (文件夹收藏: paths on the PCs' disks) ---------- */

type syncShortcutRec struct {
	Name        string `json:"name"`
	SourceLabel string `json:"sourceLabel,omitempty"`
	Path        string `json:"path"`
}

const folderKeyPrefix = "@folder:"

// folderKey is a folder shortcut's key: its path, case and slashes aside.
func folderKey(p string) string {
	p = strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(p), "\\", "/"), "/")
	if p == "" {
		return ""
	}
	return folderKeyPrefix + strings.ToLower(p)
}

func collectShortcuts(c *syncCtx) (map[string]localItem, bool) {
	out := map[string]localItem{}
	for _, sc := range c.st.Shortcuts {
		k := folderKey(sc.Path)
		if k == "" {
			continue
		}
		if _, dup := out[k]; dup {
			continue
		}
		out[k] = localItem{V: mustJSON(syncShortcutRec{Name: sc.Name, SourceLabel: sc.SourceLabel, Path: sc.Path})}
	}
	return out, true
}

func applyShortcuts(c *syncCtx, ch syncChanges) map[string]bool {
	gone := map[string]bool{}
	for _, k := range ch.Del {
		gone[k] = true
	}
	keys := make([]string, 0, len(ch.Set))
	for k := range ch.Set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	_ = c.a.store.Update(func(st *store.State) {
		out := []store.FolderShortcut{}
		for _, sc := range st.Shortcuts {
			if !gone[folderKey(sc.Path)] {
				out = append(out, sc)
			}
		}
		for i, k := range keys {
			var r syncShortcutRec
			if json.Unmarshal(ch.Set[k], &r) != nil || folderKey(r.Path) != k {
				continue
			}
			found := false
			for j := range out {
				if folderKey(out[j].Path) == k {
					out[j].Name, out[j].SourceLabel = r.Name, r.SourceLabel
					found = true
				}
			}
			if !found {
				out = append(out, store.FolderShortcut{ID: newLocalID("sc-", i), Name: r.Name, SourceLabel: r.SourceLabel, Path: r.Path})
			}
		}
		st.Shortcuts = out
	})
	c.refresh()
	return nil
}

/* ---------- Settings: the user's preferences only ---------- */

// syncedAppSettings are the SoftwareSettings (JSON names) that follow the
// account: the ones kept per account (store.SettingScope). Everything else
// stays on this PC: secrets (tmdbKey), what belongs to this PC (file
// association, hardware decoding, cache, fonts, folders, tray, window
// material, players, updates, the account switch).
var syncedAppSettings = store.AccountSettingKeys()

// syncedHdrSettings: the HDR look, not the display's own peak or the
// comparison tool.
var syncedHdrSettings = []string{"algorithm", "computePeak", "gamutMode", "contrastRecovery", "toneMode", "clipPeak"}

func pickFields(prefix string, v any, keys []string, out map[string]localItem) {
	f := fieldsOf(v)
	for _, k := range keys {
		raw, ok := f[k]
		if !ok {
			raw = json.RawMessage("null") // an omitted zero value
		}
		out[prefix+k] = localItem{V: raw}
	}
}

func collectSettings(c *syncCtx) (map[string]localItem, bool) {
	out := map[string]localItem{}
	pickFields("app.", c.st.Settings, syncedAppSettings, out)
	pickFields("sub.", c.st.DefaultSubtitleStyle, subtitleFields(), out)
	pickFields("hdr.", c.st.DefaultHdrMap, syncedHdrSettings, out)
	return out, true
}

// subtitleFields: the whole subtitle style follows the account.
func subtitleFields() []string {
	var out []string
	t := reflect.TypeOf(store.SubtitleStyleSettings{})
	for i := 0; i < t.NumField(); i++ {
		if name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ","); name != "" && name != "-" {
			out = append(out, name)
		}
	}
	return out
}

func applySettings(c *syncCtx, ch syncChanges) map[string]bool {
	p := settingsPatch{Settings: map[string]json.RawMessage{}, Subtitle: map[string]json.RawMessage{}, Hdr: map[string]json.RawMessage{}}
	allowed := map[string]bool{}
	for _, k := range syncedAppSettings {
		allowed["app."+k] = true
	}
	for _, k := range subtitleFields() {
		allowed["sub."+k] = true
	}
	for _, k := range syncedHdrSettings {
		allowed["hdr."+k] = true
	}
	for k, v := range ch.Set {
		if !allowed[k] {
			continue // never take a setting this version doesn't sync
		}
		group, field, _ := strings.Cut(k, ".")
		switch group {
		case "app":
			p.Settings[field] = v
		case "sub":
			p.Subtitle[field] = v
		case "hdr":
			p.Hdr[field] = v
		}
	}
	if !p.empty() {
		_ = c.a.applySettingsPatch("", p)
		c.refresh()
	}
	return nil
}

/* ---------- 观影票根 (posters travel as files beside the account's file) ---------- */

func collectTickets(c *syncCtx) (map[string]localItem, bool) {
	ts := c.a.tickets()
	ts.mu.Lock()
	list := append([]Ticket(nil), ts.list...)
	ts.mu.Unlock()
	out := map[string]localItem{}
	for _, t := range list {
		if t.ID == "" {
			continue
		}
		sid, ok := c.sidFor(t.ServerID, t.Path)
		if !ok {
			sid = ""
		}
		t.ServerID = sid
		out[t.ID] = localItem{V: mustJSON(t)}
	}
	return out, true
}

func applyTickets(c *syncCtx, ch syncChanges) map[string]bool {
	ts := c.a.tickets()
	gone := map[string]bool{}
	for _, k := range ch.Del {
		gone[k] = true
	}
	ts.mu.Lock()
	out := ts.list[:0:0]
	for _, t := range ts.list {
		if gone[t.ID] {
			for _, f := range []string{t.Poster, t.Logo} {
				if f != "" && ticketFileName.MatchString(f) {
					_ = os.Remove(filepath.Join(ts.dir, f))
				}
			}
			continue
		}
		out = append(out, t)
	}
	for k, raw := range ch.Set {
		var t Ticket
		if json.Unmarshal(raw, &t) != nil || t.ID != k {
			continue
		}
		if id, ok := c.localID(t.ServerID); ok && t.ServerID != "" {
			t.ServerID = id
		} else {
			t.ServerID = ""
		}
		if !ticketFileName.MatchString(t.Poster) {
			t.Poster = ""
		}
		if !ticketFileName.MatchString(t.Logo) {
			t.Logo = ""
		}
		found := false
		for i := range out {
			if out[i].ID == t.ID {
				out[i] = t
				found = true
			}
		}
		if !found {
			out = append(out, t)
		}
	}
	ts.list = out
	_ = ts.saveLocked()
	ts.mu.Unlock()
	c.a.ticketsChanged("")
	return nil
}

/* ---------- 电视直播: the playlists' addresses and names ---------- */

type syncIptvRec struct {
	Name         string `json:"name"`
	URL          string `json:"url"`
	EpgURL       string `json:"epgUrl,omitempty"`
	UserAgent    string `json:"userAgent,omitempty"`
	RefreshHours int    `json:"refreshHours,omitempty"`
}

// iptvSyncable: a playlist on the web whose addresses carry no login (a
// file on this PC, or an address with a password or token, stays here).
func iptvSyncable(s iptv.Source) bool {
	low := strings.ToLower(s.URL)
	if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
		return false
	}
	return !urlHasSecret(s.URL) && !urlHasSecret(s.EpgURL)
}

// urlHasSecret: user:password@ or a query parameter that looks like a
// password, token or key.
func urlHasSecret(raw string) bool {
	if raw == "" {
		return false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return true
	}
	if u.User != nil {
		return true
	}
	for k := range u.Query() {
		switch strings.ToLower(strings.NewReplacer("-", "", "_", "").Replace(k)) {
		case "password", "passwd", "pass", "pwd", "token", "accesstoken", "key", "apikey", "auth", "authorization", "secret", "sign", "signature", "sid", "session":
			return true
		}
	}
	return false
}

func iptvKey(u string) string {
	p, err := url.Parse(strings.TrimSpace(u))
	if err != nil {
		return strings.TrimSpace(u)
	}
	p.Scheme, p.Host = strings.ToLower(p.Scheme), strings.ToLower(p.Host)
	return p.String()
}

func collectIptv(c *syncCtx) (map[string]localItem, bool) {
	// Read the saved file: loading the manager (all playlists and guides)
	// only to list the sources would cost a lot.
	var st iptv.State
	if raw, err := os.ReadFile(filepath.Join(c.a.store.AccountDir(), "iptv", "iptv.json")); err == nil {
		if json.Unmarshal(raw, &st) != nil {
			return nil, false
		}
	} else if !os.IsNotExist(err) {
		return nil, false
	}
	out := map[string]localItem{}
	for _, s := range st.Sources {
		if !iptvSyncable(s) {
			continue
		}
		out[iptvKey(s.URL)] = localItem{V: mustJSON(syncIptvRec{Name: s.Name, URL: s.URL, EpgURL: s.EpgURL, UserAgent: s.UserAgent, RefreshHours: s.RefreshHours})}
	}
	return out, true
}

func applyIptv(c *syncCtx, ch syncChanges) map[string]bool {
	m := c.a.iptv()
	st := m.ExportState()
	gone := map[string]bool{}
	for _, k := range ch.Del {
		gone[k] = true
	}
	out := []iptv.Source{}
	for _, s := range st.Sources {
		if iptvSyncable(s) && gone[iptvKey(s.URL)] {
			continue
		}
		out = append(out, s)
	}
	keys := make([]string, 0, len(ch.Set))
	for k := range ch.Set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, k := range keys {
		var r syncIptvRec
		if json.Unmarshal(ch.Set[k], &r) != nil || iptvKey(r.URL) != k || !iptvSyncable(iptv.Source{URL: r.URL, EpgURL: r.EpgURL}) {
			continue
		}
		found := false
		for j := range out {
			if iptvKey(out[j].URL) == k {
				out[j].Name, out[j].EpgURL, out[j].UserAgent, out[j].RefreshHours = r.Name, r.EpgURL, r.UserAgent, r.RefreshHours
				found = true
			}
		}
		if !found {
			out = append(out, iptv.Source{ID: newLocalID("tv-", i), Name: r.Name, URL: r.URL, EpgURL: r.EpgURL, UserAgent: r.UserAgent, RefreshHours: r.RefreshHours})
		}
	}
	st.Sources = out
	m.ImportState(st)
	return nil
}

/* ---------- 修正匹配: matches the user chose or wrote ---------- */

type syncCorrectionRec struct {
	Source  string                `json:"source,omitempty"`
	Kind    string                `json:"kind,omitempty"`
	ID      int                   `json:"id,omitempty"`
	Season  int                   `json:"season,omitempty"`
	Episode int                   `json:"episode,omitempty"`
	Custom  *syncCorrectionCustom `json:"custom,omitempty"`
}

// syncCorrectionCustom is the text the user wrote (自定义信息); pictures
// they picked stay on the PC they were picked on.
type syncCorrectionCustom struct {
	Title         string `json:"title"`
	OriginalTitle string `json:"originalTitle,omitempty"`
	Year          int    `json:"year,omitempty"`
	Kind          string `json:"kind"`
	Season        int    `json:"season,omitempty"`
	Episode       int    `json:"episode,omitempty"`
	Overview      string `json:"overview,omitempty"`
}

func correctionRec(m scrape.Meta) (syncCorrectionRec, bool) {
	if m.Custom {
		return syncCorrectionRec{Custom: &syncCorrectionCustom{
			Title: m.Title, OriginalTitle: m.OriginalTitle, Year: m.Year, Kind: m.Kind, Season: m.Season, Episode: m.Episode, Overview: m.Overview,
		}}, true
	}
	if !m.Locked || m.ID <= 0 || m.Source == "nfo" {
		return syncCorrectionRec{}, false
	}
	r := syncCorrectionRec{Source: m.Source, Kind: m.Kind, ID: m.ID, Season: m.Season, Episode: m.Episode}
	if r.Kind != "tv" {
		r.Season, r.Episode = 0, 0
	}
	return r, true
}

func collectCorrections(c *syncCtx) (map[string]localItem, bool) {
	out := map[string]localItem{}
	for key, m := range c.a.meta().store.Corrections() {
		srvID, p, ok := strings.Cut(key, "|")
		if !ok || p == "" {
			continue
		}
		sid, ok := c.sidFor(srvID, p)
		if !ok {
			continue
		}
		if r, ok := correctionRec(m); ok {
			out[sid+"|"+p] = localItem{V: mustJSON(r)}
		}
	}
	return out, true
}

// correctionsVanishOK: the scraped data was cleared (设置 › 清除); the
// user didn't undo their corrections, and the account brings them back.
func correctionsVanishOK(c *syncCtx, _ map[string]localItem) func(string, ledgerRec) bool {
	if len(c.a.meta().store.Keys()) > 0 {
		return nil
	}
	return func(string, ledgerRec) bool { return true }
}

func applyCorrections(c *syncCtx, ch syncChanges) map[string]bool {
	failed := map[string]bool{}
	ms := c.a.meta()
	localKey := func(k string) (string, bool) {
		sid, p, ok := strings.Cut(k, "|")
		if !ok {
			return "", false
		}
		id, ok := c.localID(sid)
		if !ok {
			return "", false
		}
		return id + "|" + p, true
	}
	have := ms.store.Corrections()
	for _, k := range ch.Del {
		if key, ok := localKey(k); ok {
			if _, mine := have[key]; mine {
				_ = c.a.MetaForget(key)
			}
		}
	}
	// Matching by hand fetches the entry from its source: give it a minute
	// in all; what is left is tried again next time.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	keys := make([]string, 0, len(ch.Set))
	for k := range ch.Set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		var r syncCorrectionRec
		if json.Unmarshal(ch.Set[k], &r) != nil {
			continue
		}
		key, ok := localKey(k)
		if !ok || ctx.Err() != nil {
			failed[k] = true
			continue
		}
		var m scrape.Meta
		var err error
		if r.Custom != nil {
			x := r.Custom
			m, err = ms.sc.SaveCustom(ctx, key, scrape.Custom{Title: x.Title, OriginalTitle: x.OriginalTitle, Year: x.Year, Kind: x.Kind, Season: x.Season, Episode: x.Episode, Overview: x.Overview})
		} else if r.ID > 0 {
			m, err = ms.sc.Apply(ctx, key, r.Source, r.Kind, r.ID, r.Season, r.Episode)
		} else {
			continue
		}
		if err != nil {
			failed[k] = true
			continue
		}
		v := ms.view(c.a, key, m)
		MetaEvent.Broadcast(MetaChange{Key: key, Meta: &v})
	}
	return failed
}

/* ---------- The account's display name, avatar and signature ---------- */

type syncProfileRec struct {
	Name      string `json:"name"`
	Emoji     string `json:"emoji,omitempty"`
	Avatar    string `json:"avatar,omitempty"`
	Signature string `json:"signature,omitempty"`
}

func profileRec(p store.LocalProfile) syncProfileRec {
	return syncProfileRec{Name: p.Name, Emoji: p.Emoji, Avatar: p.Avatar, Signature: p.Signature}
}

func collectProfiles(c *syncCtx) map[string]localItem {
	out := map[string]localItem{}
	for _, p := range c.st.Profiles {
		out[p.ID] = localItem{V: mustJSON(profileRec(p))}
	}
	return out
}
