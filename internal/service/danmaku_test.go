package service

import (
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

func TestDanmakuNames(t *testing.T) {
	for _, c := range []struct {
		f            dmFilm
		query, match string
	}{
		{dmFilm{title: "觉醒年代", season: 1, episode: 3}, "觉醒年代", "觉醒年代 S01E03"},
		{dmFilm{title: "庆余年", season: 2, episode: 3}, "庆余年 第2季", "庆余年 S02E03"},
		{dmFilm{title: "三体", episode: 3}, "三体", "三体 S01E03"},
		{dmFilm{title: "流浪地球2", year: 2023}, "流浪地球2", "流浪地球2 (2023)"},
		{dmFilm{name: "home video.mkv"}, "home video", "home video"},
	} {
		if got := c.f.query(); got != c.query {
			t.Errorf("query %q, want %q", got, c.query)
		}
		if got := c.f.matchName(); got != c.match {
			t.Errorf("match %q, want %q", got, c.match)
		}
	}
}

func TestDanmakuPicks(t *testing.T) {
	a := &AppAPI{store: &store.Manager{DataDir: t.TempDir()}}
	a.dmSavePicks(func(m map[string]dmPick) { m["a"] = dmPick{Anime: "x", OffsetMs: 500} })
	a.dmSavePicks(func(m map[string]dmPick) { m["b"] = dmPick{File: "y.xml"} })
	m := a.dmPicks()
	if len(m) != 2 || m["a"].OffsetMs != 500 || m["b"].File != "y.xml" {
		t.Errorf("%+v", m)
	}
}

func TestDanmakuStyle(t *testing.T) {
	d := store.DanmakuStyle{Size: 900, Opacity: 1, Area: 60, Words: []string{" a ", "a", "", "b"}}.Normalized()
	if d.Size != 200 || d.Opacity != 10 || d.Area != 0 || d.Speed != 0 || len(d.Words) != 2 {
		t.Errorf("%+v", d)
	}
}
