package vfs

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

func TestSideFolderLocal(t *testing.T) {
	root := t.TempDir()
	show := filepath.Join(root, "Show")
	season := filepath.Join(show, "Season 1")
	os.MkdirAll(season, 0o755)
	os.WriteFile(filepath.Join(show, "tvshow.nfo"), []byte("<tvshow/>"), 0o644)
	ep := filepath.Join(season, "E01.mkv")
	os.WriteFile(ep, []byte("v"), 0o644)

	f, file, err := SideFolderOf(store.MountServer{}, ep)
	if err != nil || file != "E01.mkv" || f.Name() != "Season 1" {
		t.Fatalf("SideFolderOf: %v %q %q", err, file, f.Name())
	}
	p, ok := f.Parent()
	if !ok || p.Name() != "Show" {
		t.Fatalf("parent: %v %q", ok, p.Name())
	}
	es, err := p.List()
	if err != nil || len(es) != 2 {
		t.Fatalf("list: %v %+v", err, es)
	}
	if b, err := p.Read("tvshow.nfo"); err != nil || string(b) != "<tvshow/>" {
		t.Errorf("read: %v %q", err, b)
	}
	if _, err := p.Read("../x"); err == nil {
		t.Error("a path outside the folder was read")
	}
	// A disc folder is its own folder.
	d, file, err := SideFolderOf(store.MountServer{}, season)
	if err != nil || file != "" || d.Name() != "Season 1" {
		t.Errorf("folder item: %v %q %q", err, file, d.Name())
	}
	if _, _, err := SideFolderOf(store.MountServer{Protocol: "Jellyfin"}, "https://x/y.mkv"); err == nil {
		t.Error("a media server URL should not be readable")
	}
	s, file, err := SideFolderOf(store.MountServer{ID: "s", Protocol: "SMB"}, "smb://nas/video/TV/Show/E01.mkv")
	if err != nil || file != "E01.mkv" || s.path != "video/TV/Show" || s.Name() != "Show" {
		t.Errorf("smb: %v %q %+v", err, file, s)
	}
	if sp, ok := s.Parent(); !ok || sp.path != "video/TV" {
		t.Errorf("smb parent: %+v", sp)
	}
}
