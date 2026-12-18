package scrape

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// itunes reads the iTunes Search API (itunes.apple.com): films and TV
// seasons with large artwork. No key; about 20 requests a minute, so it is
// paced hard. A film's id is its trackId, a show's its artistId.
type itunes struct {
	base string
	hc   *http.Client
	st   *Store
	lim  *limiter
	memo *sync.Map // "itunes-cc-<kind>-<id>" -> store country; "itunes-seasons-<id>" -> map[int]int
}

func (it *itunes) id() string       { return "itunes" }
func (it *itunes) honorsYear() bool { return false }

type itResult struct {
	WrapperType      string `json:"wrapperType"`
	Kind             string `json:"kind"`
	CollectionType   string `json:"collectionType"`
	TrackID          int    `json:"trackId"`
	CollectionID     int    `json:"collectionId"`
	ArtistID         int    `json:"artistId"`
	TrackName        string `json:"trackName"`
	CollectionName   string `json:"collectionName"`
	ArtistName       string `json:"artistName"`
	ReleaseDate      string `json:"releaseDate"`
	PrimaryGenreName string `json:"primaryGenreName"`
	LongDescription  string `json:"longDescription"`
	ShortDescription string `json:"shortDescription"`
	Description      string `json:"description"`
	ArtworkURL100    string `json:"artworkUrl100"`
	TrackTimeMillis  int    `json:"trackTimeMillis"`
	TrackNumber      int    `json:"trackNumber"`
}

func (r *itResult) text() string {
	return plainText(firstNonEmpty(r.LongDescription, r.Description, r.ShortDescription))
}

// artwork resizes an artworkUrl100 ("…/100x100bb.jpg"); box is e.g. "600x600bb".
func artwork(u, box string) string {
	if u == "" {
		return ""
	}
	return strings.Replace(u, "100x100bb", box, 1)
}

// countries to search: Chinese stores for CJK titles, else the US store.
func itCountries(query string) []string {
	if hasCJK(query) {
		return []string{"cn", "tw"}
	}
	return []string{"us"}
}

var reITSeason = regexp.MustCompile(`(?i)(?:,\s*season\s*(\d+)|第\s*(\d+)\s*季)\s*$`)

// seasonOf reads the season number from "Show, Season 2" ("" Deluxe and
// complete-series bundles give 0).
func seasonOf(collectionName string) int {
	m := reITSeason.FindStringSubmatch(collectionName)
	if m == nil {
		return 0
	}
	return atoi(firstNonEmpty(m[1], m[2]))
}

func (it *itunes) get(ctx context.Context, p string, q url.Values) ([]itResult, error) {
	var res struct {
		Results []itResult `json:"results"`
	}
	u := strings.TrimRight(it.base, "/") + p + "?" + q.Encode()
	if err := getJSON(ctx, it.hc, it.lim, "iTunes", u, nil, &res); err != nil {
		return nil, err
	}
	return res.Results, nil
}

func (it *itunes) search(ctx context.Context, kind, query string, year int) ([]*cand, error) {
	var kinds []string
	switch kind {
	case "":
		kinds = []string{"movie", "tv"}
	default:
		kinds = []string{kind}
	}
	var all []*cand
	for _, k := range kinds {
		for _, cc := range itCountries(query) {
			res, err := it.searchKind(ctx, k, query, cc)
			if err != nil {
				return nil, err
			}
			if len(res) > 0 {
				all = append(all, res...)
				break
			}
		}
	}
	return all, nil
}

func (it *itunes) searchKind(ctx context.Context, kind, query, cc string) ([]*cand, error) {
	q := url.Values{"term": {query}, "country": {cc}, "limit": {"25"}}
	if kind == "movie" {
		q.Set("media", "movie")
		q.Set("entity", "movie")
	} else {
		q.Set("media", "tvShow")
		q.Set("entity", "tvSeason")
	}
	res, err := it.get(ctx, "/search", q)
	if err != nil {
		return nil, err
	}
	var out []*cand
	if kind == "movie" {
		for _, r := range res {
			if r.TrackID == 0 || r.Kind != "" && r.Kind != "feature-movie" {
				continue
			}
			cd := &cand{firstFor: map[string]bool{}}
			cd.Source, cd.ID, cd.Kind = "itunes", r.TrackID, "movie"
			cd.Title, cd.Year, cd.Overview = r.TrackName, yearOf(r.ReleaseDate), r.text()
			cd.PosterURL = artwork(r.ArtworkURL100, "300x300bb")
			it.memo.Store("itunes-cc-movie-"+strconv.Itoa(r.TrackID), cc)
			out = append(out, cd)
		}
		return out, nil
	}
	// Seasons: one candidate per show, described by its first season.
	type show struct {
		cd     *cand
		season int
	}
	byShow := map[int]*show{}
	for _, r := range res {
		if r.ArtistID == 0 {
			continue
		}
		n := seasonOf(r.CollectionName)
		s, ok := byShow[r.ArtistID]
		if !ok {
			cd := &cand{firstFor: map[string]bool{}}
			cd.Source, cd.ID, cd.Kind, cd.Title = "itunes", r.ArtistID, "tv", r.ArtistName
			s = &show{cd: cd, season: -1}
			byShow[r.ArtistID] = s
			out = append(out, cd)
			it.memo.Store("itunes-cc-tv-"+strconv.Itoa(r.ArtistID), cc)
		}
		if y := yearOf(r.ReleaseDate); y > 0 && (s.cd.Year == 0 || y < s.cd.Year) {
			s.cd.Year = y
		}
		if n > 0 && (s.season < 0 || n < s.season) {
			s.season = n
			s.cd.Overview, s.cd.PosterURL = r.text(), artwork(r.ArtworkURL100, "300x300bb")
		} else if s.cd.PosterURL == "" {
			s.cd.Overview, s.cd.PosterURL = r.text(), artwork(r.ArtworkURL100, "300x300bb")
		}
	}
	return out, nil
}

// lookup asks the store the item was found in first, then the others.
func (it *itunes) lookup(ctx context.Context, kind string, id int, entity string) ([]itResult, error) {
	ccs := []string{"us", "cn", "tw"}
	if v, ok := it.memo.Load("itunes-cc-" + kind + "-" + strconv.Itoa(id)); ok {
		ccs = append([]string{v.(string)}, ccs...)
	}
	seen := map[string]bool{}
	for _, cc := range ccs {
		if seen[cc] {
			continue
		}
		seen[cc] = true
		q := url.Values{"id": {strconv.Itoa(id)}, "country": {cc}}
		if entity != "" {
			q.Set("entity", entity)
			q.Set("limit", "200")
		}
		res, err := it.get(ctx, "/lookup", q)
		if err != nil {
			return nil, err
		}
		if len(res) > 0 {
			it.memo.Store("itunes-cc-"+kind+"-"+strconv.Itoa(id), cc)
			return res, nil
		}
	}
	return nil, errNotFound
}

func (it *itunes) details(ctx context.Context, kind string, id int) (Meta, error) {
	m := Meta{Source: "itunes", ID: id, Kind: kind}
	var poster string
	if kind == "movie" {
		res, err := it.lookup(ctx, "movie", id, "")
		if err != nil {
			return Meta{}, err
		}
		r := res[0]
		m.Title, m.Year, m.Overview = r.TrackName, yearOf(r.ReleaseDate), r.text()
		m.RuntimeMin = (r.TrackTimeMillis + 30000) / 60000
		if r.PrimaryGenreName != "" {
			m.Genres = []string{zhGenre(r.PrimaryGenreName)}
		}
		if r.ArtistName != "" {
			m.Cast = []Person{{Name: r.ArtistName, Role: "导演"}}
		}
		poster = r.ArtworkURL100
	} else {
		res, err := it.lookup(ctx, "tv", id, "tvSeason")
		if err != nil {
			return Meta{}, err
		}
		seasons := map[int]int{}
		first := -1
		for _, r := range res {
			if r.WrapperType == "artist" {
				m.Title = firstNonEmpty(m.Title, r.ArtistName)
				if r.PrimaryGenreName != "" && m.Genres == nil {
					m.Genres = []string{zhGenre(r.PrimaryGenreName)}
				}
				continue
			}
			if r.CollectionID == 0 {
				continue
			}
			m.Title = firstNonEmpty(m.Title, r.ArtistName)
			n := seasonOf(r.CollectionName)
			if n > 0 {
				seasons[n] = r.CollectionID
			}
			if y := yearOf(r.ReleaseDate); y > 0 && (m.Year == 0 || y < m.Year) {
				m.Year = y
			}
			if n > 0 && (first < 0 || n < first) || poster == "" {
				if n > 0 {
					first = n
				}
				m.Overview, poster = r.text(), r.ArtworkURL100
				if r.PrimaryGenreName != "" && m.Genres == nil {
					m.Genres = []string{zhGenre(r.PrimaryGenreName)}
				}
			}
		}
		if m.Title == "" {
			return Meta{}, errNotFound
		}
		it.memo.Store("itunes-seasons-"+strconv.Itoa(id), seasons)
	}
	fetchImages(ctx, it.hc, it.st, []imgTask{urlTask(artwork(poster, "1000x1000bb"), "itp", func(n string) { m.Poster = n })})
	if err := ctx.Err(); err != nil {
		return Meta{}, err
	}
	return m, nil
}

// episode finds the season's collection, then the episode by track number.
func (it *itunes) episode(ctx context.Context, id, season, episode int) (epInfo, error) {
	if season <= 0 {
		season = 1
	}
	key := "itunes-seasons-" + strconv.Itoa(id)
	v, ok := it.memo.Load(key)
	if !ok {
		if _, err := it.details(ctx, "tv", id); err != nil {
			return epInfo{}, err
		}
		v, _ = it.memo.Load(key)
	}
	seasons, _ := v.(map[int]int)
	coll := seasons[season]
	if coll == 0 {
		return epInfo{}, errNotFound
	}
	if cc, ok := it.memo.Load("itunes-cc-tv-" + strconv.Itoa(id)); ok {
		it.memo.Store("itunes-cc-tv-"+strconv.Itoa(coll), cc) // the season is in the show's store
	}
	res, err := it.lookup(ctx, "tv", coll, "tvEpisode")
	if err != nil {
		return epInfo{}, err
	}
	for _, r := range res {
		if r.Kind == "tv-episode" && r.TrackNumber == episode {
			return epInfo{Title: r.TrackName, Overview: r.text(), RuntimeMin: (r.TrackTimeMillis + 30000) / 60000}, nil
		}
	}
	return epInfo{}, errNotFound
}
