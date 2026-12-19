package nfs3

import (
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"strconv"
	"testing"

	"github.com/go-git/go-billy/v5"
	"github.com/go-git/go-billy/v5/memfs"
	nfs "github.com/willscott/go-nfs"
	nfshelper "github.com/willscott/go-nfs/helpers"
)

// exportOnly serves the file system for one export path only.
type exportOnly struct {
	nfs.Handler
	export string
}

func (h exportOnly) Mount(ctx context.Context, c net.Conn, req nfs.MountRequest) (nfs.MountStatus, billy.Filesystem, []nfs.AuthFlavor) {
	st, fsys, auths := h.Handler.Mount(ctx, c, req)
	if string(req.Dirpath) != h.export {
		st = nfs.MountStatusErrNoEnt // go-nfs still wants the file system here
	}
	return st, fsys, auths
}

func testData(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + i/251)
	}
	return b
}

func startServer(t *testing.T, mem billy.Filesystem) (host string, port int) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	h := nfshelper.NewCachingHandler(exportOnly{nfshelper.NewNullAuthHandler(mem), "/export"}, 1024)
	go func() { _ = nfs.Serve(ln, h) }()
	t.Cleanup(func() { _ = ln.Close() })
	h2, p, _ := net.SplitHostPort(ln.Addr().String())
	pn, _ := strconv.Atoi(p)
	return h2, pn
}

func TestClient(t *testing.T) {
	mem := memfs.New()
	data := testData(3<<20 + 123)
	_ = mem.MkdirAll("Movies/Disc/BDMV", 0o755)
	f, _ := mem.Create("Movies/film.mkv")
	_, _ = f.Write(data)
	_ = f.Close()
	f, _ = mem.Create("Movies/Disc/BDMV/index.bdmv")
	_, _ = f.Write([]byte("INDX0200"))
	_ = f.Close()
	host, port := startServer(t, mem)

	ctx := context.Background()
	// No portmapper on 127.0.0.1:111 in tests: MOUNT falls back to the NFS port.
	c, err := Dial(ctx, Config{Host: host, Port: port, Export: "/export"})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	ents, err := c.ReadDir(ctx, "/Movies")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, e := range ents {
		got[e.Name()] = e.IsDir()
		if e.Name() == "film.mkv" && e.Size() != int64(len(data)) {
			t.Errorf("size %d, want %d", e.Size(), len(data))
		}
	}
	if d, ok := got["Disc"]; !ok || !d {
		t.Errorf("Disc folder missing: %v", got)
	}
	if d, ok := got["film.mkv"]; !ok || d {
		t.Errorf("film missing: %v", got)
	}

	if _, err := c.Stat(ctx, "Movies/Disc/BDMV/index.bdmv"); err != nil {
		t.Errorf("stat index.bdmv: %v", err)
	}
	if _, err := c.Stat(ctx, "Movies/none.mkv"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing file: %v, want not-exist", err)
	}

	fh, err := c.Open(ctx, "/Movies/film.mkv")
	if err != nil {
		t.Fatal(err)
	}
	for _, off := range []int64{2 << 20, 0, 1<<20 + 5, int64(len(data)) - 10} {
		buf := make([]byte, 1<<20)
		n, err := fh.ReadAt(buf, off)
		want := data[off:min(off+int64(len(buf)), int64(len(data)))]
		if err != nil && err != io.EOF {
			t.Fatalf("read at %d: %v", off, err)
		}
		if !bytes.Equal(buf[:n], want) {
			t.Fatalf("read at %d: %d bytes differ", off, n)
		}
	}

	if _, err := Dial(ctx, Config{Host: host, Port: port, Export: "/other"}); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("wrong export: %v", err)
	}
}
