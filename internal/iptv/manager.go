package iptv

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Source is a playlist the user added.
type Source struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// URL is an http(s) address or a local file path.
	URL string `json:"url"`
	// EpgURL is the guide the user entered; empty = the playlist's own.
	EpgURL    string `json:"epgUrl,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
	// RefreshHours: reload the playlist when older (0 = 24 h; -1 = never by itself).
	RefreshHours int    `json:"refreshHours,omitempty"`
	UpdatedAt    int64  `json:"updatedAt,omitempty"`
	EpgUpdatedAt int64  `json:"epgUpdatedAt,omitempty"`
	ChannelCount int    `json:"channelCount"`
	GroupCount   int    `json:"groupCount"`
	EpgChannels  int    `json:"epgChannels"`
	LastError    string `json:"lastError,omitempty"`
	EpgError     string `json:"epgError,omitempty"`
	// PlaylistEpg is the guide the playlist's header named.
	PlaylistEpg string `json:"playlistEpg,omitempty"`
}

// State is what the user keeps: sources, favourites, recent channels.
type State struct {
	Sources   []Source `json:"sources"`
	Favorites []string `json:"favorites"`
	// Recent channel IDs, newest first (the first is the last watched).
	Recent []string `json:"recent"`
}

// ChannelView is a channel with what is on.
type ChannelView struct {
	Channel
	Now  *Programme `json:"now,omitempty"`
	Next *Programme `json:"next,omitempty"`
}

// Manager owns the IPTV data under dir.
type Manager struct {
	dir string

	mu        sync.Mutex
	state     State
	playlists map[string]Playlist // by source ID
	guides    map[string]Guide    // by source ID
	busy      map[string]bool     // sources being refreshed
	// tried: when RefreshStale last started a source's reload (playlist
	// and guide), so a failing one isn't retried on every page reload.
	tried map[string]time.Time
	// OnChange is told when sources, channels or guides change.
	OnChange func()

	// context of the channel being watched: the list it was picked in, for
	// channel up/down.
	ctxGroup string
}

const (
	defaultRefresh = 24 * time.Hour
	epgRefresh     = 12 * time.Hour
	guideBack      = 2 * time.Hour
	guideAhead     = 24 * time.Hour
	maxRecent      = 30
	retryEvery     = 15 * time.Minute
)

// NewManager loads the saved state and caches from dir.
func NewManager(dir string) *Manager {
	m := &Manager{dir: dir, playlists: map[string]Playlist{}, guides: map[string]Guide{}, busy: map[string]bool{}, tried: map[string]time.Time{}}
	_ = os.MkdirAll(dir, 0o755)
	if raw, err := os.ReadFile(m.statePath()); err == nil {
		_ = json.Unmarshal(raw, &m.state)
	}
	m.normalize()
	for _, s := range m.state.Sources {
		if pl, ok := readJSON[Playlist](m.cachePath(s.ID, "playlist")); ok {
			m.playlists[s.ID] = pl
		}
		if g, ok := readJSON[Guide](m.cachePath(s.ID, "guide")); ok {
			m.guides[s.ID] = g
		}
	}
	return m
}

func (m *Manager) normalize() {
	if m.state.Sources == nil {
		m.state.Sources = []Source{}
	}
	if m.state.Favorites == nil {
		m.state.Favorites = []string{}
	}
	if m.state.Recent == nil {
		m.state.Recent = []string{}
	}
}

func (m *Manager) statePath() string { return filepath.Join(m.dir, "iptv.json") }
func (m *Manager) cachePath(id, kind string) string {
	return filepath.Join(m.dir, id+"."+kind+".json")
}

func readJSON[T any](p string) (T, bool) {
	var v T
	raw, err := os.ReadFile(p)
	if err != nil {
		return v, false
	}
	if json.Unmarshal(raw, &v) != nil {
		return v, false
	}
	return v, true
}

func writeJSON(p string, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// saveLocked writes the state. m.mu held.
func (m *Manager) saveLocked() error {
	return writeJSON(m.statePath(), m.state)
}

func (m *Manager) changed() {
	if f := m.OnChange; f != nil {
		go f()
	}
}

// Snapshot returns a copy of the state.
func (m *Manager) Snapshot() State {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := State{
		Sources:   append([]Source{}, m.state.Sources...),
		Favorites: append([]string{}, m.state.Favorites...),
		Recent:    append([]string{}, m.state.Recent...),
	}
	return st
}

// Busy reports the sources being refreshed.
func (m *Manager) Busy() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []string{}
	for id, b := range m.busy {
		if b {
			out = append(out, id)
		}
	}
	return out
}

// SaveSource adds a source (empty ID) or edits one, then loads it. The
// error is the playlist's; an edited source that fails to load is kept
// (with its error) so the user can fix it, a new one is dropped.
func (m *Manager) SaveSource(ctx context.Context, s Source) (Source, error) {
	s.Name = strings.TrimSpace(s.Name)
	s.URL = strings.Trim(strings.TrimSpace(s.URL), `"`)
	s.EpgURL = strings.TrimSpace(s.EpgURL)
	s.UserAgent = strings.TrimSpace(s.UserAgent)
	if s.URL == "" {
		return s, errors.New("empty playlist address")
	}
	m.mu.Lock()
	isNew := s.ID == ""
	if isNew {
		s.ID = "tv-" + strconv.FormatInt(time.Now().UnixMilli(), 36)
		m.state.Sources = append(m.state.Sources, s)
	} else {
		found := false
		for i := range m.state.Sources {
			if m.state.Sources[i].ID == s.ID {
				old := m.state.Sources[i]
				s.UpdatedAt, s.EpgUpdatedAt = old.UpdatedAt, old.EpgUpdatedAt
				s.ChannelCount, s.GroupCount, s.EpgChannels = old.ChannelCount, old.GroupCount, old.EpgChannels
				s.PlaylistEpg = old.PlaylistEpg
				m.state.Sources[i] = s
				found = true
			}
		}
		if !found {
			m.mu.Unlock()
			return s, errors.New("source not found")
		}
	}
	if s.Name == "" {
		s.Name = defaultName(s.URL)
		m.setSourceLocked(s)
	}
	_ = m.saveLocked()
	m.mu.Unlock()
	m.changed()
	// The playlist is what the form waits for; the guide (often a big
	// download) follows in the background.
	err := m.Refresh(ctx, s.ID, false)
	if err != nil && isNew {
		// A new playlist that doesn't load isn't kept: the form stays open
		// with the error.
		_ = m.RemoveSource(s.ID)
		return s, err
	}
	out, _ := m.source(s.ID)
	if err == nil {
		go func() { _ = m.refreshGuide(context.Background(), out) }()
	}
	return out, err
}

// ExportState is what a config export carries: the sources as the user
// entered them (no load status), the favourites and the recent channels.
func (m *Manager) ExportState() State {
	st := m.Snapshot()
	for i, s := range st.Sources {
		st.Sources[i] = Source{ID: s.ID, Name: s.Name, URL: s.URL, EpgURL: s.EpgURL, UserAgent: s.UserAgent, RefreshHours: s.RefreshHours}
	}
	return st
}

// validID: a source ID names cache files, so an imported one must be plain.
func validID(id string) bool {
	if id == "" || len(id) > 64 {
		return false
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}

// ImportState replaces the sources, favourites and recent channels (a
// config import). A source that is already here with the same address
// keeps its cached playlist and guide; the others load in the background.
func (m *Manager) ImportState(in State) {
	m.mu.Lock()
	old := map[string]Source{}
	for _, s := range m.state.Sources {
		old[s.ID] = s
	}
	keep := []Source{}
	seen := map[string]bool{}
	var load []string
	for i, s := range in.Sources {
		s.URL = strings.Trim(strings.TrimSpace(s.URL), `"`)
		if s.URL == "" {
			continue
		}
		if !validID(s.ID) || seen[s.ID] {
			s.ID = "tv-" + strconv.FormatInt(time.Now().UnixMilli(), 36) + "-" + strconv.Itoa(i)
		}
		seen[s.ID] = true
		clean := Source{ID: s.ID, Name: strings.TrimSpace(s.Name), URL: s.URL, EpgURL: strings.TrimSpace(s.EpgURL), UserAgent: strings.TrimSpace(s.UserAgent), RefreshHours: s.RefreshHours}
		if clean.Name == "" {
			clean.Name = defaultName(clean.URL)
		}
		if o, ok := old[s.ID]; ok && o.URL == clean.URL && o.UserAgent == clean.UserAgent {
			clean.UpdatedAt, clean.EpgUpdatedAt = o.UpdatedAt, o.EpgUpdatedAt
			clean.ChannelCount, clean.GroupCount, clean.EpgChannels = o.ChannelCount, o.GroupCount, o.EpgChannels
			clean.PlaylistEpg = o.PlaylistEpg
			if clean.EpgURL != o.EpgURL {
				clean.EpgUpdatedAt = 0
			}
		} else {
			delete(m.playlists, s.ID)
			delete(m.guides, s.ID)
			load = append(load, s.ID)
		}
		delete(m.tried, s.ID)
		keep = append(keep, clean)
	}
	var drop []string
	for id := range old {
		if !seen[id] {
			drop = append(drop, id)
			delete(m.playlists, id)
			delete(m.guides, id)
		}
	}
	m.state = State{Sources: keep, Favorites: in.Favorites, Recent: in.Recent}
	m.normalize()
	_ = m.saveLocked()
	m.mu.Unlock()
	for _, id := range append(drop, load...) {
		_ = os.Remove(m.cachePath(id, "playlist"))
		_ = os.Remove(m.cachePath(id, "guide"))
	}
	m.changed()
	for _, id := range load {
		go func(id string) { _ = m.Refresh(context.Background(), id, true) }(id)
	}
}

func defaultName(u string) string {
	if !isRemote(u) {
		b := filepath.Base(strings.TrimPrefix(u, "file:///"))
		return strings.TrimSuffix(b, filepath.Ext(b))
	}
	n := nameFromURL(u)
	if n == "" || strings.Contains(n, "/") || strings.HasPrefix(n, "http") {
		return "IPTV"
	}
	return n
}

func isRemote(u string) bool {
	low := strings.ToLower(u)
	return strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://")
}

func (m *Manager) setSourceLocked(s Source) {
	for i := range m.state.Sources {
		if m.state.Sources[i].ID == s.ID {
			m.state.Sources[i] = s
		}
	}
}

func (m *Manager) source(id string) (Source, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.state.Sources {
		if s.ID == id {
			return s, true
		}
	}
	return Source{}, false
}

// RemoveSource deletes a source, its caches and its channels' favourites.
func (m *Manager) RemoveSource(id string) error {
	m.mu.Lock()
	out := m.state.Sources[:0]
	for _, s := range m.state.Sources {
		if s.ID != id {
			out = append(out, s)
		}
	}
	m.state.Sources = out
	gone := map[string]bool{}
	for _, c := range m.playlists[id].Channels {
		gone[c.ID] = true
	}
	m.state.Favorites = filterOut(m.state.Favorites, gone)
	m.state.Recent = filterOut(m.state.Recent, gone)
	delete(m.playlists, id)
	delete(m.guides, id)
	err := m.saveLocked()
	m.mu.Unlock()
	_ = os.Remove(m.cachePath(id, "playlist"))
	_ = os.Remove(m.cachePath(id, "guide"))
	m.changed()
	return err
}

func filterOut(list []string, gone map[string]bool) []string {
	out := []string{}
	for _, x := range list {
		if !gone[x] {
			out = append(out, x)
		}
	}
	return out
}

// RefreshStale reloads, in the background, the playlists and guides older
// than their refresh time.
func (m *Manager) RefreshStale() {
	now := time.Now()
	for _, s := range m.Snapshot().Sources {
		every := defaultRefresh
		if s.RefreshHours > 0 {
			every = time.Duration(s.RefreshHours) * time.Hour
		}
		plStale := s.RefreshHours >= 0 && now.Sub(time.UnixMilli(s.UpdatedAt)) > every
		m.mu.Lock()
		_, havePl := m.playlists[s.ID]
		g, haveG := m.guides[s.ID]
		m.mu.Unlock()
		// The guide is also stale when its window is running out.
		epgStale := m.epgURLOf(s) != "" && (!haveG || now.Sub(time.UnixMilli(s.EpgUpdatedAt)) > epgRefresh || g.To-now.UnixMilli() < int64(6*time.Hour/time.Millisecond))
		if !(plStale || !havePl || epgStale) {
			continue
		}
		// At most one automatic attempt per source every 15 minutes.
		m.mu.Lock()
		recent := now.Sub(m.tried[s.ID]) < retryEvery
		if !recent {
			m.tried[s.ID] = now
		}
		m.mu.Unlock()
		if recent {
			continue
		}
		if plStale || !havePl {
			go func(id string) { _ = m.Refresh(context.Background(), id, true) }(s.ID)
		} else if epgStale {
			go func(s Source) { _ = m.refreshGuide(context.Background(), s) }(s)
		}
	}
}

func (m *Manager) epgURLOf(s Source) string {
	return firstNonEmpty(s.EpgURL, s.PlaylistEpg)
}

// Refresh reloads a source's playlist (and with guide, its guide). id ""
// refreshes all.
func (m *Manager) Refresh(ctx context.Context, id string, guide bool) error {
	if id == "" {
		var errs []error
		for _, s := range m.Snapshot().Sources {
			if err := m.Refresh(ctx, s.ID, guide); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", s.Name, err))
			}
		}
		return errors.Join(errs...)
	}
	s, ok := m.source(id)
	if !ok {
		return errors.New("source not found")
	}
	m.mu.Lock()
	if m.busy[id] {
		m.mu.Unlock()
		return nil
	}
	m.busy[id] = true
	m.mu.Unlock()
	m.changed()
	defer func() {
		m.mu.Lock()
		delete(m.busy, id)
		m.mu.Unlock()
		m.changed()
	}()

	var pl Playlist
	var err error
	var cur Source
	for {
		pl, err = m.fetchPlaylist(ctx, s)
		m.mu.Lock()
		cur, ok = m.sourceLocked(id)
		if !ok {
			m.mu.Unlock()
			return nil // removed meanwhile
		}
		if cur.URL == s.URL && cur.UserAgent == s.UserAgent {
			break
		}
		// Edited while this ran (its refresh found this one busy): what was
		// fetched is the old address's, so fetch the new one instead.
		s = cur
		m.mu.Unlock()
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	if err != nil {
		cur.LastError = err.Error()
		m.setSourceLocked(cur)
		_ = m.saveLocked()
		m.mu.Unlock()
		return err
	}
	cur.LastError = ""
	cur.UpdatedAt = time.Now().UnixMilli()
	cur.ChannelCount = len(pl.Channels)
	cur.GroupCount = countGroups(pl.Channels)
	cur.PlaylistEpg = strings.Join(pl.EpgURLs, ",")
	m.playlists[id] = pl
	m.setSourceLocked(cur)
	_ = m.saveLocked()
	// Written under the lock: a source removed meanwhile must not get its
	// cache back after the removal deleted it.
	_ = writeJSON(m.cachePath(id, "playlist"), pl)
	m.mu.Unlock()
	m.changed()
	if guide {
		_ = m.refreshGuide(ctx, cur)
	}
	return nil
}

func (m *Manager) sourceLocked(id string) (Source, bool) {
	for _, s := range m.state.Sources {
		if s.ID == id {
			return s, true
		}
	}
	return Source{}, false
}

func countGroups(chs []Channel) int {
	g := map[string]bool{}
	for _, c := range chs {
		for _, x := range GroupsOf(c.Group) {
			g[x] = true
		}
	}
	return len(g)
}

// GroupsOf splits a group-title into its groups: playlists such as
// iptv-org's list several, separated by ";" ("News;Science"). A channel
// without one is in the "" group.
func GroupsOf(group string) []string {
	var out []string
	for _, g := range strings.Split(group, ";") {
		if g = strings.TrimSpace(g); g != "" && !containsStr(out, g) {
			out = append(out, g)
		}
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

var httpClient = &http.Client{Timeout: 90 * time.Second}

// DefaultUserAgent is sent when the source names none.
const DefaultUserAgent = "MyPlayerGO/0.1 (IPTV)"

// open reads an http(s) address or a local file.
func open(ctx context.Context, src, ua string) (io.ReadCloser, error) {
	low := strings.ToLower(src)
	if strings.HasPrefix(low, "http://") || strings.HasPrefix(low, "https://") {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", firstNonEmpty(ua, DefaultUserAgent))
		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode/100 != 2 {
			resp.Body.Close()
			return nil, fmt.Errorf("HTTP %s", resp.Status)
		}
		return resp.Body, nil
	}
	p := strings.TrimPrefix(src, "file:///")
	return os.Open(p)
}

func (m *Manager) fetchPlaylist(ctx context.Context, s Source) (Playlist, error) {
	rc, err := open(ctx, s.URL, s.UserAgent)
	if err != nil {
		return Playlist{}, err
	}
	defer rc.Close()
	// 64 MB is far beyond any real playlist; it guards against a stream URL
	// entered as a playlist.
	pl, err := ParseM3U(io.LimitReader(rc, 64<<20), s.ID)
	if err != nil {
		return pl, err
	}
	if len(pl.Channels) == 0 {
		return pl, errors.New("no channels in playlist")
	}
	if s.UserAgent != "" {
		for i := range pl.Channels {
			if pl.Channels[i].UserAgent == "" {
				pl.Channels[i].UserAgent = s.UserAgent
			}
		}
	}
	return pl, nil
}

func (m *Manager) refreshGuide(ctx context.Context, s Source) error {
	urls := strings.Split(m.epgURLOf(s), ",")
	m.mu.Lock()
	pl := m.playlists[s.ID]
	m.mu.Unlock()
	if len(pl.Channels) == 0 {
		return nil
	}
	want := WantFor(pl.Channels)
	now := time.Now()
	merged := Guide{Programmes: map[string][]Programme{}, From: now.Add(-guideBack).UnixMilli(), To: now.Add(guideAhead).UnixMilli()}
	var lastErr error
	tried := false
	for _, u := range urls {
		u = strings.TrimSpace(u)
		if u == "" {
			continue
		}
		tried = true
		g, err := m.fetchGuide(ctx, u, s.UserAgent, want, now)
		if err != nil {
			lastErr = err
			continue
		}
		for k, v := range g.Programmes {
			if _, ok := merged.Programmes[k]; !ok {
				merged.Programmes[k] = v
			}
		}
	}
	if !tried {
		return nil
	}
	m.mu.Lock()
	cur, ok := m.sourceLocked(s.ID)
	if !ok {
		m.mu.Unlock()
		return nil
	}
	if len(merged.Programmes) == 0 && lastErr != nil {
		cur.EpgError = lastErr.Error()
		m.setSourceLocked(cur)
		_ = m.saveLocked()
		m.mu.Unlock()
		m.changed()
		return lastErr
	}
	cur.EpgError = ""
	cur.EpgUpdatedAt = now.UnixMilli()
	cur.EpgChannels = len(merged.Programmes)
	m.guides[s.ID] = merged
	m.setSourceLocked(cur)
	_ = m.saveLocked()
	m.mu.Unlock()
	// A guide can be large: written outside the lock, and taken back if the
	// source was removed meanwhile.
	_ = writeJSON(m.cachePath(s.ID, "guide"), merged)
	m.mu.Lock()
	if _, ok := m.sourceLocked(s.ID); !ok {
		_ = os.Remove(m.cachePath(s.ID, "guide"))
	}
	m.mu.Unlock()
	m.changed()
	return nil
}

func (m *Manager) fetchGuide(ctx context.Context, u, ua string, want GuideWant, now time.Time) (Guide, error) {
	rc, err := open(ctx, u, ua)
	if err != nil {
		return Guide{}, err
	}
	defer rc.Close()
	return ParseXMLTV(rc, want, now.Add(-guideBack), now.Add(guideAhead))
}

// guideFor finds a channel's programmes. m.mu held.
func (m *Manager) guideForLocked(c Channel) []Programme {
	g, ok := m.guides[c.SourceID]
	if !ok {
		return nil
	}
	if c.TvgID != "" {
		low := strings.ToLower(c.TvgID)
		if list, ok := g.Programmes["id:"+low]; ok {
			return list
		}
		if base, _, ok := strings.Cut(low, "@"); ok {
			if list, ok := g.Programmes["id:"+base]; ok {
				return list
			}
		}
	}
	if n := normName(firstNonEmpty(c.TvgName, c.Name)); n != "" {
		return g.Programmes["nm:"+n]
	}
	return nil
}

// Channels lists every source's channels, in source order, with what is on.
func (m *Manager) Channels() []ChannelView {
	m.mu.Lock()
	defer m.mu.Unlock()
	at := time.Now().UnixMilli()
	out := []ChannelView{}
	for _, s := range m.state.Sources {
		for _, c := range m.playlists[s.ID].Channels {
			v := ChannelView{Channel: c}
			v.Now, v.Next = NowNext(m.guideForLocked(c), at)
			out = append(out, v)
		}
	}
	return out
}

// Channel finds a channel by ID.
func (m *Manager) Channel(id string) (Channel, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.channelLocked(id)
}

func (m *Manager) channelLocked(id string) (Channel, bool) {
	for _, s := range m.state.Sources {
		for _, c := range m.playlists[s.ID].Channels {
			if c.ID == id {
				return c, true
			}
		}
	}
	return Channel{}, false
}

// View finds a channel by ID, with what is on.
func (m *Manager) View(id string) (ChannelView, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.channelLocked(id)
	if !ok {
		return ChannelView{}, false
	}
	v := ChannelView{Channel: c}
	v.Now, v.Next = NowNext(m.guideForLocked(c), time.Now().UnixMilli())
	return v, true
}

// Guide returns a channel's programmes from `from` on (at most n).
func (m *Manager) Guide(id string, from int64, n int) []Programme {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.channelLocked(id)
	if !ok {
		return []Programme{}
	}
	out := []Programme{}
	for _, p := range m.guideForLocked(c) {
		if p.Stop <= from {
			continue
		}
		out = append(out, p)
		if n > 0 && len(out) >= n {
			break
		}
	}
	return out
}

// SetFavorite adds or removes a favourite channel.
func (m *Manager) SetFavorite(id string, on bool) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := []string{}
	for _, x := range m.state.Favorites {
		if x != id {
			list = append(list, x)
		}
	}
	if on {
		list = append(list, id)
	}
	m.state.Favorites = list
	return append([]string{}, list...), m.saveLocked()
}

// KeepContext, as MarkWatched's group, keeps the list channel up/down
// steps through (a switch made in the player).
const KeepContext = "\x00keep"

// MarkWatched puts a channel first in the recent list and remembers the
// list it was picked in (for channel up/down).
func (m *Manager) MarkWatched(id, group string) {
	m.mu.Lock()
	rec := []string{id}
	for _, x := range m.state.Recent {
		if x != id && len(rec) < maxRecent {
			rec = append(rec, x)
		}
	}
	m.state.Recent = rec
	if group != KeepContext {
		m.ctxGroup = group
	}
	_ = m.saveLocked()
	m.mu.Unlock()
	m.changed()
}

// Context lists the channels channel up/down steps through: the list the
// current channel was picked in ("" all, "fav:" favourites, "recent:",
// "grp:<source>\x00<group>" one group of a source).
func (m *Manager) Context() []Channel {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := []Channel{}
	for _, s := range m.state.Sources {
		all = append(all, m.playlists[s.ID].Channels...)
	}
	byID := func(ids []string) []Channel {
		out := []Channel{}
		for _, id := range ids {
			for _, c := range all {
				if c.ID == id {
					out = append(out, c)
					break
				}
			}
		}
		return out
	}
	switch {
	case m.ctxGroup == "fav:":
		if l := byID(m.state.Favorites); len(l) > 0 {
			return l
		}
	case m.ctxGroup == "recent:":
		if l := byID(m.state.Recent); len(l) > 0 {
			return l
		}
	case strings.HasPrefix(m.ctxGroup, "grp:"):
		src, grp, _ := strings.Cut(strings.TrimPrefix(m.ctxGroup, "grp:"), "\x00")
		out := []Channel{}
		for _, c := range all {
			if (src == "" || c.SourceID == src) && containsStr(GroupsOf(c.Group), grp) {
				out = append(out, c)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return all
}

// ContextViews is Context with what is on.
func (m *Manager) ContextViews() []ChannelView {
	list := m.Context()
	m.mu.Lock()
	defer m.mu.Unlock()
	at := time.Now().UnixMilli()
	out := make([]ChannelView, 0, len(list))
	for _, c := range list {
		v := ChannelView{Channel: c}
		v.Now, v.Next = NowNext(m.guideForLocked(c), at)
		out = append(out, v)
	}
	return out
}

// Adjacent finds the channel dir steps (±1) from id in the current list.
func (m *Manager) Adjacent(id string, dir int) (Channel, bool) {
	list := m.Context()
	if len(list) == 0 {
		return Channel{}, false
	}
	idx := -1
	for i, c := range list {
		if c.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return list[0], true
	}
	n := len(list)
	return list[((idx+dir)%n+n)%n], true
}

// ByNumber finds the channel with a number in the current list (else in all).
func (m *Manager) ByNumber(n int) (Channel, bool) {
	for _, c := range m.Context() {
		if c.Number == n {
			return c, true
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, s := range m.state.Sources {
		for _, c := range m.playlists[s.ID].Channels {
			if c.Number == n {
				return c, true
			}
		}
	}
	return Channel{}, false
}
