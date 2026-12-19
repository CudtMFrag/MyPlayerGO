package mpv

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileContainsAcrossReads(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "mpv.exe")
	// The marker straddles the 4 MiB read boundary.
	pad := strings.Repeat("x", 4<<20-10)
	_ = os.WriteFile(p, []byte(pad+httpDiscMarker+"tail"), 0o644)
	if !fileContains(p, []byte(httpDiscMarker)) {
		t.Fatal("marker across the boundary not found")
	}
	_ = os.WriteFile(p, []byte(pad+"Opening Blu-ray folder"), 0o644)
	if fileContains(p, []byte(httpDiscMarker)) {
		t.Fatal("partial marker matched")
	}
	if fileContains(filepath.Join(dir, "missing.exe"), []byte(httpDiscMarker)) {
		t.Fatal("missing file matched")
	}
}
