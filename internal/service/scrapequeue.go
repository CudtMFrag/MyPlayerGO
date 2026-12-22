package service

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// Scraping on demand, apart from the library: a folder's videos can be
// matched (or re-matched) without adding the folder anywhere, single files
// re-matched or given the user's own data, and the queue's progress is
// shown in Settings › 刮削.

// ScrapeEvent reports the queue's progress (myplayergo:scrape).
var ScrapeEvent = mygo.NewEvent[scrape.Status]("myplayergo:scrape")

// sideFolder lets the scraper read a file's folder (NFOs, artwork) through vfs.
type sideFolder struct{ f vfs.SideFolder }

func (s sideFolder) ID() string   { return s.f.ID() }
func (s sideFolder) Name() string { return s.f.Name() }

func (s sideFolder) Parent() scrape.Folder {
	if p, ok := s.f.Parent(); ok {
		return sideFolder{p}
	}
	return nil
}

func (s sideFolder) Sub(name string) scrape.Folder { return sideFolder{s.f.Sub(name)} }

func (s sideFolder) List() ([]scrape.DirEntry, error) {
	es, err := s.f.List()
	if err != nil {
		return nil, err
	}
	out := make([]scrape.DirEntry, len(es))
	for i, e := range es {
		out[i] = scrape.DirEntry{Name: e.Name, Dir: e.Dir, Size: e.Size}
	}
	return out, nil
}

func (s sideFolder) Read(name string) ([]byte, error) { return s.f.Read(name) }

// locateMeta finds the folder of a file key ("<serverId>|<path>").
func (a *AppAPI) locateMeta(key string) (scrape.Folder, string, bool) {
	id, p, ok := strings.Cut(key, "|")
	if !ok || p == "" {
		return nil, "", false
	}
	var srv store.MountServer
	if id != "local" {
		s, ok := a.serverByID(id)
		if !ok || vfs.IsMediaServer(s.Protocol) {
			return nil, "", false
		}
		srv = s
	}
	f, file, err := vfs.SideFolderOf(srv, p)
	if err != nil {
		return nil, "", false
	}
	return sideFolder{f}, file, true
}

// MetaSuggestion is the match picker's first search: what the file name
// says and the candidates for it, best first.
type MetaSuggestion struct {
	Guess      scrape.Guess       `json:"guess"`
	Candidates []scrape.Candidate `json:"candidates"`
}

// MetaSuggest searches every enabled source for a file the way automatic
// matching sees it (both titles, year, kind, folder names).
func (a *AppAPI) MetaSuggest(key, name string) (MetaSuggestion, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	g, cs, err := a.meta().sc.Suggest(ctx, key, name)
	if cs == nil {
		cs = []scrape.Candidate{}
	}
	return MetaSuggestion{Guess: g, Candidates: cs}, err
}

// MetaPreview loads a candidate's details (artwork, genres, cast) for the
// confirm step, without matching anything to it.
func (a *AppAPI) MetaPreview(source, kind string, id int) (MetaView, error) {
	ms := a.meta()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	m, err := ms.sc.Fetch(ctx, source, kind, id, 0, 0)
	if err != nil {
		return MetaView{}, err
	}
	return ms.view(a, "", m), nil
}

// MetaRescrape matches the files again (their user-edited data stays).
// It returns how many were queued.
func (a *AppAPI) MetaRescrape(reqs []MetaReq) int {
	jobs := make([]scrape.Job, 0, len(reqs))
	for _, r := range reqs {
		if r.Key != "" {
			jobs = append(jobs, scrape.Job{Key: r.Key, Name: r.Name, Force: true})
		}
	}
	return a.meta().sc.Add(jobs)
}

// MetaReset drops a file's match, the user's own data included, and
// matches it again automatically (恢复自动匹配).
func (a *AppAPI) MetaReset(key, name string) error {
	ms := a.meta()
	if err := ms.store.Forget(key); err != nil {
		return err
	}
	MetaEvent.Broadcast(MetaChange{Key: key})
	ms.sc.Add([]scrape.Job{{Key: key, Name: name, Force: true}})
	return nil
}

// MetaSaveCustom stores the user's own data for a file (自定义信息); no
// automatic or re-scraping replaces it.
func (a *AppAPI) MetaSaveCustom(key string, c scrape.Custom) (MetaView, error) {
	ms := a.meta()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	m, err := ms.sc.SaveCustom(ctx, key, c)
	if err != nil {
		return MetaView{}, err
	}
	v := ms.view(a, key, m)
	MetaEvent.Broadcast(MetaChange{Key: key, Meta: &v})
	return v, nil
}

// MetaPickImage asks for a picture file (a poster or backdrop of one's own).
func (a *AppAPI) MetaPickImage() (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title:   i18n.T("dialog.pickImage.title"),
		Filters: []mygo.FileFilter{{Name: i18n.T("dialog.pickImage.filter"), Extensions: []string{"jpg", "jpeg", "png", "webp"}}},
	})
	if err != nil || len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

// ScrapeFolderResult: how many videos a folder holds and how many were queued.
type ScrapeFolderResult struct {
	Videos int `json:"videos"`
	Queued int `json:"queued"`
}

const (
	folderMaxDepth  = 8
	folderMaxDirs   = 3000
	folderMaxVideos = 20000
)

// browsed finds a server ("server") or local shortcut ("shortcut") the
// browser shows, and how to list its folders. Media servers are refused.
func (a *AppAPI) browsed(kind, id string) (store.MountServer, func(p string) (vfs.Listing, error), error) {
	switch kind {
	case "shortcut":
		for _, s := range a.store.Snapshot().Shortcuts {
			if s.ID == id {
				srv := store.MountServer{ID: "local", Name: s.Name, Protocol: "本地", Path: s.Path}
				return srv, func(p string) (vfs.Listing, error) { return vfs.ListLocalFolder(s.Name, s.Path, p) }, nil
			}
		}
		return store.MountServer{}, nil, errors.New(i18n.T("svc.err.folderNotFound"))
	case "server":
		srv, ok := a.serverByID(id)
		if !ok {
			return srv, nil, errors.New(i18n.T("svc.err.serverNotFound"))
		}
		if vfs.IsMediaServer(srv.Protocol) {
			return srv, nil, errors.New(i18n.T("svc.err.scrapeMediaServer"))
		}
		return srv, func(p string) (vfs.Listing, error) { return vfs.ListDir(srv, a.gateway.BaseURL, p) }, nil
	}
	return store.MountServer{}, nil, errors.New(i18n.T("svc.err.scrapeUnsupported"))
}

// FolderCoverView is what a folder shows for itself in the browser.
type FolderCoverView struct {
	PosterURL string         `json:"posterUrl,omitempty"` // its own poster
	Film      *vfs.MediaItem `json:"film,omitempty"`      // the one film in it, as its listing has it
	Series    bool           `json:"series,omitempty"`    // a show's folder (tvshow.nfo)
	Show      *FolderShow    `json:"show,omitempty"`      // its episodes, when it holds one show
}

// FolderCover looks into one folder of the browser for its poster and the
// film it is about (a film kept in a folder of its own). The pages ask for
// the folders on screen, a few at a time. fresh reads the disk again.
func (a *AppAPI) FolderCover(kind, id, path string, fresh bool) (FolderCoverView, error) {
	srv, list, err := a.browsed(kind, id)
	if err != nil {
		return FolderCoverView{}, err
	}
	f, err := vfs.BrowsedFolder(srv, path)
	if err != nil {
		return FolderCoverView{}, nil // the shares of a server
	}
	ms := a.meta()
	c, err := ms.sc.FolderCover(sideFolder{f}, vfs.IsAudioFile, fresh)
	if err != nil {
		return FolderCoverView{}, err
	}
	v := FolderCoverView{PosterURL: ms.img(a, c.Poster), Series: c.Series}
	if c.Poster != "" {
		// Replaced posters keep their name: the time tells them apart.
		if fi, err := os.Stat(ms.store.ImagePath(c.Poster)); err == nil {
			v.PosterURL += "?v=" + strconv.FormatInt(fi.ModTime().Unix(), 36)
		}
	}
	if c.Film == "" {
		if eps, err := showEpisodes(list, path); err == nil && len(eps) > 0 {
			_, _, season := scrape.SeasonFolder(f.Name())
			v.Show = &FolderShow{Sample: eps[0].Item, Season: season}
			for _, e := range eps {
				v.Show.IDs = append(v.Show.IDs, e.Item.ID)
			}
		}
		return v, nil
	}
	l, err := list(path)
	if err != nil {
		return FolderCoverView{}, err
	}
	for _, e := range l.Entries {
		if e.Media != nil && e.Name == c.Film {
			m := *e.Media
			if m.ModTime == 0 {
				m.ModTime = e.ModTime
			}
			v.Film = &m
		}
	}
	return v, nil
}

// MetaScrapeFolder matches the videos in a folder and its sub-folders
// without adding it to the library. kind is "server" or "shortcut" (id is
// then the server's or the local shortcut's), path the browsing path.
// force re-matches files matched before (重新刮削).
func (a *AppAPI) MetaScrapeFolder(kind, id, path string, force bool) (ScrapeFolderResult, error) {
	_, list, err := a.browsed(kind, id)
	if err != nil {
		return ScrapeFolderResult{}, err
	}

	type node struct {
		path  string
		depth int
	}
	var jobs []scrape.Job
	queue := []node{{path, 0}}
	seen := map[string]bool{}
	dirs := 0
	for len(queue) > 0 && dirs < folderMaxDirs && len(jobs) < folderMaxVideos {
		n := queue[0]
		queue = queue[1:]
		if seen[n.path] {
			continue
		}
		seen[n.path] = true
		dirs++
		l, err := list(n.path)
		if err != nil {
			if n.depth == 0 {
				return ScrapeFolderResult{}, err
			}
			continue
		}
		for _, e := range l.Entries {
			switch {
			case e.Media != nil:
				m := e.Media
				if m.RemoteID != "" || m.Path == "" {
					continue
				}
				jobs = append(jobs, scrape.Job{Key: m.ServerID + "|" + m.Path, Name: e.Name, Force: force})
			case n.depth < folderMaxDepth && (e.Kind == "folder" || e.Kind == "share"):
				queue = append(queue, node{e.Path, n.depth + 1})
			}
		}
	}
	return ScrapeFolderResult{Videos: len(jobs), Queued: a.meta().sc.Add(jobs)}, nil
}

// MetaRescrapeAll matches every file the cache knows again (matched or
// not; the user's own data stays). It returns how many were queued.
func (a *AppAPI) MetaRescrapeAll() int { return a.meta().sc.RescrapeAll() }

// MetaClearMisses forgets which files found no match, so they are tried
// again; it returns how many there were.
func (a *AppAPI) MetaClearMisses() (int, error) { return a.meta().store.ClearFailures() }

// MetaScrapeStatus reports the queue's progress.
func (a *AppAPI) MetaScrapeStatus() scrape.Status { return a.meta().sc.Status() }

// MetaScrapeStop drops the queued files and cancels those running.
func (a *AppAPI) MetaScrapeStop() { a.meta().sc.Stop() }

// MetaRetryFailed queues again the files that failed on a source error.
func (a *AppAPI) MetaRetryFailed() int { return a.meta().sc.RetryFailed() }
