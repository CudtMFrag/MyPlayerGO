package service

import (
	"errors"
	"sort"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// A show's folder in the browser: its episodes, in the folder itself or in
// season folders, stand as one poster, and its page lists every season.

// FolderEpisode is an episode of a show's folder, as its listing has it,
// with the numbers its name gives.
type FolderEpisode struct {
	Item    vfs.MediaItem `json:"item"`
	Season  int           `json:"season"`
	Episode int           `json:"episode"`
}

// FolderShow is what a show's folder tells the poster wall: an episode to
// match (the show's poster and title come with its match) and every
// episode's media ID, for the count and what was watched.
type FolderShow struct {
	Sample vfs.MediaItem `json:"sample"`
	IDs    []string      `json:"ids"`
	// Season: the folder is one season of the show, better known by its own name.
	Season bool `json:"season,omitempty"`
}

const (
	maxSeasonDirs = 60
	// maxLooseDirs: with more sub-folders that aren't named as seasons, a
	// folder is a collection; they aren't opened to find out.
	maxLooseDirs = 3
)

type lister func(p string) (vfs.Listing, error)

// showEpisodes lists the episodes of the show kept in the folder at path,
// in order; nil when it isn't one show's folder.
func showEpisodes(list lister, path string) ([]FolderEpisode, error) {
	l, err := list(path)
	if err != nil {
		return nil, err
	}
	var out []FolderEpisode
	titles := map[string]bool{}
	numbered := 0
	// season < 0: whatever the names say.
	add := func(l vfs.Listing, season int) {
		for _, e := range l.Entries {
			if e.Media == nil || e.Kind != "video" || scrape.IsExtra(e.Name) {
				continue
			}
			m := *e.Media
			if m.ModTime == 0 {
				m.ModTime = e.ModTime
			}
			g := scrape.ParsePath(m.Path)
			ep := FolderEpisode{Item: m, Season: g.Season, Episode: g.Episode}
			if season >= 0 {
				ep.Season = season
			} else if ep.Season == 0 {
				ep.Season = 1
			}
			if g.Episode > 0 {
				numbered++
				if k := scrape.TitleKey(g.Title); k != "" {
					titles[k] = true
				}
			}
			out = append(out, ep)
		}
	}
	type sub struct {
		path   string
		season int
	}
	var seasons, loose []sub
	packs := map[string]bool{}
	for _, e := range l.Entries {
		if e.Media != nil || e.Kind != "folder" || scrape.SidelineFolder(e.Name) {
			continue
		}
		if n, title, ok := scrape.SeasonFolder(e.Name); ok {
			seasons = append(seasons, sub{e.Path, n})
			if title != "" {
				packs[title] = true
			}
		} else {
			loose = append(loose, sub{e.Path, -1})
		}
	}
	add(l, -1)
	own := len(out)
	switch {
	case len(packs) > 1 || len(seasons) > maxSeasonDirs:
		return nil, nil // season packs of several shows
	case len(seasons) > 0:
		titles = map[string]bool{} // the season folders say it is one show
	case own > 0:
		// Its episodes lie in the folder itself.
	case len(loose) > 0 && len(loose) <= maxLooseDirs:
		seasons = loose
	default:
		return nil, nil
	}
	named := len(seasons) > 0 && seasons[0].season >= 0
	for _, s := range seasons {
		if sl, err := list(s.path); err == nil {
			add(sl, s.season)
		}
	}
	if numbered == 0 || numbered*2 < len(out) || len(out) < 2 && !named || !named && len(titles) > 1 {
		return nil, nil
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Season != b.Season {
			// Specials after the seasons.
			return b.Season == 0 || a.Season != 0 && a.Season < b.Season
		}
		return a.Episode < b.Episode
	})
	return out, nil
}

// FolderEpisodes lists every episode of a show's folder, for its page.
func (a *AppAPI) FolderEpisodes(kind, id, path string) ([]FolderEpisode, error) {
	_, list, err := a.browsed(kind, id)
	if err != nil {
		return nil, err
	}
	eps, err := showEpisodes(list, path)
	if err == nil && len(eps) == 0 {
		err = errors.New(i18n.T("svc.err.folderNotFound"))
	}
	return eps, err
}
