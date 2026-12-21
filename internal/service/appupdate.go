package service

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/update"
)

// 关于 → 检查更新: GitHub Releases are checked automatically (自动检查更新,
// release builds only) every 检查频率 days (1, 3 by default, or 7; the last
// check's time is kept in the update folder, so the rhythm survives
// restarts; a first check waits for the start-up delay). 检查更新 works in
// any build and whatever the settings, and only reports what it found: the
// user picks 下载并安装, which downloads the installer and installs it as
// soon as it is verified. An automatic check downloads it in the background
// instead (自动下载更新, on by default, only with the automatic checks).
// Downloads resume after a quit or a broken connection, and the installer's
// SHA-256 is checked. 重启并更新 (or 下载并安装) hands it to the helper
// (update.StartApply), which installs it silently once the app has quit and
// starts it again; a ready update the user did not apply is installed the
// same way, without the restart, when the app quits.

// UpdateState is what 关于 shows (event myplayergo:update).
type UpdateState struct {
	// Phase: idle | checking | latest | unavailable | available |
	// downloading | ready | applying | failed.
	Phase   string `json:"phase"`
	Current string `json:"current"`
	Version string `json:"version,omitempty"`
	Notes   string `json:"notes,omitempty"`
	PageURL string `json:"pageUrl,omitempty"`
	Bytes   int64  `json:"bytes"`
	Total   int64  `json:"total"`
	// Speed in bytes per second.
	Speed float64 `json:"speed"`
	Error string  `json:"error,omitempty"`
	// Installable: this build updates itself (installed release) and the
	// release has an installer with a checksum; otherwise 关于 links to
	// the release page.
	Installable  bool  `json:"installable"`
	AutoDownload bool  `json:"autoDownload"`
	CheckedAt    int64 `json:"checkedAt"`
	// InstallAfter: the download was asked for by 下载并安装, so the app
	// restarts into the new version once it is verified.
	InstallAfter bool `json:"installAfter,omitempty"`
}

// UpdateEvent carries every change of the update state to the pages.
var UpdateEvent = mygo.NewEvent[UpdateState]("myplayergo:update")

// updatePrefs is data\update.json, where 自动下载更新 lived before it
// became a setting (read once, then removed).
type updatePrefs struct {
	AutoDownload *bool `json:"autoDownload,omitempty"`
}

// lastCheckFile (in the update folder) records when the feed last answered.
const lastCheckFile = "last-check.json"

type lastCheck struct {
	At int64 `json:"at"`
}

// readyFile records a downloaded, verified installer.
type readyFile struct {
	Version string `json:"version"`
	File    string `json:"file"`
	SHA256  string `json:"sha256"`
	Size    int64  `json:"size"`
	Notes   string `json:"notes"`
	PageURL string `json:"pageUrl"`
}

type updater struct {
	api *AppAPI
	hc  *http.Client
	dir string

	mu          sync.Mutex
	st          UpdateState
	rel         *update.Release
	ready       *readyFile
	canInstall  bool
	checking    bool
	downloading bool
	started     bool
	// retryAt: the last automatic check failed; try again from then on.
	retryAt time.Time
}

var (
	updOnce sync.Once
	upd     *updater
	// noApplyOnQuit: the app quits to relaunch for a data move (or applies
	// the update itself), so a ready update is not installed on the way.
	noApplyOnQuit atomic.Bool
)

func (a *AppAPI) updater() *updater {
	updOnce.Do(func() {
		var base string
		if runtime.GOOS == "darwin" {
			if c, err := os.UserCacheDir(); err == nil && c != "" {
				base = c
			}
		} else {
			base = os.Getenv("LOCALAPPDATA")
		}
		if base == "" {
			base = os.TempDir()
		}
		canInstall := false
		switch runtime.GOOS {
		case "windows":
			canInstall = appLayout.Installed && buildinfo.IsRelease()
		case "darwin":
			canInstall = buildinfo.IsRelease() && update.CanSelfUpdate()
		}
		hc := &http.Client{Timeout: 0}
		if runtime.GOOS == "darwin" {
			hc.Transport = extHTTPClient().Transport
		}
		u := &updater{
			api:        a,
			hc:         hc,
			dir:        filepath.Join(base, mygo.App.Name(), "updates"),
			canInstall: canInstall,
		}
		u.st = UpdateState{Phase: "idle", Current: buildinfo.Version, AutoDownload: u.autoDownload(), CheckedAt: u.lastChecked().UnixMilli()}
		if u.st.CheckedAt < 0 {
			u.st.CheckedAt = 0
		}
		u.restore()
		upd = u
	})
	return upd
}

func (u *updater) prefsPath() string { return filepath.Join(u.api.store.DataDir, "update.json") }

// autoCheck: 自动检查更新 is on.
func (u *updater) autoCheck() bool { return !u.api.store.Snapshot().Settings.UpdateCheckOff }

// autoDownload: 自动下载更新 is on, and so are the automatic checks it
// belongs to.
func (u *updater) autoDownload() bool {
	s := u.api.store.Snapshot().Settings
	return !s.UpdateCheckOff && !s.UpdateDownloadOff
}

// checkEvery is 检查频率.
func (u *updater) checkEvery() time.Duration {
	d := u.api.store.Snapshot().Settings.UpdateCheckDays
	if !slices.Contains(store.UpdateCheckDayChoices, d) {
		d = store.DefaultUpdateCheckDays
	}
	return time.Duration(d) * 24 * time.Hour
}

// migratePrefs moves update.json's 自动下载更新 into the settings.
func (u *updater) migratePrefs() {
	raw, err := os.ReadFile(u.prefsPath())
	if err != nil {
		return
	}
	var p updatePrefs
	if json.Unmarshal(raw, &p) == nil && p.AutoDownload != nil && !*p.AutoDownload {
		if u.api.store.Update(func(st *store.State) { st.Settings.UpdateDownloadOff = true }) != nil {
			return
		}
		SettingsChangedEvent.Broadcast(u.api.settingsState())
	}
	_ = os.Remove(u.prefsPath())
}

// lastChecked is when the feed last answered (zero: never).
func (u *updater) lastChecked() time.Time {
	var lc lastCheck
	raw, err := os.ReadFile(filepath.Join(u.dir, lastCheckFile))
	if err != nil || json.Unmarshal(raw, &lc) != nil || lc.At <= 0 {
		return time.Time{}
	}
	return time.UnixMilli(lc.At)
}

func (u *updater) saveLastChecked(t time.Time) {
	if err := os.MkdirAll(u.dir, 0o755); err != nil {
		return
	}
	raw, _ := json.Marshal(lastCheck{At: t.UnixMilli()})
	_ = os.WriteFile(filepath.Join(u.dir, lastCheckFile), raw, 0o644)
}

// due says an automatic check should run now.
func (u *updater) due(now time.Time) bool {
	if !u.autoCheck() {
		return false
	}
	u.mu.Lock()
	retry := u.retryAt
	u.mu.Unlock()
	if !retry.IsZero() {
		return !now.Before(retry)
	}
	last := u.lastChecked()
	return last.IsZero() || last.After(now) || now.Sub(last) >= u.checkEvery()
}

// prefsChanged follows the update settings (the settings page, an agent, a
// reset): the state shows them, and turning 自动下载更新 on downloads a
// newer version already found.
func (u *updater) prefsChanged() {
	on := u.autoDownload()
	st := u.set(func(st *UpdateState) { st.AutoDownload = on })
	if on && st.Phase == "available" && st.Installable {
		u.download()
	}
}

// restore picks up what an earlier run left: the helper's report and a
// downloaded installer; it deletes what is no longer needed.
func (u *updater) restore() {
	cur := buildinfo.Version
	failedVer := ""
	if r, ok := update.ReadResult(u.dir); ok {
		if r.Code != 0 && update.Newer(r.Version, cur) {
			u.st.Phase, u.st.Version, u.st.Error = "failed", r.Version, i18n.T("svc.update.installFailed")
			failedVer = r.Version
		}
		_ = os.Remove(filepath.Join(u.dir, update.ResultFile))
	}
	var rf readyFile
	if raw, err := os.ReadFile(filepath.Join(u.dir, "ready.json")); err == nil && json.Unmarshal(raw, &rf) == nil {
		if failedVer != "" && strings.EqualFold(rf.Version, failedVer) {
			// The installer that just failed is not tried again on every
			// quit: the failure stays shown and a check fetches it afresh.
			_ = os.Remove(rf.File)
			_ = os.Remove(filepath.Join(u.dir, "ready.json"))
		} else if fi, err := os.Stat(rf.File); err == nil && fi.Size() == rf.Size && update.Newer(rf.Version, cur) && u.canInstall {
			u.ready = &rf
			u.st.Phase, u.st.Version, u.st.Notes, u.st.PageURL = "ready", rf.Version, rf.Notes, rf.PageURL
			u.st.Installable, u.st.Error = true, ""
		} else {
			_ = os.Remove(filepath.Join(u.dir, "ready.json"))
		}
	}
	// Old installers, parts and helpers (a running helper's exe stays).
	entries, _ := os.ReadDir(u.dir)
	for _, e := range entries {
		name := e.Name()
		p := filepath.Join(u.dir, name)
		switch {
		case u.ready != nil && strings.EqualFold(p, u.ready.File):
		case strings.HasPrefix(name, "MyPlayerGO-update") && (strings.HasSuffix(name, ".exe") || runtime.GOOS == "darwin"):
			_ = os.Remove(p)
		case strings.HasPrefix(name, "MyPlayerGO-Setup-"): // named so up to 0.0.16
			v := strings.TrimSuffix(strings.TrimSuffix(strings.TrimPrefix(name, "MyPlayerGO-Setup-"), ".part"), ".exe")
			if !update.Newer(v, cur) {
				_ = os.Remove(p)
			}
		case strings.HasPrefix(name, "MyPlayerGO-") && (strings.Contains(name, "-windows-") || strings.Contains(name, "-macos-")):
			v := strings.TrimPrefix(name, "MyPlayerGO-")
			if i := strings.IndexAny(v, "-"); i > 0 {
				v = v[:i]
			}
			if !update.Newer(v, cur) {
				_ = os.Remove(p)
			}
		}
	}
}

func (u *updater) snapshot() UpdateState {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.st
}

func (u *updater) set(fn func(st *UpdateState)) UpdateState {
	u.mu.Lock()
	fn(&u.st)
	st := u.st
	u.mu.Unlock()
	UpdateEvent.Broadcast(st)
	return st
}

// StartUpdater begins the automatic checks (the main process only).
func StartUpdater(a *AppAPI) {
	u := a.updater()
	u.mu.Lock()
	if u.started {
		u.mu.Unlock()
		return
	}
	u.started = true
	u.mu.Unlock()
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { u.applyOnQuit() })
	u.migratePrefs()
	u.prefsChanged()
	if !buildinfo.IsRelease() {
		return
	}
	go a.extAutoUpdateLoop()
	// The first check waits for the start-up; then the settings are looked
	// at every few minutes, so a change of them (or the clock) applies soon.
	go func() {
		time.Sleep(20 * time.Second)
		for {
			if u.due(time.Now()) {
				u.check(false)
			}
			time.Sleep(10 * time.Minute)
		}
	}()
}

// updatePrefsChanged tells the updater the settings may have changed.
func (a *AppAPI) updatePrefsChanged(prev, next store.SoftwareSettings) {
	a.downloadPrefsChanged(prev, next) // the download settings too (downloads.go)
	if prev.UpdateCheckOff == next.UpdateCheckOff && prev.UpdateDownloadOff == next.UpdateDownloadOff && prev.UpdateCheckDays == next.UpdateCheckDays {
		return
	}
	if a.isInstance() {
		return
	}
	a.updater().prefsChanged()
}

// check asks the feed for a newer version. An automatic check downloads it
// when 自动下载更新 allows; a manual one (检查更新) only reports it.
func (u *updater) check(manual bool) UpdateState {
	u.mu.Lock()
	switch u.st.Phase {
	case "downloading", "ready", "applying":
		st := u.st
		u.mu.Unlock()
		return st
	}
	if u.checking {
		st := u.st
		u.mu.Unlock()
		return st
	}
	u.checking = true
	u.st.Phase, u.st.Error = "checking", ""
	st := u.st
	u.mu.Unlock()
	UpdateEvent.Broadcast(st)

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	rel, err := update.Latest(ctx, u.hc, update.Feed())
	cancel()

	now := time.Now()
	if err == nil || errors.Is(err, update.ErrNoRelease) {
		u.saveLastChecked(now)
	}
	u.mu.Lock()
	u.checking = false
	u.st.CheckedAt = now.UnixMilli()
	u.st.AutoDownload = u.autoDownload()
	u.retryAt = time.Time{}
	start := false
	switch {
	case errors.Is(err, update.ErrNoRelease):
		u.st.Phase = "latest"
	case err != nil:
		u.st.Phase = "unavailable"
		u.retryAt = now.Add(time.Hour)
	case !update.Newer(rel.Version, buildinfo.Version):
		u.st.Phase = "latest"
	default:
		u.rel = rel
		u.st.Phase, u.st.Version, u.st.Notes, u.st.PageURL = "available", rel.Version, rel.Notes, rel.PageURL
		u.st.Installable = u.canInstall && rel.Asset != nil && rel.Asset.SHA256 != ""
		u.st.Bytes, u.st.Total = 0, 0
		if rel.Asset != nil {
			u.st.Total = rel.Asset.Size
		}
		start = !manual && u.st.Installable && u.st.AutoDownload
	}
	st = u.st
	u.mu.Unlock()
	UpdateEvent.Broadcast(st)
	if start {
		return u.download()
	}
	return st
}

// download fetches the release's installer in the background.
func (u *updater) download() UpdateState {
	u.mu.Lock()
	rel := u.rel
	if u.downloading || rel == nil || rel.Asset == nil || !u.canInstall || rel.Asset.SHA256 == "" {
		st := u.st
		u.mu.Unlock()
		return st
	}
	u.downloading = true
	u.st.Phase, u.st.Error, u.st.Speed = "downloading", "", 0
	st := u.st
	u.mu.Unlock()
	UpdateEvent.Broadcast(st)

	go func() {
		a := rel.Asset
		dst := filepath.Join(u.dir, a.Name)
		// A broken connection retries (resuming); a bad checksum starts over.
		backoff := []time.Duration{2 * time.Second, 5 * time.Second, 15 * time.Second, 30 * time.Second}
		err := os.MkdirAll(u.dir, 0o755)
		for attempt := 0; err == nil; attempt++ {
			err = update.Download(context.Background(), u.hc, a.URL, dst, a.Size, a.SHA256, func(p update.Progress) {
				u.set(func(st *UpdateState) { st.Bytes, st.Total, st.Speed = p.Bytes, p.Total, p.Speed })
			})
			if err == nil || attempt >= len(backoff) {
				break
			}
			time.Sleep(backoff[attempt])
			err = nil
		}
		u.mu.Lock()
		u.downloading = false
		install := false
		if err != nil {
			u.st.Phase, u.st.Speed, u.st.InstallAfter = "failed", 0, false
			u.st.Error = i18n.T("svc.update.downloadFailed")
			if errors.Is(err, update.ErrChecksum) {
				u.st.Error = i18n.T("svc.update.checksumFailed")
			}
		} else {
			fi, _ := os.Stat(dst)
			rf := readyFile{Version: rel.Version, File: dst, SHA256: a.SHA256, Notes: rel.Notes, PageURL: rel.PageURL}
			if fi != nil {
				rf.Size = fi.Size()
			}
			raw, _ := json.Marshal(rf)
			_ = os.WriteFile(filepath.Join(u.dir, "ready.json"), raw, 0o644)
			u.ready = &rf
			u.st.Phase, u.st.Speed, u.st.Bytes = "ready", 0, rf.Size
			install = u.st.InstallAfter
		}
		st := u.st
		u.mu.Unlock()
		UpdateEvent.Broadcast(st)
		if install {
			_ = u.apply()
		}
	}()
	return st
}

// apply installs the ready update and restarts.
func (u *updater) apply() error {
	u.mu.Lock()
	rf := u.ready
	if rf == nil || u.st.Phase != "ready" {
		u.mu.Unlock()
		return errors.New(i18n.T("svc.update.notReady"))
	}
	u.st.Phase, u.st.InstallAfter = "applying", false
	st := u.st
	u.mu.Unlock()
	UpdateEvent.Broadcast(st)
	if err := startApply(rf.File, rf.SHA256, rf.Version, true, i18n.T("svc.update.installing", "v"+rf.Version)); err != nil {
		u.set(func(st *UpdateState) { st.Phase, st.Error = "failed", i18n.T("svc.update.installFailed") })
		return err
	}
	noApplyOnQuit.Store(true)
	go func() {
		time.Sleep(150 * time.Millisecond)
		quitForUpdate(u.api)
	}()
	return nil
}

// startApply and quitForUpdate hand the installer to the helper and quit
// (tests replace them).
var (
	startApply    = update.StartApply
	quitForUpdate = func(a *AppAPI) {
		MarkQuitting()
		a.mpv.Stop()
		mygo.App.Quit()
	}
)

// applyOnQuit installs a ready update while the app quits, without
// starting it again: the next launch is the new version.
func (u *updater) applyOnQuit() {
	if noApplyOnQuit.Load() {
		return
	}
	u.mu.Lock()
	rf := u.ready
	ok := rf != nil && u.st.Phase == "ready"
	u.mu.Unlock()
	if ok {
		noApplyOnQuit.Store(true)
		_ = update.StartApply(rf.File, rf.SHA256, rf.Version, false, "")
	}
}

// UpdateGet returns the update state.
func (a *AppAPI) UpdateGet() UpdateState {
	u := a.updater()
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.st
}

// UpdateCheck checks for a newer version now (检查更新): it only reports
// it, nothing is downloaded.
func (a *AppAPI) UpdateCheck() UpdateState { return a.updater().check(true) }

// UpdateDownload downloads the newer version (自动下载更新 off, or a retry).
func (a *AppAPI) UpdateDownload() UpdateState {
	u := a.updater()
	u.mu.Lock()
	phase := u.st.Phase
	u.mu.Unlock()
	if phase == "failed" && u.rel == nil {
		return u.check(true)
	}
	return u.download()
}

// UpdateInstall is 下载并安装: it downloads the newer version found by a
// check (or takes the one already downloaded), then quits, installs it and
// starts the new version.
func (a *AppAPI) UpdateInstall() (UpdateState, error) { return a.updater().install() }

func (u *updater) install() (UpdateState, error) {
	u.mu.Lock()
	phase, rel, ok := u.st.Phase, u.rel, u.st.Installable
	if phase == "ready" {
		u.mu.Unlock()
		err := u.apply()
		return u.snapshot(), err
	}
	if rel == nil || !ok {
		st := u.st
		u.mu.Unlock()
		return st, errors.New(i18n.T("svc.update.notReady"))
	}
	u.st.InstallAfter = true
	downloading := u.downloading
	st := u.st
	u.mu.Unlock()
	if downloading {
		// A background download is under way: it installs when it is done.
		UpdateEvent.Broadcast(st)
		return st, nil
	}
	return u.download(), nil
}

// UpdateApply quits, installs the downloaded version and starts it.
func (a *AppAPI) UpdateApply() error { return a.updater().apply() }
