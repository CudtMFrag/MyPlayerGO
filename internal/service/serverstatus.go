package service

import (
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

/*
 * A server's status says what this run knows: "idle" (grey) until the app
 * has talked to it, "checking" while it does, "online" when that worked
 * and "error" when it failed. The state file keeps the last status, but a
 * status from an earlier run says nothing about now (a NAS online
 * yesterday showed online while it was unreachable), so every launch
 * starts from idle and checks each server in the background.
 */

// ServerStatus is one server's status, as the pages show it.
type ServerStatus struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	LastError  string `json:"lastError"`
	LatencyMs  int    `json:"latencyMs"`
	NeedsLogin bool   `json:"needsLogin"`
	ItemCount  int    `json:"itemCount"`
}

// ServerStatusEvent: servers' statuses changed (a check ran, a listing
// worked or failed).
var ServerStatusEvent = mygo.NewEvent[[]ServerStatus]("myplayergo:server-status")

// serverCheckDelay lets the library window open before the checks start;
// serverCheckParallel bounds how many servers are checked at once.
const (
	serverCheckDelay    = 1500 * time.Millisecond
	serverCheckParallel = 4
)

// emitServerStatus tells the pages every server's status.
func (a *AppAPI) emitServerStatus() {
	a.mu.Lock()
	inst := a.instance
	a.mu.Unlock()
	if inst {
		return // an extra player shows no servers
	}
	servers := a.store.Snapshot().Servers
	out := make([]ServerStatus, 0, len(servers))
	for _, s := range servers {
		out = append(out, ServerStatus{ID: s.ID, Status: s.Status, LastError: s.LastError, LatencyMs: s.LatencyMs, NeedsLogin: s.NeedsLogin, ItemCount: s.ItemCount})
	}
	ServerStatusEvent.Broadcast(out)
}

// resetServerStatus forgets the statuses an earlier run saved: unknown
// until checked. A server that needs its login filled in keeps saying so
// (that is known without asking it).
func resetServerStatus(st *store.State) {
	for i := range st.Servers {
		s := &st.Servers[i]
		if s.NeedsLogin {
			s.Status, s.LastError = "error", i18n.T("svc.err.needsLogin")
			continue
		}
		s.Status, s.LastError = "idle", ""
	}
}

// ResetServerStatus starts this run with every status unknown (the main
// process only: extra players never write the state).
func (a *AppAPI) ResetServerStatus() {
	_ = a.store.Update(resetServerStatus)
}

// StartServerChecks checks every server once, in the background, after a
// launch of the library: its root is listed as the browser would (the
// same pooled connections and saved logins, no fresh sign-in), and the
// result is the server's status.
func (a *AppAPI) StartServerChecks() {
	go func() {
		time.Sleep(serverCheckDelay)
		a.checkServers()
	}()
}

func (a *AppAPI) checkServers() {
	var ids []string
	_ = a.store.Update(func(st *store.State) {
		for i := range st.Servers {
			s := &st.Servers[i]
			if s.NeedsLogin || s.Status != "idle" {
				continue // asks for a login, or a listing already answered
			}
			s.Status = "checking"
			ids = append(ids, s.ID)
		}
	})
	if len(ids) == 0 {
		return
	}
	a.emitServerStatus()
	sem := make(chan struct{}, serverCheckParallel)
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		sem <- struct{}{}
		go func(id string) {
			defer func() { <-sem; wg.Done() }()
			// Records online or error (markServer) and tells the pages.
			_, _ = a.ListDirectory(id, "/")
		}(id)
	}
	wg.Wait()
}
