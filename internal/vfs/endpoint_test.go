package vfs

import (
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

func TestParseAddress(t *testing.T) {
	type want struct {
		scheme, host string
		port         int
		path         string
	}
	cases := []struct {
		proto, in string
		w         want
	}{
		{"SMB", "192.168.1.50", want{"", "192.168.1.50", 0, ""}},
		{"SMB", `\\nas\共享\01 电影 合集`, want{"", "nas", 0, "共享/01 电影 合集"}},
		{"SMB", "smb://nas.local:4455/Media/", want{"", "nas.local", 4455, "Media"}},
		{"Emby", "192.168.1.10:8096", want{"http", "192.168.1.10", 8096, ""}},
		{"Jellyfin", "https://media.example.com/jellyfin/", want{"https", "media.example.com", 0, "/jellyfin"}},
		{"WebDAV", "dav.example.com/remote.php/webdav", want{"https", "dav.example.com", 0, "/remote.php/webdav"}},
		{"NFS", "10.0.0.5:/export/films", want{"", "10.0.0.5", 0, "/export/films"}},
	}
	for _, c := range cases {
		s, h, p, pa := ParseAddress(c.proto, c.in)
		got := want{s, h, p, pa}
		if got != c.w {
			t.Errorf("ParseAddress(%s, %q) = %+v, want %+v", c.proto, c.in, got, c.w)
		}
	}
}

func TestMigrateAndDisplay(t *testing.T) {
	s := store.MountServer{Protocol: "SMB", Address: "192.168.1.50"}
	migrateServer(&s)
	if s.Host != "192.168.1.50" || s.Address != "smb://192.168.1.50" {
		t.Fatalf("migrate SMB: %+v", s)
	}
	e := store.MountServer{Protocol: "Emby", Address: "emby.local:8096"}
	migrateServer(&e)
	if e.Host != "emby.local" || e.Port != 0 || e.Scheme != "http" || DisplayAddress(e) != "http://emby.local:8096" {
		t.Fatalf("migrate Emby: %+v -> %s", e, DisplayAddress(e))
	}
	if got := EndpointOf(e).BaseURL("Emby"); got != "http://emby.local:8096" {
		t.Fatalf("base url %s", got)
	}
	share, rel := smbLocate(store.MountServer{Protocol: "SMB", Host: "h", Path: "Media/Movies"}, "/2024/x")
	if share != "Media" || rel != "Movies/2024/x" {
		t.Fatalf("smbLocate: %s %s", share, rel)
	}
	if share, _ := smbLocate(store.MountServer{Protocol: "SMB", Host: "h"}, "/"); share != "" {
		t.Fatalf("smbLocate root should list shares")
	}
}

func TestNaturalLess(t *testing.T) {
	if !naturalLess("E2", "E10") || naturalLess("E10", "E2") || !naturalLess("a", "B") {
		t.Fatal("natural order")
	}
}
