package vfs

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// Plex: a Plex Media Server, browsed through its own API like Jellyfin and
// Emby. The server's access token (from signing in with a Plex account, or
// pasted) is the server's Password; Username is the account's name.

// IsMediaServer reports whether a protocol is a media server (browsed
// through its API, with its own artwork and user data) rather than a share.
func IsMediaServer(protocol string) bool {
	return protocol == "Jellyfin" || protocol == "Emby" || protocol == "Plex"
}

// Where Plex's own services live (tests point them at a fake).
var (
	plexTVBase      = "https://plex.tv"
	plexClientsBase = "https://clients.plex.tv"
	plexAuthPage    = "https://app.plex.tv/auth"
)

var plexClient = struct {
	sync.Mutex
	id string
}{}

// SetPlexClientID sets this installation's Plex client identifier (kept in
// the data folder, so Plex lists the app as one device).
func SetPlexClientID(id string) {
	plexClient.Lock()
	plexClient.id = id
	plexClient.Unlock()
}

// NewPlexClientID makes a client identifier.
func NewPlexClientID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return "myplayergo-" + hex.EncodeToString(b)
}

func plexClientID() string {
	plexClient.Lock()
	defer plexClient.Unlock()
	if plexClient.id == "" {
		plexClient.id = NewPlexClientID()
	}
	return plexClient.id
}

func plexBase(srv store.MountServer) string { return EndpointOf(srv).BaseURL("Plex") }

func plexHeaders(req *http.Request, token string) {
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Product", "MyPlayerGO")
	req.Header.Set("X-Plex-Version", buildinfo.Version)
	req.Header.Set("X-Plex-Client-Identifier", plexClientID())
	plat := "Windows"
	if runtime.GOOS == "darwin" {
		plat = "macOS"
	}
	req.Header.Set("X-Plex-Platform", plat)
	req.Header.Set("X-Plex-Device", plat)
	req.Header.Set("X-Plex-Device-Name", "MyPlayerGO")
	if token != "" {
		req.Header.Set("X-Plex-Token", token)
	}
}

func plexNeedLogin() *UserError { return &UserError{Message: i18n.T("vfs.err.plexSignIn")} }

// plexDo sends a request to the server with its token and decodes the JSON
// answer into dst (nil: the body is dropped).
func plexDo(srv store.MountServer, method, endpoint string, dst any) error {
	if srv.Password == "" {
		return plexNeedLogin()
	}
	req, err := http.NewRequest(method, endpoint, nil)
	if err != nil {
		return userErr(i18n.T("vfs.err.badAddress"), err)
	}
	plexHeaders(req, srv.Password)
	resp, err := clientFor(srv).Do(req)
	if err != nil {
		return Humanize(err, EndpointOf(srv).Port)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return &UserError{Message: i18n.T("vfs.err.plexTokenRefused"), Detail: "HTTP 401"}
	}
	if resp.StatusCode >= 400 {
		return httpStatusErr(resp.StatusCode, "Plex")
	}
	if dst == nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<20)).Decode(dst)
}

// plexGet asks the server for p (a path with its query) and returns its
// MediaContainer.
func plexGet(srv store.MountServer, p string) (pxContainer, error) {
	var out struct {
		MC pxContainer `json:"MediaContainer"`
	}
	err := plexDo(srv, http.MethodGet, plexBase(srv)+p, &out)
	return out.MC, err
}

/* ---------- The API's shapes ---------- */

// Plex sends some numbers as strings and some strings as numbers.
type pxInt int64

func (n *pxInt) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	f, err := strconv.ParseFloat(s, 64)
	if err != nil {
		*n = 0
		return nil
	}
	*n = pxInt(f)
	return nil
}

type pxFloat float64

func (n *pxFloat) UnmarshalJSON(b []byte) error {
	f, err := strconv.ParseFloat(strings.Trim(string(b), `"`), 64)
	if err != nil {
		f = 0
	}
	*n = pxFloat(f)
	return nil
}

type pxStr string

func (s *pxStr) UnmarshalJSON(b []byte) error {
	var v string
	if json.Unmarshal(b, &v) == nil {
		*s = pxStr(v)
		return nil
	}
	*s = pxStr(strings.Trim(string(b), `"`))
	if *s == "null" {
		*s = ""
	}
	return nil
}

type pxBool bool

func (v *pxBool) UnmarshalJSON(b []byte) error {
	s := strings.Trim(string(b), `"`)
	*v = pxBool(s == "true" || s == "1")
	return nil
}

type pxTag struct {
	ID     pxStr  `json:"id"`
	Tag    string `json:"tag"`
	Role   string `json:"role"`
	Thumb  string `json:"thumb"`
	Filter string `json:"filter"`
}

type pxStream struct {
	ID                   pxStr   `json:"id"`
	StreamType           pxInt   `json:"streamType"` // 1 video, 2 audio, 3 subtitle
	Index                pxInt   `json:"index"`
	Codec                string  `json:"codec"`
	Profile              string  `json:"profile"`
	Title                string  `json:"title"`
	DisplayTitle         string  `json:"displayTitle"`
	ExtendedDisplayTitle string  `json:"extendedDisplayTitle"`
	LanguageCode         string  `json:"languageCode"`
	Width                pxInt   `json:"width"`
	Height               pxInt   `json:"height"`
	BitDepth             pxInt   `json:"bitDepth"`
	Bitrate              pxInt   `json:"bitrate"` // kbit/s
	FrameRate            pxFloat `json:"frameRate"`
	ColorPrimaries       string  `json:"colorPrimaries"`
	ColorTrc             string  `json:"colorTrc"`
	ColorSpace           string  `json:"colorSpace"`
	DOVIPresent          pxBool  `json:"DOVIPresent"`
	DOVIProfile          pxInt   `json:"DOVIProfile"`
	Channels             pxInt   `json:"channels"`
	AudioChannelLayout   string  `json:"audioChannelLayout"`
	SamplingRate         pxInt   `json:"samplingRate"`
	Default              pxBool  `json:"default"`
	Forced               pxBool  `json:"forced"`
	Key                  string  `json:"key"` // an external subtitle
}

type pxPart struct {
	ID        pxStr      `json:"id"`
	Key       string     `json:"key"`
	File      string     `json:"file"`
	Size      pxInt      `json:"size"`
	Container string     `json:"container"`
	Stream    []pxStream `json:"Stream"`
}

type pxMedia struct {
	ID              pxStr    `json:"id"`
	Duration        pxInt    `json:"duration"`
	Bitrate         pxInt    `json:"bitrate"` // kbit/s
	Container       string   `json:"container"`
	VideoResolution string   `json:"videoResolution"`
	Part            []pxPart `json:"Part"`
}

type pxMeta struct {
	RatingKey             pxStr     `json:"ratingKey"`
	Key                   string    `json:"key"`
	Type                  string    `json:"type"`
	Title                 string    `json:"title"`
	OriginalTitle         string    `json:"originalTitle"`
	Year                  pxInt     `json:"year"`
	Summary               string    `json:"summary"`
	Tagline               string    `json:"tagline"`
	Thumb                 string    `json:"thumb"`
	Art                   string    `json:"art"`
	Composite             string    `json:"composite"`
	Duration              pxInt     `json:"duration"` // ms
	ViewOffset            pxInt     `json:"viewOffset"`
	ViewCount             pxInt     `json:"viewCount"`
	LastViewedAt          pxInt     `json:"lastViewedAt"`
	AddedAt               pxInt     `json:"addedAt"`
	OriginallyAvailableAt string    `json:"originallyAvailableAt"`
	ContentRating         string    `json:"contentRating"`
	AudienceRating        pxFloat   `json:"audienceRating"`
	Rating                pxFloat   `json:"rating"`
	RatingImage           string    `json:"ratingImage"`
	Studio                string    `json:"studio"`
	Index                 pxInt     `json:"index"`
	ParentIndex           pxInt     `json:"parentIndex"`
	ParentRatingKey       pxStr     `json:"parentRatingKey"`
	ParentTitle           string    `json:"parentTitle"`
	ParentThumb           string    `json:"parentThumb"`
	GrandparentRatingKey  pxStr     `json:"grandparentRatingKey"`
	GrandparentTitle      string    `json:"grandparentTitle"`
	GrandparentThumb      string    `json:"grandparentThumb"`
	GrandparentArt        string    `json:"grandparentArt"`
	LeafCount             pxInt     `json:"leafCount"`
	ViewedLeafCount       pxInt     `json:"viewedLeafCount"`
	ChildCount            pxInt     `json:"childCount"`
	Genre                 []pxTag   `json:"Genre"`
	Director              []pxTag   `json:"Director"`
	Writer                []pxTag   `json:"Writer"`
	Role                  []pxTag   `json:"Role"`
	Label                 []pxTag   `json:"Label"`
	Media                 []pxMedia `json:"Media"`
	Image                 []struct {
		Type string `json:"type"`
		URL  string `json:"url"`
	} `json:"Image"`
	// Plex sends "guid" (the agent's id) beside "Guid" (the outside ids):
	// both are named here, or the decoder (which ignores case when a name
	// has no exact match) would read one into the other.
	GuidAgent string `json:"guid"`
	Guid      []struct {
		ID string `json:"id"`
	} `json:"Guid"`
	Marker []struct {
		Type  string `json:"type"`
		Start pxInt  `json:"startTimeOffset"`
		End   pxInt  `json:"endTimeOffset"`
	} `json:"Marker"`
	Chapter []struct {
		Tag   string `json:"tag"`
		Start pxInt  `json:"startTimeOffset"`
	} `json:"Chapter"`
}

type pxContainer struct {
	Size              pxInt    `json:"size"`
	TotalSize         pxInt    `json:"totalSize"`
	FriendlyName      string   `json:"friendlyName"`
	MachineIdentifier string   `json:"machineIdentifier"`
	Version           string   `json:"version"`
	Metadata          []pxMeta `json:"Metadata"`
	Directory         []pxMeta `json:"Directory"`
	Hub               []struct {
		Type     string   `json:"type"`
		Metadata []pxMeta `json:"Metadata"`
	} `json:"Hub"`
}

/* ---------- Signing in ---------- */

// PlexPin is a sign-in in progress: the user opens AuthURL and confirms.
type PlexPin struct {
	ID      int64  `json:"id"`
	Code    string `json:"code"`
	AuthURL string `json:"authUrl"`
}

func plexTVDo(method, endpoint, token string, dst any) error {
	req, err := http.NewRequest(method, endpoint, nil)
	if err != nil {
		return err
	}
	plexHeaders(req, token)
	resp, err := httpStrict.Do(req)
	if err != nil {
		return Humanize(err, 443)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return &UserError{Message: i18n.T("vfs.err.plexTokenRefused"), Detail: "HTTP 401"}
	}
	if resp.StatusCode >= 400 {
		return httpStatusErr(resp.StatusCode, "Plex")
	}
	if dst == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(dst)
}

// PlexStartSignIn asks plex.tv for a sign-in code and the page that
// confirms it.
func PlexStartSignIn() (PlexPin, error) {
	var r struct {
		ID   int64  `json:"id"`
		Code string `json:"code"`
	}
	if err := plexTVDo(http.MethodPost, plexTVBase+"/api/v2/pins?strong=true", "", &r); err != nil {
		return PlexPin{}, err
	}
	if r.ID == 0 || r.Code == "" {
		return PlexPin{}, &UserError{Message: i18n.T("vfs.err.plexSignInFailed")}
	}
	q := url.Values{}
	q.Set("clientID", plexClientID())
	q.Set("code", r.Code)
	q.Set("context[device][product]", "MyPlayerGO")
	return PlexPin{ID: r.ID, Code: r.Code, AuthURL: plexAuthPage + "#?" + q.Encode()}, nil
}

// PlexAccount is who signed in.
type PlexAccount struct {
	Token    string `json:"token"`
	Username string `json:"username"`
}

// PlexCheckSignIn reports whether the sign-in was confirmed (an empty token
// while it waits).
func PlexCheckSignIn(id int64) (PlexAccount, error) {
	var r struct {
		AuthToken string `json:"authToken"`
	}
	if err := plexTVDo(http.MethodGet, fmt.Sprintf("%s/api/v2/pins/%d", plexTVBase, id), "", &r); err != nil {
		return PlexAccount{}, err
	}
	if r.AuthToken == "" {
		return PlexAccount{}, nil
	}
	acct := PlexAccount{Token: r.AuthToken}
	var u struct {
		Username string `json:"username"`
		Title    string `json:"title"`
	}
	if plexTVDo(http.MethodGet, plexTVBase+"/api/v2/user", r.AuthToken, &u) == nil {
		acct.Username = u.Username
		if acct.Username == "" {
			acct.Username = u.Title
		}
	}
	return acct, nil
}

// PlexServer is a server the account can reach, with the address that
// answered.
type PlexServer struct {
	Name     string `json:"name"`
	Owned    bool   `json:"owned"`
	Token    string `json:"token"`
	Scheme   string `json:"scheme"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Local    bool   `json:"local"`
	Relay    bool   `json:"relay"`
	Online   bool   `json:"online"`
	Version  string `json:"version,omitempty"`
	ClientID string `json:"clientId"`
}

// PlexServers lists the account's servers (its own and those shared with
// it), trying each one's addresses (this network's first, the relay last).
func PlexServers(token string) ([]PlexServer, error) {
	var res []struct {
		Name             string `json:"name"`
		Provides         string `json:"provides"`
		Owned            bool   `json:"owned"`
		AccessToken      string `json:"accessToken"`
		ClientIdentifier string `json:"clientIdentifier"`
		ProductVersion   string `json:"productVersion"`
		Connections      []struct {
			Protocol string `json:"protocol"`
			Address  string `json:"address"`
			Port     int    `json:"port"`
			URI      string `json:"uri"`
			Local    bool   `json:"local"`
			Relay    bool   `json:"relay"`
			IPv6     bool   `json:"IPv6"`
		} `json:"connections"`
	}
	if err := plexTVDo(http.MethodGet, plexClientsBase+"/api/v2/resources?includeHttps=1&includeRelay=1", token, &res); err != nil {
		return nil, err
	}
	out := []PlexServer{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, r := range res {
		if !strings.Contains(r.Provides, "server") {
			continue
		}
		tok := r.AccessToken
		if tok == "" {
			tok = token
		}
		type cand struct {
			scheme, host string
			port         int
			local, relay bool
		}
		var cands []cand
		add := func(c cand) {
			for _, x := range cands {
				if x == c {
					return
				}
			}
			cands = append(cands, c)
		}
		rank := func(local, relay bool) int {
			switch {
			case local && !relay:
				return 0
			case !relay:
				return 1
			}
			return 2
		}
		for pass := 0; pass < 3; pass++ {
			for _, c := range r.Connections {
				if c.IPv6 || rank(c.Local, c.Relay) != pass {
					continue
				}
				if u, err := url.Parse(c.URI); err == nil && u.Hostname() != "" {
					port, _ := strconv.Atoi(u.Port())
					if port == 0 {
						port = c.Port
					}
					add(cand{u.Scheme, u.Hostname(), port, c.Local, c.Relay})
				}
				// The plain address too: a router that blocks plex.direct
				// names still lets the IP through.
				if c.Local && c.Address != "" {
					add(cand{"http", c.Address, c.Port, c.Local, c.Relay})
				}
			}
		}
		ps := PlexServer{Name: r.Name, Owned: r.Owned, Token: tok, ClientID: r.ClientIdentifier, Version: r.ProductVersion}
		if len(cands) > 0 {
			ps.Scheme, ps.Host, ps.Port, ps.Local, ps.Relay = cands[0].scheme, cands[0].host, cands[0].port, cands[0].local, cands[0].relay
		}
		i := len(out)
		out = append(out, ps)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for _, c := range cands {
				srv := store.MountServer{Protocol: "Plex", Scheme: c.scheme, Host: c.host, Port: c.port, Password: tok}
				if _, err := plexIdentity(srv, 4*time.Second); err == nil {
					mu.Lock()
					out[i].Scheme, out[i].Host, out[i].Port, out[i].Local, out[i].Relay, out[i].Online = c.scheme, c.host, c.port, c.local, c.relay, true
					mu.Unlock()
					return
				}
			}
		}()
	}
	wg.Wait()
	return out, nil
}

// plexIdentity checks a server answers (and its token, when it has one).
func plexIdentity(srv store.MountServer, timeout time.Duration) (pxContainer, error) {
	var out struct {
		MC pxContainer `json:"MediaContainer"`
	}
	req, err := http.NewRequest(http.MethodGet, plexBase(srv)+"/", nil)
	if err != nil {
		return out.MC, userErr(i18n.T("vfs.err.badAddress"), err)
	}
	plexHeaders(req, srv.Password)
	c := *clientFor(srv)
	c.Timeout = timeout
	resp, err := c.Do(req)
	if err != nil {
		return out.MC, Humanize(err, EndpointOf(srv).Port)
	}
	defer resp.Body.Close()
	if resp.StatusCode == 401 {
		return out.MC, &UserError{Message: i18n.T("vfs.err.plexTokenRefused"), Detail: "HTTP 401"}
	}
	if resp.StatusCode >= 400 {
		return out.MC, httpStatusErr(resp.StatusCode, "Plex")
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out); err != nil || out.MC.MachineIdentifier == "" {
		return out.MC, &UserError{Message: i18n.T("vfs.err.notProtocolServer", "Plex"), Detail: errText(err)}
	}
	return out.MC, nil
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// testPlex is 测试连接 for a Plex server.
func testPlex(srv store.MountServer, start time.Time) TestResult {
	e := EndpointOf(srv)
	if srv.Password == "" {
		// Without a token the server still says who it is.
		var id struct {
			MC pxContainer `json:"MediaContainer"`
		}
		req, _ := http.NewRequest(http.MethodGet, plexBase(srv)+"/identity", nil)
		if req == nil {
			return TestResult{Message: i18n.T("vfs.err.badAddress")}
		}
		plexHeaders(req, "")
		resp, err := clientFor(srv).Do(req)
		if err != nil {
			return failed(start, err, e.Port)
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&id) != nil || id.MC.MachineIdentifier == "" {
			return TestResult{LatencyMs: int(time.Since(start).Milliseconds()), Message: i18n.T("vfs.err.notProtocolServer", "Plex"), Detail: fmt.Sprintf("HTTP %d", resp.StatusCode)}
		}
		return TestResult{OK: true, LatencyMs: int(time.Since(start).Milliseconds()), Message: i18n.T("vfs.probe.plexNeedLogin"), Version: id.MC.Version}
	}
	mc, err := plexIdentity(srv, 10*time.Second)
	if err != nil {
		var ue *UserError
		if errors.As(err, &ue) {
			return TestResult{LatencyMs: int(time.Since(start).Milliseconds()), Message: ue.Message, Detail: ue.Detail}
		}
		return failed(start, err, e.Port)
	}
	name := mc.FriendlyName
	if name == "" {
		name = "Plex"
	}
	return TestResult{OK: true, LatencyMs: int(time.Since(start).Milliseconds()), Message: i18n.T("vfs.probe.msLoggedIn", name), ServerName: mc.FriendlyName, Version: mc.Version}
}

/* ---------- Conversions ---------- */

// plexImage is an image of the server (a path, or an outside address the
// server fetches) through the gateway, which resizes it with the server's
// photo transcoder.
func plexImage(gw string, srv store.MountServer, p string, w int) string {
	if p == "" {
		return ""
	}
	return fmt.Sprintf("%s/proxy/image/%s/plex?p=%s&w=%d", gw, url.PathEscape(srv.ID), url.QueryEscape(p), w)
}

// PlexStreamURL is a part's file, signed with the token.
func plexStreamURL(srv store.MountServer, partKey string) string {
	return plexBase(srv) + partKey + "?X-Plex-Token=" + url.QueryEscape(srv.Password)
}

func plexType(t string) string {
	switch t {
	case "movie":
		return "Movie"
	case "show":
		return "Series"
	case "season":
		return "Season"
	case "episode":
		return "Episode"
	case "collection":
		return "BoxSet"
	case "artist":
		return "MusicArtist"
	case "album":
		return "MusicAlbum"
	case "track":
		return "Audio"
	}
	return "Video"
}

func plexCollectionType(sectionType string) string {
	switch sectionType {
	case "movie":
		return "movies"
	case "show":
		return "tvshows"
	case "artist":
		return "music"
	case "photo":
		return "photos"
	}
	return ""
}

func (m pxMeta) playable() bool {
	switch m.Type {
	case "movie", "episode", "clip", "video":
		return len(m.Media) > 0 && len(m.Media[0].Part) > 0
	}
	return false
}

func (m pxMeta) logo() string {
	for _, im := range m.Image {
		if im.Type == "clearLogo" {
			return im.URL
		}
	}
	return ""
}

func plexLabel(m pxMeta) string {
	return fmt.Sprintf("S%02dE%02d", m.ParentIndex, m.Index)
}

func plexToMedia(srv store.MountServer, gw string, m pxMeta) MediaItem {
	md := m.Media[0]
	part := md.Part[0]
	container := part.Container
	if container == "" {
		container = md.Container
	}
	src := part.File
	if src == "" {
		src = m.Title + "." + container
	}
	mi := BuildMediaItemFromPath(src, m.Title, int64(part.Size), srv.ID, "", plexStreamURL(srv, part.Key), false)
	mi.ID = fmt.Sprintf("%s-%s", srv.ID, m.RatingKey)
	mi.Title = m.Title
	if m.Type == "episode" && m.GrandparentTitle != "" {
		mi.Kind = "series"
		mi.EpisodeLabel = plexLabel(m)
		mi.OriginalTitle = m.GrandparentTitle
	} else if m.OriginalTitle != "" {
		mi.OriginalTitle = m.OriginalTitle
	}
	if m.Year > 0 {
		mi.Year = int(m.Year)
	}
	dur := m.Duration
	if dur == 0 {
		dur = md.Duration
	}
	if dur > 0 {
		mi.DurationSec = int(dur / 1000)
		if m.ViewOffset > 0 {
			mi.Progress = float64(m.ViewOffset) / float64(dur)
		}
	}
	mi.Watched = m.ViewCount > 0
	if md.Bitrate > 0 {
		mi.BitrateMbps = float64(md.Bitrate) / 1000
	}
	switch {
	case m.Type == "episode" && m.GrandparentThumb != "":
		mi.PosterURL = plexImage(gw, srv, m.GrandparentThumb, 480)
	case m.Thumb != "":
		mi.PosterURL = plexImage(gw, srv, m.Thumb, 480)
	}
	switch {
	case m.Type == "episode" && m.Thumb != "":
		mi.BackdropURL = plexImage(gw, srv, m.Thumb, 720)
	case m.Art != "":
		mi.BackdropURL = plexImage(gw, srv, m.Art, 1920)
	case m.GrandparentArt != "":
		mi.BackdropURL = plexImage(gw, srv, m.GrandparentArt, 1920)
	}
	if m.AddedAt > 0 {
		mi.ModTime = int64(m.AddedAt) * 1000
	}
	mi.RemoteID = string(m.RatingKey)
	return mi
}

func plexToMS(srv store.MountServer, gw string, m pxMeta, favs map[string]bool) MSItem {
	it := MSItem{
		ID: string(m.RatingKey), ServerID: srv.ID, Type: plexType(m.Type), Name: m.Title, OriginalTitle: m.OriginalTitle,
		Year: int(m.Year), Overview: strings.TrimSpace(m.Summary), Genres: []string{}, OfficialRating: m.ContentRating,
		RuntimeSec: int(m.Duration / 1000), PositionSec: int(m.ViewOffset / 1000), Played: m.ViewCount > 0,
		Index: int(m.Index), Status: "",
	}
	it.Favorite = favs[it.ID]
	it.Rating = float64(m.AudienceRating)
	if it.Rating == 0 && !strings.Contains(m.RatingImage, "rottentomatoes") {
		it.Rating = float64(m.Rating)
	}
	for _, g := range m.Genre {
		it.Genres = append(it.Genres, g.Tag)
	}
	if len(m.OriginallyAvailableAt) >= 10 {
		it.PremiereDate = m.OriginallyAvailableAt[:10]
	}
	if m.AddedAt > 0 {
		it.DateCreated = int64(m.AddedAt) * 1000
	}
	switch m.Type {
	case "show":
		it.ChildCount = int(m.ChildCount)
		it.EpisodeCount = int(m.LeafCount)
		it.UnplayedCount = int(m.LeafCount - m.ViewedLeafCount)
		it.Played = m.LeafCount > 0 && m.ViewedLeafCount >= m.LeafCount
	case "season":
		it.SeriesID, it.SeriesName = string(m.ParentRatingKey), m.ParentTitle
		it.ChildCount = int(m.LeafCount)
		it.UnplayedCount = int(m.LeafCount - m.ViewedLeafCount)
		it.Played = m.LeafCount > 0 && m.ViewedLeafCount >= m.LeafCount
	case "episode":
		it.SeriesID, it.SeriesName = string(m.GrandparentRatingKey), m.GrandparentTitle
		it.SeasonID, it.SeasonName = string(m.ParentRatingKey), m.ParentTitle
		it.ParentIndex = int(m.ParentIndex)
		it.EpisodeLabel = plexLabel(m)
	case "collection":
		it.ChildCount = int(m.ChildCount)
	}
	switch {
	case m.Thumb != "" && m.Type != "episode":
		it.PosterURL = plexImage(gw, srv, m.Thumb, 480)
	case m.Type == "episode" && m.GrandparentThumb != "":
		it.PosterURL = plexImage(gw, srv, m.GrandparentThumb, 480)
	case m.Type == "season" && m.ParentThumb != "":
		it.PosterURL = plexImage(gw, srv, m.ParentThumb, 480)
	}
	switch {
	case m.Art != "":
		it.BackdropURL = plexImage(gw, srv, m.Art, 1920)
	case m.GrandparentArt != "":
		it.BackdropURL = plexImage(gw, srv, m.GrandparentArt, 1920)
	}
	switch {
	case m.Type == "episode" && m.Thumb != "":
		it.ThumbURL = plexImage(gw, srv, m.Thumb, 720)
	case m.Art != "":
		it.ThumbURL = plexImage(gw, srv, m.Art, 720)
	case m.GrandparentArt != "":
		it.ThumbURL = plexImage(gw, srv, m.GrandparentArt, 720)
	}
	if l := m.logo(); l != "" {
		it.LogoURL = plexImage(gw, srv, l, 800) + "&png=1"
	}
	if m.playable() {
		media := plexToMedia(srv, gw, m)
		it.Media = &media
	}
	plexNames.Store(it.ID, it.Name)
	return it
}

// plexSection is a library as an item: its id is "s" + the section key, so
// it never meets an item's ratingKey.
func plexSection(srv store.MountServer, gw string, d pxMeta) MSItem {
	it := MSItem{ID: "s" + strings.TrimPrefix(d.Key, "/library/sections/"), ServerID: srv.ID, Type: "CollectionFolder", CollectionType: plexCollectionType(d.Type), Name: d.Title, Genres: []string{}}
	img := d.Composite
	if img == "" {
		img = d.Art
	}
	if img != "" {
		it.PosterURL = plexImage(gw, srv, img, 720)
		it.ThumbURL = it.PosterURL
	}
	if d.Art != "" {
		it.BackdropURL = plexImage(gw, srv, d.Art, 1920)
	}
	plexNames.Store(it.ID, it.Name)
	return it
}

var plexNames sync.Map // item or section id -> name, for breadcrumbs and pages

// plexPeople remembers the cast seen on detail pages (Plex has no page for
// a person to ask for later).
var plexPeople sync.Map // "<serverID>|<id>" -> ItemPerson
