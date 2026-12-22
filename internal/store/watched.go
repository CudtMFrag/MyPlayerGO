package store

import (
	"crypto/sha1"
	"encoding/hex"
	"slices"
	"strings"
)

// 已看: the files the user finished or marked as watched, by media ID. It
// is apart from the play history, which keeps only the latest entries and
// can be cleared. A media server keeps its own.

// WatchedShare is how much of a file counts as having watched it (the
// pages' lists use the same share).
const WatchedShare = 0.95

// MediaID is the ID of the media at address p (vfs.BuildMediaItemFromPath).
func MediaID(p string) string {
	sum := sha1.Sum([]byte(p))
	return "media-" + hex.EncodeToString(sum[:6])
}

// WatchedItem names a file: its media ID and its address.
type WatchedItem struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	// Remote: a media server's item. Its mark is the server's; only its
	// history entry follows here.
	Remote bool `json:"remote,omitempty"`
}

// ids are what the item is known by. A file played by its address alone
// has an ID of its own kind ("file:…"), which the lists never ask for.
func (w WatchedItem) ids() []string {
	var out []string
	if w.Path != "" {
		out = append(out, MediaID(StripMediaToken(w.Path)))
	}
	if w.ID != "" && !strings.HasPrefix(w.ID, "file:") && !slices.Contains(out, w.ID) {
		out = append(out, w.ID)
	}
	return out
}

// Finished reports whether the entry was played to its end.
func (h HistoryEntry) Finished() bool {
	return h.DurationSec > 0 && h.PositionSec >= h.DurationSec*WatchedShare
}

// addWatched and dropWatched return a new list: snapshots share the old one.
func addWatched(list []string, items ...WatchedItem) []string {
	have := make(map[string]bool, len(list))
	for _, id := range list {
		have[id] = true
	}
	var add []string
	for _, it := range items {
		if it.Remote {
			continue
		}
		for _, id := range it.ids() {
			if !have[id] {
				have[id] = true
				add = append(add, id)
			}
		}
	}
	if len(add) == 0 {
		return list
	}
	return append(add, list...)
}

func dropWatched(list []string, items ...WatchedItem) []string {
	gone := map[string]bool{}
	for _, it := range items {
		for _, id := range it.ids() {
			gone[id] = true
		}
	}
	out := make([]string, 0, len(list))
	for _, id := range list {
		if !gone[id] {
			out = append(out, id)
		}
	}
	return out
}

// KeepWatched notes the finished files of hist as watched, before the
// entries can leave the history.
func (s *State) KeepWatched(hist []HistoryEntry) {
	var done []WatchedItem
	for _, h := range hist {
		if h.RemoteID == "" && h.Finished() {
			done = append(done, WatchedItem{ID: h.MediaID, Path: h.Path})
		}
	}
	s.Watched = addWatched(s.Watched, done...)
}

// SetWatched marks files watched or not. Their history entries follow: a
// watched one has nothing left to resume, one marked unwatched starts over.
func (s *State) SetWatched(items []WatchedItem, on bool) {
	ids := map[string]bool{}
	for _, it := range items {
		for _, id := range it.ids() {
			ids[id] = true
		}
	}
	if on {
		s.Watched = addWatched(s.Watched, items...)
	} else {
		s.Watched = dropWatched(s.Watched, items...)
	}
	hist := slices.Clone(s.History)
	for i, h := range hist {
		if h.DurationSec <= 0 || !slices.ContainsFunc(WatchedItem{ID: h.MediaID, Path: h.Path}.ids(), func(id string) bool { return ids[id] }) {
			continue
		}
		switch {
		case on:
			hist[i].PositionSec = h.DurationSec
		case h.Finished():
			hist[i].PositionSec = 0
		}
	}
	s.History = hist
}
