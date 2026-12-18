package service

// 观影票根: a pass the library window offers when a film or an episode was
// watched to its end, kept in the 票夹 (data/tickets). The pass itself is
// drawn by the page; this side notices the finish, stores the passes and
// their posters, and saves or copies the PNG the page renders.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
)

// Ticket is one pass in the 票夹. Everything shown on it is frozen when it
// is made (a server renamed later doesn't change where the film was seen);
// the counts (第 N 次观看, 今年第 N 部) are worked out from the wallet.
type Ticket struct {
	ID string `json:"id"`
	// No is the pass's serial number (never reused).
	No       int    `json:"no"`
	MediaID  string `json:"mediaId,omitempty"`
	Path     string `json:"path,omitempty"`
	ServerID string `json:"serverId,omitempty"`
	RemoteID string `json:"remoteId,omitempty"`
	// Kind is "movie" or "episode"; an episode's Title is its show and
	// Episode says which one ("S01E03 标题").
	Kind          string `json:"kind"`
	Title         string `json:"title"`
	OriginalTitle string `json:"originalTitle,omitempty"`
	Year          int    `json:"year,omitempty"`
	Episode       string `json:"episode,omitempty"`
	// Poster is the cached poster's file name in data/tickets.
	Poster string `json:"poster,omitempty"`
	// Logo is the cached title logo's file name (TMDB's, a media server's);
	// a new pass sends the logo's address here, which is copied.
	Logo string `json:"logo,omitempty"`
	// Color is the pass colour (#rrggbb, from the poster).
	Color       string  `json:"color,omitempty"`
	StartedAt   int64   `json:"startedAt"`
	EndedAt     int64   `json:"endedAt"`
	DurationSec float64 `json:"durationSec"`
	// Venue is where it was seen (a server's name, 本机…).
	Venue   string `json:"venue,omitempty"`
	Picture string `json:"picture,omitempty"`
	Sound   string `json:"sound,omitempty"`
	// Link is what the pass's code holds (the film's TMDB page, else a line
	// of text).
	Link string `json:"link,omitempty"`
	// Rating is 0 (none) to 5 in halves; Review one line. Empty ones don't
	// appear on the pass.
	Rating    float64 `json:"rating,omitempty"`
	Review    string  `json:"review,omitempty"`
	CreatedAt int64   `json:"createdAt"`
}

// TicketPrompt asks the library window to offer a pass for what was just
// finished: the request, when this sitting began and ended, and mpv's state
// near the end (for the picture and sound on the pass).
type TicketPrompt struct {
	MediaID     string           `json:"mediaId"`
	Path        string           `json:"path"`
	ServerID    string           `json:"serverId"`
	RemoteID    string           `json:"remoteId,omitempty"`
	Title       string           `json:"title"`
	StartedAt   int64            `json:"startedAt"`
	EndedAt     int64            `json:"endedAt"`
	DurationSec float64          `json:"durationSec"`
	Snap        mpv.LiveSnapshot `json:"snap"`
}

// TicketExportResult is where an exported pass went.
type TicketExportResult struct {
	Path      string `json:"path,omitempty"`
	Cancelled bool   `json:"cancelled,omitempty"`
}

// TicketCueResult answers the player near a film's end: whether to offer
// the pass there (prompt: the sitting so far, ending when the film will),
// and whether a library window can show it afterwards.
type TicketCueResult struct {
	OK        bool          `json:"ok"`
	Prompt    *TicketPrompt `json:"prompt,omitempty"`
	CanReveal bool          `json:"canReveal"`
	// Retry: not yet (too little of it really played so far); asking again
	// later, as more plays, may offer it.
	Retry bool `json:"retry,omitempty"`
}

// TicketOpen asks the library window to show a saved pass.
type TicketOpen struct {
	ID string `json:"id"`
}

var (
	TicketPromptEvent = mygo.NewEvent[TicketPrompt]("myplayergo:ticket-prompt")
	TicketOpenEvent   = mygo.NewEvent[TicketOpen]("myplayergo:ticket-open")
)

// A sitting counts as finished when the file is long enough to be a film
// or an episode, playback passed 90 % of it, and this sitting itself
// played a fair part of it (seeking to the end to check something isn't
// watching): 10 minutes or a tenth of it, or, for a sitting that began
// late (a film resumed near its end), most of what it went through and at
// least two minutes.
const (
	ticketMinDuration = 10 * 60.0
	ticketFinishShare = 0.9
	ticketMinWatched  = 10 * 60.0
	ticketMinShare    = 0.1
	ticketMinResumed  = 2 * 60.0
	ticketResumeShare = 0.6
)

type ticketService struct {
	mu   sync.Mutex
	dir  string
	list []Ticket
	// The sitting being watched: its file, when it began, how much media
	// time actually played, and the last position seen.
	curPath    string
	curStart   time.Time
	curWatched float64
	curPos     float64
	// curFrom is where the sitting's playback began (once curFromSet).
	curFrom    float64
	curFromSet bool
	// cand is the last finished sitting, offered when the player closes.
	cand *TicketPrompt
	// made is the sitting (mpv's path) that already got its pass from the
	// player's own prompt: nothing more is offered for it.
	made string
}

var (
	ticketOnce sync.Once
	ticketSvc  *ticketService
)

func (a *AppAPI) tickets() *ticketService {
	ticketOnce.Do(func() {
		ts := &ticketService{dir: filepath.Join(a.store.AccountDir(), "tickets")}
		ts.load()
		a.gateway.HandleFunc("/ticket/img/", func(w http.ResponseWriter, r *http.Request) {
			name := strings.TrimPrefix(r.URL.Path, "/ticket/img/")
			if !ticketFileName.MatchString(name) {
				http.NotFound(w, r)
				return
			}
			// The page draws the poster into a canvas to export the pass.
			w.Header().Set("Access-Control-Allow-Origin", "*")
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
			ts.mu.Lock()
			dir := ts.dir
			ts.mu.Unlock()
			http.ServeFile(w, r, filepath.Join(dir, name))
		})
		ticketSvc = ts
	})
	return ticketSvc
}

var ticketFileName = regexp.MustCompile(`^[a-z0-9-]+\.(jpg|png|webp)$`)

func (ts *ticketService) file() string { return filepath.Join(ts.dir, "tickets.json") }

// retarget reads another account's 票夹 (its folder is dir); the sitting
// being watched is forgotten (switching stops playback).
func (ts *ticketService) retarget(dir string) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	ts.dir = dir
	ts.load()
	ts.curPath, ts.curWatched, ts.curPos, ts.curFromSet = "", 0, 0, false
	ts.cand, ts.made = nil, ""
}

func (ts *ticketService) load() {
	raw, err := os.ReadFile(ts.file())
	if err != nil {
		ts.list = []Ticket{}
		return
	}
	var list []Ticket
	if json.Unmarshal(raw, &list) != nil || list == nil {
		list = []Ticket{}
	}
	ts.list = list
}

func (ts *ticketService) saveLocked() error {
	if err := os.MkdirAll(ts.dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(ts.list, "", "  ")
	if err != nil {
		return err
	}
	tmp := ts.file() + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, ts.file())
}

// observe follows mpv's state: which file this sitting plays, how much of
// it really played, and whether it got to the end.
func (ts *ticketService) observe(s mpv.LiveSnapshot, req func() mpv.PlayRequest) {
	if !s.Running || s.Path == "" || s.Audio || s.Live || s.DiscMenuActive {
		return
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	now := time.Now()
	if s.Path != ts.curPath {
		ts.curPath, ts.curStart, ts.curWatched, ts.curPos, ts.made, ts.curFromSet = s.Path, now, 0, s.TimePos, "", false
	}
	if s.Loading || s.Duration <= 0 {
		return
	}
	if !ts.curFromSet {
		ts.curFrom, ts.curFromSet, ts.curPos = s.TimePos, true, s.TimePos
	}
	// Media time that went by while playing, without jumps (seeks).
	if d := s.TimePos - ts.curPos; s.Playing && d > 0 && d < 5 {
		ts.curWatched += d
	}
	ts.curPos = s.TimePos
	if s.Duration < ticketMinDuration || s.TimePos < s.Duration*ticketFinishShare {
		return
	}
	if !ts.watchedEnoughLocked(s) || ts.made == s.Path {
		return
	}
	if ts.cand != nil && ts.cand.Snap.Path == s.Path {
		ts.cand.EndedAt = now.UnixMilli()
		return
	}
	r := req()
	p := r.Path
	if r.DisplayPath != "" {
		p = r.DisplayPath
	}
	if r.Live || p == "" {
		return
	}
	ts.cand = &TicketPrompt{
		MediaID:     r.MediaID,
		Path:        p,
		ServerID:    r.ServerID,
		RemoteID:    r.ReportItemID,
		Title:       r.Title,
		StartedAt:   ts.curStart.UnixMilli(),
		EndedAt:     now.UnixMilli(),
		DurationSec: s.Duration,
		Snap:        s,
	}
}

// watchedEnoughLocked reports whether this sitting really played enough of
// the file at position s.TimePos (see ticketMinWatched). Callers hold ts.mu.
func (ts *ticketService) watchedEnoughLocked(s mpv.LiveSnapshot) bool {
	if ts.curWatched >= minFloat(ticketMinWatched, s.Duration*ticketMinShare) {
		return true
	}
	span := s.TimePos - ts.curFrom
	return ts.curFromSet && ts.curFrom > 0 && span > 0 && ts.curWatched >= ticketMinResumed && ts.curWatched >= span*ticketResumeShare
}

func minFloat(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// take returns the finished sitting (if any) and forgets the sitting.
func (ts *ticketService) take() *TicketPrompt {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	c := ts.cand
	ts.cand, ts.curPath, ts.made = nil, "", ""
	return c
}

// cue is the sitting so far when it deserves a pass near its end (the
// player's prompt decides when the end is near): long enough, a fair part
// really watched, not already given one. It ends when the film will, at
// this speed. retry: only too little has played yet (more may do).
func (ts *ticketService) cue(s mpv.LiveSnapshot, r mpv.PlayRequest, now time.Time) (prompt *TicketPrompt, retry bool) {
	if !s.Running || s.Path == "" || s.Audio || s.Live || s.DiscMenuActive || s.Duration < ticketMinDuration || r.Live {
		return nil, false
	}
	p := r.Path
	if r.DisplayPath != "" {
		p = r.DisplayPath
	}
	if p == "" {
		return nil, false
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if s.Path != ts.curPath || ts.made == s.Path {
		return nil, false
	}
	if !ts.watchedEnoughLocked(s) {
		return nil, true
	}
	speed := s.Speed
	if speed < 0.1 {
		speed = 1
	}
	left := s.Duration - s.TimePos
	if left < 0 {
		left = 0
	}
	snap := s
	snap.AudioDevices = nil
	snap.Chapters = nil
	return &TicketPrompt{
		MediaID:     r.MediaID,
		Path:        p,
		ServerID:    r.ServerID,
		RemoteID:    r.ReportItemID,
		Title:       r.Title,
		StartedAt:   ts.curStart.UnixMilli(),
		EndedAt:     now.Add(time.Duration(left / speed * float64(time.Second))).UnixMilli(),
		DurationSec: s.Duration,
		Snap:        snap,
	}, false
}

// markMade notes that the sitting playing (its address p, as passes keep
// it) got its pass: the player closing doesn't offer another.
func (ts *ticketService) markMade(p string, r mpv.PlayRequest) {
	cur := r.Path
	if r.DisplayPath != "" {
		cur = r.DisplayPath
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if p == "" {
		return
	}
	if ts.cand != nil && ts.cand.Path == p {
		ts.cand = nil
	}
	if ts.curPath != "" && p == cur {
		ts.made = ts.curPath
	}
}

// ticketObserve is called with every mpv state.
func (a *AppAPI) ticketObserve(s mpv.LiveSnapshot) {
	a.tickets().observe(s, a.mpv.CurrentRequest)
}

// ticketOnPlayerClosed offers the pass of a finished film once its player
// closes: the library window comes forward with it, like leaving the
// cinema with the ticket stub.
func (a *AppAPI) ticketOnPlayerClosed() {
	c := a.tickets().take()
	if c == nil {
		return
	}
	prompt := *c
	prompt.Snap.AudioDevices = nil
	prompt.Snap.Chapters = nil
	if l := a.instanceTicketLink(); l != nil {
		// An extra player: the main process's library window offers it
		// (before this process ends with its player).
		a.forwardTicketPrompt(l, prompt)
		return
	}
	a.offerTicketPrompt(prompt)
}

// offerTicketPrompt brings the library window forward offering the pass of
// a finished sitting (this process's player, or an extra player's).
func (a *AppAPI) offerTicketPrompt(prompt TicketPrompt) {
	if a.store.Snapshot().Settings.TicketPromptOff {
		return
	}
	a.mu.Lock()
	mw := a.mainWin
	a.mu.Unlock()
	if mw == nil || mw.IsDestroyed() {
		return
	}
	go func() {
		// Let the player window go first, so the library window is the
		// one Windows activates.
		time.Sleep(350 * time.Millisecond)
		if mw.IsDestroyed() {
			return
		}
		mygo.RunOnMain(func() {
			if mw.IsMinimized() {
				mw.Restore()
			}
			mw.Show()
			mw.Focus()
		})
		_ = TicketPromptEvent.Emit(mw, prompt)
	}()
}

// TicketCue is asked by the player page as a film nears its end (the
// last 5 %, or its end credits): whether to offer the pass in the player.
func (a *AppAPI) TicketCue() TicketCueResult {
	if a.store.Snapshot().Settings.TicketPromptOff {
		return TicketCueResult{}
	}
	p, retry := a.tickets().cue(a.mpv.Snapshot(), a.mpv.CurrentRequest(), time.Now())
	if p == nil {
		return TicketCueResult{Retry: retry}
	}
	a.mu.Lock()
	mw := a.mainWin
	a.mu.Unlock()
	// An extra player shows it in the main process's library window.
	reveal := (mw != nil && !mw.IsDestroyed()) || (a.instanceTicketLink() != nil && a.instanceLinked())
	return TicketCueResult{OK: true, Prompt: p, CanReveal: reveal}
}

// TicketReveal brings the library window forward with a saved pass (the
// player's 查看, while the film plays on).
func (a *AppAPI) TicketReveal(id string) error {
	if l := a.instanceTicketLink(); l != nil {
		return a.forwardTicketOpen(l, id)
	}
	a.mu.Lock()
	mw := a.mainWin
	a.mu.Unlock()
	if mw == nil || mw.IsDestroyed() {
		return errors.New("no library window")
	}
	mygo.RunOnMain(func() {
		if mw.IsMinimized() {
			mw.Restore()
		}
		mw.Show()
		mw.Focus()
	})
	return TicketOpenEvent.Emit(mw, TicketOpen{ID: id})
}

// TicketList returns the passes, newest first.
func (a *AppAPI) TicketList() []Ticket {
	ts := a.tickets()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	if a.isInstance() {
		// The main process keeps the 票夹: read what it saved.
		ts.load()
	}
	out := append([]Ticket(nil), ts.list...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].EndedAt > out[j].EndedAt })
	return out
}

// TicketSave adds a pass (empty ID) or updates one (its rating, review,
// colour). posterURL is the poster to keep with a new pass (a gateway
// address); it is copied into data/tickets so the pass outlives caches and
// servers. An extra player hands it to the main process (the one writer).
func (a *AppAPI) TicketSave(t Ticket, posterURL string) (Ticket, error) {
	if l := a.instanceTicketLink(); l != nil {
		return a.forwardTicketSave(l, t, posterURL)
	}
	return a.ticketSaveMain("", t, posterURL)
}

// ticketSaveMain saves a pass (main process); origin is the extra player
// that made it ("" for this process's own windows).
func (a *AppAPI) ticketSaveMain(origin string, t Ticket, posterURL string) (Ticket, error) {
	ts := a.tickets()
	t.Review = strings.TrimSpace(strings.ReplaceAll(t.Review, "\n", " "))
	if r := []rune(t.Review); len(r) > 140 {
		t.Review = string(r[:140])
	}
	if t.Rating < 0 || t.Rating > 5 {
		t.Rating = 0
	}
	ts.mu.Lock()
	idx := -1
	for i := range ts.list {
		if t.ID != "" && ts.list[i].ID == t.ID {
			idx = i
			break
		}
	}
	if idx < 0 {
		no := 0
		for _, x := range ts.list {
			if x.No > no {
				no = x.No
			}
		}
		t.No = no + 1
		t.ID = fmt.Sprintf("t%d-%d", time.Now().UnixMilli(), t.No)
		t.CreatedAt = time.Now().UnixMilli()
		t.Poster = ""
	} else {
		// The record of the sitting stays as it was made.
		old := ts.list[idx]
		t.No, t.CreatedAt, t.Poster, t.Logo = old.No, old.CreatedAt, old.Poster, old.Logo
	}
	ts.mu.Unlock()

	if idx < 0 {
		logoSrc := t.Logo
		t.Logo = ""
		if posterURL != "" {
			if name, err := a.cacheTicketPoster(ts, t.ID, posterURL); err == nil {
				t.Poster = name
			}
		}
		if logoSrc != "" {
			if name, err := a.cacheTicketPoster(ts, t.ID+"-logo", logoSrc); err == nil {
				t.Logo = name
			}
		}
		if origin == "" {
			ts.markMade(t.Path, a.mpv.CurrentRequest())
		}
	}

	ts.mu.Lock()
	if idx < 0 {
		ts.list = append(ts.list, t)
	} else {
		for i := range ts.list {
			if ts.list[i].ID == t.ID {
				ts.list[i] = t
			}
		}
	}
	err := ts.saveLocked()
	ts.mu.Unlock()
	if err != nil {
		return t, errors.New(i18n.T("ticket.err.save", err.Error()))
	}
	a.ticketsChanged(origin)
	return t, nil
}

// TicketDelete removes a pass and its poster.
func (a *AppAPI) TicketDelete(id string) error {
	if l := a.instanceTicketLink(); l != nil {
		if err := l.post("/instance/ticket-delete", map[string]string{"id": l.info.ID, "ticket": id}); err != nil {
			return err
		}
		a.ticketsReload()
		return nil
	}
	return a.ticketDeleteMain("", id)
}

// ticketDeleteMain removes a pass (main process; origin as ticketSaveMain).
func (a *AppAPI) ticketDeleteMain(origin, id string) error {
	ts := a.tickets()
	ts.mu.Lock()
	defer a.ticketsChanged(origin)
	defer ts.mu.Unlock()
	out := ts.list[:0:0]
	for _, t := range ts.list {
		if t.ID == id {
			for _, f := range []string{t.Poster, t.Logo} {
				if f != "" && ticketFileName.MatchString(f) {
					_ = os.Remove(filepath.Join(ts.dir, f))
				}
			}
			continue
		}
		out = append(out, t)
	}
	ts.list = out
	return ts.saveLocked()
}

// TicketImageBase is where the page loads a pass's cached poster from.
func (a *AppAPI) TicketImageBase() string {
	a.tickets()
	return a.gateway.BaseURL + "/ticket/img/"
}

// TicketFetchImage reads an image (a poster of the gateway or the web) as
// a data URL, so a pass not yet saved can be drawn into a canvas.
func (a *AppAPI) TicketFetchImage(src string) (string, error) {
	data, mime, err := a.fetchTicketImage(src)
	if err != nil {
		return "", err
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

func (a *AppAPI) fetchTicketImage(src string) ([]byte, string, error) {
	u, err := url.Parse(src)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, "", errors.New("unsupported image address")
	}
	// Plain http only to this app's own gateway.
	if u.Scheme == "http" && !strings.HasPrefix(src, a.gateway.BaseURL+"/") {
		return nil, "", errors.New("unsupported image address")
	}
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(src)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("image: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 12<<20))
	if err != nil {
		return nil, "", err
	}
	mime := http.DetectContentType(data)
	if !strings.HasPrefix(mime, "image/") {
		return nil, "", errors.New("not an image")
	}
	return data, mime, nil
}

func (a *AppAPI) cacheTicketPoster(ts *ticketService, id, src string) (string, error) {
	var data []byte
	mime := ""
	if strings.HasPrefix(src, "data:image/") {
		comma := strings.IndexByte(src, ',')
		if comma < 0 || !strings.Contains(src[:comma], ";base64") {
			return "", errors.New("bad data url")
		}
		b, err := base64.StdEncoding.DecodeString(src[comma+1:])
		if err != nil {
			return "", err
		}
		data, mime = b, http.DetectContentType(b)
	} else {
		b, m, err := a.fetchTicketImage(src)
		if err != nil {
			return "", err
		}
		data, mime = b, m
	}
	ext := ".jpg"
	switch mime {
	case "image/png":
		ext = ".png"
	case "image/webp":
		ext = ".webp"
	}
	if err := os.MkdirAll(ts.dir, 0o755); err != nil {
		return "", err
	}
	name := strings.ToLower(id) + ext
	if err := os.WriteFile(filepath.Join(ts.dir, name), data, 0o644); err != nil {
		return "", err
	}
	return name, nil
}

func decodePNG(b64 string) ([]byte, error) {
	if i := strings.IndexByte(b64, ','); i >= 0 && strings.HasPrefix(b64, "data:") {
		b64 = b64[i+1:]
	}
	data, err := base64.StdEncoding.DecodeString(b64)
	if err != nil || len(data) < 8 || string(data[1:4]) != "PNG" {
		return nil, errors.New(i18n.T("ticket.err.image"))
	}
	return data, nil
}

// TicketExportPNG saves a pass the page rendered (a PNG, base64) where the
// user picks.
func (a *AppAPI) TicketExportPNG(b64, name string) (TicketExportResult, error) {
	data, err := decodePNG(b64)
	if err != nil {
		return TicketExportResult{}, err
	}
	a.mu.Lock()
	mw := a.mainWin
	a.mu.Unlock()
	dir := filepath.Join(os.Getenv("USERPROFILE"), "Pictures")
	out, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mw,
		Title:       i18n.T("dialog.saveTicket.title"),
		DefaultPath: filepath.Join(dir, safeFileName(name)+".png"),
		Filters:     []mygo.FileFilter{{Name: i18n.T("dialog.saveTicket.filter"), Extensions: []string{"png"}}},
	})
	if err != nil || out == "" {
		return TicketExportResult{Cancelled: true}, nil
	}
	if !strings.EqualFold(filepath.Ext(out), ".png") {
		out += ".png"
	}
	if err := os.WriteFile(out, data, 0o644); err != nil {
		return TicketExportResult{}, errors.New(i18n.T("ticket.err.save", err.Error()))
	}
	return TicketExportResult{Path: out}, nil
}

// TicketCopyPNG puts a rendered pass on the clipboard.
func (a *AppAPI) TicketCopyPNG(b64 string) error {
	data, err := decodePNG(b64)
	if err != nil {
		return err
	}
	if err := mygo.Clipboard.WriteImage(data); err != nil {
		return errors.New(i18n.T("ticket.err.clipboard"))
	}
	return nil
}

var unsafeName = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]+`)

func safeFileName(s string) string {
	s = strings.TrimSpace(unsafeName.ReplaceAllString(s, " "))
	if r := []rune(s); len(r) > 80 {
		s = string(r[:80])
	}
	if s == "" {
		return "MyPlayerGO"
	}
	return s
}
