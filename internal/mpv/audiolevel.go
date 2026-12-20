package mpv

import (
	"encoding/json"
	"math"
	"os/exec"
	"strconv"
	"time"
)

// The output's loudness, for the pages' level meters (the mini player's
// bars, the turntable's VU meter): an astats filter, which passes the audio
// through unchanged, measures the RMS level of each ~60 ms, read through
// af-metadata. Bitstream passthrough takes no filters, so the filter is
// removed while it is on.

const levelLabel = "@mpglevel"

const levelFilter = levelLabel + ":lavfi=[astats=metadata=1:reset=3:measure_perchannel=none:measure_overall=RMS_level+Peak_level]"

func levelArg() string { return "--af=" + levelFilter }

// setLevelFilter adds or removes the meter's filter (passthrough on: off).
func (c *Controller) setLevelFilter(on bool) {
	if on {
		_ = c.send("af", "remove", levelLabel)
		_ = c.send("af", "add", levelFilter)
	} else {
		_ = c.send("af", "remove", levelLabel)
	}
}

// watchLevel reads the level eight times a second while the file plays.
func (c *Controller) watchLevel(cmd *exec.Cmd, proc mpvProc, seq int64) {
	t := time.NewTicker(125 * time.Millisecond)
	defer t.Stop()
	for range t.C {
		c.mu.Lock()
		if seq != c.sessionSeq.Load() || c.cmd != cmd || c.proc != proc {
			c.mu.Unlock()
			return
		}
		playing := c.snap.Playing && !c.snap.Loading && !c.passthrough
		cc := c.cmdc
		wanted := c.LevelWanted
		c.mu.Unlock()
		// Read only while someone looks at a meter (the library window's
		// mini player in front): the updates repaint, which cost a GPU's
		// worth of compositing when sent all the time.
		if !playing || cc == nil || wanted == nil || !wanted() {
			continue
		}
		raw, err := cc.call(time.Second, "get_property", "af-metadata/"+levelLabel[1:])
		if err != nil {
			continue
		}
		var m map[string]string
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		db, ok := parseLevel(m["lavfi.astats.Overall.RMS_level"])
		if !ok {
			continue
		}
		c.mu.Lock()
		f := c.OnLevel
		c.mu.Unlock()
		if f != nil {
			f(db)
		}
	}
}

func parseLevel(s string) (float64, bool) {
	if s == "" {
		return 0, false
	}
	if s == "-inf" {
		return -90, true
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) {
		return 0, false
	}
	return math.Max(-90, math.Min(0, v)), true
}
