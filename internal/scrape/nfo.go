package scrape

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/xml"
	"io"
	"net/url"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// Local metadata: Kodi NFO files and artwork next to a video come first,
// before any online source. They are read through a Folder (local disk,
// SMB, WebDAV), one listing per folder, cached.

// Folder is a directory the scraper may read small sidecar files from.
type Folder interface {
	ID() string     // stable cache id (server and path)
	Name() string   // the folder's own name
	Parent() Folder // nil at the top
	Sub(name string) Folder
	List() ([]DirEntry, error)
	Read(name string) ([]byte, error)
}

// DirEntry is one name in a Folder.
type DirEntry struct {
	Name string
	Dir  bool
	Size int64
}

// Locator finds the folder of a file key and the file's name in it. file
// is "" when the key is itself a folder (a Blu-ray disc). ok is false for
// keys whose folder can't be read.
type Locator func(key string) (dir Folder, file string, ok bool)

const (
	dirTTL     = 10 * time.Minute
	maxNFOSize = 4 << 20
	maxArtSize = 24 << 20
)

type dirCache struct {
	at      time.Time
	entries []DirEntry
	err     error
}

// list returns a folder's entries, cached for dirTTL; a listing older
// than since is read again (re-scraping looks at the disk afresh).
func (sc *Scraper) list(f Folder, since time.Time) ([]DirEntry, error) {
	id := f.ID()
	sc.mu.Lock()
	c, ok := sc.dirs[id]
	sc.mu.Unlock()
	if ok && sc.now().Sub(c.at) < dirTTL && !c.at.Before(since) {
		return c.entries, c.err
	}
	entries, err := f.List()
	sc.mu.Lock()
	if len(sc.dirs) > 2000 {
		clear(sc.dirs)
	}
	sc.dirs[id] = dirCache{at: sc.now(), entries: entries, err: err}
	sc.mu.Unlock()
	return entries, err
}

/* ---------- NFO documents ---------- */

type nfoText struct {
	Type    string `xml:"type,attr"`
	Default string `xml:"default,attr"`
	Aspect  string `xml:"aspect,attr"`
	Season  string `xml:"season,attr"`
	Value   string `xml:",chardata"`
}

type nfoDoc struct {
	XMLName       xml.Name
	Title         string    `xml:"title"`
	OriginalTitle string    `xml:"originaltitle"`
	ShowTitle     string    `xml:"showtitle"`
	Year          string    `xml:"year"`
	Premiered     string    `xml:"premiered"`
	Aired         string    `xml:"aired"`
	ReleaseDate   string    `xml:"releasedate"`
	Plot          string    `xml:"plot"`
	Outline       string    `xml:"outline"`
	Tagline       string    `xml:"tagline"`
	Genre         []string  `xml:"genre"`
	Studio        []string  `xml:"studio"`
	Director      []string  `xml:"director"`
	Credits       []string  `xml:"credits"`
	MPAA          string    `xml:"mpaa"`
	Runtime       string    `xml:"runtime"`
	Season        string    `xml:"season"`
	Episode       string    `xml:"episode"`
	Rating        string    `xml:"rating"`
	Ratings       []nfoRate `xml:"ratings>rating"`
	UniqueID      []nfoText `xml:"uniqueid"`
	ID            string    `xml:"id"`
	IMDBID        string    `xml:"imdbid"`
	TMDBID        string    `xml:"tmdbid"`
	TVDBID        string    `xml:"tvdbid"`
	Thumb         []nfoText `xml:"thumb"`
	Fanart        []nfoText `xml:"fanart>thumb"`
	Actor         []struct {
		Name  string `xml:"name"`
		Role  string `xml:"role"`
		Thumb string `xml:"thumb"`
		Order string `xml:"order"`
	} `xml:"actor"`

	// From a URL-only NFO (or links after the XML).
	linkIMDB, linkTMDB, linkKind string
}

type nfoRate struct {
	Name    string `xml:"name,attr"`
	Max     string `xml:"max,attr"`
	Default string `xml:"default,attr"`
	Value   string `xml:"value"`
}

var (
	reIMDB     = regexp.MustCompile(`\btt\d{6,9}\b`)
	reTMDBLink = regexp.MustCompile(`themoviedb\.org/(movie|tv)/(\d+)`)
)

// parseNFO reads a Kodi NFO: XML (movie, tvshow, episodedetails), possibly
// followed by a link, or only a link to IMDb or TMDB. nil if it says nothing.
func parseNFO(b []byte) *nfoDoc {
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	d := &nfoDoc{}
	if i := bytes.IndexByte(b, '<'); i >= 0 {
		dec := xml.NewDecoder(bytes.NewReader(b[i:]))
		dec.Strict = false
		dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			if se, ok := tok.(xml.StartElement); ok {
				switch strings.ToLower(se.Name.Local) {
				case "movie", "tvshow", "episodedetails", "musicvideo":
					_ = dec.DecodeElement(d, &se)
				}
				break
			}
		}
	}
	if m := reTMDBLink.FindSubmatch(b); m != nil {
		d.linkKind, d.linkTMDB = string(m[1]), string(m[2])
	}
	if m := reIMDB.Find(b); m != nil {
		d.linkIMDB = string(m)
	}
	if d.XMLName.Local == "" && d.linkIMDB == "" && d.linkTMDB == "" {
		return nil
	}
	return d
}

func (d *nfoDoc) root() string { return strings.ToLower(d.XMLName.Local) }

func (d *nfoDoc) title() string { return strings.TrimSpace(d.Title) }

func (d *nfoDoc) year() int {
	if y := atoi(strings.TrimSpace(d.Year)); y >= 1900 && y < 2200 {
		return y
	}
	for _, s := range []string{d.Premiered, d.Aired, d.ReleaseDate} {
		if y := yearOf(strings.TrimSpace(s)); y >= 1900 {
			return y
		}
	}
	return 0
}

// id returns the NFO's id of a kind ("tmdb", "imdb", "tvdb"), "" if none.
func (d *nfoDoc) id(kind string) string {
	for _, u := range d.UniqueID {
		if strings.EqualFold(strings.TrimSpace(u.Type), kind) {
			if v := strings.TrimSpace(u.Value); v != "" {
				return v
			}
		}
	}
	switch kind {
	case "tmdb":
		return firstNonEmpty(strings.TrimSpace(d.TMDBID), d.linkTMDB)
	case "imdb":
		id := firstNonEmpty(strings.TrimSpace(d.IMDBID), d.linkIMDB)
		if id == "" && reIMDB.MatchString(strings.TrimSpace(d.ID)) {
			id = strings.TrimSpace(d.ID)
		}
		return id
	case "tvdb":
		id := strings.TrimSpace(d.TVDBID)
		if id == "" && d.root() == "tvshow" && atoi(strings.TrimSpace(d.ID)) > 0 {
			id = strings.TrimSpace(d.ID) // old tvshow.nfo files: <id> is TheTVDB's
		}
		return id
	}
	return ""
}

func (d *nfoDoc) rating() float64 {
	parse := func(v, max string) float64 {
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil || f <= 0 {
			return 0
		}
		if m, err := strconv.ParseFloat(strings.TrimSpace(max), 64); err == nil && m > 0 && m != 10 {
			f = f * 10 / m
		}
		return min(f, 10)
	}
	for _, r := range d.Ratings {
		if r.Default == "true" {
			if f := parse(r.Value, r.Max); f > 0 {
				return f
			}
		}
	}
	for _, r := range d.Ratings {
		if f := parse(r.Value, r.Max); f > 0 {
			return f
		}
	}
	return parse(d.Rating, "")
}

func (d *nfoDoc) runtime() int {
	s := strings.TrimSpace(d.Runtime)
	s = strings.TrimSuffix(strings.TrimSuffix(s, "min"), "分钟")
	return atoi(strings.TrimSpace(s))
}

func cleanList(in []string) []string {
	var out []string
	for _, s := range in {
		for _, p := range strings.Split(s, " / ") {
			if p = strings.TrimSpace(p); p != "" && !containsFold(out, p) {
				out = append(out, p)
			}
		}
	}
	return out
}

func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// overlay copies what the NFO says onto m (an NFO wins over online
// sources). photo finds an actor's picture next to the film; the ones the
// NFO links to are downloaded only when online.
func (d *nfoDoc) overlay(sc *Scraper, ctx context.Context, m *Meta, photo func(name string) string, online bool) {
	if t := d.title(); t != "" {
		m.Title = t
	}
	if t := strings.TrimSpace(d.OriginalTitle); t != "" {
		m.OriginalTitle = t
	}
	if y := d.year(); y > 0 {
		m.Year = y
	}
	if p := firstNonEmpty(strings.TrimSpace(d.Plot), strings.TrimSpace(d.Outline)); p != "" {
		m.Overview = p
	}
	if t := strings.TrimSpace(d.Tagline); t != "" {
		m.Tagline = t
	}
	if g := cleanList(d.Genre); len(g) > 0 {
		m.Genres = g
	}
	if s := cleanList(d.Studio); len(s) > 0 {
		m.Studios = s
	}
	if s := cleanList(d.Director); len(s) > 0 {
		m.Directors = s
	}
	if s := cleanList(d.Credits); len(s) > 0 {
		m.Writers = s
	}
	if s := strings.TrimSpace(d.MPAA); s != "" {
		m.OfficialRating = s
	}
	if r := d.rating(); r > 0 {
		m.Rating = r
	}
	if r := d.runtime(); r > 0 {
		m.RuntimeMin = r
	}
	if len(d.Actor) > 0 {
		known := map[string]string{} // the online source's pictures
		for _, p := range m.Cast {
			known[p.Name] = p.Profile
		}
		var cast []Person
		var tasks []imgTask
		for i, a := range d.Actor {
			if i >= maxCast {
				break
			}
			name := strings.TrimSpace(a.Name)
			if name == "" {
				continue
			}
			cast = append(cast, Person{Name: name, Role: strings.TrimSpace(a.Role), Profile: known[name]})
			if len(cast) > castPhotos {
				continue
			}
			j := len(cast) - 1
			if p := photo(name); p != "" {
				cast[j].Profile = p
			} else if th := strings.TrimSpace(a.Thumb); online && cast[j].Profile == "" && isHTTP(th) {
				tasks = append(tasks, urlTask(th, "nfop", func(n string) { cast[j].Profile = n }))
			}
		}
		if len(tasks) > 0 {
			fetchImages(ctx, sc.hc, sc.store, tasks)
		}
		if len(cast) > 0 {
			m.Cast = cast
		}
	}
}

// remoteArt is the artwork an NFO links to (used when nothing local exists).
func (d *nfoDoc) remoteArt() (poster, backdrop, logo string) {
	for _, t := range d.Thumb {
		v := strings.TrimSpace(t.Value)
		if !isHTTP(v) || t.Season != "" {
			continue
		}
		switch strings.ToLower(t.Aspect) {
		case "poster", "":
			if poster == "" {
				poster = v
			}
		case "clearlogo", "logo":
			if logo == "" {
				logo = v
			}
		case "landscape", "fanart":
			if backdrop == "" {
				backdrop = v
			}
		}
	}
	for _, t := range d.Fanart {
		if v := strings.TrimSpace(t.Value); isHTTP(v) && backdrop == "" {
			backdrop = v
		}
	}
	return
}

func isHTTP(s string) bool {
	return strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "https://")
}

/* ---------- What lies next to a file ---------- */

// localInfo is what a file's folders hold: NFOs and artwork (cached image names).
type localInfo struct {
	movie, episode, show          *nfoDoc
	poster, backdrop, logo, still string
	// photo finds an actor's picture in the .actors folder of the film or
	// the show (tinyMediaManager, Kodi); "" if there is none.
	photo func(name string) string
}

func (li *localInfo) hasArt() bool {
	return li.poster != "" || li.backdrop != "" || li.logo != "" || li.still != ""
}

func (li *localInfo) empty() bool {
	return li.movie == nil && li.episode == nil && li.show == nil && !li.hasArt()
}

var imageExts = []string{".jpg", ".jpeg", ".png", ".webp"}

// posterNames are the names of a film folder's own poster.
var posterNames = []string{"poster", "folder", "cover", "movie"}

type names map[string]DirEntry // normalized lower-case name -> entry

// normName folds case and composes Unicode (macOS stores decomposed NFD
// file names while NFOs and other platforms use NFC).
func normName(s string) string { return strings.ToLower(norm.NFC.String(s)) }

func indexNames(es []DirEntry) names {
	n := names{}
	for _, e := range es {
		n[normName(e.Name)] = e
	}
	return n
}

// file returns the real name of the first file among cands, "" if none.
func (n names) file(cands ...string) string {
	for _, c := range cands {
		if e, ok := n[normName(c)]; ok && !e.Dir {
			return e.Name
		}
	}
	return ""
}

// image returns the first stem with an image extension.
func (n names) image(stems ...string) string {
	for _, s := range stems {
		for _, ext := range imageExts {
			if f := n.file(s + ext); f != "" {
				return f
			}
		}
	}
	return ""
}

// videos counts the films and episodes: trailers and other extras kept
// next to a film ("<name>-trailer.mp4") don't make it a folder of many.
func (n names) videos() int { return len(n.films()) }

func (n names) films() []string {
	var out []string
	for _, e := range n {
		if !e.Dir && isVideoName(e.Name) && !isExtra(e.Name) {
			out = append(out, e.Name)
		}
	}
	return out
}

var reExtra = regexp.MustCompile(`(?i)(?:^|[-._ ])(?:trailer|sample|teaser)\d?$|-(?:behindthescenes|deleted|deletedscene|featurette|interview|scene|short|clip|extra|other)\d?$`)

// isExtra reports whether a video is named as a film's trailer, sample or
// other extra, the way Kodi and tinyMediaManager do.
func isExtra(name string) bool {
	if i := strings.LastIndexByte(name, '.'); i > 0 {
		name = name[:i]
	}
	return reExtra.MatchString(name)
}

// actorPhotos looks actors up in the .actors folders of dirs. Their files
// are named after the actor with blanks as underscores ("Tom_Hanks.jpg").
func (sc *Scraper) actorPhotos(dirs []Folder, listings []names, since time.Time) func(string) string {
	type at struct {
		dir  Folder
		file string
	}
	var idx map[string]at // read when the first actor is asked for
	return func(name string) string {
		if idx == nil {
			idx = map[string]at{}
			for i, d := range dirs {
				e, ok := listings[i][".actors"]
				if !ok || !e.Dir {
					continue
				}
				sub := d.Sub(e.Name)
				es, err := sc.list(sub, since)
				if err != nil {
					continue
				}
				for _, e := range es {
					ext := strings.ToLower(path.Ext(e.Name))
					if e.Dir || !slices.Contains(imageExts, ext) {
						continue
					}
					k := actorKey(e.Name[:len(e.Name)-len(ext)])
					if _, dup := idx[k]; !dup && k != "" {
						idx[k] = at{sub, e.Name}
					}
				}
			}
		}
		if a, ok := idx[actorKey(name)]; ok {
			return sc.copyArt(a.dir, a.file, "actor", since)
		}
		return ""
	}
}

// actorKey is a name's letters and digits, for comparing with file names
// (which can't hold every character of a name). Composing first keeps NFD
// file names on macOS matching NFC names in NFOs.
func actorKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) {
			return unicode.ToLower(r)
		}
		return -1
	}, norm.NFC.String(s))
}

// local reads the NFOs and artwork around key's file. since: listings
// older than this are read again.
func (sc *Scraper) local(key string, g Guess, since time.Time) localInfo {
	li := localInfo{photo: func(string) string { return "" }}
	if sc.Locate == nil {
		return li
	}
	dir, file, ok := sc.Locate(key)
	if !ok || dir == nil {
		return li
	}
	es, err := sc.list(dir, since)
	if err != nil {
		return li
	}
	n := indexNames(es)
	readNFO := func(f Folder, name string) *nfoDoc {
		if name == "" {
			return nil
		}
		b, err := f.Read(name)
		if err != nil || len(b) > maxNFOSize {
			return nil
		}
		return parseNFO(b)
	}

	base := ""
	if file != "" {
		base = file
		if isVideoName(file) {
			base = file[:strings.LastIndexByte(file, '.')]
		}
	}
	single := file == "" || n.videos() <= 1 && !isExtra(file) // the folder is this film's own
	var own *nfoDoc
	if base != "" {
		own = readNFO(dir, n.file(base+".nfo"))
	}
	if own == nil && single {
		own = readNFO(dir, n.file("movie.nfo", dir.Name()+".nfo"))
	}
	if own != nil {
		switch own.root() {
		case "episodedetails":
			li.episode = own
		case "tvshow":
			li.show = own
		default:
			li.movie = own
		}
	}

	// The show folder: this one (tvshow.nfo), or the parent of a season folder.
	var showDir Folder
	var showNames names
	_, inSeason := seasonDir(dir.Name())
	if f := n.file("tvshow.nfo"); f != "" {
		showDir, showNames = dir, n
		if li.show == nil {
			li.show = readNFO(dir, f)
		}
	} else if inSeason && dir.Parent() != nil {
		p := dir.Parent()
		if pes, err := sc.list(p, since); err == nil {
			pn := indexNames(pes)
			showDir, showNames = p, pn
			if li.show == nil {
				li.show = readNFO(p, pn.file("tvshow.nfo"))
			}
		}
	}

	if showDir != nil && showDir.ID() != dir.ID() {
		li.photo = sc.actorPhotos([]Folder{dir, showDir}, []names{n, showNames}, since)
	} else {
		li.photo = sc.actorPhotos([]Folder{dir}, []names{n}, since)
	}

	// Artwork.
	var poster, backdrop, logo, still string
	var posterAt, backdropAt, logoAt, stillAt Folder
	pick := func(at Folder, name string, slot *string, slotAt *Folder) {
		if *slot == "" && name != "" {
			*slot, *slotAt = name, at
		}
	}
	if base != "" {
		pick(dir, n.image(base+"-poster", base+"-cover"), &poster, &posterAt)
		pick(dir, n.image(base+"-fanart", base+"-backdrop", base+"-landscape"), &backdrop, &backdropAt)
		pick(dir, n.file(base+"-clearlogo.png", base+"-logo.png"), &logo, &logoAt)
		pick(dir, n.image(base+"-thumb", base), &still, &stillAt)
	}
	season := g.Season
	if li.episode != nil && atoi(li.episode.Season) > 0 {
		season = atoi(li.episode.Season)
	}
	if showDir != nil {
		if season > 0 {
			sn := strconv.Itoa(season)
			if season < 10 {
				sn = "0" + sn
			}
			pick(showDir, showNames.image("season"+sn+"-poster"), &poster, &posterAt)
		}
		if inSeason && showDir.ID() != dir.ID() {
			pick(dir, n.image("poster", "folder", "cover"), &poster, &posterAt) // the season's own
		}
		pick(showDir, showNames.image("poster", "folder", "cover"), &poster, &posterAt)
		pick(showDir, showNames.image("fanart", "backdrop", "background", "landscape"), &backdrop, &backdropAt)
		pick(showDir, showNames.file("clearlogo.png", "logo.png"), &logo, &logoAt)
	} else if single {
		pick(dir, n.image(posterNames...), &poster, &posterAt)
		pick(dir, n.image("fanart", "backdrop", "background", "landscape"), &backdrop, &backdropAt)
		pick(dir, n.file("clearlogo.png", "logo.png"), &logo, &logoAt)
	}
	if still != "" && li.episode == nil && g.Episode == 0 {
		// "<name>.jpg" next to a film is its poster, not an episode still.
		pick(stillAt, still, &poster, &posterAt)
		still = ""
	}
	li.poster = sc.copyArt(posterAt, poster, "poster", since)
	li.backdrop = sc.copyArt(backdropAt, backdrop, "fanart", since)
	li.logo = sc.copyArt(logoAt, logo, "logo", since)
	li.still = sc.copyArt(stillAt, still, "thumb", since)
	return li
}

// copyArt copies a local picture into the image cache and returns its
// cache name ("" on failure). A cached copy is reused unless since is set
// (re-scraping), when it is read again.
func (sc *Scraper) copyArt(f Folder, name, tag string, since time.Time) string {
	if f == nil || name == "" {
		return ""
	}
	cache := artName(f, name, tag)
	if fi, err := os.Stat(sc.store.ImagePath(cache)); err == nil && fi.Size() > 0 && (since.IsZero() || !fi.ModTime().Before(since)) {
		return cache // cached, or copied already during this re-scrape (a show's poster for each episode)
	}
	b, err := f.Read(name)
	if err != nil || len(b) == 0 || len(b) > maxArtSize || sc.store.writeImage(cache, b) != nil {
		return ""
	}
	return cache
}

// artName is the cache name of a local picture.
func artName(f Folder, name, tag string) string {
	h := sha1.Sum([]byte(f.ID() + "/" + name))
	ext := strings.ToLower(path.Ext(name))
	if ext == ".jpeg" {
		ext = ".jpg"
	}
	return hex.EncodeToString(h[:10]) + "_loc" + tag + ext
}

// applyArt lays local artwork over m.
func (li *localInfo) applyArt(m *Meta) {
	if li.poster != "" {
		m.Poster = li.poster
	}
	if li.backdrop != "" {
		m.Backdrop = li.backdrop
	}
	if li.logo != "" {
		m.Logo = li.logo
	}
	if li.still != "" && m.Kind == "tv" && m.Episode > 0 {
		m.Still = li.still
	}
	if li.hasArt() {
		m.Local = true
	}
}

// fromNFO builds a file's metadata from its NFOs. An NFO that names the
// film or show is enough by itself: nothing is asked online unless
// Config.NFOOnline wants the gaps filled (from TMDB by the NFO's id, and
// the pictures it links to). One with only an id is looked up by it.
// localOnly keeps off the network in any case. ok is false when the NFOs
// don't name the film or show.
func (sc *Scraper) fromNFO(ctx context.Context, li *localInfo, g Guess, localOnly bool) (Meta, bool) {
	main, kind := li.movie, "movie"
	if main == nil {
		main, kind = li.show, "tv"
	}
	if main == nil && li.episode == nil {
		return Meta{}, false
	}
	season, episode := g.Season, g.Episode
	if li.episode != nil {
		if s := atoi(strings.TrimSpace(li.episode.Season)); s > 0 || strings.TrimSpace(li.episode.Season) == "0" {
			season = s
		}
		if e := atoi(strings.TrimSpace(li.episode.Episode)); e > 0 {
			episode = e
		}
		kind = "tv"
	}

	showTitle := ""
	if main != nil {
		showTitle = main.title()
	}
	if showTitle == "" && li.episode != nil {
		showTitle = strings.TrimSpace(li.episode.ShowTitle)
	}
	online := !localOnly && (showTitle == "" || sc.config().NFOOnline)
	var m Meta
	fetched := false
	if main != nil && online {
		m, fetched = sc.byNFOIDs(ctx, main, kind, season, episode)
	}
	if !fetched && showTitle == "" {
		return Meta{}, false // only ids we can't use: match by name instead
	}
	if main != nil {
		main.overlay(sc, ctx, &m, li.photo, online)
	} else {
		m.Title = showTitle
	}
	if !fetched {
		// The NFO's TMDB id says which film or show it is (0 if it has none).
		m.Source, m.ID = "nfo", 0
		if main != nil {
			m.ID = atoi(main.id("tmdb"))
		}
		if main != nil && online {
			p, b, l := main.remoteArt()
			fetchImages(ctx, sc.hc, sc.store, []imgTask{
				urlTask(p, "nfo", func(n string) { m.Poster = n }),
				urlTask(b, "nfof", func(n string) { m.Backdrop = n }),
				urlTask(l, "nfol", func(n string) { m.Logo = n }),
			})
		}
	}
	m.Kind = kind
	if kind == "tv" {
		m.Season, m.Episode = season, episode
		li.overlayEpisode(&m)
	}
	m.Local = true
	m.FetchedAt = sc.nowMs()
	return m, true
}

// overlayEpisode copies an episode NFO's title and plot onto m.
func (li *localInfo) overlayEpisode(m *Meta) {
	e := li.episode
	if e == nil {
		return
	}
	if t := e.title(); t != "" {
		m.EpisodeTitle = t
	}
	if p := firstNonEmpty(strings.TrimSpace(e.Plot), strings.TrimSpace(e.Outline)); p != "" {
		m.EpisodeOverview = p
	}
	if r := e.runtime(); r > 0 {
		m.RuntimeMin = r
	}
	m.Local = true
}

// byNFOIDs fetches a film or show by the NFO's TMDB id, or its IMDb or
// TheTVDB id looked up on TMDB. Needs a TMDB key.
func (sc *Scraper) byNFOIDs(ctx context.Context, d *nfoDoc, kind string, season, episode int) (Meta, bool) {
	c := sc.config()
	p, err := sc.provider(c, "tmdb")
	if err != nil {
		return Meta{}, false
	}
	t := p.(*tmdb)
	id := atoi(d.id("tmdb"))
	if d.linkKind != "" && d.id("tmdb") == d.linkTMDB {
		kind = d.linkKind
	}
	if id <= 0 {
		for _, src := range []string{"imdb", "tvdb"} {
			if x := d.id(src); x != "" {
				if k, n := t.find(ctx, x, src+"_id"); n > 0 {
					kind, id = k, n
					break
				}
			}
		}
	}
	if id <= 0 {
		return Meta{}, false
	}
	m, err := sc.fetch(ctx, p, kind, id, season, episode)
	if err != nil {
		return Meta{}, false
	}
	return m, true
}

// find looks an outside id (IMDb, TheTVDB) up on TMDB.
func (c *tmdb) find(ctx context.Context, id, source string) (kind string, tmdbID int) {
	q := url.Values{}
	q.Set("external_source", source)
	var body struct {
		Movie []struct {
			ID int `json:"id"`
		} `json:"movie_results"`
		TV []struct {
			ID int `json:"id"`
		} `json:"tv_results"`
	}
	if c.get(ctx, "/find/"+url.PathEscape(id), q, &body) != nil {
		return "", 0
	}
	switch {
	case len(body.Movie) > 0:
		return "movie", body.Movie[0].ID
	case len(body.TV) > 0:
		return "tv", body.TV[0].ID
	}
	return "", 0
}
