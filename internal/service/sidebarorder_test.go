package service

import (
	"strings"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// The sidebar order saved by the page keeps hidden items after the shown
// ones and drops items that are gone.
func TestSaveSidebarOrder(t *testing.T) {
	a := newTestAPI(t)
	_ = a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{{ID: "s1"}, {ID: "s2"}}
		s.Shortcuts = []store.FolderShortcut{{ID: "c1", Path: `D:\a`}}
		s.SidebarOrder = []string{"shortcut:c1", "server:gone"}
	})
	if err := a.SaveSidebarOrder([]string{"server:s2", "server:s1", "server:s2", "pin:none"}); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(a.store.Snapshot().SidebarOrder, ","); got != "server:s2,server:s1,shortcut:c1" {
		t.Fatalf("order: %s", got)
	}
}

// An order made on one PC reaches another in terms of that PC's own IDs,
// and the later change wins on the way back.
func TestSidebarOrderSyncsBetweenPCs(t *testing.T) {
	_, port := testDav(t)
	srvA := vfs.NormalizeServer(store.MountServer{ID: "srv-a", Name: "A", Protocol: "SMB", Host: "nas-a", Path: "m", Pinned: true})
	srvB := vfs.NormalizeServer(store.MountServer{ID: "srv-b", Name: "B", Protocol: "WebDAV", Scheme: "https", Host: "dav-b", Path: "/dav", Pinned: true})
	pc1 := newTestPC(t, "Ann", port)
	_ = pc1.a.store.Update(func(s *store.State) {
		s.Servers = []store.MountServer{srvA, srvB}
		s.Shortcuts = []store.FolderShortcut{{ID: "sc-1", Name: "Local", Path: localFile(`films`)}}
		s.Pins = []store.SidebarPin{{ID: "p-1", ServerID: "srv-a", Kind: "server", Path: "/TV", Name: "TV"}}
		s.SidebarOrder = []string{"server:srv-b", "server:srv-a", "shortcut:sc-1", "pin:p-1"}
	})
	pc1.sync(t)

	pc2 := newTestPC(t, "Ann", port)
	pc2.sync(t) // one run: servers, folders and pins are applied before the order
	st := pc2.a.store.Snapshot()
	idOf := func(name string) string {
		for _, s := range st.Servers {
			if s.Name == name {
				return s.ID
			}
		}
		return "?"
	}
	var sc, pin string
	if len(st.Shortcuts) == 1 {
		sc = st.Shortcuts[0].ID
	}
	if len(st.Pins) == 1 {
		pin = st.Pins[0].ID
	}
	want := []string{"server:" + idOf("B"), "server:" + idOf("A"), "shortcut:" + sc, "pin:" + pin}
	if got := strings.Join(st.SidebarOrder, ","); got != strings.Join(want, ",") {
		t.Fatalf("pc2 order: %s, want %s", got, strings.Join(want, ","))
	}

	// pc2 rearranges; pc1 follows.
	time.Sleep(5 * time.Millisecond)
	if err := pc2.a.SaveSidebarOrder([]string{"server:" + idOf("A"), "server:" + idOf("B"), "pin:" + pin, "shortcut:" + sc}); err != nil {
		t.Fatal(err)
	}
	pc2.sync(t)
	pc1.sync(t)
	if got := strings.Join(pc1.a.store.Snapshot().SidebarOrder, ","); got != "server:srv-a,server:srv-b,pin:p-1,shortcut:sc-1" {
		t.Fatalf("pc1 order after pc2's change: %s", got)
	}
}
