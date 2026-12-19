package vfs

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// What a Jellyfin / Emby server knows about an episode's intro and credits,
// for 跳过片头 / 跳过片尾:
//
//   - Jellyfin 10.10+: the Media Segments API, GET /MediaSegments/{itemId}
//     (types Intro, Outro, Recap, Preview, Commercial, Unknown; ticks), filled
//     by the server's segment providers (the Intro Skipper plugin, chapter
//     based providers…).
//   - The Intro Skipper plugin's own endpoints on servers before 10.10:
//     /Episode/{id}/Timestamps (newer), /Episode/{id}/IntroSkipperSegments,
//     /Episode/{id}/IntroTimestamps/v1 (oldest; intro only), in seconds.
//   - Emby: chapter markers on the item (Chapters[].MarkerType IntroStart /
//     IntroEnd / CreditsStart), written by its intro detection.
//
// Everything here only reads.

// ServerSegment is one marked part of an episode, in seconds. Type is
// "intro", "outro", "recap", "preview" or "commercial".
type ServerSegment struct {
	Type  string  `json:"type"`
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// ServerChapter is a chapter the server lists for the item.
type ServerChapter struct {
	Start  float64 `json:"start"`
	Name   string  `json:"name"`
	Marker string  `json:"marker,omitempty"`
}

// ServerEpisode is what the server says about the item playing.
type ServerEpisode struct {
	Type       string `json:"type"` // "Episode", "Movie", …
	SeriesID   string `json:"seriesId"`
	SeasonID   string `json:"seasonId"`
	SeriesName string `json:"seriesName"`
	Season     int    `json:"season"`
	Episode    int    `json:"episode"`
	// Duration in seconds (RunTimeTicks).
	Duration float64         `json:"duration"`
	Chapters []ServerChapter `json:"chapters"`
	Segments []ServerSegment `json:"segments"`
	// Source says where Segments came from: "media-segments",
	// "intro-skipper", "emby-markers" or "".
	Source string `json:"source"`
}

const ticksPerSec = 10_000_000.0

// mbGetRaw is a GET with the session's token that hands back the status
// and the body (≤ 4 MiB) rather than turning a 404 into an error.
func mbGetRaw(srv store.MountServer, s mbSession, endpoint string) (int, []byte, error) {
	req, err := http.NewRequest("GET", endpoint, nil)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("X-Emby-Token", s.token)
	req.Header.Set("X-Emby-Authorization", mbAuthHeader+`, Token="`+s.token+`"`)
	req.Header.Set("Authorization", mbAuthHeader+`, Token="`+s.token+`"`)
	resp, err := clientFor(srv).Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	return resp.StatusCode, body, err
}

type mbSkipItem struct {
	Type              string `json:"Type"`
	SeriesID          string `json:"SeriesId"`
	SeasonID          string `json:"SeasonId"`
	SeriesName        string `json:"SeriesName"`
	IndexNumber       int    `json:"IndexNumber"`
	ParentIndexNumber int    `json:"ParentIndexNumber"`
	RunTimeTicks      int64  `json:"RunTimeTicks"`
	Chapters          []struct {
		StartPositionTicks int64  `json:"StartPositionTicks"`
		Name               string `json:"Name"`
		MarkerType         string `json:"MarkerType"`
	} `json:"Chapters"`
}

// MediaServerEpisodeSkip reads the item's kind, series and season, chapters
// and whatever intro / credits marks the server has.
func MediaServerEpisodeSkip(srv store.MountServer, itemID string) (ServerEpisode, error) {
	if srv.Protocol == "Plex" {
		return plexEpisodeSkip(srv, itemID)
	}
	var out ServerEpisode
	err := mbCall(srv, func(s mbSession) error {
		base := mbBase(srv)
		var it mbSkipItem
		q := url.Values{}
		q.Set("Fields", "Chapters")
		if err := mbGetJSON(srv, s, fmt.Sprintf("%s/Users/%s/Items/%s?%s", base, s.userID, url.PathEscape(itemID), q.Encode()), &it); err != nil {
			return err
		}
		out = ServerEpisode{
			Type: it.Type, SeriesID: it.SeriesID, SeasonID: it.SeasonID, SeriesName: it.SeriesName,
			Season: it.ParentIndexNumber, Episode: it.IndexNumber, Duration: float64(it.RunTimeTicks) / ticksPerSec,
			Chapters: []ServerChapter{}, Segments: []ServerSegment{},
		}
		for _, c := range it.Chapters {
			out.Chapters = append(out.Chapters, ServerChapter{Start: float64(c.StartPositionTicks) / ticksPerSec, Name: c.Name, Marker: c.MarkerType})
		}
		if segs := embyMarkerSegments(out.Chapters, out.Duration); len(segs) > 0 {
			out.Segments, out.Source = segs, "emby-markers"
			return nil
		}
		if it.Type != "Episode" {
			return nil
		}
		// Jellyfin 10.10+.
		if st, body, err := mbGetRaw(srv, s, fmt.Sprintf("%s/MediaSegments/%s", base, url.PathEscape(itemID))); err == nil && st == 200 {
			if segs, ok := parseMediaSegments(body); ok {
				out.Segments = segs
				if len(segs) > 0 {
					out.Source = "media-segments"
				}
				return nil
			}
		}
		// The Intro Skipper plugin on older servers.
		for _, ep := range []string{"Timestamps", "IntroSkipperSegments", "IntroTimestamps/v1"} {
			st, body, err := mbGetRaw(srv, s, fmt.Sprintf("%s/Episode/%s/%s", base, url.PathEscape(itemID), ep))
			if err != nil || st != 200 {
				continue
			}
			if segs := parseIntroSkipper(body); len(segs) > 0 {
				out.Segments, out.Source = segs, "intro-skipper"
				return nil
			}
		}
		return nil
	})
	return out, err
}

// parseMediaSegments reads a /MediaSegments answer ({Items:[{Type,
// StartTicks, EndTicks}]}); ok is false when the body isn't one.
func parseMediaSegments(body []byte) ([]ServerSegment, bool) {
	var r struct {
		Items *[]struct {
			Type       json.RawMessage `json:"Type"`
			StartTicks int64           `json:"StartTicks"`
			EndTicks   int64           `json:"EndTicks"`
		} `json:"Items"`
	}
	if json.Unmarshal(body, &r) != nil || r.Items == nil {
		return nil, false
	}
	out := []ServerSegment{}
	for _, it := range *r.Items {
		t := segmentType(it.Type)
		if t == "" || it.EndTicks <= it.StartTicks {
			continue
		}
		out = append(out, ServerSegment{Type: t, Start: float64(it.StartTicks) / ticksPerSec, End: float64(it.EndTicks) / ticksPerSec})
	}
	return out, true
}

// segmentType maps a MediaSegmentType (a name, or the enum's number on
// some builds: Unknown 0, Commercial 1, Preview 2, Recap 3, Outro 4,
// Intro 5) to ours.
func segmentType(raw json.RawMessage) string {
	var name string
	if json.Unmarshal(raw, &name) != nil {
		var n int
		if json.Unmarshal(raw, &n) != nil {
			return ""
		}
		name = map[int]string{1: "Commercial", 2: "Preview", 3: "Recap", 4: "Outro", 5: "Intro"}[n]
	}
	switch strings.ToLower(name) {
	case "intro":
		return "intro"
	case "outro", "credits":
		return "outro"
	case "recap":
		return "recap"
	case "preview":
		return "preview"
	case "commercial":
		return "commercial"
	}
	return ""
}

// parseIntroSkipper reads the plugin's answers: a map of segment kind to
// {Valid, Start/End or IntroStart/IntroEnd}, or one such object (the v1
// endpoint, an intro).
func parseIntroSkipper(body []byte) []ServerSegment {
	type seg struct {
		Valid      *bool    `json:"Valid"`
		Start      *float64 `json:"Start"`
		End        *float64 `json:"End"`
		IntroStart *float64 `json:"IntroStart"`
		IntroEnd   *float64 `json:"IntroEnd"`
	}
	pick := func(s seg) (float64, float64, bool) {
		if s.Valid != nil && !*s.Valid {
			return 0, 0, false
		}
		a, b := s.Start, s.End
		if a == nil || b == nil {
			a, b = s.IntroStart, s.IntroEnd
		}
		if a == nil || b == nil || *b <= *a {
			return 0, 0, false
		}
		return *a, *b, true
	}
	var one seg
	if json.Unmarshal(body, &one) == nil && (one.IntroStart != nil || one.Start != nil) {
		if a, b, ok := pick(one); ok {
			return []ServerSegment{{Type: "intro", Start: a, End: b}}
		}
		return nil
	}
	var m map[string]seg
	if json.Unmarshal(body, &m) != nil {
		return nil
	}
	var out []ServerSegment
	for k, s := range m {
		t := ""
		switch strings.ToLower(k) {
		case "introduction", "intro":
			t = "intro"
		case "credits", "outro":
			t = "outro"
		case "recap":
			t = "recap"
		case "preview":
			t = "preview"
		}
		if t == "" {
			continue
		}
		if a, b, ok := pick(s); ok {
			out = append(out, ServerSegment{Type: t, Start: a, End: b})
		}
	}
	return out
}

// embyMarkerSegments turns Emby's chapter markers into segments: IntroStart
// → IntroEnd, CreditsStart → the end.
func embyMarkerSegments(chs []ServerChapter, dur float64) []ServerSegment {
	var introS, introE, credits float64 = -1, -1, -1
	for _, c := range chs {
		switch strings.ToLower(c.Marker) {
		case "introstart":
			introS = c.Start
		case "introend":
			introE = c.Start
		case "creditsstart":
			credits = c.Start
		}
	}
	var out []ServerSegment
	if introE > 0 {
		if introS < 0 || introS >= introE {
			introS = 0
		}
		out = append(out, ServerSegment{Type: "intro", Start: introS, End: introE})
	}
	if credits > 0 && (dur <= 0 || credits < dur) {
		end := dur
		if end <= 0 {
			end = credits + 600
		}
		out = append(out, ServerSegment{Type: "outro", Start: credits, End: end})
	}
	return out
}

// MediaServerSeasonEpisodes lists the episodes of the season an episode is
// in, in order, with stream URLs (for audio analysis): id, season, episode
// number, URL.
type SeasonEpisode struct {
	ID      string
	Season  int
	Episode int
	URL     string
	Dur     float64
}

func MediaServerSeasonEpisodes(srv store.MountServer, seriesID, seasonID string) ([]SeasonEpisode, error) {
	if srv.Protocol == "Plex" {
		return plexSeasonEpisodes(srv, seriesID, seasonID)
	}
	var out []SeasonEpisode
	err := mbCall(srv, func(s mbSession) error {
		q := url.Values{}
		q.Set("UserId", s.userID)
		q.Set("Fields", "MediaSources")
		if seasonID != "" {
			q.Set("SeasonId", seasonID)
		}
		var r struct {
			Items []mbItem `json:"Items"`
		}
		if err := mbGetJSON(srv, s, fmt.Sprintf("%s/Shows/%s/Episodes?%s", mbBase(srv), url.PathEscape(seriesID), q.Encode()), &r); err != nil {
			return err
		}
		base := mbBase(srv)
		for _, it := range r.Items {
			if it.Type != "Episode" {
				continue
			}
			u := fmt.Sprintf("%s/Videos/%s/stream?static=true&api_key=%s", base, url.PathEscape(it.ID), url.QueryEscape(s.token))
			if len(it.MediaSources) > 0 && it.MediaSources[0].ID != "" {
				u += "&MediaSourceId=" + url.QueryEscape(it.MediaSources[0].ID)
			}
			out = append(out, SeasonEpisode{ID: it.ID, Season: it.ParentIndex, Episode: it.IndexNumber, URL: u, Dur: float64(it.RunTimeTicks) / ticksPerSec})
		}
		return nil
	})
	return out, err
}

// SMBSiblingVideos lists the video files in the folder of an smb://host/
// share/dir/file address (one directory read), as smb:// addresses with
// their sizes.
func SMBSiblingVideos(srv store.MountServer, display string) ([]string, error) {
	rest, ok := strings.CutPrefix(display, "smb://")
	if !ok {
		rest, ok = strings.CutPrefix(display, "SMB://")
	}
	if !ok {
		return nil, fmt.Errorf("not an smb address")
	}
	host, sharePath, found := strings.Cut(rest, "/")
	if !found {
		return nil, fmt.Errorf("no share")
	}
	share, rel, _ := strings.Cut(sharePath, "/")
	dir := "."
	if i := strings.LastIndex(rel, "/"); i >= 0 {
		dir = rel[:i]
	}
	var names []string
	err := withSMB(srv, func(c *smbConn) error {
		sh, err := c.share(share)
		if err != nil {
			return err
		}
		infos, err := sh.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, fi := range infos {
			if !fi.IsDir() && videoExts[strings.ToLower(pathExt(fi.Name()))] && !strings.HasPrefix(fi.Name(), ".") {
				names = append(names, fi.Name())
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	prefix := "smb://" + host + "/" + share + "/"
	if dir != "." {
		prefix += dir + "/"
	}
	out := make([]string, 0, len(names))
	for _, n := range names {
		out = append(out, prefix+n)
	}
	return out, nil
}

func pathExt(name string) string {
	if i := strings.LastIndex(name, "."); i >= 0 {
		return name[i:]
	}
	return ""
}
