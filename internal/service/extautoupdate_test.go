package service

import (
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/extcat"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
)

// An installed extension with a newer version in the catalogue updates by
// itself, but not while something plays: it waits for the player.
func TestExtensionAutoUpdateWaitsForPlayback(t *testing.T) {
	z, sum := bdjZip(t)
	entries := []extcat.Entry{{ID: extBDJ, Platform: extcat.CurrentPlatform(), Version: "1.0", Category: "interact", Size: int64(len(z)), SHA256: sum, URL: "bdj-menu-1.0.zip"}}
	srv := catalogServer(t, map[string][]byte{"bdj-menu-1.0.zip": z}, entries, nil)
	useCatalog(t, srv.URL+"/rel/extensions.json")
	oldClient, oldBusy := extClient, extAutoBusy
	extClient = srv.Client
	t.Cleanup(func() { extClient, extAutoBusy = oldClient, oldBusy })

	a := newTestAPI(t)
	a.syncExtensions()
	// Not installed: nothing to update, nothing downloaded.
	if waiting := a.extAutoUpdateOnce(false); waiting || a.extInstalled(extBDJ) {
		t.Fatal("an extension that isn't installed must not be installed by the updater")
	}
	if _, err := a.ExtensionInstall(extBDJ); err != nil {
		t.Fatal(err)
	}

	z2, sum2 := zipOf(t, map[string]string{"libbluray-j2se-1.5.2.jar": "jar2", testJVMLibRel(): "jvm"})
	entries2 := []extcat.Entry{{ID: extBDJ, Platform: extcat.CurrentPlatform(), Version: "1.1", Category: "interact", Size: int64(len(z2)), SHA256: sum2, URL: "bdj-menu-1.1.zip"}}
	srv2 := catalogServer(t, map[string][]byte{"bdj-menu-1.1.zip": z2}, entries2, nil)
	useCatalog(t, srv2.URL+"/rel/extensions.json")
	extClient = srv2.Client
	dir := mpv.BDJDir(a.store.DataDir)

	extAutoBusy = func(*AppAPI) bool { return true }
	if waiting := a.extAutoUpdateOnce(true); !waiting {
		t.Fatal("while playing, the update should wait")
	}
	if m, _ := extcat.ReadMarker(dir); m.Version != "1.0" {
		t.Fatalf("updated while playing: %+v", m)
	}

	extAutoBusy = func(*AppAPI) bool { return false }
	if waiting := a.extAutoUpdateOnce(false); waiting {
		t.Fatal("nothing plays: nothing should wait")
	}
	if m, _ := extcat.ReadMarker(dir); m.Version != "1.1" {
		t.Fatalf("not updated: %+v", m)
	}
}
