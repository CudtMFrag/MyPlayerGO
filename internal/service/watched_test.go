package service

import (
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

func TestWatched(t *testing.T) {
	a := newTestAPI(t)
	film := store.HistoryEntry{MediaID: "file:/f/a.mkv", Path: "/f/a.mkv", DurationSec: 1000, PlayedAt: 1}
	id := store.MediaID("/f/a.mkv")
	has := func() bool { return slices.Contains(a.store.Snapshot().Watched, id) }
	pos := func() float64 {
		for _, h := range a.store.Snapshot().History {
			if h.Path == film.Path {
				return h.PositionSec
			}
		}
		return -1
	}
	film.PositionSec = 500
	a.store.UpsertHistory(film)
	if has() {
		t.Fatal("half way is not watched")
	}
	film.PositionSec = 960
	a.store.UpsertHistory(film)
	if !has() {
		t.Fatal("finished: not watched")
	}
	// Neither the history's limit nor clearing it forgets it.
	for i := range 120 {
		a.store.UpsertHistory(store.HistoryEntry{Path: "/f/" + strconv.Itoa(i), DurationSec: 10, PositionSec: 5, PlayedAt: int64(i + 2)})
	}
	if pos() != -1 || !has() {
		t.Fatalf("after 120 more: position %v, watched %v", pos(), has())
	}
	_ = a.SaveHistory(nil)
	if !has() {
		t.Fatal("clearing the history dropped it")
	}

	// By hand: the entry has nothing to resume, then starts over.
	film.PositionSec = 300
	a.store.UpsertHistory(film)
	item := []store.WatchedItem{{ID: id, Path: film.Path}}
	_ = a.SetWatched(item, true)
	if !has() || pos() != 1000 {
		t.Fatalf("marked: watched %v position %v", has(), pos())
	}
	_ = a.SetWatched(item, false)
	if has() || pos() != 0 {
		t.Fatalf("unmarked: watched %v position %v", has(), pos())
	}
	a.store.UpsertHistory(store.HistoryEntry{Path: "/f/other", DurationSec: 10, PositionSec: 1, PlayedAt: 999})
	if has() {
		t.Error("an unmarked file came back")
	}
}

func TestWatchedSyncsBetweenPCs(t *testing.T) {
	_, port := testDav(t)
	pc1, pc2 := newTestPC(t, "Ann", port), newTestPC(t, "Ann", port)
	item := []store.WatchedItem{{Path: "smb://nas/v/a.mkv"}}
	has := func(p *testPC) bool {
		return slices.Contains(p.a.store.Snapshot().Watched, store.MediaID(item[0].Path))
	}
	_ = pc1.a.SetWatched(item, true)
	pc1.sync(t)
	pc2.sync(t)
	if !has(pc2) {
		t.Fatal("the mark did not reach the other PC")
	}
	time.Sleep(5 * time.Millisecond)
	_ = pc2.a.SetWatched(item, false)
	pc2.sync(t)
	pc1.sync(t)
	if has(pc1) {
		t.Error("the removal did not come back")
	}
}
