package drives

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/sysproc"
)

const (
	adminUser = "admin"
	// startLimit is how long OpenList may take to answer at all; idleStop
	// is how long it is kept with nothing asked of it.
	startLimit = 20 * time.Second
	idleStop   = 10 * time.Minute
	// stateTTL is how long an answer about a drive's sign-in holds.
	stateTTL = 5 * time.Second
)

// ProgramDir is the extension's folder; ProgramValid checks one.
func ProgramDir(dataDir string) string { return filepath.Join(dataDir, "extensions", "cloud-drives") }

func programName() string {
	if runtime.GOOS == "windows" {
		return "openlist.exe"
	}
	return "openlist"
}

// Program is the extension's program.
func Program(dataDir string) string { return filepath.Join(ProgramDir(dataDir), programName()) }

// ProgramValid says dir holds the program.
func ProgramValid(dir string) bool {
	fi, err := os.Stat(filepath.Join(dir, programName()))
	return err == nil && fi.Mode().IsRegular() && fi.Size() > 1<<20
}

// Manager runs OpenList for one data folder.
type Manager struct {
	dir string        // OpenList's data, and ours about it
	bin func() string // the program ("" when it isn't installed)
	// On says the extension is switched on (nil: always).
	On func() bool
	// Started is told each time OpenList has been started (set before use).
	Started func()

	mu     sync.Mutex
	run    *process
	closed bool

	busy atomic.Int64 // answers being read
	used atomic.Int64 // when one was last asked for (Unix seconds)

	stateMu sync.Mutex
	states  map[string]driveState
}

type driveState struct {
	err error
	at  time.Time
}

// process is one OpenList that answers.
type process struct {
	port   int
	secret string
	pid    int
	cmd    *exec.Cmd     // nil: another process of the app started it
	gone   chan struct{} // closed when ours has ended

	tokenMu sync.Mutex
	token   string
}

func (p *process) alive() bool {
	select {
	case <-p.gone:
		return false
	default:
		return true
	}
}

// New is a manager for the app's data folder. Nothing starts yet.
func New(dataDir string) *Manager {
	return NewAt(filepath.Join(dataDir, "drives"), func() string {
		if !ProgramValid(ProgramDir(dataDir)) {
			return ""
		}
		return Program(dataDir)
	})
}

// NewAt is New with the folder and the program named (tests).
func NewAt(dir string, bin func() string) *Manager {
	return &Manager{dir: dir, bin: bin, states: map[string]driveState{}}
}

// Default is the app's manager, set once at launch (nil in tests that need
// none: every drive then answers ErrNoProgram).
var Default atomic.Pointer[Manager]

// runNote tells the app's other processes (extra players) where it listens.
type runNote struct {
	Port int `json:"port"`
	PID  int `json:"pid"`
}

func (m *Manager) notePath() string { return filepath.Join(m.dir, "run.json") }

// secret is OpenList's password on this computer, made once.
func (m *Manager) secret() (string, error) {
	p := filepath.Join(m.dir, "secret")
	if b, err := os.ReadFile(p); err == nil && len(strings.TrimSpace(string(b))) >= 32 {
		return strings.TrimSpace(string(b)), nil
	}
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	s := hex.EncodeToString(b[:])
	return s, os.WriteFile(p, []byte(s), 0o600)
}

// ensure gives the OpenList that answers, starting one when there is none.
func (m *Manager) ensure(ctx context.Context) (*process, error) {
	m.used.Store(time.Now().Unix())
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return nil, context.Canceled
	}
	if m.On != nil && !m.On() {
		return nil, ErrOff
	}
	if m.run != nil && m.run.alive() {
		return m.run, nil
	}
	m.run = nil
	bin := m.bin()
	if bin == "" {
		return nil, ErrNoProgram
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		return nil, err
	}
	secret, err := m.secret()
	if err != nil {
		return nil, err
	}
	if p := m.adopt(ctx, secret); p != nil {
		m.run = p
		return p, nil
	}
	p, err := m.start(ctx, bin, secret)
	if err != nil {
		return nil, err
	}
	m.run = p
	go m.watchIdle(p)
	if m.Started != nil {
		go m.Started()
	}
	return p, nil
}

// adopt finds the one another process of the app runs.
func (m *Manager) adopt(ctx context.Context, secret string) *process {
	var n runNote
	b, err := os.ReadFile(m.notePath())
	if err != nil || json.Unmarshal(b, &n) != nil || n.Port == 0 {
		return nil
	}
	if !dials(n.Port, 300*time.Millisecond) {
		return nil
	}
	// Whoever listens there has to take our password.
	p := &process{port: n.Port, pid: n.PID, secret: secret, gone: make(chan struct{})}
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, err := p.login(c); err != nil {
		return nil
	}
	return p
}

func dials(port int, wait time.Duration) bool {
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), wait)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func (m *Manager) start(ctx context.Context, bin, secret string) (*process, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()

	data := filepath.Join(m.dir, "openlist")
	if err := os.MkdirAll(data, 0o700); err != nil {
		return nil, err
	}
	if err := writeConfig(filepath.Join(data, "config.json"), port); err != nil {
		return nil, err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(bin, 0o755) // a zip packed on Windows doesn't say so
	}
	cmd := exec.Command(bin, "server", "--data", data)
	cmd.Dir = data
	// Settings of an OpenList of the user's own don't reach this one.
	for _, kv := range os.Environ() {
		if u := strings.ToUpper(kv); !strings.HasPrefix(u, "OPENLIST_") && !strings.HasPrefix(u, "ALIST_") {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "OPENLIST_ADMIN_PASSWORD="+secret)
	cmd = sysproc.Tied(cmd)
	if err := sysproc.StartTied(cmd); err != nil {
		return nil, err
	}
	p := &process{port: port, pid: cmd.Process.Pid, secret: secret, cmd: cmd, gone: make(chan struct{})}
	go func() {
		_ = cmd.Wait()
		close(p.gone)
	}()
	deadline := time.Now().Add(startLimit)
	for !dials(port, 200*time.Millisecond) {
		select {
		case <-p.gone:
			return nil, errors.New("OpenList ended while starting")
		case <-ctx.Done():
			p.stop()
			return nil, ctx.Err()
		case <-time.After(40 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			p.stop()
			return nil, errors.New("OpenList did not start in time")
		}
	}
	b, _ := json.Marshal(runNote{Port: port, PID: p.pid})
	_ = os.WriteFile(m.notePath(), b, 0o600)
	return p, nil
}

// writeConfig sets what matters in OpenList's config and leaves the rest:
// this computer only, no log files, none of its other servers. Its paths are
// written whole, so they are set anew: the data folder may have moved.
func writeConfig(path string, port int) error {
	c := map[string]any{}
	if b, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(b, &c)
	}
	part := func(name string) map[string]any {
		v, _ := c[name].(map[string]any)
		if v == nil {
			v = map[string]any{}
		}
		c[name] = v
		return v
	}
	s := part("scheme")
	s["address"], s["http_port"], s["https_port"], s["unix_file"] = "127.0.0.1", port, -1, ""
	dir := filepath.Dir(path)
	db := part("database")
	db["type"], db["db_file"] = "sqlite3", filepath.Join(dir, "data.db")
	c["temp_dir"], c["bleve_dir"] = filepath.Join(dir, "temp"), filepath.Join(dir, "bleve")
	l := part("log")
	l["enable"], l["name"] = false, filepath.Join(dir, "log", "log.log")
	for _, name := range []string{"s3", "ftp", "sftp", "mcp"} {
		part(name)["enable"] = false
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

func (p *process) stop() {
	if p.cmd == nil || !p.alive() {
		return
	}
	sysproc.KillTied(p.cmd)
	select {
	case <-p.gone:
	case <-time.After(3 * time.Second):
	}
}

// watchIdle ends p once nothing has been asked for a while.
func (m *Manager) watchIdle(p *process) {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-p.gone:
			return
		case <-t.C:
		}
		m.mu.Lock()
		idle := m.busy.Load() == 0 && time.Since(time.Unix(m.used.Load(), 0)) > idleStop
		if idle && m.run == p {
			m.run = nil
		}
		m.mu.Unlock()
		if idle {
			p.stop()
			return
		}
	}
}

// Stop ends OpenList (the extension is being replaced or removed); the next
// request starts it again.
func (m *Manager) Stop() {
	m.mu.Lock()
	p := m.run
	m.run = nil
	m.mu.Unlock()
	if p != nil {
		p.stop()
	}
}

// Close ends OpenList for good, with the app.
func (m *Manager) Close() {
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.Stop()
}

/* ---------- Requests ---------- */

// Transport sends requests to a drive's address to OpenList, and all others
// to Base.
type Transport struct{ Base http.RoundTripper }

// local reaches OpenList: this computer, never through a proxy.
var local = &http.Transport{
	DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
	MaxIdleConnsPerHost:   8,
	IdleConnTimeout:       60 * time.Second,
	ResponseHeaderTimeout: 45 * time.Second,
}

func (t Transport) RoundTrip(r *http.Request) (*http.Response, error) {
	host := r.URL.Hostname()
	if !IsHost(host) {
		return t.Base.RoundTrip(r)
	}
	m := Default.Load()
	if m == nil {
		return nil, ErrNoProgram
	}
	return m.roundTrip(r, host)
}

func (m *Manager) roundTrip(r *http.Request, host string) (*http.Response, error) {
	for attempt := 0; ; attempt++ {
		p, err := m.ensure(r.Context())
		if err != nil {
			return nil, err
		}
		q := r.Clone(r.Context())
		q.URL.Scheme, q.URL.Host, q.Host = "http", net.JoinHostPort("127.0.0.1", strconv.Itoa(p.port)), ""
		if attempt > 0 && r.GetBody != nil {
			if q.Body, err = r.GetBody(); err != nil {
				return nil, err
			}
		}
		q.SetBasicAuth(adminUser, p.secret)
		m.busy.Add(1)
		resp, err := local.RoundTrip(q)
		if err != nil {
			m.busy.Add(-1)
			if attempt == 0 && r.Context().Err() == nil && (r.Body == nil || r.GetBody != nil) && m.lost(p) {
				continue // it had ended: once more with a new one
			}
			return nil, err
		}
		resp.Request = r
		resp.Body = &counted{ReadCloser: resp.Body, m: m}
		if m.suspicious(r, resp, host) {
			if serr := m.State(r.Context(), host); serr != nil {
				resp.Body.Close()
				return nil, serr
			}
		}
		return resp, nil
	}
}

// lost says p no longer answers, and forgets it then.
func (m *Manager) lost(p *process) bool {
	if p.alive() && dials(p.port, 500*time.Millisecond) {
		return false
	}
	m.mu.Lock()
	if m.run == p {
		m.run = nil
	}
	m.mu.Unlock()
	return true
}

// suspicious says an answer may come from a drive that isn't signed in.
// OpenList's own words for that don't reach WebDAV.
func (m *Manager) suspicious(r *http.Request, resp *http.Response, host string) bool {
	switch {
	case resp.StatusCode < 400 || resp.StatusCode == http.StatusRequestedRangeNotSatisfiable:
		return false
	case resp.StatusCode == http.StatusNotFound:
		// A missing file is a missing file; a missing drive is not there.
		return strings.TrimRight(r.URL.Path, "/") == DavPath(host)
	}
	return true
}

// counted keeps OpenList running while an answer is read.
type counted struct {
	io.ReadCloser
	m    *Manager
	once sync.Once
}

func (c *counted) Close() error {
	c.once.Do(func() {
		c.m.busy.Add(-1)
		c.m.used.Store(time.Now().Unix())
	})
	return c.ReadCloser.Close()
}

/* ---------- OpenList's own API ---------- */

// apiError is an answer of OpenList's API other than a success.
type apiError struct {
	Code    int
	Message string
}

func (e *apiError) Error() string { return fmt.Sprintf("OpenList: %s (%d)", e.Message, e.Code) }

func (p *process) call(ctx context.Context, method, path, token string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = strings.NewReader(string(b))
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://127.0.0.1:"+strconv.Itoa(p.port)+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", token)
	}
	resp, err := local.RoundTrip(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	var r struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&r); err != nil {
		return &apiError{Code: resp.StatusCode, Message: "unreadable answer"}
	}
	if r.Code != 200 {
		return &apiError{Code: r.Code, Message: r.Message}
	}
	if out != nil {
		return json.Unmarshal(r.Data, out)
	}
	return nil
}

func (p *process) login(ctx context.Context) (string, error) {
	p.tokenMu.Lock()
	defer p.tokenMu.Unlock()
	if p.token != "" {
		return p.token, nil
	}
	var out struct {
		Token string `json:"token"`
	}
	if err := p.call(ctx, http.MethodPost, "/api/auth/login", "", map[string]string{"username": adminUser, "password": p.secret}, &out); err != nil {
		return "", err
	}
	p.token = out.Token
	return p.token, nil
}

// api calls OpenList as its administrator.
func (m *Manager) api(ctx context.Context, method, path string, in, out any) error {
	p, err := m.ensure(ctx)
	if err != nil {
		return err
	}
	for attempt := 0; ; attempt++ {
		token, err := p.login(ctx)
		if err != nil {
			return err
		}
		err = p.call(ctx, method, path, token, in, out)
		var ae *apiError
		if attempt == 0 && errors.As(err, &ae) && ae.Code == http.StatusUnauthorized {
			p.tokenMu.Lock()
			p.token = "" // it has run out
			p.tokenMu.Unlock()
			continue
		}
		return err
	}
}

// storage is a drive as OpenList keeps it.
type storage struct {
	ID              int    `json:"id,omitempty"`
	MountPath       string `json:"mount_path"`
	Driver          string `json:"driver"`
	CacheExpiration int    `json:"cache_expiration"`
	WebProxy        bool   `json:"web_proxy"`
	WebdavPolicy    string `json:"webdav_policy"`
	Status          string `json:"status,omitempty"`
	Addition        string `json:"addition"`
	Disabled        bool   `json:"disabled"`
}

func (m *Manager) storages(ctx context.Context) ([]storage, error) {
	var out struct {
		Content []storage `json:"content"`
	}
	err := m.api(ctx, http.MethodGet, "/api/admin/storage/list?page=1&per_page=1000", nil, &out)
	return out.Content, err
}

func (m *Manager) find(ctx context.Context, mount string) (*storage, error) {
	all, err := m.storages(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all {
		if all[i].MountPath == mount {
			return &all[i], nil
		}
	}
	return nil, nil
}

// Hosts are the addresses of the drives connected on this computer.
func (m *Manager) Hosts(ctx context.Context) ([]string, error) {
	all, err := m.storages(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, s := range all {
		if h := strings.TrimPrefix(s.MountPath, "/") + HostSuffix; IsHost(h) {
			out = append(out, h)
		}
	}
	return out, nil
}

// SignIn connects the drive at host with what its driver needs, new or in
// place of the sign-in it had.
func (m *Manager) SignIn(ctx context.Context, host, driver string, addition map[string]any) error {
	fresh, err := m.Try(ctx, host, driver, addition)
	if err != nil && fresh {
		// OpenList keeps a drive it could not open.
		_ = m.Remove(context.WithoutCancel(ctx), host)
	}
	return signInError(err)
}

// Try is SignIn for a driver that signs in by itself in several steps
// (FlowDriver): a drive that didn't open stays, to be tried again, and the
// error is the driver's own. fresh says there was no such drive before.
func (m *Manager) Try(ctx context.Context, host, driver string, addition map[string]any) (fresh bool, err error) {
	defer m.forget(host)
	old, err := m.find(ctx, mountOf(host))
	if err != nil {
		return false, err
	}
	add, err := json.Marshal(addition)
	if err != nil {
		return false, err
	}
	s := storage{MountPath: mountOf(host), Driver: driver, CacheExpiration: 30, WebProxy: true, WebdavPolicy: "native_proxy", Addition: string(add)}
	if old != nil && old.Driver == driver {
		s.ID = old.ID
		return false, m.api(ctx, http.MethodPost, "/api/admin/storage/update", s, nil)
	}
	return true, m.api(ctx, http.MethodPost, "/api/admin/storage/create", s, nil)
}

// DriverOf is the driver of the drive at host, "" when it isn't connected.
func (m *Manager) DriverOf(ctx context.Context, host string) (string, error) {
	s, err := m.find(ctx, mountOf(host))
	if err != nil || s == nil {
		return "", err
	}
	return s.Driver, nil
}

// Field is something a driver asks for.
type Field struct {
	Name     string `json:"name"`
	Type     string `json:"type"` // string, text, number, float, bool, select
	Default  string `json:"default"`
	Options  string `json:"options"` // of a select, comma-separated
	Required bool   `json:"required"`
	Help     string `json:"help"`
}

// Drivers are OpenList's drivers with what each asks for.
func (m *Manager) Drivers(ctx context.Context) (map[string][]Field, error) {
	var all map[string]struct {
		Additional []Field `json:"additional"`
	}
	if err := m.api(ctx, http.MethodGet, "/api/admin/driver/list", nil, &all); err != nil {
		return nil, err
	}
	out := make(map[string][]Field, len(all))
	for name, d := range all {
		out[name] = d.Additional
	}
	return out, nil
}

// Remove forgets the drive at host, with its sign-in.
func (m *Manager) Remove(ctx context.Context, host string) error {
	defer m.forget(host)
	s, err := m.find(ctx, mountOf(host))
	if err != nil || s == nil {
		return err
	}
	return m.api(ctx, http.MethodPost, "/api/admin/storage/delete?id="+strconv.Itoa(s.ID), nil, nil)
}

func (m *Manager) forget(host string) {
	m.stateMu.Lock()
	delete(m.states, host)
	m.stateMu.Unlock()
}

// State asks whether the drive at host is signed in: nil, ErrSignIn,
// ErrNoProgram, or what else is wrong with it.
func (m *Manager) State(ctx context.Context, host string) error {
	host = strings.ToLower(host)
	m.stateMu.Lock()
	st, ok := m.states[host]
	m.stateMu.Unlock()
	if ok && time.Since(st.at) < stateTTL {
		return st.err
	}
	err := m.state(ctx, host)
	if ctx.Err() == nil {
		m.stateMu.Lock()
		m.states[host] = driveState{err, time.Now()}
		m.stateMu.Unlock()
	}
	return err
}

func (m *Manager) state(ctx context.Context, host string) error {
	s, err := m.find(ctx, mountOf(host))
	if err != nil {
		return err
	}
	if s == nil {
		return ErrSignIn
	}
	in := map[string]any{"path": mountOf(host), "refresh": true, "page": 1, "per_page": 1}
	return signInError(m.api(ctx, http.MethodPost, "/api/fs/list", in, nil))
}

// signInError turns a drive's words for "not signed in" into ErrSignIn.
func signInError(err error) error {
	var ae *apiError
	if !errors.As(err, &ae) {
		return err
	}
	msg := strings.ToLower(ae.Message)
	for _, w := range []string{"require login", "not login", "need login", "login first", "please login", "unauthorized", "invalid cookie", "cookie is empty", "未登录", "请登录", "重新登录", "登录失效", "登录过期", "登录已过期"} {
		if strings.Contains(msg, w) {
			return fmt.Errorf("%w: %s", ErrSignIn, ae.Message)
		}
	}
	return err
}
