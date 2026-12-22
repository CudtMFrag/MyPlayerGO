package drives

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestHosts(t *testing.T) {
	h := NewHost("quark")
	if KindOf(h) != "quark" || !IsHost(strings.ToUpper(h)) || h == NewHost("quark") {
		t.Fatal(h)
	}
	for _, bad := range []string{"", "example.com", "drive.invalid", ".drive.invalid", "quark.drive.invalid", "-a.drive.invalid", "quark-.drive.invalid", "quark-a.b.drive.invalid", "quark-a.drive.invalid.example.com"} {
		if IsHost(bad) {
			t.Errorf("%q taken for a drive", bad)
		}
	}
	if DavPath("Quark-1A.drive.invalid") != "/dav/quark-1a" {
		t.Error(DavPath("Quark-1A.drive.invalid"))
	}
}

func TestKinds(t *testing.T) {
	seen := map[string]bool{}
	for _, k := range Kinds {
		if KindOf(NewHost(k.ID)) != k.ID || seen[k.ID] || k.Driver == "" || k.Flow == "" {
			t.Errorf("%+v", k)
		}
		seen[k.ID] = true
		if Offered(k.Driver) {
			t.Error(k.Driver, "is offered twice")
		}
	}
	for d, want := range map[string]bool{"Onedrive": true, "139Yun": true, "Cloudreve V4": true, "BrandNew Drive": true, "SMB": false, "115 Share": false, "PikPakShare": false, "Crypt": false, "网盘": false} {
		if Offered(d) != want {
			t.Error(d, !want)
		}
		if s := Slug(d); want && (KindOf(NewHost(s)) != s || seen[s]) {
			t.Error(d, s)
		}
	}
}

func TestSignInWords(t *testing.T) {
	for msg, want := range map[string]bool{"require login [guest]": true, "failed init storage: require login [guest]": true, "登录已过期，请重新登录": true, "file not found": false, "timeout": false} {
		if got := errors.Is(signInError(&apiError{Code: 500, Message: msg}), ErrSignIn); got != want {
			t.Errorf("%q: %v", msg, got)
		}
	}
	if err := signInError(io.EOF); err != io.EOF {
		t.Error(err)
	}
}

// Without the extension nothing starts, and other hosts go where they did.
func TestTransportWithoutProgram(t *testing.T) {
	old := Default.Load()
	defer Default.Store(old)
	Default.Store(NewAt(t.TempDir(), func() string { return "" }))
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = io.WriteString(w, "own") }))
	defer ts.Close()
	c := &http.Client{Transport: Transport{Base: http.DefaultTransport}}
	if resp, err := c.Get(ts.URL); err != nil {
		t.Fatal(err)
	} else {
		resp.Body.Close()
	}
	if _, err := c.Get("http://quark-1a.drive.invalid/dav/quark-1a/"); !errors.Is(err, ErrNoProgram) {
		t.Fatal(err)
	}
}

func TestConfigKeepsTheRest(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	_ = os.WriteFile(p, []byte(`{"jwt_secret":"keep","scheme":{"address":"0.0.0.0","http_port":5244,"force_https":false},"database":{"type":"sqlite3","db_file":"/old/data.db","table_prefix":"x_"},"s3":{"enable":true,"port":5246}}`), 0o600)
	if err := writeConfig(p, 4321); err != nil {
		t.Fatal(err)
	}
	var c struct {
		JWT    string `json:"jwt_secret"`
		Scheme struct {
			Address string `json:"address"`
			Port    int    `json:"http_port"`
		} `json:"scheme"`
		DB struct {
			File   string `json:"db_file"`
			Prefix string `json:"table_prefix"`
		} `json:"database"`
		S3 struct {
			Enable bool `json:"enable"`
			Port   int  `json:"port"`
		} `json:"s3"`
	}
	b, _ := os.ReadFile(p)
	if json.Unmarshal(b, &c) != nil || c.JWT != "keep" || c.Scheme.Address != "127.0.0.1" || c.Scheme.Port != 4321 || c.S3.Enable || c.S3.Port != 5246 ||
		c.DB.File != filepath.Join(filepath.Dir(p), "data.db") || c.DB.Prefix != "x_" {
		t.Fatalf("%s", b)
	}
}

// The whole way with a real OpenList whose Quark driver talks to a stand-in
// (_scratch/openlist: DRIVES_OPENLIST is the program, DRIVES_FAKE the
// stand-in's address): sign in, list, read, sign-in expired, restart.
func TestLiveOpenList(t *testing.T) {
	bin, fake := os.Getenv("DRIVES_OPENLIST"), os.Getenv("DRIVES_FAKE")
	if bin == "" {
		t.Skip()
	}
	set := func(q string) {
		resp, err := http.Get(fake + "/set?" + q)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	set("login=1")
	m := NewAt(filepath.Join(t.TempDir(), "drives"), func() string { return bin })
	defer m.Close()
	old := Default.Load()
	defer Default.Store(old)
	Default.Store(m)
	ctx := context.Background()
	host := "quark-0011223344.drive.invalid"
	base := "http://" + host + DavPath(host)
	c := &http.Client{Transport: Transport{Base: http.DefaultTransport}, Timeout: 40 * time.Second}
	do := func(method, url, rng string) (int, string, error) {
		req, _ := http.NewRequest(method, url, nil)
		req.Header.Set("Depth", "1")
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		resp, err := c.Do(req)
		if err != nil {
			return 0, "", err
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return resp.StatusCode, string(b), nil
	}

	if _, _, err := do("PROPFIND", base+"/", ""); !errors.Is(err, ErrSignIn) {
		t.Fatalf("before the sign-in: %v", err)
	}
	set("login=0")
	if err := m.SignIn(ctx, host, "Quark", map[string]any{"cookie": "bad=1", "root_folder_id": "0"}); !errors.Is(err, ErrSignIn) {
		t.Fatalf("a bad cookie: %v", err)
	}
	if s, err := m.find(ctx, mountOf(host)); err != nil || s != nil {
		t.Fatalf("a drive that didn't open stayed: %v %v", s, err)
	}
	set("login=1")
	if err := m.SignIn(ctx, host, "Quark", map[string]any{"cookie": "a=b", "root_folder_id": "0"}); err != nil {
		t.Fatal(err)
	}
	code, body, err := do("PROPFIND", base+"/", "")
	if err != nil || code != 207 || !strings.Contains(body, "film.mkv") {
		t.Fatalf("%d %v %.300s", code, err, body)
	}
	if code, body, err = do("GET", base+"/film.mkv", "bytes=100-1099"); err != nil || code != 206 || len(body) != 1000 {
		t.Fatalf("%d %v %d bytes", code, err, len(body))
	}
	if code, _, err = do("GET", base+"/none.mkv", ""); err != nil || code != 404 {
		t.Fatalf("a missing file: %d %v", code, err)
	}

	// OpenList dies: the next request starts it again, the drive with it.
	pid := m.run.pid
	_ = m.run.cmd.Process.Kill()
	time.Sleep(300 * time.Millisecond)
	start := time.Now()
	if code, _, err = do("PROPFIND", base+"/", ""); err != nil || code != 207 || m.run.pid == pid {
		t.Fatalf("after a crash: %d %v", code, err)
	}
	t.Logf("back after %v", time.Since(start).Round(10*time.Millisecond))

	// A second process of the app uses the same one.
	m2 := NewAt(m.dir, func() string { return bin })
	if p, err := m2.ensure(ctx); err != nil || p.port != m.run.port || p.cmd != nil {
		t.Fatalf("not shared: %+v %v", p, err)
	}

	// The sign-in expires, and is renewed for the same drive.
	set("login=0")
	m.forget(host)
	if err := m.State(ctx, host); !errors.Is(err, ErrSignIn) {
		t.Fatalf("expired: %v", err)
	}
	set("login=1")
	if err := m.SignIn(ctx, host, "Quark", map[string]any{"cookie": "a=c", "root_folder_id": "0"}); err != nil {
		t.Fatal(err)
	}
	if err := m.State(ctx, host); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove(ctx, host); err != nil {
		t.Fatal(err)
	}
	if err := m.State(ctx, host); !errors.Is(err, ErrSignIn) {
		t.Fatalf("removed: %v", err)
	}
	m.Close()
	if dials(m2.run.port, 300*time.Millisecond) {
		t.Error("still running after the app")
	}
}
