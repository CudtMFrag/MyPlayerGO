package scrape

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Store is the on-disk metadata cache: dir/index.json maps keys to item
// files in dir/items/, and dir/img/ holds downloaded artwork. Show-level
// details are cached in items/ too, per source, kind and id.
type Store struct {
	dir string

	mu      sync.Mutex
	loaded  bool
	idx     storeIndex
	items   map[string]Meta // memo of item files read
	details map[string]Meta
	// flagsKnown: every index entry carries its Locked / Custom flags.
	flagsKnown bool
}

type storeIndex struct {
	Version  int                   `json:"version"`
	Items    map[string]indexEntry `json:"items"`
	Failures map[string]int64      `json:"failures,omitempty"` // key -> unix ms of the last failed match
}

type indexEntry struct {
	File      string `json:"file"`
	Source    string `json:"source,omitempty"`
	Kind      string `json:"kind,omitempty"`
	ID        int    `json:"id,omitempty"`
	FetchedAt int64  `json:"fetchedAt,omitempty"`
	// Locked / Custom copy the item's flags (the user's own choices), so
	// they can be listed without reading every item file; index version 2.
	Locked bool `json:"locked,omitempty"`
	Custom bool `json:"custom,omitempty"`
}

// NewStore opens (lazily) the cache in dir.
func NewStore(dir string) *Store {
	return &Store{dir: dir}
}

func (s *Store) itemsDir() string { return filepath.Join(s.dir, "items") }
func (s *Store) imgDir() string   { return filepath.Join(s.dir, "img") }

// load reads index.json once; a missing or broken index is an empty cache.
func (s *Store) load() {
	if s.loaded {
		return
	}
	s.loaded = true
	s.items = map[string]Meta{}
	s.details = map[string]Meta{}
	s.idx = storeIndex{}
	if b, err := os.ReadFile(filepath.Join(s.dir, "index.json")); err == nil {
		_ = json.Unmarshal(b, &s.idx)
	}
	s.flagsKnown = s.idx.Version >= 2
	s.idx.Version = 1
	if s.flagsKnown {
		s.idx.Version = 2
	}
	if s.idx.Items == nil {
		s.idx.Items = map[string]indexEntry{}
	}
	if s.idx.Failures == nil {
		s.idx.Failures = map[string]int64{}
	}
}

func (s *Store) saveIndex() error {
	b, err := json.Marshal(&s.idx)
	if err != nil {
		return err
	}
	return writeAtomic(filepath.Join(s.dir, "index.json"), b)
}

func itemFile(key string) string {
	h := sha1.Sum([]byte(key))
	return hex.EncodeToString(h[:]) + ".json"
}

// detailFile names a show's cached details; TMDB's keep their old names.
func detailFile(source, kind string, id int) string {
	if source == "" {
		source = "tmdb"
	}
	return source + "-" + kind + "-" + strconv.Itoa(id) + ".json"
}

// Get returns the cached metadata of key.
func (s *Store) Get(key string) (Meta, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	e, ok := s.idx.Items[key]
	if !ok {
		return Meta{}, false
	}
	if m, ok := s.items[key]; ok {
		return m, true
	}
	var m Meta
	b, err := os.ReadFile(filepath.Join(s.itemsDir(), e.File))
	if err != nil || json.Unmarshal(b, &m) != nil {
		return Meta{}, false
	}
	if m.Source == "" {
		m.Source = "tmdb" // cached before there were other sources
	}
	s.items[key] = m
	return m, true
}

// Put caches m under key and clears any remembered failure.
func (s *Store) Put(key string, m Meta) error {
	b, err := json.Marshal(&m)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	file := itemFile(key)
	if err := writeAtomic(filepath.Join(s.itemsDir(), file), b); err != nil {
		return err
	}
	s.idx.Items[key] = indexEntry{File: file, Source: m.Source, Kind: m.Kind, ID: m.ID, FetchedAt: m.FetchedAt, Locked: m.Locked, Custom: m.Custom}
	delete(s.idx.Failures, key)
	s.items[key] = m
	return s.saveIndex()
}

// Forget drops key's metadata and failure record (artwork stays; it may be shared).
func (s *Store) Forget(key string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	e, had := s.idx.Items[key]
	_, failed := s.idx.Failures[key]
	if !had && !failed {
		return nil
	}
	delete(s.idx.Items, key)
	delete(s.idx.Failures, key)
	delete(s.items, key)
	if had {
		if err := os.Remove(filepath.Join(s.itemsDir(), e.File)); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return s.saveIndex()
}

// ImagePath is the full path of a cached image, or "" for an invalid name.
func (s *Store) ImagePath(name string) string {
	if !validImageName(name) {
		return ""
	}
	return filepath.Join(s.imgDir(), name)
}

func validImageName(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.ContainsAny(name, `/\:`) &&
		!strings.HasPrefix(name, ".")
}

// Size totals the cache's files.
func (s *Store) Size() (bytes int64, files int) {
	for _, p := range []string{filepath.Join(s.dir, "index.json"), s.itemsDir(), s.imgDir()} {
		_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			if info, err := d.Info(); err == nil {
				bytes += info.Size()
				files++
			}
			return nil
		})
	}
	return bytes, files
}

// Clear deletes everything cached.
func (s *Store) Clear() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var first error
	for _, p := range []string{filepath.Join(s.dir, "index.json"), s.itemsDir(), s.imgDir()} {
		if err := os.RemoveAll(p); err != nil && first == nil {
			first = err
		}
	}
	if tmp, _ := filepath.Glob(filepath.Join(s.dir, ".tmp-*")); tmp != nil {
		for _, p := range tmp {
			_ = os.Remove(p)
		}
	}
	s.loaded = false
	s.load()
	return first
}

// failedSince returns when key last failed to match, 0 if never.
func (s *Store) failedSince(key string) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	return s.idx.Failures[key]
}

func (s *Store) markFailed(key string, nowMs int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	s.idx.Failures[key] = nowMs
	return s.saveIndex()
}

// getDetail returns cached show-level details fetched at or after notBefore (unix ms).
func (s *Store) getDetail(source, kind string, id int, notBefore int64) (Meta, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	f := detailFile(source, kind, id)
	m, ok := s.details[f]
	if !ok {
		b, err := os.ReadFile(filepath.Join(s.itemsDir(), f))
		if err != nil || json.Unmarshal(b, &m) != nil {
			return Meta{}, false
		}
		if m.Source == "" {
			m.Source = "tmdb"
		}
		s.details[f] = m
	}
	if m.FetchedAt < notBefore {
		return Meta{}, false
	}
	return m, true
}

func (s *Store) putDetail(m Meta) error {
	b, err := json.Marshal(&m)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	f := detailFile(m.Source, m.Kind, m.ID)
	if err := writeAtomic(filepath.Join(s.itemsDir(), f), b); err != nil {
		return err
	}
	s.details[f] = m
	return nil
}

func (s *Store) hasImage(name string) bool {
	fi, err := os.Stat(filepath.Join(s.imgDir(), name))
	return err == nil && fi.Size() > 0
}

func (s *Store) writeImage(name string, data []byte) error {
	return writeAtomic(filepath.Join(s.imgDir(), name), data)
}

// writeAtomic writes via a temp file in the same directory and a rename.
func writeAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// Corrections returns the matches the user made: chosen by hand (Locked) or
// written by them (Custom). The first call on an index of version 1 reads
// every item file once to learn the flags.
func (s *Store) Corrections() map[string]Meta {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	if !s.flagsKnown {
		for k, e := range s.idx.Items {
			var m Meta
			if b, err := os.ReadFile(filepath.Join(s.itemsDir(), e.File)); err == nil && json.Unmarshal(b, &m) == nil {
				e.Locked, e.Custom = m.Locked, m.Custom
				s.idx.Items[k] = e
			}
		}
		s.flagsKnown = true
		s.idx.Version = 2
		_ = s.saveIndex()
	}
	out := map[string]Meta{}
	for k, e := range s.idx.Items {
		if !e.Locked && !e.Custom {
			continue
		}
		m, ok := s.items[k]
		if !ok {
			b, err := os.ReadFile(filepath.Join(s.itemsDir(), e.File))
			if err != nil || json.Unmarshal(b, &m) != nil {
				continue
			}
			if m.Source == "" {
				m.Source = "tmdb"
			}
			s.items[k] = m
		}
		out[k] = m
	}
	return out
}

// Keys lists every key the cache knows: matched files and remembered failures.
func (s *Store) Keys() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	out := make([]string, 0, len(s.idx.Items)+len(s.idx.Failures))
	for k := range s.idx.Items {
		out = append(out, k)
	}
	for k := range s.idx.Failures {
		if _, ok := s.idx.Items[k]; !ok {
			out = append(out, k)
		}
	}
	return out
}

// Failures lists the keys of files that found no match (and none since).
func (s *Store) Failures() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	out := make([]string, 0, len(s.idx.Failures))
	for k := range s.idx.Failures {
		if _, ok := s.idx.Items[k]; !ok {
			out = append(out, k)
		}
	}
	return out
}

// ClearFailures forgets every remembered failed match, so those files are tried again.
func (s *Store) ClearFailures() (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	n := len(s.idx.Failures)
	if n == 0 {
		return 0, nil
	}
	clear(s.idx.Failures)
	return n, s.saveIndex()
}

// ImportImage copies a picture (a local file's bytes) into the image
// cache under a content-derived name and returns that name.
func (s *Store) ImportImage(data []byte, ext string) (string, error) {
	switch ext = strings.ToLower(ext); ext {
	case ".jpg", ".png", ".webp", ".gif":
	case ".jpeg":
		ext = ".jpg"
	default:
		ext = ".jpg"
	}
	h := sha1.Sum(data)
	name := hex.EncodeToString(h[:10]) + "_user" + ext
	if s.hasImage(name) {
		return name, nil
	}
	return name, s.writeImage(name, data)
}
