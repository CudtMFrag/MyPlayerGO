package service

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// What a file's container says about its dynamic range (vfs.SniffVideo),
// asked for by the cards whose name only suggests it: a name holding
// "Dolby Vision" or 杜比视界 is often a demo clip's title, not its format.
// Results are kept by server and path, in memory and in data/facts.json.

var facts = struct {
	mu      sync.Mutex
	loaded  bool
	entries map[string]vfs.VideoFacts
	sem     chan struct{}
	slow    sync.Mutex
	dirty   bool
}{entries: map[string]vfs.VideoFacts{}, sem: make(chan struct{}, 3)}

func (a *AppAPI) factsFile() string { return filepath.Join(a.store.DataDir, "facts.json") }

func (a *AppAPI) loadFactsLocked() {
	if facts.loaded {
		return
	}
	facts.loaded = true
	if b, err := os.ReadFile(a.factsFile()); err == nil {
		_ = json.Unmarshal(b, &facts.entries)
	}
}

func (a *AppAPI) saveFacts() {
	facts.mu.Lock()
	if !facts.dirty {
		facts.mu.Unlock()
		return
	}
	facts.dirty = false
	b, err := json.Marshal(facts.entries)
	facts.mu.Unlock()
	if err == nil {
		_ = os.WriteFile(a.factsFile(), b, 0o644)
	}
}

// MediaFacts reads the containers of a server's files (at most a few at a
// time) and returns, by path, the dynamic range they declare. Files that
// don't say are left out.
func (a *AppAPI) MediaFacts(serverID string, paths []string) map[string]vfs.VideoFacts {
	out := map[string]vfs.VideoFacts{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	facts.mu.Lock()
	a.loadFactsLocked()
	facts.mu.Unlock()
	for _, p := range paths {
		if len(out) > 400 {
			break
		}
		key := "v2\x00" + serverID + "\x00" + p // v2: container by its bytes, MediaInfo fallback
		facts.mu.Lock()
		f, ok := facts.entries[key]
		facts.mu.Unlock()
		if ok {
			if f.Known {
				out[p] = f
			}
			continue
		}
		wg.Add(1)
		go func(p, key string) {
			defer wg.Done()
			facts.sem <- struct{}{}
			// One file at a time while a film plays.
			if a.mpv.Snapshot().Playing {
				facts.slow.Lock()
				defer facts.slow.Unlock()
			}
			f, ok := a.sniffFile(serverID, p)
			<-facts.sem
			if !ok {
				return // unreadable now: ask again next time
			}
			facts.mu.Lock()
			facts.entries[key] = f
			facts.dirty = true
			facts.mu.Unlock()
			if f.Known {
				mu.Lock()
				out[p] = f
				mu.Unlock()
			}
		}(p, key)
	}
	wg.Wait()
	go a.saveFacts()
	return out
}

// sniffFile opens a file as the player would and reads its header; ok is
// false when it couldn't be opened.
func (a *AppAPI) sniffFile(serverID, p string) (vfs.VideoFacts, bool) {
	if !vfs.IsVideoFile(p) {
		return vfs.VideoFacts{}, true
	}
	req, err := a.resolvePlayable(mpv.PlayRequest{Path: p, ServerID: serverID, ForceDirect: true})
	if err != nil {
		return vfs.VideoFacts{}, false
	}
	if req.ChaptersFile != "" {
		defer os.Remove(req.ChaptersFile)
	}
	if req.DiscDevice != "" || len(req.DiscStreams) > 0 || req.BlurayMenu {
		return vfs.VideoFacts{}, true
	}
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	target := req.Path
	var rs io.ReadSeeker
	var size int64 = -1
	if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
		hr := &httpRangeReader{ctx: ctx, url: target, size: -1}
		if err := hr.fill(0, 64<<10); err != nil {
			return vfs.VideoFacts{}, false
		}
		rs, size = hr, hr.size
	} else {
		f, err := os.Open(target)
		if err != nil {
			return vfs.VideoFacts{}, false
		}
		defer f.Close()
		if st, err := f.Stat(); err == nil {
			size = st.Size()
		}
		rs = f
	}
	f := vfs.SniffVideo(rs, size, p)
	if !f.DV && f.Transfer == "" && a.mpv.Snapshot().Playing {
		// MediaInfo reads much more of the file: not while a film plays
		// (it would take the share's bandwidth); asked again later.
		return f, false
	}
	if !f.DV && f.Transfer == "" {
		// The container doesn't state it (an MP4 without a colr box, a
		// transport stream): MediaInfo reads the stream itself.
		if pr, err := a.ProbeMedia(serverID, p); err == nil && pr.Video != nil {
			f.Known = true
			switch strings.ToUpper(pr.Video.Transfer) {
			case "PQ", "SMPTE2084", "SMPTE ST 2084":
				f.Transfer = "pq"
			case "HLG", "ARIB-STD-B67":
				f.Transfer = "hlg"
			case "":
			default:
				f.Transfer = "sdr"
			}
			if pr.Video.DoviProfile > 0 {
				f.DV, f.DVProfile = true, pr.Video.DoviProfile
			}
			if f.Transfer == "" && !f.DV {
				f.Known = false
			}
		}
	}
	return f, true
}
