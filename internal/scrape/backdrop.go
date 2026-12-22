package scrape

import (
	"context"
	"strings"
	"time"
)

// Matches keep a backdrop 1280 wide, enough for cards. A page that fills
// the window with it asks for the original, fetched once when first shown
// (keeping every film's would take several times the space).

const smallBackdrop = "_w1280."

// FullBackdrop returns the image name of key's backdrop at its original
// size, or "" when there is none better than what the match has.
func (sc *Scraper) FullBackdrop(ctx context.Context, key string) string {
	m, ok := sc.store.Get(key)
	if !ok || m.ID == 0 || !strings.Contains(m.Backdrop, smallBackdrop) {
		return ""
	}
	name := strings.Replace(m.Backdrop, smallBackdrop, "_original.", 1)
	if sc.store.hasImage(name) {
		return name
	}
	p, err := sc.provider(sc.config(), "tmdb")
	if err != nil {
		return ""
	}
	c, ok := p.(*tmdb)
	if !ok {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	d, err := c.detail(ctx, m.Kind, m.ID)
	if err != nil {
		return ""
	}
	paths := []string{d.BackdropPath}
	for _, b := range d.Images.Backdrops {
		paths = append(paths, b.FilePath)
	}
	for _, fp := range paths {
		if fp != "" && imageName(fp, "w1280") == m.Backdrop {
			return c.download(ctx, sc.store, fp, "original")
		}
	}
	return ""
}
