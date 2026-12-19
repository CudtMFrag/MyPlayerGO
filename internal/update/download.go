package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo"
)

// ErrChecksum: the downloaded file is not the one the release published.
var ErrChecksum = errors.New("checksum mismatch")

// Progress of a download.
type Progress struct {
	Bytes int64 `json:"bytes"`
	Total int64 `json:"total"`
	// Speed in bytes per second, smoothed.
	Speed float64 `json:"speed"`
}

// Download fetches url into dst and checks its SHA-256. It writes dst+".part"
// first and resumes a part left by an earlier attempt (HTTP Range), so a
// broken connection or a quit costs only what was not yet downloaded.
// onProgress is called about four times a second.
func Download(ctx context.Context, hc *http.Client, url, dst string, size int64, sum string, onProgress func(Progress)) error {
	if !validSHA(sum) {
		return fmt.Errorf("release has no SHA-256 for %s", url)
	}
	part := dst + ".part"
	var offset int64
	if fi, err := os.Stat(part); err == nil {
		offset = fi.Size()
	}
	if size > 0 && offset > size {
		_ = os.Remove(part)
		offset = 0
	}
	if size <= 0 || offset < size {
		if err := fetch(ctx, hc, url, part, offset, size, onProgress); err != nil {
			return err
		}
	}
	got, err := fileSHA256(part)
	if err != nil {
		return err
	}
	if !strings.EqualFold(got, sum) {
		_ = os.Remove(part)
		return ErrChecksum
	}
	_ = os.Remove(dst)
	return os.Rename(part, dst)
}

// idleTimeout ends a download that receives nothing for this long (from the
// request on): the caller's retry then resumes it. Replaced in tests.
var idleTimeout = 60 * time.Second

func fetch(ctx context.Context, hc *http.Client, url, part string, offset, size int64, onProgress func(Progress)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	errIdle := fmt.Errorf("no data for %s", idleTimeout)
	idle := time.AfterFunc(idleTimeout, func() { cancel(errIdle) })
	defer idle.Stop()
	err := fetchBody(ctx, hc, url, part, offset, size, onProgress, func() { idle.Reset(idleTimeout) })
	if err != nil && context.Cause(ctx) == errIdle {
		return errIdle
	}
	return err
}

func fetchBody(ctx context.Context, hc *http.Client, url, part string, offset, size int64, onProgress func(Progress), alive func()) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "MyPlayerGO/"+buildinfo.Version)
	req.Header.Set("Accept", "application/octet-stream")
	if offset > 0 {
		req.Header.Set("Range", "bytes="+strconv.FormatInt(offset, 10)+"-")
	}
	resp, err := hc.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	flags := os.O_CREATE | os.O_WRONLY
	switch resp.StatusCode {
	case http.StatusPartialContent:
		flags |= os.O_APPEND
	case http.StatusOK:
		// No resume from this server: start over.
		offset = 0
		flags |= os.O_TRUNC
	case http.StatusRequestedRangeNotSatisfiable:
		// The part is complete already (or bad): the checksum decides.
		return nil
	default:
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	total := size
	if resp.ContentLength > 0 {
		total = offset + resp.ContentLength
	}
	f, err := os.OpenFile(part, flags, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	done := offset
	var speed float64
	lastT, lastB := time.Now(), done
	report := func(force bool) {
		if onProgress == nil {
			return
		}
		dt := time.Since(lastT).Seconds()
		if !force && dt < 0.25 {
			return
		}
		if dt > 0 {
			inst := float64(done-lastB) / dt
			if speed == 0 {
				speed = inst
			} else {
				speed = speed*0.7 + inst*0.3
			}
		}
		lastT, lastB = time.Now(), done
		onProgress(Progress{Bytes: done, Total: total, Speed: speed})
	}
	report(true)
	buf := make([]byte, 256<<10)
	for {
		n, rerr := resp.Body.Read(buf)
		if n > 0 {
			alive()
			if _, werr := f.Write(buf[:n]); werr != nil {
				return werr
			}
			done += int64(n)
			report(false)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	report(true)
	if total > 0 && done < total {
		return io.ErrUnexpectedEOF
	}
	return nil
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// FileSHA256 hashes a file (the helper checks the installer again before
// running it).
func FileSHA256(path string) (string, error) { return fileSHA256(path) }
