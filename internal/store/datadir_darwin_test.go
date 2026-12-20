//go:build darwin

package store

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLayoutDarwin(t *testing.T) {
	t.Setenv("MPG_DATA_DIR", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()

	want := filepath.Join(home, "Library", "Application Support", "MyPlayerGO")
	l := ResolveLayout(root)
	if l.Home != want || l.Default != want || l.DataDir != want {
		t.Fatalf("darwin default: got %+v, want %s", l, want)
	}

	// A pointer redirects; a missing target falls back to the default.
	custom := filepath.Join(t.TempDir(), "custom-data")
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
	if l2 := ResolveLayout(root); l2.DataDir != want || l2.Missing != custom {
		t.Fatalf("missing pointer: %+v", l2)
	}

	// MPG_DATA_DIR overrides the macOS default.
	override := filepath.Join(t.TempDir(), "override")
	t.Setenv("MPG_DATA_DIR", override)
	l3 := ResolveLayout(root)
	if l3.Home != override || l3.Default != override || l3.DataDir != override {
		t.Fatalf("MPG_DATA_DIR override: %+v", l3)
	}
}
