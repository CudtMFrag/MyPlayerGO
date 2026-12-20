//go:build !darwin

package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLayoutPortableAndInstalled(t *testing.T) {
	t.Setenv("MPG_DATA_DIR", "")
	root := t.TempDir()
	l := ResolveLayout(root)
	if l.Installed || l.DataDir != filepath.Join(root, "data") || l.Home != root {
		t.Fatalf("portable: %+v", l)
	}
	write(t, filepath.Join(root, InstalledMarker), "")
	appdata := t.TempDir()
	t.Setenv("APPDATA", appdata)
	l = ResolveLayout(root)
	if !l.Installed || l.DataDir != filepath.Join(appdata, "MyPlayerGO") {
		t.Fatalf("installed: %+v", l)
	}
	// A pointer redirects; a missing target falls back to the default.
	custom := filepath.Join(t.TempDir(), "我的数据")
	if err := os.MkdirAll(custom, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := l.writePointer(custom); err != nil {
		t.Fatal(err)
	}
	if l2 := ResolveLayout(root); l2.DataDir != custom {
		t.Fatalf("pointer: %+v", l2)
	}
	os.RemoveAll(custom)
	if l2 := ResolveLayout(root); l2.DataDir != l.Default || l2.Missing != custom {
		t.Fatalf("missing pointer: %+v", l2)
	}
}
