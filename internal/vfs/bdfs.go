package vfs

import (
	"crypto/rand"
	"encoding/hex"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// The disc file system: a Blu-ray folder of any source (SMB, WebDAV, NFS,
// SFTP, FTP or this PC) as plain HTTP, for a player whose libbluray reads
// the disc through callbacks (bd_open_files) instead of an OS path, so disc
// menus work on every protocol.
//
//	GET <base>/BDMV/index.bdmv       a file, with ranges
//	GET <base>/BDMV/STREAM/?list     a folder: one name per line, folders end in "/"
//
// <base> is /bdfs/<token>, from RegisterDisc; a token names one disc folder
// and nothing outside it.

type bdRoot struct {
	srv  store.MountServer
	addr string // the disc folder's stable address (a local path for this PC)
}

var bdRoots = struct {
	sync.Mutex
	m map[string]bdRoot
}{m: map[string]bdRoot{}}

// RegisterDisc makes the disc folder at addr (a stable address of srv, or a
// local path) readable at the returned gateway address, which ends in "/".
func (g *Gateway) RegisterDisc(srv store.MountServer, addr string) string {
	addr = strings.TrimRight(addr, `/\`)
	bdRoots.Lock()
	defer bdRoots.Unlock()
	for tok, r := range bdRoots.m {
		if r.srv.ID == srv.ID && r.addr == addr {
			return g.BaseURL + "/bdfs/" + tok + "/"
		}
	}
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	tok := hex.EncodeToString(b)
	if len(bdRoots.m) > 64 {
		bdRoots.m = map[string]bdRoot{}
	}
	bdRoots.m[tok] = bdRoot{srv: srv, addr: addr}
	return g.BaseURL + "/bdfs/" + tok + "/"
}

// cleanDiscRel keeps a request inside its disc: "/"-separated, no "..".
func cleanDiscRel(rel string) (string, bool) {
	rel = strings.ReplaceAll(rel, `\`, "/")
	c := path.Clean("/" + rel)
	if strings.Contains(c, "..") {
		return "", false
	}
	return strings.TrimPrefix(c, "/"), true
}

func (g *Gateway) handleBDFS(w http.ResponseWriter, r *http.Request) {
	rest := strings.TrimPrefix(r.URL.Path, "/bdfs/")
	tok, relRaw, _ := strings.Cut(rest, "/")
	bdRoots.Lock()
	root, ok := bdRoots.m[tok]
	bdRoots.Unlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	if fresh, found := g.findServer(root.srv.ID); found {
		root.srv = fresh // credentials may have changed
	}
	rel, ok := cleanDiscRel(relRaw)
	if !ok {
		http.Error(w, "outside the disc", http.StatusForbidden)
		return
	}
	if _, list := r.URL.Query()["list"]; list || strings.HasSuffix(relRaw, "/") || relRaw == "" {
		g.listBDFS(w, root, rel)
		return
	}
	g.serveBDFS(w, r, root, rel)
}

// discAddr is the stable address of rel inside the disc.
func discAddr(root bdRoot, rel string) string {
	if rel == "" {
		return root.addr
	}
	if root.srv.Protocol == "WebDAV" {
		parts := strings.Split(rel, "/")
		for i, p := range parts {
			parts[i] = url.PathEscape(p)
		}
		return root.addr + "/" + strings.Join(parts, "/")
	}
	if isLocalDisc(root) {
		return filepath.Join(root.addr, filepath.FromSlash(rel))
	}
	return root.addr + "/" + rel
}

func isLocalDisc(root bdRoot) bool { return !strings.Contains(root.addr, "://") }

func (g *Gateway) listBDFS(w http.ResponseWriter, root bdRoot, rel string) {
	type ent struct {
		name string
		dir  bool
	}
	var out []ent
	addr := discAddr(root, rel)
	if isLocalDisc(root) {
		// Through os.Root: a link inside the disc can't lead out of it.
		r, err := os.OpenRoot(root.addr)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		defer r.Close()
		name := rel
		if name == "" {
			name = "."
		}
		des, err := fs.ReadDir(r.FS(), name)
		if err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		for _, d := range des {
			out = append(out, ent{d.Name(), d.IsDir()})
		}
	} else {
		files, err := ListRemote(root.srv, addr)
		if err != nil {
			code := http.StatusBadGateway
			if IsNotFound(err) {
				code = http.StatusNotFound
			}
			http.Error(w, err.Error(), code)
			return
		}
		for _, f := range files {
			out = append(out, ent{f.Rel, f.Dir})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	var b strings.Builder
	for _, e := range out {
		b.WriteString(e.name)
		if e.dir {
			b.WriteByte('/')
		}
		b.WriteByte('\n')
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(b.String()))
}

// serveBDFS serves a file of the disc through the source's own route (its
// block cache, retries and reconnects).
func (g *Gateway) serveBDFS(w http.ResponseWriter, r *http.Request, root bdRoot, rel string) {
	addr := discAddr(root, rel)
	if isLocalDisc(root) {
		dr, err := os.OpenRoot(root.addr)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer dr.Close()
		http.ServeFileFS(w, r, dr.FS(), rel)
		return
	}
	r2 := r.Clone(r.Context())
	q := url.Values{}
	switch {
	case root.srv.Protocol == "SMB":
		sharePath, ok := SMBSharePath(addr)
		if !ok {
			http.NotFound(w, r)
			return
		}
		q.Set("path", sharePath)
		r2.URL.Path = "/stream/smb/" + root.srv.ID
		r2.URL.RawQuery = q.Encode()
		g.handleSMB(w, r2)
	case root.srv.Protocol == "WebDAV":
		q.Set("target", addr)
		r2.URL.Path = "/stream/webdav/" + root.srv.ID
		r2.URL.RawQuery = q.Encode()
		g.handleWebDAV(w, r2)
	case IsRemoteFS(root.srv.Protocol):
		cp, ok := rfsConnPathOf(root.srv, addr)
		if !ok {
			http.NotFound(w, r)
			return
		}
		q.Set("path", cp)
		r2.URL.Path = "/stream/rfs/" + root.srv.ID
		r2.URL.RawQuery = q.Encode()
		g.handleRFS(w, r2)
	default:
		http.NotFound(w, r)
	}
}
