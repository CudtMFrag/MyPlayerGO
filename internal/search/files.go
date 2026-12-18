// Package search keeps the index of file and folder names that the app's
// search looks through: every folder listing the app has seen (browsing,
// the library scan) and a polite background crawl of the folders the user
// added to the home page or pinned. It is kept in memory and persisted
// compactly in the portable data folder.
package search

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Entry is one child of a listed folder.
type Entry struct {
	Path string // the path as the source lists it
	Dir  bool
	Size int64
	Mod  int64 // unix seconds or ms, as the source reports it
}

// MarshalJSON writes an entry compactly: [path, dir, size, mod].
func (e Entry) MarshalJSON() ([]byte, error) {
	d := 0
	if e.Dir {
		d = 1
	}
	return json.Marshal([]any{e.Path, d, e.Size, e.Mod})
}

// UnmarshalJSON reads the compact form.
func (e *Entry) UnmarshalJSON(b []byte) error {
	var raw []json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil || len(raw) < 1 {
		return err
	}
	_ = json.Unmarshal(raw[0], &e.Path)
	if len(raw) > 1 {
		var d int
		_ = json.Unmarshal(raw[1], &d)
		e.Dir = d == 1
	}
	if len(raw) > 2 {
		_ = json.Unmarshal(raw[2], &e.Size)
	}
	if len(raw) > 3 {
		_ = json.Unmarshal(raw[3], &e.Mod)
	}
	return nil
}

type source struct {
	Dirs    map[string][]Entry `json:"dirs"`
	Crawled map[string]int64   `json:"crawled,omitempty"` // crawl root -> unix ms of its last full crawl
}

type fileData struct {
	Version int                `json:"version"`
	Sources map[string]*source `json:"sources"`
}

// Index is the name index; safe for concurrent use.
type Index struct {
	path string

	mu      sync.Mutex
	loaded  bool
	data    fileData
	version int64
	dirty   bool
	saveT   *time.Timer

	crawling bool

	// OnChange is called (outside the lock) after the index changed.
	OnChange func(version int64)
}

// Open returns the index persisted at path (read on first use).
func Open(path string) *Index {
	return &Index{path: path, version: time.Now().UnixMilli()}
}

func (x *Index) load() {
	if x.loaded {
		return
	}
	x.loaded = true
	x.data = fileData{Version: 1, Sources: map[string]*source{}}
	if b, err := os.ReadFile(x.path); err == nil {
		var d fileData
		if json.Unmarshal(b, &d) == nil && d.Sources != nil {
			x.data.Sources = d.Sources
		}
	}
	for _, s := range x.data.Sources {
		if s.Dirs == nil {
			s.Dirs = map[string][]Entry{}
		}
		if s.Crawled == nil {
			s.Crawled = map[string]int64{}
		}
	}
}

func (x *Index) src(id string) *source {
	s := x.data.Sources[id]
	if s == nil {
		s = &source{Dirs: map[string][]Entry{}, Crawled: map[string]int64{}}
		x.data.Sources[id] = s
	}
	return s
}

func normDir(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	if p == "" {
		return "/"
	}
	if len(p) > 1 {
		p = strings.TrimRight(p, "/")
	}
	return p
}

// Record replaces what is known of one folder's children. Folders that
// disappeared take what was known under them along.
func (x *Index) Record(srcID, dir string, entries []Entry) {
	dir = normDir(dir)
	x.mu.Lock()
	x.load()
	s := x.src(srcID)
	old := s.Dirs[dir]
	changed := len(old) != len(entries)
	if !changed {
		for i := range old {
			if old[i] != entries[i] {
				changed = true
				break
			}
		}
	}
	if !changed {
		x.mu.Unlock()
		return
	}
	keep := map[string]bool{}
	for _, e := range entries {
		if e.Dir {
			keep[normDir(e.Path)] = true
		}
	}
	for _, e := range old {
		if e.Dir && !keep[normDir(e.Path)] {
			dropUnder(s, normDir(e.Path))
		}
	}
	if len(entries) == 0 {
		delete(s.Dirs, dir)
	} else {
		cp := make([]Entry, len(entries))
		copy(cp, entries)
		s.Dirs[dir] = cp
	}
	v := x.touch()
	x.mu.Unlock()
	x.notify(v)
}

func dropUnder(s *source, dir string) {
	prefix := dir + "/"
	for k := range s.Dirs {
		if k == dir || strings.HasPrefix(k, prefix) {
			delete(s.Dirs, k)
		}
	}
}

// touch marks a change; callers hold the lock.
func (x *Index) touch() int64 {
	x.version++
	x.dirty = true
	if x.saveT == nil {
		x.saveT = time.AfterFunc(10*time.Second, func() { _ = x.Save() })
	}
	return x.version
}

func (x *Index) notify(v int64) {
	if x.OnChange != nil {
		x.OnChange(v)
	}
}

// Forget drops sources that no longer exist (keep says which stay).
func (x *Index) Forget(keep func(srcID string) bool) {
	x.mu.Lock()
	x.load()
	gone := false
	for id := range x.data.Sources {
		if !keep(id) {
			delete(x.data.Sources, id)
			gone = true
		}
	}
	var v int64
	if gone {
		v = x.touch()
	}
	x.mu.Unlock()
	if gone {
		x.notify(v)
	}
}

// Clear empties the index (the user's 清空索引, or indexing turned off).
func (x *Index) Clear() {
	x.mu.Lock()
	x.load()
	x.data.Sources = map[string]*source{}
	v := x.touch()
	x.mu.Unlock()
	x.notify(v)
}

// Version is the index's current version (changes with every change).
func (x *Index) Version() int64 {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.version
}

// Snapshot is the index for the search: the sources and one row per entry.
type Snapshot struct {
	Version int64    `json:"version"`
	Sources []string `json:"sources"`
	// Rows: [source index, path, dir (0/1), size, mod].
	Rows [][]any `json:"rows"`
}

// Snapshot lists every entry of the sources keep allows.
func (x *Index) Snapshot(keep func(srcID string) bool) Snapshot {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.load()
	out := Snapshot{Version: x.version, Sources: []string{}, Rows: [][]any{}}
	ids := make([]string, 0, len(x.data.Sources))
	for id := range x.data.Sources {
		if keep == nil || keep(id) {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	seen := map[string]bool{}
	for i, id := range ids {
		out.Sources = append(out.Sources, id)
		s := x.data.Sources[id]
		dirs := make([]string, 0, len(s.Dirs))
		for d := range s.Dirs {
			dirs = append(dirs, d)
		}
		sort.Strings(dirs)
		for _, d := range dirs {
			for _, e := range s.Dirs[d] {
				k := id + "\x00" + e.Path
				if seen[k] {
					continue
				}
				seen[k] = true
				dir := 0
				if e.Dir {
					dir = 1
				}
				out.Rows = append(out.Rows, []any{i, e.Path, dir, e.Size, e.Mod})
			}
		}
	}
	return out
}

// Count is how many entries the index holds.
func (x *Index) Count() int {
	x.mu.Lock()
	defer x.mu.Unlock()
	x.load()
	n := 0
	for _, s := range x.data.Sources {
		for _, es := range s.Dirs {
			n += len(es)
		}
	}
	return n
}

// Save writes the index if it changed.
func (x *Index) Save() error {
	x.mu.Lock()
	if x.saveT != nil {
		x.saveT.Stop()
		x.saveT = nil
	}
	if !x.dirty || !x.loaded {
		x.mu.Unlock()
		return nil
	}
	b, err := json.Marshal(&x.data)
	x.dirty = false
	x.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(x.path), 0o755); err != nil {
		return err
	}
	tmp := x.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, x.path)
}

/* ---------- Crawling ---------- */

// Root is a folder to crawl: a library folder or a pinned folder.
type Root struct {
	Src  string
	Path string
	// List lists one folder of the source.
	List func(path string) ([]Entry, error)
	// Delay is the pause between two listings (politeness to a NAS).
	Delay time.Duration
}

// Crawl limits.
const (
	maxDepth        = 10
	maxDirsPerRoot  = 4000
	maxFilesPerRoot = 40000
)

// skipName reports folders never worth crawling (system, recycle bins,
// Synology/QNAP thumbnails, disc structure).
func skipName(name string) bool {
	if name == "" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "@") || strings.HasPrefix(name, "#") || strings.HasPrefix(name, "$") {
		return true
	}
	switch strings.ToLower(name) {
	case "system volume information", "lost+found", "bdmv", "certificate", "video_ts", "audio_ts", "extrafanart", "metadata":
		return true
	}
	return false
}

func baseName(p string) string {
	p = strings.TrimRight(strings.ReplaceAll(p, `\`, "/"), "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

// Crawling reports whether a crawl runs.
func (x *Index) Crawling() bool {
	x.mu.Lock()
	defer x.mu.Unlock()
	return x.crawling
}

// Crawl walks the roots one folder at a time (one crawl at a time; roots
// crawled within maxAge are skipped), recording every listing. It returns
// at once if a crawl runs already.
func (x *Index) Crawl(ctx context.Context, roots []Root, maxAge time.Duration) {
	x.mu.Lock()
	x.load()
	if x.crawling {
		x.mu.Unlock()
		return
	}
	x.crawling = true
	x.mu.Unlock()
	defer func() {
		x.mu.Lock()
		x.crawling = false
		x.mu.Unlock()
		_ = x.Save()
	}()
	for _, r := range roots {
		if ctx.Err() != nil {
			return
		}
		root := normDir(r.Path)
		x.mu.Lock()
		last := x.src(r.Src).Crawled[root]
		x.mu.Unlock()
		if last > 0 && time.Since(time.UnixMilli(last)) < maxAge {
			continue
		}
		if x.crawlRoot(ctx, r, root) {
			x.mu.Lock()
			x.src(r.Src).Crawled[root] = time.Now().UnixMilli()
			x.touch()
			x.mu.Unlock()
			_ = x.Save()
		}
	}
}

// crawlRoot walks one root breadth-first; false when it was interrupted
// or the root could not be listed.
// Paused, when set, holds the crawl while it reports true (a film plays:
// its stream gets the share's bandwidth).
var Paused func() bool

func (x *Index) crawlRoot(ctx context.Context, r Root, root string) bool {
	type node struct {
		path  string
		depth int
	}
	queue := []node{{root, 0}}
	dirs, files := 0, 0
	for len(queue) > 0 {
		if ctx.Err() != nil {
			return false
		}
		for Paused != nil && Paused() {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(3 * time.Second):
			}
		}
		n := queue[0]
		queue = queue[1:]
		entries, err := r.List(n.path)
		if err != nil {
			if n.depth == 0 {
				return false
			}
			continue
		}
		x.Record(r.Src, n.path, entries)
		dirs++
		for _, e := range entries {
			if e.Dir {
				if n.depth < maxDepth && !skipName(baseName(e.Path)) {
					queue = append(queue, node{e.Path, n.depth + 1})
				}
			} else {
				files++
			}
		}
		if dirs >= maxDirsPerRoot || files >= maxFilesPerRoot {
			return true
		}
		if r.Delay > 0 && len(queue) > 0 {
			select {
			case <-ctx.Done():
				return false
			case <-time.After(r.Delay):
			}
		}
	}
	return true
}
