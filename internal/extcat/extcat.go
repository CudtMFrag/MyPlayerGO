// Package extcat describes the downloadable extensions (扩展插件): the
// packages the app knows, the catalogue it reads them from and the note an
// installed one keeps in its folder.
//
// The catalogue is one fixed GitHub release of the app's own repository,
// tagged "extensions" and marked pre-release (so releases/latest keeps
// pointing at the app): its assets are each package's zip and
// extensions.json (Manifest). build/tools/extpack builds both
// (scripts/build-extensions.ps1, see scripts/README.md).
package extcat

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo"
)

// Tag is the catalogue release's tag; ManifestName its manifest asset.
const (
	Tag          = "extensions"
	ManifestName = "extensions.json"
	// Schema is the manifest format this build reads.
	Schema = 1
)

// Categories (ExtensionItem.Category): 画质, 交互, 专业, 字体.
const (
	CatQuality  = "quality"
	CatInteract = "interact"
	CatPro      = "pro"
	CatFont     = "font"
)

// Package is a downloadable extension: its install folder under
// <data>\extensions and the version build/tools/extpack packs. Asset names
// its zip when the id without "ext-" doesn't.
type Package struct {
	ID       string
	Dir      string
	Version  string
	Category string
	Asset    string
}

// Packages are the extensions the catalogue may carry. 画面增强
// (ext-enhance) is Anime4K's shaders: installing it turns the feature on.
// Builds up to 0.0.2 downloaded those as ext-anime4k, an entry the
// manifest keeps for them.
var Packages = []Package{
	{ID: "ext-bdj-menu", Dir: "bdj", Version: "1.0", Category: CatInteract},
	{ID: "ext-enhance", Dir: "anime4k", Version: "1.0", Category: CatQuality},
	{ID: "ext-hdr-falsecolor", Dir: "hdr-analysis", Version: "1.0", Category: CatPro, Asset: "hdr-analysis"},
	{ID: "ext-oled-preset", Dir: "oled-preset", Version: "1.0", Category: CatQuality},
}

// PackageByID finds a package.
func PackageByID(id string) (Package, bool) {
	for _, p := range Packages {
		if p.ID == id {
			return p, true
		}
	}
	return Package{}, false
}

// Package versions have two parts, "1.0", "1.1", "2.0". Copies installed
// before that numbering recorded three ("1.5.1"): they are the first
// release, 1.0.

// InstalledVersion is the version an installed copy's marker records, in
// today's numbering.
func InstalledVersion(v string) string {
	if strings.Count(v, ".") == 2 {
		return "1.0"
	}
	return v
}

// Newer reports version a above b ("1.10" is above "1.9"). An unreadable
// version is never newer, and anything readable is newer than it.
func Newer(a, b string) bool {
	pa, oka := parseVersion(InstalledVersion(a))
	pb, okb := parseVersion(InstalledVersion(b))
	switch {
	case !oka:
		return false
	case !okb:
		return true
	case pa[0] != pb[0]:
		return pa[0] > pb[0]
	}
	return pa[1] > pb[1]
}

func parseVersion(v string) ([2]int, bool) {
	var out [2]int
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".")
	if len(parts) != 2 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}

// ZipName is a package's asset name: "bdj-menu-1.0.zip".
func ZipName(id, version string) string {
	name := strings.TrimPrefix(id, "ext-")
	if p, ok := PackageByID(id); ok && p.Asset != "" {
		name = p.Asset
	}
	return name + "-" + version + ".zip"
}

// FeedURL is the manifest's address: MPG_EXTENSIONS_FEED (tests), else the
// "extensions" release's asset.
func FeedURL() string {
	if f := strings.TrimSpace(os.Getenv("MPG_EXTENSIONS_FEED")); f != "" {
		return f
	}
	return "https://github.com/" + buildinfo.Repo + "/releases/download/" + Tag + "/" + ManifestName
}

// Manifest is extensions.json.
type Manifest struct {
	Schema     int     `json:"schema"`
	Generated  string  `json:"generated,omitempty"`
	Extensions []Entry `json:"extensions"`
}

// Entry is one package in the manifest. URL may be relative to the
// manifest (the zip beside it in the release).
type Entry struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	Category string `json:"category"`
	Size     int64  `json:"size"`
	SHA256   string `json:"sha256"`
	URL      string `json:"url"`
	// MinApp is the oldest app version that can use it ("" any).
	MinApp string `json:"minApp,omitempty"`
	// ABI is the interface version of a package the app loads as it is
	// (HDR 分析's shader): only a build expecting the same one can use it.
	ABI int `json:"abi,omitempty"`
}

// Find returns the entry of id, or nil.
func (m *Manifest) Find(id string) *Entry {
	if m == nil {
		return nil
	}
	for i := range m.Extensions {
		if m.Extensions[i].ID == id {
			return &m.Extensions[i]
		}
	}
	return nil
}

// ErrNoCatalog: the catalogue isn't published (404: no release yet, or the
// repository is still private).
var ErrNoCatalog = errors.New("extension catalogue not published")

// Fetch reads the manifest at feed. Entries with a bad hash, size or URL
// are dropped; relative URLs are resolved against feed.
func Fetch(ctx context.Context, hc *http.Client, feed string) (*Manifest, error) {
	base, err := url.Parse(feed)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feed, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "MyPlayerGO/"+buildinfo.Version)
	req.Header.Set("Cache-Control", "no-cache")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNoCatalog
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	var m Manifest
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m); err != nil {
		return nil, err
	}
	if m.Schema > Schema {
		return nil, fmt.Errorf("manifest schema %d is newer than this app's %d", m.Schema, Schema)
	}
	out := m.Extensions[:0]
	for _, e := range m.Extensions {
		if e.ID == "" || e.Version == "" || e.Size <= 0 || !ValidSHA(e.SHA256) {
			continue
		}
		u, err := url.Parse(e.URL)
		if err != nil || e.URL == "" {
			continue
		}
		u = base.ResolveReference(u)
		if u.Scheme != "https" && u.Scheme != "http" {
			continue
		}
		e.URL, e.SHA256 = u.String(), strings.ToLower(e.SHA256)
		out = append(out, e)
	}
	m.Extensions = out
	return &m, nil
}

// ValidSHA reports a 64-digit hex SHA-256.
func ValidSHA(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// MarkerName is the note an installed package keeps in its folder.
const MarkerName = ".myplayergo-extension.json"

// Marker records what was installed.
type Marker struct {
	ID        string `json:"id"`
	Version   string `json:"version"`
	SHA256    string `json:"sha256,omitempty"`
	Installed int64  `json:"installed"`
}

// ReadMarker reads dir's marker.
func ReadMarker(dir string) (Marker, bool) {
	var m Marker
	raw, err := os.ReadFile(filepath.Join(dir, MarkerName))
	if err != nil || json.Unmarshal(raw, &m) != nil || m.Version == "" {
		return Marker{}, false
	}
	return m, true
}

// WriteMarker writes dir's marker.
func WriteMarker(dir string, m Marker) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, MarkerName), raw, 0o644)
}
