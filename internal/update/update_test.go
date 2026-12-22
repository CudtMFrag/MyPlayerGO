package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"0.2.0", "0.1.0", true},
		{"v0.10.0", "0.9.9", true},
		{"0.1.0", "0.1.0", false},
		{"0.1.0", "0.2.0", false},
		{"1.0.0", "1.0.0-beta.2", true},
		{"1.0.0-beta.10", "1.0.0-beta.2", true},
		{"1.0.0-beta", "1.0.0-alpha", true},
		{"0.1.0", "dev", true},
		{"dev", "0.1.0", false},
		{"garbage", "dev", false},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestParseChecksums(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	other := strings.Repeat("cd", 32)
	in := other + "  other.exe\n" + strings.ToUpper(sum) + " *MyPlayerGO-0.2.0-windows-x64-setup.exe\n"
	if got := parseChecksums(strings.NewReader(in), "MyPlayerGO-0.2.0-windows-x64-setup.exe"); got != sum {
		t.Fatalf("got %q", got)
	}
	if got := parseChecksums(strings.NewReader(sum+"\n"), "x.exe"); got != sum {
		t.Fatalf("lone hash: %q", got)
	}
}

func sha(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func TestLatest(t *testing.T) {
	payload := []byte("installer bytes")
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/none", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/limited", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusForbidden) })
	mux.HandleFunc("/digest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v0.2.0","body":"notes","html_url":"https://example.invalid/r","assets":[
			{"name":"MyPlayerGO-0.1.9-windows-x64-setup.exe","browser_download_url":"%[1]s/old","size":1},
			{"name":"MyPlayerGO-0.2.0-windows-x64-setup.exe","browser_download_url":"%[1]s/setup","size":%[2]d,"digest":"sha256:%[3]s"},
			{"name":"MyPlayerGO-0.2.0-macos-arm64.zip","browser_download_url":"%[1]s/mac-zip-ignored","size":%[2]d,"digest":"sha256:%[3]s"},
			{"name":"MyPlayerGO-0.2.0-macos-arm64.dmg","browser_download_url":"%[1]s/mac-arm64","size":%[2]d,"digest":"sha256:%[3]s"},
			{"name":"MyPlayerGO-0.2.0-macos-universal.dmg","browser_download_url":"%[1]s/mac-uni","size":%[2]d,"digest":"sha256:%[3]s"}]}`, srv.URL, len(payload), sha(payload))
	})
	mux.HandleFunc("/mac-dual", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v0.2.0","assets":[
			{"name":"MyPlayerGO-0.2.0-macos-arm64.dmg","browser_download_url":"%[1]s/mac-arm64","size":%[2]d,"digest":"sha256:%[3]s"},
			{"name":"MyPlayerGO-0.2.0-macos-x64.dmg","browser_download_url":"%[1]s/mac-x64","size":%[2]d,"digest":"sha256:%[3]s"},
			{"name":"MyPlayerGO-0.2.0-macos-universal.dmg","browser_download_url":"%[1]s/mac-uni","size":%[2]d,"digest":"sha256:%[3]s"}]}`, srv.URL, len(payload), sha(payload))
	})
	mux.HandleFunc("/sumfile", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"0.3.0","assets":[
			{"name":"MyPlayerGO-0.3.0-windows-x64-setup.exe","browser_download_url":"%[1]s/setup","size":%[2]d},
			{"name":"MyPlayerGO-0.3.0-windows-x64-setup.exe.sha256","browser_download_url":"%[1]s/sum","size":100},
			{"name":"MyPlayerGO-0.3.0-macos-arm64.dmg","browser_download_url":"%[1]s/mac-arm64","size":%[2]d},
			{"name":"MyPlayerGO-0.3.0-macos-arm64.dmg.sha256","browser_download_url":"%[1]s/macsum","size":100}]}`, srv.URL, len(payload))
	})
	mux.HandleFunc("/sum", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  MyPlayerGO-0.3.0-windows-x64-setup.exe\n", sha(payload))
	})
	mux.HandleFunc("/macsum", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  MyPlayerGO-0.3.0-macos-arm64.dmg\n", sha(payload))
	})
	// The extension catalogue's release: never an app version.
	mux.HandleFunc("/extensions", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"extensions","prerelease":true,"assets":[{"name":"extensions.json","browser_download_url":"%s/x","size":10}]}`, srv.URL)
	})
	mux.HandleFunc("/pre", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v9.0.0","prerelease":true,"assets":[]}`)
	})
	srv = httptest.NewServer(mux)
	defer srv.Close()
	ctx := context.Background()

	for _, p := range []string{"/extensions", "/pre"} {
		if _, err := Latest(ctx, srv.Client(), srv.URL+p); !errors.Is(err, ErrNoRelease) {
			t.Fatalf("%s: %v", p, err)
		}
	}

	if _, err := Latest(ctx, srv.Client(), srv.URL+"/none"); !errors.Is(err, ErrNoRelease) {
		t.Fatalf("404: %v", err)
	}
	if _, err := Latest(ctx, srv.Client(), srv.URL+"/limited"); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("403: %v", err)
	}
	if _, err := Latest(ctx, srv.Client(), "http://127.0.0.1:1/x"); !errors.Is(err, ErrUnreachable) {
		t.Fatalf("offline: %v", err)
	}
	rel, err := LatestFor(ctx, srv.Client(), srv.URL+"/digest", "windows", "amd64")
	if err != nil || rel.Version != "0.2.0" || rel.Asset == nil || rel.Asset.URL != srv.URL+"/setup" || rel.Asset.SHA256 != sha(payload) || rel.Notes != "notes" {
		t.Fatalf("windows digest release: %+v %v", rel, err)
	}
	rel, err = LatestFor(ctx, srv.Client(), srv.URL+"/digest", "darwin", "arm64")
	if err != nil || rel.Version != "0.2.0" || rel.Asset == nil || rel.Asset.URL != srv.URL+"/mac-arm64" || rel.Asset.SHA256 != sha(payload) {
		t.Fatalf("darwin arm64 digest release: %+v %v", rel, err)
	}
	rel, err = LatestFor(ctx, srv.Client(), srv.URL+"/digest", "darwin", "amd64")
	if err != nil || rel.Version != "0.2.0" || rel.Asset == nil || rel.Asset.URL != srv.URL+"/mac-uni" || rel.Asset.SHA256 != sha(payload) {
		t.Fatalf("darwin amd64 universal fallback: %+v %v", rel, err)
	}
	rel, err = LatestFor(ctx, srv.Client(), srv.URL+"/mac-dual", "darwin", "amd64")
	if err != nil || rel.Version != "0.2.0" || rel.Asset == nil || rel.Asset.URL != srv.URL+"/mac-x64" || rel.Asset.SHA256 != sha(payload) {
		t.Fatalf("darwin amd64 x64 native match: %+v %v", rel, err)
	}
	rel, err = LatestFor(ctx, srv.Client(), srv.URL+"/mac-dual", "darwin", "arm64")
	if err != nil || rel.Version != "0.2.0" || rel.Asset == nil || rel.Asset.URL != srv.URL+"/mac-arm64" || rel.Asset.SHA256 != sha(payload) {
		t.Fatalf("darwin arm64 ignores x64: %+v %v", rel, err)
	}
	rel, err = LatestFor(ctx, srv.Client(), srv.URL+"/sumfile", "windows", "amd64")
	if err != nil || rel.Version != "0.3.0" || rel.Asset == nil || rel.Asset.SHA256 != sha(payload) {
		t.Fatalf("windows checksum file release: %+v %v", rel, err)
	}
	rel, err = LatestFor(ctx, srv.Client(), srv.URL+"/sumfile", "darwin", "arm64")
	if err != nil || rel.Version != "0.3.0" || rel.Asset == nil || rel.Asset.URL != srv.URL+"/mac-arm64" || rel.Asset.SHA256 != sha(payload) {
		t.Fatalf("darwin checksum file release: %+v %v", rel, err)
	}
}

func TestDownloadResumesAndVerifies(t *testing.T) {
	payload := bytes.Repeat([]byte("0123456789abcdef"), 64<<10) // 1 MiB
	var ranges []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ranges = append(ranges, r.Header.Get("Range"))
		http.ServeContent(w, r, "setup.exe", time.Time{}, bytes.NewReader(payload))
	}))
	defer srv.Close()
	dir := t.TempDir()
	dst := filepath.Join(dir, "setup.exe")
	// A part left by an interrupted download.
	if err := os.WriteFile(dst+".part", payload[:300_000], 0o644); err != nil {
		t.Fatal(err)
	}
	var last Progress
	if err := Download(context.Background(), srv.Client(), srv.URL, dst, int64(len(payload)), sha(payload), func(p Progress) { last = p }); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(dst)
	if !bytes.Equal(got, payload) {
		t.Fatal("downloaded file differs")
	}
	if len(ranges) != 1 || ranges[0] != "bytes=300000-" {
		t.Fatalf("ranges %v", ranges)
	}
	if last.Bytes != int64(len(payload)) || last.Total != int64(len(payload)) {
		t.Fatalf("progress %+v", last)
	}
	if _, err := os.Stat(dst + ".part"); !os.IsNotExist(err) {
		t.Fatal("part left behind")
	}

	// A wrong checksum deletes the download.
	dst2 := filepath.Join(dir, "bad.exe")
	err := Download(context.Background(), srv.Client(), srv.URL, dst2, int64(len(payload)), strings.Repeat("0", 64), nil)
	if !errors.Is(err, ErrChecksum) {
		t.Fatalf("bad sum: %v", err)
	}
	if _, err := os.Stat(dst2 + ".part"); !os.IsNotExist(err) {
		t.Fatal("bad part kept")
	}
	if _, err := os.Stat(dst2); !os.IsNotExist(err) {
		t.Fatal("bad file kept")
	}
}

// Windows installers are named by architecture, Windows' way (x64); the
// names releases used up to 0.0.16 and Macs' archives are not taken.
func TestMatchWindowsAsset(t *testing.T) {
	cases := []struct {
		name, arch string
		want       int
	}{
		{"MyPlayerGO-0.0.17-windows-x64-setup.exe", "amd64", 2},
		{"MyPlayerGO-0.0.17-windows-X64-Setup.exe", "amd64", 2},
		{"MyPlayerGO-0.0.17-windows-arm64-setup.exe", "amd64", 0},
		{"MyPlayerGO-0.0.17-windows-arm64-setup.exe", "arm64", 2},
		{"MyPlayerGO-0.0.18-windows-x64-setup.exe", "amd64", 0},
		{"MyPlayerGO-Setup-0.0.17.exe", "amd64", 0},
		{"MyPlayerGO-0.0.17-macos-arm64.dmg", "amd64", 0},
	}
	for _, c := range cases {
		if got := matchAsset(c.name, "0.0.17", "windows", c.arch); got != c.want {
			t.Errorf("%s on %s: %d, want %d", c.name, c.arch, got, c.want)
		}
	}
}

func TestMatchMacAsset(t *testing.T) {
	cases := []struct {
		name, arch string
		want       int
	}{
		{"MyPlayerGO-0.0.19-macos-arm64.dmg", "arm64", 2},
		{"MyPlayerGO-0.0.19-macos-x64.dmg", "arm64", 0},
		{"MyPlayerGO-0.0.19-macos-amd64.dmg", "arm64", 0},
		{"MyPlayerGO-0.0.19-macos-universal.dmg", "arm64", 1},
		{"MyPlayerGO-0.0.19-macos-x64.dmg", "amd64", 2},
		{"MyPlayerGO-0.0.19-macos-X64.dmg", "amd64", 2},
		{"MyPlayerGO-0.0.19-macos-amd64.dmg", "amd64", 2},
		{"MyPlayerGO-0.0.19-macos-arm64.dmg", "amd64", 0},
		{"MyPlayerGO-0.0.19-macos-universal.dmg", "amd64", 1},
		{"MyPlayerGO-0.0.19-macos-x64.zip", "amd64", 0},
		{"MyPlayerGO-0.0.18-macos-x64.dmg", "amd64", 0},
		{"MyPlayerGO-0.0.19-windows-x64-setup.exe", "amd64", 0},
	}
	for _, c := range cases {
		if got := matchAsset(c.name, "0.0.19", "darwin", c.arch); got != c.want {
			t.Errorf("%s on darwin/%s: %d, want %d", c.name, c.arch, got, c.want)
		}
	}
}

func TestNativeArchRosetta(t *testing.T) {
	yes := func() bool { return true }
	no := func() bool { return false }

	cases := []struct {
		goos, goarch string
		translated   func() bool
		want         string
	}{
		{"darwin", "amd64", no, "amd64"},
		{"darwin", "arm64", no, "arm64"},
		{"darwin", "amd64", yes, "arm64"},
		{"windows", "amd64", yes, "amd64"},
	}
	for _, c := range cases {
		if got := nativeArch(c.goos, c.goarch, c.translated); got != c.want {
			t.Errorf("nativeArch(%s, %s): got %s, want %s", c.goos, c.goarch, got, c.want)
		}
	}

	// Verify Rosetta-translated x64 binary resolves to arm64 asset on dual-arch release.
	rosettaArch := nativeArch("darwin", "amd64", yes)
	if got := matchAsset("MyPlayerGO-0.0.21-macos-arm64.dmg", "0.0.21", "darwin", rosettaArch); got != 2 {
		t.Errorf("rosetta should prefer arm64 dmg: got rank %d, want 2", got)
	}
	if got := matchAsset("MyPlayerGO-0.0.21-macos-x64.dmg", "0.0.21", "darwin", rosettaArch); got != 0 {
		t.Errorf("rosetta should not stay on x64 dmg: got rank %d, want 0", got)
	}
}
