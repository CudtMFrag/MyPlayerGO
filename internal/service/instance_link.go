package service

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// Extra players and the main process (multiple players allowed).
//
// The main process is the only writer of state.json, so an extra player
// (instance.go) hands its history to it, and reports what it plays so the
// library window's mini player lists every player. The channel is the main
// process's local gateway (127.0.0.1 only) under /instance/, every request
// carrying a random token made for this run. The spawn passes the address,
// the token and the player's id in the environment (MPG_INSTANCE_LINK), not
// on the command line, and the child clears it at once so mpv doesn't
// inherit it.
//
//	POST /instance/report    the player's state, about once a second
//	POST /instance/history   a history upsert (the child's saveProgress)
//	POST /instance/library   bring the library window forward
//	POST /instance/bye       the player closed
//	POST /instance/settings  settings the player changed (changed fields only)
//	POST /instance/ticket-save, ticket-delete   a 观影票根 made (answers the pass)
//	POST /instance/ticket-open    show a pass in the library window (查看)
//	POST /instance/ticket-prompt  offer the pass of the film the player finished
//	GET  /instance/commands  long poll: toggle, show, stop, or reload
//	                         tickets / settings (another window saved some)
//
// A child that stops reporting (crashed, killed) drops out of the list
// after peerTimeout. When the main process ends, children play on: one
// hidden by background play shows its window again, as nothing else could
// bring it back.

const (
	instanceLinkEnv = "MPG_INSTANCE_LINK"
	instanceHeader  = "X-MPG-Instance-Token"
	peerTimeout     = 5 * time.Second
	commandWait     = 20 * time.Second
	maxLinkBody     = 256 << 10
	// A pass carries its poster and title logo (data URLs).
	maxTicketBody = 32 << 20
)

// instanceLinkInfo is what a spawned player gets in MPG_INSTANCE_LINK.
type instanceLinkInfo struct {
	URL   string `json:"url"`
	Token string `json:"token"`
	ID    string `json:"id"`
}

// InstancePlayer is one extra player, as the library window's mini player
// shows it.
type InstancePlayer struct {
	ID       string  `json:"id"`
	Running  bool    `json:"running"`
	Title    string  `json:"title"`
	Playing  bool    `json:"playing"`
	TimePos  float64 `json:"timePos"`
	Duration float64 `json:"duration"`
	MediaID  string  `json:"mediaId"`
	Hidden   bool    `json:"hidden"`
	PID      int     `json:"pid,omitempty"`
}

// PlayersEvent sends the library window the list of extra players.
var PlayersEvent = mygo.NewEvent[[]InstancePlayer]("myplayergo:players")

// ---- main process ----

type instancePeer struct {
	seq      int
	state    InstancePlayer
	seen     time.Time
	cmds     chan string
	lastPath string
	wrote    bool
}

// instanceHub keeps the extra players of this run.
type instanceHub struct {
	token string
	base  string

	mu    sync.Mutex
	peers map[string]*instancePeer
	seq   int

	// Main-process side effects, replaceable in tests.
	onChange    func([]InstancePlayer)
	onHistory   func(e store.HistoryEntry, broadcast bool)
	onBroadcast func()
	onLibrary   func()
	// The main process does what an extra player can't (it never writes):
	// the origin is the player's id.
	onSettings     func(origin string, p settingsPatch) error
	onTicketSave   func(origin string, t Ticket, poster string) (Ticket, error)
	onTicketDelete func(origin, id string) error
	onTicketOpen   func(id string) error
	onTicketPrompt func(p TicketPrompt)
	now            func() time.Time
}

func randomHex(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err) // crypto/rand doesn't fail on supported systems
	}
	return hex.EncodeToString(b)
}

func newInstanceHub(base string) *instanceHub {
	return &instanceHub{
		token: randomHex(32),
		base:  base,
		peers: map[string]*instancePeer{},
		now:   time.Now,
	}
}

var (
	hubOnce sync.Once
	theHub  *instanceHub
)

// instanceHub starts the main process's side of the channel, once, on the
// first spawn.
func (a *AppAPI) instanceHub() *instanceHub {
	hubOnce.Do(func() {
		if a.gateway == nil {
			return
		}
		h := newInstanceHub(a.gateway.BaseURL)
		h.onChange = func(list []InstancePlayer) {
			a.mu.Lock()
			mw := a.mainWin
			a.mu.Unlock()
			if mw != nil && !mw.IsDestroyed() {
				_ = PlayersEvent.Emit(mw, list)
			}
		}
		h.onHistory = func(e store.HistoryEntry, broadcast bool) {
			hist := a.store.UpsertHistory(e)
			if broadcast {
				HistoryUpdatedEvent.Broadcast(hist)
			}
		}
		h.onBroadcast = func() { HistoryUpdatedEvent.Broadcast(a.store.Snapshot().History) }
		h.onLibrary = a.ShowMainWindow
		h.onSettings = a.applySettingsPatch
		h.onTicketSave = a.ticketSaveMain
		h.onTicketDelete = a.ticketDeleteMain
		h.onTicketOpen = a.TicketReveal
		h.onTicketPrompt = a.offerTicketPrompt
		a.gateway.HandleFunc("/instance/", h.ServeHTTP)
		go h.reap()
		hubMu.Lock()
		theHub = h
		hubMu.Unlock()
	})
	return theHubLoaded()
}

// spawnEnv is the environment entry for a new player.
func (h *instanceHub) spawnEnv() (string, string) {
	id := randomHex(8)
	b, _ := json.Marshal(instanceLinkInfo{URL: h.base, Token: h.token, ID: id})
	return id, instanceLinkEnv + "=" + base64.StdEncoding.EncodeToString(b)
}

func (h *instanceHub) authorized(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	if ip := net.ParseIP(host); ip == nil || !ip.IsLoopback() {
		return false
	}
	got := r.Header.Get(instanceHeader)
	return len(got) == len(h.token) && subtle.ConstantTimeCompare([]byte(got), []byte(h.token)) == 1
}

func (h *instanceHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.authorized(r) {
		http.Error(w, "forbidden", http.StatusForbidden)
		return
	}
	switch r.URL.Path {
	case "/instance/report":
		var s InstancePlayer
		if r.Method != http.MethodPost || !decodeBody(w, r, &s) || s.ID == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		h.report(s)
		w.WriteHeader(http.StatusNoContent)
	case "/instance/history":
		var m struct {
			ID    string             `json:"id"`
			Entry store.HistoryEntry `json:"entry"`
		}
		if r.Method != http.MethodPost || !decodeBody(w, r, &m) || m.ID == "" || m.Entry.Path == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		h.history(m.ID, m.Entry)
		w.WriteHeader(http.StatusNoContent)
	case "/instance/bye":
		var m struct {
			ID string `json:"id"`
		}
		if r.Method != http.MethodPost || !decodeBody(w, r, &m) || m.ID == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		h.bye(m.ID)
		w.WriteHeader(http.StatusNoContent)
	case "/instance/library":
		if r.Method != http.MethodPost {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		if h.onLibrary != nil {
			h.onLibrary()
		}
		w.WriteHeader(http.StatusNoContent)
	case "/instance/settings":
		var m struct {
			ID    string        `json:"id"`
			Patch settingsPatch `json:"patch"`
		}
		if r.Method != http.MethodPost || !decodeBody(w, r, &m) || m.ID == "" || h.onSettings == nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		h.touch(m.ID)
		if err := h.onSettings(m.ID, m.Patch); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case "/instance/ticket-save":
		var m struct {
			ID     string `json:"id"`
			Ticket Ticket `json:"ticket"`
			Poster string `json:"poster"`
		}
		if r.Method != http.MethodPost || !decodeBodyN(w, r, &m, maxTicketBody) || m.ID == "" || h.onTicketSave == nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		h.touch(m.ID)
		saved, err := h.onTicketSave(m.ID, m.Ticket, m.Poster)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(saved)
	case "/instance/ticket-delete", "/instance/ticket-open":
		var m struct {
			ID     string `json:"id"`
			Ticket string `json:"ticket"`
		}
		if r.Method != http.MethodPost || !decodeBody(w, r, &m) || m.ID == "" || m.Ticket == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		h.touch(m.ID)
		var err error
		if r.URL.Path == "/instance/ticket-open" && h.onTicketOpen != nil {
			err = h.onTicketOpen(m.Ticket)
		} else if r.URL.Path == "/instance/ticket-delete" && h.onTicketDelete != nil {
			err = h.onTicketDelete(m.ID, m.Ticket)
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	case "/instance/ticket-prompt":
		var m struct {
			ID     string       `json:"id"`
			Prompt TicketPrompt `json:"prompt"`
		}
		if r.Method != http.MethodPost || !decodeBodyN(w, r, &m, 4<<20) || m.ID == "" || m.Prompt.Path == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		h.touch(m.ID)
		if h.onTicketPrompt != nil {
			h.onTicketPrompt(m.Prompt)
		}
		w.WriteHeader(http.StatusNoContent)
	case "/instance/commands":
		id := r.URL.Query().Get("id")
		if r.Method != http.MethodGet || id == "" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		cmds := h.commands(id)
		t := time.NewTimer(commandWait)
		defer t.Stop()
		select {
		case c := <-cmds:
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"cmd": c})
		case <-t.C:
			w.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done():
		}
	default:
		http.NotFound(w, r)
	}
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeBodyN(w, r, v, maxLinkBody)
}

func decodeBodyN(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, limit)).Decode(v) == nil
}

// touch marks a player alive (it just talked to us).
func (h *instanceHub) touch(id string) {
	h.mu.Lock()
	h.peerLocked(id)
	h.mu.Unlock()
}

// broadcast queues a command for every player but except (the one whose
// change it announces).
func (h *instanceHub) broadcast(cmd, except string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, p := range h.peers {
		if id == except {
			continue
		}
		select {
		case p.cmds <- cmd:
		default:
		}
	}
}

// peerLocked returns the entry of id, making it, and marks it alive.
// Callers hold h.mu.
func (h *instanceHub) peerLocked(id string) *instancePeer {
	p := h.peers[id]
	if p == nil {
		h.seq++
		p = &instancePeer{seq: h.seq, cmds: make(chan string, 8)}
		h.peers[id] = p
	}
	p.seen = h.now()
	return p
}

// report stores a player's state. One that isn't running (its window not
// open yet, or between files) stays known but out of the list.
func (h *instanceHub) report(s InstancePlayer) {
	h.mu.Lock()
	p := h.peerLocked(s.ID)
	p.state = s
	list := h.listLocked()
	h.mu.Unlock()
	h.changed(list)
}

func (h *instanceHub) history(id string, e store.HistoryEntry) {
	h.mu.Lock()
	p := h.peerLocked(id)
	// Like the main player: announce a new file and a finished one; the
	// periodic saves in between are silent, the close announces the last.
	broadcast := e.Path != p.lastPath || (e.DurationSec > 0 && e.PositionSec >= e.DurationSec)
	p.lastPath = e.Path
	p.wrote = true
	h.mu.Unlock()
	if h.onHistory != nil {
		h.onHistory(e, broadcast)
	}
}

// bye removes a player that closed, announcing the history it left.
func (h *instanceHub) bye(id string) {
	h.mu.Lock()
	p := h.peers[id]
	delete(h.peers, id)
	list := h.listLocked()
	h.mu.Unlock()
	if p == nil {
		return
	}
	if p.wrote && h.onBroadcast != nil {
		h.onBroadcast()
	}
	if p.state.Running {
		h.changed(list)
	}
}

func (h *instanceHub) commands(id string) chan string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.peerLocked(id).cmds
}

// send queues a command for a player. It reports whether the player is
// known.
func (h *instanceHub) send(id, cmd string) (InstancePlayer, bool) {
	h.mu.Lock()
	p := h.peers[id]
	h.mu.Unlock()
	if p == nil {
		return InstancePlayer{}, false
	}
	select {
	case p.cmds <- cmd:
	default: // a full queue: the player isn't listening
	}
	return p.state, true
}

func (h *instanceHub) listLocked() []InstancePlayer {
	type kv struct {
		seq int
		s   InstancePlayer
	}
	var all []kv
	for _, p := range h.peers {
		if p.state.Running {
			all = append(all, kv{p.seq, p.state})
		}
	}
	sort.Slice(all, func(i, j int) bool { return all[i].seq < all[j].seq })
	out := make([]InstancePlayer, 0, len(all))
	for _, e := range all {
		out = append(out, e.s)
	}
	return out
}

func (h *instanceHub) list() []InstancePlayer {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.listLocked()
}

func (h *instanceHub) changed(list []InstancePlayer) {
	if h.onChange != nil {
		h.onChange(list)
	}
}

// sweep drops players that stopped reporting; it reports whether any did.
func (h *instanceHub) sweep() bool {
	h.mu.Lock()
	now := h.now()
	dropped := false
	for id, p := range h.peers {
		if now.Sub(p.seen) > peerTimeout {
			delete(h.peers, id)
			dropped = dropped || p.state.Running
		}
	}
	list := h.listLocked()
	h.mu.Unlock()
	if dropped {
		h.changed(list)
	}
	return dropped
}

func (h *instanceHub) reap() {
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for range t.C {
		h.sweep()
	}
}

// GetPlayers lists the extra players, for a library page that just loaded.
func (a *AppAPI) GetPlayers() []InstancePlayer {
	h := theHubLoaded()
	if a.isInstance() || h == nil {
		return []InstancePlayer{}
	}
	return h.list()
}

// theHubLoaded is the hub, or nil before the first spawn (no players).
func theHubLoaded() *instanceHub {
	hubMu.Lock()
	defer hubMu.Unlock()
	return theHub
}

var hubMu sync.Mutex

// PlayerCommand controls an extra player from the library window's mini
// player: toggle (pause/play), show (back to its window) or stop.
func (a *AppAPI) PlayerCommand(id, cmd string) error {
	switch cmd {
	case "toggle", "show", "stop":
	default:
		return errors.New("unknown command")
	}
	h := theHubLoaded()
	if h == nil {
		return errors.New("no such player")
	}
	st, ok := h.send(id, cmd)
	if !ok {
		return errors.New("no such player")
	}
	if cmd == "show" && st.PID > 0 {
		// Windows only lets a process in the background take the focus
		// when the foreground one allows it.
		allowForeground(st.PID)
	}
	return nil
}

// ---- extra player ----

// instanceLink is an extra player's side of the channel.
type instanceLink struct {
	info   instanceLinkInfo
	client *http.Client
	slow   *http.Client
	poll   *http.Client

	notify chan struct{}
	queue  chan store.HistoryEntry

	sendMu sync.Mutex
	setMu  sync.Mutex   // settings patches go one at a time, in order
	lastOK atomic.Int64 // unix ms of the last answered request
	ever   atomic.Bool  // the main process answered once
	opened atomic.Bool  // the player was reported open once
	closed atomic.Bool

	state   func() InstancePlayer // the player's state now
	command func(string)          // runs a command from the main process
	lost    func()                // the main process went away
}

var childLink atomic.Pointer[instanceLink]

// readInstanceLink takes the channel's address out of the environment (and
// out of it, so mpv and anything else started later don't get the token).
func readInstanceLink() (instanceLinkInfo, bool) {
	v := os.Getenv(instanceLinkEnv)
	if v == "" {
		return instanceLinkInfo{}, false
	}
	_ = os.Unsetenv(instanceLinkEnv)
	b, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return instanceLinkInfo{}, false
	}
	var info instanceLinkInfo
	if json.Unmarshal(b, &info) != nil || info.URL == "" || info.Token == "" || info.ID == "" {
		return instanceLinkInfo{}, false
	}
	return info, true
}

func newInstanceLink(info instanceLinkInfo) *instanceLink {
	return &instanceLink{
		info:   info,
		client: &http.Client{Timeout: 1500 * time.Millisecond},
		slow:   &http.Client{Timeout: 45 * time.Second},
		poll:   &http.Client{Timeout: commandWait + 5*time.Second},
		notify: make(chan struct{}, 1),
		queue:  make(chan store.HistoryEntry, 16),
	}
}

func (l *instanceLink) post(path string, v any) error {
	return l.request(l.client, path, v, nil)
}

// request posts v and decodes the answer into out (when not nil); a
// refusal's error is the main process's message.
func (l *instanceLink) request(c *http.Client, path string, v, out any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, l.info.URL+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set(instanceHeader, l.info.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		if m := strings.TrimSpace(string(msg)); m != "" && resp.StatusCode == http.StatusInternalServerError {
			return errors.New(m)
		}
		return errors.New(resp.Status)
	}
	l.lastOK.Store(time.Now().UnixMilli())
	l.ever.Store(true)
	if out != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, maxLinkBody)).Decode(out)
	}
	return nil
}

// ask is a request to the main process that may take a while (a pass's
// poster fetched from the web): it has its own, longer timeout.
func (l *instanceLink) ask(path string, v, out any) error {
	return l.request(l.slow, path, v, out)
}

// linked reports whether the main process answered lately.
func (l *instanceLink) linked() bool {
	return time.Since(time.UnixMilli(l.lastOK.Load())) < 4*time.Second
}

// drainLocked sends the queued history entries. Callers hold sendMu.
func (l *instanceLink) drainLocked() error {
	for {
		select {
		case e := <-l.queue:
			if err := l.post("/instance/history", map[string]any{"id": l.info.ID, "entry": e}); err != nil {
				// Keep it for the next try, unless the queue filled up.
				select {
				case l.queue <- e:
				default:
				}
				return err
			}
		default:
			return nil
		}
	}
}

// flush sends the queued history entries, then the state.
func (l *instanceLink) flush(s InstancePlayer) error {
	l.sendMu.Lock()
	defer l.sendMu.Unlock()
	if err := l.drainLocked(); err != nil {
		return err
	}
	s.ID = l.info.ID
	s.PID = os.Getpid()
	if err := l.post("/instance/report", s); err != nil {
		return err
	}
	if s.Running {
		l.opened.Store(true)
	}
	return nil
}

// run reports the state on every change and once a second; after the main
// process stops answering it tries every few seconds.
func (l *instanceLink) run() {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	failing := 0
	for !l.closed.Load() {
		select {
		case <-l.notify:
		case <-t.C:
		}
		if l.closed.Load() {
			return
		}
		if failing >= 3 && failing%5 != 0 {
			failing++
			continue
		}
		if err := l.flush(l.state()); err != nil {
			failing++
			if failing == 3 && l.ever.Load() && l.lost != nil {
				l.lost()
			}
			continue
		}
		failing = 0
	}
}

// commands long-polls the main process for commands.
func (l *instanceLink) commands(ctx context.Context) {
	for !l.closed.Load() && ctx.Err() == nil {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.info.URL+"/instance/commands?id="+l.info.ID, nil)
		if err != nil {
			return
		}
		req.Header.Set(instanceHeader, l.info.Token)
		resp, err := l.poll.Do(req)
		if err != nil {
			sleepCtx(ctx, 3*time.Second)
			continue
		}
		var m struct {
			Cmd string `json:"cmd"`
		}
		if resp.StatusCode == http.StatusOK {
			_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&m)
		}
		resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			sleepCtx(ctx, 3*time.Second)
			continue
		}
		if m.Cmd != "" && l.command != nil {
			l.command(m.Cmd)
		}
	}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

func (l *instanceLink) kick() {
	select {
	case l.notify <- struct{}{}:
	default:
	}
}

func (l *instanceLink) enqueue(e store.HistoryEntry) {
	select {
	case l.queue <- e:
	default:
		// Full (the main process is gone): the newest matters most.
		select {
		case <-l.queue:
		default:
		}
		select {
		case l.queue <- e:
		default:
		}
	}
	l.kick()
}

// close sends the history left and says goodbye, synchronously: the
// process is about to end.
func (l *instanceLink) close() {
	if l.closed.Swap(true) {
		return
	}
	l.sendMu.Lock()
	defer l.sendMu.Unlock()
	if l.drainLocked() == nil {
		_ = l.post("/instance/bye", map[string]string{"id": l.info.ID})
	}
}

// startInstanceLink connects an extra player to the main process, when it
// was started with a channel.
func (a *AppAPI) startInstanceLink() {
	info, ok := readInstanceLink()
	if !ok {
		return
	}
	l := newInstanceLink(info)
	l.state = a.instanceState
	l.command = func(cmd string) {
		switch cmd {
		case "toggle":
			_ = a.mpv.TogglePause()
		case "show":
			a.ShowPlayer()
		case "stop":
			a.StopMpv()
		case "tickets":
			a.ticketsReload()
		case "settings":
			a.settingsReload()
		case "account":
			a.accountReload()
		}
		l.kick()
	}
	l.lost = func() {
		// Hidden by background play with nobody left to bring it back.
		ps := a.playerShell()
		ps.mu.Lock()
		w := ps.win
		ps.mu.Unlock()
		if w != nil && !w.IsDestroyed() && !w.IsVisible() {
			a.ShowPlayer()
		}
	}
	a.store.OnHistory = l.enqueue
	// Settings changed here are saved by the main process (the fields that
	// changed, so its own newer changes stay).
	a.store.OnUpdate = func(before, after store.State) {
		if p := diffSettings(before, after); !p.empty() {
			l.setMu.Lock()
			defer l.setMu.Unlock()
			_ = l.post("/instance/settings", map[string]any{"id": l.info.ID, "patch": p})
		}
	}
	childLink.Store(l)
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) { l.close() })
	go l.run()
	go l.commands(context.Background())
}

// instanceState is this extra player's state for the main process.
func (a *AppAPI) instanceState() InstancePlayer {
	s := a.mpv.Snapshot()
	ps := a.playerShell()
	ps.mu.Lock()
	w := ps.win
	ps.mu.Unlock()
	open := w != nil && !w.IsDestroyed()
	// Running = the window is open: mpv restarts between files, and the
	// entry shouldn't blink out of the list for that.
	return InstancePlayer{
		Running:  open,
		Title:    s.Title,
		Playing:  s.Playing,
		TimePos:  s.TimePos,
		Duration: nowPlayingDur(s),
		MediaID:  s.MediaID,
		Hidden:   open && !w.IsVisible(),
	}
}

// instanceNotify is called with each mini-player update (emitNowPlaying):
// in an extra player it reports at once; once the player window is gone
// (onPlayerClosed), it sends the last history and says goodbye before the
// process ends.
func (a *AppAPI) instanceNotify(np NowPlaying) {
	l := childLink.Load()
	if l == nil {
		return
	}
	if !np.Running && len(a.playerWindows()) == 0 && l.opened.Load() {
		l.close()
		return
	}
	l.kick()
}

// instanceLinked reports whether this extra player can hand itself to the
// main process's library window (background play).
func (a *AppAPI) instanceLinked() bool {
	l := childLink.Load()
	return l != nil && !l.closed.Load() && l.linked()
}

// instanceShowLibrary asks the main process to bring its library window
// forward (an extra player's background play).
func (a *AppAPI) instanceShowLibrary() {
	l := childLink.Load()
	if l == nil {
		return
	}
	go func() {
		_ = l.post("/instance/library", struct{}{})
		l.kick()
	}()
}
