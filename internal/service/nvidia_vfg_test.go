package service

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/winx"
)

// folders are the names in the extensions folder.
func folders(t *testing.T, a *AppAPI) []string {
	t.Helper()
	es, _ := os.ReadDir(filepath.Join(a.store.DataDir, "extensions"))
	out := []string{}
	for _, e := range es {
		out = append(out, e.Name())
	}
	return out
}

func TestNvidiaVfxInstall(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("nvvfx/libs/a.dll")
	_, _ = w.Write(bytes.Repeat([]byte("x"), 1<<20))
	_ = zw.Close()
	sum := sha256.Sum256(buf.Bytes())

	// The server holds the second half back while stall is set.
	stall := make(chan struct{})
	half := make(chan struct{}, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := buf.Bytes()
		_, _ = w.Write(b[:len(b)/2])
		w.(http.Flusher).Flush()
		if r.URL.Path == "/stall" {
			half <- struct{}{}
			select {
			case <-stall:
			case <-r.Context().Done():
			}
			return
		}
		_, _ = w.Write(b[len(b)/2:])
	}))
	defer srv.Close()
	defer close(stall)

	oldHW, oldSrc, oldCheck, oldClient := nvidiaVfg, nvidiaVfxSource, checkNvidiaVfx, extClient
	defer func() { nvidiaVfg, nvidiaVfxSource, checkNvidiaVfx, extClient = oldHW, oldSrc, oldCheck, oldClient }()
	extClient = srv.Client
	supported, signed := false, error(nil)
	nvidiaVfg = func() winx.NvidiaVfgHW { return winx.NvidiaVfgHW{Supported: supported} }
	checkNvidiaVfx = func(string) error { return signed }
	nvidiaVfxSource.URL, nvidiaVfxSource.SHA256 = srv.URL, hex.EncodeToString(sum[:])

	a := newTestAPI(t)
	fails := func(what string, err error) {
		t.Helper()
		if err == nil {
			t.Error(what, "went through")
		}
		if f := folders(t, a); len(f) != 0 {
			t.Error(what, "left", f)
		}
	}
	fails("no card", a.NvidiaVfxInstall(true))
	supported = true
	fails("no licence", a.NvidiaVfxInstall(false))
	nvidiaVfxSource.SHA256 = "00"
	fails("another file", a.NvidiaVfxInstall(true))
	nvidiaVfxSource.SHA256 = hex.EncodeToString(sum[:])
	signed = errors.New("not NVIDIA's")
	fails("a bad signature", a.NvidiaVfxInstall(true))
	signed = nil

	// Cancelled halfway: no error to show, and no files.
	nvidiaVfxSource.URL = srv.URL + "/stall"
	done := make(chan error, 1)
	go func() { done <- a.NvidiaVfxInstall(true) }()
	<-half
	a.NvidiaVfxCancel()
	if f := folders(t, a); len(f) != 0 {
		t.Error("cancelled, left", f)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Error("cancelled:", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("still running")
	}

	nvidiaVfxSource.URL = srv.URL
	if err := a.NvidiaVfxInstall(true); err != nil {
		t.Fatal(err)
	}
	if f := folders(t, a); len(f) != 1 || f[0] != "nvidia-vfx" {
		t.Error("installed:", f)
	}

	// Removing the extension takes NVIDIA's files along; what an earlier run
	// set aside goes at launch.
	if err := os.MkdirAll(mpv.NvidiaInterpDir(a.store.DataDir), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ExtensionUninstall(extNvidiaInterp); err != nil {
		t.Fatal(err)
	}
	if f := folders(t, a); len(f) != 0 {
		t.Error("removed, left", f)
	}
	_ = os.MkdirAll(filepath.Join(a.store.DataDir, "extensions", ".nvidia-vfx-123", "files"), 0o755)
	a.dropExtLeftovers()
	if f := folders(t, a); len(f) != 0 {
		t.Error("launch left", f)
	}
}
