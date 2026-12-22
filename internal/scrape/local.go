package scrape

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"
)

// What lies next to a file or in a folder, read without the network: NFOs
// and artwork when 自动刮削 is off, a file's own poster when nothing
// matched it, and the covers of folders in the browser.

// localReaders bounds the folders read at once.
const localReaders = 4

// Partial is what is known of an unmatched file that has artwork next to
// it: its pictures and what its name says. It is kept in memory only, so
// the file still counts as unmatched.
func (sc *Scraper) Partial(key string) (Meta, bool) {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	m, ok := sc.partial[key]
	return m, ok
}

func (sc *Scraper) setPartial(key string, li *localInfo, g Guess) {
	m := Meta{Source: "local", Kind: g.Kind, Title: g.Title, Year: g.Year}
	if m.Kind == "" {
		m.Kind = "movie"
	}
	if m.Kind == "tv" {
		m.Season, m.Episode = g.Season, g.Episode
	}
	li.applyArt(&m)
	sc.mu.Lock()
	defer sc.mu.Unlock()
	if li.poster == "" && li.backdrop == "" {
		delete(sc.partial, key)
		return
	}
	sc.partial[key] = m
}

// ClearPartial forgets them (the picture cache was cleared).
func (sc *Scraper) ClearPartial() {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	clear(sc.partial)
}

// ReadLocal reads the NFOs and artwork next to a file in the background,
// never the network; OnUpdate tells when there was something.
func (sc *Scraper) ReadLocal(key, fileName string) {
	sc.mu.Lock()
	if sc.locals[key] {
		sc.mu.Unlock()
		return
	}
	sc.locals[key] = true
	sc.mu.Unlock()
	go func() {
		sc.localSem <- struct{}{}
		m, ok := sc.readLocal(key, fileName)
		<-sc.localSem
		sc.mu.Lock()
		delete(sc.locals, key)
		sc.mu.Unlock()
		if ok && sc.OnUpdate != nil {
			sc.OnUpdate(key, m)
		}
	}()
}

func (sc *Scraper) readLocal(key, fileName string) (Meta, bool) {
	if m, ok := sc.store.Get(key); ok {
		return m, true
	}
	g := guessFor(key, fileName)
	li := sc.local(key, g, time.Time{})
	if m, ok := sc.fromNFO(context.Background(), &li, g, true); ok {
		li.applyArt(&m)
		if sc.store.Put(key, m) == nil {
			sc.mu.Lock()
			delete(sc.partial, key)
			sc.mu.Unlock()
		}
		return m, true
	}
	sc.setPartial(key, &li, g)
	return sc.Partial(key)
}

// Cover is what a folder in the browser shows for itself.
type Cover struct {
	Poster string // cached image name of the folder's own poster, "" if none
	Film   string // the file name of the one film in it, "" if there are more, or none
	Series bool   // a show's folder
}

// FolderCover looks into a folder: its own poster (poster.jpg, folder.jpg,
// or the poster named after the film), and whether it holds just one film.
// A folder with music keeps its cover to itself (it is an album's). fresh
// reads the folder again rather than its cached listing.
func (sc *Scraper) FolderCover(dir Folder, isAudio func(name string) bool, fresh bool) (Cover, error) {
	var since time.Time
	if fresh {
		since = sc.now()
	}
	sc.localSem <- struct{}{}
	defer func() { <-sc.localSem }()
	es, err := sc.list(dir, since)
	if err != nil {
		return Cover{}, err
	}
	n := indexNames(es)
	films := n.films()
	if len(films) == 0 && slices.ContainsFunc(es, func(e DirEntry) bool { return !e.Dir && isAudio(e.Name) }) {
		return Cover{}, nil
	}
	_, inSeason := seasonDir(dir.Name())
	c := Cover{Series: n.file("tvshow.nfo") != ""}
	if len(films) == 1 && !c.Series && !inSeason {
		if g := ParsePath(dir.Name() + "/" + films[0]); g.Episode == 0 {
			c.Film = films[0]
		}
	}
	art := n.image(posterNames[:3]...)
	if art == "" && len(films) == 1 {
		base := films[0][:strings.LastIndexByte(films[0], '.')]
		art = n.image(base+"-poster", base+"-cover", "movie", base)
	}
	if art != "" {
		// A poster replaced since it was copied has another size.
		if fi, err := os.Stat(sc.store.ImagePath(artName(dir, art, "poster"))); err == nil && fi.Size() != n[strings.ToLower(art)].Size {
			since = sc.now()
		}
		c.Poster = sc.copyArt(dir, art, "poster", since)
	}
	return c, nil
}
