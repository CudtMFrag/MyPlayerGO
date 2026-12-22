package subfind

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/scrape"
)

// The sources. The last two need the user's own key.
// Sources is every source, in the order shown.
var Sources = []string{Xunlei, Assrt, OpenSub}

// NeedsKey: the source works only with a key of the user's.
func NeedsKey(source string) bool { return source != Xunlei }

const (
	Xunlei  = "xunlei"
	Assrt   = "assrt"         // 射手网(伪), https://assrt.net/api/doc
	OpenSub = "opensubtitles" // https://opensubtitles.com
)

// The services' addresses (tests point them at their own servers).
var (
	AssrtAPI   = "https://api.assrt.net"
	OpenSubAPI = "https://api.opensubtitles.com/api/v1"
)

var (
	ErrNoKey = errors.New("no key")
	ErrKey   = errors.New("key refused")
	ErrQuota = errors.New("limit reached")
	ErrShort = errors.New("query too short")
)

// Query is what to look for: Text as people type it ("片名 S01E02"), and
// the bare Title and Year for a source that takes them apart ("" and 0
// when the user typed the text).
type Query struct {
	Text  string
	Title string
	Year  int
}

// Search looks in source and sorts what it finds by how well it fits f.
func Search(ctx context.Context, source, key string, q Query, f Film) ([]Result, error) {
	var l []Result
	var err error
	switch {
	case source == Xunlei:
		l, err = searchXunlei(ctx, q.Text)
	case key == "":
		return nil, ErrNoKey
	case source == Assrt:
		l, err = searchAssrt(ctx, key, q.Text, f)
	case source == OpenSub:
		l, err = searchOpenSub(ctx, key, q, f)
	default:
		return nil, fmt.Errorf("unknown source %q", source)
	}
	if err != nil {
		return nil, err
	}
	out := []Result{}
	for _, r := range l {
		r.ID, r.Source = source+":"+r.ID, source
		if rank(&r, f) {
			out = append(out, r)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	return out, nil
}

/* ---------- 射手网(伪) ---------- */

type assrtSub struct {
	ID     int64  `json:"id"`
	Native string `json:"native_name"`
	Video  string `json:"videoname"`
	Type   string `json:"subtype"`
	Lang   struct {
		Desc string          `json:"desc"`
		List map[string]bool `json:"langlist"`
	} `json:"lang"`
	URL      string `json:"url"`
	Filename string `json:"filename"`
	Files    []struct {
		URL  string `json:"url"`
		Name string `json:"f"`
	} `json:"filelist"`
}

func assrtGet(ctx context.Context, key, p string) ([]assrtSub, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, AssrtAPI+p, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+key)
	resp, err := client.Do(req)
	if err != nil {
		return nil, bare(err)
	}
	defer resp.Body.Close()
	var out struct {
		Status *int `json:"status"`
		Sub    struct {
			Subs json.RawMessage `json:"subs"`
		} `json:"sub"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&out) != nil || out.Status == nil {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	switch *out.Status {
	case 0:
	case 1, 20001:
		return nil, ErrKey
	case 101:
		return nil, ErrShort
	case 30900:
		return nil, ErrQuota
	case 20900:
		return nil, nil
	default:
		return nil, fmt.Errorf("code %d", *out.Status)
	}
	// With nothing found "subs" is an empty object, not a list.
	var l []assrtSub
	_ = json.Unmarshal(out.Sub.Subs, &l)
	return l, nil
}

func searchAssrt(ctx context.Context, key, q string, f Film) ([]Result, error) {
	l, err := assrtGet(ctx, key, "/v1/sub/search?no_muxer=1&cnt=15&q="+url.QueryEscape(q))
	if err != nil {
		return nil, err
	}
	var out []Result
	for _, s := range l {
		r := Result{ID: strconv.FormatInt(s.ID, 10), Name: strings.TrimSpace(s.Video)}
		if r.Name == "" {
			r.Name = strings.TrimSpace(s.Native)
		}
		t := strings.ToLower(s.Type)
		switch {
		case strings.Contains(t, "srt"):
			r.Ext = "srt"
		case strings.Contains(t, "ass"):
			r.Ext = "ass"
		case strings.Contains(t, "ssa"):
			r.Ext = "ssa"
		case strings.Contains(t, "vobsub"), strings.Contains(t, "sup"), strings.Contains(t, "pgs"):
			continue // pictures
		}
		switch {
		case s.Lang.List["langchs"], strings.Contains(s.Lang.Desc, "简"):
			r.Lang = "zh-Hans"
		case s.Lang.List["langcht"], strings.Contains(s.Lang.Desc, "繁"):
			r.Lang = "zh-Hant"
		case s.Lang.List["langeng"], strings.Contains(s.Lang.Desc, "英"):
			r.Lang = "en"
		}
		r.get = func(ctx context.Context) ([]byte, string, error) { return assrtFile(ctx, key, s.ID, f) }
		out = append(out, r)
	}
	return out, nil
}

// assrtFile downloads the file of a subtitle that suits the film: they
// often come as an archive of a whole season in several languages, whose
// files the site also gives one by one.
func assrtFile(ctx context.Context, key string, id int64, f Film) ([]byte, string, error) {
	l, err := assrtGet(ctx, key, "/v1/sub/detail?id="+strconv.FormatInt(id, 10))
	if err != nil {
		return nil, "", err
	}
	if len(l) == 0 {
		return nil, "", ErrNotSubtitle
	}
	best, score, ext := "", -1.0, ""
	try := func(name, addr string) {
		e := strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))
		if addr == "" || !exts[e] {
			return
		}
		r := Result{Name: strings.TrimSuffix(name, path.Ext(name))}
		if f.Episode > 0 {
			if g := scrape.ParseName(r.Name + ".mkv"); g.Episode > 0 && g.Episode != f.Episode {
				return
			}
		}
		r.Lang = langOf(nil, name)
		if !rank(&r, f) {
			return
		}
		if s := r.Score + 100; s > score {
			best, score, ext = addr, s, e
		}
	}
	for _, x := range l[0].Files {
		try(x.Name, x.URL)
	}
	if best == "" {
		try(l[0].Filename, l[0].URL)
	}
	if best == "" {
		return nil, "", ErrNotSubtitle
	}
	b, err := download(ctx, best)
	return b, ext, err
}

/* ---------- OpenSubtitles ---------- */

func openSub(ctx context.Context, key, method, p string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, OpenSubAPI+p, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Api-Key", key)
	req.Header.Set("User-Agent", "MyPlayerGO v"+buildinfo.Version)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		return bare(err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusUnauthorized, http.StatusForbidden:
		return ErrKey
	case http.StatusTooManyRequests, http.StatusNotAcceptable: // 406: no downloads left today
		return ErrQuota
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out) != nil {
		return errors.New("unexpected answer")
	}
	return nil
}

func searchOpenSub(ctx context.Context, key string, q Query, f Film) ([]Result, error) {
	// The service redirects unless everything is lower case and in order
	// (url.Values.Encode sorts).
	v := url.Values{"languages": {"en,zh-cn,zh-tw"}}
	title := q.Title
	if title == "" {
		title = q.Text
	} else {
		if f.Episode > 0 {
			v.Set("season_number", strconv.Itoa(max(1, f.Season)))
			v.Set("episode_number", strconv.Itoa(f.Episode))
		} else if q.Year > 0 {
			v.Set("year", strconv.Itoa(q.Year))
		}
	}
	v.Set("query", strings.ToLower(title))
	var out struct {
		Data []struct {
			Attributes struct {
				Language string `json:"language"`
				Release  string `json:"release"`
				Files    []struct {
					ID   int64  `json:"file_id"`
					Name string `json:"file_name"`
				} `json:"files"`
			} `json:"attributes"`
		} `json:"data"`
	}
	if err := openSub(ctx, key, http.MethodGet, "/subtitles?"+v.Encode(), nil, &out); err != nil {
		return nil, err
	}
	var l []Result
	for _, d := range out.Data {
		a := d.Attributes
		if len(a.Files) != 1 { // none, or a film in several parts
			continue
		}
		id := a.Files[0].ID
		r := Result{ID: strconv.FormatInt(id, 10), Name: strings.TrimSpace(a.Release), Ext: "srt"}
		if r.Name == "" {
			r.Name = a.Files[0].Name
		}
		switch strings.ToLower(a.Language) {
		case "zh-cn":
			r.Lang = "zh-Hans"
		case "zh-tw":
			r.Lang = "zh-Hant"
		case "en":
			r.Lang = "en"
		}
		r.get = func(ctx context.Context) ([]byte, string, error) {
			var d struct {
				Link string `json:"link"`
			}
			if err := openSub(ctx, key, http.MethodPost, "/download", map[string]any{"file_id": id, "sub_format": "srt"}, &d); err != nil {
				return nil, "", err
			}
			b, err := download(ctx, d.Link)
			return b, "srt", err
		}
		l = append(l, r)
	}
	return l, nil
}
