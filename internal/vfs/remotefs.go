package vfs

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/textproto"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/pkg/sftp"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/nfs3"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// The remote file layer: NFS, SFTP and FTP servers browsed, scanned,
// streamed and downloaded the same way, through pooled connections and a
// shared gateway handle per file (block cache, retries, idle reaping), as
// SMB is in smb.go.
//
// Paths inside a connection ("conn paths") are slash-separated and
// absolute: from the export's root for NFS, from the server's root for
// SFTP and FTP. A file's stable address is
// nfs://host[:port]/<export>/<path>, sftp://host[:port]/<path> or
// ftp://host[:port]/<path>; browsing paths ("/Movies") are relative to the
// folder the server was set up with.

// IsRemoteFS reports whether protocol is served by the remote file layer.
func IsRemoteFS(protocol string) bool {
	return protocol == "NFS" || protocol == "SFTP" || protocol == "FTP"
}

// rfsConn is one connection (or session) to a server.
type rfsConn interface {
	ReadDir(p string) ([]fs.FileInfo, error)
	Stat(p string) (fs.FileInfo, error)
	Open(p string) (rfsFile, error)
	Close() error
}

// rfsFile is an open file.
type rfsFile interface {
	io.ReaderAt
	Size() int64
	ModTime() time.Time
	Close() error
}

// rfsSmallReader is a connection that reads a small file itself (FTP,
// whose Open needs a connection of its own).
type rfsSmallReader interface {
	ReadFile(p string, max int64) ([]byte, error)
}

func rfsDial(srv store.MountServer) (rfsConn, error) {
	switch srv.Protocol {
	case "NFS":
		return dialNFS(srv, 10*time.Second)
	case "SFTP":
		c, _, err := dialSFTP(srv, 10*time.Second, true)
		return c, err
	case "FTP":
		return dialFTP(srv, 10*time.Second)
	}
	return nil, fmt.Errorf("unsupported protocol %q", srv.Protocol)
}

// rfsShared: one connection serves any number of concurrent calls. An FTP
// control connection runs one command at a time, so FTP gets a few.
func rfsShared(protocol string) bool { return protocol != "FTP" }

const rfsMaxExclusive = 3 // FTP control connections per server for listing

func rfsKey(srv store.MountServer) string {
	e := EndpointOf(srv)
	return strings.Join([]string{srv.ID, srv.Protocol, e.Scheme, e.HostPort(), e.Path, srv.Username, srv.Password,
		srv.PrivateKey, srv.KeyPassphrase, strconv.Itoa(srv.UID), strconv.Itoa(srv.GID), strconv.Itoa(srv.MountPort),
		strconv.FormatBool(srv.SkipTLSVerify)}, "\x00")
}

// cacheSpace names where a server's data comes from (protocol, address,
// root, account) for the block cache, so a server edited to point
// elsewhere under the same ID reads nothing of the old one. A hash: no
// login detail is in it.
func cacheSpace(srv store.MountServer) string {
	e := EndpointOf(srv)
	sum := sha256.Sum256([]byte(strings.Join([]string{srv.ID, srv.Protocol, e.Scheme, strings.ToLower(e.HostPort()), e.Path, srv.Username,
		strconv.Itoa(srv.UID), strconv.Itoa(srv.GID), strconv.Itoa(srv.MountPort)}, "\x00")))
	return hex.EncodeToString(sum[:12])
}

/* ---------- Addresses ---------- */

// rfsScheme is the scheme of a protocol's stable addresses.
func rfsScheme(protocol string) string {
	switch protocol {
	case "NFS":
		return "nfs"
	case "SFTP":
		return "sftp"
	}
	return "ftp"
}

// rfsPrefix is scheme://host[:port] of srv's addresses, the port left out
// when it is the protocol's default.
func rfsPrefix(srv store.MountServer) string {
	e := EndpointOf(srv)
	host := e.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if e.Port != DefaultPort(srv.Protocol, e.Scheme) {
		host += ":" + strconv.Itoa(e.Port)
	}
	return rfsScheme(srv.Protocol) + "://" + host
}

func slashClean(p string) string {
	return path.Clean("/" + strings.ReplaceAll(p, "\\", "/"))
}

// nfsExport is srv's export path ("/" + trimmed).
func nfsExport(srv store.MountServer) string { return slashClean(EndpointOf(srv).Path) }

// rfsRoot is the conn path of the folder srv was set up with.
func rfsRoot(srv store.MountServer) string {
	if srv.Protocol == "NFS" {
		return "/"
	}
	return slashClean(EndpointOf(srv).Path)
}

// rfsBrowse maps a browsing path to a conn path.
func rfsBrowse(srv store.MountServer, p string) string {
	return slashClean(rfsRoot(srv) + "/" + p)
}

// RemoteAddress is the stable address of a conn path of srv.
func RemoteAddress(srv store.MountServer, connPath string) string {
	p := slashClean(connPath)
	if srv.Protocol == "NFS" {
		p = slashClean(nfsExport(srv) + "/" + p)
	}
	return rfsPrefix(srv) + p
}

// remoteDisplay is the one-line address of an NFS, SFTP or FTP server:
// nfs://host[:port]/export, sftp://host[:port]/folder, ftp(s)://….
func remoteDisplay(srv store.MountServer, e Endpoint) string {
	s := rfsPrefix(srv)
	if srv.Protocol == "FTP" && strings.EqualFold(e.Scheme, "ftps") {
		s = "ftps" + strings.TrimPrefix(s, "ftp")
	}
	if p := strings.Trim(strings.ReplaceAll(e.Path, "\\", "/"), "/"); p != "" {
		s += "/" + p
	}
	return s
}

// parseRemoteAddress splits an SFTP or FTP address the user typed:
// sftp://[user@]host[:port]/path, ftp(s)://…, user@host:/path, host/path.
func parseRemoteAddress(protocol, a string) (scheme, host string, port int, p string) {
	if i := strings.Index(a, "://"); i > 0 {
		if s := strings.ToLower(a[:i]); protocol == "FTP" && s == "ftps" {
			scheme = "ftps"
		}
		a = a[i+3:]
	}
	a = strings.ReplaceAll(a, "\\", "/")
	hostPart, rest, _ := strings.Cut(a, "/")
	if at := strings.LastIndexByte(hostPart, '@'); at >= 0 {
		hostPart = hostPart[at+1:]
	}
	// scp style host:/path, or host:path
	if !strings.HasPrefix(hostPart, "[") && strings.Count(hostPart, ":") == 1 {
		h, after, _ := strings.Cut(hostPart, ":")
		if n, err := strconv.Atoi(after); err == nil && n > 0 && n < 65536 {
			host, port = h, n
		} else {
			host = h
			rest = strings.TrimLeft(after+"/"+rest, "/")
		}
	} else {
		host, port = splitHostPort(hostPart)
	}
	if r := strings.Trim(rest, "/"); r != "" {
		p = "/" + r
	}
	return
}

// rfsAddrPath is the path part of a remote address (after the host), or
// false when addr isn't an address of srv's protocol.
func rfsAddrPath(protocol, addr string) (string, bool) {
	i := strings.Index(addr, "://")
	if i <= 0 {
		return "", false
	}
	scheme := strings.ToLower(addr[:i])
	want := rfsScheme(protocol)
	if scheme != want && !(want == "ftp" && scheme == "ftps") {
		return "", false
	}
	rest := addr[i+3:]
	j := strings.IndexByte(rest, '/')
	if j < 0 {
		return "/", true
	}
	return slashClean(rest[j:]), true
}

// rfsConnPathOf turns a stable address of srv into a conn path.
func rfsConnPathOf(srv store.MountServer, addr string) (string, bool) {
	p, ok := rfsAddrPath(srv.Protocol, addr)
	if !ok {
		return "", false
	}
	if srv.Protocol == "NFS" {
		exp := nfsExport(srv)
		if exp == "/" {
			return p, true
		}
		rest, found := strings.CutPrefix(p, exp)
		if !found || (rest != "" && rest[0] != '/') {
			return "", false
		}
		return slashClean(rest), true
	}
	return p, true
}

// RemoteConnPath is rfsConnPathOf for package service.
func RemoteConnPath(srv store.MountServer, addr string) (string, bool) {
	return rfsConnPathOf(srv, addr)
}

// RemoteStreamURL is the gateway address of a conn path of srv.
func RemoteStreamURL(gatewayBase string, srv store.MountServer, connPath string) string {
	return fmt.Sprintf("%s/stream/rfs/%s?path=%s", gatewayBase, url.PathEscape(srv.ID), url.QueryEscape(slashClean(connPath)))
}

// NFSFromUNC maps \\host\export\dir\file (the UNC path of Windows' own NFS
// client, which earlier versions used) to srv's nfs:// address.
func NFSFromUNC(srv store.MountServer, p string) (string, bool) {
	if srv.Protocol != "NFS" || !strings.HasPrefix(p, `\\`) {
		return "", false
	}
	rest := strings.ReplaceAll(p[2:], `\`, "/")
	host, sub, _ := strings.Cut(rest, "/")
	if !strings.EqualFold(host, EndpointOf(srv).Host) {
		return "", false
	}
	exp := nfsExport(srv)
	full := slashClean(sub)
	if exp != "/" {
		r, ok := strings.CutPrefix(full, exp)
		if !ok || (r != "" && r[0] != '/') {
			return "", false
		}
		full = slashClean(r)
	}
	return RemoteAddress(srv, full), true
}

/* ---------- Connection pool ---------- */

type rfsEntry struct {
	key      string
	c        rfsConn
	shared   bool
	lastUsed time.Time
	broken   bool
	busy     bool // an exclusive connection in use
	active   int  // gateway files open on it; never reaped while > 0
}

var rfsPool = struct {
	sync.Mutex
	m       map[string][]*rfsEntry
	slots   map[string]chan struct{}
	reaping bool
}{m: map[string][]*rfsEntry{}, slots: map[string]chan struct{}{}}

func rfsAcquire(srv store.MountServer) (*rfsEntry, error) {
	key := rfsKey(srv)
	shared := rfsShared(srv.Protocol)
	rfsPool.Lock()
	if !rfsPool.reaping {
		rfsPool.reaping = true
		go reapRFS()
	}
	slot := rfsPool.slots[key]
	if !shared && slot == nil {
		slot = make(chan struct{}, rfsMaxExclusive)
		rfsPool.slots[key] = slot
	}
	rfsPool.Unlock()
	if !shared {
		select {
		case slot <- struct{}{}:
		case <-time.After(30 * time.Second):
			return nil, errors.New("remote: all connections busy")
		}
	}
	rfsPool.Lock()
	for _, e := range rfsPool.m[key] {
		if !e.broken && (shared || !e.busy) {
			e.busy = !shared
			e.lastUsed = time.Now()
			rfsPool.Unlock()
			return e, nil
		}
	}
	rfsPool.Unlock()

	c, err := rfsDial(srv)
	if err != nil {
		if !shared {
			<-slot
		}
		return nil, err
	}
	e := &rfsEntry{key: key, c: c, shared: shared, lastUsed: time.Now(), busy: !shared}
	rfsPool.Lock()
	if shared {
		for _, o := range rfsPool.m[key] {
			if !o.broken { // another caller connected meanwhile
				o.lastUsed = time.Now()
				rfsPool.Unlock()
				go c.Close()
				return o, nil
			}
		}
	}
	rfsPool.m[key] = append(rfsPool.m[key], e)
	rfsPool.Unlock()
	return e, nil
}

// rfsRelease ends one use of e.
func rfsRelease(e *rfsEntry) {
	rfsPool.Lock()
	defer rfsPool.Unlock()
	e.lastUsed = time.Now()
	if !e.shared && e.busy {
		e.busy = false
		if s := rfsPool.slots[e.key]; s != nil {
			<-s
		}
	}
}

// rfsDrop takes a failed connection out of the pool and closes it; held
// marks an exclusive connection the caller still holds.
func rfsDrop(e *rfsEntry) {
	rfsPool.Lock()
	if !e.broken {
		e.broken = true
		list := rfsPool.m[e.key]
		for i, o := range list {
			if o == e {
				rfsPool.m[e.key] = append(list[:i:i], list[i+1:]...)
				break
			}
		}
	}
	if !e.shared && e.busy {
		e.busy = false
		if s := rfsPool.slots[e.key]; s != nil {
			<-s
		}
	}
	rfsPool.Unlock()
	go e.c.Close()
}

func reapRFS() {
	for {
		time.Sleep(time.Minute)
		var drop []*rfsEntry
		rfsPool.Lock()
		for k, list := range rfsPool.m {
			keep := list[:0]
			for _, e := range list {
				idle := time.Since(e.lastUsed)
				limit := 6 * time.Minute
				if !e.shared {
					limit = 2 * time.Minute // FTP servers drop idle control connections
				}
				if !e.busy && e.active == 0 && idle > limit {
					e.broken = true
					drop = append(drop, e)
					continue
				}
				keep = append(keep, e)
			}
			if len(keep) == 0 {
				delete(rfsPool.m, k)
			} else {
				rfsPool.m[k] = keep
			}
		}
		rfsPool.Unlock()
		for _, e := range drop {
			go e.c.Close()
		}
	}
}

// isRFSTransportErr: the connection failed (closed, reset, timed out), as
// opposed to the server answering with an error.
func isRFSTransportErr(err error) bool {
	if err == nil {
		return false
	}
	var ue *UserError
	if errors.As(err, &ue) {
		return false
	}
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) {
		return false
	}
	var tp *textproto.Error
	if errors.As(err, &tp) {
		return tp.Code == 421 || tp.Code == 425 || tp.Code == 426
	}
	if errors.Is(err, nfs3.ErrClosed) || errors.Is(err, sftp.ErrSSHFxConnectionLost) ||
		errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, net.ErrClosed) ||
		errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.EPIPE) {
		return true
	}
	var ne net.Error
	if errors.As(err, &ne) {
		return true
	}
	s := err.Error()
	return strings.Contains(s, "connection") || strings.Contains(s, "use of closed") || strings.Contains(s, "broken pipe") ||
		strings.Contains(s, "timeout") || strings.Contains(s, "deadline exceeded")
}

// rfsOpTimeout bounds one call on a pooled connection (a listing, a stat,
// an open, a small file): a server that stops answering on a connection
// that stays up would otherwise hold the call, and its gateway request,
// forever.
const rfsOpTimeout = 60 * time.Second

// withRFSEntry runs fn on a pooled connection, reconnecting once when the
// connection has gone stale (server restart, network change) or stalls.
func withRFSEntry(srv store.MountServer, fn func(e *rfsEntry) error) error {
	for attempt := 0; attempt < 2; attempt++ {
		e, err := rfsAcquire(srv)
		if err != nil {
			return err
		}
		// Closing the connection ends the stuck call with a transport error.
		dog := time.AfterFunc(rfsOpTimeout, func() { _ = e.c.Close() })
		err = fn(e)
		if !dog.Stop() && err == nil {
			err = os.ErrDeadlineExceeded // finished as it was closed: not to be used
		}
		if err == nil {
			rfsRelease(e)
			return nil
		}
		if isRFSTransportErr(err) {
			rfsDrop(e)
			if attempt == 0 {
				continue
			}
			return err
		}
		rfsRelease(e)
		return err
	}
	return errors.New("remote: unreachable")
}

func withRFS(srv store.MountServer, fn func(c rfsConn) error) error {
	return withRFSEntry(srv, func(e *rfsEntry) error { return fn(e.c) })
}

// rfsReadFile reads a small file (at most max bytes) on c.
func rfsReadFile(c rfsConn, p string, max int64) ([]byte, error) {
	if sr, ok := c.(rfsSmallReader); ok {
		return sr.ReadFile(p, max)
	}
	f, err := c.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.NewSectionReader(f, 0, min(f.Size(), max)))
}

/* ---------- Browsing ---------- */

func rfsHidden(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "@") || strings.HasPrefix(name, "#") ||
		name == "$RECYCLE.BIN" || name == "System Volume Information" || name == "lost+found"
}

func listRFS(srv store.MountServer, gatewayBase, p string) ([]Entry, error) {
	dir := rfsBrowse(srv, p)
	var infos []fs.FileInfo
	err := withRFS(srv, func(c rfsConn) error {
		var err error
		infos, err = c.ReadDir(dir)
		return err
	})
	if err != nil {
		return nil, Humanize(err, EndpointOf(srv).Port)
	}
	// A folder that itself holds BDMV/index.bdmv is one playable disc.
	for _, fi := range infos {
		if fi.IsDir() && strings.EqualFold(fi.Name(), "BDMV") && isRFSBdmv(srv, dir) {
			name := path.Base(dir)
			if name == "/" || name == "." {
				name = srv.Name
			}
			m := BuildMediaItemFromPath(RemoteAddress(srv, dir), name, 0, srv.ID, "", "", true)
			return []Entry{{Name: name, Path: p, Kind: "disc", ModTime: fi.ModTime().UnixMilli(), Media: &m}}, nil
		}
	}
	type dirCand struct {
		idx         int
		name, child string
		conn        string
		mod         int64
	}
	var dirs []dirCand
	out := make([]Entry, 0, len(infos))
	for _, fi := range infos {
		name := fi.Name()
		if rfsHidden(name) {
			continue
		}
		childPath := joinPath(p, name)
		conn := slashClean(dir + "/" + name)
		if fi.IsDir() {
			if strings.EqualFold(name, "BDMV") || strings.EqualFold(name, "CERTIFICATE") {
				continue
			}
			dirs = append(dirs, dirCand{idx: len(out), name: name, child: childPath, conn: conn, mod: fi.ModTime().UnixMilli()})
			out = append(out, Entry{Name: name, Path: childPath, Kind: "folder", ModTime: fi.ModTime().UnixMilli()})
			continue
		}
		ext := strings.ToLower(path.Ext(name))
		if !videoExts[ext] && !audioExts[ext] {
			continue
		}
		m := BuildMediaItemFromPath(RemoteAddress(srv, conn), name, fi.Size(), srv.ID, "", RemoteStreamURL(gatewayBase, srv, conn), false)
		out = append(out, Entry{Name: name, Path: childPath, Kind: kindForExt(ext), Size: fi.Size(), ModTime: fi.ModTime().UnixMilli(), Media: &m})
	}
	// Subfolders that are Blu-ray disc folders ("原盘").
	if len(dirs) > 0 {
		par := 6
		if !rfsShared(srv.Protocol) {
			par = rfsMaxExclusive
		}
		var wg sync.WaitGroup
		sem := make(chan struct{}, par)
		for _, d := range dirs {
			wg.Add(1)
			go func(d dirCand) {
				defer wg.Done()
				sem <- struct{}{}
				defer func() { <-sem }()
				if isRFSBdmv(srv, d.conn) {
					m := BuildMediaItemFromPath(RemoteAddress(srv, d.conn), d.name, 0, srv.ID, "", "", true)
					out[d.idx] = Entry{Name: d.name, Path: d.child, Kind: "disc", ModTime: d.mod, Media: &m}
				}
			}(d)
		}
		wg.Wait()
	}
	return out, nil
}

func isRFSBdmv(srv store.MountServer, dir string) bool {
	key := "rfs|" + srv.ID + "|" + dir
	bdmvDirCache.Lock()
	if c, ok := bdmvDirCache.m[key]; ok && time.Since(c.at) < 2*time.Minute {
		bdmvDirCache.Unlock()
		return c.isBDMV
	}
	bdmvDirCache.Unlock()
	found := false
	_ = withRFS(srv, func(c rfsConn) error {
		fi, err := c.Stat(slashClean(dir + "/BDMV/index.bdmv"))
		if err == nil && !fi.IsDir() {
			found = true
		}
		if err != nil && isRFSTransportErr(err) {
			return err
		}
		return nil
	})
	bdmvDirCache.Lock()
	bdmvDirCache.m[key] = bdmvCacheItem{isBDMV: found, at: time.Now()}
	bdmvDirCache.Unlock()
	return found
}

// RFSDiscFS reads a Blu-ray disc folder on an NFS, SFTP or FTP server; Dir
// is the folder's conn path.
type RFSDiscFS struct {
	Srv store.MountServer
	Dir string
}

func (d RFSDiscFS) ReadFile(rel string) ([]byte, error) {
	var out []byte
	err := withRFS(d.Srv, func(c rfsConn) error {
		var err error
		out, err = rfsReadFile(c, slashClean(d.Dir+"/"+rel), 16<<20)
		return err
	})
	return out, err
}

func (d RFSDiscFS) ReadDir(rel string) ([]fs.FileInfo, error) {
	var out []fs.FileInfo
	err := withRFS(d.Srv, func(c rfsConn) error {
		var err error
		out, err = c.ReadDir(slashClean(d.Dir + "/" + rel))
		return err
	})
	return out, err
}

// RemoteIsBDMV reports whether the folder at conn path dir holds a disc.
func RemoteIsBDMV(srv store.MountServer, dir string) bool { return isRFSBdmv(srv, dir) }

/* ---------- Gateway handles ---------- */

// rfsHandle is a file the gateway streams, shared by every request for it
// for a while (see smbHandle): reads go through the block cache, are
// retried on a new connection after network errors, and short reads are
// completed.
type rfsHandle struct {
	srv  store.MountServer
	path string
	hk   string
	key  string // block cache identity
	size int64
	mod  time.Time

	mu     sync.Mutex
	cur    *rfsOpened
	gen    int
	closed bool

	refs int // guarded by rfsHandles
	idle time.Time
}

type rfsOpened struct {
	f rfsFile
	e *rfsEntry

	once sync.Once
}

func (o *rfsOpened) closeFile() {
	o.once.Do(func() {
		done := make(chan struct{})
		go func() { _ = o.f.Close(); close(done) }()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	})
}

func (o *rfsOpened) close() {
	if o == nil {
		return
	}
	o.closeFile()
	rfsPool.Lock()
	o.e.active--
	o.e.lastUsed = time.Now()
	rfsPool.Unlock()
}

// kill fails a read that hangs: the file is closed and, for a shared
// connection, the connection too, so every read waiting on it fails and
// reopens.
func (o *rfsOpened) kill() {
	go o.closeFile()
	if o.e.shared {
		rfsDrop(o.e)
	}
}

var rfsHandles = struct {
	sync.Mutex
	m       map[string]*rfsHandle
	reaping bool
}{m: map[string]*rfsHandle{}}

// AcquireRFSHandle opens conn path p of srv for the gateway, or shares the
// handle already open. Release it when done.
func AcquireRFSHandle(srv store.MountServer, p string) (*rfsHandle, error) {
	p = slashClean(p)
	hk := rfsKey(srv) + "\x00" + p
	rfsHandles.Lock()
	if h := rfsHandles.m[hk]; h != nil {
		h.refs++
		rfsHandles.Unlock()
		return h, nil
	}
	if !rfsHandles.reaping {
		rfsHandles.reaping = true
		go reapRFSHandles()
	}
	rfsHandles.Unlock()

	o, err := openRFSRetrying(srv, p)
	if err != nil {
		return nil, err
	}
	h := &rfsHandle{srv: srv, path: p, hk: hk, size: o.f.Size(), mod: o.f.ModTime(), cur: o, refs: 1}
	h.key = fmt.Sprintf("rfs\x00%s\x00%s\x00%d\x00%d", cacheSpace(srv), p, h.size, h.mod.UnixNano())
	rfsHandles.Lock()
	if old := rfsHandles.m[hk]; old != nil {
		old.refs++
		rfsHandles.Unlock()
		o.close()
		return old, nil
	}
	rfsHandles.m[hk] = h
	rfsHandles.Unlock()
	return h, nil
}

func (h *rfsHandle) Release() {
	rfsHandles.Lock()
	h.refs--
	h.idle = time.Now()
	rfsHandles.Unlock()
}

func (h *rfsHandle) Size() int64        { return h.size }
func (h *rfsHandle) ModTime() time.Time { return h.mod }

// Cached reads the file through the block cache.
func (h *rfsHandle) Cached() io.ReaderAt { return blockReader{file: h.key, src: h, size: h.size} }

func reapRFSHandles() {
	for {
		time.Sleep(5 * time.Second)
		var drop []*rfsHandle
		rfsHandles.Lock()
		for k, h := range rfsHandles.m {
			if h.refs <= 0 && time.Since(h.idle) > smbHandleIdle {
				delete(rfsHandles.m, k)
				drop = append(drop, h)
			}
		}
		rfsHandles.Unlock()
		for _, h := range drop {
			h.mu.Lock()
			h.cur.close()
			h.cur = nil
			h.closed = true
			h.mu.Unlock()
		}
	}
}

func openRFS(srv store.MountServer, p string) (*rfsOpened, error) {
	var o *rfsOpened
	err := withRFSEntry(srv, func(e *rfsEntry) error {
		f, err := e.c.Open(p)
		if err != nil {
			return err
		}
		o = &rfsOpened{f: f, e: e}
		return nil
	})
	if err != nil {
		return nil, err
	}
	rfsPool.Lock()
	o.e.active++
	o.e.lastUsed = time.Now()
	rfsPool.Unlock()
	return o, nil
}

// openRFSRetrying keeps trying through a network blip for a while (mpv
// ends playback on an HTTP error).
func openRFSRetrying(srv store.MountServer, p string) (*rfsOpened, error) {
	deadline := time.Now().Add(smbRetryWindow)
	delay := 300 * time.Millisecond
	for {
		o, err := openRFS(srv, p)
		if err == nil || !isRFSTransportErr(err) || time.Now().Add(delay).After(deadline) {
			return o, err
		}
		time.Sleep(delay)
		delay = min(delay*2, 2*time.Second)
	}
}

func (h *rfsHandle) current() (*rfsOpened, int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.cur, h.gen
}

// reopen replaces the open of generation gen (a read on it failed).
func (h *rfsHandle) reopen(gen int, cause error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return os.ErrClosed
	}
	if h.gen != gen {
		return nil
	}
	if h.cur != nil && isRFSTransportErr(cause) && h.cur.e.shared {
		rfsDrop(h.cur.e)
	}
	h.cur.close()
	h.cur = nil
	o, err := openRFS(h.srv, h.path)
	if err != nil {
		return err
	}
	if o.f.Size() != h.size || !o.f.ModTime().Equal(h.mod) {
		o.close()
		dropCachedFile(h.key)
		return fmt.Errorf("%s changed while playing", path.Base(h.path))
	}
	h.cur = o
	h.gen++
	return nil
}

// ReadAt reads the file (uncached), completing short reads and riding out
// network errors for up to smbRetryWindow.
func (h *rfsHandle) ReadAt(p []byte, off int64) (int, error) {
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
			err = errors.New("remote: file not open")
		} else {
			dog := time.AfterFunc(smbReadWatchdog, o.kill)
			m, err = o.f.ReadAt(p[n:], at)
			dog.Stop()
		}
		n += m
		if n == len(p) {
			break
		}
		if m > 0 && (err == nil || err == io.EOF) {
			continue
		}
		if err == nil || err == io.EOF {
			err = io.ErrUnexpectedEOF
		}
		if time.Now().Add(delay).After(deadline) {
			return n, err
		}
		time.Sleep(delay)
		delay = min(delay*2, 2*time.Second)
		if rerr := h.reopen(gen, err); rerr != nil && !isRFSTransportErr(rerr) {
			return n, rerr
		}
	}
	return n, nil
}

// handleRFS serves /stream/rfs/<server>?path=<conn path> with ranges.
func (g *Gateway) handleRFS(w http.ResponseWriter, r *http.Request) {
	srvID, _ := url.PathUnescape(strings.TrimPrefix(r.URL.Path, "/stream/rfs/"))
	p := r.URL.Query().Get("path")
	srv, ok := g.findServer(srvID)
	if !ok || p == "" || !IsRemoteFS(srv.Protocol) {
		http.NotFound(w, r)
		return
	}
	h, err := AcquireRFSHandle(srv, p)
	if err != nil {
		code := http.StatusBadGateway
		if errors.Is(err, fs.ErrNotExist) {
			code = http.StatusNotFound
		}
		http.Error(w, Humanize(err, 0).Error(), code)
		return
	}
	defer h.Release()
	workers := g.store.Snapshot().Settings.PrefetchThreads
	if workers <= 0 {
		workers = 6
	}
	w.Header().Set("Last-Modified", h.ModTime().UTC().Format(http.TimeFormat))
	src := h.Cached()
	if r.URL.Query().Get("dovi") == "1" {
		src = DoviTS{R: src, Size: h.Size()} // a disc clip: declare its Dolby Vision EL
	}
	serveRanges(w, r, path.Base(p), h.Size(), src, workers)
}

/* ---------- Downloads and sidecars ---------- */

// rfsList lists folder conn path p.
func rfsList(srv store.MountServer, p string) ([]fs.FileInfo, error) {
	var out []fs.FileInfo
	err := withRFS(srv, func(c rfsConn) error {
		var err error
		out, err = c.ReadDir(p)
		return err
	})
	return out, err
}

func rfsStat(srv store.MountServer, p string) (fs.FileInfo, error) {
	var out fs.FileInfo
	err := withRFS(srv, func(c rfsConn) error {
		var err error
		out, err = c.Stat(p)
		return err
	})
	return out, err
}

func rfsRead(srv store.MountServer, p string, max int64) ([]byte, error) {
	var out []byte
	err := withRFS(srv, func(c rfsConn) error {
		var err error
		out, err = rfsReadFile(c, p, max)
		return err
	})
	return out, err
}

/* ---------- File info ---------- */

// rfsInfo is a plain fs.FileInfo.
type rfsInfo struct {
	name string
	size int64
	mod  time.Time
	dir  bool
}

func (i rfsInfo) Name() string       { return i.name }
func (i rfsInfo) Size() int64        { return i.size }
func (i rfsInfo) ModTime() time.Time { return i.mod }
func (i rfsInfo) IsDir() bool        { return i.dir }
func (i rfsInfo) Sys() any           { return nil }
func (i rfsInfo) Mode() fs.FileMode {
	if i.dir {
		return fs.ModeDir | 0o755
	}
	return 0o644
}

// testRFS is the connection test of an NFS, SFTP or FTP server: a fresh
// connection (the login may have just changed) that lists the folder the
// server was set up with.
func testRFS(srv store.MountServer, start time.Time) TestResult {
	e := EndpointOf(srv)
	var (
		c       rfsConn
		hostKey string
		err     error
	)
	switch srv.Protocol {
	case "SFTP":
		var sc *sftpConn
		sc, hostKey, err = dialSFTP(srv, 10*time.Second, false)
		if sc != nil {
			c = sc
		}
	case "NFS":
		var nc *nfsConn
		nc, err = dialNFS(srv, 10*time.Second)
		if nc != nil {
			c = nc
		}
	default:
		var fc *ftpConn
		fc, err = dialFTP(srv, 10*time.Second)
		if fc != nil {
			c = fc
		}
	}
	if err != nil {
		r := failed(start, err, e.Port)
		r.HostKey = hostKey
		return r
	}
	defer c.Close()
	latency := int(time.Since(start).Milliseconds())
	if _, err := c.ReadDir(rfsRoot(srv)); err != nil {
		r := failed(start, err, e.Port)
		r.HostKey = hostKey
		return r
	}
	msg := i18n.T("vfs.probe.connected")
	if srv.Protocol == "SFTP" && strings.TrimSpace(srv.HostKey) == "" {
		msg = i18n.T("vfs.probe.hostKeyNew")
	}
	return TestResult{OK: true, LatencyMs: latency, Message: msg, HostKey: hostKey}
}

func listRemoteRFS(srv store.MountServer, dirAddr string) ([]RemoteFile, error) {
	p, ok := rfsConnPathOf(srv, dirAddr)
	if !ok {
		return nil, ErrSideUnsupported
	}
	infos, err := rfsList(srv, p)
	if err != nil {
		return nil, rfsUserErr(srv, err)
	}
	out := make([]RemoteFile, 0, len(infos))
	for _, fi := range infos {
		out = append(out, RemoteFile{Rel: fi.Name(), Addr: strings.TrimRight(dirAddr, "/") + "/" + fi.Name(), Size: fi.Size(), Dir: fi.IsDir()})
	}
	return out, nil
}

func statRemoteRFS(srv store.MountServer, addr string) (int64, error) {
	p, ok := rfsConnPathOf(srv, addr)
	if !ok {
		return 0, ErrSideUnsupported
	}
	fi, err := rfsStat(srv, p)
	if err != nil {
		return 0, rfsUserErr(srv, err)
	}
	return fi.Size(), nil
}

// humanizeRemote words the errors of the NFS, SFTP and FTP clients that
// Humanize's general cases would get wrong; nil for anything else.
func humanizeRemote(err error) *UserError {
	var ne *nfs3.Error
	if errors.As(err, &ne) && ne.Op == "mount" {
		switch ne.Status {
		case 1, 13:
			return userErr(i18n.T("vfs.err.nfsExportDenied"), err)
		case 2, 20:
			return userErr(i18n.T("vfs.err.nfsNoExport"), err)
		}
	}
	var re *nfs3.RPCError
	if errors.As(err, &re) {
		if re.Auth {
			return userErr(i18n.T("vfs.err.nfsAuth"), err)
		}
		if re.Status == 1 || re.Status == 2 {
			return userErr(i18n.T("vfs.err.nfsNoService"), err)
		}
	}
	var tp *textproto.Error
	if errors.As(err, &tp) {
		switch {
		case tp.Code == 530:
			return userErr(i18n.T("vfs.err.badCredentials"), err)
		case tp.Code == 421:
			return userErr(i18n.T("vfs.err.ftpBusy"), err)
		case strings.Contains(strings.ToUpper(tp.Msg), "TLS") || strings.Contains(strings.ToUpper(tp.Msg), "SSL"):
			return userErr(i18n.T("vfs.err.ftpTLS"), err)
		}
	}
	if strings.Contains(err.Error(), "ssh: unable to authenticate") {
		return userErr(i18n.T("vfs.err.badCredentials"), err)
	}
	return nil
}

// RemoteRootAddress is the stable address of the folder srv was set up
// with (its items' addresses start with it).
func RemoteRootAddress(srv store.MountServer) string {
	return strings.TrimRight(RemoteAddress(srv, rfsRoot(srv)), "/")
}

// rfsUserErr words err for the user, except "not found", which stays as
// it is for IsNotFound.
func rfsUserErr(srv store.MountServer, err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return Humanize(err, EndpointOf(srv).Port)
}
