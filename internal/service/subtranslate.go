package service

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/subtrans"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// 字幕翻译 (the ext-subtitle-translate extension): the selected text
// subtitle, a file or a track inside the film, is read whole, translated
// from where the film is now, and shown as a subtitle file that fills in as
// the answers come. Translations are kept per subtitle, engine and
// language, so a film is translated once.

const extSubTrans = "ext-subtitle-translate"

// SubTransState is what the player's 翻译字幕 panel shows.
type SubTransState struct {
	// Phase: "" (nothing asked), "reading", "translating", "done", "error".
	Phase string `json:"phase"`
	Done  int    `json:"done"`
	Total int    `json:"total"`
	Error string `json:"error,omitempty"`
	// Engine is "microsoft" or "ai"; Model the AI model; Ready false: the
	// AI service isn't set up.
	Engine string `json:"engine"`
	Model  string `json:"model,omitempty"`
	Ready  bool   `json:"ready"`
	Lang   string `json:"lang"`
	Both   bool   `json:"both"`
}

var SubTransEvent = mygo.NewEvent[SubTransState]("myplayergo:sub-translate")

type subTransRun struct {
	cancel context.CancelFunc
	film   string        // the file playing when it started
	src    mpv.SubSource // what it translates
	out    string        // the subtitle file it writes
	prev   string        // the one it takes the place of
	cues   []subtrans.Cue
}

var subTrans = struct {
	sync.Mutex
	run  *subTransRun
	st   SubTransState
	sent time.Time
}{}

// subEngine is the engine the settings name.
func (a *AppAPI) subEngine(s store.SoftwareSettings) (*subtrans.Engine, error) {
	cfg, err := subtrans.LoadConfig(subtrans.Dir(a.store.DataDir))
	if err != nil {
		return nil, errors.New(i18n.T("subtr.err.ext"))
	}
	hc := extClient()
	hc.Timeout = 90 * time.Second
	e := &subtrans.Engine{Config: cfg, Client: hc, Lang: subtrans.LanguageOf(s.SubTransLang)}
	if s.SubTransEngine == "ai" {
		e.AI, e.Protocol, e.BaseURL, e.Model, e.Key = true, s.SubTransProtocol, s.SubTransBaseURL, strings.TrimSpace(s.SubTransModel), strings.TrimSpace(s.SubTransKey)
		if !slices.Contains(subtrans.Protocols, e.Protocol) {
			e.Protocol = subtrans.Protocols[0]
		}
		if e.Model == "" {
			return nil, errors.New(i18n.T("subtr.err.setup"))
		}
	}
	return e, nil
}

func (a *AppAPI) subTransFill(st SubTransState) SubTransState {
	s := a.store.Snapshot().Settings
	st.Engine, st.Model, st.Ready = "microsoft", "", true
	if s.SubTransEngine == "ai" {
		st.Engine, st.Model = "ai", s.SubTransModel
		st.Ready = strings.TrimSpace(s.SubTransModel) != ""
	}
	st.Lang, st.Both = subtrans.LanguageOf(s.SubTransLang).Code, s.SubTransBoth
	return st
}

// SubTransGet is the panel's state now.
func (a *AppAPI) SubTransGet() SubTransState {
	subTrans.Lock()
	defer subTrans.Unlock()
	return a.subTransFill(subTrans.st)
}

func (a *AppAPI) subTransSet(r *subTransRun, fn func(st *SubTransState)) {
	subTrans.Lock()
	if subTrans.run != r {
		subTrans.Unlock()
		return
	}
	fn(&subTrans.st)
	st := a.subTransFill(subTrans.st)
	subTrans.Unlock()
	a.emitSubTrans(st)
}

func (a *AppAPI) emitSubTrans(st SubTransState) {
	for _, w := range a.extWindows() {
		_ = SubTransEvent.Emit(w, st)
	}
}

// SubTransOptions changes the target language and whether the original
// shows too, and applies them to a translation that is on.
func (a *AppAPI) SubTransOptions(lang string, both bool) (SubTransState, error) {
	lang = subtrans.LanguageOf(lang).Code
	if err := a.store.Update(func(st *store.State) { st.Settings.SubTransLang, st.Settings.SubTransBoth = lang, both }); err != nil {
		return a.SubTransGet(), err
	}
	subTrans.Lock()
	on := subTrans.run != nil && subTrans.st.Phase != "error"
	subTrans.Unlock()
	if on {
		return a.SubTransStart()
	}
	return a.SubTransGet(), nil
}

// SubTransStop gives up a translation under way; what is done stays.
func (a *AppAPI) SubTransStop() SubTransState {
	subTrans.Lock()
	if subTrans.run != nil {
		subTrans.run.cancel()
	}
	subTrans.run, subTrans.st = nil, SubTransState{}
	subTrans.Unlock()
	st := a.SubTransGet()
	a.emitSubTrans(st)
	return st
}

// subTransObserve ends a translation when another file plays.
func (a *AppAPI) subTransObserve(s mpv.LiveSnapshot) {
	subTrans.Lock()
	gone := subTrans.run != nil && (!s.Running || s.Path != "" && s.Path != subTrans.run.film)
	subTrans.Unlock()
	if gone {
		go a.SubTransStop()
	}
}

// SubTransStart translates the selected subtitle (or, while a translation
// shows, the one it was made of) with the settings as they are.
func (a *AppAPI) SubTransStart() (SubTransState, error) {
	fail := func(key string) (SubTransState, error) { return a.SubTransGet(), errors.New(i18n.T(key)) }
	st := a.store.Snapshot()
	if !extOn(st.Extensions, extSubTrans) {
		return fail("subtr.err.ext")
	}
	eng, err := a.subEngine(st.Settings)
	if err != nil {
		return a.SubTransGet(), err
	}
	snap := a.mpv.Snapshot()
	src, ok := a.mpv.SubtitleSource()
	subTrans.Lock()
	var cues []subtrans.Cue
	prev := ""
	if old := subTrans.run; old != nil {
		old.cancel()
		if old.film == snap.Path && (!ok || isSubTrans(src.File) || src == old.src) {
			src, ok, cues, prev = old.src, true, old.cues, old.out
		}
	}
	subTrans.Unlock()
	switch {
	case !ok:
		return fail("subtr.err.noSub")
	case src.Image:
		return fail("subtr.err.image")
	case isSubTrans(src.File):
		return fail("subtr.err.already")
	}
	ctx, cancel := context.WithCancel(context.Background())
	r := &subTransRun{cancel: cancel, film: snap.Path, src: src, cues: cues, prev: prev}
	subTrans.Lock()
	subTrans.run, subTrans.st = r, SubTransState{Phase: "reading"}
	subTrans.Unlock()
	req := a.mpv.CurrentRequest()
	go func() {
		defer cancel()
		if err := a.subTranslate(ctx, r, eng, req, st.Settings.SubTransBoth, snap.TimePos); err != nil && ctx.Err() == nil {
			a.subTransSet(r, func(s *SubTransState) { s.Phase, s.Error = "error", err.Error() })
		}
	}()
	out := a.SubTransGet()
	a.emitSubTrans(out)
	return out, nil
}

// subTransPrefix starts the names of the folders the translations are
// written in; the file is named as the track shall read (mpv goes back to
// a file's name when it loads it again).
const subTransPrefix = "mpgtr-"

func isSubTrans(file string) bool {
	return strings.HasPrefix(filepath.Base(filepath.Dir(file)), subTransPrefix)
}

// subTransCues reads the lines of src.
func (a *AppAPI) subTransCues(ctx context.Context, req mpv.PlayRequest, src mpv.SubSource) ([]subtrans.Cue, error) {
	if src.File != "" {
		text, err := mpv.SubtitleText(src.File)
		if err != nil {
			return nil, err
		}
		cues := subtrans.Parse(text)
		if len(cues) == 0 {
			return nil, errors.New(i18n.T("subtr.err.image"))
		}
		return cues, nil
	}
	p := req.Path
	if req.DisplayPath != "" && !req.LocalCopy {
		p = req.DisplayPath
	}
	srv, _ := a.serverByID(req.ServerID)
	rd, size, done, err := vfs.OpenDirect(srv, p)
	if err != nil {
		return nil, errors.New(i18n.T("subtr.err.read", err))
	}
	defer done()
	_, statErr := os.Stat(p)
	cues, err := subtrans.ReadMKV(ctx, rd, size, src.Number, src.Nth, statErr == nil)
	switch {
	case errors.Is(err, subtrans.ErrNoIndex), errors.Is(err, subtrans.ErrNotText):
		return nil, errors.New(i18n.T("subtr.err.noIndex"))
	case err != nil:
		return nil, errors.New(i18n.T("subtr.err.read", err))
	case len(cues) == 0:
		return nil, errors.New(i18n.T("subtr.err.noIndex"))
	}
	return cues, nil
}

// wordless: nothing to translate (music notes, numbers, dashes).
func wordless(s string) bool { return !strings.ContainsFunc(s, unicode.IsLetter) }

func (a *AppAPI) subTranslate(ctx context.Context, r *subTransRun, eng *subtrans.Engine, req mpv.PlayRequest, both bool, pos float64) error {
	if r.cues == nil {
		cues, err := a.subTransCues(ctx, req, r.src)
		if err != nil {
			return err
		}
		subTrans.Lock()
		r.cues = cues
		subTrans.Unlock()
	}
	cues := r.cues

	h := sha1.New()
	fmt.Fprintln(h, eng.ID())
	for _, c := range cues {
		fmt.Fprintln(h, c.Text)
	}
	key := hex.EncodeToString(h.Sum(nil))[:20]
	keep := filepath.Join(a.store.DataDir, "subtrans", key+".json")
	tr := map[string]string{}
	if b, err := os.ReadFile(keep); err == nil {
		_ = json.Unmarshal(b, &tr)
	}
	mode := "t"
	if both {
		mode = "b"
	}
	title := i18n.T("subtr.title", i18n.T("subtr.lang."+eng.Lang.Code))
	r.out = filepath.Join(os.TempDir(), "myplayergo-subs", subTransPrefix+key+mode, title+".srt")
	_ = os.MkdirAll(filepath.Dir(r.out), 0o755)

	// From the film's place on, then what came before; each text once.
	first, _ := slices.BinarySearchFunc(cues, pos, func(c subtrans.Cue, p float64) int {
		if c.End <= p {
			return -1
		}
		return 1
	})
	var todo []string
	seen := map[string]bool{}
	for _, c := range append(slices.Clone(cues[first:]), cues[:first]...) {
		if !seen[c.Text] && !wordless(c.Text) {
			seen[c.Text] = true
			if tr[c.Text] == "" {
				todo = append(todo, c.Text)
			}
		}
	}
	total := len(seen)
	a.subTransSet(r, func(s *SubTransState) { s.Phase, s.Total, s.Done = "translating", total, total-len(todo) })

	var mu sync.Mutex // tr, loaded, wrote
	loaded := false
	var wrote time.Time
	show := func(last bool) error {
		if !last && loaded && time.Since(wrote) < 2*time.Second {
			return nil
		}
		if err := os.WriteFile(r.out, []byte(subtrans.SRT(cues, tr, both)), 0o644); err != nil {
			return err
		}
		if b, err := json.Marshal(tr); err == nil {
			_ = os.MkdirAll(filepath.Dir(keep), 0o755)
			_ = os.WriteFile(keep+".tmp", b, 0o644)
			_ = os.Rename(keep+".tmp", keep)
		}
		wrote = time.Now()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, err := a.mpv.ShowSubtitleFile(r.out, title, loaded)
		if !loaded && r.prev != "" && r.prev != r.out {
			a.mpv.DropSubtitleFile(r.prev)
		}
		loaded = true
		return err
	}
	if len(tr) > 0 || len(todo) == 0 {
		if err := show(true); err != nil {
			return err
		}
	}

	var batches [][]string
	for n := 0; len(todo) > 0; {
		// The first batch is small: the lines on screen come soonest.
		n = eng.BatchSize()
		if len(batches) == 0 {
			n /= 3
		}
		n = min(n, len(todo))
		batches = append(batches, todo[:n])
		todo = todo[n:]
	}
	work := make(chan []string)
	var wg sync.WaitGroup
	var failed error
	bctx, stop := context.WithCancel(ctx)
	defer stop()
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for b := range work {
				var res []string
				err := subtrans.Retry(bctx, func() (err error) { res, err = eng.Translate(bctx, b); return })
				mu.Lock()
				if err == nil {
					for i, t := range b {
						tr[t] = res[i]
					}
					err = show(false)
				}
				if err != nil && failed == nil {
					failed = err
					stop()
				}
				mu.Unlock()
				if err != nil {
					continue
				}
				a.subTransSet(r, func(s *SubTransState) { s.Done += len(b) })
			}
		}()
	}
	for _, b := range batches {
		if bctx.Err() != nil {
			break
		}
		work <- b
	}
	close(work)
	wg.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if len(batches) > 0 {
		if err := show(true); err != nil && failed == nil {
			failed = err
		}
	}
	if failed != nil {
		return errors.New(i18n.T("subtr.err.engine", failed))
	}
	a.subTransSet(r, func(s *SubTransState) { s.Phase, s.Done = "done", total })
	return nil
}

// SubTransTest translates one line with the settings given (the page's,
// perhaps not saved yet) and returns it.
func (a *AppAPI) SubTransTest(s store.SoftwareSettings) (string, error) {
	eng, err := a.subEngine(s)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	line := "I'll be back before dawn."
	if eng.Lang.Code == "en" {
		line = "我天亮前就回来。"
	}
	out, err := eng.Translate(ctx, []string{line})
	if err != nil {
		return "", errors.New(i18n.T("subtr.err.engine", err))
	}
	return out[0], nil
}
