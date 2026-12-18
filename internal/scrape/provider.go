package scrape

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
)

// BuiltinTMDBKey is a TMDB key compiled in with
// -ldflags "-X github.com/WhiteBr1ck/MyPlayerGO/internal/scrape.BuiltinTMDBKey=...".
// It is used when the user has not entered a key of their own.
var BuiltinTMDBKey string

// DefaultProviders is every source, in the default order.
var DefaultProviders = []string{"tmdb", "bangumi", "tvmaze", "itunes"}

// userAgent identifies the app to the keyless APIs (Bangumi requires one).
const userAgent = "MyPlayerGO/0.10 (https://github.com/myplayergo)"

// Pacing per source: TVmaze allows 20 requests per 10s, the iTunes Search
// API about 20 per minute; Bangumi publishes no limit, so stay polite.
var providerGaps = map[string]time.Duration{
	"bangumi": 250 * time.Millisecond,
	"tvmaze":  500 * time.Millisecond,
	"itunes":  3 * time.Second,
}

// provider is one metadata source. IDs are the source's own integers;
// Source+Kind+ID identifies an item.
type provider interface {
	id() string
	// honorsYear reports whether search narrows by year (else the year only scores).
	honorsYear() bool
	// search lists candidates; kind "" means whatever the source has.
	search(ctx context.Context, kind, query string, year int) ([]*cand, error)
	// details returns show-level metadata with artwork cached in the store.
	details(ctx context.Context, kind string, id int) (Meta, error)
	// episode describes one episode of a series; errNotFound when unknown.
	episode(ctx context.Context, id, season, episode int) (epInfo, error)
}

type epInfo struct {
	Title, Overview, Still string // Still: cached image file name
	RuntimeMin             int
}

// ProviderInfo describes a source for the settings page. The key itself
// is never part of it.
type ProviderInfo struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Desc       string `json:"desc"`       // what it is good for
	NeedsKey   bool   `json:"needsKey"`   // only TMDB
	Ready      bool   `json:"ready"`      // usable now (TMDB: a user or built-in key exists)
	BuiltinKey bool   `json:"builtinKey"` // a TMDB key is compiled in
}

var providerInfo = []ProviderInfo{
	{ID: "tmdb", NeedsKey: true},
	{ID: "bangumi"},
	{ID: "tvmaze"},
	{ID: "itunes"},
}

// Providers lists every known source and whether it can be used now.
func (sc *Scraper) Providers() []ProviderInfo {
	c := sc.config()
	out := make([]ProviderInfo, len(providerInfo))
	for i, p := range providerInfo {
		p.Name = i18n.T("scrape.provider." + p.ID + ".name")
		p.Desc = i18n.T("scrape.provider." + p.ID + ".desc")
		p.Ready = !p.NeedsKey || c.TMDBKey != ""
		p.BuiltinKey = p.ID == "tmdb" && strings.TrimSpace(BuiltinTMDBKey) != ""
		out[i] = p
	}
	return out
}

// HasBuiltinKey reports whether a TMDB key was compiled in.
func HasBuiltinKey() bool { return strings.TrimSpace(BuiltinTMDBKey) != "" }

// provider builds source id for config c; TMDB without a key is ErrNoKey.
func (sc *Scraper) provider(c Config, id string) (provider, error) {
	hc := c.Client
	if hc == nil {
		hc = sc.hc
	}
	switch id {
	case "", "tmdb":
		if c.TMDBKey == "" {
			return nil, ErrNoKey
		}
		return &tmdb{cfg: c, hc: hc, st: sc.store}, nil
	case "bangumi":
		return &bangumi{base: c.BangumiBase, hc: hc, st: sc.store, lim: sc.limiter(id)}, nil
	case "tvmaze":
		return &tvmaze{base: c.TVmazeBase, hc: hc, st: sc.store, lim: sc.limiter(id)}, nil
	case "itunes":
		return &itunes{base: c.ITunesBase, hc: hc, st: sc.store, lim: sc.limiter(id), memo: &sc.memo}, nil
	}
	return nil, errors.New(i18n.T("scrape.err.unknownSource", id))
}

// sources returns the enabled, usable providers in configured order.
func (sc *Scraper) sources(c Config) ([]provider, error) {
	var out []provider
	noKey := false
	for _, id := range c.Providers {
		p, err := sc.provider(c, id)
		switch {
		case errors.Is(err, ErrNoKey):
			noKey = true
		case err == nil:
			out = append(out, p)
		}
	}
	if len(out) == 0 {
		if noKey {
			return nil, ErrNoKey
		}
		return nil, ErrNoProvider
	}
	return out, nil
}

// normProviders lowercases and dedupes ids; nil means DefaultProviders.
func normProviders(ids []string) []string {
	if ids == nil {
		ids = DefaultProviders
	}
	var out []string
	for _, id := range ids {
		id = strings.ToLower(strings.TrimSpace(id))
		if id != "" && !slices.Contains(out, id) {
			out = append(out, id)
		}
	}
	return out
}

// order is the order to try sources for a file: Bangumi moves before
// TVmaze and iTunes for anime-looking and CJK names, and after them for
// Latin-titled ones. TMDB keeps its configured place.
func order(ids []string, g Guess, fileName string) []string {
	bi := slices.Index(ids, "bangumi")
	if bi < 0 {
		return ids
	}
	rest := slices.Delete(slices.Clone(ids), bi, bi+1)
	western := func(id string) bool { return id == "tvmaze" || id == "itunes" }
	at := bi
	if looksAnime(fileName) || hasCJK(g.Title+g.AltTitle) {
		for i, id := range rest {
			if western(id) {
				at = min(at, i)
				break
			}
		}
	} else {
		for i, id := range rest {
			if western(id) {
				at = max(at, i+1)
			}
		}
	}
	return slices.Insert(rest, at, "bangumi")
}

var reGroupLead = regexp.MustCompile(`^\s*\[[^\]]+\]`)

// looksAnime: a fansub group up front ("[Group] ..."), an absolute
// episode number (" - 01 "), or Japanese kana.
func looksAnime(fileName string) bool {
	name := fileName
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if reGroupLead.MatchString(name) || reAnimeEp.MatchString(name) {
		return true
	}
	for _, r := range name {
		if r >= 0x3041 && r <= 0x30FF && r != 0x30FB { // kana, not the "・" separator
			return true
		}
	}
	return false
}

// limiter spaces requests to one host at least gap apart.
type limiter struct {
	mu   sync.Mutex
	gap  time.Duration
	next time.Time
}

func (l *limiter) wait(ctx context.Context) error {
	if l == nil {
		return ctx.Err()
	}
	l.mu.Lock()
	now := time.Now()
	t := l.next
	if t.Before(now) {
		t = now
	}
	l.next = t.Add(l.gap)
	l.mu.Unlock()
	d := time.Until(t)
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (sc *Scraper) limiter(id string) *limiter {
	sc.mu.Lock()
	defer sc.mu.Unlock()
	l, ok := sc.limits[id]
	if !ok {
		l = &limiter{gap: providerGaps[id]}
		sc.limits[id] = l
	}
	return l
}

// getJSON requests u from a keyless API (POST with a JSON body when body
// is not nil), paced by lim, and decodes the reply into out. One 429 (or
// iTunes' 403 throttle) is retried after a pause.
func getJSON(ctx context.Context, hc *http.Client, lim *limiter, name, u string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return err
		}
	}
	for attempt := 0; ; attempt++ {
		if err := lim.wait(ctx); err != nil {
			return err
		}
		method := http.MethodGet
		var rd io.Reader
		if payload != nil {
			method, rd = http.MethodPost, bytes.NewReader(payload)
		}
		req, err := http.NewRequestWithContext(ctx, method, u, rd)
		if err != nil {
			return errors.New(i18n.T("scrape.err.badUrl", name))
		}
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", userAgent)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		resp, err := hc.Do(req)
		if err != nil {
			return netError(ctx, name, err)
		}
		code := resp.StatusCode
		if code == http.StatusOK {
			err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(out)
			resp.Body.Close()
			if err != nil {
				return errors.New(i18n.T("scrape.err.badData", name))
			}
			return nil
		}
		retryAfter := resp.Header.Get("Retry-After")
		resp.Body.Close()
		switch {
		case code == http.StatusNotFound:
			return errNotFound
		case code == http.StatusTooManyRequests || code == http.StatusForbidden && name == "iTunes":
			if attempt > 0 {
				return errors.New(i18n.T("scrape.err.rateLimited", name))
			}
			wait := 2 * time.Second
			if n, err := strconv.Atoi(retryAfter); err == nil && n > 0 {
				wait = min(time.Duration(n)*time.Second, 10*time.Second)
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
			continue
		}
		return fmt.Errorf("%s", i18n.T("scrape.err.httpStatus", name, code))
	}
}

// imgTask is one picture to cache: set receives its file name ("" on failure).
type imgTask struct {
	url, name string
	set       func(string)
}

// fetchImages caches the pictures, 4 at a time.
func fetchImages(ctx context.Context, hc *http.Client, st *Store, tasks []imgTask) {
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, 4)
	for _, t := range tasks {
		if t.url == "" {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(t imgTask) {
			defer wg.Done()
			defer func() { <-sem }()
			n := fetchImage(ctx, hc, st, t.url, t.name)
			mu.Lock()
			t.set(n)
			mu.Unlock()
		}(t)
	}
	wg.Wait()
}

// fetchImage caches u as name and returns name, "" on failure. The image
// host gets no credentials.
func fetchImage(ctx context.Context, hc *http.Client, st *Store, u, name string) string {
	if u == "" || !validImageName(name) {
		return ""
	}
	if st.hasImage(name) {
		return name
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := hc.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if err != nil || len(data) == 0 || st.writeImage(name, data) != nil {
		return ""
	}
	return name
}

// urlImageName is a cache name for a full image URL: sha1(url) + tag + extension.
func urlImageName(u, tag string) string {
	p := u
	if pu, err := url.Parse(u); err == nil {
		p = pu.Path
	}
	ext := strings.ToLower(path.Ext(p))
	switch ext {
	case ".jpg", ".jpeg", ".png", ".webp":
	default:
		ext = ".jpg"
	}
	h := sha1.Sum([]byte(u))
	return hex.EncodeToString(h[:10]) + "_" + tag + ext
}

func urlTask(u, tag string, set func(string)) imgTask {
	return imgTask{url: u, name: urlImageName(u, tag), set: set}
}

var (
	reTag    = regexp.MustCompile(`<[^>]*>`)
	reBlanks = regexp.MustCompile(`[ \t]+`)
	reBreaks = regexp.MustCompile(`\n{3,}`)
)

// plainText strips HTML tags and entities and tidies line breaks.
func plainText(s string) string {
	s = strings.NewReplacer("<br>", "\n", "<br/>", "\n", "<br />", "\n", "</p>", "\n\n").Replace(s)
	s = html.UnescapeString(reTag.ReplaceAllString(s, ""))
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = reBlanks.ReplaceAllString(s, " ")
	s = reBreaks.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

// zhGenres translates the English genre names of TVmaze and iTunes.
var zhGenres = map[string]string{
	"drama": "剧情", "comedy": "喜剧", "crime": "犯罪", "thriller": "惊悚", "action": "动作",
	"adventure": "冒险", "action & adventure": "动作冒险", "science-fiction": "科幻", "sci-fi": "科幻",
	"sci-fi & fantasy": "科幻奇幻", "science fiction": "科幻", "fantasy": "奇幻", "horror": "恐怖",
	"romance": "爱情", "mystery": "悬疑", "family": "家庭", "kids & family": "儿童家庭",
	"children": "儿童", "kids": "儿童", "anime": "动画", "animation": "动画", "documentary": "纪录",
	"war": "战争", "history": "历史", "music": "音乐", "musicals": "歌舞", "western": "西部",
	"sports": "体育", "medical": "医疗", "legal": "律政", "supernatural": "超自然",
	"espionage": "谍战", "food": "美食", "travel": "旅行", "nature": "自然", "reality": "真人秀",
	"reality tv": "真人秀", "independent": "独立", "classics": "经典", "foreign": "外语",
	"special interest": "专题", "stand-up comedy": "脱口秀", "teens": "青春", "nonfiction": "纪实",
	"holiday": "节日", "short films": "短片",
}

func zhGenre(g string) string {
	if z, ok := zhGenres[strings.ToLower(strings.TrimSpace(g))]; ok {
		return z
	}
	return g
}
