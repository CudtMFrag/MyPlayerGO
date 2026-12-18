package service

import (
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// play feeds the service mpv states from pos to end (seconds of media time,
// step apart) while playing.
func play(ts *ticketService, s mpv.LiveSnapshot, from, to, step float64, req mpv.PlayRequest) {
	for p := from; p <= to; p += step {
		s.TimePos = p
		ts.observe(s, func() mpv.PlayRequest { return req })
	}
}

func TestTicketFinish(t *testing.T) {
	req := mpv.PlayRequest{Path: "http://127.0.0.1/stream/x", DisplayPath: `smb://nas/Movies/Film.mkv`, Title: "Film", MediaID: "m1", ServerID: "nas"}
	base := mpv.LiveSnapshot{Running: true, Playing: true, Path: "http://127.0.0.1/stream/x", Duration: 7200}

	// Watched from the start to the credits: offered.
	ts := &ticketService{}
	play(ts, base, 0, 6600, 2, req)
	c := ts.take()
	if c == nil || c.Path != req.DisplayPath || c.DurationSec != 7200 || c.Title != "Film" {
		t.Fatalf("finished film not offered: %+v", c)
	}
	if ts.take() != nil {
		t.Fatal("take must forget the sitting")
	}

	// Jumped to the end to check something: not offered.
	ts = &ticketService{}
	play(ts, base, 10, 30, 2, req)
	play(ts, base, 6700, 6800, 2, req)
	if c := ts.take(); c != nil {
		t.Fatalf("a seek to the end counted as watching: %+v", c)
	}

	// Resumed at 70 % and watched to the end: offered.
	ts = &ticketService{}
	play(ts, base, 5000, 7199, 2, req)
	if ts.take() == nil {
		t.Fatal("resumed and finished film not offered")
	}

	// Too short to be a film or an episode, music, live: never.
	for _, s := range []mpv.LiveSnapshot{
		{Running: true, Playing: true, Path: "a", Duration: 300},
		{Running: true, Playing: true, Path: "b", Duration: 7200, Audio: true},
		{Running: true, Playing: true, Path: "c", Duration: 7200, Live: true},
	} {
		ts = &ticketService{}
		play(ts, s, 0, s.Duration, 2, req)
		if c := ts.take(); c != nil {
			t.Fatalf("offered for %+v", s)
		}
	}
}

func TestTicketHelpers(t *testing.T) {
	if got := safeFileName(`观影票根 a/b:c*?`); got != "观影票根 a b c" {
		t.Fatalf("safeFileName = %q", got)
	}
	if _, err := decodePNG("data:image/png;base64,aGVsbG8="); err == nil {
		t.Fatal("non-PNG accepted")
	}
	if _, err := decodePNG("data:image/png;base64,iVBORw0KGgoAAAANSUhEUg=="); err != nil {
		t.Fatalf("PNG rejected: %v", err)
	}
}

func TestTicketCue(t *testing.T) {
	req := mpv.PlayRequest{Path: "http://127.0.0.1/stream/x", DisplayPath: `smb://nas/Movies/Film.mkv`, Title: "Film", MediaID: "m1", ServerID: "nas"}
	base := mpv.LiveSnapshot{Running: true, Playing: true, Path: "http://127.0.0.1/stream/x", Duration: 7200, Speed: 1}
	now := time.Now()

	// Watched to the last 5 %: offered, ending when the film will.
	ts := &ticketService{}
	play(ts, base, 0, 6900, 2, req)
	s := base
	s.TimePos = 6900
	p, _ := ts.cue(s, req, now)
	if p == nil || p.Path != req.DisplayPath {
		t.Fatalf("near the end not offered: %+v", p)
	}
	if d := p.EndedAt - now.UnixMilli(); d < 299000 || d > 301000 {
		t.Fatalf("end not projected: %d ms", d)
	}

	// The pass made in the player: no second offer, none on close.
	ts.markMade(req.DisplayPath, req)
	if p, _ := ts.cue(s, req, now); p != nil {
		t.Fatal("offered again after the pass was made")
	}
	play(ts, base, 6900, 7199, 2, req)
	if c := ts.take(); c != nil {
		t.Fatalf("offered on close after the pass was made: %+v", c)
	}

	// Jumped to the end: not offered; music never.
	ts = &ticketService{}
	play(ts, base, 6800, 6900, 2, req)
	if p, _ := ts.cue(s, req, now); p != nil {
		t.Fatal("a seek to the end got a cue")
	}
	a := s
	a.Audio = true
	if p, _ := ts.cue(a, req, now); p != nil {
		t.Fatal("music got a cue")
	}

	// Another sitting of the same file after the player closed: fresh.
	ts = &ticketService{}
	play(ts, base, 0, 6900, 2, req)
	ts.markMade(req.DisplayPath, req)
	ts.take()
	play(ts, base, 0, 6900, 2, req)
	if p, _ := ts.cue(s, req, now); p == nil {
		t.Fatal("a new sitting was not offered")
	}

	// Seeked into the end too early: not yet, but asked again it may be
	// (retry); watching on until enough played offers it.
	ts = &ticketService{}
	play(ts, base, 0, 300, 2, req)
	play(ts, base, 6850, 6852, 2, req)
	s.TimePos = 6852
	if p, retry := ts.cue(s, req, now); p != nil || !retry {
		t.Fatalf("early seek: prompt %v retry %v", p, retry)
	}
	play(ts, base, 6852, 7160, 2, req)
	s.TimePos = 7160
	if p, _ := ts.cue(s, req, now); p == nil {
		t.Fatal("watching on to 10 minutes was not offered")
	}

	// Resumed near the end (yesterday's film) and watched what was left.
	ts = &ticketService{}
	play(ts, base, 6700, 7000, 2, req)
	s.TimePos = 7000
	if p, _ := ts.cue(s, req, now); p == nil {
		t.Fatal("a film resumed near its end and watched to it was not offered")
	}
}

func TestSettingsPatch(t *testing.T) {
	before := store.DefaultState()
	after := before
	after.Settings.TicketPromptOff = true
	after.Settings.SkipAutoIntro = true
	after.DefaultHdrMap.TargetPeak = 1000
	p := diffSettings(before, after)
	if len(p.Settings) != 2 || len(p.Hdr) != 1 || len(p.Subtitle) != 0 {
		t.Fatalf("patch = %+v", p)
	}
	// The main process changed something else meanwhile: kept.
	main := store.DefaultState()
	main.Settings.Theme = "dark"
	if err := mergeFields(&main.Settings, p.Settings); err != nil {
		t.Fatal(err)
	}
	if !main.Settings.TicketPromptOff || !main.Settings.SkipAutoIntro || main.Settings.Theme != "dark" {
		t.Fatalf("merged = %+v", main.Settings)
	}
	// Back off (an omitempty field disappears): null resets it.
	back := diffSettings(after, before)
	if string(back.Settings["ticketPromptOff"]) != "null" {
		t.Fatalf("unset field = %s", back.Settings["ticketPromptOff"])
	}
	if err := mergeFields(&main.Settings, back.Settings); err != nil || main.Settings.TicketPromptOff || main.Settings.Theme != "dark" {
		t.Fatalf("unset merge = %+v %v", main.Settings, err)
	}
}
