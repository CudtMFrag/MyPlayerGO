package iptv

import (
	"context"
	"errors"
	"image"
	_ "image/gif" // logo formats
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	_ "golang.org/x/image/webp"
)

// Logo tones: how a channel logo's ink reads, so the page can pick the
// tile behind it. Many logos are drawn for TV screens: white marks on a
// clear background vanish on a light tile, black ones on a dark tile.
const (
	ToneLight  = "light"  // light ink on clear: wants a dark plate
	ToneDark   = "dark"   // dark ink on clear: wants a light plate
	ToneOpaque = "opaque" // the logo brings its own background
	ToneMixed  = "mixed"  // coloured: either tile works
)

// ToneOf classifies an image by its alpha-weighted luminance.
func ToneOf(img image.Image) string {
	b := img.Bounds()
	if b.Empty() {
		return ""
	}
	// Sample on a grid of at most 64×64 points.
	stepX, stepY := max(1, b.Dx()/64), max(1, b.Dy()/64)
	var n, cover, light, dark float64
	for y := b.Min.Y; y < b.Max.Y; y += stepY {
		for x := b.Min.X; x < b.Max.X; x += stepX {
			r, g, bl, a := img.At(x, y).RGBA()
			n++
			if a < 0x1000 {
				continue
			}
			al := float64(a) / 0xffff
			cover += al
			// Un-premultiply, then Rec. 709 luma on the sRGB values.
			lum := (0.2126*float64(r) + 0.7152*float64(g) + 0.0722*float64(bl)) / float64(a)
			// Yellow and orange TV marks (~0.7) read as light too: they
			// fade on a light tile like white ones.
			if lum > 0.66 {
				light += al
			} else if lum < 0.25 {
				dark += al
			}
		}
	}
	if n == 0 || cover == 0 {
		return ""
	}
	switch {
	case cover/n > 0.92:
		return ToneOpaque
	case light/cover > 0.72:
		return ToneLight
	case dark/cover > 0.72:
		return ToneDark
	}
	return ToneMixed
}

var tones = struct {
	sync.Mutex
	m    map[string]string
	wait map[string]chan struct{}
	sem  chan struct{}
}{m: map[string]string{}, wait: map[string]chan struct{}{}, sem: make(chan struct{}, 4)}

var logoClient = &http.Client{Timeout: 12 * time.Second}

// LogoTone fetches a logo (http(s), at most 4 MB) and classifies it; ""
// when it can't be read (SVG, an error). Results are kept for the run.
func LogoTone(ctx context.Context, u, ua string) string {
	low := strings.ToLower(u)
	if !strings.HasPrefix(low, "http://") && !strings.HasPrefix(low, "https://") {
		return ""
	}
	for {
		tones.Lock()
		if t, ok := tones.m[u]; ok {
			tones.Unlock()
			return t
		}
		if ch, ok := tones.wait[u]; ok {
			tones.Unlock()
			select {
			case <-ch:
				continue
			case <-ctx.Done():
				return ""
			}
		}
		ch := make(chan struct{})
		tones.wait[u] = ch
		tones.Unlock()

		t, err := fetchTone(ctx, u, ua)
		tones.Lock()
		if err == nil || !errors.Is(err, context.Canceled) {
			tones.m[u] = t
		}
		delete(tones.wait, u)
		tones.Unlock()
		close(ch)
		return t
	}
}

func fetchTone(ctx context.Context, u, ua string) (string, error) {
	select {
	case tones.sem <- struct{}{}:
		defer func() { <-tones.sem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", firstNonEmpty(ua, DefaultUserAgent))
	resp, err := logoClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return "", errors.New(resp.Status)
	}
	img, _, err := image.Decode(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", err
	}
	return ToneOf(img), nil
}
