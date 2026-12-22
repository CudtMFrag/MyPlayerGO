package service

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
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
	lib := make([]byte, 3<<20)
	rand.New(rand.NewSource(1)).Read(lib)
	for _, f := range []struct {
		name string
		data []byte
	}{{"nvvfx/libs/a.dll", lib}, {"nvvfx/libs/other.dll", bytes.Repeat([]byte("y"), 1<<20)}, {"nvidia_vfx-1.dist-info/licenses/L.txt", []byte("licence")}} {
		w, _ := zw.Create(f.name)
		_, _ = w.Write(f.data)
	}
	_ = zw.Close()
	sum := sha256.Sum256(lib)

	// The server drops the first answer to every long range halfway, and holds
	// the rest back for good while stall is asked for.
	stall := make(chan struct{})
	half := make(chan struct{}, 1)
	dropped := map[string]bool{}
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/whole" {
			_, _ = w.Write(buf.Bytes()) // knows no ranges
			return
		}
		var from, to int64
		if n, _ := fmt.Sscanf(r.Header.Get("Range"), "bytes=%d-%d", &from, &to); n == 2 && to-from > 1<<20 {
			mu.Lock()
			first := !dropped[r.URL.Path]
			dropped[r.URL.Path] = true
			mu.Unlock()
			if first || r.URL.Path == "/stall" {
				w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, buf.Len()))
				w.Header().Set("Content-Length", strconv.FormatInt(to-from+1, 10))
				w.WriteHeader(http.StatusPartialContent)
				_, _ = w.Write(buf.Bytes()[from : (from+to)/2])
				w.(http.Flusher).Flush()
				if r.URL.Path == "/stall" {
					half <- struct{}{}
					select {
					case <-stall:
					case <-r.Context().Done():
					}
				}
				return
			}
		}
		http.ServeContent(w, r, "a.whl", time.Unix(1700000000, 0), bytes.NewReader(buf.Bytes()))
	}))
	defer srv.Close()
	defer close(stall)

	oldHW, oldURL, oldSums, oldCheck, oldClient := nvidiaVfg, nvidiaVfxURL, nvidiaVfxSums, checkNvidiaVfx, extClient
	defer func() {
		nvidiaVfg, nvidiaVfxURL, nvidiaVfxSums, checkNvidiaVfx, extClient = oldHW, oldURL, oldSums, oldCheck, oldClient
	}()
	extClient = srv.Client
	supported, signed := false, error(nil)
	nvidiaVfg = func() winx.NvidiaVfgHW { return winx.NvidiaVfgHW{Supported: supported} }
	checkNvidiaVfx = func(string) error { return signed }
	good := map[string]string{"nvvfx/libs/a.dll": hex.EncodeToString(sum[:])}
	nvidiaVfxURL, nvidiaVfxSums = srv.URL+"/a", good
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
	nvidiaVfxSums = map[string]string{"nvvfx/libs/a.dll": "00"}
	fails("another file", a.NvidiaVfxInstall(true))
	nvidiaVfxSums = map[string]string{"nvvfx/libs/none.dll": "00"}
	fails("a file that isn't there", a.NvidiaVfxInstall(true))
	nvidiaVfxSums = good
	nvidiaVfxURL = srv.URL + "/whole"
	fails("a server without ranges", a.NvidiaVfxInstall(true))
	nvidiaVfxURL = srv.URL + "/a"
	signed = errors.New("not NVIDIA's")
	fails("a bad signature", a.NvidiaVfxInstall(true))
	signed = nil

	// Cancelled halfway: no error to show, and no files.
	nvidiaVfxURL = srv.URL + "/stall"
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

	nvidiaVfxURL = srv.URL + "/b"
	if err := a.NvidiaVfxInstall(true); err != nil {
		t.Fatal(err)
	}
	if f := folders(t, a); len(f) != 1 || f[0] != "nvidia-vfx" {
		t.Error("installed:", f)
	}
	dir := mpv.NvidiaVfxDir(a.store.DataDir)
	if b, _ := os.ReadFile(filepath.Join(dir, "nvvfx", "libs", "a.dll")); !bytes.Equal(b, lib) {
		t.Error("the library came differently, dropped connection and all")
	}
	if _, err := os.Stat(filepath.Join(dir, "nvvfx", "libs", "other.dll")); err == nil {
		t.Error("a file that isn't needed was taken")
	}
	if _, err := os.Stat(filepath.Join(dir, "nvidia_vfx-1.dist-info", "licenses", "L.txt")); err != nil {
		t.Error("the licence is missing")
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
