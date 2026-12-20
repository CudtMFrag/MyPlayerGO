package mpv

// A disc's menu hands its feature over to direct playback.
//
// In menu mode libbluray demuxes only the primary video: a Dolby Vision
// profile 7 disc loses its enhancement layer (and so plays as HDR10), the
// disc draws its own subtitles past the app's style, and BD-J discs draw
// their own timeline over ours. Once the menu starts a feature-length
// title, the app reopens the disc directly at that playlist and position,
// keeping the audio stream the menu chose; the menu stays a button away.

import (
	"encoding/json"
	"regexp"
	"strconv"
	"time"
)

// handoffMinDur is the shortest title handed over on its own: a feature
// or an episode, not a trailer, a warning or a menu's background loop.
const handoffMinDur = 20 * 60

// handoffPickedMin is the shortest title handed over when the user just
// picked it in the menu (a test disc's clips, an extra): first-play
// warnings and trailers start without a pick, so they stay in the menu.
const handoffPickedMin = 20

// handoffPickWindow is how soon after a pick the title must start.
const handoffPickWindow = 8 * time.Second

// handoffSettle is how long the title must play outside the menu first,
// so a menu that only flashes a title doesn't trigger it.
const handoffSettle = 1500 * time.Millisecond

type discMenuState struct {
	edition  int     // mpv's current-edition (-1 none)
	playlist string  // its MPLS ("00800")
	dur      float64 // its length in seconds
	timer    *time.Timer
	timerPL  string // the playlist timer is armed for
	done     bool   // handed over (once per launch)
	// pickedAt is the user's last select in the menu; picked says the
	// current title started right after one.
	pickedAt time.Time
	picked   bool
	// topSent: the jump to the top menu asked for by the request is done.
	topSent bool
	// poll identifies the running pollDiscEdition loop (nil: none).
	poll *struct{}
}

// discPollEvery: mpv sends no change of current-edition while a disc's
// menu plays (the title changes inside the menu playback), so the menu's
// title is also read this often.
const discPollEvery = time.Second

// pollDiscEdition follows the menu's title until the disc is handed over or
// another file plays.
func (c *Controller) pollDiscEdition() {
	c.mu.Lock()
	if c.disc.poll != nil || !c.currentReq.BlurayMenu {
		c.mu.Unlock()
		return
	}
	mine := &struct{}{}
	c.disc.poll = mine
	seq := c.sessionSeq.Load()
	c.mu.Unlock()
	t := time.NewTicker(discPollEvery)
	defer t.Stop()
	for range t.C {
		c.mu.Lock()
		live := c.disc.poll == mine && seq == c.sessionSeq.Load() && c.currentReq.BlurayMenu && !c.disc.done
		last := c.disc.edition
		c.mu.Unlock()
		if !live {
			return
		}
		cc := c.conn()
		if cc == nil {
			return
		}
		if raw, err := cc.call(2*time.Second, "get_property", "disc-menu-active"); err == nil {
			var on bool
			if json.Unmarshal(raw, &on) == nil {
				c.mu.Lock()
				changed := c.disc.poll == mine && c.snap.DiscMenuActive != on
				if changed {
					c.snap.DiscMenuActive = on
					c.dirty = true
				}
				c.mu.Unlock()
				if changed {
					c.checkHandoff()
				}
			}
		}
		raw, err := cc.call(2*time.Second, "get_property", "current-edition")
		var n int
		if err != nil || json.Unmarshal(raw, &n) != nil || n == last {
			continue
		}
		c.readDiscEdition(n)
	}
}

// resetDiscMenu forgets the menu's title. c.mu held.
func (c *Controller) resetDiscMenu() {
	if c.disc.timer != nil {
		c.disc.timer.Stop()
	}
	c.disc = discMenuState{edition: -1}
}

// editionTitleRE reads libbluray's edition names, "title: 20 (02:45:49.022) (00800.mpls)".
var editionTitleRE = regexp.MustCompile(`\((\d+):(\d{2}):(\d{2})(?:\.(\d+))?\)\s*\((\d{5})\.mpls\)`)

// parseEditionTitle returns the playlist and length an edition name states.
func parseEditionTitle(t string) (playlist string, dur float64, ok bool) {
	m := editionTitleRE.FindStringSubmatch(t)
	if m == nil {
		return "", 0, false
	}
	h, _ := strconv.Atoi(m[1])
	mi, _ := strconv.Atoi(m[2])
	s, _ := strconv.Atoi(m[3])
	dur = float64(h*3600 + mi*60 + s)
	if m[4] != "" {
		frac, _ := strconv.ParseFloat("0."+m[4], 64)
		dur += frac
	}
	return m[5], dur, true
}

// readDiscEdition looks up the menu's new title in mpv's edition list.
func (c *Controller) readDiscEdition(n int) {
	seq := c.sessionSeq.Load()
	cc := c.conn()
	if cc == nil {
		return
	}
	raw, err := cc.call(2*time.Second, "get_property", "edition-list")
	if err != nil {
		return
	}
	var list []struct {
		ID    int    `json:"id"`
		Title string `json:"title"`
	}
	if json.Unmarshal(raw, &list) != nil {
		return
	}
	pl, dur := "", 0.0
	for _, e := range list {
		if e.ID == n {
			pl, dur, _ = parseEditionTitle(e.Title)
			break
		}
	}
	c.mu.Lock()
	if seq != c.sessionSeq.Load() || !c.currentReq.BlurayMenu {
		c.mu.Unlock()
		return // another file since
	}
	c.disc.edition, c.disc.playlist, c.disc.dur = n, pl, dur
	c.disc.picked = !c.disc.pickedAt.IsZero() && time.Since(c.disc.pickedAt) < handoffPickWindow
	c.mu.Unlock()
	c.checkHandoff()
}

// handoffWanted says whether the menu's title should go to direct playback
// now. c.mu held.
func (c *Controller) handoffWanted() bool {
	if !c.currentReq.BlurayMenu || c.disc.done || c.OnDiscFeature == nil {
		return false
	}
	if c.snap.DiscMenuActive || c.snap.Loading || c.disc.playlist == "" {
		return false
	}
	if c.disc.dur < handoffMinDur && !(c.disc.picked && c.disc.dur >= handoffPickedMin) {
		return false
	}
	if c.store != nil && c.store.Snapshot().Settings.DiscMenuKeep {
		return false
	}
	return true
}

// checkHandoff arms (or disarms) the handover as the menu's state moves.
func (c *Controller) checkHandoff() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.handoffWanted() {
		if c.disc.timer != nil {
			c.disc.timer.Stop()
			c.disc.timer = nil
		}
		return
	}
	pl, seq := c.disc.playlist, c.sessionSeq.Load()
	if c.disc.timer != nil {
		if c.disc.timerPL == pl {
			return
		}
		// Another title since it was armed (a pick passes through the
		// menu's background loop on its way to the feature): start over.
		c.disc.timer.Stop()
	}
	c.disc.timerPL = pl
	c.disc.timer = time.AfterFunc(handoffSettle, func() { c.fireHandoff(pl, seq) })
}

func (c *Controller) fireHandoff(playlist string, seq int64) {
	c.mu.Lock()
	if c.disc.timerPL != playlist {
		c.mu.Unlock()
		return // re-armed for another title
	}
	c.disc.timer = nil
	if seq != c.sessionSeq.Load() || c.disc.playlist != playlist || (c.cmd == nil && c.proc == nil) || !c.handoffWanted() {
		c.mu.Unlock()
		return
	}
	c.disc.done = true
	pos, dur := c.snap.TimePos, c.snap.Duration
	if pos < 0 || (dur > 0 && pos > dur) {
		pos = 0
	}
	pid := 0
	for _, t := range c.snap.Tracks {
		if t.Type == "audio" && t.Selected {
			pid = t.SrcID
			break
		}
	}
	c.snap.DiscHandoff = true
	c.dirty = true
	cb := c.OnDiscFeature
	c.mu.Unlock()
	go cb(playlist, pos, pid)
}

// HandoffFailed clears the handover notice when the disc couldn't be
// reopened directly (the menu playback goes on).
func (c *Controller) HandoffFailed() {
	c.mu.Lock()
	c.snap.DiscHandoff = false
	c.dirty = true
	c.mu.Unlock()
}

// notePick records a select in the disc's menu (key or click).
func (c *Controller) notePick() {
	c.mu.Lock()
	c.disc.pickedAt = time.Now()
	c.mu.Unlock()
}

// jumpTopMenu, for a request that asked for it (back to the menu from
// direct playback), skips the disc's first-play intros: once the menu
// playback is up it calls the top menu.
func (c *Controller) jumpTopMenu() {
	c.mu.Lock()
	if !c.currentReq.BlurayMenu || !c.currentReq.MenuTop || c.disc.topSent {
		c.mu.Unlock()
		return
	}
	c.disc.topSent = true
	seq := c.sessionSeq.Load()
	c.mu.Unlock()
	time.AfterFunc(700*time.Millisecond, func() {
		if seq == c.sessionSeq.Load() {
			_ = c.send("discnav", "menu")
		}
	})
}
