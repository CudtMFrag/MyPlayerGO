package service

import (
	"runtime"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// Records that point at a device's own files — history of local files,
// local folder shortcuts and their sidebar pins — sync with the account,
// so they can come from a device of another system whose paths this one
// can't open (C:\… on a Mac, /Users/… on Windows). They stay in the
// account and keep syncing; the pages just don't get them here, and a
// page saving its whole list puts them back where they were.

// localPathHere says whether this system can open a local path.
func localPathHere(p string) bool { return pathFitsOS(p, runtime.GOOS) }

// pathFitsOS says whether a local path is one of goos's: a drive or UNC
// path on Windows, an absolute slash path elsewhere. Anything else (a
// relative path, a URL) is left alone.
func pathFitsOS(p, goos string) bool {
	p = strings.TrimSpace(p)
	if p == "" || strings.Contains(p, "://") {
		return true
	}
	win := len(p) >= 2 && p[1] == ':' && isASCIILetter(p[0]) || strings.HasPrefix(p, `\\`)
	if goos == "windows" {
		return win || !strings.HasPrefix(p, "/")
	}
	return !win
}

func isASCIILetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// historyHere says whether a history entry can be opened on this device:
// entries of a server always (the app reaches the server itself), entries
// of local files when their path is this system's.
func historyHere(h store.HistoryEntry, servers map[string]bool) bool {
	return servers[h.ServerID] || localPathHere(h.Path)
}

func serverIDs(st store.State) map[string]bool {
	m := make(map[string]bool, len(st.Servers))
	for _, s := range st.Servers {
		m[s.ID] = true
	}
	return m
}

// hiddenShortcuts are the shortcut IDs whose folder this system can't open.
func hiddenShortcuts(st store.State) map[string]bool {
	m := map[string]bool{}
	for _, sc := range st.Shortcuts {
		if !localPathHere(sc.Path) {
			m[sc.ID] = true
		}
	}
	return m
}

func pinHere(p store.SidebarPin, hidden map[string]bool) bool {
	return p.Kind != "shortcut" || !hidden[p.ServerID]
}

// keep returns the items of list that pass, as a new slice (never nil).
func keep[T any](list []T, pass func(T) bool) []T {
	out := make([]T, 0, len(list))
	for _, x := range list {
		if pass(x) {
			out = append(out, x)
		}
	}
	return out
}

// visibleHistory is the history the pages get on this device.
func visibleHistory(hist []store.HistoryEntry, st store.State) []store.HistoryEntry {
	servers := serverIDs(st)
	return keep(hist, func(h store.HistoryEntry) bool { return historyHere(h, servers) })
}

func visibleShortcuts(st store.State) []store.FolderShortcut {
	return keep(st.Shortcuts, func(sc store.FolderShortcut) bool { return localPathHere(sc.Path) })
}

func visiblePins(st store.State) []store.SidebarPin {
	hidden := hiddenShortcuts(st)
	return keep(st.Pins, func(p store.SidebarPin) bool { return pinHere(p, hidden) })
}

// withHidden puts the items of old that the page never saw (hidden) back
// into what the page saved, each at its old position as far as possible,
// unless the page's list has an item of the same key.
func withHidden[T any](saved, old []T, hidden func(T) bool, key func(T) string) []T {
	have := make(map[string]bool, len(saved))
	for _, x := range saved {
		have[key(x)] = true
	}
	out := make([]T, 0, len(saved)+len(old))
	out = append(out, saved...)
	for i, x := range old {
		if !hidden(x) || have[key(x)] {
			continue
		}
		at := min(i, len(out))
		out = append(out, x)
		copy(out[at+1:], out[at:len(out)-1])
		out[at] = x
	}
	return out
}

// broadcastHistory tells the pages the history changed (what they may see
// of it), and the watched files with it.
func broadcastHistory(a *AppAPI, hist []store.HistoryEntry) {
	st := a.store.Snapshot()
	HistoryUpdatedEvent.Broadcast(visibleHistory(hist, st))
	WatchedUpdatedEvent.Broadcast(st.Watched)
}
