package service

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// 检查更新 only reports a newer version; an automatic check downloads it
// (自动下载更新 on).
func TestManualCheckOnlyReports(t *testing.T) {
	payload := []byte("installer bytes")
	sum := sha256.Sum256(payload)
	var assetHits atomic.Int32
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	assetName := "MyPlayerGO-9.0.0-windows-x64-setup.exe"
	if runtime.GOOS == "darwin" {
		assetName = "MyPlayerGO-9.0.0-macos-" + runtime.GOARCH + ".dmg"
	}
	mux.HandleFunc("/latest", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v9.0.0","body":"notes","html_url":"%s/page","assets":[{"name":"%s","browser_download_url":"%s/pkg","size":%d,"digest":"sha256:%s"}]}`, srv.URL, assetName, srv.URL, len(payload), hex.EncodeToString(sum[:]))
	})
	mux.HandleFunc("/pkg", func(w http.ResponseWriter, _ *http.Request) {
		assetHits.Add(1)
		_, _ = w.Write(payload)
	})
	t.Setenv("MPG_UPDATE_FEED", srv.URL+"/latest")
	oldVer := buildinfo.Version
	buildinfo.Version = "0.0.3"
	t.Cleanup(func() { buildinfo.Version = oldVer })

	a := newTestAPI(t)
	u := &updater{api: a, hc: srv.Client(), dir: t.TempDir(), canInstall: true}
	u.st = UpdateState{Phase: "idle", Current: buildinfo.Version}
	st := u.check(true)
	if st.Phase != "available" || st.Version != "9.0.0" || !st.Installable || st.InstallAfter {
		t.Fatalf("manual check: %+v", st)
	}
	time.Sleep(200 * time.Millisecond)
	if n := assetHits.Load(); n != 0 || u.phaseNow() != "available" {
		t.Fatalf("manual check downloaded: %d hits, phase %s", n, u.phaseNow())
	}

	// 下载并安装: downloads, verifies, then hands the installer over and quits.
	type applied struct {
		file, version string
		relaunch      bool
	}
	got := make(chan applied, 1)
	quit := make(chan struct{}, 1)
	oldStart, oldQuit := startApply, quitForUpdate
	startApply = func(file, sha, version string, relaunch bool, _ string) error {
		got <- applied{file, version, relaunch}
		return nil
	}
	quitForUpdate = func(*AppAPI) { quit <- struct{}{} }
	t.Cleanup(func() { startApply, quitForUpdate = oldStart, oldQuit; noApplyOnQuit.Store(false) })
	if st, err := u.install(); err != nil || !st.InstallAfter || st.Phase != "downloading" {
		t.Fatalf("install: %+v, %v", st, err)
	}
	select {
	case ap := <-got:
		if ap.version != "9.0.0" || !ap.relaunch || filepath.Base(ap.file) != assetName {
			t.Fatalf("applied %+v", ap)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("not installed after the download: phase %s", u.phaseNow())
	}
	select {
	case <-quit:
	case <-time.After(2 * time.Second):
		t.Fatal("the app did not quit for the update")
	}
	if st := u.snapshot(); st.Phase != "applying" || st.InstallAfter {
		t.Fatalf("after install: %+v", st)
	}

	// An automatic check with 自动下载更新 on downloads in the background.
	u.ready, u.rel = nil, nil
	assetHits.Store(0)
	u.st.Phase = "idle"
	u.check(false)
	deadline := time.Now().Add(5 * time.Second)
	for u.phaseNow() != "ready" && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if u.phaseNow() != "ready" || assetHits.Load() == 0 {
		t.Fatalf("automatic check: phase %s, %d hits", u.phaseNow(), assetHits.Load())
	}
}

// phaseNow is the phase, read under the lock.
func (u *updater) phaseNow() string { return u.snapshot().Phase }

func TestUpdateScheduleFollowsSettings(t *testing.T) {
	a := newTestAPI(t)
	u := &updater{api: a, dir: t.TempDir()}
	now := time.Now()

	// Never checked: due at once (after the start-up delay).
	if !u.due(now) || u.checkEvery() != 3*24*time.Hour || !u.autoDownload() {
		t.Fatalf("fresh: due %v every %v auto %v", u.due(now), u.checkEvery(), u.autoDownload())
	}
	// The last check is kept on disk, so a restart keeps the rhythm.
	u.saveLastChecked(now.Add(-2 * 24 * time.Hour))
	u2 := &updater{api: a, dir: u.dir}
	if u2.due(now) {
		t.Fatal("checked 2 days ago, every 3 days: not due")
	}
	if !u2.due(now.Add(25 * time.Hour)) {
		t.Fatal("3 days after the last check: due")
	}
	_ = a.store.Update(func(st *store.State) { st.Settings.UpdateCheckDays = 1 })
	if !u2.due(now) {
		t.Fatal("every day: due")
	}
	_ = a.store.Update(func(st *store.State) { st.Settings.UpdateCheckDays = 7 })
	if u2.due(now.Add(4 * 24 * time.Hour)) {
		t.Fatal("every week: not due after 6 days")
	}
	// Off: never due, and no automatic download either.
	_ = a.store.Update(func(st *store.State) { st.Settings.UpdateCheckOff = true })
	if u2.due(now.Add(30*24*time.Hour)) || u2.autoDownload() {
		t.Fatal("automatic checks off")
	}
	// A failed check retries an hour later, not days.
	_ = a.store.Update(func(st *store.State) { st.Settings.UpdateCheckOff = false })
	u2.retryAt = now.Add(time.Hour)
	if u2.due(now) || !u2.due(now.Add(time.Hour)) {
		t.Fatal("retry after a failure")
	}
}

func TestUpdatePrefsMigrate(t *testing.T) {
	a := newTestAPI(t)
	u := &updater{api: a, dir: t.TempDir()}
	if err := os.WriteFile(filepath.Join(a.store.DataDir, "update.json"), []byte(`{"autoDownload":false}`), 0o644); err != nil {
		t.Fatal(err)
	}
	u.migratePrefs()
	if !a.store.Snapshot().Settings.UpdateDownloadOff || u.autoDownload() {
		t.Fatal("update.json's choice should become the setting")
	}
	if _, err := os.Stat(filepath.Join(a.store.DataDir, "update.json")); err == nil {
		t.Fatal("update.json should be gone")
	}
}
