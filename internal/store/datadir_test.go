package store

import (
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestApplyPendingMove(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MPG_DATA_DIR", home)
	l := ResolveLayout(t.TempDir())
	write(t, filepath.Join(home, "state.json"), "v1")
	write(t, filepath.Join(home, "meta", "a.json"), "a")
	write(t, filepath.Join(home, "window-state.json"), "mygo")
	dst := filepath.Join(t.TempDir(), "MyPlayerGO")
	var total int64
	if err := CopyTree(home, dst, skipFor(l, home), func(d, tot int64) { total = tot }); err != nil {
		t.Fatal(err)
	}
	if total != 3 {
		t.Fatalf("total %d", total)
	}
	if _, err := os.Stat(filepath.Join(dst, "window-state.json")); !os.IsNotExist(err) {
		t.Fatal("home file copied")
	}
	// The app kept writing after the copy.
	write(t, filepath.Join(home, "state.json"), "v2-longer")
	write(t, filepath.Join(home, "facts.json"), "f")
	if err := l.SavePending(PendingMove{Op: "move", From: home, To: dst}); err != nil {
		t.Fatal(err)
	}
	l2, err := ApplyPending(l)
	if err != nil {
		t.Fatal(err)
	}
	if l2.DataDir != dst || read(t, filepath.Join(dst, "state.json")) != "v2-longer" || read(t, filepath.Join(dst, "facts.json")) != "f" {
		t.Fatalf("moved: %+v", l2)
	}
	if ResolveLayout(l.Root).DataDir != dst {
		t.Fatal("pointer not written")
	}
	if _, err := os.Stat(filepath.Join(home, "state.json")); !os.IsNotExist(err) {
		t.Fatal("old data kept")
	}
	if read(t, filepath.Join(home, "window-state.json")) != "mygo" {
		t.Fatal("home file deleted")
	}
	// Moving back to the default removes the pointer.
	if err := CopyTree(dst, home, nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := l2.SavePending(PendingMove{Op: "move", From: dst, To: home}); err != nil {
		t.Fatal(err)
	}
	l3, err := ApplyPending(l2)
	if err != nil || l3.DataDir != home {
		t.Fatalf("back: %+v %v", l3, err)
	}
	if _, err := os.Stat(filepath.Join(home, PointerFile)); !os.IsNotExist(err) {
		t.Fatal("pointer kept")
	}
	if _, err := os.Stat(dst); !os.IsNotExist(err) {
		t.Fatal("old folder kept")
	}
}
