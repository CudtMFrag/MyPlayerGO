// Package subfind looks for a film's subtitles online (在线字幕): in 迅雷's
// library, which needs no key but has no published documentation either
// (an answer that isn't what is expected is an error, not a crash), and,
// with the user's own key, on 射手网(伪) and OpenSubtitles (sources.go).
package subfind

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
)

// Endpoint is the search address (tests point it at their own server).
var Endpoint = "https://api-shoulei-ssl.xunlei.com/oracle/subtitle"

var client = &http.Client{Timeout: 20 * time.Second}

// ErrNotSubtitle: what was downloaded is no text subtitle.
var ErrNotSubtitle = errors.New("not a subtitle file")

// Result is one subtitle found.
type Result struct {
	ID     string `json:"id"`
	Source string `json:"source"`
	Name   string `json:"name"`
	Ext    string `json:"ext"`
	// Lang is "zh-Hans", "zh-Hant", "en", or "" when it isn't said.
	Lang string `json:"lang"`
	// DurationSec is when its last line ends, 0 unknown.
	DurationSec float64 `json:"durationSec"`
	// Best: its length and episode fit the film.
	Best bool `json:"best"`

	// Score sorts the results of several sources together.
	Score float64 `json:"score"`

	get func(ctx context.Context) (data []byte, ext string, err error)
}

// Film is what the subtitle is for.
type Film struct {
	File            string // the file's name
	Season, Episode int
	DurationSec     float64
}

var exts = map[string]bool{"srt": true, "ass": true, "ssa": true, "vtt": true}

func searchXunlei(ctx context.Context, q string) ([]Result, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, Endpoint+"?name="+url.QueryEscape(q), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, bare(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var out struct {
		Code int `json:"code"`
		Data []struct {
			GCID      string   `json:"gcid"`
			URL       string   `json:"url"`
			Ext       string   `json:"ext"`
			Name      string   `json:"name"`
			Duration  float64  `json:"duration"` // ms
			Languages []string `json:"languages"`
		} `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out); err != nil {
		return nil, errors.New("unexpected answer")
	}
	if out.Code != 0 {
		return nil, fmt.Errorf("code %d", out.Code)
	}
	seen := map[string]bool{}
	list := []Result{}
	for _, d := range out.Data {
		ext := strings.ToLower(strings.TrimPrefix(d.Ext, "."))
		if !exts[ext] || d.GCID == "" || seen[d.GCID] || !strings.HasPrefix(d.URL, "http") {
			continue
		}
		seen[d.GCID] = true
		r := Result{ID: d.GCID, Name: strings.TrimSpace(d.Name), Ext: ext, DurationSec: math.Round(d.Duration / 1000)}
		r.Lang = langOf(d.Languages, r.Name)
		if r.DurationSec == 0 {
			r.Score = -15 // the service couldn't read it: often a broken file
		}
		r.get = func(ctx context.Context) ([]byte, string, error) {
			b, err := download(ctx, d.URL)
			return b, ext, err
		}
		list = append(list, r)
	}
	return list, nil
}

func langOf(says []string, name string) string {
	s := strings.Join(says, " ")
	n := strings.ToLower(name)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(n, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("cht", "big5", "繁体", "繁體", "zh-hant", "zh-tw"):
		return "zh-Hant"
	case strings.Contains(s, "简"), has("chs", "简体", "简中", "zh-hans", "zh-cn"):
		return "zh-Hans"
	case strings.Contains(s, "繁"):
		return "zh-Hant"
	case strings.Contains(s, "英"):
		return "en"
	}
	return ""
}

var reRange = regexp.MustCompile(`(?i)E(?:P)?(\d{1,4})\s*[-~]\s*E?(?:P)?(\d{1,4})\b`)

// inRange: name is of several episodes (S01E01-E12), n among them.
func inRange(name string, n int) bool {
	m := reRange.FindStringSubmatch(name)
	if m == nil {
		return false
	}
	a, _ := strconv.Atoi(m[1])
	b, _ := strconv.Atoi(m[2])
	return a < b && a <= n && n <= b
}

// rank scores r for f; false when it is another episode's.
func rank(r *Result, f Film) bool {
	fits := true
	if f.Episode > 0 {
		g := scrape.ParseName(r.Name + ".mkv")
		switch {
		case inRange(r.Name, f.Episode) && (g.Season == 0 || f.Season == 0 || g.Season == f.Season):
			r.Score += 20 // a pack it is in
			fits = false
		case g.Episode > 0 && (g.Episode != f.Episode || g.Season > 0 && f.Season > 0 && g.Season != f.Season):
			return false
		case g.Episode == f.Episode:
			r.Score += 40
		default:
			fits = false // it doesn't say
		}
	}
	// The last line comes some minutes before the film's end at most, and
	// never long after it: a different cut or another part is far off.
	if f.DurationSec > 0 && r.DurationSec > 0 {
		off := f.DurationSec - r.DurationSec
		switch {
		case off >= -5 && off <= math.Max(120, f.DurationSec*0.08):
			r.Score += 30
		case off < -60 || off > f.DurationSec*0.35:
			r.Score -= 30
			fits = false
		default:
			fits = false
		}
	} else {
		fits = false
	}
	r.Score += 30 * overlap(f.File, r.Name)
	switch r.Lang {
	case "zh-Hans":
		r.Score += 6
	case "zh-Hant":
		r.Score += 4
	}
	r.Best = fits
	return true
}

// overlap is the part of a's words (release group, source, cut) b has too.
func overlap(a, b string) float64 {
	words := func(s string) map[string]bool {
		m := map[string]bool{}
		for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
			if len(w) > 1 {
				m[w] = true
			}
		}
		return m
	}
	wa, wb := words(a), words(b)
	if len(wa) == 0 {
		return 0
	}
	n := 0
	for w := range wa {
		if wb[w] {
			n++
		}
	}
	return float64(n) / float64(len(wa))
}

const maxSub = 16 << 20

// Fetch downloads r and makes sure it is a text subtitle; the result has
// the kind of file it turned out to be.
func Fetch(ctx context.Context, r Result) (Result, []byte, error) {
	if r.get == nil {
		return r, nil, ErrNotSubtitle
	}
	b, ext, err := r.get(ctx)
	if err != nil {
		return r, nil, err
	}
	if !exts[ext] || !isSubtitle(b) {
		return r, nil, ErrNotSubtitle
	}
	r.Ext = ext
	return r, b, nil
}

func download(ctx context.Context, addr string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, addr, nil)
	if err != nil {
		return nil, ErrNotSubtitle
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, bare(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxSub+1))
	if err != nil {
		return nil, bare(err)
	}
	if len(b) > maxSub {
		return nil, ErrNotSubtitle
	}
	return b, nil
}

// isSubtitle finds a cue in b, whatever its encoding (UTF-16's zero bytes
// are skipped; the marks looked for are plain ASCII).
func isSubtitle(b []byte) bool {
	b = bytes.ReplaceAll(b, []byte{0}, nil)
	return bytes.Contains(b, []byte("-->")) || bytes.Contains(b, []byte("Dialogue:"))
}

// bare is err without the address asked.
func bare(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
