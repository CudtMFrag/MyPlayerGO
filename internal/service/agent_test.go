package service

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// newTestAgent builds an agent server over a fresh state, without windows
// or mpv (only actions that read the store are called).
func newTestAgent(t *testing.T) (*agentServer, *AppAPI) {
	t.Helper()
	dir := t.TempDir()
	st := store.NewManager(dir)
	a := &AppAPI{store: st, mpv: mpv.NewController(dir, st, nil)}
	s := newAgentServer(a, filepath.Join(dir, "data", "agent.json"))
	s.noEmit = true
	s.cfg.Token = "mpg_test"
	s.port = 47800
	return s, a
}

func agentReq(method, path, body string, hdr map[string]string) *http.Request {
	r := httptest.NewRequest(method, "http://127.0.0.1:47800"+path, strings.NewReader(body))
	r.Host = "127.0.0.1:47800"
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	return r
}

func serve(s *agentServer, r *http.Request) (int, map[string]any) {
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

var auth = map[string]string{"Authorization": "Bearer mpg_test"}

func TestAgentAuth(t *testing.T) {
	s, _ := newTestAgent(t)
	if code, _ := serve(s, agentReq("GET", "/api", "", nil)); code != http.StatusUnauthorized {
		t.Fatalf("no token: got %d, want 401", code)
	}
	if code, _ := serve(s, agentReq("GET", "/api", "", map[string]string{"Authorization": "Bearer wrong"})); code != http.StatusUnauthorized {
		t.Fatalf("bad token: got %d, want 401", code)
	}
	if code, _ := serve(s, agentReq("GET", "/api", "", map[string]string{"Authorization": "Basic mpg_test"})); code != http.StatusUnauthorized {
		t.Fatalf("basic scheme: got %d, want 401", code)
	}
	code, out := serve(s, agentReq("GET", "/api", "", auth))
	if code != http.StatusOK || out["app"] != "MyPlayerGO" {
		t.Fatalf("good token: got %d %v", code, out)
	}
	if code, _ := serve(s, agentReq("GET", "/api", "", map[string]string{"X-MyPlayerGO-Token": "mpg_test"})); code != http.StatusOK {
		t.Fatalf("token header: got %d, want 200", code)
	}
	// An empty configured token never matches.
	s.cfg.Token = ""
	if code, _ := serve(s, agentReq("GET", "/api", "", map[string]string{"Authorization": "Bearer "})); code != http.StatusUnauthorized {
		t.Fatalf("empty token: got %d, want 401", code)
	}
}

func TestAgentRejectsBrowsers(t *testing.T) {
	s, _ := newTestAgent(t)
	with := func(k, v string) map[string]string { return map[string]string{"Authorization": "Bearer mpg_test", k: v} }
	if code, _ := serve(s, agentReq("GET", "/api", "", with("Origin", "https://evil.example"))); code != http.StatusForbidden {
		t.Fatalf("Origin: got %d, want 403", code)
	}
	if code, _ := serve(s, agentReq("GET", "/api", "", with("Origin", "null"))); code != http.StatusForbidden {
		t.Fatalf("Origin null: got %d, want 403", code)
	}
	if code, _ := serve(s, agentReq("GET", "/api", "", with("Sec-Fetch-Site", "cross-site"))); code != http.StatusForbidden {
		t.Fatalf("Sec-Fetch-Site: got %d, want 403", code)
	}
	if code, _ := serve(s, agentReq("OPTIONS", "/api/status", "", with("Origin", "https://evil.example"))); code != http.StatusForbidden {
		t.Fatalf("preflight: got %d, want 403", code)
	}
	r := agentReq("GET", "/api", "", auth)
	r.Host = "evil.example:47800" // DNS rebinding
	if code, _ := serve(s, r); code != http.StatusForbidden {
		t.Fatalf("foreign Host: got %d, want 403", code)
	}
	// No CORS header is ever sent.
	w := httptest.NewRecorder()
	s.ServeHTTP(w, agentReq("GET", "/api", "", with("Origin", "https://evil.example")))
	if w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("CORS header sent")
	}
	// An origin the user listed in agent.json on purpose passes.
	s.cfg.AllowOrigins = []string{"http://localhost:3000"}
	if code, _ := serve(s, agentReq("GET", "/api", "", with("Origin", "http://localhost:3000"))); code != http.StatusOK {
		t.Fatalf("allowed origin: got %d, want 200", code)
	}
}

func TestAgentReadOnlyAndMethods(t *testing.T) {
	s, _ := newTestAgent(t)
	// A changing action can't be called with GET.
	if code, _ := serve(s, agentReq("GET", "/api/set_settings", "", auth)); code != http.StatusMethodNotAllowed {
		t.Fatalf("GET on a changing action: got %d, want 405", code)
	}
	s.cfg.ReadOnly = true
	code, out := serve(s, agentReq("POST", "/api/set_settings", `{"values":{"blurOff":true}}`, auth))
	if code != http.StatusForbidden || out["error"].(map[string]any)["code"] != "read_only" {
		t.Fatalf("read-only: got %d %v", code, out)
	}
	if code, _ := serve(s, agentReq("GET", "/api/history?limit=3", "", auth)); code != http.StatusOK {
		t.Fatalf("reading in read-only mode: got %d, want 200", code)
	}
	if code, _ := serve(s, agentReq("POST", "/api/nope", `{}`, auth)); code != http.StatusNotFound {
		t.Fatalf("unknown action: got %d, want 404", code)
	}
	if code, _ := serve(s, agentReq("POST", "/api/history", `not json`, auth)); code != http.StatusBadRequest {
		t.Fatalf("bad JSON: got %d, want 400", code)
	}
}

func TestAgentSettingsWhitelist(t *testing.T) {
	for _, k := range []string{"tmdbKey", "fileAssociation", "accountEnabled", "javaHomePath", "screenshotFolder", "hiddenTips"} {
		if _, ok := agentSettingByKey(k); ok {
			t.Fatalf("%s must not be writable by an agent", k)
		}
		if _, err := agentSettingsPatch(map[string]any{k: "x"}); err == nil {
			t.Fatalf("%s accepted", k)
		}
	}
	// Every whitelisted key names a real field.
	st := store.DefaultState()
	cur := agentCurrentSettings(st)
	sets, sub, hdr := fieldsOf(st.Settings), fieldsOf(st.DefaultSubtitleStyle), fieldsOf(st.DefaultHdrMap)
	for _, d := range agentSettings {
		src, k := sets, d.Key
		if after, ok := strings.CutPrefix(d.Key, "subtitle."); ok {
			src, k = sub, after
		} else if after, ok := strings.CutPrefix(d.Key, "hdr."); ok {
			src, k = hdr, after
		}
		if _, ok := src[k]; !ok && d.Type != "bool" && d.Type != "int" {
			t.Errorf("%s is not a field of the state", d.Key)
		}
		if _, ok := cur[d.Key]; !ok {
			t.Errorf("%s has no current value", d.Key)
		}
	}
	bads := []map[string]any{
		{"theme": "neon"},
		{"theme": 3},
		{"subtitle.fontSize": 1000},
		{"subtitle.fontSize": 40.5},
		{"subtitle.textColor": "red"},
		{"scrapeProviders": []any{"tmdb", "evil"}},
		{"blurOff": "yes"},
	}
	for _, v := range bads {
		if _, err := agentSettingsPatch(v); err == nil {
			t.Errorf("accepted %v", v)
		}
	}
	p, err := agentSettingsPatch(map[string]any{"theme": "dark", "subtitle.fontSize": float64(44), "hdr.toneMode": "bright", "subLangs": []any{"zh-Hans", "en"}})
	if err != nil {
		t.Fatal(err)
	}
	if string(p.Settings["theme"]) != `"dark"` || string(p.Subtitle["fontSize"]) != "44" || string(p.Hdr["toneMode"]) != `"bright"` || string(p.Settings["subLangs"]) != `["zh-Hans","en"]` {
		t.Fatalf("patch: %+v", p)
	}
}

func TestAgentSetSettingsKeepsSecrets(t *testing.T) {
	s, a := newTestAgent(t)
	_ = a.store.Update(func(st *store.State) { st.Settings.TmdbKey = "secret-key" })
	code, out := serve(s, agentReq("POST", "/api/set_settings", `{"values":{"tmdbKey":"x"}}`, auth))
	if code != http.StatusForbidden {
		t.Fatalf("tmdbKey: got %d %v", code, out)
	}
	code, out = serve(s, agentReq("GET", "/api/get_settings", "", auth))
	if code != http.StatusOK {
		t.Fatalf("get_settings: %d", code)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "secret-key") || strings.Contains(string(raw), "tmdbKey") {
		t.Fatal("get_settings leaked the TMDB key")
	}
	if a.store.Snapshot().Settings.TmdbKey != "secret-key" {
		t.Fatal("TMDB key changed")
	}
}

func TestAgentConfirmationGating(t *testing.T) {
	s, a := newTestAgent(t)
	a.store.UpsertHistory(store.HistoryEntry{MediaID: "m1", Title: "One", Path: localFile(`v\one.mkv`), ServerID: "local", PositionSec: 10, DurationSec: 100})
	code, out := serve(s, agentReq("POST", "/api/clear_history", `{}`, auth))
	if code != http.StatusAccepted || out["status"] != "needs_confirmation" {
		t.Fatalf("clear_history: got %d %v", code, out)
	}
	id, _ := out["confirmId"].(string)
	if len(a.store.Snapshot().History) != 1 {
		t.Fatal("history cleared without confirmation")
	}
	// A second destructive request waits for the first.
	if code, _ := serve(s, agentReq("POST", "/api/rescrape_all", `{}`, auth)); code != http.StatusConflict {
		t.Fatalf("second request: got %d, want 409", code)
	}
	// The HTTP API has no way to confirm: the agent can only read the state.
	_, st := serve(s, agentReq("POST", "/api/confirmation_status", `{"id":"`+id+`"}`, auth))
	if st["result"].(map[string]any)["state"] != "pending" {
		t.Fatalf("status: %v", st)
	}
	for _, name := range []string{"confirm", "answer", "confirm_answer"} {
		if code, _ := serve(s, agentReq("POST", "/api/"+name, `{"id":"`+id+`","ok":true}`, auth)); code != http.StatusNotFound {
			t.Fatalf("%s exists", name)
		}
	}
	// Cancelled by the user: nothing happens.
	if err := s.answer(id, false); err != nil {
		t.Fatal(err)
	}
	if len(a.store.Snapshot().History) != 1 {
		t.Fatal("history cleared after cancel")
	}
	if err := s.answer(id, true); err == nil {
		t.Fatal("a cancelled request ran")
	}
	// Asked again and confirmed: it runs.
	_, out = serve(s, agentReq("POST", "/api/clear_history", `{}`, auth))
	id = out["confirmId"].(string)
	if err := s.answer(id, true); err != nil {
		t.Fatal(err)
	}
	if len(a.store.Snapshot().History) != 0 {
		t.Fatal("history not cleared after confirmation")
	}
	_, st = serve(s, agentReq("POST", "/api/confirmation_status", `{"id":"`+id+`"}`, auth))
	if st["result"].(map[string]any)["state"] != "confirmed" {
		t.Fatalf("status after confirm: %v", st)
	}
	// Read-only mode blocks even the request.
	s.cfg.ReadOnly = true
	if code, _ := serve(s, agentReq("POST", "/api/clear_history", `{}`, auth)); code != http.StatusForbidden {
		t.Fatalf("read-only destructive: got %d", code)
	}
}

func TestAgentConfirmationExpires(t *testing.T) {
	s, _ := newTestAgent(t)
	c, err := s.ask("x", "t", "d", func() (any, error) { return nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	s.pending[c.ID].ExpiresAt = time.Now().Add(-time.Second).UnixMilli()
	s.mu.Unlock()
	if err := s.answer(c.ID, true); err == nil {
		t.Fatal("an expired request ran")
	}
}

func TestAgentRateLimit(t *testing.T) {
	s, _ := newTestAgent(t)
	s.limit = newAgentLimiter(1, 5)
	got429 := false
	for i := 0; i < 10; i++ {
		if code, _ := serve(s, agentReq("GET", "/api/history", "", auth)); code == http.StatusTooManyRequests {
			got429 = true
		}
	}
	if !got429 {
		t.Fatal("no 429 after a burst")
	}
}

func TestAgentActivityHasNoSecrets(t *testing.T) {
	s, _ := newTestAgent(t)
	serve(s, agentReq("POST", "/api/set_settings", `{"values":{"subtitle.fontFamily":"SECRET-ARG"}}`, auth))
	serve(s, agentReq("GET", "/api", "", map[string]string{"Authorization": "Bearer guessed-token"}))
	raw, _ := json.Marshal(s.activity)
	if strings.Contains(string(raw), "SECRET-ARG") || strings.Contains(string(raw), "guessed-token") || strings.Contains(string(raw), "mpg_test") {
		t.Fatalf("activity holds arguments or tokens: %s", raw)
	}
	if len(s.activity) < 2 || s.activity[0].Result != "denied" {
		t.Fatalf("activity: %s", raw)
	}
}

func TestAgentCleanPath(t *testing.T) {
	cases := map[string]string{
		localFile(`Films\a.mkv`): localFile(`Films\a.mkv`),
		"smb://nas/share/a.mkv": "smb://nas/share/a.mkv",
		"http://user:pw@host:8096/Videos/1/stream?api_key=abc&static=true": "http://host:8096/Videos/1/stream?static=true",
		"https://h/x?X-Emby-Token=t&MediaSourceId=1":                       "https://h/x?MediaSourceId=1",
	}
	for in, want := range cases {
		if got := agentCleanPath(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

func TestAgentDescribeListsEveryAction(t *testing.T) {
	s, _ := newTestAgent(t)
	d := s.describe()
	acts := d.Actions
	if len(acts) != len(agentActions) || len(acts) < 25 {
		t.Fatalf("%d actions described", len(acts))
	}
	for _, a := range agentActions {
		if a.zh == "" || a.en == "" {
			t.Errorf("%s lacks a description", a.name)
		}
		if a.confirm != nil && !a.mutates {
			t.Errorf("%s needs confirmation but is not marked as changing", a.name)
		}
		if (a.run == nil) == (a.confirm == nil) {
			t.Errorf("%s must have exactly one of run/confirm", a.name)
		}
	}
	if !strings.HasSuffix(d.BaseURL, ":"+strconv.Itoa(47800)) {
		t.Fatalf("baseUrl %v", d.BaseURL)
	}
}
