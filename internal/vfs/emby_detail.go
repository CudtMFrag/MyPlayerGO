package vfs

import (
	"fmt"
	"math"
	"net/url"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// ItemPerson is someone in a film's cast or crew.
type ItemPerson struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	Type     string `json:"type"`
	ImageURL string `json:"imageUrl,omitempty"`
}

// MSLink is something on an item's page that leads somewhere: a genre, a
// studio (id + name, to list their titles), or an outside page (name + url).
type MSLink struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name"`
	URL  string `json:"url,omitempty"`
}

// MSStream is one stream of a media source, as the server describes it.
type MSStream struct {
	Type           string  `json:"type"` // Video Audio Subtitle
	Index          int     `json:"index"`
	Codec          string  `json:"codec"`
	Profile        string  `json:"profile,omitempty"`
	Title          string  `json:"title,omitempty"`
	DisplayTitle   string  `json:"displayTitle,omitempty"`
	Language       string  `json:"language,omitempty"`
	Width          int     `json:"width,omitempty"`
	Height         int     `json:"height,omitempty"`
	BitDepth       int     `json:"bitDepth,omitempty"`
	BitRate        int64   `json:"bitRate,omitempty"`
	FrameRate      float64 `json:"frameRate,omitempty"`
	AspectRatio    string  `json:"aspectRatio,omitempty"`
	VideoRange     string  `json:"videoRange,omitempty"`
	VideoRangeType string  `json:"videoRangeType,omitempty"`
	ColorPrimaries string  `json:"colorPrimaries,omitempty"`
	ColorTransfer  string  `json:"colorTransfer,omitempty"`
	ColorSpace     string  `json:"colorSpace,omitempty"`
	DvProfile      int     `json:"dvProfile,omitempty"`
	Channels       int     `json:"channels,omitempty"`
	ChannelLayout  string  `json:"channelLayout,omitempty"`
	SampleRate     int     `json:"sampleRate,omitempty"`
	IsDefault      bool    `json:"isDefault,omitempty"`
	IsForced       bool    `json:"isForced,omitempty"`
	IsExternal     bool    `json:"isExternal,omitempty"`
}

// MSSource is one version of a film (a file) and its streams.
type MSSource struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Path      string     `json:"path,omitempty"`
	Container string     `json:"container"`
	Size      int64      `json:"size,omitempty"`
	Bitrate   int64      `json:"bitrate,omitempty"`
	Streams   []MSStream `json:"streams"`
	// StreamURL plays this version (signed for this session); Disc: it is a
	// disc image or folder (an ISO, a BDMV folder).
	StreamURL string `json:"streamUrl,omitempty"`
	Disc      bool   `json:"disc,omitempty"`
}

// ItemDetail is what a media server knows about a film or episode, for its
// detail page.
type ItemDetail struct {
	ID            string       `json:"id"`
	Type          string       `json:"type"`
	Name          string       `json:"name"`
	OriginalTitle string       `json:"originalTitle"`
	Overview      string       `json:"overview"`
	Tagline       string       `json:"tagline"`
	Genres        []string     `json:"genres"`
	GenreLinks    []MSLink     `json:"genreLinks"`
	Studios       []string     `json:"studios"`
	StudioLinks   []MSLink     `json:"studioLinks"`
	Tags          []string     `json:"tags"`
	ExternalLinks []MSLink     `json:"externalLinks"`
	Year          int          `json:"year"`
	PremiereDate  string       `json:"premiereDate,omitempty"`
	EndDate       string       `json:"endDate,omitempty"`
	DateAdded     string       `json:"dateAdded,omitempty"`
	Status        string       `json:"status,omitempty"`
	RuntimeSec    int          `json:"runtimeSec"`
	Rating        float64      `json:"rating"`
	CriticRating  float64      `json:"criticRating"`
	OfficialRate  string       `json:"officialRating"`
	PosterURL     string       `json:"posterUrl,omitempty"`
	BackdropURL   string       `json:"backdropUrl,omitempty"`
	LogoURL       string       `json:"logoUrl,omitempty"`
	People        []ItemPerson `json:"people"`
	SeriesName    string       `json:"seriesName,omitempty"`
	EpisodeLabel  string       `json:"episodeLabel,omitempty"`
	SeasonCount   int          `json:"seasonCount,omitempty"`
	EpisodeCount  int          `json:"episodeCount,omitempty"`
	Played        bool         `json:"played"`
	PositionSec   int          `json:"positionSec"`
	Sources       []MSSource   `json:"sources"`
}

type mbStream struct {
	Type           string  `json:"Type"`
	Index          int     `json:"Index"`
	Codec          string  `json:"Codec"`
	Profile        string  `json:"Profile"`
	Title          string  `json:"Title"`
	DisplayTitle   string  `json:"DisplayTitle"`
	Language       string  `json:"Language"`
	Width          int     `json:"Width"`
	Height         int     `json:"Height"`
	BitDepth       int     `json:"BitDepth"`
	BitRate        int64   `json:"BitRate"`
	RealFrameRate  float64 `json:"RealFrameRate"`
	AvgFrameRate   float64 `json:"AverageFrameRate"`
	AspectRatio    string  `json:"AspectRatio"`
	VideoRange     string  `json:"VideoRange"`
	VideoRangeType string  `json:"VideoRangeType"`
	ExtendedType   string  `json:"ExtendedVideoType"` // Emby
	ColorPrimaries string  `json:"ColorPrimaries"`
	ColorTransfer  string  `json:"ColorTransfer"`
	ColorSpace     string  `json:"ColorSpace"`
	DvProfile      int     `json:"DvProfile"`
	Channels       int     `json:"Channels"`
	ChannelLayout  string  `json:"ChannelLayout"`
	SampleRate     int     `json:"SampleRate"`
	IsDefault      bool    `json:"IsDefault"`
	IsForced       bool    `json:"IsForced"`
	IsExternal     bool    `json:"IsExternal"`
}

type mbSource struct {
	ID           string     `json:"Id"`
	Name         string     `json:"Name"`
	Path         string     `json:"Path"`
	Container    string     `json:"Container"`
	Size         int64      `json:"Size"`
	Bitrate      int64      `json:"Bitrate"`
	VideoType    string     `json:"VideoType"`
	Protocol     string     `json:"Protocol"`
	MediaStreams []mbStream `json:"MediaStreams"`
}

// mbStreamURL plays one version (MediaSourceId) of an item.
func mbStreamURL(srv store.MountServer, s mbSession, itemID, sourceID string) string {
	u := fmt.Sprintf("%s/Videos/%s/stream?static=true&api_key=%s", mbBase(srv), url.PathEscape(itemID), url.QueryEscape(s.token))
	if sourceID != "" {
		u += "&MediaSourceId=" + url.QueryEscape(sourceID)
	}
	return u
}

// mbDiscSource: the version is a disc image or folder.
func mbDiscSource(videoType, p string) bool {
	return videoType == "Iso" || videoType == "BluRay" || strings.HasSuffix(strings.ToLower(p), ".iso")
}

func convertSources(in []mbSource) []MSSource {
	out := make([]MSSource, 0, len(in))
	for _, src := range in {
		ms := MSSource{ID: src.ID, Name: src.Name, Path: src.Path, Container: src.Container, Size: src.Size, Bitrate: src.Bitrate, Streams: []MSStream{}, Disc: mbDiscSource(src.VideoType, src.Path)}
		for _, st := range src.MediaStreams {
			fr := st.RealFrameRate
			if fr == 0 {
				fr = st.AvgFrameRate
			}
			rng := st.VideoRangeType
			if rng == "" && st.ExtendedType != "" && st.ExtendedType != "None" {
				rng = st.ExtendedType
			}
			ms.Streams = append(ms.Streams, MSStream{
				Type: st.Type, Index: st.Index, Codec: st.Codec, Profile: st.Profile, Title: st.Title,
				DisplayTitle: st.DisplayTitle, Language: st.Language, Width: st.Width, Height: st.Height,
				BitDepth: st.BitDepth, BitRate: st.BitRate, FrameRate: math.Round(fr*1000) / 1000, AspectRatio: st.AspectRatio,
				VideoRange: st.VideoRange, VideoRangeType: rng, ColorPrimaries: st.ColorPrimaries,
				ColorTransfer: st.ColorTransfer, ColorSpace: st.ColorSpace, DvProfile: st.DvProfile,
				Channels: st.Channels, ChannelLayout: st.ChannelLayout, SampleRate: st.SampleRate,
				IsDefault: st.IsDefault, IsForced: st.IsForced, IsExternal: st.IsExternal,
			})
		}
		out = append(out, ms)
	}
	return out
}

// MediaServerDetail fetches an item's details from Jellyfin/Emby.
func MediaServerDetail(srv store.MountServer, gatewayBase, itemID string) (ItemDetail, error) {
	if srv.Protocol == "Plex" {
		return plexDetail(srv, gatewayBase, itemID)
	}
	var d ItemDetail
	err := mbCall(srv, func(s mbSession) error {
		type idName struct {
			ID   string `json:"Id"`
			Name string `json:"Name"`
		}
		var it struct {
			ID                 string   `json:"Id"`
			Name               string   `json:"Name"`
			OriginalTitle      string   `json:"OriginalTitle"`
			Overview           string   `json:"Overview"`
			Taglines           []string `json:"Taglines"`
			Genres             []string `json:"Genres"`
			GenreItems         []idName `json:"GenreItems"`
			Tags               []string `json:"Tags"`
			ProductionYear     int      `json:"ProductionYear"`
			PremiereDate       string   `json:"PremiereDate"`
			EndDate            string   `json:"EndDate"`
			DateCreated        string   `json:"DateCreated"`
			Status             string   `json:"Status"`
			RunTimeTicks       int64    `json:"RunTimeTicks"`
			CommunityRating    float64  `json:"CommunityRating"`
			CriticRating       float64  `json:"CriticRating"`
			OfficialRating     string   `json:"OfficialRating"`
			SeriesName         string   `json:"SeriesName"`
			SeriesID           string   `json:"SeriesId"`
			IndexNumber        int      `json:"IndexNumber"`
			ParentIndex        int      `json:"ParentIndexNumber"`
			Type               string   `json:"Type"`
			ChildCount         int      `json:"ChildCount"`
			RecursiveItemCount int      `json:"RecursiveItemCount"`
			Studios            []idName `json:"Studios"`
			ExternalUrls       []struct {
				Name string `json:"Name"`
				URL  string `json:"Url"`
			} `json:"ExternalUrls"`
			ProviderIds map[string]string `json:"ProviderIds"`
			People      []struct {
				ID              string `json:"Id"`
				Name            string `json:"Name"`
				Role            string `json:"Role"`
				Type            string `json:"Type"`
				PrimaryImageTag string `json:"PrimaryImageTag"`
			} `json:"People"`
			ImageTags struct {
				Primary string `json:"Primary"`
				Logo    string `json:"Logo"`
				Thumb   string `json:"Thumb"`
			} `json:"ImageTags"`
			BackdropImageTags       []string   `json:"BackdropImageTags"`
			ParentBackdropItemID    string     `json:"ParentBackdropItemId"`
			ParentBackdropImageTags []string   `json:"ParentBackdropImageTags"`
			ParentLogoItemID        string     `json:"ParentLogoItemId"`
			ParentLogoImageTag      string     `json:"ParentLogoImageTag"`
			MediaSources            []mbSource `json:"MediaSources"`
			UserData                struct {
				PlaybackPositionTicks int64 `json:"PlaybackPositionTicks"`
				Played                bool  `json:"Played"`
			} `json:"UserData"`
		}
		q := url.Values{}
		q.Set("Fields", "Overview,Genres,People,Studios,Taglines,Tags,CommunityRating,CriticRating,OfficialRating,ProductionYear,PremiereDate,EndDate,DateCreated,RunTimeTicks,OriginalTitle,ExternalUrls,ProviderIds,MediaSources,MediaStreams,ChildCount,RecursiveItemCount,Status")
		if err := mbGetJSON(srv, s, fmt.Sprintf("%s/Users/%s/Items/%s?%s", mbBase(srv), s.userID, url.PathEscape(itemID), q.Encode()), &it); err != nil {
			return err
		}
		d = ItemDetail{
			ID: it.ID, Type: it.Type, Name: it.Name, OriginalTitle: it.OriginalTitle, Overview: strings.TrimSpace(it.Overview),
			Genres: it.Genres, Tags: it.Tags, Year: it.ProductionYear, RuntimeSec: int(it.RunTimeTicks / 10_000_000),
			Rating: it.CommunityRating, CriticRating: it.CriticRating, OfficialRate: it.OfficialRating, SeriesName: it.SeriesName,
			Status: it.Status, Played: it.UserData.Played, PositionSec: int(it.UserData.PlaybackPositionTicks / 10_000_000),
			Sources: convertSources(it.MediaSources),
		}
		for _, src := range it.MediaSources {
			noteSource(srv, it.ID, src.ID, "", src.Path, src.Container, src.Protocol)
		}
		for i := range d.Sources {
			d.Sources[i].StreamURL = mbStreamURL(srv, s, it.ID, d.Sources[i].ID)
		}
		d.PremiereDate = dateOnly(it.PremiereDate)
		d.EndDate = dateOnly(it.EndDate)
		d.DateAdded = dateOnly(it.DateCreated)
		if it.Type == "Series" {
			d.SeasonCount = it.ChildCount
			d.EpisodeCount = it.RecursiveItemCount
		}
		if len(it.Taglines) > 0 {
			d.Tagline = it.Taglines[0]
		}
		for _, st := range it.Studios {
			d.Studios = append(d.Studios, st.Name)
			d.StudioLinks = append(d.StudioLinks, MSLink{ID: st.ID, Name: st.Name})
		}
		if len(it.GenreItems) > 0 {
			for _, g := range it.GenreItems {
				d.GenreLinks = append(d.GenreLinks, MSLink{ID: g.ID, Name: g.Name})
			}
		} else {
			for _, g := range it.Genres {
				d.GenreLinks = append(d.GenreLinks, MSLink{Name: g})
			}
		}
		d.ExternalLinks = externalLinks(it.ExternalUrls, it.ProviderIds, it.Type)
		if it.Type == "Episode" {
			d.EpisodeLabel = fmt.Sprintf("S%02dE%02d", it.ParentIndex, it.IndexNumber)
		}
		if it.ImageTags.Primary != "" {
			d.PosterURL = mbImage(srv, gatewayBase, s, it.ID, "Primary") + "&w=600"
		}
		switch {
		case len(it.BackdropImageTags) > 0:
			d.BackdropURL = mbImage(srv, gatewayBase, s, it.ID, "Backdrop")
		case it.ParentBackdropItemID != "" && len(it.ParentBackdropImageTags) > 0:
			d.BackdropURL = mbImage(srv, gatewayBase, s, it.ParentBackdropItemID, "Backdrop")
		case it.ImageTags.Thumb != "":
			d.BackdropURL = mbImage(srv, gatewayBase, s, it.ID, "Thumb")
		}
		switch {
		case it.ImageTags.Logo != "":
			d.LogoURL = mbImage(srv, gatewayBase, s, it.ID, "Logo")
		case it.ParentLogoItemID != "" && it.ParentLogoImageTag != "":
			d.LogoURL = mbImage(srv, gatewayBase, s, it.ParentLogoItemID, "Logo")
		}
		for _, p := range it.People {
			if len(d.People) >= 40 {
				break
			}
			ip := ItemPerson{ID: p.ID, Name: p.Name, Role: p.Role, Type: p.Type}
			if p.PrimaryImageTag != "" {
				ip.ImageURL = mbImage(srv, gatewayBase, s, p.ID, "Primary") + "&w=240"
			}
			d.People = append(d.People, ip)
		}
		return nil
	})
	if d.Genres == nil {
		d.Genres = []string{}
	}
	if d.GenreLinks == nil {
		d.GenreLinks = []MSLink{}
	}
	if d.Studios == nil {
		d.Studios = []string{}
	}
	if d.StudioLinks == nil {
		d.StudioLinks = []MSLink{}
	}
	if d.Tags == nil {
		d.Tags = []string{}
	}
	if d.ExternalLinks == nil {
		d.ExternalLinks = []MSLink{}
	}
	if d.People == nil {
		d.People = []ItemPerson{}
	}
	if d.Sources == nil {
		d.Sources = []MSSource{}
	}
	return d, err
}

func dateOnly(s string) string {
	if len(s) >= 10 && !strings.HasPrefix(s, "0001") {
		return s[:10]
	}
	return ""
}

// externalLinks are the item's pages elsewhere (IMDb, TMDB, TVDB, Trakt...):
// the server's own list, or built from the provider ids when it gives none
// (Emby).
func externalLinks(urls []struct {
	Name string `json:"Name"`
	URL  string `json:"Url"`
}, ids map[string]string, typ string) []MSLink {
	var out []MSLink
	seen := map[string]bool{}
	for _, u := range urls {
		if u.URL == "" || seen[u.Name] {
			continue
		}
		seen[u.Name] = true
		out = append(out, MSLink{Name: u.Name, URL: u.URL})
	}
	if len(out) > 0 {
		return out
	}
	kind := "movie"
	if typ == "Series" || typ == "Season" || typ == "Episode" {
		kind = "tv"
	}
	get := func(k string) string {
		for key, v := range ids {
			if strings.EqualFold(key, k) {
				return v
			}
		}
		return ""
	}
	if v := get("Imdb"); v != "" {
		out = append(out, MSLink{Name: "IMDb", URL: "https://www.imdb.com/title/" + url.PathEscape(v)})
	}
	if v := get("Tmdb"); v != "" && typ != "Episode" {
		out = append(out, MSLink{Name: "TheMovieDb", URL: "https://www.themoviedb.org/" + kind + "/" + url.PathEscape(v)})
	}
	if v := get("Tvdb"); v != "" && typ == "Series" {
		out = append(out, MSLink{Name: "TheTVDB", URL: "https://thetvdb.com/?tab=series&id=" + url.QueryEscape(v)})
	}
	return out
}

// MSPerson is an actor's or a director's page.
type MSPerson struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	Overview   string   `json:"overview,omitempty"`
	Born       string   `json:"born,omitempty"`
	Died       string   `json:"died,omitempty"`
	Birthplace string   `json:"birthplace,omitempty"`
	ImageURL   string   `json:"imageUrl,omitempty"`
	Links      []MSLink `json:"links"`
}

// MediaServerPerson fetches a person (an actor, a director).
func MediaServerPerson(srv store.MountServer, gw, id string) (MSPerson, error) {
	if srv.Protocol == "Plex" {
		return plexPerson(srv, id)
	}
	var p MSPerson
	err := mbCall(srv, func(s mbSession) error {
		var r struct {
			ID                  string   `json:"Id"`
			Name                string   `json:"Name"`
			Overview            string   `json:"Overview"`
			PremiereDate        string   `json:"PremiereDate"`
			EndDate             string   `json:"EndDate"`
			ProductionLocations []string `json:"ProductionLocations"`
			ImageTags           struct {
				Primary string `json:"Primary"`
			} `json:"ImageTags"`
			ExternalUrls []struct {
				Name string `json:"Name"`
				URL  string `json:"Url"`
			} `json:"ExternalUrls"`
			ProviderIds map[string]string `json:"ProviderIds"`
		}
		q := url.Values{}
		q.Set("Fields", "Overview,PremiereDate,EndDate,ProductionLocations,ExternalUrls,ProviderIds")
		if err := mbGetJSON(srv, s, fmt.Sprintf("%s/Users/%s/Items/%s?%s", mbBase(srv), s.userID, url.PathEscape(id), q.Encode()), &r); err != nil {
			return err
		}
		p = MSPerson{ID: r.ID, Name: r.Name, Overview: strings.TrimSpace(r.Overview), Born: dateOnly(r.PremiereDate), Died: dateOnly(r.EndDate)}
		if len(r.ProductionLocations) > 0 {
			p.Birthplace = r.ProductionLocations[0]
		}
		if r.ImageTags.Primary != "" {
			p.ImageURL = mbImage(srv, gw, s, r.ID, "Primary") + "&w=480"
		}
		p.Links = nil
		for _, u := range r.ExternalUrls {
			if u.URL != "" {
				p.Links = append(p.Links, MSLink{Name: u.Name, URL: u.URL})
			}
		}
		if len(p.Links) == 0 {
			for k, v := range r.ProviderIds {
				switch strings.ToLower(k) {
				case "imdb":
					p.Links = append(p.Links, MSLink{Name: "IMDb", URL: "https://www.imdb.com/name/" + url.PathEscape(v)})
				case "tmdb":
					p.Links = append(p.Links, MSLink{Name: "TheMovieDb", URL: "https://www.themoviedb.org/person/" + url.PathEscape(v)})
				}
			}
		}
		return nil
	})
	if p.Links == nil {
		p.Links = []MSLink{}
	}
	return p, err
}
