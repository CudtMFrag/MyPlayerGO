package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/streamua"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// ProbeMedia reads a file's media information (streams, HDR, chapters)
// with the bundled MediaInfo, or a hidden mpv when MediaInfo is missing or
// can't read it. path is what the library stores (smb://, a WebDAV or
// media-server URL, or a local path). Report carries the 媒体信息 sheet.
func (a *AppAPI) ProbeMedia(serverID, path string) (mpv.ProbeResult, error) {
	req, err := a.resolvePlayable(mpv.PlayRequest{Path: path, ServerID: serverID, ForceDirect: true, HasBlurayMenu: strings.HasSuffix(strings.ToLower(path), ".iso") || strings.Contains(strings.ToLower(path), "bdmv")})
	if err != nil {
		return mpv.ProbeResult{}, err
	}
	if req.ChaptersFile != "" {
		defer os.Remove(req.ChaptersFile)
	}
	// A folder (no video extension, even with dots in its name such as
	// "...TrueHD.7.1.Atmos-TMT") may be a BDMV disc: retry via disc detection.
	if len(req.DiscStreams) == 0 && req.DiscDevice == "" && (strings.HasPrefix(strings.ToLower(path), "smb://") || strings.HasPrefix(strings.ToLower(path), "http://") || strings.HasPrefix(strings.ToLower(path), "https://") || a.isRemoteFSPath(serverID, path)) && !vfs.IsVideoFile(path) {
		if dreq, handled, derr := a.resolveDiscPlayable(mpv.PlayRequest{Path: path, DisplayPath: path, ServerID: serverID, ForceDirect: true, HasBlurayMenu: true}); handled && derr == nil {
			if dreq.ChaptersFile != "" {
				defer os.Remove(dreq.ChaptersFile)
			}
			req = dreq
		}
	}
	target := req.Path
	if req.DiscDevice != "" {
		target = req.DiscDevice
	}
	name := mediaDisplayPath(path, func(id string) string {
		if srv, ok := a.serverByID(id); ok {
			return vfs.EndpointOf(srv).Host
		}
		return ""
	})
	if res, ok := a.probeWithMediaInfo(req, target, name); ok {
		return res, nil
	}
	res, err := a.mpv.ProbeDisc(target, req.DiscStreams)
	if err != nil {
		return res, err
	}
	if len(req.DiscTitles) > 0 {
		res.Format = "BDMV"
		if res.Chapters == 0 {
			res.Chapters = req.DiscTitles[0].Chapters
		}
		if res.DurationSec <= 0 {
			res.DurationSec = req.DiscTitles[0].Duration
		}
	}
	res.Report = reportFromProbe(res, name, req)
	return res, nil
}

// MediaServerDetail returns a Jellyfin/Emby item's details for its page.
func (a *AppAPI) MediaServerDetail(serverID, itemID string) (vfs.ItemDetail, error) {
	srv, ok := a.serverByID(serverID)
	if !ok {
		return vfs.ItemDetail{}, errors.New(i18n.T("svc.err.serverNotFound"))
	}
	return vfs.MediaServerDetail(srv, a.gateway.BaseURL, itemID)
}

// RevealInExplorer opens the system file manager with a local file selected.
func (a *AppAPI) RevealInExplorer(path string) error {
	if _, err := os.Stat(path); err != nil {
		if runtime.GOOS == "darwin" {
			return errors.New(i18n.T("svc.err.revealLocalOnlyFinder"))
		}
		return errors.New(i18n.T("svc.err.revealLocalOnly"))
	}
	return revealInFileManager(path)
}

/* ---------- Speed test ---------- */

// SpeedTestProgress is pushed to the library window while a test runs.
type SpeedTestProgress struct {
	ID        int64   `json:"id"`
	Phase     string  `json:"phase"` // finding, latency, reading, done, error
	File      string  `json:"file"`
	LatencyMs float64 `json:"latencyMs"`
	Bytes     int64   `json:"bytes"`
	ElapsedMs int64   `json:"elapsedMs"`
	MBps      float64 `json:"mbps"` // megabytes per second
	PeakMBps  float64 `json:"peakMbps"`
	Error     string  `json:"error,omitempty"`
}

var SpeedTestEvent = mygo.NewEvent[SpeedTestProgress]("myplayergo:speedtest")

var speedTest struct {
	mu     sync.Mutex
	seq    int64
	cancel context.CancelFunc
}

// SpeedTestStart measures how fast MyPlayerGO can read from a server: the
// round trip of a tiny read, then how much a few seconds of sustained,
// read-ahead style reading brings in. path is a file, or a folder (its
// largest video is used). Progress arrives as SpeedTestEvent; it returns
// the test's id.
func (a *AppAPI) SpeedTestStart(serverID, path string, isFile bool) int64 {
	speedTest.mu.Lock()
	if speedTest.cancel != nil {
		speedTest.cancel()
	}
	speedTest.seq++
	id := speedTest.seq
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	speedTest.cancel = cancel
	speedTest.mu.Unlock()
	go func() {
		defer cancel()
		a.runSpeedTest(ctx, id, serverID, path, isFile)
	}()
	return id
}

// SpeedTestCancel stops a running test.
func (a *AppAPI) SpeedTestCancel() {
	speedTest.mu.Lock()
	if speedTest.cancel != nil {
		speedTest.cancel()
		speedTest.cancel = nil
	}
	speedTest.mu.Unlock()
}

func (a *AppAPI) emitSpeed(p SpeedTestProgress) {
	a.mu.Lock()
	w := a.mainWin
	a.mu.Unlock()
	if w != nil && !w.IsDestroyed() {
		_ = SpeedTestEvent.Emit(w, p)
	}
}

func (a *AppAPI) runSpeedTest(ctx context.Context, id int64, serverID, path string, isFile bool) {
	fail := func(msg string) {
		a.emitSpeed(SpeedTestProgress{ID: id, Phase: "error", Error: msg})
	}
	a.emitSpeed(SpeedTestProgress{ID: id, Phase: "finding"})
	target, name := path, displayFileName(path)
	if !isFile {
		f, n, err := a.largestVideo(ctx, serverID, path)
		if err != nil {
			fail(err.Error())
			return
		}
		target, name = f, n
	}
	req, err := a.resolvePlayable(mpv.PlayRequest{Path: target, ServerID: serverID, ForceDirect: true})
	if err != nil {
		fail(err.Error())
		return
	}
	if req.ChaptersFile != "" {
		defer os.Remove(req.ChaptersFile)
	}
	src := req.Path
	if strings.HasPrefix(src, "edl://") {
		// Extract the first clip URL from edl://!no_chapters;%<len>%<url>,...
		if i := strings.Index(src, ";%"); i >= 0 {
			rest := src[i+2:]
			if p := strings.IndexByte(rest, '%'); p > 0 {
				var n int
				if _, serr := fmt.Sscan(rest[:p], &n); serr == nil && n > 0 && p+1+n <= len(rest) {
					src = rest[p+1 : p+1+n]
				}
			}
		}
	}
	local := !strings.HasPrefix(src, "http://") && !strings.HasPrefix(src, "https://")

	// Latency: the median of a few one-byte reads.
	a.emitSpeed(SpeedTestProgress{ID: id, Phase: "latency", File: name})
	size, err := sourceSize(ctx, src, local)
	if err != nil {
		fail(vfs.Humanize(err, 0).Error())
		return
	}
	var lat []float64
	for i := 0; i < 4 && ctx.Err() == nil; i++ {
		off := size / 5 * int64(i+1) % max64(size, 1)
		t0 := time.Now()
		if _, err := readRange(ctx, src, local, off, 1, io.Discard); err != nil {
			fail(vfs.Humanize(err, 0).Error())
			return
		}
		lat = append(lat, float64(time.Since(t0).Microseconds())/1000)
	}
	sort.Float64s(lat)
	latency := lat[len(lat)/2]

	// Throughput: two readers taking 4 MiB chunks in order from 10% into
	// the file, as the player's read-ahead does, for six seconds.
	const chunk = 4 << 20
	start := size / 10
	var next atomic.Int64
	next.Store(start)
	var total atomic.Int64
	readCtx, stop := context.WithTimeout(ctx, 6*time.Second)
	defer stop()
	var wg sync.WaitGroup
	var readErr atomic.Value
	for r := 0; r < 2; r++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for readCtx.Err() == nil {
				off := next.Add(chunk) - chunk
				if off >= size {
					return
				}
				n := int64(chunk)
				if off+n > size {
					n = size - off
				}
				got, err := readRange(readCtx, src, local, off, n, countWriter{&total})
				_ = got
				if err != nil && readCtx.Err() == nil {
					readErr.Store(err)
					return
				}
			}
		}()
	}
	t0 := time.Now()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	var peak, lastBytes float64
	lastAt := t0
	report := func(phase string) SpeedTestProgress {
		el := time.Since(t0)
		b := total.Load()
		mb := float64(b) / (1 << 20) / el.Seconds()
		now := time.Now()
		if dt := now.Sub(lastAt).Seconds(); dt > 0.2 {
			inst := (float64(b) - lastBytes) / (1 << 20) / dt
			if inst > peak {
				peak = inst
			}
			lastBytes, lastAt = float64(b), now
		}
		return SpeedTestProgress{ID: id, Phase: phase, File: name, LatencyMs: latency, Bytes: b, ElapsedMs: el.Milliseconds(), MBps: mb, PeakMBps: peak}
	}
loop:
	for {
		select {
		case <-done:
			break loop
		case <-ticker.C:
			a.emitSpeed(report("reading"))
		}
	}
	if ctx.Err() != nil && total.Load() == 0 {
		fail(i18n.T("svc.err.speedCancelled"))
		return
	}
	if e, ok := readErr.Load().(error); ok && total.Load() == 0 {
		fail(vfs.Humanize(e, 0).Error())
		return
	}
	a.emitSpeed(report("done"))
}

func max64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

type countWriter struct{ n *atomic.Int64 }

func (c countWriter) Write(p []byte) (int, error) {
	c.n.Add(int64(len(p)))
	return len(p), nil
}

var speedClient = &http.Client{Timeout: 0, Transport: streamua.Transport{}}

func sourceSize(ctx context.Context, src string, local bool) (int64, error) {
	if local {
		fi, err := os.Stat(src)
		if err != nil {
			return 0, err
		}
		if fi.Size() < 1<<20 {
			return 0, errors.New(i18n.T("svc.err.speedTooSmall"))
		}
		return fi.Size(), nil
	}
	req, err := http.NewRequestWithContext(ctx, "GET", src, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Range", "bytes=0-0")
	resp, err := speedClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 400 {
		return 0, errors.New(i18n.T("svc.err.serverHttp", resp.StatusCode))
	}
	// Content-Range: bytes 0-0/123456
	if cr := resp.Header.Get("Content-Range"); cr != "" {
		if i := strings.LastIndex(cr, "/"); i >= 0 {
			var n int64
			if _, err := fmt.Sscan(cr[i+1:], &n); err == nil && n > 0 {
				return n, nil
			}
		}
	}
	if resp.ContentLength > 1<<20 {
		return resp.ContentLength, nil
	}
	return 0, errors.New(i18n.T("svc.err.speedNoRange"))
}

func readRange(ctx context.Context, src string, local bool, off, n int64, w io.Writer) (int64, error) {
	if local {
		f, err := os.Open(src)
		if err != nil {
			return 0, err
		}
		defer f.Close()
		return io.Copy(w, io.NewSectionReader(f, off, n))
	}
	req, err := http.NewRequestWithContext(ctx, "GET", src, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+n-1))
	resp, err := speedClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return 0, errors.New(i18n.T("svc.err.serverHttp", resp.StatusCode))
	}
	return io.Copy(w, io.LimitReader(resp.Body, n))
}

// displayFileName is a file's name to show: for a URL its last path part
// without the query (a media server's query carries the access token), and
// nothing when that part is a generic endpoint such as "stream".
func displayFileName(p string) string {
	if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
		if i := strings.IndexAny(p, "?#"); i >= 0 {
			p = p[:i]
		}
		base := p[strings.LastIndex(p, "/")+1:]
		if u, err := url.PathUnescape(base); err == nil {
			base = u
		}
		switch strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base))) {
		case "stream", "download", "original", "master", "":
			return ""
		}
		return base
	}
	return filepath.Base(p)
}

// largestVideo finds the biggest video under a folder (a few levels down).
func (a *AppAPI) largestVideo(ctx context.Context, serverID, root string) (string, string, error) {
	type found struct {
		path, name string
		size       int64
	}
	var best found
	queue := []string{root}
	visited := 0
	deadline := time.Now().Add(8 * time.Second)
	for len(queue) > 0 && visited < 40 && time.Now().Before(deadline) && ctx.Err() == nil {
		p := queue[0]
		queue = queue[1:]
		visited++
		var l vfs.Listing
		var err error
		if srv, ok := a.serverByID(serverID); ok {
			l, err = vfs.ListDir(srv, a.gateway.BaseURL, p)
		} else {
			l, err = a.ListLocalDirectory(serverID, p)
		}
		if err != nil {
			if visited == 1 {
				return "", "", err
			}
			continue
		}
		for _, e := range l.Entries {
			if e.Media != nil {
				if e.Size > best.size || best.path == "" {
					target := e.Media.Path
					if e.Media.StreamURL != "" && !strings.Contains(e.Media.StreamURL, "/stream/") {
						target = e.Media.StreamURL
					}
					best = found{target, e.Name, e.Size}
				}
			} else if e.Kind == "folder" || e.Kind == "share" || e.Kind == "library" || e.Kind == "series" || e.Kind == "season" {
				queue = append(queue, e.Path)
			}
		}
		if best.path != "" && best.size > 2<<30 {
			break // big enough to measure with
		}
	}
	if best.path == "" {
		return "", "", errors.New(i18n.T("svc.err.speedNoVideo"))
	}
	return best.path, best.name, nil
}
