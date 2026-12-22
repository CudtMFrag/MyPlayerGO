// Package mediainfo reads a file's technical description with the bundled
// MediaInfo command line (MediaInfoLib, BSD-2-Clause, runtime/mediainfo)
// and turns it into the ordered, labelled sections of the 媒体信息 sheet.
package mediainfo

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
	"unicode/utf8"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/streamua"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/sysproc"
)

// Locate returns the bundled MediaInfo CLI binary under portableRoot, or "".
func Locate(portableRoot string) string {
	var candidates []string
	if runtime.GOOS == "windows" {
		candidates = []string{
			filepath.Join(portableRoot, "runtime", "mediainfo", "MediaInfo.exe"),
			filepath.Join(portableRoot, "MediaInfo.exe"),
		}
	} else {
		candidates = []string{
			filepath.Join(portableRoot, "..", "Resources", "runtime", "mediainfo", "mediainfo"),
			filepath.Join(portableRoot, "runtime", "mediainfo", "mediainfo"),
			filepath.Join(portableRoot, "mediainfo"),
		}
	}
	for _, p := range candidates {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return filepath.Clean(p)
		}
	}
	if runtime.GOOS != "windows" {
		if p, err := exec.LookPath("mediainfo"); err == nil {
			return p
		}
	}
	return ""
}

// ErrNoStreams is returned when MediaInfo read the target but found nothing
// playable in it (an unsupported image, a folder it can't walk).
var ErrNoStreams = errors.New("mediainfo: no streams")

// Run reads target (a local path or an http(s) URL, which MediaInfo opens
// with its own libcurl) and parses the JSON report. The output goes to a
// temporary log file, which MediaInfo always writes as UTF-8 whatever the
// console code page is.
func Run(ctx context.Context, exe, target string, timeout time.Duration, extra ...string) (*File, error) {
	if exe == "" {
		return nil, errors.New("mediainfo: not installed")
	}
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	tmp, err := os.CreateTemp("", "myplayergo-mediainfo-*.json")
	if err != nil {
		return nil, err
	}
	logPath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(logPath)

	args := append([]string{"--Output=JSON", "--Full", "--LogFile=" + logPath}, extra...)
	if ua := streamua.For(target); ua != "" {
		args = append(args, "--File_Curl=UserAgent,"+ua)
	}
	cmd := exec.CommandContext(ctx, exe, append(args, target)...)
	// No console window; below-normal priority (it may parse a big file).
	sysproc.Background(cmd, true, sysproc.CreateNoWindow|sysproc.BelowNormalPriority)
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("mediainfo: timed out")
		}
		// The error text may carry the target URL: keep it generic.
		return nil, errors.New("mediainfo: failed to run")
	}
	data, _ := os.ReadFile(logPath)
	if len(bytes.TrimSpace(data)) == 0 {
		data = stdout.Bytes()
	}
	if !utf8.Valid(data) {
		data = bytes.ToValidUTF8(data, []byte("\uFFFD"))
	}
	f, err := Parse(data)
	if err != nil {
		return nil, err
	}
	if !f.HasStreams() {
		return f, ErrNoStreams
	}
	return f, nil
}

// RunBudget reads target twice at once: a full parse, and a quick one
// (--ParseSpeed=0, headers only) taken when the full one hasn't finished
// within budget. Over a network share a full parse of some files (a
// Matroska file with many subtitle tracks) reads for many seconds and adds
// nothing to what the headers say.
func RunBudget(ctx context.Context, exe, target string, budget, timeout time.Duration) (*File, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel() // stops whichever run is still going
	type result struct {
		f   *File
		err error
	}
	full, quick := make(chan result, 1), make(chan result, 1)
	go func() {
		f, err := Run(ctx, exe, target, timeout)
		full <- result{f, err}
	}()
	go func() {
		f, err := Run(ctx, exe, target, timeout, "--ParseSpeed=0")
		quick <- result{f, err}
	}()
	timer := time.NewTimer(budget)
	defer timer.Stop()
	select {
	case r := <-full:
		return r.f, r.err
	case <-timer.C:
	}
	// Past the budget: the first good answer wins.
	var firstErr error
	for i := 0; i < 2; i++ {
		var r result
		select {
		case r = <-full:
		case r = <-quick:
		}
		if r.err == nil {
			return r.f, nil
		}
		if firstErr == nil {
			firstErr = r.err
		}
	}
	return nil, firstErr
}
