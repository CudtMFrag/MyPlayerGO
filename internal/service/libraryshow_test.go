package service

import (
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

func TestTagShows(t *testing.T) {
	cases := []struct {
		dir, file, show string
		season          bool
	}{
		{"/TV/Game of Thrones/Season 1", "Game.of.Thrones.S01E01.mkv", "/TV/Game of Thrones", false},
		{"/TV/Game of Thrones/Season 2", "Game.of.Thrones.S02E01.mkv", "/TV/Game of Thrones", false},
		{"/TV/三国演义", "三国演义.S01E01.mkv", "/TV/三国演义", false},
		{"/TV/三国演义", "三国演义.S01E02.mkv", "/TV/三国演义", false},
		{"/TV/Show.S02.1080p.WEB-DL", "Show.S02E01.1080p.mkv", "/TV/Show.S02.1080p.WEB-DL", true},
		{"/TV/Show.S02.1080p.WEB-DL", "Show.S02E02.1080p.mkv", "/TV/Show.S02.1080p.WEB-DL", true},
		{"/TV/Mixed", "Alpha.S01E01.mkv", "", false},
		{"/TV/Mixed", "Beta.S01E01.mkv", "", false},
		{"/TV/Inception (2010)", "Inception.2010.mkv", "", false},
		{"/TV", "Loose.S01E01.mkv", "", false},
		{"/TV", "Loose.S01E02.mkv", "", false},
	}
	var items []vfs.MediaItem
	for _, c := range cases {
		items = append(items, vfs.MediaItem{ServerID: "nas", LibraryPath: "/TV", Dir: c.dir, Path: "smb://nas" + c.dir + "/" + c.file})
	}
	tagShows(items)
	for i, c := range cases {
		if items[i].ShowPath != c.show || items[i].ShowSeason != c.season {
			t.Errorf("%s/%s: show %q season %v, want %q %v", c.dir, c.file, items[i].ShowPath, items[i].ShowSeason, c.show, c.season)
		}
	}
	// A shortcut's library root is "/": its own folders are the shows.
	local := []vfs.MediaItem{
		{ServerID: "local", ShortcutID: "sc", LibraryPath: `D:\TV`, Dir: "/Dark/Season 1", Path: `D:\TV\Dark\Season 1\Dark.S01E01.mkv`},
		{ServerID: "local", ShortcutID: "sc", LibraryPath: `D:\TV`, Dir: "/", Path: `D:\TV\Film.2010.mkv`},
	}
	tagShows(local)
	if local[0].ShowPath != "/Dark" || local[1].ShowPath != "" {
		t.Errorf("local: %q %q", local[0].ShowPath, local[1].ShowPath)
	}
}
