package vfs

import (
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// The Plex side of the media-server pages: the same answers as Jellyfin's
// and Emby's (MSHome, MSItem, ItemDetail…), from Plex's library API.

// PlexFavorites lists the items marked favourite on a Plex server (Plex has
// no favourites of its own: MyPlayerGO keeps them; package service sets it).
var PlexFavorites func(serverID string) []string

func plexFavSet(srv store.MountServer) map[string]bool {
	out := map[string]bool{}
	if PlexFavorites != nil {
		for _, id := range PlexFavorites(srv.ID) {
			out[id] = true
		}
	}
	return out
}

func isPlexSection(id string) bool {
	if !strings.HasPrefix(id, "s") || len(id) < 2 {
		return false
	}
	_, err := strconv.Atoi(id[1:])
	return err == nil
}

/* ---------- Libraries ---------- */

var plexSectionCache = struct {
	sync.Mutex
	m map[string]plexSections
}{m: map[string]plexSections{}}

type plexSections struct {
	list []pxMeta
	at   time.Time
}

// plexSectionList is the server's libraries (cached for a minute).
func plexSectionList(srv store.MountServer) ([]pxMeta, error) {
	key := srv.ID + "\x00" + plexBase(srv) + "\x00" + srv.Password
	plexSectionCache.Lock()
	c, ok := plexSectionCache.m[key]
	plexSectionCache.Unlock()
	if ok && time.Since(c.at) < time.Minute {
		return c.list, nil
	}
	mc, err := plexGet(srv, "/library/sections")
	if err != nil {
		return nil, err
	}
	plexSectionCache.Lock()
	plexSectionCache.m[key] = plexSections{list: mc.Directory, at: time.Now()}
	plexSectionCache.Unlock()
	return mc.Directory, nil
}

func sectionKey(d pxMeta) string { return strings.TrimPrefix(d.Key, "/library/sections/") }

// plexTypeNum is the Plex type number of one of our item types.
func plexTypeNum(t string) int {
	switch t {
	case "Movie", "Video":
		return 1
	case "Series":
		return 2
	case "Season":
		return 3
	case "Episode":
		return 4
	case "BoxSet":
		return 18
	}
	return 0
}

// sectionHolds says whether a library of this kind holds items of type n.
func sectionHolds(sectionType string, n int) bool {
	switch sectionType {
	case "movie":
		return n == 1 || n == 18
	case "show":
		return n == 2 || n == 3 || n == 4 || n == 18
	}
	return false
}

func plexCount(srv store.MountServer, section string, typeNum int) int {
	mc, err := plexGet(srv, fmt.Sprintf("/library/sections/%s/all?type=%d&X-Plex-Container-Start=0&X-Plex-Container-Size=0", url.PathEscape(section), typeNum))
	if err != nil {
		return 0
	}
	return int(mc.TotalSize)
}

func plexItems(srv store.MountServer, gw string, metas []pxMeta, favs map[string]bool) []MSItem {
	out := make([]MSItem, 0, len(metas))
	for _, m := range metas {
		if m.RatingKey == "" {
			continue // "All episodes" and other pseudo entries
		}
		out = append(out, plexToMS(srv, gw, m, favs))
	}
	return out
}

/* ---------- Home ---------- */

func plexOnDeck(srv store.MountServer) []pxMeta {
	for _, p := range []string{"/library/onDeck?X-Plex-Container-Start=0&X-Plex-Container-Size=40", "/hubs/home/continueWatching?count=40"} {
		mc, err := plexGet(srv, p)
		if err != nil {
			continue
		}
		if len(mc.Metadata) > 0 {
			return mc.Metadata
		}
		for _, h := range mc.Hub {
			if len(h.Metadata) > 0 {
				return h.Metadata
			}
		}
		return nil
	}
	return nil
}

func plexHome(srv store.MountServer, gw string) (MSHome, error) {
	home := MSHome{ServerID: srv.ID, ServerName: srv.Name, Product: "Plex"}
	secs, err := plexSectionList(srv)
	if err != nil {
		return home, err
	}
	favs := plexFavSet(srv)
	for _, d := range secs {
		home.Views = append(home.Views, plexSection(srv, gw, d))
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	run := func(fn func()) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn()
		}()
	}
	// The account's name and picture come from plex.tv, alongside the rows.
	run(func() {
		u := plexUser(srv)
		mu.Lock()
		home.User = u
		mu.Unlock()
	})
	run(func() {
		var resume, next []MSItem
		for _, m := range plexOnDeck(srv) {
			if m.RatingKey == "" {
				continue
			}
			it := plexToMS(srv, gw, m, favs)
			if m.ViewOffset > 0 {
				resume = append(resume, it)
			} else if m.Type == "episode" {
				next = append(next, it)
			}
		}
		mu.Lock()
		home.Resume, home.NextUp = resume, next
		mu.Unlock()
	})
	run(func() {
		var feat []MSItem
		for _, d := range secs {
			n := 0
			switch d.Type {
			case "movie":
				n = 1
			case "show":
				n = 2
			default:
				continue
			}
			mc, err := plexGet(srv, fmt.Sprintf("/library/sections/%s/all?type=%d&sort=random&X-Plex-Container-Start=0&X-Plex-Container-Size=8", url.PathEscape(sectionKey(d)), n))
			if err != nil {
				continue
			}
			for _, m := range mc.Metadata {
				if m.Art != "" {
					feat = append(feat, plexToMS(srv, gw, m, favs))
				}
			}
		}
		rand.Shuffle(len(feat), func(i, j int) { feat[i], feat[j] = feat[j], feat[i] })
		if len(feat) > 10 {
			feat = feat[:10]
		}
		mu.Lock()
		home.Featured = feat
		mu.Unlock()
	})
	run(func() {
		items, _ := plexFavorites(srv, gw, favs, nil, 24)
		mu.Lock()
		home.Favorites = items
		mu.Unlock()
	})
	shelves := make([]MSShelf, len(home.Views))
	for i, d := range secs {
		i, d := i, d
		switch d.Type {
		case "movie":
			run(func() {
				n := plexCount(srv, sectionKey(d), 1)
				mc, _ := plexGet(srv, fmt.Sprintf("/library/sections/%s/all?type=1&sort=addedAt:desc&X-Plex-Container-Start=0&X-Plex-Container-Size=20", url.PathEscape(sectionKey(d))))
				mu.Lock()
				home.Views[i].ItemCount = n
				shelves[i] = MSShelf{View: home.Views[i], Items: plexItems(srv, gw, mc.Metadata, favs)}
				mu.Unlock()
			})
		case "show":
			run(func() {
				n, e := plexCount(srv, sectionKey(d), 2), plexCount(srv, sectionKey(d), 4)
				// Shows by their newest episode, as Plex's own 最近添加.
				mc, err := plexGet(srv, fmt.Sprintf("/library/sections/%s/all?type=2&sort=episode.addedAt:desc&X-Plex-Container-Start=0&X-Plex-Container-Size=20", url.PathEscape(sectionKey(d))))
				if err != nil {
					mc, _ = plexGet(srv, fmt.Sprintf("/library/sections/%s/all?type=2&sort=addedAt:desc&X-Plex-Container-Start=0&X-Plex-Container-Size=20", url.PathEscape(sectionKey(d))))
				}
				mu.Lock()
				home.Views[i].ItemCount, home.Views[i].EpisodeCount = n, e
				shelves[i] = MSShelf{View: home.Views[i], Items: plexItems(srv, gw, mc.Metadata, favs)}
				mu.Unlock()
			})
		}
	}
	wg.Wait()
	for _, sh := range shelves {
		if len(sh.Items) > 0 {
			home.Latest = append(home.Latest, sh)
		}
	}
	home.Views = nonNil(home.Views)
	home.Resume = nonNil(home.Resume)
	home.NextUp = nonNil(home.NextUp)
	home.Featured = nonNil(home.Featured)
	home.Favorites = nonNil(home.Favorites)
	if home.Latest == nil {
		home.Latest = []MSShelf{}
	}
	return home, nil
}

var plexUsers sync.Map // token -> MSUser

// plexUser is the signed-in account (asked of plex.tv once per token).
func plexUser(srv store.MountServer) MSUser {
	if v, ok := plexUsers.Load(srv.Password); ok {
		return v.(MSUser)
	}
	u := MSUser{Name: srv.Username}
	var r struct {
		ID       pxStr  `json:"id"`
		Username string `json:"username"`
		Title    string `json:"title"`
		Thumb    string `json:"thumb"`
	}
	if plexTVDo(http.MethodGet, plexTVBase+"/api/v2/user", srv.Password, &r) == nil {
		u.ID = string(r.ID)
		if r.Username != "" {
			u.Name = r.Username
		} else if r.Title != "" {
			u.Name = r.Title
		}
		if strings.HasPrefix(r.Thumb, "https://") {
			u.AvatarURL = r.Thumb
		}
	}
	if u.Name == "" {
		u.Name = "Plex"
	}
	// Kept either way: an unreachable plex.tv isn't asked on every visit.
	plexUsers.Store(srv.Password, u)
	return u
}

/* ---------- Queries ---------- */

var plexSortField = map[string]string{
	"name":     "titleSort",
	"added":    "addedAt",
	"premiere": "originallyAvailableAt",
	"rating":   "audienceRating",
	"runtime":  "duration",
	"played":   "lastViewedAt",
	"random":   "random",
}

var plexTagIDs = struct {
	sync.Mutex
	m map[string]map[string]string // server|section|kind -> name -> id
	t map[string]time.Time
}{m: map[string]map[string]string{}, t: map[string]time.Time{}}

// plexTagID is the id of a genre or label of a library, by its name.
func plexTagID(srv store.MountServer, section, kind, name string) (string, bool) {
	key := srv.ID + "|" + section + "|" + kind
	plexTagIDs.Lock()
	m, ok := plexTagIDs.m[key]
	fresh := ok && time.Since(plexTagIDs.t[key]) < 5*time.Minute
	plexTagIDs.Unlock()
	if !fresh {
		m = map[string]string{}
		if mc, err := plexGet(srv, fmt.Sprintf("/library/sections/%s/%s", url.PathEscape(section), kind)); err == nil {
			for _, d := range mc.Directory {
				m[strings.ToLower(d.Title)] = d.Key
			}
		}
		plexTagIDs.Lock()
		plexTagIDs.m[key], plexTagIDs.t[key] = m, time.Now()
		plexTagIDs.Unlock()
	}
	id, ok := m[strings.ToLower(name)]
	return id, ok
}

// plexSectionFilters turns a query's filters into a library's parameters;
// false when the library can't match it (a genre it doesn't have).
func plexSectionFilters(srv store.MountServer, section string, typeNum int, mq MSQuery) (url.Values, bool) {
	q := url.Values{}
	for _, f := range mq.Filters {
		switch f {
		case "unplayed":
			if typeNum == 2 {
				q.Set("unwatchedLeaves", "1")
			} else {
				q.Set("unwatched", "1")
			}
		case "played":
			if typeNum == 2 {
				q.Set("unwatchedLeaves", "0")
			} else {
				q.Set("viewCount>>", "0")
			}
		case "resumable":
			q.Set("inProgress", "1")
		}
	}
	tags := func(kind, param string, names []string) bool {
		var ids []string
		for _, n := range names {
			id, ok := plexTagID(srv, section, kind, n)
			if !ok {
				return false
			}
			ids = append(ids, id)
		}
		if len(ids) > 0 {
			q.Set(param, strings.Join(ids, ","))
		}
		return true
	}
	if !tags("genre", "genre", mq.Genres) || !tags("label", "label", mq.Tags) {
		return nil, false
	}
	if len(mq.StudioIDs) > 0 {
		q.Set("studio", strings.Join(mq.StudioIDs, ","))
	}
	if len(mq.Years) > 0 {
		ys := make([]string, 0, len(mq.Years))
		for _, y := range mq.Years {
			ys = append(ys, strconv.Itoa(y))
		}
		q.Set("year", strings.Join(ys, ","))
	}
	for _, p := range mq.PersonIDs {
		if len(p) < 2 {
			continue
		}
		switch p[0] {
		case 'd':
			q.Set("director", p[1:])
		case 'w':
			q.Set("writer", p[1:])
		default:
			q.Set("actor", p[1:])
		}
	}
	if mq.Search != "" {
		q.Set("title", mq.Search)
	}
	return q, true
}

func plexSortParam(mq MSQuery) string {
	f := plexSortField[mq.SortBy]
	if f == "" {
		f = "titleSort"
	}
	if f == "random" {
		return f
	}
	if mq.SortOrder == "desc" {
		return f + ":desc"
	}
	return f
}

// plexSectionQuery runs one query against one library.
func plexSectionQuery(srv store.MountServer, section string, typeNum int, mq MSQuery, start, size int) ([]pxMeta, int, error) {
	q, ok := plexSectionFilters(srv, section, typeNum, mq)
	if !ok {
		return nil, 0, nil
	}
	q.Set("type", strconv.Itoa(typeNum))
	q.Set("sort", plexSortParam(mq))
	q.Set("X-Plex-Container-Start", strconv.Itoa(start))
	q.Set("X-Plex-Container-Size", strconv.Itoa(size))
	mc, err := plexGet(srv, fmt.Sprintf("/library/sections/%s/all?%s", url.PathEscape(section), q.Encode()))
	if err != nil {
		return nil, 0, err
	}
	total := int(mc.TotalSize)
	if total == 0 {
		total = len(mc.Metadata)
	}
	return mc.Metadata, total, nil
}

func plexWantTypes(mq MSQuery) []int {
	var out []int
	seen := map[int]bool{}
	for _, t := range mq.Types {
		if n := plexTypeNum(t); n > 0 && !seen[n] {
			seen[n] = true
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		out = []int{1, 2}
	}
	return out
}

// plexLess orders merged results as the server would have.
func plexLess(mq MSQuery) func(a, b pxMeta) bool {
	desc := mq.SortOrder == "desc"
	cmp := func(x, y float64) bool {
		if desc {
			return x > y
		}
		return x < y
	}
	switch mq.SortBy {
	case "added":
		return func(a, b pxMeta) bool { return cmp(float64(a.AddedAt), float64(b.AddedAt)) }
	case "premiere":
		return func(a, b pxMeta) bool {
			if desc {
				return a.OriginallyAvailableAt > b.OriginallyAvailableAt
			}
			return a.OriginallyAvailableAt < b.OriginallyAvailableAt
		}
	case "rating":
		return func(a, b pxMeta) bool { return cmp(float64(a.AudienceRating), float64(b.AudienceRating)) }
	case "runtime":
		return func(a, b pxMeta) bool { return cmp(float64(a.Duration), float64(b.Duration)) }
	case "played":
		return func(a, b pxMeta) bool { return cmp(float64(a.LastViewedAt), float64(b.LastViewedAt)) }
	}
	return func(a, b pxMeta) bool {
		if desc {
			return naturalLess(b.Title, a.Title)
		}
		return naturalLess(a.Title, b.Title)
	}
}

func plexMergedPage(all []pxMeta, mq MSQuery, start, limit int) []pxMeta {
	if mq.SortBy == "random" {
		rand.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
	} else {
		less := plexLess(mq)
		sort.SliceStable(all, func(i, j int) bool { return less(all[i], all[j]) })
	}
	if start >= len(all) {
		return nil
	}
	end := min(len(all), start+limit)
	return all[start:end]
}

func plexHasType(m pxMeta, want []int) bool {
	n := plexTypeNum(plexType(m.Type))
	for _, w := range want {
		if w == n {
			return true
		}
	}
	return false
}

// plexFavorites is the favourite items, filtered by type when given.
func plexFavorites(srv store.MountServer, gw string, favs map[string]bool, want []int, limit int) ([]MSItem, int) {
	if len(favs) == 0 {
		return []MSItem{}, 0
	}
	ids := make([]string, 0, len(favs))
	for id := range favs {
		if _, err := strconv.Atoi(id); err == nil {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	var metas []pxMeta
	for i := 0; i < len(ids); i += 50 {
		chunk := ids[i:min(len(ids), i+50)]
		mc, err := plexGet(srv, "/library/metadata/"+strings.Join(chunk, ","))
		if err != nil {
			continue
		}
		metas = append(metas, mc.Metadata...)
	}
	var keep []pxMeta
	for _, m := range metas {
		if want == nil || plexHasType(m, want) {
			keep = append(keep, m)
		}
	}
	sort.SliceStable(keep, func(i, j int) bool { return naturalLess(keep[i].Title, keep[j].Title) })
	total := len(keep)
	if limit > 0 && len(keep) > limit {
		keep = keep[:limit]
	}
	return plexItems(srv, gw, keep, favs), total
}

func plexQuery(srv store.MountServer, gw string, mq MSQuery) (MSPage, error) {
	favs := plexFavSet(srv)
	limit := mq.Limit
	if limit <= 0 || limit > 500 {
		limit = 120
	}
	start := max(0, mq.Start)
	want := plexWantTypes(mq)
	for _, f := range mq.Filters {
		if f == "favorite" {
			items, total := plexFavorites(srv, gw, favs, want, 0)
			if start >= len(items) {
				return MSPage{Items: []MSItem{}, Total: total}, nil
			}
			return MSPage{Items: items[start:min(len(items), start+limit)], Total: total}, nil
		}
	}
	// A folder-like parent (a series, a season, a collection): its children.
	if mq.ParentID != "" && !isPlexSection(mq.ParentID) {
		p := fmt.Sprintf("/library/metadata/%s/children?X-Plex-Container-Start=%d&X-Plex-Container-Size=%d", url.PathEscape(mq.ParentID), start, limit)
		mc, err := plexGet(srv, p)
		if err != nil || len(mc.Metadata) == 0 {
			if mc2, err2 := plexGet(srv, fmt.Sprintf("/library/collections/%s/children?X-Plex-Container-Start=%d&X-Plex-Container-Size=%d", url.PathEscape(mq.ParentID), start, limit)); err2 == nil {
				mc, err = mc2, nil
			}
		}
		if err != nil {
			return MSPage{Items: []MSItem{}}, err
		}
		total := int(mc.TotalSize)
		if total == 0 {
			total = start + len(mc.Metadata)
		}
		return MSPage{Items: plexItems(srv, gw, mc.Metadata, favs), Total: total}, nil
	}
	// A search of the whole server.
	if mq.Search != "" && mq.ParentID == "" {
		q := url.Values{}
		q.Set("query", mq.Search)
		q.Set("limit", strconv.Itoa(start+limit))
		mc, err := plexGet(srv, "/hubs/search?"+q.Encode())
		if err != nil {
			return MSPage{Items: []MSItem{}}, err
		}
		var all []pxMeta
		for _, h := range mc.Hub {
			for _, m := range h.Metadata {
				if plexHasType(m, want) {
					all = append(all, m)
				}
			}
		}
		total := len(all)
		if start >= len(all) {
			return MSPage{Items: []MSItem{}, Total: total}, nil
		}
		return MSPage{Items: plexItems(srv, gw, all[start:min(len(all), start+limit)], favs), Total: total}, nil
	}
	secs, err := plexSectionList(srv)
	if err != nil {
		return MSPage{Items: []MSItem{}}, err
	}
	type job struct {
		section string
		typeNum int
	}
	var jobs []job
	for _, d := range secs {
		k := sectionKey(d)
		if mq.ParentID != "" && "s"+k != mq.ParentID {
			continue
		}
		for _, n := range want {
			if sectionHolds(d.Type, n) {
				jobs = append(jobs, job{k, n})
			}
		}
	}
	if len(jobs) == 1 {
		metas, total, err := plexSectionQuery(srv, jobs[0].section, jobs[0].typeNum, mq, start, limit)
		if err != nil {
			return MSPage{Items: []MSItem{}}, err
		}
		return MSPage{Items: plexItems(srv, gw, metas, favs), Total: total}, nil
	}
	// Several libraries or types: each one's first start+limit, merged.
	var mu sync.Mutex
	var wg sync.WaitGroup
	var all []pxMeta
	total := 0
	var firstErr error
	for _, j := range jobs {
		j := j
		wg.Add(1)
		go func() {
			defer wg.Done()
			metas, n, err := plexSectionQuery(srv, j.section, j.typeNum, mq, 0, start+limit)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				return
			}
			all = append(all, metas...)
			total += n
		}()
	}
	wg.Wait()
	if all == nil && firstErr != nil {
		return MSPage{Items: []MSItem{}}, firstErr
	}
	return MSPage{Items: plexItems(srv, gw, plexMergedPage(all, mq, start, limit), favs), Total: total}, nil
}

/* ---------- One item ---------- */

func plexMeta(srv store.MountServer, id string, extra string) (pxMeta, error) {
	mc, err := plexGet(srv, fmt.Sprintf("/library/metadata/%s%s", url.PathEscape(id), extra))
	if err != nil {
		return pxMeta{}, err
	}
	if len(mc.Metadata) == 0 {
		return pxMeta{}, &UserError{Message: i18n.T("vfs.err.pathNotFound"), Detail: id}
	}
	return mc.Metadata[0], nil
}

var plexMetaCache = struct {
	sync.Mutex
	m map[string]plexCachedMeta
}{m: map[string]plexCachedMeta{}}

type plexCachedMeta struct {
	m  pxMeta
	at time.Time
}

// plexMetaCached is an item's metadata for its pictures (kept ten minutes).
func plexMetaCached(srv store.MountServer, id string) (pxMeta, error) {
	key := srv.ID + "|" + id
	plexMetaCache.Lock()
	c, ok := plexMetaCache.m[key]
	plexMetaCache.Unlock()
	if ok && time.Since(c.at) < 10*time.Minute {
		return c.m, nil
	}
	m, err := plexMeta(srv, id, "")
	if err != nil {
		return m, err
	}
	plexMetaCache.Lock()
	if len(plexMetaCache.m) > 2000 {
		plexMetaCache.m = map[string]plexCachedMeta{}
	}
	plexMetaCache.m[key] = plexCachedMeta{m: m, at: time.Now()}
	plexMetaCache.Unlock()
	return m, nil
}

func plexItem(srv store.MountServer, gw, id string) (MSItem, error) {
	if isPlexSection(id) {
		secs, err := plexSectionList(srv)
		if err != nil {
			return MSItem{}, err
		}
		for _, d := range secs {
			if "s"+sectionKey(d) == id {
				return plexSection(srv, gw, d), nil
			}
		}
		return MSItem{}, &UserError{Message: i18n.T("vfs.err.pathNotFound"), Detail: id}
	}
	m, err := plexMeta(srv, id, "")
	if err != nil {
		return MSItem{}, err
	}
	return plexToMS(srv, gw, m, plexFavSet(srv)), nil
}

func plexSeasons(srv store.MountServer, gw, seriesID string) ([]MSItem, error) {
	mc, err := plexGet(srv, fmt.Sprintf("/library/metadata/%s/children", url.PathEscape(seriesID)))
	if err != nil {
		return []MSItem{}, err
	}
	var seasons []pxMeta
	for _, m := range mc.Metadata {
		if m.Type == "season" {
			seasons = append(seasons, m)
		}
	}
	return nonNil(plexItems(srv, gw, seasons, plexFavSet(srv))), nil
}

func plexEpisodeMetas(srv store.MountServer, seriesID, seasonID string) ([]pxMeta, error) {
	p := fmt.Sprintf("/library/metadata/%s/allLeaves", url.PathEscape(seriesID))
	if seasonID != "" {
		p = fmt.Sprintf("/library/metadata/%s/children", url.PathEscape(seasonID))
	}
	mc, err := plexGet(srv, p)
	if err != nil {
		return nil, err
	}
	var out []pxMeta
	for _, m := range mc.Metadata {
		if m.Type == "episode" {
			out = append(out, m)
		}
	}
	return out, nil
}

func plexEpisodes(srv store.MountServer, gw, seriesID, seasonID string) ([]MSItem, error) {
	metas, err := plexEpisodeMetas(srv, seriesID, seasonID)
	if err != nil {
		return []MSItem{}, err
	}
	return nonNil(plexItems(srv, gw, metas, plexFavSet(srv))), nil
}

// plexNextUp is the episode to watch next: one half-watched, else the one
// after the last watched.
func plexNextUp(srv store.MountServer, gw, seriesID string) (*MSItem, error) {
	metas, err := plexEpisodeMetas(srv, seriesID, "")
	if err != nil {
		return nil, err
	}
	pick := -1
	for i, m := range metas {
		if m.ViewOffset > 0 && m.ViewCount == 0 {
			pick = i
			break
		}
	}
	if pick < 0 {
		last := -1
		for i, m := range metas {
			if m.ViewCount > 0 {
				last = i
			}
		}
		if last+1 < len(metas) {
			pick = last + 1
		}
	}
	if pick < 0 {
		return nil, nil
	}
	it := plexToMS(srv, gw, metas[pick], plexFavSet(srv))
	return &it, nil
}

func plexSimilar(srv store.MountServer, gw, id string) ([]MSItem, error) {
	mc, err := plexGet(srv, fmt.Sprintf("/library/metadata/%s/similar?X-Plex-Container-Start=0&X-Plex-Container-Size=16", url.PathEscape(id)))
	if err != nil {
		// Older servers have no similar list: an empty row, not an error.
		return []MSItem{}, nil
	}
	return nonNil(plexItems(srv, gw, mc.Metadata, plexFavSet(srv))), nil
}

func plexGenres(srv store.MountServer, parentID string) ([]string, error) {
	secs, err := plexSectionList(srv)
	if err != nil {
		return []string{}, err
	}
	seen := map[string]bool{}
	out := []string{}
	for _, d := range secs {
		k := sectionKey(d)
		if parentID != "" && "s"+k != parentID {
			continue
		}
		if d.Type != "movie" && d.Type != "show" {
			continue
		}
		mc, err := plexGet(srv, fmt.Sprintf("/library/sections/%s/genre", url.PathEscape(k)))
		if err != nil {
			continue
		}
		for _, g := range mc.Directory {
			if g.Title != "" && !seen[g.Title] {
				seen[g.Title] = true
				out = append(out, g.Title)
			}
		}
	}
	sort.Strings(out)
	return out, nil
}

func plexSetPlayed(srv store.MountServer, id string, played bool) error {
	verb := "unscrobble"
	if played {
		verb = "scrobble"
	}
	return plexDo(srv, http.MethodGet, fmt.Sprintf("%s/:/%s?identifier=com.plexapp.plugins.library&key=%s", plexBase(srv), verb, url.QueryEscape(id)), nil)
}

func plexCounts(srv store.MountServer) (MSCounts, error) {
	secs, err := plexSectionList(srv)
	if err != nil {
		return MSCounts{}, err
	}
	var out MSCounts
	for _, d := range secs {
		k := sectionKey(d)
		switch d.Type {
		case "movie":
			out.Movies += plexCount(srv, k, 1)
		case "show":
			out.Series += plexCount(srv, k, 2)
			out.Episodes += plexCount(srv, k, 4)
		case "artist":
			out.Albums += plexCount(srv, k, 9)
			out.Songs += plexCount(srv, k, 10)
		}
	}
	return out, nil
}

/* ---------- Detail ---------- */

func plexVideoRange(st pxStream) (string, string) {
	switch {
	case bool(st.DOVIPresent):
		return "HDR", "DOVI"
	case strings.EqualFold(st.ColorTrc, "smpte2084"):
		return "HDR", "HDR10"
	case strings.EqualFold(st.ColorTrc, "arib-std-b67"):
		return "HDR", "HLG"
	}
	return "SDR", "SDR"
}

func plexSources(srv store.MountServer, m pxMeta) []MSSource {
	out := []MSSource{}
	for _, md := range m.Media {
		for _, p := range md.Part {
			name := p.File
			if i := strings.LastIndexAny(name, `/\`); i >= 0 {
				name = name[i+1:]
			}
			src := MSSource{ID: string(md.ID), Name: name, Path: p.File, Container: firstNonEmptyStr(p.Container, md.Container), Size: int64(p.Size), Bitrate: int64(md.Bitrate) * 1000, Streams: []MSStream{}, Disc: strings.HasSuffix(strings.ToLower(p.File), ".iso")}
			if p.Key != "" {
				src.StreamURL = plexStreamURL(srv, p.Key)
			}
			for _, st := range p.Stream {
				ms := MSStream{
					Index: int(st.Index), Codec: st.Codec, Profile: st.Profile, Title: st.Title,
					DisplayTitle: firstNonEmptyStr(st.ExtendedDisplayTitle, st.DisplayTitle), Language: st.LanguageCode,
					Width: int(st.Width), Height: int(st.Height), BitDepth: int(st.BitDepth), BitRate: int64(st.Bitrate) * 1000,
					FrameRate: math.Round(float64(st.FrameRate)*1000) / 1000, ColorPrimaries: st.ColorPrimaries, ColorTransfer: st.ColorTrc,
					ColorSpace: st.ColorSpace, DvProfile: int(st.DOVIProfile), Channels: int(st.Channels), ChannelLayout: st.AudioChannelLayout,
					SampleRate: int(st.SamplingRate), IsDefault: bool(st.Default), IsForced: bool(st.Forced),
				}
				switch st.StreamType {
				case 1:
					ms.Type = "Video"
					ms.VideoRange, ms.VideoRangeType = plexVideoRange(st)
				case 2:
					ms.Type = "Audio"
				case 3:
					ms.Type = "Subtitle"
					ms.IsExternal = st.Key != ""
				default:
					continue
				}
				src.Streams = append(src.Streams, ms)
			}
			out = append(out, src)
		}
	}
	return out
}

func firstNonEmptyStr(vs ...string) string {
	for _, v := range vs {
		if v != "" {
			return v
		}
	}
	return ""
}

func plexDateFromUnix(sec pxInt) string {
	if sec <= 0 {
		return ""
	}
	return time.Unix(int64(sec), 0).Format("2006-01-02")
}

func plexDetail(srv store.MountServer, gw, id string) (ItemDetail, error) {
	m, err := plexMeta(srv, id, "?includeMarkers=1")
	if err != nil {
		return emptyDetail(), err
	}
	d := ItemDetail{
		ID: string(m.RatingKey), Type: plexType(m.Type), Name: m.Title, OriginalTitle: m.OriginalTitle, Overview: strings.TrimSpace(m.Summary),
		Tagline: m.Tagline, Year: int(m.Year), RuntimeSec: int(m.Duration / 1000), OfficialRate: m.ContentRating, SeriesName: m.GrandparentTitle,
		Played: m.ViewCount > 0, PositionSec: int(m.ViewOffset / 1000), Sources: plexSources(srv, m),
		Rating: float64(m.AudienceRating),
	}
	if strings.Contains(m.RatingImage, "rottentomatoes") {
		d.CriticRating = float64(m.Rating) * 10
	} else if d.Rating == 0 {
		d.Rating = float64(m.Rating)
	}
	if len(m.OriginallyAvailableAt) >= 10 {
		d.PremiereDate = m.OriginallyAvailableAt[:10]
	}
	d.DateAdded = plexDateFromUnix(m.AddedAt)
	for _, g := range m.Genre {
		d.Genres = append(d.Genres, g.Tag)
		d.GenreLinks = append(d.GenreLinks, MSLink{Name: g.Tag})
	}
	if m.Studio != "" {
		d.Studios = []string{m.Studio}
		d.StudioLinks = []MSLink{{ID: m.Studio, Name: m.Studio}}
	}
	for _, l := range m.Label {
		d.Tags = append(d.Tags, l.Tag)
	}
	ids := map[string]string{}
	for _, g := range m.Guid {
		if k, v, ok := strings.Cut(g.ID, "://"); ok {
			ids[k] = v
		}
	}
	d.ExternalLinks = externalLinks(nil, ids, d.Type)
	switch m.Type {
	case "show":
		d.SeasonCount, d.EpisodeCount = int(m.ChildCount), int(m.LeafCount)
		d.Played = m.LeafCount > 0 && m.ViewedLeafCount >= m.LeafCount
	case "episode":
		d.EpisodeLabel = plexLabel(m)
	}
	if m.Thumb != "" && m.Type != "episode" {
		d.PosterURL = plexImage(gw, srv, m.Thumb, 600)
	} else if m.GrandparentThumb != "" {
		d.PosterURL = plexImage(gw, srv, m.GrandparentThumb, 600)
	}
	switch {
	case m.Art != "":
		d.BackdropURL = plexImage(gw, srv, m.Art, 1920)
	case m.GrandparentArt != "":
		d.BackdropURL = plexImage(gw, srv, m.GrandparentArt, 1920)
	case m.Type == "episode" && m.Thumb != "":
		d.BackdropURL = plexImage(gw, srv, m.Thumb, 1920)
	}
	logo := m.logo()
	if logo == "" && m.GrandparentRatingKey != "" {
		// An episode carries its show's logo.
		if show, err := plexMeta(srv, string(m.GrandparentRatingKey), ""); err == nil {
			logo = show.logo()
		}
	}
	if logo != "" {
		d.LogoURL = plexImage(gw, srv, logo, 800) + "&png=1"
	}
	add := func(tags []pxTag, prefix, typ string) {
		for _, p := range tags {
			if len(d.People) >= 40 {
				return
			}
			ip := ItemPerson{Name: p.Tag, Role: p.Role, Type: typ}
			if p.ID != "" {
				ip.ID = prefix + string(p.ID)
			}
			if p.Thumb != "" {
				ip.ImageURL = plexImage(gw, srv, p.Thumb, 240)
			}
			if ip.ID != "" {
				plexPeople.Store(srv.ID+"|"+ip.ID, ip)
			}
			d.People = append(d.People, ip)
		}
	}
	add(m.Role, "a", "Actor")
	add(m.Director, "d", "Director")
	add(m.Writer, "w", "Writer")
	return fillDetail(d), nil
}

func emptyDetail() ItemDetail { return fillDetail(ItemDetail{}) }

func fillDetail(d ItemDetail) ItemDetail {
	if d.Genres == nil {
		d.Genres = []string{}
	}
	if d.GenreLinks == nil {
		d.GenreLinks = []MSLink{}
	}
	if d.Studios == nil {
		d.Studios = []string{}
	}
	if d.StudioLinks == nil {
		d.StudioLinks = []MSLink{}
	}
	if d.Tags == nil {
		d.Tags = []string{}
	}
	if d.ExternalLinks == nil {
		d.ExternalLinks = []MSLink{}
	}
	if d.People == nil {
		d.People = []ItemPerson{}
	}
	if d.Sources == nil {
		d.Sources = []MSSource{}
	}
	return d
}

// plexPerson is what Plex tells about someone: their name and picture, as
// the cast lists showed them.
func plexPerson(srv store.MountServer, id string) (MSPerson, error) {
	p := MSPerson{ID: id, Links: []MSLink{}}
	if v, ok := plexPeople.Load(srv.ID + "|" + id); ok {
		ip := v.(ItemPerson)
		p.Name, p.ImageURL = ip.Name, ip.ImageURL
	}
	if p.Name == "" {
		p.Name = "…"
	}
	return p, nil
}

/* ---------- Playback ---------- */

// plexReport tells the server where playback is (the resume point) and, at
// the end, that the item was watched.
func plexReport(srv store.MountServer, id string, positionSec float64, stopped bool) error {
	m, err := plexMeta(srv, id, "")
	if err != nil {
		return err
	}
	dur := int64(m.Duration)
	if dur == 0 && len(m.Media) > 0 {
		dur = int64(m.Media[0].Duration)
	}
	state := "playing"
	if stopped {
		state = "stopped"
	}
	q := url.Values{}
	q.Set("ratingKey", id)
	q.Set("key", "/library/metadata/"+id)
	q.Set("identifier", "com.plexapp.plugins.library")
	q.Set("state", state)
	q.Set("time", strconv.FormatInt(int64(positionSec*1000), 10))
	if dur > 0 {
		q.Set("duration", strconv.FormatInt(dur, 10))
	}
	if err := plexDo(srv, http.MethodGet, plexBase(srv)+"/:/timeline?"+q.Encode(), nil); err != nil {
		return err
	}
	if stopped && dur > 0 && positionSec*1000 >= float64(dur)*0.9 {
		return plexSetPlayed(srv, id, true)
	}
	return nil
}

// PlexDownloadURL is the address that downloads an item's (first) file,
// signed with the server's token.
func PlexDownloadURL(srv store.MountServer, ratingKey string) (string, error) {
	m, err := plexMeta(srv, ratingKey, "")
	if err != nil {
		var ue *UserError
		if errors.As(err, &ue) && strings.Contains(ue.Detail, "404") {
			return "", os.ErrNotExist
		}
		return "", err
	}
	if !m.playable() {
		return "", os.ErrNotExist
	}
	return plexStreamURL(srv, m.Media[0].Part[0].Key) + "&download=1", nil
}

// plexEpisodeSkip is what the server marked in an item: its intro and
// credits (Plex's own detection) and chapters.
func plexEpisodeSkip(srv store.MountServer, id string) (ServerEpisode, error) {
	m, err := plexMeta(srv, id, "?includeMarkers=1&includeChapters=1")
	if err != nil {
		return ServerEpisode{}, err
	}
	out := ServerEpisode{
		Type: plexType(m.Type), SeriesID: string(m.GrandparentRatingKey), SeasonID: string(m.ParentRatingKey), SeriesName: m.GrandparentTitle,
		Season: int(m.ParentIndex), Episode: int(m.Index), Duration: float64(m.Duration) / 1000, Chapters: []ServerChapter{}, Segments: []ServerSegment{},
	}
	for _, c := range m.Chapter {
		out.Chapters = append(out.Chapters, ServerChapter{Start: float64(c.Start) / 1000, Name: c.Tag})
	}
	for _, mk := range m.Marker {
		t := ""
		switch mk.Type {
		case "intro":
			t = "intro"
		case "credits":
			t = "outro"
		case "commercial":
			t = "commercial"
		}
		if t == "" || mk.End <= mk.Start {
			continue
		}
		out.Segments = append(out.Segments, ServerSegment{Type: t, Start: float64(mk.Start) / 1000, End: float64(mk.End) / 1000})
	}
	if len(out.Segments) > 0 {
		out.Source = "plex-markers"
	}
	return out, nil
}

func plexSeasonEpisodes(srv store.MountServer, seriesID, seasonID string) ([]SeasonEpisode, error) {
	metas, err := plexEpisodeMetas(srv, seriesID, seasonID)
	if err != nil {
		return nil, err
	}
	var out []SeasonEpisode
	for _, m := range metas {
		if !m.playable() {
			continue
		}
		out = append(out, SeasonEpisode{ID: string(m.RatingKey), Season: int(m.ParentIndex), Episode: int(m.Index), URL: plexStreamURL(srv, m.Media[0].Part[0].Key), Dur: float64(m.Duration) / 1000})
	}
	return out, nil
}

/* ---------- Folders (browsing and the home page's libraries) ---------- */

// listPlex browses "/" (libraries), "/s<key>" (a library's films and
// shows) and "/s<key>/<id>…" (seasons, episodes, collections).
func listPlex(srv store.MountServer, gw, p string) ([]Entry, []Crumb, error) {
	segs := []string{}
	for _, s := range strings.Split(strings.Trim(p, "/"), "/") {
		if s != "" {
			segs = append(segs, s)
		}
	}
	crumbs := []Crumb{{Name: srv.Name, Path: "/"}}
	acc := ""
	for _, id := range segs {
		acc += "/" + id
		n := ""
		if v, ok := plexNames.Load(id); ok {
			n, _ = v.(string)
		}
		if n == "" {
			if it, err := plexItem(srv, gw, id); err == nil {
				n = it.Name
			} else {
				n = "…"
			}
		}
		crumbs = append(crumbs, Crumb{Name: n, Path: acc})
	}
	var out []Entry
	if len(segs) == 0 {
		secs, err := plexSectionList(srv)
		if err != nil {
			return nil, nil, err
		}
		for _, d := range secs {
			it := plexSection(srv, gw, d)
			out = append(out, Entry{Name: it.Name, Path: "/" + it.ID, Kind: "library", PosterURL: it.PosterURL})
		}
		return out, crumbs, nil
	}
	parent := segs[len(segs)-1]
	var metas []pxMeta
	if isPlexSection(parent) {
		mc, err := plexGet(srv, fmt.Sprintf("/library/sections/%s/all?sort=titleSort&X-Plex-Container-Start=0&X-Plex-Container-Size=800", url.PathEscape(parent[1:])))
		if err != nil {
			return nil, nil, err
		}
		metas = mc.Metadata
	} else {
		mc, err := plexGet(srv, fmt.Sprintf("/library/metadata/%s/children", url.PathEscape(parent)))
		if err != nil {
			return nil, nil, err
		}
		metas = mc.Metadata
	}
	for _, m := range metas {
		if m.RatingKey == "" {
			continue
		}
		id := string(m.RatingKey)
		plexNames.Store(id, m.Title)
		child := strings.TrimRight(p, "/") + "/" + id
		if m.playable() {
			mi := plexToMedia(srv, gw, m)
			out = append(out, Entry{Name: m.Title, Path: child, Kind: "video", Size: mi.SizeBytes, Year: int(m.Year), PosterURL: mi.PosterURL, Media: &mi})
			continue
		}
		kind := "folder"
		switch m.Type {
		case "show":
			kind = "series"
		case "season":
			kind = "season"
		}
		e := Entry{Name: m.Title, Path: child, Kind: kind, Year: int(m.Year), ChildCount: int(m.ChildCount)}
		if m.Thumb != "" {
			e.PosterURL = plexImage(gw, srv, m.Thumb, 480)
		}
		out = append(out, e)
	}
	return out, crumbs, nil
}

// scanPlex lists the newest films and episodes of each library (or show)
// the user added to the home page.
func scanPlex(srv store.MountServer, gw string, roots []string) ([]MediaItem, error) {
	items := []MediaItem{}
	var firstErr error
	for _, root := range roots {
		segs := strings.Split(strings.Trim(root, "/"), "/")
		parent := segs[len(segs)-1]
		if parent == "" {
			continue
		}
		name := srv.Name
		if v, ok := plexNames.Load(parent); ok {
			if n, _ := v.(string); n != "" {
				name = n
			}
		} else if it, err := plexItem(srv, gw, parent); err == nil {
			name = it.Name
		}
		var metas []pxMeta
		if isPlexSection(parent) {
			// Films of a film library, episodes of a show library.
			types := []int{1}
			if secs, err := plexSectionList(srv); err == nil {
				for _, d := range secs {
					if "s"+sectionKey(d) == parent && d.Type == "show" {
						types = []int{4}
					}
				}
			}
			for _, n := range types {
				mc, err := plexGet(srv, fmt.Sprintf("/library/sections/%s/all?type=%d&sort=addedAt:desc&X-Plex-Container-Start=0&X-Plex-Container-Size=120", url.PathEscape(parent[1:]), n))
				if err != nil {
					if firstErr == nil {
						firstErr = err
					}
					continue
				}
				metas = append(metas, mc.Metadata...)
			}
		} else {
			mc, err := plexGet(srv, fmt.Sprintf("/library/metadata/%s/allLeaves", url.PathEscape(parent)))
			if err != nil {
				mc, err = plexGet(srv, fmt.Sprintf("/library/metadata/%s/children", url.PathEscape(parent)))
			}
			if err != nil {
				if firstErr == nil {
					firstErr = err
				}
				continue
			}
			metas = mc.Metadata
		}
		for _, m := range metas {
			if !m.playable() {
				continue
			}
			mi := plexToMedia(srv, gw, m)
			mi.Library, mi.LibraryPath = name, root
			items = append(items, mi)
		}
	}
	if len(items) == 0 && firstErr != nil {
		return items, firstErr
	}
	return items, nil
}
