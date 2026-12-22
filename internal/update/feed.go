// Package update finds new versions of MyPlayerGO on GitHub Releases,
// downloads the installer of one and hands it over to a helper process that
// installs it silently and starts the app again.
//
// A release carries MyPlayerGO-<version>-windows-x64-setup.exe (and
// MyPlayerGO-<version>-macos-arm64.dmg / macos-x64.dmg) with its SHA-256: GitHub's
// own asset digest, or a <installer>.sha256 / SHA256SUMS.txt asset
// (scripts/README.md).
package update

import (
	"bufio"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo"
)

// ErrNoRelease: the feed has no release (GitHub answers 404 when none is
// published, and for a private repository).
var ErrNoRelease = errors.New("no release published")

// ErrUnreachable: the feed could not be read now (offline, rate limited,
// server trouble). Checking again later may work.
var ErrUnreachable = errors.New("update feed unreachable")

// Feed is where releases are looked up: MPG_UPDATE_FEED (a URL answering like
// GitHub's "latest release" API, for tests), else the repository's latest
// release.
func Feed() string {
	if f := strings.TrimSpace(os.Getenv("MPG_UPDATE_FEED")); f != "" {
		return f
	}
	return "https://api.github.com/repos/" + buildinfo.Repo + "/releases/latest"
}

// Asset is the installer of a release.
type Asset struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Release is a published version.
type Release struct {
	Version   string    `json:"version"`
	Tag       string    `json:"tag"`
	Notes     string    `json:"notes"`
	PageURL   string    `json:"pageUrl"`
	Published time.Time `json:"published"`
	// Asset is nil when the release has no installer for the current platform.
	Asset *Asset `json:"asset,omitempty"`
}

type ghAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
}

type ghRelease struct {
	Tag        string    `json:"tag_name"`
	Name       string    `json:"name"`
	Body       string    `json:"body"`
	HTMLURL    string    `json:"html_url"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	Published  time.Time `json:"published_at"`
	Assets     []ghAsset `json:"assets"`
}

var (
	winSetupName = regexp.MustCompile(`(?i)^MyPlayerGO-v?(\d+\.\d+\.\d+[0-9A-Za-z.+-]*)-windows-(x64|arm64)-setup\.exe$`)
	macDmgName   = regexp.MustCompile(`(?i)^MyPlayerGO-v?(\d+\.\d+\.\d+[0-9A-Za-z.+-]*)-macos-(arm64|x64|amd64|universal)\.dmg$`)
)

// matchAsset reports whether name is an installable update asset for
// (goos, goarch) matching version, and returns a preference rank (higher is
// preferred, e.g. native arch over universal).
func matchAsset(name, version, goos, goarch string) int {
	switch goos {
	case "windows":
		m := winSetupName.FindStringSubmatch(name)
		if m == nil || !strings.EqualFold(m[1], version) {
			return 0
		}
		// Windows names its 64-bit x86 "x64".
		if want := map[string]string{"amd64": "x64", "arm64": "arm64"}[goarch]; strings.EqualFold(m[2], want) {
			return 2
		}
	case "darwin":
		m := macDmgName.FindStringSubmatch(name)
		if m == nil || !strings.EqualFold(m[1], version) {
			return 0
		}
		arch := strings.ToLower(m[2])
		if arch == goarch || (goarch == "amd64" && arch == "x64") {
			return 2
		}
		if arch == "universal" {
			return 1
		}
	}
	return 0
}

// nativeArch returns the CPU architecture to request updates for. On macOS,
// an x86_64 binary running under Rosetta 2 on Apple Silicon (sysctl.proc_translated == 1)
// upgrades to the native arm64 package instead of staying on x64.
func nativeArch(goos, goarch string, translated func() bool) string {
	if goos == "darwin" && goarch == "amd64" && translated != nil && translated() {
		return "arm64"
	}
	return goarch
}

func isRosettaTranslated() bool {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "amd64" {
		return false
	}
	out, err := exec.Command("/usr/sbin/sysctl", "-in", "sysctl.proc_translated").Output()
	return err == nil && strings.TrimSpace(string(out)) == "1"
}

// Latest reads the newest release from feed for the current platform.
func Latest(ctx context.Context, hc *http.Client, feed string) (*Release, error) {
	return LatestFor(ctx, hc, feed, runtime.GOOS, nativeArch(runtime.GOOS, runtime.GOARCH, isRosettaTranslated))
}

// LatestFor reads the newest release from feed and selects the asset for
// (goos, goarch).
func LatestFor(ctx context.Context, hc *http.Client, feed, goos, goarch string) (*Release, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, feed, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "MyPlayerGO/"+buildinfo.Version)
	resp, err := hc.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return nil, ErrNoRelease
	case resp.StatusCode != http.StatusOK:
		return nil, fmt.Errorf("%w: HTTP %d", ErrUnreachable, resp.StatusCode)
	}
	var gr ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&gr); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	// A draft, a pre-release, or a tag that is no version (the extension
	// catalogue's "extensions" release) is not an app release. GitHub's
	// releases/latest never returns pre-releases; a feed of another shape
	// might.
	if gr.Draft || gr.Prerelease || gr.Tag == "" {
		return nil, ErrNoRelease
	}
	if _, ok := parse(gr.Tag); !ok {
		return nil, ErrNoRelease
	}
	rel := &Release{
		Version:   strings.TrimPrefix(strings.TrimPrefix(gr.Tag, "v"), "V"),
		Tag:       gr.Tag,
		Notes:     strings.TrimSpace(gr.Body),
		PageURL:   gr.HTMLURL,
		Published: gr.Published,
	}
	bestRank := 0
	for _, a := range gr.Assets {
		rank := matchAsset(a.Name, rel.Version, goos, goarch)
		if rank <= bestRank {
			continue
		}
		bestRank = rank
		rel.Asset = &Asset{Name: a.Name, URL: a.URL, Size: a.Size}
		if d, ok := strings.CutPrefix(a.Digest, "sha256:"); ok && validSHA(d) {
			rel.Asset.SHA256 = strings.ToLower(d)
		}
	}
	if rel.Asset != nil && rel.Asset.SHA256 == "" {
		rel.Asset.SHA256 = findChecksum(ctx, hc, gr.Assets, rel.Asset.Name)
	}
	return rel, nil
}

// findChecksum reads the installer's SHA-256 from a checksum asset:
// <installer>.sha256 or SHA256SUMS(.txt), in sha256sum's format.
func findChecksum(ctx context.Context, hc *http.Client, assets []ghAsset, name string) string {
	for _, want := range []string{name + ".sha256", "SHA256SUMS.txt", "SHA256SUMS", "checksums.txt"} {
		for _, a := range assets {
			if !strings.EqualFold(a.Name, want) || a.Size > 64<<10 {
				continue
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
			if err != nil {
				continue
			}
			req.Header.Set("User-Agent", "MyPlayerGO/"+buildinfo.Version)
			resp, err := hc.Do(req)
			if err != nil {
				continue
			}
			sum := parseChecksums(io.LimitReader(resp.Body, 64<<10), name)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK && sum != "" {
				return sum
			}
		}
	}
	return ""
}

// parseChecksums finds name's hash in "<hex>  <name>" lines; a lone hash
// (a .sha256 file of one file) counts too.
func parseChecksums(r io.Reader, name string) string {
	sc := bufio.NewScanner(r)
	lone := ""
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 0 || !validSHA(f[0]) {
			continue
		}
		if len(f) == 1 {
			lone = strings.ToLower(f[0])
			continue
		}
		if strings.EqualFold(strings.TrimPrefix(f[len(f)-1], "*"), name) {
			return strings.ToLower(f[0])
		}
	}
	return lone
}

func validSHA(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// Newer reports whether version a is newer than b (x.y.z, an optional
// -prerelease sorting before its release). Anything that is not a version,
// such as "dev", is older than every version.
func Newer(a, b string) bool { return compare(a, b) > 0 }

func compare(a, b string) int {
	pa, oka := parse(a)
	pb, okb := parse(b)
	switch {
	case !oka && !okb:
		return 0
	case !oka:
		return -1
	case !okb:
		return 1
	}
	for i := range 3 {
		if pa.n[i] != pb.n[i] {
			if pa.n[i] > pb.n[i] {
				return 1
			}
			return -1
		}
	}
	switch {
	case pa.pre == pb.pre:
		return 0
	case pa.pre == "":
		return 1
	case pb.pre == "":
		return -1
	}
	return comparePre(pa.pre, pb.pre)
}

type semver struct {
	n   [3]int
	pre string
}

func parse(v string) (semver, bool) {
	v = strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(v), "v"), "V")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	var s semver
	core := v
	if i := strings.IndexByte(v, '-'); i >= 0 {
		core, s.pre = v[:i], v[i+1:]
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return s, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return s, false
		}
		s.n[i] = n
	}
	return s, true
}

// comparePre orders prerelease identifiers as SemVer does.
func comparePre(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) && i < len(bs); i++ {
		na, ea := strconv.Atoi(as[i])
		nb, eb := strconv.Atoi(bs[i])
		switch {
		case ea == nil && eb == nil:
			if na != nb {
				if na > nb {
					return 1
				}
				return -1
			}
		case ea == nil:
			return -1
		case eb == nil:
			return 1
		default:
			if c := strings.Compare(as[i], bs[i]); c != 0 {
				return c
			}
		}
	}
	switch {
	case len(as) > len(bs):
		return 1
	case len(as) < len(bs):
		return -1
	}
	return 0
}
