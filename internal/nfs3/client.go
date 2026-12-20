package nfs3

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Config says where and as whom to mount an export.
type Config struct {
	Host   string
	Port   int    // NFS port; 0 = 2049
	Export string // the exported path, e.g. /volume1/video
	// MountPort is where the MOUNT service listens; 0 asks the portmapper,
	// and when that fails tries the NFS port (servers that serve both on
	// one port).
	MountPort int
	UID, GID  uint32
	Timeout   time.Duration // per call; 0 = 15s
}

// Client is one mounted export. Its methods are safe for concurrent use;
// paths are slash-separated and relative to the export's root.
type Client struct {
	cfg   Config
	c     *rpcConn
	cred  cred
	root  []byte
	rtmax uint32
	wtmax uint32

	mu    sync.Mutex
	cache map[string][]byte // path -> file handle
}

// Status codes of NFSv3 and MOUNTv3 the client tells apart.
const (
	errPerm     = 1
	errNoEnt    = 2
	errAcces    = 13
	errExist    = 17
	errNotDir   = 20
	errStale    = 70
	errBadFH    = 10001
	errNotSupp  = 10004
	errJukebox  = 10008
	ftypeDir    = 2
	ftypeSymlnk = 5
)

// Error is an NFS or MOUNT status other than OK.
type Error struct {
	Op     string
	Status uint32
}

func (e *Error) Error() string {
	name := map[uint32]string{1: "not owner", 2: "no such file or directory", 5: "I/O error", 13: "permission denied",
		17: "file exists", 20: "not a directory", 21: "is a directory", 22: "invalid argument", 28: "no space left on device",
		30: "read-only file system", 63: "name too long", 70: "stale file handle",
		10001: "bad handle", 10004: "not supported", 10006: "server fault", 10008: "try again later"}[e.Status]
	if name == "" {
		name = "status " + strconv.Itoa(int(e.Status))
	}
	return "nfs " + e.Op + ": " + name
}

func (e *Error) Is(target error) bool {
	switch target {
	case fs.ErrNotExist:
		return e.Status == errNoEnt
	case fs.ErrPermission:
		return e.Status == errPerm || e.Status == errAcces
	case fs.ErrExist:
		return e.Status == errExist
	}
	return false
}

// Dial mounts cfg.Export and connects to the NFS service.
func Dial(ctx context.Context, cfg Config) (*Client, error) {
	if cfg.Port == 0 {
		cfg.Port = 2049
	}
	if cfg.Timeout == 0 {
		cfg.Timeout = 15 * time.Second
	}
	cr := unixCred(cfg.UID, cfg.GID)
	export := "/" + strings.Trim(cfg.Export, "/")

	mountPort := cfg.MountPort
	if mountPort == 0 {
		pctx, cancel := context.WithTimeout(ctx, 4*time.Second)
		p, err := portmapGetPort(pctx, cfg.Host, progMount, 3)
		cancel()
		if err == nil {
			mountPort = p
		} else {
			mountPort = cfg.Port
		}
	}
	root, err := mount(ctx, net.JoinHostPort(cfg.Host, strconv.Itoa(mountPort)), cr, export)
	if err != nil {
		return nil, err
	}
	c, err := dialRPC(ctx, net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)))
	if err != nil {
		return nil, err
	}
	cl := &Client{cfg: cfg, c: c, cred: cr, root: root, rtmax: 64 << 10, wtmax: 32 << 10, cache: map[string][]byte{}}
	if rt, wt, err := cl.fsinfo(ctx); err == nil {
		if rt >= 4096 {
			cl.rtmax = min(rt, 1<<20)
		}
		if wt >= 4096 {
			cl.wtmax = min(wt, 1<<20)
		}
	}
	return cl, nil
}

// mount asks the MOUNT service for the export's root handle.
func mount(ctx context.Context, addr string, cr cred, export string) ([]byte, error) {
	c, err := dialRPC(ctx, addr)
	if err != nil {
		return nil, err
	}
	defer c.Close()
	var w xdrW
	w.str(export)
	r, err := c.call(ctx, progMount, 3, 1, cr, w.b)
	if err != nil {
		return nil, err
	}
	if st := r.u32(); st != 0 {
		return nil, &Error{Op: "mount", Status: st}
	}
	fh := r.opaque(64)
	if r.err != nil {
		return nil, r.err
	}
	return append([]byte(nil), fh...), nil
}

// Close drops the connection. The mount itself is left to expire (UMNT is
// advisory and only feeds the server's list of clients).
func (c *Client) Close() error { return c.c.Close() }

func (c *Client) call(ctx context.Context, proc uint32, args []byte) (*xdrR, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, c.cfg.Timeout)
		defer cancel()
	}
	return c.c.call(ctx, progNFS, 3, proc, c.cred, args)
}

// Attr is what the client reads of a file's attributes.
type Attr struct {
	Type    uint32
	Mode    uint32
	Size    uint64
	FileID  uint64
	ModTime time.Time
}

func readFattr(r *xdrR) Attr {
	var a Attr
	a.Type = r.u32()
	a.Mode = r.u32()
	r.u32() // nlink
	r.u32() // uid
	r.u32() // gid
	a.Size = r.u64()
	r.u64() // used
	r.u64() // rdev
	r.u64() // fsid
	a.FileID = r.u64()
	r.u64() // atime
	sec, nsec := r.u32(), r.u32()
	a.ModTime = time.Unix(int64(sec), int64(nsec))
	r.u64() // ctime
	return a
}

// postOpAttr reads post_op_attr; ok false when absent.
func postOpAttr(r *xdrR) (Attr, bool) {
	if !r.bool() {
		return Attr{}, false
	}
	return readFattr(r), true
}

// fsinfo returns the largest READ and WRITE the server takes.
func (c *Client) fsinfo(ctx context.Context) (rtmax, wtmax uint32, err error) {
	var w xdrW
	w.opaque(c.root)
	r, err := c.call(ctx, 19, w.b)
	if err != nil {
		return 0, 0, err
	}
	if st := r.u32(); st != 0 {
		return 0, 0, &Error{Op: "fsinfo", Status: st}
	}
	postOpAttr(r)
	rtmax = r.u32()
	r.u32() // rtpref
	r.u32() // rtmult
	wtmax = r.u32()
	return rtmax, wtmax, r.err
}

func (c *Client) getattr(ctx context.Context, fh []byte) (Attr, error) {
	var w xdrW
	w.opaque(fh)
	r, err := c.call(ctx, 1, w.b)
	if err != nil {
		return Attr{}, err
	}
	if st := r.u32(); st != 0 {
		return Attr{}, &Error{Op: "getattr", Status: st}
	}
	a := readFattr(r)
	return a, r.err
}

func (c *Client) lookup(ctx context.Context, dir []byte, name string) ([]byte, Attr, bool, error) {
	var w xdrW
	w.opaque(dir)
	w.str(name)
	r, err := c.call(ctx, 3, w.b)
	if err != nil {
		return nil, Attr{}, false, err
	}
	if st := r.u32(); st != 0 {
		return nil, Attr{}, false, &Error{Op: "lookup", Status: st}
	}
	fh := append([]byte(nil), r.opaque(64)...)
	a, ok := postOpAttr(r)
	return fh, a, ok, r.err
}

func (c *Client) readlink(ctx context.Context, fh []byte) (string, error) {
	var w xdrW
	w.opaque(fh)
	r, err := c.call(ctx, 5, w.b)
	if err != nil {
		return "", err
	}
	if st := r.u32(); st != 0 {
		return "", &Error{Op: "readlink", Status: st}
	}
	postOpAttr(r)
	s := r.str(4096)
	return s, r.err
}

func clean(p string) string {
	p = path.Clean("/" + strings.ReplaceAll(p, "\\", "/"))
	return strings.TrimPrefix(p, "/")
}

// resolve walks p from the export's root, following symbolic links that
// stay inside the export, and returns its handle and attributes.
func (c *Client) resolve(ctx context.Context, p string) ([]byte, Attr, error) {
	fh, a, err := c.walk(ctx, clean(p), 0)
	if err != nil {
		var ne *Error
		if errors.As(err, &ne) && (ne.Status == errStale || ne.Status == errBadFH) {
			c.mu.Lock()
			c.cache = map[string][]byte{}
			c.mu.Unlock()
			fh, a, err = c.walk(ctx, clean(p), 0)
		}
	}
	return fh, a, err
}

func (c *Client) walk(ctx context.Context, p string, depth int) ([]byte, Attr, error) {
	if depth > 8 {
		return nil, Attr{}, &Error{Op: "lookup", Status: 40} // too many links
	}
	if p == "" {
		a, err := c.getattr(ctx, c.root)
		return c.root, a, err
	}
	c.mu.Lock()
	fh := c.cache[p]
	c.mu.Unlock()
	if fh != nil {
		a, err := c.getattr(ctx, fh)
		if err == nil && a.Type != ftypeSymlnk {
			return fh, a, nil
		}
		var ne *Error
		if err != nil && !(errors.As(err, &ne) && (ne.Status == errStale || ne.Status == errBadFH)) {
			return nil, Attr{}, err
		}
		c.mu.Lock()
		delete(c.cache, p)
		c.mu.Unlock()
	}
	dir, name := path.Split(p)
	dir = strings.TrimSuffix(dir, "/")
	dfh, da, err := c.walk(ctx, dir, depth)
	if err != nil {
		return nil, Attr{}, err
	}
	if da.Type != ftypeDir {
		return nil, Attr{}, &Error{Op: "lookup", Status: errNotDir}
	}
	fh, a, ok, err := c.lookup(ctx, dfh, name)
	if err != nil {
		return nil, Attr{}, err
	}
	if !ok {
		if a, err = c.getattr(ctx, fh); err != nil {
			return nil, Attr{}, err
		}
	}
	if a.Type == ftypeSymlnk {
		target, err := c.readlink(ctx, fh)
		if err != nil {
			return nil, Attr{}, err
		}
		return c.walk(ctx, c.linkTarget(dir, target), depth+1)
	}
	c.mu.Lock()
	if len(c.cache) > 4096 {
		c.cache = map[string][]byte{}
	}
	c.cache[p] = fh
	c.mu.Unlock()
	return fh, a, nil
}

// linkTarget maps a link's target to a path inside the export: relative
// targets from the link's folder, absolute ones when under the export.
func (c *Client) linkTarget(dir, target string) string {
	if strings.HasPrefix(target, "/") {
		exp := "/" + strings.Trim(c.cfg.Export, "/")
		if exp == "/" {
			return clean(target)
		}
		if rest, ok := strings.CutPrefix(target, exp); ok && (rest == "" || rest[0] == '/') {
			return clean(rest)
		}
		return clean(target) // outside the export: likely missing, reported as such
	}
	return clean(dir + "/" + target)
}

// FileInfo is a file's name and attributes.
type FileInfo struct {
	name string
	a    Attr
}

func (f *FileInfo) Name() string       { return f.name }
func (f *FileInfo) Size() int64        { return int64(f.a.Size) }
func (f *FileInfo) ModTime() time.Time { return f.a.ModTime }
func (f *FileInfo) IsDir() bool        { return f.a.Type == ftypeDir }
func (f *FileInfo) Sys() any           { return f.a }
func (f *FileInfo) Mode() fs.FileMode {
	m := fs.FileMode(f.a.Mode & 0o777)
	if f.IsDir() {
		m |= fs.ModeDir
	}
	return m
}

// Stat returns the attributes of p (links followed).
func (c *Client) Stat(ctx context.Context, p string) (*FileInfo, error) {
	_, a, err := c.resolve(ctx, p)
	if err != nil {
		return nil, err
	}
	name := path.Base("/" + clean(p))
	if name == "/" {
		name = "."
	}
	return &FileInfo{name: name, a: a}, nil
}

// ReadDir lists folder p ("." and ".." left out; links followed).
func (c *Client) ReadDir(ctx context.Context, p string) ([]fs.FileInfo, error) {
	dir := clean(p)
	fh, a, err := c.resolve(ctx, dir)
	if err != nil {
		return nil, err
	}
	if a.Type != ftypeDir {
		return nil, &Error{Op: "readdir", Status: errNotDir}
	}
	out, err := c.readdirplus(ctx, dir, fh)
	var ne *Error
	if errors.As(err, &ne) && ne.Status == errNotSupp {
		out, err = c.readdir(ctx, dir, fh)
	}
	return out, err
}

func (c *Client) readdirplus(ctx context.Context, dir string, fh []byte) ([]fs.FileInfo, error) {
	var out []fs.FileInfo
	var cookie uint64
	var verf []byte
	for round := 0; round < 10000; round++ {
		var w xdrW
		w.opaque(fh)
		w.u64(cookie)
		if verf == nil {
			verf = make([]byte, 8)
		}
		w.fixed(verf)
		w.u32(32 << 10)  // dircount
		w.u32(256 << 10) // maxcount
		r, err := c.call(ctx, 17, w.b)
		if err != nil {
			return nil, err
		}
		if st := r.u32(); st != 0 {
			return nil, &Error{Op: "readdirplus", Status: st}
		}
		postOpAttr(r)
		verf = append([]byte(nil), r.take(8)...)
		for r.bool() {
			r.u64() // fileid
			name := r.str(4096)
			cookie = r.u64()
			a, hasAttr := postOpAttr(r)
			var efh []byte
			if r.bool() {
				efh = append([]byte(nil), r.opaque(64)...)
			}
			if r.err != nil {
				return nil, r.err
			}
			if name == "." || name == ".." {
				continue
			}
			child := strings.TrimPrefix(dir+"/"+name, "/")
			if efh != nil && (!hasAttr || a.Type != ftypeSymlnk) {
				c.mu.Lock()
				if len(c.cache) < 4096 {
					c.cache[child] = efh
				}
				c.mu.Unlock()
			}
			if !hasAttr || a.Type == ftypeSymlnk {
				// No attributes, or a link: resolve it (a broken link is left out).
				_, ra, err := c.resolve(ctx, child)
				if err != nil {
					if isTransport(err) {
						return nil, err
					}
					continue
				}
				a = ra
			}
			out = append(out, &FileInfo{name: name, a: a})
		}
		eof := r.bool()
		if r.err != nil {
			return nil, r.err
		}
		if eof {
			return out, nil
		}
	}
	return out, nil
}

// readdir is the fallback for servers without READDIRPLUS: names, then a
// lookup for each.
func (c *Client) readdir(ctx context.Context, dir string, fh []byte) ([]fs.FileInfo, error) {
	var names []string
	var cookie uint64
	verf := make([]byte, 8)
	for round := 0; round < 10000; round++ {
		var w xdrW
		w.opaque(fh)
		w.u64(cookie)
		w.fixed(verf)
		w.u32(64 << 10)
		r, err := c.call(ctx, 16, w.b)
		if err != nil {
			return nil, err
		}
		if st := r.u32(); st != 0 {
			return nil, &Error{Op: "readdir", Status: st}
		}
		postOpAttr(r)
		verf = append([]byte(nil), r.take(8)...)
		for r.bool() {
			r.u64()
			name := r.str(4096)
			cookie = r.u64()
			if name != "." && name != ".." {
				names = append(names, name)
			}
		}
		eof := r.bool()
		if r.err != nil {
			return nil, r.err
		}
		if eof {
			break
		}
	}
	out := make([]fs.FileInfo, 0, len(names))
	for _, n := range names {
		_, a, err := c.resolve(ctx, strings.TrimPrefix(dir+"/"+n, "/"))
		if err != nil {
			if isTransport(err) {
				return nil, err
			}
			continue
		}
		out = append(out, &FileInfo{name: n, a: a})
	}
	return out, nil
}

func isTransport(err error) bool {
	return errors.Is(err, ErrClosed) || errors.Is(err, context.DeadlineExceeded)
}

// File is an open regular file. ReadAt is safe for concurrent use.
type File struct {
	c    *Client
	fh   []byte
	size int64
	mod  time.Time
}

// Open opens p for reading.
func (c *Client) Open(ctx context.Context, p string) (*File, error) {
	fh, a, err := c.resolve(ctx, p)
	if err != nil {
		return nil, err
	}
	if a.Type == ftypeDir {
		return nil, &Error{Op: "open", Status: 21}
	}
	return &File{c: c, fh: fh, size: int64(a.Size), mod: a.ModTime}, nil
}

func (f *File) Size() int64        { return f.size }
func (f *File) ModTime() time.Time { return f.mod }

// read issues one READ of at most rtmax bytes.
func (f *File) read(ctx context.Context, p []byte, off int64) (int, bool, error) {
	var w xdrW
	w.opaque(f.fh)
	w.u64(uint64(off))
	w.u32(uint32(len(p)))
	for attempt := 0; ; attempt++ {
		r, err := f.c.call(ctx, 6, w.b)
		if err != nil {
			return 0, false, err
		}
		st := r.u32()
		if st == errJukebox && attempt < 5 { // the server is fetching the data from slow storage
			select {
			case <-time.After(time.Duration(attempt+1) * 200 * time.Millisecond):
				continue
			case <-ctx.Done():
				return 0, false, ctx.Err()
			}
		}
		if st != 0 {
			return 0, false, &Error{Op: "read", Status: st}
		}
		postOpAttr(r)
		r.u32() // count
		eof := r.bool()
		data := r.opaque(len(p))
		if r.err != nil {
			return 0, false, r.err
		}
		return copy(p, data), eof, nil
	}
}

// ReadAt reads len(p) bytes at off with up to four READs in flight.
func (f *File) ReadAt(p []byte, off int64) (int, error) {
	return f.ReadAtContext(context.Background(), p, off)
}

// ReadAtContext is ReadAt that gives up when ctx ends.
func (f *File) ReadAtContext(ctx context.Context, p []byte, off int64) (int, error) {
	if off >= f.size {
		return 0, io.EOF
	}
	want := p
	if rem := f.size - off; int64(len(want)) > rem {
		want = want[:rem]
	}
	step := int(f.c.rtmax)
	type piece struct {
		n   int
		eof bool
		err error
	}
	count := (len(want) + step - 1) / step
	res := make([]piece, count)
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := 0; i < count; i++ {
		lo := i * step
		hi := min(lo+step, len(want))
		wg.Add(1)
		sem <- struct{}{}
		go func(i, lo, hi int) {
			defer wg.Done()
			defer func() { <-sem }()
			n, eof, err := f.read(ctx, want[lo:hi], off+int64(lo))
			res[i] = piece{n, eof, err}
		}(i, lo, hi)
	}
	wg.Wait()
	n := 0
	for i, pc := range res {
		lo := i * step
		if pc.err != nil {
			return n, pc.err
		}
		n = lo + pc.n
		hi := min(lo+step, len(want))
		if pc.n < hi-lo {
			// A short piece: the file ended (or shrank), or the server
			// sends less than asked; the caller asks again for the rest.
			if pc.eof {
				return n, io.EOF
			}
			return n, nil
		}
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}

// Close forgets the file (NFSv3 has no open state).
func (f *File) Close() error { return nil }

// String names the client for errors.
func (c *Client) String() string {
	return fmt.Sprintf("nfs://%s%s", net.JoinHostPort(c.cfg.Host, strconv.Itoa(c.cfg.Port)), "/"+strings.Trim(c.cfg.Export, "/"))
}

// Kill closes the connection: every call in flight fails.
func (c *Client) Kill() { _ = c.c.conn.Close() }

// Broken reports whether the connection has failed.
func (c *Client) Broken() bool {
	c.c.mu.Lock()
	defer c.c.mu.Unlock()
	return c.c.err != nil
}
