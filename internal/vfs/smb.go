package vfs

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/hirochachacha/go-smb2"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// smbConn is one authenticated SMB session to a server, shared by browsing
// and streaming, with its mounted shares.
type smbConn struct {
	mu       sync.Mutex
	key      string
	tcp      net.Conn
	sess     *smb2.Session
	shares   map[string]*smb2.Share
	lastUsed time.Time
	broken   bool
	active   int // gateway files open on it (smbHandle); never reaped while > 0
}

var smbPool = struct {
	sync.Mutex
	m       map[string]*smbConn
	reaping bool
}{m: map[string]*smbConn{}}

func smbKey(srv store.MountServer) string {
	e := EndpointOf(srv)
	return strings.Join([]string{srv.ID, e.HostPort(), srv.Username, srv.Password}, "\x00")
}

func dialSMBSession(srv store.MountServer, timeout time.Duration) (net.Conn, *smb2.Session, error) {
	e := EndpointOf(srv)
	if e.Host == "" {
		return nil, nil, &UserError{Message: i18n.T("vfs.err.hostRequired")}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var d net.Dialer
	tcp, err := d.DialContext(ctx, "tcp", e.HostPort())
	if err != nil {
		return nil, nil, Humanize(err, e.Port)
	}
	user, domain := srv.Username, ""
	if i := strings.IndexAny(user, `\/`); i > 0 {
		domain, user = user[:i], user[i+1:]
	}
	if user == "" {
		user = "guest"
	}
	dialer := &smb2.Dialer{Initiator: &smb2.NTLMInitiator{User: user, Password: srv.Password, Domain: domain}}
	sess, err := dialer.DialContext(ctx, tcp)
	if err != nil {
		_ = tcp.Close()
		return nil, nil, Humanize(err, e.Port)
	}
	return tcp, sess, nil
}

func getSMB(srv store.MountServer) (*smbConn, error) {
	key := smbKey(srv)
	smbPool.Lock()
	c := smbPool.m[key]
	if c != nil && !c.broken {
		c.lastUsed = time.Now()
		smbPool.Unlock()
		return c, nil
	}
	if !smbPool.reaping {
		smbPool.reaping = true
		go reapSMB()
	}
	smbPool.Unlock()

	tcp, sess, err := dialSMBSession(srv, 8*time.Second)
	if err != nil {
		return nil, err
	}
	c = &smbConn{key: key, tcp: tcp, sess: sess, shares: map[string]*smb2.Share{}, lastUsed: time.Now()}
	smbPool.Lock()
	if old := smbPool.m[key]; old != nil {
		if !old.broken {
			// Another caller connected meanwhile and may be using it: keep
			// that session and drop this one.
			old.lastUsed = time.Now()
			smbPool.Unlock()
			go c.close()
			return old, nil
		}
		go old.close()
	}
	smbPool.m[key] = c
	smbPool.Unlock()
	return c, nil
}

func reapSMB() {
	for {
		time.Sleep(time.Minute)
		smbPool.Lock()
		for k, c := range smbPool.m {
			// A session that streams a file (one long HTTP response, no
			// new opens) stays: closing it under mpv cut the stream, and
			// mpv took the failed read as the end of the film.
			if c.broken || (c.active == 0 && time.Since(c.lastUsed) > 6*time.Minute) {
				delete(smbPool.m, k)
				go c.close()
			}
		}
		smbPool.Unlock()
	}
}

func (c *smbConn) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Bounded: on a dead session these never get a reply.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	for _, sh := range c.shares {
		_ = sh.WithContext(ctx).Umount()
	}
	c.shares = map[string]*smb2.Share{}
	if c.sess != nil {
		_ = c.sess.WithContext(ctx).Logoff()
	}
	if c.tcp != nil {
		_ = c.tcp.Close()
	}
}

func (c *smbConn) share(name string) (*smb2.Share, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if sh, ok := c.shares[strings.ToLower(name)]; ok {
		return sh, nil
	}
	sh, err := c.sess.Mount(name)
	if err != nil {
		return nil, err
	}
	c.shares[strings.ToLower(name)] = sh
	return sh, nil
}

func isTransportErr(err error) bool {
	var te *smb2.TransportError
	if errors.As(err, &te) {
		return true
	}
	var ce *smb2.ContextError // our own time limit on a session that stopped answering
	if errors.As(err, &ce) {
		return true
	}
	if errors.Is(err, io.EOF) || errors.Is(err, net.ErrClosed) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "connection") || strings.Contains(s, "use of closed")
}

// withSMB runs fn on a pooled session, reconnecting once when the session
// has gone stale (NAS reboot, network change).
func withSMB(srv store.MountServer, fn func(c *smbConn) error) error {
	for attempt := 0; attempt < 2; attempt++ {
		c, err := getSMB(srv)
		if err != nil {
			return err
		}
		err = fn(c)
		if err == nil {
			return nil
		}
		if attempt == 0 && isTransportErr(err) {
			smbPool.Lock()
			c.broken = true
			smbPool.Unlock()
			continue
		}
		return err
	}
	return errors.New("smb: unreachable")
}

// ListSMBShares lists the disk shares of a server (administrative ones
// such as IPC$ and C$ hidden).
func ListSMBShares(srv store.MountServer) ([]string, error) {
	var out []string
	err := withSMB(srv, func(c *smbConn) error {
		names, err := c.sess.ListSharenames()
		if err != nil {
			return err
		}
		out = out[:0]
		for _, n := range names {
			if strings.HasSuffix(n, "$") {
				continue
			}
			out = append(out, n)
		}
		return nil
	})
	if err != nil {
		return nil, Humanize(err, EndpointOf(srv).Port)
	}
	naturalSortStrings(out)
	return out, nil
}

// smbLocate maps a browsing path ("/", "/Movies/2024") to a share and a
// path inside it, honouring the share/folder the server was set up with.
func smbLocate(srv store.MountServer, p string) (share, rel string) {
	base := strings.Trim(strings.ReplaceAll(EndpointOf(srv).Path, "\\", "/"), "/")
	p = strings.Trim(p, "/")
	full := strings.Trim(base+"/"+p, "/")
	if full == "" {
		return "", ""
	}
	share, rel, _ = strings.Cut(full, "/")
	return share, rel
}

func listSMB(srv store.MountServer, gatewayBase, p string) ([]Entry, error) {
	share, rel := smbLocate(srv, p)
	if share == "" {
		names, err := ListSMBShares(srv)
		if err != nil {
			return nil, err
		}
		out := make([]Entry, 0, len(names))
		for _, n := range names {
			out = append(out, Entry{Name: n, Path: joinPath(p, n), Kind: "share"})
		}
		return out, nil
	}
	var infos []os.FileInfo
	err := withSMB(srv, func(c *smbConn) error {
		sh, err := c.share(share)
		if err != nil {
			return err
		}
		dir := rel
		if dir == "" {
			dir = "."
		}
		infos, err = sh.ReadDir(dir)
		return err
	})
	if err != nil {
		return nil, Humanize(err, EndpointOf(srv).Port)
	}
	out := make([]Entry, 0, len(infos))
	// If this folder itself holds BDMV/index.bdmv (e.g. a pinned or directly
	// opened Blu-ray folder), present it as one playable disc instead of empty.
	for _, fi := range infos {
		if fi.IsDir() && strings.EqualFold(fi.Name(), "BDMV") && isSMBBdmv(srv, share, rel) {
			discName := path.Base(strings.TrimRight(rel, "/"))
			if discName == "" || discName == "." {
				discName = share
			}
			fullShare := strings.Trim(share+"/"+rel, "/")
			display := "smb://" + EndpointOf(srv).Host + "/" + fullShare
			m := BuildMediaItemFromPath(display, discName, 0, srv.ID, "", "", true)
			return []Entry{{Name: discName, Path: p, Kind: "disc", ModTime: fi.ModTime().UnixMilli(), Media: &m}}, nil
		}
	}

	type dirCand struct {
		idx     int
		name    string
		child   string
		inShare string
		mod     int64
	}
	var dirs []dirCand
	for _, fi := range infos {
		name := fi.Name()
		if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "@") || strings.HasPrefix(name, "#") || name == "$RECYCLE.BIN" || name == "System Volume Information" {
			continue
		}
		childPath := joinPath(p, name)
		inShare := strings.Trim(rel+"/"+name, "/")
		if fi.IsDir() {
			if strings.EqualFold(name, "BDMV") || strings.EqualFold(name, "CERTIFICATE") {
				continue
			}
			dirs = append(dirs, dirCand{idx: len(out), name: name, child: childPath, inShare: inShare, mod: fi.ModTime().UnixMilli()})
			out = append(out, Entry{Name: name, Path: childPath, Kind: "folder", ModTime: fi.ModTime().UnixMilli()})
			continue
		}
		ext := strings.ToLower(path.Ext(name))
		if !videoExts[ext] && !audioExts[ext] {
			continue
		}
		stream := fmt.Sprintf("%s/stream/smb/%s?path=%s", gatewayBase, url.PathEscape(srv.ID), url.QueryEscape(share+"/"+inShare))
		display := "smb://" + EndpointOf(srv).Host + "/" + share + "/" + inShare
		m := BuildMediaItemFromPath(display, name, fi.Size(), srv.ID, "", stream, false)
		out = append(out, Entry{Name: name, Path: childPath, Kind: kindForExt(ext), Size: fi.Size(), ModTime: fi.ModTime().UnixMilli(), Media: &m})
	}
	// Probe subfolders concurrently to recognize BDMV disc folders ("原盘").
	if len(dirs) > 0 {
		host := EndpointOf(srv).Host
		var wg sync.WaitGroup
		sem := make(chan struct{}, 6)
		for _, d := range dirs {
			wg.Add(1)
			go func(d dirCand) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if isSMBBdmv(srv, share, d.inShare) {
					display := "smb://" + host + "/" + share + "/" + d.inShare
					m := BuildMediaItemFromPath(display, d.name, 0, srv.ID, "", "", true)
					out[d.idx] = Entry{Name: d.name, Path: d.child, Kind: "disc", ModTime: d.mod, Media: &m}
				}
			}(d)
		}
		wg.Wait()
	}
	return out, nil
}

type bdmvCacheItem struct {
	isBDMV bool
	at     time.Time
}

var bdmvDirCache = struct {
	sync.Mutex
	m map[string]bdmvCacheItem
}{m: map[string]bdmvCacheItem{}}

func isSMBBdmv(srv store.MountServer, share, inShare string) bool {
	key := "smb|" + srv.ID + "|" + share + "|" + inShare
	bdmvDirCache.Lock()
	if c, ok := bdmvDirCache.m[key]; ok && time.Since(c.at) < 2*time.Minute {
		bdmvDirCache.Unlock()
		return c.isBDMV
	}
	bdmvDirCache.Unlock()

	target := strings.Trim(inShare+"/BDMV/index.bdmv", "/")
	found := false
	_ = withSMB(srv, func(c *smbConn) error {
		sh, err := c.share(share)
		if err != nil {
			return err
		}
		if _, err := sh.Stat(target); err == nil {
			found = true
		}
		return nil
	})
	bdmvDirCache.Lock()
	bdmvDirCache.m[key] = bdmvCacheItem{isBDMV: found, at: time.Now()}
	bdmvDirCache.Unlock()
	return found
}

// smbFile streams one file through a pooled session; closing it closes only
// the file.
type smbFile struct {
	f    *smb2.File
	size int64
	mod  time.Time
}

// OpenSMBFile opens share/path on srv for the gateway.
func OpenSMBFile(srv store.MountServer, sharePath string) (*smbFile, error) {
	share, rel, _ := strings.Cut(strings.Trim(strings.ReplaceAll(sharePath, "\\", "/"), "/"), "/")
	var out *smbFile
	err := withSMB(srv, func(c *smbConn) error {
		sh, err := c.share(share)
		if err != nil {
			return err
		}
		f, err := sh.Open(rel)
		if err != nil {
			return err
		}
		st, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return err
		}
		out = &smbFile{f: f, size: st.Size(), mod: st.ModTime()}
		return nil
	})
	return out, err
}

// smbHandle is a file the gateway streams. Every request for the same file
// shares it for a while (mpv opens a new request per seek, so a file that
// makes it seek often no longer costs an open and a stat each time). Reads
// go through the block cache, are retried on a new session after network
// errors, and a short read is completed instead of ending the response
// early (mpv's HTTP stream takes a failed transfer as the end of the file).
type smbHandle struct {
	srv  store.MountServer
	path string
	hk   string // smbHandles key
	key  string // block cache identity: server, path, size, mtime
	size int64
	mod  time.Time

	mu     sync.Mutex
	cur    *smbOpened
	gen    int
	closed bool // reaped: a late read fails instead of reopening

	refs int // guarded by smbHandles
	idle time.Time
}

// smbOpened is one open of a gateway file on a session. Its requests use
// their own context: cancel aborts every one of them (go-smb2 waits for a
// reply or for credits without any timeout, so a dead session hung the
// stream for good).
type smbOpened struct {
	f      *smb2.File
	conn   *smbConn
	cancel context.CancelFunc
}

func (o *smbOpened) close() {
	if o == nil {
		return
	}
	t := time.AfterFunc(3*time.Second, o.cancel)
	_ = o.f.Close()
	t.Stop()
	o.cancel()
	smbPool.Lock()
	o.conn.active--
	o.conn.lastUsed = time.Now()
	smbPool.Unlock()
}

var smbHandles = struct {
	sync.Mutex
	m       map[string]*smbHandle
	reaping bool
}{m: map[string]*smbHandle{}}

const (
	smbHandleIdle   = 15 * time.Second // an unused handle is closed after this
	smbRetryWindow  = 15 * time.Second // how long a read or open keeps retrying
	smbReadWatchdog = 30 * time.Second // a single read hung this long kills its session
)

// AcquireSMBHandle opens share/path on srv for the gateway, or shares the
// handle already open. Release it when the request is done.
func AcquireSMBHandle(srv store.MountServer, sharePath string) (*smbHandle, error) {
	sharePath = strings.Trim(strings.ReplaceAll(sharePath, "\\", "/"), "/")
	hk := smbKey(srv) + "\x00" + sharePath
	smbHandles.Lock()
	if h := smbHandles.m[hk]; h != nil {
		h.refs++
		smbHandles.Unlock()
		return h, nil
	}
	if !smbHandles.reaping {
		smbHandles.reaping = true
		go reapSMBHandles()
	}
	smbHandles.Unlock()

	o, size, mod, err := openSMBRetrying(srv, sharePath)
	if err != nil {
		return nil, err
	}
	h := &smbHandle{srv: srv, path: sharePath, hk: hk, size: size, mod: mod, cur: o, refs: 1}
	h.key = fmt.Sprintf("%s\x00%s\x00%d\x00%d", cacheSpace(srv), sharePath, size, mod.UnixNano())
	smbHandles.Lock()
	if old := smbHandles.m[hk]; old != nil { // another request opened it meanwhile
		old.refs++
		smbHandles.Unlock()
		o.close()
		return old, nil
	}
	smbHandles.m[hk] = h
	smbHandles.Unlock()
	return h, nil
}

// Release ends one request's use of the handle.
func (h *smbHandle) Release() {
	smbHandles.Lock()
	h.refs--
	h.idle = time.Now()
	smbHandles.Unlock()
}

// Size and ModTime are the file's, as opened.
func (h *smbHandle) Size() int64        { return h.size }
func (h *smbHandle) ModTime() time.Time { return h.mod }

// Cached reads the file through the block cache.
func (h *smbHandle) Cached() io.ReaderAt { return blockReader{file: h.key, src: h, size: h.size} }

func reapSMBHandles() {
	for {
		time.Sleep(5 * time.Second)
		var drop []*smbHandle
		smbHandles.Lock()
		for k, h := range smbHandles.m {
			if h.refs <= 0 && time.Since(h.idle) > smbHandleIdle {
				delete(smbHandles.m, k)
				drop = append(drop, h)
			}
		}
		smbHandles.Unlock()
		for _, h := range drop {
			h.mu.Lock()
			h.cur.close()
			h.cur = nil
			h.closed = true
			h.mu.Unlock()
		}
	}
}

// openSMB opens share/path and counts it on its session.
func openSMB(srv store.MountServer, sharePath string) (*smbOpened, int64, time.Time, error) {
	share, rel, _ := strings.Cut(sharePath, "/")
	var (
		o    *smbOpened
		size int64
		mod  time.Time
	)
	err := withSMB(srv, func(c *smbConn) error {
		sh, err := c.share(share)
		if err != nil {
			return err
		}
		ctx, cancel := context.WithCancel(context.Background())
		// Opening has its own limit: a dead session never answers.
		t := time.AfterFunc(20*time.Second, cancel)
		defer t.Stop()
		f, err := sh.WithContext(ctx).Open(rel)
		if err != nil {
			cancel()
			return err
		}
		st, err := f.Stat()
		if err != nil {
			_ = f.Close()
			cancel()
			return err
		}
		o, size, mod = &smbOpened{f: f, conn: c, cancel: cancel}, st.Size(), st.ModTime()
		return nil
	})
	if err != nil {
		return nil, 0, time.Time{}, err
	}
	smbPool.Lock()
	o.conn.active++
	o.conn.lastUsed = time.Now()
	smbPool.Unlock()
	return o, size, mod, nil
}

// openSMBRetrying is openSMB that keeps trying through a network blip (a
// NAS waking up, Wi-Fi roaming) instead of failing the request: mpv ends
// playback on an HTTP error.
func openSMBRetrying(srv store.MountServer, sharePath string) (*smbOpened, int64, time.Time, error) {
	deadline := time.Now().Add(smbRetryWindow)
	delay := 300 * time.Millisecond
	for {
		o, size, mod, err := openSMB(srv, sharePath)
		if err == nil || !isTransportErr(err) || time.Now().Add(delay).After(deadline) {
			return o, size, mod, err
		}
		time.Sleep(delay)
		delay = min(delay*2, 2*time.Second)
	}
}

// kill drops a session whose reads hang: closing the connection fails
// every request waiting on it, and they reopen on a new session.
func (c *smbConn) kill() {
	smbPool.Lock()
	c.broken = true
	smbPool.Unlock()
	if c.tcp != nil {
		_ = c.tcp.Close()
	}
}

func (h *smbHandle) current() (*smbOpened, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cur, h.gen
}

// reopen replaces the open of generation gen (a read on it failed) with a
// fresh one, unless another reader already did.
func (h *smbHandle) reopen(gen int, cause error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return os.ErrClosed
	}
	if h.gen != gen {
		return nil
	}
	if h.cur != nil && isTransportErr(cause) {
		smbPool.Lock()
		h.cur.conn.broken = true
		smbPool.Unlock()
	}
	h.cur.close()
	h.cur = nil
	o, size, mod, err := openSMB(h.srv, h.path)
	if err != nil {
		return err
	}
	if size != h.size || !mod.Equal(h.mod) {
		o.close()
		dropCachedFile(h.key)
		return fmt.Errorf("smb: %s changed while playing", path.Base(h.path))
	}
	h.cur = o
	h.gen++
	return nil
}

// ReadAt reads the file (uncached), completing short reads and riding out
// network errors for up to smbRetryWindow.
func (h *smbHandle) ReadAt(p []byte, off int64) (int, error) {
	n := 0
	deadline := time.Now().Add(smbRetryWindow)
	delay := 200 * time.Millisecond
	for n < len(p) {
		at := off + int64(n)
		if at >= h.size {
			return n, io.EOF
		}
		o, gen := h.current()
		var (
			m   int
			err error
		)
		if o == nil {
			err = errors.New("smb: file not open")
		} else {
			dog := time.AfterFunc(smbReadWatchdog, func() {
				o.cancel()
				o.conn.kill()
			})
			m, err = o.f.ReadAt(p[n:], at)
			dog.Stop()
		}
		n += m
		if n == len(p) {
			break
		}
		if m > 0 && (err == nil || err == io.EOF) {
			continue // a short read: ask for the rest
		}
		if err == nil || err == io.EOF {
			err = io.ErrUnexpectedEOF // nothing came back before the end of the file
		}
		if time.Now().Add(delay).After(deadline) {
			return n, err
		}
		time.Sleep(delay)
		delay = min(delay*2, 2*time.Second)
		if rerr := h.reopen(gen, err); rerr != nil && !isTransportErr(rerr) {
			return n, rerr
		}
	}
	return n, nil
}

// scanSMBRoot is used by tests of a share: it mounts it.
func checkSMBShare(srv store.MountServer, share string) error {
	return withSMB(srv, func(c *smbConn) error {
		sh, err := c.share(share)
		if err != nil {
			return err
		}
		_, err = sh.Stat(".")
		return err
	})
}
