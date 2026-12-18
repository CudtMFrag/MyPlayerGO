package scrape

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// bangumi reads Bangumi 番组计划 (api.bgm.tv): anime (type 2) and live-action
// drama and film (type 6), with Chinese names. No key; a User-Agent is required.
type bangumi struct {
	base string
	hc   *http.Client
	st   *Store
	lim  *limiter
}

func (b *bangumi) id() string       { return "bangumi" }
func (b *bangumi) honorsYear() bool { return false }

type bgmImages struct {
	Large  string `json:"large"`
	Common string `json:"common"`
	Medium string `json:"medium"`
	Small  string `json:"small"`
	Grid   string `json:"grid"`
}

type bgmSubject struct {
	ID       int       `json:"id"`
	Type     int       `json:"type"`
	Name     string    `json:"name"`
	NameCN   string    `json:"name_cn"`
	Summary  string    `json:"summary"`
	Date     string    `json:"date"`
	Platform string    `json:"platform"`
	Images   bgmImages `json:"images"`
	Rating   struct {
		Score float64 `json:"score"`
		Total int     `json:"total"`
	} `json:"rating"`
	MetaTags []string `json:"meta_tags"`
	Infobox  []struct {
		Key   string          `json:"key"`
		Value json.RawMessage `json:"value"`
	} `json:"infobox"`
}

// kind: theatrical anime (剧场版) and films (电影) are movies, the rest series.
func (s *bgmSubject) kind() string {
	switch s.Platform {
	case "剧场版", "电影":
		return "movie"
	}
	return "tv"
}

func (s *bgmSubject) title() string { return firstNonEmpty(strings.TrimSpace(s.NameCN), s.Name) }

// aliases are the infobox's 中文名 and 别名 values (romaji and English names live there).
func (s *bgmSubject) aliases() []string {
	var out []string
	for _, f := range s.Infobox {
		if f.Key != "别名" && f.Key != "中文名" {
			continue
		}
		var one string
		if json.Unmarshal(f.Value, &one) == nil {
			out = append(out, one)
			continue
		}
		var many []struct {
			V string `json:"v"`
		}
		if json.Unmarshal(f.Value, &many) == nil {
			for _, v := range many {
				out = append(out, v.V)
			}
		}
	}
	return out
}

// Meta tags that describe format or origin, not genre.
var bgmNotGenre = toSet(`TV WEB OVA OAD 剧场版 电影 短片 日本 中国 中国大陆 大陆 香港 台湾 美国 韩国 英国
	欧美 原创 漫画改 小说改 游戏改 轻小说改 日剧 华语剧 欧美剧 韩剧 国产 特摄`)

func (s *bgmSubject) genres() []string {
	var out []string
	for _, t := range s.MetaTags {
		if t != "" && !bgmNotGenre[t] && !hasDigit(t) {
			out = append(out, t)
		}
	}
	return out
}

func (b *bangumi) search(ctx context.Context, kind, query string, year int) ([]*cand, error) {
	body := map[string]any{
		"keyword": query,
		"filter":  map[string]any{"type": []int{2, 6}},
	}
	var res struct {
		Data []bgmSubject `json:"data"`
	}
	if err := getJSON(ctx, b.hc, b.lim, "Bangumi", strings.TrimRight(b.base, "/")+"/v0/search/subjects?limit=20", body, &res); err != nil {
		return nil, err
	}
	out := make([]*cand, 0, len(res.Data))
	for i := range res.Data {
		s := &res.Data[i]
		cd := &cand{popularity: float64(s.Rating.Total), firstFor: map[string]bool{}, aliases: s.aliases()}
		cd.Source, cd.ID, cd.Kind = "bangumi", s.ID, s.kind()
		cd.Title, cd.OriginalTitle, cd.Year = s.title(), s.Name, yearOf(s.Date)
		cd.Overview = plainText(s.Summary)
		cd.PosterURL = firstNonEmpty(s.Images.Small, s.Images.Common, s.Images.Large)
		out = append(out, cd)
	}
	return out, nil
}

type bgmCharacter struct {
	Name     string    `json:"name"`
	Relation string    `json:"relation"`
	Images   bgmImages `json:"images"`
	Actors   []struct {
		Name   string    `json:"name"`
		Images bgmImages `json:"images"`
	} `json:"actors"`
}

func (b *bangumi) details(ctx context.Context, kind string, id int) (Meta, error) {
	base := strings.TrimRight(b.base, "/") + "/v0/subjects/" + strconv.Itoa(id)
	var s bgmSubject
	if err := getJSON(ctx, b.hc, b.lim, "Bangumi", base, nil, &s); err != nil {
		return Meta{}, err
	}
	m := Meta{Source: "bangumi", ID: id, Kind: kind, Title: s.title(), OriginalTitle: s.Name,
		Year: yearOf(s.Date), Overview: plainText(s.Summary), Rating: s.Rating.Score, Genres: s.genres()}
	if m.OriginalTitle == m.Title {
		m.OriginalTitle = ""
	}
	tasks := []imgTask{urlTask(firstNonEmpty(s.Images.Medium, s.Images.Large, s.Images.Common), "bgm",
		func(n string) { m.Poster = n })}

	// Cast is a nicety: a failure here doesn't fail the item.
	var chars []bgmCharacter
	if err := getJSON(ctx, b.hc, b.lim, "Bangumi", base+"/characters", nil, &chars); err == nil {
		for i, c := range chars {
			if len(m.Cast) >= maxCast {
				break
			}
			p := Person{Name: c.Name, Role: c.Name}
			pic := firstNonEmpty(c.Images.Medium, c.Images.Large)
			if len(c.Actors) > 0 {
				p.Name = c.Actors[0].Name
				if s.Type == 6 { // live action: the actor's photo
					pic = firstNonEmpty(c.Actors[0].Images.Medium, c.Actors[0].Images.Large, pic)
				}
			}
			m.Cast = append(m.Cast, p)
			if i < castPhotos {
				j := len(m.Cast) - 1
				tasks = append(tasks, urlTask(pic, "bgmp", func(n string) { m.Cast[j].Profile = n }))
			}
		}
	}
	fetchImages(ctx, b.hc, b.st, tasks)
	if err := ctx.Err(); err != nil {
		return Meta{}, err
	}
	return m, nil
}

// episode finds episode n by its number within the subject (each season
// is its own subject on Bangumi), falling back to the overall sort number.
func (b *bangumi) episode(ctx context.Context, id, season, n int) (epInfo, error) {
	q := url.Values{}
	q.Set("subject_id", strconv.Itoa(id))
	q.Set("type", "0")
	q.Set("limit", "100")
	if n > 100 { // long runs: start the page near the episode
		q.Set("offset", strconv.Itoa(n-50))
	}
	var res struct {
		Data []struct {
			Ep       float64 `json:"ep"`
			Sort     float64 `json:"sort"`
			Name     string  `json:"name"`
			NameCN   string  `json:"name_cn"`
			Desc     string  `json:"desc"`
			Duration int     `json:"duration_seconds"`
		} `json:"data"`
	}
	if err := getJSON(ctx, b.hc, b.lim, "Bangumi", strings.TrimRight(b.base, "/")+"/v0/episodes?"+q.Encode(), nil, &res); err != nil {
		return epInfo{}, err
	}
	for _, bySort := range []bool{false, true} {
		for _, e := range res.Data {
			num := e.Ep
			if bySort {
				num = e.Sort
			}
			if num == float64(n) {
				return epInfo{Title: firstNonEmpty(strings.TrimSpace(e.NameCN), e.Name),
					Overview: bgmEpisodeText(e.Desc), RuntimeMin: (e.Duration + 30) / 60}, nil
			}
		}
	}
	return epInfo{}, errNotFound
}

// bgmEpisodeText drops the staff credits paragraph that often opens an
// episode's description ("脚本：… / 絵コンテ：…").
func bgmEpisodeText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if first, rest, ok := strings.Cut(s, "\n\n"); ok {
		for _, w := range []string{"脚本", "絵コンテ", "分镜", "演出", "作画監督", "作画监督"} {
			if strings.Contains(first, w) {
				s = rest
				break
			}
		}
	}
	return plainText(s)
}
