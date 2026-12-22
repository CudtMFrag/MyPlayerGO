package vfs

import (
	"io"
	"os"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// OpenDirect opens the file at itemPath (as MediaItem.Path has it, or a
// media server's stream) for small reads all over it: straight from the
// server, past the block cache, which would fetch a megabyte around each.
// Call close when done.
func OpenDirect(srv store.MountServer, itemPath string) (r io.ReaderAt, size int64, closeFn func(), err error) {
	switch {
	case strings.HasPrefix(itemPath, "smb://"):
		_, p, ok := strings.Cut(strings.TrimPrefix(itemPath, "smb://"), "/")
		if !ok || srv.Protocol != "SMB" {
			return nil, 0, nil, ErrSideUnsupported
		}
		h, err := AcquireSMBHandle(srv, p)
		if err != nil {
			return nil, 0, nil, err
		}
		return h, h.Size(), h.Release, nil
	case IsRemoteFS(srv.Protocol) && strings.Contains(itemPath, "://"):
		p, ok := rfsConnPathOf(srv, itemPath)
		if !ok {
			return nil, 0, nil, ErrSideUnsupported
		}
		h, err := AcquireRFSHandle(srv, p)
		if err != nil {
			return nil, 0, nil, err
		}
		return h, h.Size(), h.Release, nil
	case strings.HasPrefix(itemPath, "http://") || strings.HasPrefix(itemPath, "https://"):
		_, size, _, err := openHTTPImage(srv, itemPath)
		if err != nil {
			return nil, 0, nil, err
		}
		return httpImage{srv: srv, url: itemPath, size: size}, size, func() {}, nil
	}
	f, err := os.Open(itemPath)
	if err != nil {
		return nil, 0, nil, err
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, 0, nil, ErrSideUnsupported
	}
	return f, fi.Size(), func() { _ = f.Close() }, nil
}
