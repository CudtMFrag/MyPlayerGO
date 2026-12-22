package winx

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestVerifyNvidiaSignature(t *testing.T) {
	// Not signed, and signed by somebody else.
	plain := filepath.Join(t.TempDir(), "a.dll")
	if err := os.WriteFile(plain, []byte("MZ"), 0o644); err != nil {
		t.Fatal(err)
	}
	edge := `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`
	for _, p := range []string{plain, plain + ".missing", edge} {
		if VerifyNvidiaSignature(p) == nil {
			t.Errorf("%s passed for NVIDIA's", p)
		}
	}
}

func TestStopProgram(t *testing.T) {
	// A copy of ping of our own: only it may be stopped.
	src, err := os.Open(filepath.Join(os.Getenv("SystemRoot"), "System32", "PING.EXE"))
	if err != nil {
		t.Skip(err)
	}
	defer src.Close()
	run := func(name string) (*exec.Cmd, string) {
		p := filepath.Join(t.TempDir(), name)
		f, err := os.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = src.Seek(0, io.SeekStart)
		_, _ = io.Copy(f, src)
		f.Close()
		c := exec.Command(p, "-n", "60", "127.0.0.1")
		if err := c.Start(); err != nil {
			t.Skip(err)
		}
		return c, p
	}
	mine, path := run("vfg-test.exe")
	other, _ := run("vfg-test.exe")
	defer func() { _ = other.Process.Kill(); _ = other.Wait() }()
	if !HasChild(os.Getpid(), "vfg-test.exe") || HasChild(os.Getpid(), "vfg-none.exe") {
		t.Error("HasChild")
	}
	if err := StopProgram(path); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { _ = mine.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		_ = mine.Process.Kill()
		t.Fatal("still running")
	}
	if !HasChild(os.Getpid(), "vfg-test.exe") {
		t.Error("another copy was stopped too")
	}
}
