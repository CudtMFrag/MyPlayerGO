//go:build darwin

package update

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestAppBundlePath(t *testing.T) {
	if got, ok := AppBundlePath("/Applications/MyPlayerGO.app/Contents/MacOS/MyPlayerGO"); !ok || got != "/Applications/MyPlayerGO.app" {
		t.Fatalf("got (%q, %v)", got, ok)
	}
	if _, ok := AppBundlePath("/usr/local/bin/myplayergo"); ok {
		t.Fatal("plain binary should not match .app bundle")
	}
}

func TestRunHelperReplacesAppBundle(t *testing.T) {
	tmp := t.TempDir()
	// Create existing v0.0.12 .app bundle.
	appDir := filepath.Join(tmp, "MyPlayerGO.app")
	oldBin := filepath.Join(appDir, "Contents", "MacOS", "MyPlayerGO")
	if err := os.MkdirAll(filepath.Dir(oldBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(oldBin, []byte("#!/bin/sh\necho old\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "Contents", "marker.txt"), []byte("0.0.12"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Create new v9.0.0 .app bundle and package it into a UDZO .dmg with an
	// Applications symlink, matching scripts/build-macos-app.sh.
	srcRoot := t.TempDir()
	newApp := filepath.Join(srcRoot, "MyPlayerGO.app")
	newBin := filepath.Join(newApp, "Contents", "MacOS", "MyPlayerGO")
	if err := os.MkdirAll(filepath.Dir(newBin), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newBin, []byte("#!/bin/sh\necho new\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newApp, "Contents", "marker.txt"), []byte("9.0.0"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/Applications", filepath.Join(srcRoot, "Applications")); err != nil {
		t.Fatal(err)
	}

	updDir := t.TempDir()
	archive := filepath.Join(updDir, "MyPlayerGO-9.0.0-macos-arm64.dmg")
	if out, err := exec.Command("/usr/bin/hdiutil", "create", "-volname", "MyPlayerGO", "-srcfolder", srcRoot, "-ov", "-format", "UDZO", archive).CombinedOutput(); err != nil {
		t.Fatalf("hdiutil create dmg: %v (%s)", err, string(out))
	}
	sum, err := FileSHA256(archive)
	if err != nil {
		t.Fatal(err)
	}

	// Use an exited child PID so RunHelper proceeds immediately.
	doneCmd := exec.Command("/usr/bin/true")
	if err := doneCmd.Run(); err != nil {
		t.Fatal(err)
	}
	exitedPID := doneCmd.Process.Pid

	// Wrong checksum must leave the old bundle untouched.
	code := RunHelper([]string{
		"--installer", archive,
		"--app", appDir,
		"--pid", strconv.Itoa(exitedPID),
		"--sha256", strings.Repeat("0", 64),
		"--version", "9.0.0",
		"--relaunch", "false",
	})
	if code != 4 {
		t.Fatalf("bad checksum exit code = %d, want 4", code)
	}
	if raw, _ := os.ReadFile(filepath.Join(appDir, "Contents", "marker.txt")); string(raw) != "0.0.12" {
		t.Fatalf("bundle modified on bad checksum: %q", string(raw))
	}

	// Valid checksum replaces the bundle and records Code=0 in result.json.
	code = RunHelper([]string{
		"--installer", archive,
		"--app", appDir,
		"--pid", strconv.Itoa(exitedPID),
		"--sha256", sum,
		"--version", "9.0.0",
		"--relaunch", "false",
	})
	if code != 0 {
		t.Fatalf("valid update exit code = %d, want 0", code)
	}
	if raw, _ := os.ReadFile(filepath.Join(appDir, "Contents", "marker.txt")); string(raw) != "9.0.0" {
		t.Fatalf("bundle not updated: %q", string(raw))
	}
	res, ok := ReadResult(updDir)
	if !ok || res.Code != 0 || res.Version != "9.0.0" {
		t.Fatalf("ReadResult = (%+v, %v)", res, ok)
	}
	if _, err := os.Stat(archive); !os.IsNotExist(err) {
		t.Fatal("archive should be cleaned up after successful update")
	}
}
