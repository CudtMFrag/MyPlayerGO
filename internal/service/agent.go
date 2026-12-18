package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
)

func agentT(key string, args ...any) string { return i18n.T(key, args...) }

// AI 接入: a small HTTP API the running app serves on 127.0.0.1, so any AI
// agent with a shell or an HTTP tool (curl, Invoke-RestMethod) can drive
// the player and the library with nothing installed. Off by default; a
// bearer token guards it, browsers are turned away (no CORS, no Origin),
// a read-only switch blocks every change, and destructive actions wait for
// the user's click in the library window. Only the main process serves it
// (extra players never start it). The actions live in agent_actions.go.
//
// Its settings live in data/agent.json, apart from state.json: the token
// never rides along in a config export, and no 恢复默认 scope touches it
// except the page's own ("agent").

const (
	agentDefaultPort = 47800
	// agentPortTries: when the port is taken, the next ones are tried.
	agentPortTries = 20
	agentMaxBody   = 64 << 10
	agentActivityN = 40
	// agentConfirmTTL: how long a destructive action waits for the user.
	agentConfirmTTL = 2 * time.Minute
)

type agentConfig struct {
	Enabled  bool   `json:"enabled"`
	Port     int    `json:"port"`
	ReadOnly bool   `json:"readOnly"`
	Token    string `json:"token"`
	// AllowOrigins are browser origins let through (none by default; not in
	// the UI: a web page must never drive the player unless the user edits
	// the file on purpose).
	AllowOrigins []string `json:"allowOrigins,omitempty"`
}

// AgentActivity is one call in the recent-activity list: what and when,
// never its arguments.
type AgentActivity struct {
	At     int64  `json:"at"`
	Action string `json:"action"`
	// Result: ok, error, denied (auth / origin), read_only, rate_limited,
	// needs_confirmation, confirmed, cancelled, expired, unknown.
	Result string `json:"result"`
}

// AgentState is what the settings page shows.
type AgentState struct {
	// Available: this process can serve the API (not an extra player).
	Available bool `json:"available"`
	Enabled   bool `json:"enabled"`
	Listening bool `json:"listening"`
	// Port is the port in use while listening, else the configured one;
	// ConfigPort is the configured one (they differ when it was taken).
	Port       int             `json:"port"`
	ConfigPort int             `json:"configPort"`
	ReadOnly   bool            `json:"readOnly"`
	Token      string          `json:"token"`
	Error      string          `json:"error,omitempty"`
	Activity   []AgentActivity `json:"activity"`
	Pending    []AgentConfirm  `json:"pending"`
}

// AgentConfirm is a destructive action an agent asked for, shown in the
// library window until the user confirms or cancels it.
type AgentConfirm struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	// Title and Detail describe it in the UI's language.
	Title     string `json:"title"`
	Detail    string `json:"detail"`
	CreatedAt int64  `json:"createdAt"`
	ExpiresAt int64  `json:"expiresAt"`
}

var (
	// AgentStateEvent tells the settings page the API's state changed.
	AgentStateEvent = mygo.NewEvent[AgentState]("myplayergo:agent-state")
	// AgentConfirmEvent asks the library window to show a confirmation.
	AgentConfirmEvent = mygo.NewEvent[AgentConfirm]("myplayergo:agent-confirm")
	// AgentConfirmDoneEvent closes a confirmation (answered or expired).
	AgentConfirmDoneEvent = mygo.NewEvent[string]("myplayergo:agent-confirm-done")
)

type agentPending struct {
	AgentConfirm
	run    func() (any, error)
	status string // pending, confirmed, cancelled, expired
	result any
	err    string
}

type agentServer struct {
	a    *AppAPI
	path string

	mu       sync.Mutex
	cfg      agentConfig
	srv      *http.Server
	port     int
	err      string
	activity []AgentActivity
	pending  map[string]*agentPending
	refs     agentRefs
	limit    agentLimiter
	// noEmit: tests run without windows.
	noEmit bool
}

var (
	agentOnce sync.Once
	agentInst *agentServer
)

// agent returns the API's server (created on first use, not started).
func (a *AppAPI) agent() *agentServer {
	agentOnce.Do(func() {
		agentInst = newAgentServer(a, filepath.Join(a.store.DataDir, "agent.json"))
	})
	return agentInst
}

func newAgentServer(a *AppAPI, path string) *agentServer {
	s := &agentServer{a: a, path: path, pending: map[string]*agentPending{}}
	s.cfg = agentConfig{Port: agentDefaultPort}
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &s.cfg)
	}
	if s.cfg.Port <= 0 || s.cfg.Port > 65535 {
		s.cfg.Port = agentDefaultPort
	}
	s.limit = newAgentLimiter(20, 40)
	return s
}

// StartAgentAPI serves the API if the user turned it on (main process only:
// cmd/myplayergo never calls it for an extra player).
func StartAgentAPI(a *AppAPI) {
	if a.isInstance() || a.store.ReadOnly {
		return
	}
	s := a.agent()
	s.mu.Lock()
	on := s.cfg.Enabled
	s.mu.Unlock()
	if on {
		_ = s.start()
	}
}

func agentNewToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return "mpg_" + hex.EncodeToString(b)
}

// save writes agent.json (callers hold s.mu).
func (s *agentServer) saveLocked() error {
	raw, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// start listens on the configured port, or the next free one.
func (s *agentServer) start() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.srv != nil {
		return nil
	}
	if s.cfg.Token == "" {
		s.cfg.Token = agentNewToken()
		_ = s.saveLocked()
	}
	var ln net.Listener
	var err error
	for i := 0; i < agentPortTries && s.cfg.Port+i <= 65535; i++ {
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", s.cfg.Port+i))
		if err == nil {
			break
		}
	}
	if err != nil {
		s.err = err.Error()
		s.emitLocked()
		return err
	}
	s.port = ln.Addr().(*net.TCPAddr).Port
	s.err = ""
	s.srv = &http.Server{
		Handler:           s,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		// Long enough for a play that waits for a media server.
		WriteTimeout: 60 * time.Second,
		IdleTimeout:  60 * time.Second,
	}
	srv := s.srv
	go func() { _ = srv.Serve(ln) }()
	s.emitLocked()
	return nil
}

func (s *agentServer) stop() {
	s.mu.Lock()
	srv := s.srv
	s.srv = nil
	s.port = 0
	s.mu.Unlock()
	if srv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
	s.mu.Lock()
	s.emitLocked()
	s.mu.Unlock()
}

func (s *agentServer) stateLocked() AgentState {
	st := AgentState{
		Available:  true,
		Enabled:    s.cfg.Enabled,
		Listening:  s.srv != nil,
		Port:       s.cfg.Port,
		ConfigPort: s.cfg.Port,
		ReadOnly:   s.cfg.ReadOnly,
		Token:      s.cfg.Token,
		Error:      s.err,
		Activity:   append([]AgentActivity{}, s.activity...),
		Pending:    []AgentConfirm{},
	}
	if s.srv != nil {
		st.Port = s.port
	}
	for _, p := range s.pending {
		if p.status == "pending" {
			st.Pending = append(st.Pending, p.AgentConfirm)
		}
	}
	return st
}

func (s *agentServer) emitLocked() {
	if s.noEmit {
		return
	}
	st := s.stateLocked()
	go AgentStateEvent.Broadcast(st)
}

// log records a call in the recent-activity list (newest first).
func (s *agentServer) log(action, result string) {
	if len(action) > 48 {
		action = action[:48]
	}
	s.mu.Lock()
	s.activity = append([]AgentActivity{{At: time.Now().UnixMilli(), Action: action, Result: result}}, s.activity...)
	if len(s.activity) > agentActivityN {
		s.activity = s.activity[:agentActivityN]
	}
	s.emitLocked()
	s.mu.Unlock()
}

/* ---------- HTTP ---------- */

type agentError struct {
	status int
	code   string
	msg    string
}

func (e *agentError) Error() string { return e.msg }

func agentErr(status int, code, msg string) *agentError {
	return &agentError{status: status, code: code, msg: msg}
}

func writeAgentJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func writeAgentErr(w http.ResponseWriter, e *agentError) {
	writeAgentJSON(w, e.status, map[string]any{"status": "error", "error": map[string]string{"code": e.code, "message": e.msg}})
}

// guard turns away what must never reach an action: a browser page (an
// Origin header, a cross-site fetch, a foreign Host: DNS rebinding) and a
// call without the token.
func (s *agentServer) guard(r *http.Request) *agentError {
	s.mu.Lock()
	token, allow, port := s.cfg.Token, s.cfg.AllowOrigins, s.port
	s.mu.Unlock()
	if o := r.Header.Get("Origin"); o != "" && !agentOriginAllowed(o, allow) {
		return agentErr(http.StatusForbidden, "origin_forbidden", "browser requests are not accepted")
	}
	if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "none" && site != "same-origin" && r.Header.Get("Origin") == "" {
		return agentErr(http.StatusForbidden, "origin_forbidden", "browser requests are not accepted")
	}
	if !agentHostOK(r.Host, port) {
		return agentErr(http.StatusForbidden, "host_forbidden", "use http://127.0.0.1:"+strconv.Itoa(port))
	}
	if token == "" || !agentTokenOK(r, token) {
		return agentErr(http.StatusUnauthorized, "unauthorized", "missing or wrong token: send the header Authorization: Bearer <token>")
	}
	return nil
}

func agentOriginAllowed(origin string, allow []string) bool {
	for _, a := range allow {
		if a != "" && strings.EqualFold(strings.TrimRight(a, "/"), strings.TrimRight(origin, "/")) {
			return true
		}
	}
	return false
}

// agentHostOK: the Host header names this machine's loopback (a page on a
// rebinding domain sends its own name).
func agentHostOK(host string, port int) bool {
	h, p, err := net.SplitHostPort(host)
	if err != nil {
		h, p = host, ""
	}
	if p != "" && port > 0 && p != strconv.Itoa(port) {
		return false
	}
	switch strings.ToLower(h) {
	case "127.0.0.1", "localhost", "[::1]", "::1":
		return true
	}
	return false
}

func agentTokenOK(r *http.Request, token string) bool {
	got := ""
	if h := r.Header.Get("Authorization"); h != "" {
		if after, ok := strings.CutPrefix(h, "Bearer "); ok {
			got = strings.TrimSpace(after)
		} else if after, ok := strings.CutPrefix(h, "bearer "); ok {
			got = strings.TrimSpace(after)
		}
	}
	if got == "" {
		got = strings.TrimSpace(r.Header.Get("X-MyPlayerGO-Token"))
	}
	return got != "" && subtle.ConstantTimeCompare([]byte(got), []byte(token)) == 1
}

func (s *agentServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	name := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api"), "/")
	if !strings.HasPrefix(r.URL.Path, "/api") {
		writeAgentErr(w, agentErr(http.StatusNotFound, "not_found", "the API lives under /api"))
		return
	}
	logName := name
	if logName == "" {
		logName = "api"
	}
	if r.Method == http.MethodOptions {
		// No CORS: a preflight never succeeds.
		s.log(logName, "denied")
		writeAgentErr(w, agentErr(http.StatusForbidden, "origin_forbidden", "browser requests are not accepted"))
		return
	}
	if e := s.guard(r); e != nil {
		s.log(logName, "denied")
		writeAgentErr(w, e)
		return
	}
	if !s.limit.allow() {
		s.log(logName, "rate_limited")
		writeAgentErr(w, agentErr(http.StatusTooManyRequests, "rate_limited", "too many requests; slow down"))
		return
	}
	if name == "" {
		if r.Method != http.MethodGet {
			writeAgentErr(w, agentErr(http.StatusMethodNotAllowed, "method_not_allowed", "use GET /api"))
			return
		}
		s.log("api", "ok")
		writeAgentJSON(w, http.StatusOK, s.describe())
		return
	}
	act, ok := agentActionByName(name)
	if !ok {
		s.log(name, "unknown")
		writeAgentErr(w, agentErr(http.StatusNotFound, "unknown_action", "no action "+strconv.Quote(name)+"; GET /api lists them"))
		return
	}
	params, perr := agentParams(r, act)
	if perr != nil {
		s.log(name, "error")
		writeAgentErr(w, perr)
		return
	}
	res, status, err := s.call(act, params)
	if err != nil {
		var ae *agentError
		if !errors.As(err, &ae) {
			ae = agentErr(http.StatusBadRequest, "failed", err.Error())
		}
		result := "error"
		if ae.code == "read_only" || ae.code == "confirmation_pending" {
			result = ae.code
		}
		s.log(name, result)
		writeAgentErr(w, ae)
		return
	}
	s.log(name, status)
	if status == "needs_confirmation" {
		writeAgentJSON(w, http.StatusAccepted, res)
		return
	}
	writeAgentJSON(w, http.StatusOK, map[string]any{"status": "ok", "result": res})
}

// agentParams reads an action's parameters: a JSON object in the body
// (POST), or the query string (GET; each value read as JSON when it parses,
// else as text).
func agentParams(r *http.Request, act *agentAction) (map[string]any, *agentError) {
	out := map[string]any{}
	switch r.Method {
	case http.MethodGet:
		if act.mutates {
			return nil, agentErr(http.StatusMethodNotAllowed, "method_not_allowed", "this action changes something: use POST with a JSON body")
		}
		for k, vs := range r.URL.Query() {
			if len(vs) == 0 {
				continue
			}
			var v any
			if json.Unmarshal([]byte(vs[0]), &v) == nil {
				out[k] = v
			} else {
				out[k] = vs[0]
			}
		}
	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, agentMaxBody+1))
		if err != nil {
			return nil, agentErr(http.StatusBadRequest, "bad_request", "could not read the body")
		}
		if len(body) > agentMaxBody {
			return nil, agentErr(http.StatusRequestEntityTooLarge, "too_large", "the body is too large")
		}
		if s := strings.TrimSpace(string(body)); s != "" {
			if err := json.Unmarshal(body, &out); err != nil {
				return nil, agentErr(http.StatusBadRequest, "bad_json", "the body must be a JSON object: "+err.Error())
			}
		}
	default:
		return nil, agentErr(http.StatusMethodNotAllowed, "method_not_allowed", "use GET or POST")
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// call runs an action: read-only mode and confirmation are applied here.
func (s *agentServer) call(act *agentAction, p map[string]any) (any, string, error) {
	s.mu.Lock()
	ro := s.cfg.ReadOnly
	s.mu.Unlock()
	if ro && act.mutates {
		return nil, "", agentErr(http.StatusForbidden, "read_only", "read-only mode is on in MyPlayerGO's settings (AI 接入); only reading actions work")
	}
	if err := checkParams(act, p); err != nil {
		return nil, "", err
	}
	if act.confirm != nil {
		title, detail, run, err := act.confirm(s, p)
		if err != nil {
			return nil, "", err
		}
		c, err := s.ask(act.name, title, detail, run)
		if err != nil {
			return nil, "", err
		}
		return map[string]any{
			"status":    "needs_confirmation",
			"confirmId": c.ID,
			"message":   "MyPlayerGO is asking the user to confirm this in its window. Nothing has happened yet. Tell the user, then poll POST /api/confirmation_status {\"id\":\"" + c.ID + "\"}.",
			"expiresAt": c.ExpiresAt,
		}, "needs_confirmation", nil
	}
	res, err := act.run(s, p)
	return res, "ok", err
}

/* ---------- confirmation ---------- */

// ask registers a destructive action and shows its confirmation in the
// library window. One waits at a time.
func (s *agentServer) ask(action, title, detail string, run func() (any, error)) (AgentConfirm, error) {
	now := time.Now()
	s.mu.Lock()
	s.expireLocked(now)
	for _, p := range s.pending {
		if p.status == "pending" {
			s.mu.Unlock()
			return AgentConfirm{}, agentErr(http.StatusConflict, "confirmation_pending", "another action is already waiting for the user's confirmation ("+p.ID+")")
		}
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	c := AgentConfirm{ID: "c_" + hex.EncodeToString(b), Action: action, Title: title, Detail: detail, CreatedAt: now.UnixMilli(), ExpiresAt: now.Add(agentConfirmTTL).UnixMilli()}
	s.pending[c.ID] = &agentPending{AgentConfirm: c, run: run, status: "pending"}
	s.emitLocked()
	noEmit := s.noEmit
	s.mu.Unlock()
	if !noEmit {
		s.a.ShowMainWindow()
		s.a.mu.Lock()
		mw := s.a.mainWin
		s.a.mu.Unlock()
		if mw != nil && !mw.IsDestroyed() {
			_ = AgentConfirmEvent.Emit(mw, c)
		}
	}
	time.AfterFunc(agentConfirmTTL+time.Second, func() {
		s.mu.Lock()
		s.expireLocked(time.Now())
		s.mu.Unlock()
	})
	return c, nil
}

// expireLocked drops answers older than ten minutes and expires what waited too long.
func (s *agentServer) expireLocked(now time.Time) {
	for id, p := range s.pending {
		switch {
		case p.status == "pending" && now.UnixMilli() > p.ExpiresAt:
			p.status = "expired"
			s.activity = append([]AgentActivity{{At: now.UnixMilli(), Action: p.Action, Result: "expired"}}, s.activity...)
			if !s.noEmit {
				go AgentConfirmDoneEvent.Broadcast(id)
			}
			s.emitLocked()
		case p.status != "pending" && now.UnixMilli() > p.ExpiresAt+int64(10*time.Minute/time.Millisecond):
			delete(s.pending, id)
		}
	}
}

// answer runs (ok) or drops a waiting action: only the user's click in the
// library window calls it (AgentConfirmAnswer), never the HTTP API.
func (s *agentServer) answer(id string, ok bool) error {
	s.mu.Lock()
	s.expireLocked(time.Now())
	p := s.pending[id]
	if p == nil || p.status != "pending" {
		s.mu.Unlock()
		return errors.New("this request is no longer waiting")
	}
	if !ok {
		p.status = "cancelled"
		s.mu.Unlock()
		s.log(p.Action, "cancelled")
		if !s.noEmit {
			AgentConfirmDoneEvent.Broadcast(id)
		}
		return nil
	}
	p.status = "running"
	run := p.run
	s.mu.Unlock()
	res, err := run()
	s.mu.Lock()
	p.status, p.result = "confirmed", res
	if err != nil {
		p.err = err.Error()
	}
	s.mu.Unlock()
	s.log(p.Action, "confirmed")
	if !s.noEmit {
		AgentConfirmDoneEvent.Broadcast(id)
	}
	return err
}

func (s *agentServer) confirmStatus(id string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(time.Now())
	p := s.pending[id]
	if p == nil {
		return nil, agentErr(http.StatusNotFound, "unknown_confirmation", "no such confirmation (they are kept for ten minutes)")
	}
	out := map[string]any{"id": p.ID, "action": p.Action, "state": p.status}
	if p.status == "confirmed" {
		out["result"] = p.result
		if p.err != "" {
			out["error"] = p.err
		}
	}
	return out, nil
}

/* ---------- rate limit ---------- */

// agentLimiter is a token bucket: rate a second, up to burst at once.
type agentLimiter struct {
	mu     sync.Mutex
	rate   float64
	burst  float64
	tokens float64
	last   time.Time
}

func newAgentLimiter(rate, burst float64) agentLimiter {
	return agentLimiter{rate: rate, burst: burst, tokens: burst}
}

func (l *agentLimiter) allow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if !l.last.IsZero() {
		l.tokens = min(l.burst, l.tokens+now.Sub(l.last).Seconds()*l.rate)
	}
	l.last = now
	if l.tokens < 1 {
		return false
	}
	l.tokens--
	return true
}

/* ---------- references ---------- */

// agentRefs hands agents short ids for playable items (a folder entry, a
// recently added film) so stream addresses, which may carry a media
// server's key, never leave the app.
type agentRefs struct {
	seq   int
	items map[string]agentRefItem
	order []string
}

type agentRefItem struct {
	Path, Title, ServerID, MediaID, RemoteID, LogoURL string
	HasBlurayMenu                                     bool
}

const agentRefsMax = 3000

func (s *agentServer) ref(it agentRefItem) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refs.items == nil {
		s.refs.items = map[string]agentRefItem{}
	}
	s.refs.seq++
	id := "r" + strconv.Itoa(s.refs.seq)
	s.refs.items[id] = it
	s.refs.order = append(s.refs.order, id)
	if len(s.refs.order) > agentRefsMax {
		drop := s.refs.order[0]
		s.refs.order = s.refs.order[1:]
		delete(s.refs.items, drop)
	}
	return id
}

func (s *agentServer) lookupRef(id string) (agentRefItem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	it, ok := s.refs.items[id]
	return it, ok
}

/* ---------- the settings page (RPCs) ---------- */

// AgentGetState reports the API's state for the AI 接入 page.
func (a *AppAPI) AgentGetState() AgentState {
	if a.isInstance() || a.store.ReadOnly {
		return AgentState{Activity: []AgentActivity{}, Pending: []AgentConfirm{}}
	}
	s := a.agent()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expireLocked(time.Now())
	return s.stateLocked()
}

// AgentSetEnabled turns the API on (a token is made the first time) or off.
func (a *AppAPI) AgentSetEnabled(on bool) (AgentState, error) {
	if a.isInstance() || a.store.ReadOnly {
		return a.AgentGetState(), errors.New("not available in an extra player")
	}
	s := a.agent()
	s.mu.Lock()
	s.cfg.Enabled = on
	if on && s.cfg.Token == "" {
		s.cfg.Token = agentNewToken()
	}
	err := s.saveLocked()
	s.mu.Unlock()
	if on {
		if e := s.start(); e != nil && err == nil {
			err = e
		}
	} else {
		s.stop()
	}
	return a.AgentGetState(), err
}

// AgentSetReadOnly switches 只读模式.
func (a *AppAPI) AgentSetReadOnly(on bool) (AgentState, error) {
	s := a.agent()
	s.mu.Lock()
	s.cfg.ReadOnly = on
	err := s.saveLocked()
	s.emitLocked()
	s.mu.Unlock()
	return a.AgentGetState(), err
}

// AgentSetPort changes the port (the server restarts on it when on).
func (a *AppAPI) AgentSetPort(port int) (AgentState, error) {
	if port < 1024 || port > 65535 {
		return a.AgentGetState(), errors.New("port must be 1024-65535")
	}
	s := a.agent()
	s.mu.Lock()
	s.cfg.Port = port
	err := s.saveLocked()
	on := s.cfg.Enabled
	s.mu.Unlock()
	if on {
		s.stop()
		if e := s.start(); e != nil && err == nil {
			err = e
		}
	}
	return a.AgentGetState(), err
}

// AgentRegenerateToken replaces the token: agents holding the old one stop
// working at once.
func (a *AppAPI) AgentRegenerateToken() (AgentState, error) {
	s := a.agent()
	s.mu.Lock()
	s.cfg.Token = agentNewToken()
	err := s.saveLocked()
	s.emitLocked()
	s.mu.Unlock()
	return a.AgentGetState(), err
}

// AgentConfirmAnswer is the user's answer to a destructive action an agent
// asked for (the library window's dialog).
func (a *AppAPI) AgentConfirmAnswer(id string, ok bool) error {
	return a.agent().answer(id, ok)
}

// agentReset is the AI 接入 page's 恢复默认: off, default port, read-only
// off, and a new token (the only reset that touches it).
func (a *AppAPI) agentReset() error {
	s := a.agent()
	s.stop()
	s.mu.Lock()
	s.cfg = agentConfig{Port: agentDefaultPort, Token: agentNewToken()}
	err := s.saveLocked()
	s.emitLocked()
	s.mu.Unlock()
	return err
}

// agentBaseURL is where the API answers (for the prompt the page copies).
func agentBaseURL(port int) string {
	return (&url.URL{Scheme: "http", Host: "127.0.0.1:" + strconv.Itoa(port)}).String()
}
