// Package danmaku reads 弹幕 (comments that fly over the picture) from a
// server the user names, one that speaks 弹弹play's API as danmu_api
// (huangxd-/danmu_api) does, and from Bilibili's XML files.
package danmaku

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Comment is one line: Mode 1 flies from right to left, 4 stands at the
// bottom, 5 at the top.
type Comment struct {
	T float64 `json:"t"` // seconds
	M int     `json:"m"`
	C int     `json:"c"` // 0xRRGGBB
	S string  `json:"s"`
}

// Anime is a title found.
type Anime struct {
	ID       int64  `json:"id"`
	Bangumi  string `json:"bangumi"` // what Episodes asks for
	Title    string `json:"title"`
	Type     string `json:"type"`
	Episodes int    `json:"episodes"`
}

// Episode is one of a title's.
type Episode struct {
	ID     int64  `json:"id"`
	Title  string `json:"title"`
	Number string `json:"number"`
}

// Match is what the server thinks a file is.
type Match struct {
	AnimeID   int64
	EpisodeID int64
	Anime     string
	Episode   string
	Shift     float64
}

// Errors the user can do something about.
var (
	ErrBusy     = errors.New("too many requests")
	ErrNotFound = errors.New("not found")
	ErrToken    = errors.New("refused")
	ErrAnswer   = errors.New("unexpected answer")
)

// Client talks to one server.
type Client struct {
	Base string // as the user typed it, a token in the path included
	HTTP *http.Client
}

var httpClient = &http.Client{Timeout: 60 * time.Second} // the server asks the platforms while we wait

// CleanServer makes a typed address usable ("" when it isn't one).
func CleanServer(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	u.RawQuery, u.Fragment = "", ""
	p := strings.TrimRight(u.Path, "/")
	p = strings.TrimSuffix(p, "/api/v2")
	u.Path, u.RawPath = strings.TrimRight(p, "/"), ""
	return u.String()
}

func (c Client) do(ctx context.Context, method, path string, body any) ([]byte, error) {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, CleanServer(c.Base)+"/api/v2"+path, rd)
	if err != nil {
		return nil, bare(err)
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	hc := c.HTTP
	if hc == nil {
		hc = httpClient
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, bare(err)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, ErrBusy
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNotFound
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return nil, ErrToken
	case resp.StatusCode >= 400:
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	case err != nil:
		return nil, bare(err)
	}
	return b, nil
}

// bare is err without the address, which can hold the user's token.
func bare(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}

func (c Client) get(ctx context.Context, path string, out any) error {
	b, err := c.do(ctx, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	if json.Unmarshal(b, out) != nil {
		return ErrAnswer
	}
	return nil
}

// Search finds titles.
func (c Client) Search(ctx context.Context, keyword string) ([]Anime, error) {
	var r struct {
		Animes *[]struct {
			AnimeID   json.Number `json:"animeId"`
			BangumiID any         `json:"bangumiId"`
			Title     string      `json:"animeTitle"`
			Type      string      `json:"typeDescription"`
			Count     int         `json:"episodeCount"`
		} `json:"animes"`
	}
	if err := c.get(ctx, "/search/anime?keyword="+url.QueryEscape(keyword), &r); err != nil {
		return nil, err
	}
	if r.Animes == nil {
		return nil, ErrAnswer
	}
	out := []Anime{}
	for _, a := range *r.Animes {
		id, _ := a.AnimeID.Int64()
		b := ""
		switch v := a.BangumiID.(type) {
		case string:
			b = v
		case float64:
			b = strconv.FormatFloat(v, 'f', -1, 64)
		}
		if b == "" {
			b = a.AnimeID.String()
		}
		out = append(out, Anime{ID: id, Bangumi: b, Title: a.Title, Type: a.Type, Episodes: a.Count})
	}
	return out, nil
}

// EpisodesOf lists a title's episodes (bangumi: Anime.Bangumi).
func (c Client) EpisodesOf(ctx context.Context, bangumi string) ([]Episode, error) {
	var r struct {
		Bangumi *struct {
			Episodes []struct {
				ID     json.Number `json:"episodeId"`
				Title  string      `json:"episodeTitle"`
				Number any         `json:"episodeNumber"`
			} `json:"episodes"`
		} `json:"bangumi"`
	}
	if err := c.get(ctx, "/bangumi/"+url.PathEscape(bangumi), &r); err != nil {
		return nil, err
	}
	if r.Bangumi == nil {
		return nil, ErrNotFound
	}
	out := []Episode{}
	for _, e := range r.Bangumi.Episodes {
		id, _ := e.ID.Int64()
		if id == 0 {
			continue
		}
		n := ""
		if e.Number != nil {
			n = fmt.Sprint(e.Number)
		}
		out = append(out, Episode{ID: id, Title: e.Title, Number: n})
	}
	return out, nil
}

// MatchFile asks what a file is (nil: the server doesn't know).
func (c Client) MatchFile(ctx context.Context, name string, durationSec float64) (*Match, error) {
	b, err := c.do(ctx, http.MethodPost, "/match", map[string]any{
		"fileName": name, "fileHash": "00000000000000000000000000000000", "fileSize": 0,
		"videoDuration": int(math.Round(durationSec)), "matchMode": "fileNameOnly",
	})
	if err != nil {
		return nil, err
	}
	var r struct {
		IsMatched bool `json:"isMatched"`
		Matches   []struct {
			EpisodeID json.Number `json:"episodeId"`
			AnimeID   json.Number `json:"animeId"`
			Anime     string      `json:"animeTitle"`
			Episode   string      `json:"episodeTitle"`
			Shift     float64     `json:"shift"`
		} `json:"matches"`
	}
	if json.Unmarshal(b, &r) != nil {
		return nil, ErrAnswer
	}
	// Several guesses and no match: the user picks, a wrong film's
	// comments are worse than none.
	if !r.IsMatched || len(r.Matches) == 0 {
		return nil, nil
	}
	m := r.Matches[0]
	ep, _ := m.EpisodeID.Int64()
	an, _ := m.AnimeID.Int64()
	if ep == 0 {
		return nil, nil
	}
	return &Match{AnimeID: an, EpisodeID: ep, Anime: m.Anime, Episode: m.Episode, Shift: m.Shift}, nil
}

// Comments reads an episode's comments, sorted by time.
func (c Client) Comments(ctx context.Context, episodeID int64) ([]Comment, error) {
	b, err := c.do(ctx, http.MethodGet, fmt.Sprintf("/comment/%d?withRelated=true&format=json", episodeID), nil)
	if err != nil {
		return nil, err
	}
	if t := bytes.TrimSpace(b); len(t) > 0 && t[0] == '<' {
		return ParseXML(b)
	}
	var r struct {
		Comments *[]struct {
			P string `json:"p"`
			M string `json:"m"`
		} `json:"comments"`
	}
	if json.Unmarshal(b, &r) != nil || r.Comments == nil {
		return nil, ErrAnswer
	}
	out := make([]Comment, 0, len(*r.Comments))
	for _, x := range *r.Comments {
		if d, ok := parse(x.P, x.M); ok {
			out = append(out, d)
		}
	}
	return tidy(out), nil
}

// parse reads "time,mode,color,user" (弹弹play) or Bilibili's
// "time,mode,size,color,sent,pool,user,id".
func parse(p, text string) (Comment, bool) {
	f := strings.Split(p, ",")
	text = strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, text))
	if len(f) < 3 || text == "" {
		return Comment{}, false
	}
	t, err := strconv.ParseFloat(strings.TrimSpace(f[0]), 64)
	if err != nil || math.IsNaN(t) || math.IsInf(t, 0) || t < 0 {
		return Comment{}, false
	}
	mode, _ := strconv.Atoi(strings.TrimSpace(f[1]))
	switch mode {
	case 4, 5:
	case 1, 2, 3, 6:
		mode = 1
	default:
		return Comment{}, false // 7-9: scripted ones
	}
	at := 2
	if len(f) >= 8 {
		at = 3
	}
	col, err := strconv.ParseInt(strings.TrimSpace(f[at]), 10, 64)
	if err != nil || col < 0 || col > 0xFFFFFF {
		col = 0xFFFFFF
	}
	if r := []rune(text); len(r) > 100 {
		text = string(r[:100])
	}
	return Comment{T: math.Round(t*100) / 100, M: mode, C: int(col), S: text}, true
}

func tidy(l []Comment) []Comment {
	sort.SliceStable(l, func(i, j int) bool { return l[i].T < l[j].T })
	return l
}

var badXML = regexp.MustCompile("[\x00-\x08\x0b\x0c\x0e-\x1f]")

// ParseXML reads Bilibili's XML (<d p="…">text</d>).
func ParseXML(b []byte) ([]Comment, error) {
	b = badXML.ReplaceAll(b, nil) // often there, never valid
	dec := xml.NewDecoder(bytes.NewReader(b))
	dec.Strict = false
	out := []Comment{}
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			if len(out) > 0 {
				break // a cut-off file: what there is
			}
			return nil, ErrAnswer
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "d" {
			continue
		}
		var d struct {
			P string `xml:"p,attr"`
			S string `xml:",chardata"`
		}
		if dec.DecodeElement(&d, &se) != nil {
			continue
		}
		if c, ok := parse(d.P, d.S); ok {
			out = append(out, c)
		}
	}
	return tidy(out), nil
}

var (
	reNumTitle = regexp.MustCompile(`(?i)(?:第\s*0*(\d{1,4})\s*[集话話回期]|\bE(?:P)?\s*0*(\d{1,4})\b)`)
	reSource   = regexp.MustCompile(`【[^】]*】`) // where it comes from
	reOnlyNum  = regexp.MustCompile(`^\D{0,3}0*(\d{1,4})\D{0,3}$`)
)

// PickEpisode finds an episode by its title, else by its number; nil when
// neither is there. A title with one episode (a film) needs no number.
func PickEpisode(l []Episode, title string, number int) *Episode {
	if title != "" {
		for i := range l {
			if l[i].Title == title {
				return &l[i]
			}
		}
	}
	if number > 0 {
		for i := range l {
			if n := EpisodeNumber(l[i]); n == number {
				return &l[i]
			}
		}
		return nil
	}
	if len(l) == 1 {
		return &l[0]
	}
	return nil
}

// EpisodeNumber is an episode's number: what its title says, else what the
// server numbered it (0: none).
func EpisodeNumber(e Episode) int {
	title := strings.TrimSpace(reSource.ReplaceAllString(e.Title, ""))
	for _, re := range []*regexp.Regexp{reNumTitle, reOnlyNum} {
		if m := re.FindStringSubmatch(title); m != nil {
			for _, g := range m[1:] {
				if g != "" {
					n, _ := strconv.Atoi(g)
					return n
				}
			}
		}
	}
	n, _ := strconv.Atoi(e.Number)
	return n
}
