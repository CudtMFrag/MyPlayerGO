//go:build darwin

package service

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

func TestDarwinPlatformHelpers(t *testing.T) {
	// Default download directory uses ~/Movies/MyPlayerGO.
	dl := defaultDownloadDir()
	if !strings.HasSuffix(dl, filepath.Join("Movies", "MyPlayerGO")) {
		t.Fatalf("defaultDownloadDir = %q, want .../Movies/MyPlayerGO", dl)
	}

	// Default screenshot and picture directories use ~/Pictures/MyPlayerGO and ~/Pictures.
	shot := defaultShotDir()
	if !filepath.IsAbs(shot) || !strings.HasSuffix(shot, filepath.Join("Pictures", "MyPlayerGO")) {
		t.Fatalf("defaultShotDir = %q, want absolute .../Pictures/MyPlayerGO", shot)
	}
	pics := userPicturesDir()
	if !filepath.IsAbs(pics) || !strings.HasSuffix(pics, "Pictures") {
		t.Fatalf("userPicturesDir = %q, want absolute .../Pictures", pics)
	}
	if got := expandUserPath("~/Library/Fonts/ASS"); !filepath.IsAbs(got) || !strings.HasSuffix(got, filepath.Join("Library", "Fonts", "ASS")) {
		t.Fatalf("expandUserPath = %q, want absolute ~/Library/Fonts/ASS", got)
	}

	// Disk free space reports positive bytes on a real directory.
	free, ok := freeBytes(t.TempDir())
	if !ok || free <= 0 {
		t.Fatalf("freeBytes = (%d, %v), want positive ok", free, ok)
	}

	// Local-file detection distinguishes local POSIX paths from remote server paths.
	if !isLocalFile("local", "/Users/example/movie.mkv") {
		t.Fatal("expected local POSIX path to be local")
	}
	if !isLocalFile("", "/Users/example/movie.mkv") {
		t.Fatal("expected empty-server POSIX path to be local")
	}
	if isLocalFile("srv-1", "/Movies/movie.mkv") {
		t.Fatal("expected remote server path not to be local")
	}
	if isLocalFile("local", "https://example.com/stream.m3u8") {
		t.Fatal("expected URL not to be local")
	}

	// Audio files never trigger video frame-thumbnail extraction.
	if vfs.IsAudioFile("/Users/example/song.flac") != true {
		t.Fatal("expected flac to be recognized as audio")
	}

	// macOS CJK subtitle fonts are discovered from system font folders.
	fonts := systemSubtitleFonts(false)
	if len(fonts) == 0 {
		t.Fatal("expected at least one macOS system subtitle font")
	}
	hasCJK := false
	for _, f := range fonts {
		if f.Family == "PingFang SC" || f.Family == "Hiragino Sans GB" || f.Family == "STHeiti" || f.Family == "Songti SC" {
			hasCJK = true
			break
		}
	}
	if !hasCJK {
		t.Fatalf("expected CJK subtitle font in %+v", fonts)
	}

	// System proxy resolver executes without error (direct or configured proxy).
	u, _ := url.Parse("https://example.com")
	if _, err := systemProxy(u); err != nil {
		t.Fatalf("systemProxy error: %v", err)
	}

	// System theme detection runs safely outside App.Run().
	_ = systemLight()
	_ = appsUseLightTheme()
	if _, err := os.Stat(t.TempDir()); err != nil {
		t.Fatal(err)
	}
}
