package mpv

import (
	"container/list"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/streamua"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/sysproc"
)

// thumbnailer draws the scrub preview: a second, hidden mpv with the same
// file open, paused, writing the frame it shows after each keyframe seek as
// a small JPEG. Thumbnails stay in memory only (a few hundred KB per film);
// nothing is written for good.
//
// Once a file plays, Warm starts the hidden mpv and walks a coarse grid of
// the timeline in the background (one frame at a time, at below-normal
// priority, pausing while the user hovers), so most hovers find a frame
// nearby at once; the exact frame follows a moment later.
type thumbnailer struct {
	exe string

	mu         sync.Mutex
	path       string
	cmd        *exec.Cmd
	conn       *cmdConn
	dir        string
	ipcCleanup func()
	cache      map[int][]byte
	order      *list.List // LRU of bucket keys
	pending    int        // the latest bucket asked for (older asks are dropped)
	busy       sync.Mutex // one seek at a time
	walkGen    int        // bumps to stop a running walk

	lastAsk atomic.Int64 // unix ms of the latest user request

	// procMu / stopGen let Close() kill an in-flight thumbnail mpv immediately
	// without waiting for ensureLocked()'s startup/waitNewFrame timeout.
	procMu   sync.Mutex
	liveProc *os.Process
	stopGen  atomic.Int64

	// ipt: the film is Dolby Vision profile 5, whose picture is coded in
	// IPTPQc2, not YCbCr: converted as if it were (swscale), it comes out
	// purple and green. Its frames go through FFmpeg's libplacebo filter
	// instead, which applies the RPU reshaping and maps it to SDR like the
	// player does (a few ms of GPU per 320 px frame, previews only).
	ipt bool
}

// setIPT picks the conversion for the next frames; a change restarts the
// hidden mpv (and drops the frames made the other way).
func (t *thumbnailer) setIPT(on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.ipt == on {
		return
	}
	t.ipt = on
	p := t.path
	t.resetLocked(p)
}

const (
	thumbCacheMax = 400
	thumbWidth    = 320
	// walkPoints bounds the background walk: a frame every 30 s of film,
	// between 24 and 120 of them.
	walkMin, walkMax = 24, 120
)

var errThumbStale = errors.New("superseded")

func newThumbnailer(exe string) *thumbnailer {
	return &thumbnailer{exe: exe, cache: map[int][]byte{}, order: list.New()}
}

// bucketOf rounds a time to the preview grid: every 2 s for short clips, up
// to every 10 s for long films (the frames are keyframes anyway).
func bucketOf(sec, duration float64) int {
	step := 2.0
	if duration > 600 {
		step = 5
	}
	if duration > 3600 {
		step = 10
	}
	return int(math.Round(sec/step) * step)
}

// Near returns the cached frame closest to sec, if one lies within reach
// (about half the walk's spacing), without decoding anything.
func (t *thumbnailer) Near(path string, sec, duration float64) []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.path != path || len(t.cache) == 0 {
		return nil
	}
	reach := math.Max(6, duration/float64(walkCount(duration))*0.75)
	best, bestD := -1, math.MaxFloat64
	for k := range t.cache {
		if d := math.Abs(float64(k) - sec); d < bestD {
			best, bestD = k, d
		}
	}
	if best < 0 || bestD > reach {
		return nil
	}
	return t.cache[best]
}

func walkCount(duration float64) int {
	n := int(duration / 30)
	if n < walkMin {
		n = walkMin
	}
	if n > walkMax {
		n = walkMax
	}
	return n
}

// Frame returns a JPEG of path near sec.
func (t *thumbnailer) Frame(path string, sec, duration float64) ([]byte, error) {
	t.lastAsk.Store(time.Now().UnixMilli())
	b := bucketOf(sec, duration)
	t.mu.Lock()
	if t.path != path {
		t.resetLocked(path)
	}
	if img, ok := t.cache[b]; ok {
		t.touchLocked(b)
		t.mu.Unlock()
		return img, nil
	}
	t.pending = b
	t.mu.Unlock()

	t.busy.Lock()
	defer t.busy.Unlock()
	t.mu.Lock()
	if t.pending != b {
		t.mu.Unlock()
		return nil, errThumbStale
	}
	t.mu.Unlock()
	return t.grab(path, b)
}

// grab decodes the frame of bucket b (busy held).
func (t *thumbnailer) grab(path string, b int) ([]byte, error) {
	t.mu.Lock()
	if t.path != path {
		t.mu.Unlock()
		return nil, errThumbStale
	}
	if img, ok := t.cache[b]; ok {
		t.mu.Unlock()
		return img, nil
	}
	if err := t.ensureLocked(); err != nil {
		t.mu.Unlock()
		return nil, err
	}
	conn, dir := t.conn, t.dir
	t.mu.Unlock()

	before := newestFile(dir)
	if _, err := conn.call(4*time.Second, "seek", float64(b), "absolute+keyframes"); err != nil {
		t.Close()
		return nil, err
	}
	img, err := waitNewFrame(dir, before, 5*time.Second, nil)
	if err != nil {
		return nil, err
	}
	t.mu.Lock()
	if t.path == path {
		if _, ok := t.cache[b]; !ok {
			t.cache[b] = img
			t.order.PushFront(b)
		}
		for t.order.Len() > thumbCacheMax {
			last := t.order.Back()
			t.order.Remove(last)
			delete(t.cache, last.Value.(int))
		}
	}
	t.mu.Unlock()
	return img, nil
}

// Warm opens path in the hidden mpv and fills a coarse grid of frames in
// the background, so the first hovers already find frames.
func (t *thumbnailer) Warm(path string, duration float64) {
	if duration <= 0 {
		return
	}
	t.mu.Lock()
	if t.path != path {
		t.resetLocked(path)
	}
	t.walkGen++
	gen := t.walkGen
	t.mu.Unlock()

	go func() {
		n := walkCount(duration)
		for i := 0; i < n; i++ {
			sec := (float64(i) + 0.5) * duration / float64(n)
			// Give way while the user is hovering the bar.
			for time.Now().UnixMilli()-t.lastAsk.Load() < 1200 {
				time.Sleep(300 * time.Millisecond)
				if !t.walking(path, gen) {
					return
				}
			}
			if !t.walking(path, gen) {
				return
			}
			b := bucketOf(sec, duration)
			t.busy.Lock()
			_, err := t.grab(path, b)
			t.busy.Unlock()
			if err != nil && !errors.Is(err, errThumbStale) {
				return
			}
			time.Sleep(180 * time.Millisecond)
		}
	}()
}

func (t *thumbnailer) walking(path string, gen int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.path == path && t.walkGen == gen
}

func (t *thumbnailer) touchLocked(b int) {
	for e := t.order.Front(); e != nil; e = e.Next() {
		if e.Value.(int) == b {
			t.order.MoveToFront(e)
			return
		}
	}
}

func (t *thumbnailer) resetLocked(path string) {
	t.stopLocked()
	t.walkGen++
	t.path = path
	t.cache = map[int][]byte{}
	t.order.Init()
}

func (t *thumbnailer) ensureLocked() error {
	if t.cmd != nil && t.conn != nil {
		return nil
	}
	gen := t.stopGen.Load()
	dir, err := os.MkdirTemp("", "myplayergo-thumbs-")
	if err != nil {
		return err
	}
	pipe, cleanup := ipcAddress("thumbs", time.Now().UnixNano())
	args := []string{
		"--no-config", "--idle=no", "--pause", "--keep-open=always",
		"--ao=null", "--aid=no", "--sid=no",
		"--vo=image", "--vo-image-format=jpg", "--vo-image-jpeg-quality=76", "--vo-image-outdir=" + dir,
		thumbFilter(t.exe, t.ipt),
		// Decoding a 4K HEVC keyframe on the GPU is several times faster
		// than in software; mpv falls back by itself when it can't.
		"--hwdec=auto-copy", "--hr-seek=no", "--vd-lavc-skiploopfilter=all", "--vd-lavc-fast",
		"--cache=no", "--demuxer-max-bytes=16MiB", "--demuxer-readahead-secs=0",
		"--input-ipc-server=" + pipe, "--msg-level=all=no",
	}
	if ua := streamua.For(t.path); ua != "" {
		args = append(args, "--user-agent="+ua)
	}
	args = append(args, "--", t.path)
	cmd := exec.Command(t.exe, args...)
	sysproc.Background(cmd, true, sysproc.BelowNormalPriority) // below normal priority
	t.procMu.Lock()
	if t.stopGen.Load() != gen {
		t.procMu.Unlock()
		cleanup()
		_ = os.RemoveAll(dir)
		return errThumbStale
	}
	if err := cmd.Start(); err != nil {
		t.procMu.Unlock()
		cleanup()
		_ = os.RemoveAll(dir)
		return err
	}
	t.liveProc = cmd.Process
	t.procMu.Unlock()

	exited := make(chan struct{})
	go func(c *exec.Cmd) {
		_ = c.Wait()
		t.procMu.Lock()
		if t.liveProc == c.Process {
			t.liveProc = nil
		}
		t.procMu.Unlock()
		close(exited)
	}(cmd)

	cancelled := func() bool {
		if t.stopGen.Load() != gen {
			return true
		}
		select {
		case <-exited:
			return true
		default:
			return false
		}
	}
	var f io.ReadWriteCloser
	deadline := time.Now().Add(6 * time.Second)
	for {
		if cancelled() {
			err = errThumbStale
			break
		}
		f, err = dialIPC(pipe, 250*time.Millisecond)
		if err == nil || time.Now().After(deadline) {
			break
		}
	}
	if err != nil {
		_ = cmd.Process.Kill()
		<-exited
		cleanup()
		_ = os.RemoveAll(dir)
		return err
	}
	t.cmd, t.conn, t.dir, t.ipcCleanup = cmd, newCmdConn(f), dir, cleanup
	// The paused start shows (and writes) the first frame: discard it, so a
	// seek is never answered with it.
	_, _ = waitNewFrame(dir, "", 4*time.Second, cancelled)
	if t.stopGen.Load() != gen {
		t.stopLocked()
		return errThumbStale
	}
	return nil
}

var libplaceboFilterCache sync.Map // exe path -> bool

func hasLibplaceboFilter(exe string) bool {
	if exe == "" {
		return false
	}
	if v, ok := libplaceboFilterCache.Load(exe); ok {
		return v.(bool)
	}
	cmd := exec.Command(exe, "--no-config", "--vf=help")
	sysproc.Background(cmd, true, 0)
	out, err := cmd.Output()
	ok := err == nil && strings.Contains(string(out), "\n  libplacebo ")
	libplaceboFilterCache.Store(exe, ok)
	return ok
}

// thumbFilter scales the frame down; for Dolby Vision profile 5 through
// libplacebo (reshaping + tone mapping to BT.709 SDR) when the bundled
// FFmpeg includes the libplacebo avfilter.
func thumbFilter(exe string, ipt bool) string {
	if ipt && hasLibplaceboFilter(exe) {
		return fmt.Sprintf("--vf=lavfi=[libplacebo=w=%d:h=-2:apply_dolbyvision=1:tonemapping=bt.2390:colorspace=bt709:color_primaries=bt709:color_trc=bt709:range=tv:format=yuv420p]", thumbWidth)
	}
	return fmt.Sprintf("--vf=scale=w=%d:h=-2:flags=fast_bilinear", thumbWidth)
}

func (t *thumbnailer) stopLocked() {
	if t.conn != nil {
		_, _ = t.conn.call(500*time.Millisecond, "quit")
		t.conn.close()
	}
	if t.cmd != nil && t.cmd.Process != nil {
		_ = t.cmd.Process.Kill()
	}
	if t.dir != "" {
		dir := t.dir
		go func() {
			time.Sleep(300 * time.Millisecond)
			_ = os.RemoveAll(dir)
		}()
	}
	if t.ipcCleanup != nil {
		t.ipcCleanup()
		t.ipcCleanup = nil
	}
	t.cmd, t.conn, t.dir = nil, nil, ""
}

// Close stops the hidden mpv and forgets the cache.
func (t *thumbnailer) Close() {
	t.stopGen.Add(1)
	t.procMu.Lock()
	p := t.liveProc
	t.procMu.Unlock()
	if p != nil {
		_ = p.Kill()
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stopLocked()
	t.walkGen++
	t.path = ""
	t.cache = map[int][]byte{}
	t.order.Init()
}

func newestFile(dir string) string {
	names, _ := filepath.Glob(filepath.Join(dir, "*.jpg"))
	if len(names) == 0 {
		return ""
	}
	sort.Strings(names)
	return names[len(names)-1]
}

// waitNewFrame waits for vo=image to write a frame newer than `after`, reads
// it once complete and removes it.
func waitNewFrame(dir, after string, timeout time.Duration, cancelled func() bool) ([]byte, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cancelled != nil && cancelled() {
			return nil, errThumbStale
		}
		if n := newestFile(dir); n != "" && n != after {
			// Let the writer finish: the size settles.
			var last int64 = -1
			for i := 0; i < 40; i++ {
				fi, err := os.Stat(n)
				if err == nil && fi.Size() > 0 && fi.Size() == last {
					break
				}
				if err == nil {
					last = fi.Size()
				}
				time.Sleep(6 * time.Millisecond)
			}
			img, err := os.ReadFile(n)
			names, _ := filepath.Glob(filepath.Join(dir, "*.jpg"))
			for _, x := range names {
				_ = os.Remove(x)
			}
			if err != nil {
				return nil, err
			}
			return img, nil
		}
		time.Sleep(8 * time.Millisecond)
	}
	return nil, errors.New("no frame")
}
