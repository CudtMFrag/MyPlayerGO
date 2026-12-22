package mpv

// Dolby Vision on the playing file: mpv (v0.42+) plays a profile 7 film's
// enhancement layer by itself — a second decoder, frames paired with the
// base layer and composed by libplacebo with the RPU's NLQ, on by default
// (vf format's enhancement-layer=yes; the app's @mpgclip format filter keeps
// it). What the app adds is the label: whether the EL is a FEL or a MEL,
// and the profile itself when mpv only puts it on the hidden EL track (a
// Blu-ray m2ts), both read from the source's RPUs (dovi.go).

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/streamua"
)

type doviState struct {
	path string
	info DoviInfo
}

// sniffDovi reads the start of req's source for its RPUs and folds what
// they say into the snapshot. It waits a moment so mpv opens the file first.
func (c *Controller) sniffDovi(req PlayRequest) {
	c.mu.Lock()
	c.dovi = doviState{path: req.Path}
	c.mu.Unlock()
	src := req.Path
	if req.BlurayMenu && req.DiscDevice != "" {
		src = req.DiscDevice
	}
	go func() {
		time.Sleep(1500 * time.Millisecond)
		info, err := sniffDoviSource(src)
		if err != nil || info.Profile == 0 {
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.dovi.path != req.Path || c.currentReq.Path != req.Path {
			return // another file is playing now
		}
		c.dovi.info = info
		c.setHdrFormat(&c.snap)
		c.dirty = true
	}()
}

// setHdrFormat sets s's HDR label from mpv's view plus the RPU's. c.mu held.
func (c *Controller) setHdrFormat(s *LiveSnapshot) {
	if s.DoviProfile == 0 && c.dovi.path == s.Path {
		s.DoviProfile = c.dovi.info.Profile
	}
	el := ""
	if c.dovi.path == s.Path && c.dovi.info.Profile == s.DoviProfile {
		el = c.dovi.info.EL
	}
	s.DoviEL = el
	s.HdrFormat = withDoviEL(hdrFormatOf(s.DoviProfile, s.Transfer, c.hdr10Plus), s.DoviProfile, el)
}

// SetDoviEL toggles Dolby Vision Profile 7 enhancement-layer composition
// (BL+EL+RPU via libplacebo NLQ vs BL+RPU only, useful for live FEL A/B testing).
func (c *Controller) SetDoviEL(enabled bool) error {
	c.mu.Lock()
	c.doviELDisabled = !enabled
	c.snap.DoviELDisabled = !enabled
	c.dirty = true
	c.mu.Unlock()
	_ = c.send("vf", "remove", "@mpgel")
	if !enabled {
		return c.send("vf", "add", "@mpgel:format=enhancement-layer=no")
	}
	return nil
}

// withDoviEL appends a profile 7 film's EL kind: "DV P7 FEL", "DV P7 MEL".
func withDoviEL(format string, profile int, el string) string {
	if profile != 7 || el == "" {
		return format
	}
	return fmt.Sprintf("%s %s", format, el)
}

// sniffDoviProbe adds the RPU's word to a probed HEVC video.
func sniffDoviProbe(v *ProbeVideo, path string) {
	if !strings.EqualFold(v.Codec, "hevc") {
		return
	}
	info, err := sniffDoviSource(path)
	if err != nil || info.Profile == 0 {
		return
	}
	if v.DoviProfile == 0 {
		v.DoviProfile = info.Profile
	}
	if info.Profile == v.DoviProfile {
		v.DoviEL = info.EL
		v.HdrFormat = withDoviEL(hdrFormatOf(v.DoviProfile, v.Transfer, false), v.DoviProfile, info.EL)
	}
}

// parseEDLFirstTarget returns the first clip's URL/path from an mpv edl://
// string (such as a multi-clip Blu-ray title), or "" if not an EDL.
func parseEDLFirstTarget(edl string) string {
	if !strings.HasPrefix(strings.ToLower(edl), "edl://") {
		return ""
	}
	rest := edl[len("edl://"):]
	for len(rest) > 0 {
		if strings.HasPrefix(rest, "!") {
			if i := strings.IndexByte(rest, ';'); i >= 0 {
				rest = rest[i+1:]
				continue
			}
			return ""
		}
		if strings.HasPrefix(rest, "%") {
			rest = rest[1:]
			p := strings.IndexByte(rest, '%')
			if p <= 0 {
				return ""
			}
			n, err := strconv.Atoi(rest[:p])
			if err != nil || n <= 0 || p+1+n > len(rest) {
				return ""
			}
			return rest[p+1 : p+1+n]
		}
		// Plain segment until ',' or ';'
		end := strings.IndexAny(rest, ",;")
		if end < 0 {
			return rest
		}
		return rest[:end]
	}
	return ""
}

// sniffDoviSource opens what mpv plays for path — a local file, a local
// BDMV folder's largest clip, an EDL's first clip, or a stream on this
// machine's SMB gateway — and scans its start. Remote servers are left
// alone (it would compete with mpv for their bandwidth); ISOs too.
func sniffDoviSource(path string) (DoviInfo, error) {
	if first := parseEDLFirstTarget(path); first != "" {
		path = first
	}
	lower := strings.ToLower(path)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		u, err := url.Parse(path)
		if err != nil {
			return DoviInfo{}, err
		}
		if ip := net.ParseIP(u.Hostname()); !(u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()) {
			return DoviInfo{}, nil
		}
		req, err := http.NewRequest(http.MethodGet, path, nil)
		if err != nil {
			return DoviInfo{}, err
		}
		req.Header.Set("Range", fmt.Sprintf("bytes=0-%d", doviScanBytes-1))
		// As mpv asks: some drives tie a link to the client it was given to.
		if ua := streamua.For(path); ua != "" {
			req.Header.Set("User-Agent", ua)
		} else {
			req.Header.Set("User-Agent", "libmpv")
		}
		resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req)
		if err != nil {
			return DoviInfo{}, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
			return DoviInfo{}, fmt.Errorf("dovi sniff: %s", resp.Status)
		}
		return ScanDovi(resp.Body, doviScanBytes)
	}
	if strings.Contains(lower, "://") {
		return DoviInfo{}, nil
	}
	file := path
	if fi, err := os.Stat(path); err == nil && fi.IsDir() {
		file = largestBDClip(path)
	} else if strings.HasSuffix(lower, ".iso") {
		return DoviInfo{}, nil
	}
	if file == "" {
		return DoviInfo{}, nil
	}
	f, err := os.Open(file)
	if err != nil {
		return DoviInfo{}, err
	}
	defer f.Close()
	return ScanDovi(io.Reader(f), doviScanBytes)
}

// largestBDClip is a BDMV folder's (or its parent's) biggest STREAM/*.m2ts:
// the main feature's clip, which is what carries its Dolby Vision.
func largestBDClip(dir string) string {
	for _, d := range []string{filepath.Join(dir, "STREAM"), filepath.Join(dir, "BDMV", "STREAM")} {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		best, size := "", int64(0)
		for _, e := range entries {
			if !strings.EqualFold(filepath.Ext(e.Name()), ".m2ts") {
				continue
			}
			if fi, err := e.Info(); err == nil && fi.Size() > size {
				best, size = filepath.Join(d, e.Name()), fi.Size()
			}
		}
		if best != "" {
			return best
		}
	}
	return ""
}
