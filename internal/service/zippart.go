package service

import (
	"archive/zip"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Some files of a zip on a server, without the rest of it: the list at the
// zip's end is read first, then each wanted file by its own range.

// remoteZip reads one address by ranges (io.ReaderAt).
type remoteZip struct {
	ctx  context.Context
	hc   *http.Client
	url  string
	size int64
	// tail is the end of the zip, where its list is: most reads are there.
	tail    []byte
	tailOff int64
}

const zipTail = 256 << 10

func openRemoteZip(ctx context.Context, hc *http.Client, url string) (*remoteZip, error) {
	z := &remoteZip{ctx: ctx, hc: hc, url: url}
	resp, err := z.get("bytes=-" + strconv.Itoa(zipTail))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	_, total, ok := strings.Cut(resp.Header.Get("Content-Range"), "/")
	if z.size, err = strconv.ParseInt(total, 10, 64); !ok || err != nil || z.size <= 0 {
		return nil, errors.New("the server gives no file size")
	}
	if z.tail, err = io.ReadAll(io.LimitReader(resp.Body, zipTail)); err != nil {
		return nil, err
	}
	z.tailOff = z.size - int64(len(z.tail))
	return z, nil
}

func (z *remoteZip) get(rng string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(z.ctx, http.MethodGet, z.url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Range", rng)
	resp, err := z.hc.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusPartialContent {
		resp.Body.Close()
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func (z *remoteZip) ReadAt(p []byte, off int64) (int, error) {
	if off >= z.size {
		return 0, io.EOF
	}
	if off >= z.tailOff {
		n := copy(p, z.tail[off-z.tailOff:])
		if n < len(p) {
			return n, io.EOF
		}
		return n, nil
	}
	s := z.stream(off, min(int64(len(p)), z.size-off), nil)
	defer s.Close()
	n, err := io.ReadFull(s, p[:min(int64(len(p)), z.size-off)])
	if err == nil && n < len(p) {
		err = io.EOF
	}
	return n, err
}

// zipStream is n bytes from off; a dropped connection is taken up again.
type zipStream struct {
	z      *remoteZip
	off, n int64
	body   io.ReadCloser
	fails  int
	read   func(n int)
}

func (z *remoteZip) stream(off, n int64, read func(int)) *zipStream {
	return &zipStream{z: z, off: off, n: n, read: read}
}

func (s *zipStream) Read(p []byte) (int, error) {
	for {
		if s.n == 0 {
			return 0, io.EOF
		}
		if s.body == nil {
			resp, err := s.z.get(fmt.Sprintf("bytes=%d-%d", s.off, s.off+s.n-1))
			if err != nil {
				if s.again() {
					continue
				}
				return 0, err
			}
			s.body = resp.Body
		}
		n, err := s.body.Read(p[:min(int64(len(p)), s.n)])
		s.off, s.n = s.off+int64(n), s.n-int64(n)
		if n > 0 {
			s.fails = 0
			if s.read != nil {
				s.read(n)
			}
			return n, nil
		}
		if err == nil {
			continue
		}
		s.Close()
		if !s.again() {
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return 0, err
		}
	}
}

// again waits before another try, up to five in a row.
func (s *zipStream) again() bool {
	if s.fails++; s.fails > 5 {
		return false
	}
	select {
	case <-s.z.ctx.Done():
		return false
	case <-time.After(time.Duration(s.fails) * 500 * time.Millisecond):
		return true
	}
}

func (s *zipStream) Close() error {
	if s.body != nil {
		_ = s.body.Close()
		s.body = nil
	}
	return nil
}

// extractRemote puts the files keep names into dst, at their paths in the
// zip. sums are SHA-256 some of them must have (all of those must be there).
// read hears of the bytes as they come, of the total given before.
func extractRemote(ctx context.Context, hc *http.Client, url, dst string, keep func(name string) bool, sums map[string]string, read func(bytes, total int64)) error {
	rz, err := openRemoteZip(ctx, hc, url)
	if err != nil {
		return err
	}
	zr, err := zip.NewReader(rz, rz.size)
	if err != nil {
		return err
	}
	var files []*zip.File
	var total, done int64
	found := 0
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || !keep(f.Name) {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(f.Name)) || strings.Contains(f.Name, `\`) {
			return fmt.Errorf("unsafe path %q", f.Name)
		}
		if _, ok := sums[f.Name]; ok {
			found++
		}
		files = append(files, f)
		total += int64(f.CompressedSize64)
	}
	if found != len(sums) {
		return errors.New("a file is missing from the package")
	}
	for _, f := range files {
		off, err := f.DataOffset()
		if err != nil {
			return err
		}
		s := rz.stream(off, int64(f.CompressedSize64), func(n int) {
			done += int64(n)
			read(done, total)
		})
		err = extractStream(f, s, filepath.Join(dst, filepath.FromSlash(f.Name)), sums[f.Name])
		s.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", f.Name, err)
		}
	}
	return nil
}

func extractStream(f *zip.File, src io.Reader, to, sum string) error {
	var r io.Reader
	switch f.Method {
	case zip.Store:
		r = src
	case zip.Deflate:
		fr := flate.NewReader(src)
		defer fr.Close()
		r = fr
	default:
		return zip.ErrAlgorithm
	}
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(to, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	crc, sha := crc32.NewIEEE(), sha256.New()
	n, err := io.Copy(io.MultiWriter(out, crc, sha), io.LimitReader(r, int64(f.UncompressedSize64)+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		return err
	case n != int64(f.UncompressedSize64) || crc.Sum32() != f.CRC32:
		return zip.ErrChecksum
	case sum != "" && hex.EncodeToString(sha.Sum(nil)) != sum:
		return errors.New("not the file expected (SHA-256)")
	}
	return nil
}
