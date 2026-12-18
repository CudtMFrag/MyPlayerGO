package scrape

import (
	"context"
	"strconv"
	"strings"
	"sync"
)

// Suggest lists candidates for a file the way automatic matching sees it:
// both of its titles, its year and kind, every enabled source; best
// first. It is the match picker's first search.
func (sc *Scraper) Suggest(ctx context.Context, key, fileName string) (Guess, []Candidate, error) {
	g := guessFor(key, fileName)
	if g.Title == "" && g.AltTitle == "" {
		return g, nil, nil
	}
	ps, err := sc.sources(sc.config())
	if err != nil {
		return g, nil, err
	}
	ps = sortSources(ps, g, fileName)
	var queries []string
	for _, t := range []string{g.Title, g.AltTitle} {
		if t = strings.TrimSpace(t); t != "" && !containsFold(queries, t) {
			queries = append(queries, t)
		}
	}
	res := make([][]*cand, len(ps))
	errs := make([]error, len(ps))
	var wg sync.WaitGroup
	for i, p := range ps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			kind := ""
			if g.KindSure || p.id() == "itunes" { // iTunes is slow: one kind
				kind = g.Kind
			}
			year := g.Year
			if !p.honorsYear() {
				year = 0
			}
			byID := map[string]*cand{}
			for qi, q := range queries {
				if qi > 0 && p.id() == "itunes" {
					break
				}
				cs, err := p.search(ctx, kind, q, year)
				if err != nil {
					if len(byID) == 0 {
						errs[i] = err
					}
					return
				}
				if len(cs) == 0 && year > 0 {
					cs, _ = p.search(ctx, kind, q, 0)
				}
				nq := string(normTitle(q))
				for j, c := range cs {
					k := c.Kind + "/" + strconv.Itoa(c.ID)
					cd, ok := byID[k]
					if !ok {
						cd = c
						byID[k] = cd
						res[i] = append(res[i], cd)
					}
					if j == 0 {
						cd.firstFor[nq] = true
					}
				}
			}
		}()
	}
	wg.Wait()
	var all []*cand
	var firstErr error
	for i := range ps {
		if errs[i] != nil && firstErr == nil {
			firstErr = errs[i]
		}
		all = append(all, res[i]...)
	}
	if len(all) == 0 {
		return g, nil, firstErr
	}
	scoreAll(g, all)
	out := make([]Candidate, len(all))
	for i, c := range all {
		out[i] = c.Candidate
	}
	return g, out, nil
}
