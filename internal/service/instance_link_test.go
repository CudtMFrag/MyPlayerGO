package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

type hubRec struct {
	mu         sync.Mutex
	lists      [][]InstancePlayer
	history    []store.HistoryEntry
	broadcasts []bool
	bye        int
	library    int
}

func newTestHub(t *testing.T) (*instanceHub, *httptest.Server, *hubRec) {
	t.Helper()
	rec := &hubRec{}
	h := newInstanceHub("")
	srv := httptest.NewServer(h)
	h.base = srv.URL
	h.onChange = func(l []InstancePlayer) { rec.mu.Lock(); rec.lists = append(rec.lists, l); rec.mu.Unlock() }
	h.onHistory = func(e store.HistoryEntry, b bool) {
		rec.mu.Lock()
		rec.history = append(rec.history, e)
		rec.broadcasts = append(rec.broadcasts, b)
		rec.mu.Unlock()
	}
	h.onBroadcast = func() { rec.mu.Lock(); rec.bye++; rec.mu.Unlock() }
	h.onLibrary = func() { rec.mu.Lock(); rec.library++; rec.mu.Unlock() }
	t.Cleanup(srv.Close)
	return h, srv, rec
}

func (r *hubRec) last() []InstancePlayer {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.lists) == 0 {
		return nil
	}
	return r.lists[len(r.lists)-1]
}

func TestHubRejectsWithoutToken(t *testing.T) {
	h, srv, _ := newTestHub(t)
	for _, tok := range []string{"", "nope", strings.Repeat("0", len(h.token))} {
		req, _ := http.NewRequest(http.MethodPost, srv.URL+"/instance/report", strings.NewReader(`{"id":"a","running":true}`))
		if tok != "" {
			req.Header.Set(instanceHeader, tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("token %q: status %d, want 403", tok, resp.StatusCode)
		}
	}
	if len(h.list()) != 0 {
		t.Fatal("an unauthorised report was stored")
	}
}

func TestHubRejectsNonLoopback(t *testing.T) {
	h, _, _ := newTestHub(t)
	r := httptest.NewRequest(http.MethodPost, "/instance/report", strings.NewReader(`{"id":"a","running":true}`))
	r.RemoteAddr = "192.168.1.20:5000"
	r.Header.Set(instanceHeader, h.token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusForbidden {
		t.Fatalf("status %d, want 403", w.Code)
	}
}

func testLink(h *instanceHub, id string) *instanceLink {
	return newInstanceLink(instanceLinkInfo{URL: h.base, Token: h.token, ID: id})
}

func TestLinkReportsListHistoryAndBye(t *testing.T) {
	h, _, rec := newTestHub(t)
	a, b := testLink(h, "a"), testLink(h, "b")

	// Not open yet: known, not listed.
	if err := a.flush(InstancePlayer{Running: false}); err != nil {
		t.Fatal(err)
	}
	if n := len(h.list()); n != 0 {
		t.Fatalf("listed %d players before any window", n)
	}
	if err := a.flush(InstancePlayer{Running: true, Title: "A", Playing: true, TimePos: 10, Duration: 100}); err != nil {
		t.Fatal(err)
	}
	if err := b.flush(InstancePlayer{Running: true, Title: "B"}); err != nil {
		t.Fatal(err)
	}
	l := rec.last()
	if len(l) != 2 || l[0].Title != "A" || l[1].Title != "B" || !l[0].Playing || l[0].PID == 0 {
		t.Fatalf("list = %+v", l)
	}
	if !a.linked() {
		t.Fatal("link not marked alive after an answered report")
	}

	// History: the first entry of a file and a finished one announce, the
	// periodic saves between don't.
	a.enqueue(store.HistoryEntry{Path: "x.mkv", PositionSec: 20, DurationSec: 100})
	a.enqueue(store.HistoryEntry{Path: "x.mkv", PositionSec: 35, DurationSec: 100})
	a.enqueue(store.HistoryEntry{Path: "x.mkv", PositionSec: 100, DurationSec: 100})
	if err := a.flush(InstancePlayer{Running: true, Title: "A"}); err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	got := append([]bool(nil), rec.broadcasts...)
	n := len(rec.history)
	rec.mu.Unlock()
	if n != 3 || got[0] != true || got[1] != false || got[2] != true {
		t.Fatalf("history %d, broadcasts %v", n, got)
	}

	// Closing sends what is queued, then the goodbye.
	a.enqueue(store.HistoryEntry{Path: "x.mkv", PositionSec: 50, DurationSec: 100})
	a.close()
	a.close() // once only
	rec.mu.Lock()
	n, bye := len(rec.history), rec.bye
	rec.mu.Unlock()
	if n != 4 || bye != 1 {
		t.Fatalf("after close: history %d, bye broadcasts %d", n, bye)
	}
	if l := h.list(); len(l) != 1 || l[0].ID != "b" {
		t.Fatalf("list after a's bye = %+v", l)
	}
}

func TestHubSweepsSilentPlayers(t *testing.T) {
	h, _, rec := newTestHub(t)
	now := time.Now()
	h.now = func() time.Time { return now }
	if err := testLink(h, "a").flush(InstancePlayer{Running: true, Title: "A"}); err != nil {
		t.Fatal(err)
	}
	now = now.Add(peerTimeout / 2)
	if h.sweep() {
		t.Fatal("swept a player that reported recently")
	}
	now = now.Add(peerTimeout)
	if !h.sweep() {
		t.Fatal("a silent player stayed")
	}
	if l := rec.last(); len(l) != 0 {
		t.Fatalf("list after sweep = %+v", l)
	}
}

func TestLinkReceivesCommands(t *testing.T) {
	h, _, rec := newTestHub(t)
	l := testLink(h, "a")
	if err := l.flush(InstancePlayer{Running: true, Title: "A"}); err != nil {
		t.Fatal(err)
	}
	got := make(chan string, 4)
	l.command = func(c string) { got <- c }
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go l.commands(ctx)

	for _, c := range []string{"toggle", "show", "stop"} {
		if _, ok := h.send("a", c); !ok {
			t.Fatalf("send %s: player unknown", c)
		}
		select {
		case g := <-got:
			if g != c {
				t.Fatalf("got %q, want %q", g, c)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("command %s not delivered", c)
		}
	}
	if _, ok := h.send("zzz", "toggle"); ok {
		t.Fatal("sent to an unknown player")
	}

	if err := l.post("/instance/library", struct{}{}); err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	lib := rec.library
	rec.mu.Unlock()
	if lib != 1 {
		t.Fatalf("library requests %d", lib)
	}
}

func TestLinkMarksLostAndKeepsHistory(t *testing.T) {
	h, srv, _ := newTestHub(t)
	l := testLink(h, "a")
	if err := l.flush(InstancePlayer{Running: true}); err != nil {
		t.Fatal(err)
	}
	srv.Close() // the main process ended
	l.enqueue(store.HistoryEntry{Path: "y.mkv", PositionSec: 9})
	if err := l.flush(InstancePlayer{Running: true}); err == nil {
		t.Fatal("flush to a closed server succeeded")
	}
	if len(l.queue) != 1 {
		t.Fatalf("queued history after a failed send = %d, want 1 (kept)", len(l.queue))
	}
}

func TestReadInstanceLinkClearsEnv(t *testing.T) {
	info := instanceLinkInfo{URL: "http://127.0.0.1:1", Token: "t0k", ID: "i1"}
	b, _ := json.Marshal(info)
	t.Setenv(instanceLinkEnv, base64.StdEncoding.EncodeToString(b))
	got, ok := readInstanceLink()
	if !ok || got != info {
		t.Fatalf("got %+v %v", got, ok)
	}
	if _, ok := readInstanceLink(); ok {
		t.Fatal("the link stayed in the environment")
	}
}

func TestSpawnEnvRoundTrip(t *testing.T) {
	h := newInstanceHub("http://127.0.0.1:9")
	id, env := h.spawnEnv()
	k, v, _ := strings.Cut(env, "=")
	if k != instanceLinkEnv {
		t.Fatalf("env key %q", k)
	}
	t.Setenv(instanceLinkEnv, v)
	got, ok := readInstanceLink()
	if !ok || got.ID != id || got.Token != h.token || got.URL != h.base {
		t.Fatalf("got %+v", got)
	}
	if len(h.token) != 64 {
		t.Fatalf("token length %d", len(h.token))
	}
}

// An extra player's pass and settings are saved by the main process, which
// tells the other players (not the one that made the change).
func TestHubForwardsTicketsAndSettings(t *testing.T) {
	h, _, _ := newTestHub(t)
	var gotPatch settingsPatch
	var gotPoster string
	h.onSettings = func(origin string, p settingsPatch) error {
		gotPatch = p
		h.broadcast("settings", origin)
		return nil
	}
	h.onTicketSave = func(origin string, tk Ticket, poster string) (Ticket, error) {
		gotPoster = poster
		tk.ID, tk.No = "t1-1", 1
		h.broadcast("tickets", origin)
		return tk, nil
	}
	maker, other := testLink(h, "a"), testLink(h, "b")
	if err := other.flush(InstancePlayer{Running: true}); err != nil {
		t.Fatal(err)
	}
	if err := maker.flush(InstancePlayer{Running: true}); err != nil {
		t.Fatal(err)
	}
	var saved Ticket
	big := "data:image/jpeg;base64," + strings.Repeat("A", 600<<10)
	if err := maker.ask("/instance/ticket-save", map[string]any{"id": "a", "ticket": Ticket{Title: "Film"}, "poster": big}, &saved); err != nil {
		t.Fatal(err)
	}
	if saved.ID != "t1-1" || saved.Title != "Film" || gotPoster != big {
		t.Fatalf("saved %+v, poster %d bytes", saved, len(gotPoster))
	}
	p := settingsPatch{Settings: map[string]json.RawMessage{"ticketPromptOff": json.RawMessage("true")}}
	if err := maker.post("/instance/settings", map[string]any{"id": "a", "patch": p}); err != nil {
		t.Fatal(err)
	}
	if string(gotPatch.Settings["ticketPromptOff"]) != "true" {
		t.Fatalf("patch %+v", gotPatch)
	}
	if got := []string{<-h.commands("b"), <-h.commands("b")}; got[0] != "tickets" || got[1] != "settings" {
		t.Fatalf("other player got %v", got)
	}
	select {
	case c := <-h.commands("a"):
		t.Fatalf("the maker was told about its own change: %q", c)
	default:
	}
	h.onTicketSave = func(string, Ticket, string) (Ticket, error) { return Ticket{}, errors.New("写入失败") }
	if err := maker.ask("/instance/ticket-save", map[string]any{"id": "a", "ticket": Ticket{}}, &saved); err == nil || err.Error() != "写入失败" {
		t.Fatalf("error = %v", err)
	}
}
