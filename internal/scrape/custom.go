package scrape

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
)

// Custom is what the user writes over a file's metadata. Poster and
// Backdrop: "" keeps the current picture, "none" removes it, otherwise an
// http(s) URL or a local image file to copy into the cache.
type Custom struct {
	Title         string `json:"title"`
	OriginalTitle string `json:"originalTitle"`
	Year          int    `json:"year"`
	Kind          string `json:"kind"`
	Season        int    `json:"season"`
	Episode       int    `json:"episode"`
	Overview      string `json:"overview"`
	Poster        string `json:"poster"`
	Backdrop      string `json:"backdrop"`
}

// SaveCustom stores the user's own metadata for key, over what it had.
// Automatic and re-scraping leave it alone; only Apply (修正匹配) or
// Forget (恢复自动匹配) replace it.
func (sc *Scraper) SaveCustom(ctx context.Context, key string, c Custom) (Meta, error) {
	c.Title = strings.TrimSpace(c.Title)
	if c.Title == "" {
		return Meta{}, errors.New(i18n.T("scrape.err.emptyTitle"))
	}
	if c.Kind != "tv" {
		c.Kind = "movie"
	}
	m, had := sc.store.Get(key)
	if !had {
		m = Meta{Source: "custom"}
	}
	if m.Kind != c.Kind || m.Title != c.Title {
		// Another film or show: the old one's episode details don't apply.
		if m.Kind != c.Kind {
			m.EpisodeTitle, m.EpisodeOverview, m.Still = "", "", ""
		}
	}
	m.Title, m.OriginalTitle, m.Year, m.Kind = c.Title, strings.TrimSpace(c.OriginalTitle), c.Year, c.Kind
	m.Overview = strings.TrimSpace(c.Overview)
	if c.Kind == "tv" {
		m.Season, m.Episode = max(c.Season, 0), max(c.Episode, 0)
	} else {
		m.Season, m.Episode = 0, 0
	}
	var err error
	if m.Poster, err = sc.customImage(ctx, c.Poster, m.Poster, "poster"); err != nil {
		return Meta{}, err
	}
	if m.Backdrop, err = sc.customImage(ctx, c.Backdrop, m.Backdrop, "fanart"); err != nil {
		return Meta{}, err
	}
	m.Custom, m.Locked = true, true
	m.FetchedAt = sc.nowMs()
	if err := sc.store.Put(key, m); err != nil {
		return m, err
	}
	return m, nil
}

func (sc *Scraper) customImage(ctx context.Context, src, cur, tag string) (string, error) {
	src = strings.TrimSpace(src)
	switch {
	case src == "":
		return cur, nil
	case src == "none":
		return "", nil
	case isHTTP(src):
		if n := fetchImage(ctx, sc.hc, sc.store, src, urlImageName(src, "user"+tag)); n != "" {
			return n, nil
		}
		return "", errors.New(i18n.T("scrape.err.imgDownload"))
	}
	fi, err := os.Stat(src)
	if err != nil || fi.IsDir() {
		return "", errors.New(i18n.T("scrape.err.imgNotFound"))
	}
	if fi.Size() > maxArtSize {
		return "", errors.New(i18n.T("scrape.err.imgTooLarge"))
	}
	b, err := os.ReadFile(src)
	if err != nil {
		return "", errors.New(i18n.T("scrape.err.imgRead"))
	}
	return sc.store.ImportImage(b, filepath.Ext(src))
}
