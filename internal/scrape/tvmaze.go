package scrape

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// tvmaze reads TVmaze (api.tvmaze.com): series only, strongest on English
// language shows. No key; about 20 requests per 10 seconds.
type tvmaze struct {
	base string
	hc   *http.Client
	st   *Store
	lim  *limiter
}

func (t *tvmaze) id() string       { return "tvmaze" }
func (t *tvmaze) honorsYear() bool { return false }

type tvmImage struct {
	Medium   string `json:"medium"`
	Original string `json:"original"`
}

type tvmShow struct {
	ID             int       `json:"id"`
	Name           string    `json:"name"`
	Premiered      string    `json:"premiered"`
	Summary        string    `json:"summary"`
	Genres         []string  `json:"genres"`
	Runtime        int       `json:"runtime"`
	AverageRuntime int       `json:"averageRuntime"`
	Weight         float64   `json:"weight"`
	Image          *tvmImage `json:"image"`
	Rating         struct {
		Average float64 `json:"average"`
	} `json:"rating"`
	Embedded struct {
		Cast []struct {
			Person struct {
				Name  string    `json:"name"`
				Image *tvmImage `json:"image"`
			} `json:"person"`
			Character struct {
				Name string `json:"name"`
			} `json:"character"`
		} `json:"cast"`
		Images []struct {
			Type        string `json:"type"`
			Main        bool   `json:"main"`
			Resolutions map[string]struct {
				URL   string `json:"url"`
				Width int    `json:"width"`
			} `json:"resolutions"`
		} `json:"images"`
	} `json:"_embedded"`
}

func (img *tvmImage) get(original bool) string {
	if img == nil {
		return ""
	}
	if original {
		return firstNonEmpty(img.Original, img.Medium)
	}
	return firstNonEmpty(img.Medium, img.Original)
}

func (t *tvmaze) url(p string, q url.Values) string {
	u := strings.TrimRight(t.base, "/") + p
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	return u
}

func (t *tvmaze) search(ctx context.Context, kind, query string, year int) ([]*cand, error) {
	if kind == "movie" {
		return nil, nil
	}
	var res []struct {
		Show tvmShow `json:"show"`
	}
	if err := getJSON(ctx, t.hc, t.lim, "TVmaze", t.url("/search/shows", url.Values{"q": {query}}), nil, &res); err != nil {
		return nil, err
	}
	out := make([]*cand, 0, len(res))
	for _, r := range res {
		s := r.Show
		cd := &cand{popularity: s.Weight, firstFor: map[string]bool{}}
		cd.Source, cd.ID, cd.Kind = "tvmaze", s.ID, "tv"
		cd.Title, cd.Year, cd.Overview = s.Name, yearOf(s.Premiered), plainText(s.Summary)
		cd.PosterURL = s.Image.get(false)
		out = append(out, cd)
	}
	return out, nil
}

func (t *tvmaze) details(ctx context.Context, kind string, id int) (Meta, error) {
	if kind != "tv" {
		return Meta{}, errNotFound
	}
	q := url.Values{"embed[]": {"cast", "images"}}
	var s tvmShow
	if err := getJSON(ctx, t.hc, t.lim, "TVmaze", t.url("/shows/"+strconv.Itoa(id), q), nil, &s); err != nil {
		return Meta{}, err
	}
	m := Meta{Source: "tvmaze", ID: id, Kind: "tv", Title: s.Name, Year: yearOf(s.Premiered),
		Overview: plainText(s.Summary), Rating: s.Rating.Average, RuntimeMin: firstPositive(s.AverageRuntime, s.Runtime)}
	for _, g := range s.Genres {
		m.Genres = append(m.Genres, zhGenre(g))
	}
	tasks := []imgTask{urlTask(s.Image.get(true), "tvm", func(n string) { m.Poster = n })}
	backdrop, bestMain, bestW := "", false, 0
	for _, im := range s.Embedded.Images {
		if im.Type != "background" {
			continue
		}
		r, ok := im.Resolutions["original"]
		if !ok || r.URL == "" {
			continue
		}
		if backdrop == "" || im.Main && !bestMain || im.Main == bestMain && r.Width > bestW {
			backdrop, bestMain, bestW = r.URL, im.Main, r.Width
		}
	}
	tasks = append(tasks, urlTask(backdrop, "tvmb", func(n string) { m.Backdrop = n }))
	for i, c := range s.Embedded.Cast {
		if i >= maxCast {
			break
		}
		m.Cast = append(m.Cast, Person{Name: c.Person.Name, Role: c.Character.Name})
		if i < castPhotos {
			tasks = append(tasks, urlTask(c.Person.Image.get(false), "tvmp", func(n string) { m.Cast[i].Profile = n }))
		}
	}
	fetchImages(ctx, t.hc, t.st, tasks)
	if err := ctx.Err(); err != nil {
		return Meta{}, err
	}
	return m, nil
}

func (t *tvmaze) episode(ctx context.Context, id, season, episode int) (epInfo, error) {
	if season <= 0 {
		season = 1
	}
	q := url.Values{"season": {strconv.Itoa(season)}, "number": {strconv.Itoa(episode)}}
	var e struct {
		Name    string    `json:"name"`
		Summary string    `json:"summary"`
		Runtime int       `json:"runtime"`
		Image   *tvmImage `json:"image"`
	}
	if err := getJSON(ctx, t.hc, t.lim, "TVmaze", t.url("/shows/"+strconv.Itoa(id)+"/episodebynumber", q), nil, &e); err != nil {
		return epInfo{}, err
	}
	ep := epInfo{Title: e.Name, Overview: plainText(e.Summary), RuntimeMin: e.Runtime}
	if u := e.Image.get(true); u != "" {
		ep.Still = fetchImage(ctx, t.hc, t.st, u, urlImageName(u, "tvms"))
	}
	return ep, nil
}

func firstPositive(v ...int) int {
	for _, n := range v {
		if n > 0 {
			return n
		}
	}
	return 0
}
