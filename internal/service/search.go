package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/search"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// Search: the top bar's search matches in the page (an in-memory index
// built there); this side supplies what the page cannot see by itself —
// the names of files and folders on the user's shares (every listing seen
// plus a polite crawl of the home-page and pinned folders), every scraped
// match at once, and the search's own small preferences.

var (
	searchOnce sync.Once
	searchIdx  *search.Index

	// SearchIndexEvent tells the pages the file index changed (its version);
	// sent at most every few seconds.
	SearchIndexEvent = mygo.NewEvent[int64]("myplayergo:search-index")

	searchNotifyMu   sync.Mutex
	searchNotifyT    *time.Timer
	searchNotifyLast int64
)

const (
	searchCrawlAge   = 12 * time.Hour
	searchNetDelay   = 150 * time.Millisecond
	searchLocalDelay = 5 * time.Millisecond
	searchNotifyGap  = 3 * time.Second
)

// playing: a file plays (background reads of the shares hold off).
func (a *AppAPI) playing() bool { s := a.mpv.Snapshot(); return s.Running && s.Playing }

func (a *AppAPI) searchIndex() *search.Index {
	searchOnce.Do(func() {
		searchIdx = search.Open(filepath.Join(a.store.DataDir, "search", "files.json"))
		search.Paused = a.playing
		searchIdx.OnChange = searchNotify
	})
	return searchIdx
}

func searchNotify(v int64) {
	searchNotifyMu.Lock()
	defer searchNotifyMu.Unlock()
	searchNotifyLast = v
	if searchNotifyT != nil {
		return
	}
	searchNotifyT = time.AfterFunc(searchNotifyGap, func() {
		searchNotifyMu.Lock()
		v := searchNotifyLast
		searchNotifyT = nil
		searchNotifyMu.Unlock()
		SearchIndexEvent.Broadcast(v)
	})
}

func isMediaServer(srv store.MountServer) bool {
	return vfs.IsMediaServer(srv.Protocol)
}

// searchEntries turns a listing into index entries (media files and folders).
func searchEntries(l vfs.Listing) []search.Entry {
	out := make([]search.Entry, 0, len(l.Entries))
	for _, e := range l.Entries {
		switch e.Kind {
		case "folder", "share", "library", "series", "season":
			out = append(out, search.Entry{Path: e.Path, Dir: true, Mod: e.ModTime})
		case "video", "audio", "disc":
			out = append(out, search.Entry{Path: e.Path, Size: e.Size, Mod: e.ModTime})
		}
	}
	return out
}

// searchRecordListing keeps a folder the browser listed. kind: "server"
// (id: a server) or "shortcut" (a local folder).
func (a *AppAPI) searchRecordListing(kind, id string, l vfs.Listing) {
	set := a.store.Snapshot().Settings
	if set.SearchIndexOff || searchExcluded(set.SearchExclude, l.Path) {
		return
	}
	l.Entries = searchKeep(set.SearchExclude, l.Entries)
	if kind == "server" {
		if srv, ok := a.serverByID(id); !ok || isMediaServer(srv) {
			return
		}
		a.searchIndex().Record("srv:"+id, l.Path, searchEntries(l))
		return
	}
	a.searchIndex().Record("sc:"+id, l.Path, searchEntries(l))
}

// searchSourceAlive says whether an index source still exists (and is not
// a media server, which has its own search).
func (a *AppAPI) searchSourceAlive(st store.State) func(string) bool {
	return func(id string) bool {
		if strings.HasPrefix(id, "srv:") {
			for _, s := range st.Servers {
				if s.ID == id[4:] {
					return !isMediaServer(s)
				}
			}
			return false
		}
		if strings.HasPrefix(id, "sc:") {
			for _, s := range st.Shortcuts {
				if s.ID == id[3:] {
					return true
				}
			}
		}
		return false
	}
}

// searchRoots are the folders crawled: home-page folders of shares and
// local folders, then pinned folders.
func (a *AppAPI) searchRoots(st store.State) []search.Root {
	var roots []search.Root
	seen := map[string]bool{}
	add := func(r search.Root) {
		k := r.Src + "\x00" + r.Path
		if !seen[k] {
			seen[k] = true
			roots = append(roots, r)
		}
	}
	excl := st.Settings.SearchExclude
	serverList := func(srv store.MountServer) func(string) ([]search.Entry, error) {
		return func(p string) ([]search.Entry, error) {
			l, err := vfs.ListDir(srv, a.gateway.BaseURL, p)
			if err != nil {
				return nil, err
			}
			l.Entries = searchKeep(excl, l.Entries)
			return searchEntries(l), nil
		}
	}
	shortcutList := func(sc store.FolderShortcut) func(string) ([]search.Entry, error) {
		return func(p string) ([]search.Entry, error) {
			l, err := vfs.ListLocalFolder(sc.Name, sc.Path, p)
			if err != nil {
				return nil, err
			}
			l.Entries = searchKeep(excl, l.Entries)
			return searchEntries(l), nil
		}
	}
	delayFor := func(srv store.MountServer) time.Duration {
		if srv.Protocol == "本地" {
			return searchLocalDelay
		}
		return searchNetDelay
	}
	for _, srv := range st.Servers {
		if isMediaServer(srv) {
			continue
		}
		for _, p := range vfs.LibraryRoots(srv) {
			add(search.Root{Src: "srv:" + srv.ID, Path: p, List: serverList(srv), Delay: delayFor(srv)})
		}
	}
	for _, sc := range st.Shortcuts {
		if (sc.SourceLabel == "本地" || sc.SourceLabel == "") && localPathHere(sc.Path) {
			add(search.Root{Src: "sc:" + sc.ID, Path: "/", List: shortcutList(sc), Delay: searchLocalDelay})
		}
	}
	for _, pin := range st.Pins {
		if pin.Kind == "shortcut" {
			for _, sc := range st.Shortcuts {
				if sc.ID == pin.ServerID && localPathHere(sc.Path) {
					add(search.Root{Src: "sc:" + sc.ID, Path: pin.Path, List: shortcutList(sc), Delay: searchLocalDelay})
				}
			}
			continue
		}
		for _, srv := range st.Servers {
			if srv.ID == pin.ServerID && !isMediaServer(srv) {
				add(search.Root{Src: "srv:" + srv.ID, Path: pin.Path, List: serverList(srv), Delay: delayFor(srv)})
			}
		}
	}
	return roots
}

var searchCrawlOnce sync.Once

// SearchFiles is the file index for the page, or only its version when
// the page has it already (Unchanged).
type SearchFiles struct {
	search.Snapshot
	Unchanged bool `json:"unchanged,omitempty"`
	Crawling  bool `json:"crawling"`
}

// SearchFileIndex returns the names of files and folders known on the
// user's shares and local folders. The first call of a run starts the
// background crawl of the home-page and pinned folders (those not crawled
// within 12 hours), one folder at a time.
func (a *AppAPI) SearchFileIndex(since int64) SearchFiles {
	x := a.searchIndex()
	st := a.store.Snapshot()
	if st.Settings.SearchIndexOff {
		return SearchFiles{Snapshot: search.Snapshot{Version: 0, Sources: []string{}, Rows: [][]any{}}}
	}
	alive := a.searchSourceAlive(st)
	searchCrawlOnce.Do(func() {
		x.Forget(alive)
		go x.Crawl(context.Background(), a.searchRoots(st), searchCrawlAge)
	})
	if since != 0 && since == x.Version() {
		return SearchFiles{Snapshot: search.Snapshot{Version: since, Sources: []string{}, Rows: [][]any{}}, Unchanged: true, Crawling: x.Crawling()}
	}
	return SearchFiles{Snapshot: x.Snapshot(alive), Crawling: x.Crawling()}
}

// SearchClearIndex empties the file-name index (it fills again as folders
// are browsed and crawled, unless indexing is off).
func (a *AppAPI) SearchClearIndex() {
	x := a.searchIndex()
	x.Clear()
	_ = x.Save()
}

// SearchIndexCount is how many names the index holds.
func (a *AppAPI) SearchIndexCount() int { return a.searchIndex().Count() }

// searchExcluded: a path under an excluded folder name or holding an
// excluded word (case-insensitive).
func searchExcluded(excl []string, p string) bool {
	if len(excl) == 0 {
		return false
	}
	lp := strings.ToLower(strings.ReplaceAll(p, "\\", "/"))
	for _, e := range excl {
		// A picked folder comes as D:\Private: compared with / like the path.
		e = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(e), "\\", "/"))
		if e != "" && strings.Contains(lp, e) {
			return true
		}
	}
	return false
}

func searchKeep(excl []string, entries []vfs.Entry) []vfs.Entry {
	if len(excl) == 0 {
		return entries
	}
	out := entries[:0:0]
	for _, e := range entries {
		if !searchExcluded(excl, e.Path) {
			out = append(out, e)
		}
	}
	return out
}

// SearchRecrawl crawls the home-page and pinned folders again now.
func (a *AppAPI) SearchRecrawl() {
	st := a.store.Snapshot()
	if st.Settings.SearchIndexOff {
		return
	}
	go a.searchIndex().Crawl(context.Background(), a.searchRoots(st), 0)
}

// SearchResolveFile returns the playable item of an indexed file: its
// folder is listed again (src: "srv:<id>" or "sc:<id>").
func (a *AppAPI) SearchResolveFile(src, p string) (vfs.MediaItem, error) {
	dir := path.Dir(strings.ReplaceAll(p, `\`, "/"))
	var l vfs.Listing
	var err error
	switch {
	case strings.HasPrefix(src, "srv:"):
		l, err = a.ListDirectory(src[4:], dir)
	case strings.HasPrefix(src, "sc:"):
		l, err = a.ListLocalDirectory(src[3:], dir)
	default:
		err = errors.New(i18n.T("search.err.fileGone"))
	}
	if err != nil {
		return vfs.MediaItem{}, err
	}
	for _, e := range l.Entries {
		if e.Path == p && e.Media != nil {
			m := *e.Media
			if strings.HasPrefix(src, "sc:") {
				m.ShortcutID = src[3:]
			}
			return m, nil
		}
	}
	return vfs.MediaItem{}, errors.New(i18n.T("search.err.fileGone"))
}

// SearchMeta is a scraped match as the search indexes it.
type SearchMeta struct {
	Key           string   `json:"key"`
	Source        string   `json:"source"`
	ID            int      `json:"id"`
	Kind          string   `json:"kind"`
	Title         string   `json:"title"`
	OriginalTitle string   `json:"originalTitle,omitempty"`
	Year          int      `json:"year,omitempty"`
	Season        int      `json:"season,omitempty"`
	Episode       int      `json:"episode,omitempty"`
	EpisodeTitle  string   `json:"episodeTitle,omitempty"`
	Genres        []string `json:"genres,omitempty"`
	Cast          []string `json:"cast,omitempty"`
	CastImages    []string `json:"castImages,omitempty"`
	Directors     []string `json:"directors,omitempty"`
	PosterURL     string   `json:"posterUrl,omitempty"`
	StillURL      string   `json:"stillUrl,omitempty"`
	Rating        float64  `json:"rating,omitempty"`
}

// SearchMetaAll lists every scraped match (titles, people, genres) so the
// search finds films whose cards were never shown. Reads the cache only.
func (a *AppAPI) SearchMetaAll() []SearchMeta {
	ms := a.meta()
	keys := ms.store.Keys()
	out := make([]SearchMeta, 0, len(keys))
	for _, k := range keys {
		m, ok := ms.store.Get(k)
		if !ok {
			continue
		}
		v := SearchMeta{
			Key: k, Source: m.Source, ID: m.ID, Kind: m.Kind, Title: m.Title, OriginalTitle: m.OriginalTitle,
			Year: m.Year, Season: m.Season, Episode: m.Episode, EpisodeTitle: m.EpisodeTitle, Genres: m.Genres,
			Directors: m.Directors, PosterURL: ms.img(a, m.Poster), StillURL: ms.img(a, m.Still), Rating: m.Rating,
		}
		for i, p := range m.Cast {
			if i >= 12 {
				break
			}
			v.Cast = append(v.Cast, p.Name)
			v.CastImages = append(v.CastImages, ms.img(a, p.Profile))
		}
		out = append(out, v)
	}
	return out
}

// SearchPrefsData is what the search remembers: recent searches and the
// scope last picked.
type SearchPrefsData struct {
	Recent []string `json:"recent"`
	Scope  string   `json:"scope"`
}

var searchPrefsMu sync.Mutex

func (a *AppAPI) searchPrefsPath() string {
	return filepath.Join(a.store.AccountDir(), "search", "prefs.json")
}

// SearchPrefs reads the search's preferences.
func (a *AppAPI) SearchPrefs() SearchPrefsData {
	searchPrefsMu.Lock()
	defer searchPrefsMu.Unlock()
	p := SearchPrefsData{Recent: []string{}, Scope: "all"}
	if b, err := os.ReadFile(a.searchPrefsPath()); err == nil {
		_ = json.Unmarshal(b, &p)
	}
	if p.Recent == nil {
		p.Recent = []string{}
	}
	return p
}

// SearchSavePrefs stores the search's preferences (at most 20 recent searches).
func (a *AppAPI) SearchSavePrefs(p SearchPrefsData) error {
	searchPrefsMu.Lock()
	defer searchPrefsMu.Unlock()
	if len(p.Recent) > 20 {
		p.Recent = p.Recent[:20]
	}
	if p.Recent == nil {
		p.Recent = []string{}
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(a.searchPrefsPath()), 0o755); err != nil {
		return err
	}
	return os.WriteFile(a.searchPrefsPath(), b, 0o644)
}
