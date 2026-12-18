package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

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
