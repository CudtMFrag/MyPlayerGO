package service

import (
	"path"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// tagShows marks the episodes among a library scan's files with their
// show's folder (MediaItem.ShowPath), by the rules of showEpisodes: the
// folder above their season folders, or the one they lie in. The home shows
// each such folder as one poster.
func tagShows(items []vfs.MediaItem) {
	type group struct {
		items    []int
		numbered int
		titles   map[string]bool
		packs    map[string]bool
		named    bool // in season folders
		season   bool
	}
	groups := map[string]*group{}
	guess := make([]scrape.Guess, len(items))
	place := func(key, dir string, i int, named, season bool, pack string) {
		k := key + "\x00" + dir
		g := groups[k]
		if g == nil {
			g = &group{titles: map[string]bool{}, packs: map[string]bool{}}
			groups[k] = g
		}
		g.items = append(g.items, i)
		g.named = g.named || named
		g.season = season
		if pack != "" {
			g.packs[pack] = true
		}
		if guess[i].Episode > 0 {
			g.numbered++
			if t := scrape.TitleKey(guess[i].Title); t != "" {
				g.titles[t] = true
			}
		}
	}
	for i := range items {
		m := &items[i]
		if m.Dir == "" || m.HasBlurayMenu || scrape.IsExtra(path.Base(strings.ReplaceAll(m.Path, "\\", "/"))) {
			continue
		}
		guess[i] = scrape.ParsePath(m.Path)
		key := m.ServerID + "\x00" + m.ShortcutID + "\x00" + m.LibraryPath
		root := "/"
		if m.ShortcutID == "" && m.LibraryPath != "" {
			root = path.Clean("/" + strings.Trim(m.LibraryPath, "/"))
		}
		dir := path.Clean("/" + strings.Trim(m.Dir, "/"))
		if dir == root {
			continue // loose files of the library itself
		}
		up := path.Dir(dir)
		_, pack, isSeason := scrape.SeasonFolder(path.Base(dir))
		switch {
		case isSeason && up != root:
			place(key, up, i, true, false, pack)
		case isSeason:
			place(key, dir, i, true, true, "")
		default:
			place(key, dir, i, false, false, "")
		}
	}
	for k, g := range groups {
		if len(g.packs) > 1 || g.numbered == 0 || g.numbered*2 < len(g.items) ||
			!g.named && (len(g.items) < 2 || len(g.titles) > 1) {
			continue
		}
		dir := k[strings.LastIndex(k, "\x00")+1:]
		for _, i := range g.items {
			items[i].ShowPath, items[i].ShowSeason = dir, g.season
		}
	}
}
