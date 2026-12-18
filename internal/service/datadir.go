package service

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// appLayout is where the program and its data are (main resolves it before
// the store opens); dataMoveErr is a move or import that failed at launch.
var (
	appLayout   store.Layout
	dataMoveErr string
)

// SetLayout tells the service where things are; moveErr is what finishing
// a pending move or import reported.
func SetLayout(l store.Layout, moveErr error) {
	appLayout = l
	if moveErr != nil {
		dataMoveErr = moveErr.Error()
	}
}

// AppInfo is what 关于 shows.
type AppInfo struct {
	Version        string `json:"version"`
	Installed      bool   `json:"installed"`
	DataDir        string `json:"dataDir"`
	DefaultDataDir string `json:"defaultDataDir"`
	// DataDirMissing: the chosen data folder was not found (DataDir is the
	// default meanwhile).
	DataDirMissing string `json:"dataDirMissing,omitempty"`
	DataMoveError  string `json:"dataMoveError,omitempty"`
	MpvVersion     string `json:"mpvVersion"`
	RepoURL        string `json:"repoUrl"`
}

func (a *AppAPI) AppInfo() AppInfo {
	info := AppInfo{
		Version:        buildinfo.Version,
		Installed:      appLayout.Installed,
		DataDir:        a.store.DataDir,
		DefaultDataDir: appLayout.Default,
		DataDirMissing: appLayout.Missing,
		DataMoveError:  dataMoveErr,
		MpvVersion:     a.mpv.Version(),
		RepoURL:        buildinfo.RepoURL,
	}
	if info.DefaultDataDir == "" {
		info.DefaultDataDir = a.store.DataDir
	}
	return info
}

// DataDirOpen opens the data folder in Explorer.
func (a *AppAPI) DataDirOpen() error { return mygo.Shell.OpenPath(a.store.DataDir) }

// DataDirProgress reports a move or import (event myplayergo:datadir).
type DataDirProgress struct {
	// Phase: copying | restarting | failed.
	Phase string `json:"phase"`
	Bytes int64  `json:"bytes"`
	Total int64  `json:"total"`
	Error string `json:"error,omitempty"`
}

var DataDirEvent = mygo.NewEvent[DataDirProgress]("myplayergo:datadir")

var dataBusy atomic.Bool

// DataDirTarget says where data moved to folder would go: the folder itself
// when it is empty, else a MyPlayerGO folder in it.
func (a *AppAPI) DataDirTarget(folder string) (string, error) {
	if folder == "" || !filepath.IsAbs(folder) {
		return "", errors.New(i18n.T("svc.err.dataDirInvalid"))
	}
	folder = filepath.Clean(folder)
	dst := folder
	if !store.IsEmptyDir(dst) && !sameDir(dst, appLayout.Default) {
		dst = filepath.Join(folder, "MyPlayerGO")
	}
	cur := a.store.DataDir
	switch {
	case sameDir(dst, cur):
		return "", errors.New(i18n.T("svc.err.dataDirSame"))
	case store.Within(dst, cur) || store.Within(cur, dst) || (appLayout.Root != "" && store.Within(dst, appLayout.Root)):
		return "", errors.New(i18n.T("svc.err.dataDirInside"))
	case !store.IsEmptyDir(dst):
		return "", errors.New(i18n.T("svc.err.dataDirNotEmpty"))
	}
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return "", errors.New(i18n.T("svc.err.dataDirNoWrite"))
	}
	probe := filepath.Join(dst, ".mpg-write-test")
	if err := os.WriteFile(probe, nil, 0o644); err != nil {
		return "", errors.New(i18n.T("svc.err.dataDirNoWrite"))
	}
	_ = os.Remove(probe)
	if free, ok := freeBytes(dst); ok && free < dirBytes(cur)+(64<<20) {
		return "", errors.New(i18n.T("svc.err.dataDirNoSpace"))
	}
	return dst, nil
}

// DataDirMove copies the data to folder (DataDirTarget) with progress,
// checks the copy and restarts; the launch brings over what changed
// meanwhile, switches and deletes the old copy.
func (a *AppAPI) DataDirMove(folder string) error {
	dst, err := a.DataDirTarget(folder)
	if err != nil {
		return err
	}
	if !dataBusy.CompareAndSwap(false, true) {
		return errors.New(i18n.T("svc.err.dataDirBusy"))
	}
	src := a.store.DataDir
	skip := func(rel string) bool {
		return sameDir(src, appLayout.Home) && (rel == store.PointerFile || rel == "window-state.json" || rel == "datadir-pending.json")
	}
	go a.copyThenRestart(src, dst, skip, store.PendingMove{Op: "move", From: src, To: dst})
	return nil
}

// DataDirImportSource finds the data of a portable MyPlayerGO in folder (the
// portable folder or its data folder).
func (a *AppAPI) DataDirImportSource(folder string) (string, error) {
	folder = filepath.Clean(folder)
	for _, d := range []string{folder, filepath.Join(folder, "data")} {
		if fi, err := os.Stat(filepath.Join(d, "state.json")); err == nil && fi.Mode().IsRegular() {
			if sameDir(d, a.store.DataDir) {
				return "", errors.New(i18n.T("svc.err.dataDirSame"))
			}
			return d, nil
		}
	}
	return "", errors.New(i18n.T("svc.err.importNoData"))
}

// DataDirImport replaces the current data with a portable MyPlayerGO's: it
// copies them beside the data folder with progress and restarts; the launch
// swaps them in. The portable folder is left as it is.
func (a *AppAPI) DataDirImport(folder string) error {
	src, err := a.DataDirImportSource(folder)
	if err != nil {
		return err
	}
	if !dataBusy.CompareAndSwap(false, true) {
		return errors.New(i18n.T("svc.err.dataDirBusy"))
	}
	staged := filepath.Clean(a.store.DataDir) + ".import"
	_ = os.RemoveAll(staged)
	go a.copyThenRestart(src, staged, nil, store.PendingMove{Op: "import", From: src, To: a.store.DataDir, Staged: staged})
	return nil
}

func (a *AppAPI) copyThenRestart(src, dst string, skip func(string) bool, p store.PendingMove) {
	fail := func(err error) {
		dataBusy.Store(false)
		DataDirEvent.Broadcast(DataDirProgress{Phase: "failed", Error: err.Error()})
	}
	err := store.CopyTree(src, dst, skip, func(done, total int64) {
		DataDirEvent.Broadcast(DataDirProgress{Phase: "copying", Bytes: done, Total: total})
	})
	if err == nil {
		err = store.Verify(src, dst, skip)
	}
	if err == nil {
		err = appLayout.SavePending(p)
	}
	if err != nil {
		if p.Op == "import" || store.IsEmptyDir(filepath.Dir(dst)) {
			_ = os.RemoveAll(dst)
		} else {
			removeCopy(dst)
		}
		fail(err)
		return
	}
	DataDirEvent.Broadcast(DataDirProgress{Phase: "restarting"})
	time.Sleep(400 * time.Millisecond)
	noApplyOnQuit.Store(true)
	a.mpv.Stop()
	mygo.App.Relaunch()
}

// removeCopy deletes a failed copy's contents and the folder if empty.
func removeCopy(dir string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		_ = os.RemoveAll(filepath.Join(dir, e.Name()))
	}
	_ = os.Remove(dir)
}

func sameDir(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
}

func dirBytes(dir string) int64 {
	var n int64
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}
