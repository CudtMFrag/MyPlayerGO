package service

import (
	"log"
	"time"
)

// Installed extensions keep themselves current (扩展插件 › 自动更新扩展, on
// by default): a while after start-up, and then every few hours, the
// catalogue is read and each newer version that fits this build is
// installed, the way the 更新 button does it. Nothing is swapped while
// something plays (the player may be reading the extension's files); those
// wait and are tried again a few minutes later.

// Replaced in tests.
var (
	extAutoFirst = 45 * time.Second
	extAutoEvery = 6 * time.Hour
	extAutoPoll  = 10 * time.Minute
	// extAutoBusy says the player is in use.
	extAutoBusy = func(a *AppAPI) bool { return a.mpv.Snapshot().Running }
)

// extAutoUpdateLoop runs the automatic extension updates (the main process
// of a release build only; StartUpdater starts it).
func (a *AppAPI) extAutoUpdateLoop() {
	time.Sleep(extAutoFirst)
	var last time.Time
	waiting := false
	for {
		due := time.Since(last) >= extAutoEvery
		if (due || waiting) && !a.store.Snapshot().Settings.ExtAutoUpdateOff {
			waiting = a.extAutoUpdateOnce(due)
			if due {
				last = time.Now()
			}
		} else if a.store.Snapshot().Settings.ExtAutoUpdateOff {
			waiting = false
		}
		time.Sleep(extAutoPoll)
	}
}

// extAutoUpdateOnce installs every newer extension the catalogue has (read
// afresh when refresh). It reports whether an update had to wait because
// something plays.
func (a *AppAPI) extAutoUpdateOnce(refresh bool) (waiting bool) {
	cat := a.ExtensionCatalog(refresh)
	if cat.State != "ok" {
		return false
	}
	for _, it := range cat.Items {
		if !it.Newer || !it.Compatible {
			continue
		}
		if extAutoBusy(a) {
			return true
		}
		if _, err := a.ExtensionInstall(it.ID); err != nil {
			log.Printf("extension %s: automatic update to %s failed: %v", it.ID, it.Version, err)
		}
	}
	return false
}
