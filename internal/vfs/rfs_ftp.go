package vfs

import (
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/textproto"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/jlaffaye/ftp"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// FTP (and FTPS, explicit TLS, when the server's scheme is "ftps"). One
// control connection runs one command at a time: listing uses a few pooled
// ones, and every open file reads over a connection of its own.

const ftpIdleTimeout = 30 * time.Second // a read or write that waits longer fails

// idleConn fails a Read or Write that waits longer than d, so a server
// that stops answering can't hang a listing.
type idleConn struct {
	net.Conn
	d time.Duration
}

func (c idleConn) Read(p []byte) (int, error) {
	_ = c.Conn.SetReadDeadline(time.Now().Add(c.d))
	return c.Conn.Read(p)
}

func (c idleConn) Write(p []byte) (int, error) {
	_ = c.Conn.SetWriteDeadline(time.Now().Add(c.d))
	return c.Conn.Write(p)
}

func ftpTLS(srv store.MountServer) bool { return strings.EqualFold(EndpointOf(srv).Scheme, "ftps") }

// dialFTPConn connects and signs in (anonymous without a user name).
// track, when set, gets every network connection made (control and data),
// for closing them all at once.
func dialFTPConn(srv store.MountServer, timeout time.Duration, track func(net.Conn)) (*ftp.ServerConn, error) {
	e := EndpointOf(srv)
	if e.Host == "" {
		return nil, &UserError{Message: i18n.T("vfs.err.hostRequired")}
	}
	// FTPS servers such as vsftpd (require_ssl_reuse, its default) accept a
	// data connection only when it resumes the control connection's TLS
	// session. The control connection records its session; data
	// connections resume it and never replace it with their own (a shared
	// cache would hold the last data connection's, and the next transfer
	// would be refused).
	var tlsCfg, dataCfg *tls.Config
	if ftpTLS(srv) {
		cache := &ftpSessionCache{}
		tlsCfg = &tls.Config{ServerName: e.Host, InsecureSkipVerify: srv.SkipTLSVerify, ClientSessionCache: cache}
		dataCfg = tlsCfg.Clone()
		dataCfg.ClientSessionCache = ftpDataSessions{cache}
	}
	var mu sync.Mutex
	dials := 0
	dial := func(network, addr string) (net.Conn, error) {
		d := net.Dialer{Timeout: timeout}
		raw, err := d.Dial(network, addr)
		if err != nil {
			return nil, err
		}
		if track != nil {
			track(raw)
		}
		var c net.Conn = idleConn{Conn: raw, d: ftpIdleTimeout}
		mu.Lock()
		first := dials == 0
		dials++
		mu.Unlock()
		// The control connection is upgraded by the library (AUTH TLS);
		// data connections are wrapped here.
		if !first && dataCfg != nil {
			c = tls.Client(c, dataCfg)
		}
		return c, nil
	}
	opts := []ftp.DialOption{ftp.DialWithTimeout(timeout), ftp.DialWithDialFunc(dial)}
	if tlsCfg != nil {
		opts = append(opts, ftp.DialWithExplicitTLS(tlsCfg))
	}
	c, err := ftp.Dial(e.HostPort(), opts...)
	if err != nil {
		return nil, err
	}
	user, pass := srv.Username, srv.Password
	if user == "" {
		user, pass = "anonymous", "anonymous@"
	}
	if err := c.Login(user, pass); err != nil {
		_ = c.Quit()
		return nil, err
	}
	return c, nil
}

// ftpSessionCache holds the control connection's TLS session (one per
// control connection).
type ftpSessionCache struct {
	mu sync.Mutex
	s  *tls.ClientSessionState
}

func (c *ftpSessionCache) Get(string) (*tls.ClientSessionState, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.s, c.s != nil
}

func (c *ftpSessionCache) Put(_ string, s *tls.ClientSessionState) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if s != nil {
		c.s = s
	}
}

// ftpDataSessions lets data connections resume the control connection's
// session without storing theirs.
type ftpDataSessions struct{ c *ftpSessionCache }

func (d ftpDataSessions) Get(k string) (*tls.ClientSessionState, bool) { return d.c.Get(k) }
func (ftpDataSessions) Put(string, *tls.ClientSessionState)            {}

// ftpErr marks "550" replies (no such file, or no access) as not found.
func ftpErr(err error, p string) error {
	var tp *textproto.Error
	if errors.As(err, &tp) && tp.Code == 550 {
		return &fs.PathError{Op: "ftp", Path: p, Err: fs.ErrNotExist}
	}
	return err
}

type ftpConn struct {
	srv store.MountServer
	c   *ftp.ServerConn
}

func dialFTP(srv store.MountServer, timeout time.Duration) (*ftpConn, error) {
	c, err := dialFTPConn(srv, timeout, nil)
	if err != nil {
		return nil, err
	}
	return &ftpConn{srv: srv, c: c}, nil
}

func ftpInfo(e *ftp.Entry, name string) rfsInfo {
	dir := e.Type == ftp.EntryTypeFolder
	if e.Type == ftp.EntryTypeLink {
		// A link's kind isn't listed: a name with a media extension is
		// taken for a file, anything else for a folder.
		ext := strings.ToLower(path.Ext(name))
		dir = !(videoExts[ext] || audioExts[ext] || ext == ".nfo" || ext == ".jpg" || ext == ".png" || dlSubtitleExt(ext))
	}
	return rfsInfo{name: name, size: int64(e.Size), mod: e.Time, dir: dir}
}

func dlSubtitleExt(ext string) bool {
	switch ext {
	case ".srt", ".ass", ".ssa", ".vtt", ".sub", ".idx", ".sup":
		return true
	}
	return false
}

func (f *ftpConn) ReadDir(p string) ([]fs.FileInfo, error) {
	entries, err := f.c.List(p)
	if err != nil {
		return nil, ftpErr(err, p)
	}
	out := make([]fs.FileInfo, 0, len(entries))
	for _, e := range entries {
		name := path.Base(strings.ReplaceAll(e.Name, "\\", "/"))
		if name == "." || name == ".." || name == "/" || name == "" {
			continue
		}
		out = append(out, ftpInfo(e, name))
	}
	return out, nil
}

func (f *ftpConn) Stat(p string) (fs.FileInfo, error) {
	p = slashClean(p)
	if p == "/" {
		return rfsInfo{name: "/", dir: true}, nil
	}
	name := path.Base(p)
	// SIZE answers for files only; a folder (or a server without SIZE)
	// is looked up in its parent's listing.
	if size, err := f.c.FileSize(p); err == nil {
		var mod time.Time
		if f.c.IsGetTimeSupported() {
			mod, _ = f.c.GetTime(p)
		}
		return rfsInfo{name: name, size: size, mod: mod}, nil
	} else if isRFSTransportErr(err) {
		return nil, err
	}
	entries, err := f.c.List(path.Dir(p))
	if err != nil {
		return nil, ftpErr(err, p)
	}
	for _, e := range entries {
		if path.Base(strings.ReplaceAll(e.Name, "\\", "/")) == name {
			info := ftpInfo(e, name)
			return info, nil
		}
	}
	return nil, &fs.PathError{Op: "stat", Path: p, Err: fs.ErrNotExist}
}

func (f *ftpConn) Open(p string) (rfsFile, error) {
	fi, err := f.Stat(p)
	if err != nil {
		return nil, err
	}
	if fi.IsDir() {
		return nil, &fs.PathError{Op: "open", Path: p, Err: errors.New("is a directory")}
	}
	return &ftpFile{srv: f.srv, path: slashClean(p), size: fi.Size(), mod: fi.ModTime()}, nil
}

// ReadFile reads a small file over this control connection.
func (f *ftpConn) ReadFile(p string, max int64) ([]byte, error) {
	r, err := f.c.Retr(p)
	if err != nil {
		return nil, ftpErr(err, p)
	}
	b, rerr := io.ReadAll(io.LimitReader(r, max))
	cerr := r.Close()
	if rerr != nil {
		return nil, rerr
	}
	if cerr != nil && int64(len(b)) < max {
		return nil, cerr
	}
	return b, nil
}

func (f *ftpConn) Close() error {
	done := make(chan struct{})
	go func() { _ = f.c.Quit(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
	return nil
}

// ftpFile reads one file over its own control connection. A read that
// continues where the last one stopped keeps reading the same transfer; a
// short jump forward reads through the gap and keeps it for the reads
// that will ask for it (the gateway reads blocks in parallel, slightly out
// of order); any other jump starts a new transfer at the offset (REST).
type ftpFile struct {
	srv  store.MountServer
	path string
	size int64
	mod  time.Time

	mu    sync.Mutex // one read at a time
	c     *ftp.ServerConn
	r     *ftp.Response
	pos   int64
	stash []ftpStash
	held  int

	cmu    sync.Mutex // guards raws and closed (Close doesn't wait for a read)
	raws   []net.Conn
	closed bool
}

type ftpStash struct {
	off  int64
	data []byte
}

const (
	ftpSkipMax  = 16 << 20 // a jump forward this short reads through the gap
	ftpStashMax = 24 << 20
)

func (f *ftpFile) Size() int64        { return f.size }
func (f *ftpFile) ModTime() time.Time { return f.mod }

func (f *ftpFile) track(c net.Conn) {
	f.cmu.Lock()
	defer f.cmu.Unlock()
	if f.closed {
		_ = c.Close()
		return
	}
	f.raws = append(f.raws, c)
}

// dropConn closes the transfer and the control connection.
func (f *ftpFile) dropConn() {
	f.cmu.Lock()
	for _, c := range f.raws {
		_ = c.Close()
	}
	f.raws = nil
	f.cmu.Unlock()
	f.c, f.r = nil, nil
}

// Close closes every connection of the file, also under a read in progress.
func (f *ftpFile) Close() error {
	f.cmu.Lock()
	f.closed = true
	for _, c := range f.raws {
		_ = c.Close()
	}
	f.raws = nil
	f.cmu.Unlock()
	return nil
}

func (f *ftpFile) isClosed() bool {
	f.cmu.Lock()
	defer f.cmu.Unlock()
	return f.closed
}

// start begins a transfer at off.
func (f *ftpFile) start(off int64) error {
	if f.r != nil {
		// Ending a transfer early leaves servers' replies unpredictable:
		// a new control connection is the safe way on.
		f.dropConn()
	}
	if f.c == nil {
		c, err := dialFTPConn(f.srv, 10*time.Second, f.track)
		if err != nil {
			return err
		}
		f.c = c
	}
	r, err := f.c.RetrFrom(f.path, uint64(off))
	if err != nil {
		f.dropConn()
		return ftpErr(err, f.path)
	}
	f.r, f.pos = r, off
	return nil
}

func (f *ftpFile) keep(off int64, data []byte) {
	f.stash = append(f.stash, ftpStash{off: off, data: data})
	f.held += len(data)
	for f.held > ftpStashMax && len(f.stash) > 0 {
		f.held -= len(f.stash[0].data)
		f.stash = f.stash[1:]
	}
}

func (f *ftpFile) ReadAt(p []byte, off int64) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.isClosed() {
		return 0, os.ErrClosed
	}
	if off >= f.size {
		return 0, io.EOF
	}
	for i, s := range f.stash {
		if off >= s.off && off+int64(len(p)) <= s.off+int64(len(s.data)) {
			n := copy(p, s.data[off-s.off:])
			if off+int64(n) == s.off+int64(len(s.data)) && off == s.off {
				f.held -= len(s.data)
				f.stash = append(f.stash[:i:i], f.stash[i+1:]...)
			}
			return n, nil
		}
	}
	want := p
	if rem := f.size - off; int64(len(want)) > rem {
		want = want[:rem]
	}
	if f.r == nil || off < f.pos || off-f.pos > ftpSkipMax {
		if err := f.start(off); err != nil {
			return 0, err
		}
	}
	for f.pos < off {
		n := min(int64(chunkSize)-f.pos%chunkSize, off-f.pos)
		buf := make([]byte, n)
		if _, err := io.ReadFull(f.r, buf); err != nil {
			f.dropConn()
			return 0, fmt.Errorf("ftp: %w", err)
		}
		f.keep(f.pos, buf)
		f.pos += n
	}
	n, err := io.ReadFull(f.r, want)
	f.pos += int64(n)
	if err != nil {
		f.dropConn()
		if n > 0 {
			return n, nil // the caller asks again for the rest
		}
		return 0, fmt.Errorf("ftp: %w", err)
	}
	if f.pos >= f.size && f.r != nil {
		// The whole file came: end the transfer cleanly and keep the
		// connection for a later jump back.
		if cerr := f.r.Close(); cerr != nil {
			f.dropConn()
		}
		f.r = nil
	}
	if len(want) < len(p) {
		return n, io.EOF
	}
	return n, nil
}
