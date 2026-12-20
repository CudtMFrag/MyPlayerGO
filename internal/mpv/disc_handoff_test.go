package mpv

import (
	"math"
	"os/exec"
	"strconv"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

func TestParseEditionTitle(t *testing.T) {
	cases := []struct {
		in   string
		pl   string
		dur  float64
		good bool
	}{
		{"title: 20 (02:45:49.022) (00800.mpls)", "00800", 9949.022, true},
		{"title: 1 (00:00:15.557) (00000.mpls)", "00000", 15.557, true},
		{"title: 3 (00:00:09) (00006.mpls)", "00006", 9, true},
		{"Disc Menu", "", 0, false},
	}
	for _, c := range cases {
		pl, dur, ok := parseEditionTitle(c.in)
		if ok != c.good || pl != c.pl || math.Abs(dur-c.dur) > 0.001 {
			t.Errorf("%q: got %q %v %v", c.in, pl, dur, ok)
		}
	}
}

func TestSubPeak(t *testing.T) {
	on := store.SubtitleStyleSettings{SdrPeak: true}
	if got := subPeak(on, "1000"); got != "203" {
		t.Errorf("default level: %s", got)
	}
	on.SdrPeakLevel = 50
	if got := subPeak(on, "1000"); got != "102" {
		t.Errorf("50%%: %s", got)
	}
	if got := subPeak(store.SubtitleStyleSettings{}, "1000"); got != "1000" {
		t.Errorf("off: %s", got)
	}
}

func TestHdrFormatHDR10Plus(t *testing.T) {
	if f := hdrFormatOf(0, "PQ", true); f != "HDR10+" {
		t.Errorf("got %s", f)
	}
	if f := hdrFormatOf(8, "PQ", true); f != "DV P8" {
		t.Errorf("DV wins: %s", f)
	}
}

func TestImageSubPeak(t *testing.T) {
	on := store.SubtitleStyleSettings{SdrPeak: true}
	// HDR output: the claimed peak goes above the display's, so a 1000-nit
	// white lands near SDR white.
	if got := imageSubPeak(on, 1038); got == "1000" || got == "10000" {
		t.Errorf("HDR 100%%: %s", got)
	}
	x, _ := strconv.Atoi(imageSubPeak(on, 1038))
	if out := nitsOfPQ(pqOf(1000) * pqOf(1038) / pqOf(float64(x))); math.Abs(out-203) > 3 {
		t.Errorf("1000-nit white lands at %.0f nits", out)
	}
	// SDR output at full level: mpv's own 1000.
	if got := imageSubPeak(on, 203); got != "1000" {
		t.Errorf("SDR 100%%: %s", got)
	}
	on.SdrPeakLevel = 50
	if got := imageSubPeak(on, 203); got == "1000" {
		t.Errorf("SDR 50%%: %s", got)
	}
	if got := imageSubPeak(store.SubtitleStyleSettings{}, 1038); got != "1000" {
		t.Errorf("off: %s", got)
	}
	if math.Abs(nitsOfPQ(pqOf(400))-400) > 0.01 {
		t.Error("pq round trip")
	}
}

// A pick passes through the menu's background loop (a short title, armed
// as picked) on its way to the feature: the feature is what's handed over.
func TestHandoffRearmsForNextTitle(t *testing.T) {
	got := make(chan string, 2)
	c := &Controller{OnDiscFeature: func(pl string, _ float64, _ int) { got <- pl }}
	c.cmd = &exec.Cmd{}
	c.currentReq.BlurayMenu = true
	c.disc = discMenuState{edition: 17, playlist: "00093", dur: 124, picked: true}
	c.checkHandoff()
	c.mu.Lock()
	c.disc.edition, c.disc.playlist, c.disc.dur = 19, "00800", 9318
	c.mu.Unlock()
	c.checkHandoff()
	select {
	case pl := <-got:
		if pl != "00800" {
			t.Errorf("handed over %s, want the feature 00800", pl)
		}
	case <-time.After(handoffSettle + 2*time.Second):
		t.Fatal("nothing handed over")
	}
}

// The player closed while a handover was armed: the disc doesn't open again.
func TestHandoffDroppedOnStop(t *testing.T) {
	got := make(chan string, 1)
	c := &Controller{OnDiscFeature: func(pl string, _ float64, _ int) { got <- pl }}
	c.cmd = &exec.Cmd{}
	c.currentReq.BlurayMenu = true
	c.disc = discMenuState{edition: 19, playlist: "00800", dur: 9318}
	c.checkHandoff()
	c.Stop()
	select {
	case pl := <-got:
		t.Fatalf("handed over %s after the player closed", pl)
	case <-time.After(handoffSettle + time.Second):
	}
}

func TestHandoffWantedPicked(t *testing.T) {
	c := &Controller{OnDiscFeature: func(string, float64, int) {}}
	c.currentReq.BlurayMenu = true
	c.disc = discMenuState{edition: 3, playlist: "00100", dur: 300}
	if c.handoffWanted() {
		t.Error("a short title nobody picked (a trailer) must stay in the menu")
	}
	c.disc.picked = true
	if !c.handoffWanted() {
		t.Error("a short title the user picked should be handed over")
	}
	c.disc.dur = 8
	if c.handoffWanted() {
		t.Error("a few seconds' title stays in the menu")
	}
	c.disc.dur, c.disc.picked = 9949, false
	if !c.handoffWanted() {
		t.Error("the feature is handed over")
	}
	c.snap.DiscMenuActive = true
	if c.handoffWanted() {
		t.Error("not while the menu is up")
	}
}
