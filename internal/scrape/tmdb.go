package scrape

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
)

var (
	errBadKey   error = i18n.Error("scrape.err.tmdbBadKey")
	errNotFound error = i18n.Error("scrape.err.tmdbNotFound")
	errLimited  error = i18n.Error("scrape.err.tmdbLimited")
)

// tmdb is one configured TMDB client.
type tmdb struct {
	cfg Config
	hc  *http.Client
	st  *Store
}

func (c *tmdb) id() string       { return "tmdb" }
func (c *tmdb) honorsYear() bool { return true }

// get fetches base+p with q and decodes the JSON body into out. The key is
// sent as a Bearer token (v4) or api_key parameter (v3) and never appears
// in returned errors.
func (c *tmdb) get(ctx context.Context, p string, q url.Values, out any) error {
	if q == nil {
		q = url.Values{}
	}
	key := strings.TrimSpace(c.cfg.TMDBKey)
	bearer := strings.HasPrefix(key, "eyJ")
	if !bearer {
		q.Set("api_key", key)
	}
	u := strings.TrimRight(c.cfg.TMDBBase, "/") + p + "?" + q.Encode()
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return errors.New(i18n.T("scrape.err.tmdbBadUrl"))
		}
		req.Header.Set("Accept", "application/json")
		if bearer {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := c.hc.Do(req)
		if err != nil {
			return netError(ctx, "TMDB", err)
		}
		switch resp.StatusCode {
		case http.StatusOK:
			err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
			resp.Body.Close()
			if err != nil {
				return errors.New(i18n.T("scrape.err.tmdbBadData"))
			}
			return nil
		case http.StatusTooManyRequests:
			resp.Body.Close()
			if attempt > 0 {
				return errLimited
			}
			wait := time.Second
			if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n > 0 {
				wait = min(time.Duration(n)*time.Second, 5*time.Second)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
			continue
		}
		resp.Body.Close()
		switch resp.StatusCode {
		case http.StatusUnauthorized:
			return errBadKey
		case http.StatusNotFound:
			return errNotFound
		}
		return fmt.Errorf("%s", i18n.T("scrape.err.tmdbHttp", resp.StatusCode))
	}
}

// netError strips the request URL (which may carry the key) from a transport error.
func netError(ctx context.Context, host string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	return fmt.Errorf("%s", i18n.T("scrape.err.connectHost", host, err))
}

type tmdbResult struct {
	ID            int     `json:"id"`
	Title         string  `json:"title"`
	OriginalTitle string  `json:"original_title"`
	Name          string  `json:"name"`
	OriginalName  string  `json:"original_name"`
	ReleaseDate   string  `json:"release_date"`
	FirstAirDate  string  `json:"first_air_date"`
	Overview      string  `json:"overview"`
	PosterPath    string  `json:"poster_path"`
	Popularity    float64 `json:"popularity"`
}

// search runs /search/{kind} (both kinds for "") and returns the first
// page as candidates.
func (c *tmdb) search(ctx context.Context, kind, query string, year int) ([]*cand, error) {
	if kind == "" {
		var all []*cand
		for _, k := range []string{"movie", "tv"} {
			res, err := c.searchKind(ctx, k, query, year)
			if err != nil {
				return nil, err
			}
			all = append(all, res...)
		}
		return all, nil
	}
	return c.searchKind(ctx, kind, query, year)
}

func (c *tmdb) searchKind(ctx context.Context, kind, query string, year int) ([]*cand, error) {
	q := url.Values{}
	q.Set("query", query)
	q.Set("language", c.cfg.Language)
	q.Set("include_adult", "false")
	q.Set("page", "1")
	if c.cfg.Region != "" && kind != "tv" {
		q.Set("region", c.cfg.Region) // release titles and dates of that country
	}
	if year > 0 {
		if kind == "tv" {
			q.Set("first_air_date_year", strconv.Itoa(year))
		} else {
			q.Set("year", strconv.Itoa(year))
		}
	}
	var body struct {
		Results []tmdbResult `json:"results"`
	}
	if err := c.get(ctx, "/search/"+kind, q, &body); err != nil {
		return nil, err
	}
	out := make([]*cand, 0, len(body.Results))
	for _, r := range body.Results {
		cd := &cand{popularity: r.Popularity, firstFor: map[string]bool{}}
		cd.Source, cd.ID, cd.Kind, cd.Overview = "tmdb", r.ID, kind, r.Overview
		if kind == "tv" {
			cd.Title, cd.OriginalTitle, cd.Year = r.Name, r.OriginalName, yearOf(r.FirstAirDate)
		} else {
			cd.Title, cd.OriginalTitle, cd.Year = r.Title, r.OriginalTitle, yearOf(r.ReleaseDate)
		}
		if r.PosterPath != "" {
			cd.PosterURL = c.imageURL("w185", r.PosterPath)
		}
		out = append(out, cd)
	}
	// A Latin query ("Adachi to Shimamura") finds a show TMDB lists under
	// its Chinese and Japanese names only: nothing to compare the query
	// with. Its alternative titles hold the romaji and English names.
	if !hasCJK(query) {
		for _, cd := range out[:min(len(out), tmdbAliasLookups)] {
			if hasCJK(cd.Title) && hasCJK(cd.OriginalTitle) {
				cd.aliases = c.altTitles(ctx, kind, cd.ID)
			}
		}
	}
	return out, nil
}

// tmdbAliasLookups is how many of a search's first results may have their
// alternative titles looked up.
const tmdbAliasLookups = 2

// altTitles returns an entry's alternative titles (none on an error: they
// only help a match along).
func (c *tmdb) altTitles(ctx context.Context, kind string, id int) []string {
	var body struct {
		Results []struct {
			Title string `json:"title"`
		} `json:"results"` // tv
		Titles []struct {
			Title string `json:"title"`
		} `json:"titles"` // movie
	}
	if err := c.get(ctx, "/"+kind+"/"+strconv.Itoa(id)+"/alternative_titles", url.Values{}, &body); err != nil {
		return nil
	}
	var out []string
	for _, t := range append(body.Results, body.Titles...) {
		if t.Title != "" {
			out = append(out, t.Title)
		}
	}
	return out
}

type tmdbImage struct {
	FilePath string  `json:"file_path"`
	Lang     string  `json:"iso_639_1"` // null (no text) decodes as ""
	Vote     float64 `json:"vote_average"`
	Width    int     `json:"width"`
}

type tmdbDetail struct {
	ID             int     `json:"id"`
	Title          string  `json:"title"`
	OriginalTitle  string  `json:"original_title"`
	Name           string  `json:"name"`
	OriginalName   string  `json:"original_name"`
	ReleaseDate    string  `json:"release_date"`
	FirstAirDate   string  `json:"first_air_date"`
	Overview       string  `json:"overview"`
	Tagline        string  `json:"tagline"`
	VoteAverage    float64 `json:"vote_average"`
	Runtime        int     `json:"runtime"`
	EpisodeRunTime []int   `json:"episode_run_time"`
	PosterPath     string  `json:"poster_path"`
	BackdropPath   string  `json:"backdrop_path"`
	Genres         []struct {
		Name string `json:"name"`
	} `json:"genres"`
	Credits struct {
		Cast []struct {
			Name        string `json:"name"`
			Character   string `json:"character"`
			ProfilePath string `json:"profile_path"`
		} `json:"cast"`
	} `json:"credits"`
	Images struct {
		Posters   []tmdbImage `json:"posters"`
		Backdrops []tmdbImage `json:"backdrops"`
		Logos     []tmdbImage `json:"logos"`
	} `json:"images"`
}

type tmdbEpisode struct {
	Name      string `json:"name"`
	Overview  string `json:"overview"`
	StillPath string `json:"still_path"`
	Runtime   int    `json:"runtime"`
}

func (c *tmdb) lang() string {
	l, _, _ := strings.Cut(c.cfg.Language, "-")
	return strings.ToLower(l)
}

func (c *tmdb) detail(ctx context.Context, kind string, id int) (*tmdbDetail, error) {
	q := url.Values{}
	q.Set("language", c.cfg.Language)
	q.Set("append_to_response", "credits,images")
	langs := c.lang() + ",en,null"
	if c.lang() == "en" || c.lang() == "" {
		langs = "en,null"
	}
	q.Set("include_image_language", langs)
	var d tmdbDetail
	if err := c.get(ctx, "/"+kind+"/"+strconv.Itoa(id), q, &d); err != nil {
		return nil, err
	}
	if d.Overview == "" && c.lang() != "en" {
		// Untranslated overview: fall back to English.
		var en struct {
			Overview string `json:"overview"`
		}
		q := url.Values{}
		q.Set("language", "en-US")
		if c.get(ctx, "/"+kind+"/"+strconv.Itoa(id), q, &en) == nil {
			d.Overview = en.Overview
		}
	}
	return &d, nil
}

func (c *tmdb) getEpisode(ctx context.Context, id, season, episode int) (*tmdbEpisode, error) {
	q := url.Values{}
	q.Set("language", c.cfg.Language)
	var e tmdbEpisode
	p := fmt.Sprintf("/tv/%d/season/%d/episode/%d", id, season, episode)
	if err := c.get(ctx, p, q, &e); err != nil {
		return nil, err
	}
	return &e, nil
}

func (c *tmdb) imageURL(size, filePath string) string {
	return strings.TrimRight(c.cfg.ImageBase, "/") + "/" + size + filePath
}

// imageName is a content-stable cache name: sha1(file_path) + size + extension.
func imageName(filePath, size string) string {
	ext := strings.ToLower(path.Ext(filePath))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".svg", ".webp":
	default:
		ext = ".jpg"
	}
	h := sha1.Sum([]byte(filePath))
	return hex.EncodeToString(h[:10]) + "_" + size + ext
}

// download caches a TMDB image into st and returns its name, "" on failure.
func (c *tmdb) download(ctx context.Context, st *Store, filePath, size string) string {
	if filePath == "" || !strings.HasPrefix(filePath, "/") || strings.Contains(filePath, "..") {
		return ""
	}
	return fetchImage(ctx, c.hc, st, c.imageURL(size, filePath), imageName(filePath, size))
}

// task caches a TMDB image like download, as part of a fetchImages batch.
func (c *tmdb) task(filePath, size string, set func(string)) imgTask {
	if filePath == "" || !strings.HasPrefix(filePath, "/") || strings.Contains(filePath, "..") {
		return imgTask{}
	}
	return imgTask{url: c.imageURL(size, filePath), name: imageName(filePath, size), set: set}
}

// details loads a film or show with credits and images and caches its artwork.
func (c *tmdb) details(ctx context.Context, kind string, id int) (Meta, error) {
	d, err := c.detail(ctx, kind, id)
	if err != nil {
		return Meta{}, err
	}
	m := Meta{Source: "tmdb", ID: id, Kind: kind, Overview: d.Overview, Tagline: d.Tagline,
		Rating: d.VoteAverage, RuntimeMin: d.Runtime}
	if kind == "tv" {
		m.Title, m.OriginalTitle, m.Year = d.Name, d.OriginalName, yearOf(d.FirstAirDate)
		if len(d.EpisodeRunTime) > 0 {
			m.RuntimeMin = d.EpisodeRunTime[0]
		}
	} else {
		m.Title, m.OriginalTitle, m.Year = d.Title, d.OriginalTitle, yearOf(d.ReleaseDate)
	}
	for _, g := range d.Genres {
		m.Genres = append(m.Genres, g.Name)
	}

	lang := c.lang()
	poster := firstNonEmpty(pickImage(d.Images.Posters, false, []string{lang}, []string{"en", ""}, []string{"*"}), d.PosterPath)
	backdrop := firstNonEmpty(pickImage(d.Images.Backdrops, false, []string{""}, []string{lang}, []string{"en"}, []string{"*"}), d.BackdropPath)
	logo := pickImage(d.Images.Logos, true, []string{lang}, []string{"en"}, []string{""})

	tasks := []imgTask{
		c.task(poster, "w500", func(n string) { m.Poster = n }),
		c.task(backdrop, "w1280", func(n string) { m.Backdrop = n }),
	}
	if logo != "" {
		size := "w500"
		if strings.HasSuffix(strings.ToLower(logo), ".svg") {
			size = "original"
		}
		tasks = append(tasks, c.task(logo, size, func(n string) { m.Logo = n }))
	}
	for i, p := range d.Credits.Cast {
		if i >= maxCast {
			break
		}
		m.Cast = append(m.Cast, Person{Name: p.Name, Role: p.Character})
		if i < castPhotos {
			tasks = append(tasks, c.task(p.ProfilePath, "w300", func(n string) { m.Cast[i].Profile = n }))
		}
	}
	fetchImages(ctx, c.hc, c.st, tasks)
	if err := ctx.Err(); err != nil {
		return Meta{}, err
	}
	return m, nil
}

// episode loads one episode and caches its still.
func (c *tmdb) episode(ctx context.Context, id, season, episode int) (epInfo, error) {
	ep, err := c.getEpisode(ctx, id, season, episode)
	if err != nil {
		return epInfo{}, err
	}
	return epInfo{Title: ep.Name, Overview: ep.Overview, RuntimeMin: ep.Runtime,
		Still: c.download(ctx, c.st, ep.StillPath, "w780")}, nil
}

// pickImage chooses by language preference groups ("*" = any language),
// then by votes and width. preferPNG skips SVGs when a raster exists.
func pickImage(list []tmdbImage, preferPNG bool, groups ...[]string) string {
	if preferPNG {
		var raster []tmdbImage
		for _, im := range list {
			if !strings.EqualFold(path.Ext(im.FilePath), ".svg") {
				raster = append(raster, im)
			}
		}
		if len(raster) > 0 {
			list = raster
		}
	}
	for _, g := range groups {
		var best *tmdbImage
		for i := range list {
			im := &list[i]
			if im.FilePath == "" || !langIn(im.Lang, g) {
				continue
			}
			if best == nil || im.Vote > best.Vote || im.Vote == best.Vote && im.Width > best.Width {
				best = im
			}
		}
		if best != nil {
			return best.FilePath
		}
	}
	return ""
}

func langIn(l string, group []string) bool {
	for _, g := range group {
		if g == "*" || strings.EqualFold(g, l) {
			return true
		}
	}
	return false
}

func yearOf(date string) int {
	if len(date) >= 4 {
		return atoi(date[:4])
	}
	return 0
}
