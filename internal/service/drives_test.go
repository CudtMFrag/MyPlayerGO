package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/drives"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// A drive goes to another computer of the account by its address, asks for a
// sign-in there, and keeps its records; nothing of the sign-in goes along.
func TestDriveSyncs(t *testing.T) {
	host := drives.NewHost("quark")
	srv := vfs.NormalizeServer(store.MountServer{ID: "a", Name: "夸克网盘", Protocol: "WebDAV", Scheme: "http", Host: host, Path: drives.DavPath(host), LibraryPaths: []string{"/电影"}})
	if !vfs.IsDrive(srv) || vfs.IsDrive(store.MountServer{Protocol: "WebDAV", Host: "nas.local"}) {
		t.Fatal("IsDrive")
	}
	one := newTestAPI(t)
	file := "http://" + host + drives.DavPath(host) + "/film.mkv"
	_ = one.store.Update(func(st *store.State) {
		st.Servers = []store.MountServer{srv}
		st.History = []store.HistoryEntry{{MediaID: "m", Title: "Film", Path: file, ServerID: "a", PlayedAt: 5, PositionSec: 60}}
	})
	c1 := newSyncCtx(one)
	servers, _ := collectServers(c1)
	history, _ := collectHistory(c1)
	if len(servers) != 1 || len(history) != 1 {
		t.Fatalf("%d servers, %d records", len(servers), len(history))
	}

	two := newTestAPI(t)
	c2 := newSyncCtx(two)
	set := func(items map[string]localItem) syncChanges {
		ch := syncChanges{Set: map[string]json.RawMessage{}}
		for k, v := range items {
			ch.Set[k] = v.V
		}
		return ch
	}
	applyServers(c2, set(servers))
	applyHistory(c2, set(history))
	st := two.store.Snapshot()
	if len(st.Servers) != 1 || len(st.History) != 1 {
		t.Fatalf("%+v %+v", st.Servers, st.History)
	}
	got := st.Servers[0]
	if got.Host != host || !got.NeedsLogin || got.LastError != needsLoginText(got) || !strings.Contains(got.LastError, "网盘") || len(got.LibraryPaths) != 1 {
		t.Fatalf("%+v", got)
	}
	if st.History[0].ServerID != got.ID || st.History[0].Path != file {
		t.Fatalf("%+v", st.History[0])
	}
	// Signed in there: the same server, no longer asking.
	got.NeedsLogin = false
	if saved, err := two.UpsertServer(got); err != nil || saved.NeedsLogin || serverIdentity(saved) != serverIdentity(srv) {
		t.Fatalf("%+v %v", saved, err)
	}
}

// Without the extension a sign-in says what is missing.
func TestDriveNeedsExtension(t *testing.T) {
	a := newTestAPI(t)
	if _, err := a.DriveSignInStart("quark", "", nil); err == nil || !strings.Contains(err.Error(), "网盘") {
		t.Fatal(err)
	}
	if _, err := a.DriveSignInStart("other", "", nil); err == nil {
		t.Fatal("an unknown drive")
	}
	if a.driveName("夸克网盘") != "夸克网盘" {
		t.Fatal(a.driveName("夸克网盘"))
	}
	_ = a.store.Update(func(st *store.State) { st.Servers = []store.MountServer{{ID: "x", Name: "夸克网盘"}} })
	if a.driveName("夸克网盘") != "夸克网盘 2" {
		t.Fatal(a.driveName("夸克网盘"))
	}
}

func names(fs []drives.Field) string {
	out := []string{}
	for _, f := range fs {
		out = append(out, f.Name)
	}
	return strings.Join(out, " ")
}

func TestDriveForm(t *testing.T) {
	f := driveFormOf("onedrive", "Onedrive", []drives.Field{
		{Name: "root_folder_path", Type: "string", Default: "/", Required: true}, {Name: "region", Type: "select", Default: "global", Options: "global,cn", Required: true},
		{Name: "api_url_address", Type: "string", Default: drives.TokenSite + "/onedrive/renewapi"}, {Name: "refresh_token", Type: "string", Required: true},
		{Name: "chunk_size", Type: "number", Default: "5"}, {Name: "order_by", Type: "select"}, {Name: "client_id", Type: "string"},
	})
	if names(f.Fields) != "region refresh_token" || names(f.More) != "root_folder_path api_url_address client_id" || f.TokenURL != drives.TokenSite {
		t.Fatalf("%s | %s | %s", names(f.Fields), names(f.More), f.TokenURL)
	}
	for _, c := range []struct {
		kind, v string
		want    any
		ok      bool
	}{{"bool", "true", true, true}, {"bool", "", false, true}, {"number", " 5 ", int64(5), true}, {"number", "", int64(0), false}, {"float", "1.5", 1.5, true}, {"string", "x", "x", true}, {"string", "", "", false}} {
		if v, ok := fieldValue(drives.Field{Type: c.kind}, c.v); v != c.want || ok != c.ok {
			t.Errorf("%+v: %v %v", c, v, ok)
		}
	}
}

func TestTokenOf(t *testing.T) {
	enc := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	if m, err := tokenOf(enc(`{"refresh_token":"r.1"}`)); err != nil || m["refresh_token"] != "r.1" {
		t.Fatal(m, err)
	}
	for _, bad := range []string{"", "%%%", enc(`{"message_err":"denied"}`), enc(`{}`)} {
		if _, err := tokenOf(bad); err == nil {
			t.Errorf("%q passed", bad)
		}
	}
}

func TestTidyDriverError(t *testing.T) {
	for in, want := range map[string]string{
		"OpenList: failed init storage but storage is already created: failed init storage: 密码错误 (500)": "密码错误",
		"need verify: \n<body><img src=\"data:…\"/></body>":                                             "need verify:",
	} {
		if got := tidyDriverError(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// 115's and 阿里云盘's codes, from stand-ins: shown, renewed once expired,
// scanned, confirmed.
func TestQRFlows(t *testing.T) {
	png := []byte("\x89PNG\r\n\x1a\n0000")
	codes, polls := 0, 0
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/1.0/web/1.0/token/":
			codes, polls = codes+1, 0
			fmt.Fprintf(w, `{"state":1,"data":{"uid":"u%d","time":17,"sign":"s"}}`, codes)
		case "/get/status/":
			polls++
			switch {
			case codes == 1:
				fmt.Fprint(w, `{"state":1,"data":{"status":-1}}`)
			case r.URL.Query().Get("uid") != "u2" || r.URL.Query().Get("time") != "17":
				fmt.Fprint(w, `{"state":0}`)
			default:
				fmt.Fprintf(w, `{"state":1,"data":{"status":%d}}`, min(polls, 2))
			}
		case "/alicloud/requests":
			codes, polls = codes+1, 0
			http.SetCookie(w, &http.Cookie{Name: "driver_txt", Value: "alicloud_qr"})
			fmt.Fprintf(w, `{"text":"http://%s/qr","sid":"sid"}`, r.Host)
		case "/alicloud/callback":
			polls++
			if c, err := r.Cookie("driver_txt"); err != nil || c.Value != "alicloud_qr" || r.URL.Query().Get("code") != "sid" {
				w.WriteHeader(401)
				fmt.Fprint(w, `{"text":"No Cookies"}`)
			} else if polls == 1 {
				w.WriteHeader(401)
				fmt.Fprint(w, `{"text":"Login failed:ScanSuccess"}`)
			} else {
				fmt.Fprint(w, `{"refresh_token":"r.t"}`)
			}
		default:
			_, _ = w.Write(png)
		}
	}))
	defer ts.Close()
	old115, oldAli := qr115API, aliyunTokens
	defer func() { qr115API, aliyunTokens = old115, oldAli }()
	qr115API, aliyunTokens = ts.URL, ts.URL

	j := &driveJob{kind: drives.Kind{ID: "115"}}
	got, err := signIn115(context.Background(), j)
	if err != nil || got["qrcode_token"] != "u2" || j.last.Phase != "scanned" || !strings.HasPrefix(j.qr(), "data:image/png;base64,") {
		t.Fatalf("%v %v %+v", got, err, j.last)
	}
	j = &driveJob{kind: drives.Kind{ID: "aliyun"}, opts: map[string]string{"space": "backup"}}
	got, err = signInAliyun(context.Background(), j)
	if err != nil || got["refresh_token"] != "r.t" || got["drive_type"] != "backup" || j.last.Phase != "scanned" {
		t.Fatalf("%v %v %+v", got, err, j.last)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := signIn115(ctx, j); err == nil {
		t.Fatal("a cancelled sign-in went on")
	}
}

func TestUsedDrives(t *testing.T) {
	a := newTestAPI(t)
	host := drives.NewHost("115")
	_ = a.store.Update(func(st *store.State) {
		st.Servers = []store.MountServer{{ID: "x", Protocol: "WebDAV", Scheme: "http", Host: host}, {ID: "y", Protocol: "WebDAV", Host: "nas.local"}}
	})
	used, ok := a.usedDrives()
	if !ok || len(used) != 1 || !used[host] {
		t.Fatal(used, ok)
	}
}

// Switched off, the extension stays installed and says why nothing opens.
func TestDriveSwitch(t *testing.T) {
	a := newTestAPI(t)
	p := drives.Program(a.store.DataDir)
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, make([]byte, 2<<20), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := a.drivesReady(); err != nil {
		t.Fatal(err)
	}
	exts := a.store.Snapshot().Extensions
	for i := range exts {
		if exts[i].ID == extDrives {
			exts[i].Enabled = false
		}
	}
	if err := a.saveExtensions(exts); err != nil {
		t.Fatal(err)
	}
	if DrivesOn(a.store) {
		t.Fatal("still on")
	}
	if _, err := a.DriveSignInStart("115", "", nil); err == nil || !strings.Contains(err.Error(), "已关闭") {
		t.Fatal(err)
	}
	m := drives.NewAt(t.TempDir(), func() string { return p })
	m.On = func() bool { return DrivesOn(a.store) }
	if err := m.State(context.Background(), drives.NewHost("115")); !errors.Is(err, drives.ErrOff) {
		t.Fatal(err)
	}
	for _, e := range a.store.Snapshot().Extensions {
		if e.ID == extDrives && !e.Installed {
			t.Fatal("switching off removed it")
		}
	}
}
