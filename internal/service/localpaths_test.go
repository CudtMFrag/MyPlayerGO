package service

import (
	"runtime"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

func TestPathFitsOS(t *testing.T) {
	cases := []struct {
		p            string
		windows, mac bool
	}{
		{`C:\Videos\film.mkv`, true, false},
		{`d:/Videos/film.mkv`, true, false},
		{`\\nas\share\film.mkv`, true, false},
		{`/Users/someone/Movies/film.mkv`, false, true},
		{`/Volumes/Disk/film.mkv`, false, true},
		{`http://host/film.mkv`, true, true},
		{`smb://host/share/film.mkv`, true, true},
		{`relative/film.mkv`, true, true},
		{``, true, true},
	}
	for _, c := range cases {
		if got := pathFitsOS(c.p, "windows"); got != c.windows {
			t.Errorf("windows %q = %v", c.p, got)
		}
		if got := pathFitsOS(c.p, "darwin"); got != c.mac {
			t.Errorf("darwin %q = %v", c.p, got)
		}
	}
}

// foreignPath is a local path of the other system.
func foreignPath() string {
	if runtime.GOOS == "windows" {
		return "/Users/someone/Movies"
	}
	return `C:\Videos`
}

func herePath() string {
	if runtime.GOOS == "windows" {
		return `C:\Videos`
	}
	return "/Users/someone/Movies"
}

func TestForeignLocalRecordsHiddenAndKept(t *testing.T) {
	a := newTestAPI(t)
	far, near := foreignPath(), herePath()
	if err := a.store.Update(func(st *store.State) {
		st.Servers = []store.MountServer{{ID: "srv1", Name: "NAS", Protocol: "SMB", Host: "nas"}}
		st.Shortcuts = []store.FolderShortcut{
			{ID: "sc-far", Name: "Far", SourceLabel: "本地", Path: far},
			{ID: "sc-near", Name: "Near", SourceLabel: "本地", Path: near},
		}
		st.Pins = []store.SidebarPin{
			{ID: "p1", Kind: "server", ServerID: "srv1", Path: "/films"},
			{ID: "p2", Kind: "shortcut", ServerID: "sc-far", Path: "/a"},
			{ID: "p3", Kind: "shortcut", ServerID: "sc-near", Path: "/b"},
		}
		st.History = []store.HistoryEntry{
			{MediaID: "h1", ServerID: "local", Path: near + "/1.mkv", PlayedAt: 5},
			{MediaID: "h2", ServerID: "local", Path: far + "/2.mkv", PlayedAt: 4},
			{MediaID: "h3", ServerID: "srv1", Path: `\\nas\share\3.mkv`, PlayedAt: 3},
			{MediaID: "h4", ServerID: "sc-far", Path: far + "/4.mkv", PlayedAt: 2},
		}
	}); err != nil {
		t.Fatal(err)
	}
	st := a.store.Snapshot()
	ids := func(n int, id func(int) string) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = id(i)
		}
		return out
	}
	vh := visibleHistory(st.History, st)
	if got := ids(len(vh), func(i int) string { return vh[i].MediaID }); len(got) != 2 || got[0] != "h1" || got[1] != "h3" {
		t.Fatalf("visible history %v, want [h1 h3] (server entries always, local only of this system)", got)
	}
	vs := visibleShortcuts(st)
	if len(vs) != 1 || vs[0].ID != "sc-near" {
		t.Fatalf("visible shortcuts %+v", vs)
	}
	vp := visiblePins(st)
	if got := ids(len(vp), func(i int) string { return vp[i].ID }); len(got) != 2 || got[0] != "p1" || got[1] != "p3" {
		t.Fatalf("visible pins %v", got)
	}

	// A page saves what it saw, changed: the hidden records come back at
	// their places, what the page removed stays removed.
	if err := a.SaveHistory([]store.HistoryEntry{vh[1]}); err != nil { // h1 removed
		t.Fatal(err)
	}
	if err := a.SaveShortcuts([]store.FolderShortcut{vs[0], {ID: "sc-new", Name: "New", SourceLabel: "本地", Path: near + "/new"}}); err != nil {
		t.Fatal(err)
	}
	if err := a.SavePins([]store.SidebarPin{vp[1], vp[0]}); err != nil { // reordered
		t.Fatal(err)
	}
	st = a.store.Snapshot()
	if got := ids(len(st.History), func(i int) string { return st.History[i].MediaID }); len(got) != 3 || got[0] != "h3" || got[1] != "h2" || got[2] != "h4" {
		t.Fatalf("stored history %v, want [h3 h2 h4]", got)
	}
	if got := ids(len(st.Shortcuts), func(i int) string { return st.Shortcuts[i].ID }); len(got) != 3 || got[0] != "sc-far" || got[1] != "sc-near" || got[2] != "sc-new" {
		t.Fatalf("stored shortcuts %v", got)
	}
	if got := ids(len(st.Pins), func(i int) string { return st.Pins[i].ID }); len(got) != 3 || got[0] != "p3" || got[1] != "p2" || got[2] != "p1" {
		t.Fatalf("stored pins %v", got)
	}

	// An empty save (clear all) keeps only what this device can't see.
	if err := a.SaveHistory(nil); err != nil {
		t.Fatal(err)
	}
	if h := a.store.Snapshot().History; len(h) != 2 || h[0].MediaID != "h2" || h[1].MediaID != "h4" {
		t.Fatalf("after clearing: %+v", h)
	}
}

// localFile is a local path of this system (tests' local files must stay
// visible here: another system's paths are hidden from the pages).
func localFile(name string) string {
	if runtime.GOOS == "windows" {
		return `D:\` + name
	}
	return "/Users/someone/" + name
}
