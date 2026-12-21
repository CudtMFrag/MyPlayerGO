package service

import (
	"path/filepath"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

func statusOf(a *AppAPI, id string) store.MountServer {
	s, _ := a.serverByID(id)
	return s
}

// A launch forgets the statuses an earlier run saved, then checks each
// server: online when its root lists, failed when it doesn't, and one that
// needs its login is not asked.
func TestServerStatusResetAndLaunchCheck(t *testing.T) {
	a := newTestAPI(t)
	a.gateway = &vfs.Gateway{BaseURL: "http://127.0.0.1:1"}
	_ = a.store.Update(func(st *store.State) {
		st.Settings.SearchIndexOff = true
		st.Servers = []store.MountServer{
			{ID: "ok", Name: "ok", Protocol: "本地", Path: t.TempDir(), Status: "error", LastError: "old"},
			{ID: "gone", Name: "gone", Protocol: "本地", Path: filepath.Join(t.TempDir(), "missing"), Status: "online"},
			{ID: "login", Name: "login", Protocol: "WebDAV", Host: "127.0.0.1", Port: 1, NeedsLogin: true, Status: "online"},
		}
	})
	a.ResetServerStatus()
	if s := statusOf(a, "ok"); s.Status != "idle" || s.LastError != "" {
		t.Fatalf("reset ok: %+v", s)
	}
	if s := statusOf(a, "gone"); s.Status != "idle" {
		t.Fatalf("reset gone: %+v", s)
	}
	if s := statusOf(a, "login"); s.Status != "error" || s.LastError == "" {
		t.Fatalf("needs login: %+v", s)
	}

	a.checkServers()
	if s := statusOf(a, "ok"); s.Status != "online" {
		t.Errorf("reachable: %+v", s)
	}
	if s := statusOf(a, "gone"); s.Status != "error" || s.LastError == "" {
		t.Errorf("unreachable: %+v", s)
	}
	if s := statusOf(a, "login"); s.Status != "error" {
		t.Errorf("needs login was checked: %+v", s)
	}
}

// The library scan asks a server only for folders in the library: one with
// none is not asked and its status is not touched (it was set online while
// unreachable); a refresh of it lists its root and records what happened.
func TestLibraryScanLeavesStatusOfServersOutsideLibrary(t *testing.T) {
	a := newTestAPI(t)
	a.gateway = &vfs.Gateway{BaseURL: "http://127.0.0.1:1"}
	missing := filepath.Join(t.TempDir(), "missing")
	_ = a.store.Update(func(st *store.State) {
		st.Settings.SearchIndexOff = true
		st.Servers = []store.MountServer{{ID: "gone", Name: "gone", Protocol: "本地", Path: missing, Status: "idle"}}
	})
	a.ScanAllSources()
	if s := statusOf(a, "gone"); s.Status != "idle" {
		t.Fatalf("scan touched it: %+v", s)
	}
	if _, err := a.BrowseServer("gone", ""); err == nil {
		t.Fatal("refresh of an unreachable server succeeded")
	}
	if s := statusOf(a, "gone"); s.Status != "error" {
		t.Fatalf("refresh: %+v", s)
	}
}
