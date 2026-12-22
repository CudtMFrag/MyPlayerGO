package vfs

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/hirochachacha/go-smb2"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// SideFolder is the folder of a playable file, read for small sidecar
// files (Kodi NFOs, posters, subtitles) on this PC, an SMB share, WebDAV,
// or an NFS, SFTP or FTP server.
type SideFolder struct {
	kind string // "local", "smb", "dav" or "rfs"
	srv  store.MountServer
	path string // local: OS path; smb: "share/rel/dir"; dav: folder URL ending in "/"; rfs: conn path
}

// SideEntry is one name in a SideFolder.
type SideEntry struct {
	Name string
	Dir  bool
	Size int64
}

// ErrSideUnsupported: the item's folder can't be read (a media server, a URL stream).
var ErrSideUnsupported = errors.New("folder not readable")

const maxSideRead = 32 << 20

// SideFolderOf returns the folder holding itemPath (as MediaItem.Path has
// it) and the file's name in it. A local folder item (a Blu-ray disc) is
// its own folder, with file "".
func SideFolderOf(srv store.MountServer, itemPath string) (SideFolder, string, error) {
	switch {
	case strings.HasPrefix(itemPath, "smb://"):
		rest := strings.TrimPrefix(itemPath, "smb://")
		_, sharePath, ok := strings.Cut(rest, "/") // drop the host
		if !ok || srv.Protocol != "SMB" {
			return SideFolder{}, "", ErrSideUnsupported
		}
		sharePath = strings.Trim(sharePath, "/")
		i := strings.LastIndexByte(sharePath, '/')
		if i < 0 {
			return SideFolder{}, "", ErrSideUnsupported
		}
		return SideFolder{kind: "smb", srv: srv, path: sharePath[:i]}, sharePath[i+1:], nil
	case IsRemoteFS(srv.Protocol) && strings.Contains(itemPath, "://"):
		p, ok := rfsConnPathOf(srv, itemPath)
		if !ok || p == "/" {
			return SideFolder{}, "", ErrSideUnsupported
		}
		return SideFolder{kind: "rfs", srv: srv, path: path.Dir(p)}, path.Base(p), nil
	case strings.HasPrefix(itemPath, "http://") || strings.HasPrefix(itemPath, "https://"):
		if srv.Protocol != "WebDAV" {
			return SideFolder{}, "", ErrSideUnsupported
		}
		u, err := url.Parse(itemPath)
		if err != nil {
			return SideFolder{}, "", ErrSideUnsupported
		}
		name := path.Base(u.Path)
		u.Path = strings.TrimSuffix(u.Path, name)
		u.RawPath, u.RawQuery, u.Fragment = "", "", ""
		return SideFolder{kind: "dav", srv: srv, path: u.String()}, name, nil
	case filepath.IsAbs(itemPath) || strings.HasPrefix(itemPath, `\\`):
		if fi, err := os.Stat(itemPath); err == nil && fi.IsDir() {
			return SideFolder{kind: "local", path: filepath.Clean(itemPath)}, "", nil
		}
		return SideFolder{kind: "local", path: filepath.Dir(itemPath)}, filepath.Base(itemPath), nil
	}
	return SideFolder{}, "", ErrSideUnsupported
}

// ID identifies the folder for caching.
func (f SideFolder) ID() string { return f.kind + "|" + f.srv.ID + "|" + f.path }

// Name is the folder's own name.
func (f SideFolder) Name() string {
	switch f.kind {
	case "local":
		return filepath.Base(f.path)
	case "dav":
		u, err := url.Parse(f.path)
		if err != nil {
			return ""
		}
		n := path.Base(strings.TrimSuffix(u.Path, "/"))
		if n == "/" || n == "." {
			return ""
		}
		return n
	}
	return path.Base(f.path)
}

// Parent is the folder above, false at the top (a drive, a share, the server).
func (f SideFolder) Parent() (SideFolder, bool) {
	switch f.kind {
	case "local":
		p := filepath.Dir(f.path)
		if p == f.path || strings.HasSuffix(p, `:\`) && len(p) <= 3 {
			return SideFolder{}, false
		}
		return SideFolder{kind: "local", path: p}, true
	case "smb":
		i := strings.LastIndexByte(f.path, '/')
		if i <= 0 {
			return SideFolder{}, false // the share itself
		}
		return SideFolder{kind: "smb", srv: f.srv, path: f.path[:i]}, true
	case "rfs":
		if f.path == "/" {
			return SideFolder{}, false
		}
		return SideFolder{kind: "rfs", srv: f.srv, path: path.Dir(f.path)}, true
	case "dav":
		u, err := url.Parse(f.path)
		if err != nil {
			return SideFolder{}, false
		}
		p := strings.TrimSuffix(u.Path, "/")
		root, _ := url.Parse(EndpointOf(f.srv).BaseURL("WebDAV"))
		if root != nil && len(strings.TrimSuffix(p, "/")) <= len(strings.TrimSuffix(root.Path, "/")) {
			return SideFolder{}, false
		}
		i := strings.LastIndexByte(p, '/')
		if i < 0 {
			return SideFolder{}, false
		}
		u.Path, u.RawPath = p[:i+1], ""
		return SideFolder{kind: "dav", srv: f.srv, path: u.String()}, true
	}
	return SideFolder{}, false
}

// Sub is the folder called name in this one.
func (f SideFolder) Sub(name string) SideFolder {
	out := f
	switch f.kind {
	case "local":
		out.path = filepath.Join(f.path, name)
	case "dav":
		out.path = strings.TrimSuffix(f.path, "/") + "/" + url.PathEscape(name) + "/"
	default:
		out.path = strings.TrimSuffix(f.path, "/") + "/" + name
	}
	return out
}

// BrowsedFolder is the folder at a browsing path of a server (as Entry.Path
// has it); an error for media servers and for an SMB server's list of shares.
func BrowsedFolder(srv store.MountServer, p string) (SideFolder, error) {
	switch {
	case srv.Protocol == "SMB":
		share, rel := smbLocate(srv, p)
		if share == "" {
			return SideFolder{}, ErrSideUnsupported
		}
		return SideFolder{kind: "smb", srv: srv, path: strings.Trim(share+"/"+rel, "/")}, nil
	case srv.Protocol == "WebDAV":
		u, err := url.Parse(webdavURL(srv, p))
		if err != nil {
			return SideFolder{}, err
		}
		u.RawPath = "" // escaped as SideFolderOf does
		return SideFolder{kind: "dav", srv: srv, path: u.String()}, nil
	case srv.Protocol == "本地":
		return SideFolder{kind: "local", path: filepath.Join(localRoot(srv), filepath.FromSlash(strings.Trim(p, "/")))}, nil
	case IsRemoteFS(srv.Protocol):
		return SideFolder{kind: "rfs", srv: srv, path: rfsBrowse(srv, p)}, nil
	}
	return SideFolder{}, ErrSideUnsupported
}

// WriteNew writes data as the new file name in the folder. It never
// replaces a file: the caller picks a free name. A reader never sees half
// of it, except on WebDAV, where a failed upload is removed again.
func (f SideFolder) WriteNew(name string, data []byte) error {
	if name == "" || strings.ContainsAny(name, `/\`) {
		return &UserError{Message: i18n.T("vfs.err.badAddress"), Detail: name}
	}
	switch f.kind {
	case "local":
		target := filepath.Join(f.path, name)
		tmp := storeTempName(filepath.ToSlash(target))
		if err := os.WriteFile(tmp, data, 0o644); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		if err := os.Rename(tmp, target); err != nil {
			_ = os.Remove(tmp)
			return err
		}
		return nil
	case "smb":
		share, rel, _ := strings.Cut(f.path+"/"+name, "/")
		tmp := storeTempName(rel)
		return writeErr(f.srv, withSMBShare(f.srv, share, func(sh *smb2.Share) error {
			err := smbWrite(sh, tmp, data)
			if err == nil {
				err = sh.Rename(tmp, rel)
			}
			if err != nil {
				_ = sh.Remove(tmp)
			}
			return err
		}))
	case "rfs":
		target := path.Join(f.path, name)
		tmp := storeTempName(target)
		return writeErr(f.srv, withRFS(f.srv, func(c rfsConn) error {
			w, err := rfsWriterOf(f.srv, c)
			if err != nil {
				return err
			}
			if err = w.WriteFile(tmp, data); err == nil {
				err = w.Rename(tmp, target)
			}
			if err != nil && !isRFSTransportErr(err) {
				_ = w.Remove(tmp)
			}
			return err
		}))
	case "dav":
		target := strings.TrimSuffix(f.path, "/") + "/" + url.PathEscape(name)
		code, err := davSend(f.srv, http.MethodPut, target, data)
		if err != nil || code >= 500 {
			_, _ = davSend(f.srv, http.MethodDelete, target, nil)
		}
		if err != nil {
			return err
		}
		if code >= 400 {
			return davWriteStatus(code)
		}
		return nil
	}
	return ErrSideUnsupported
}

// List names the folder's files and sub-folders.
func (f SideFolder) List() ([]SideEntry, error) {
	switch f.kind {
	case "local":
		es, err := os.ReadDir(f.path)
		if err != nil {
			return nil, err
		}
		out := make([]SideEntry, 0, len(es))
		for _, e := range es {
			var size int64
			if info, err := e.Info(); err == nil {
				size = info.Size()
			}
			out = append(out, SideEntry{Name: e.Name(), Dir: e.IsDir(), Size: size})
		}
		return out, nil
	case "smb":
		share, rel, _ := strings.Cut(f.path, "/")
		if rel == "" {
			rel = "."
		}
		var out []SideEntry
		err := withSMB(f.srv, func(c *smbConn) error {
			sh, err := c.share(share)
			if err != nil {
				return err
			}
			infos, err := sh.ReadDir(rel)
			if err != nil {
				return err
			}
			out = make([]SideEntry, 0, len(infos))
			for _, fi := range infos {
				out = append(out, SideEntry{Name: fi.Name(), Dir: fi.IsDir(), Size: fi.Size()})
			}
			return nil
		})
		return out, err
	case "rfs":
		infos, err := rfsList(f.srv, f.path)
		if err != nil {
			return nil, err
		}
		out := make([]SideEntry, 0, len(infos))
		for _, fi := range infos {
			out = append(out, SideEntry{Name: fi.Name(), Dir: fi.IsDir(), Size: fi.Size()})
		}
		return out, nil
	case "dav":
		ms, err := propfind(f.srv, f.path, "1")
		if err != nil {
			return nil, err
		}
		self, _ := url.Parse(f.path)
		var out []SideEntry
		for _, r := range ms.Responses {
			href, err := url.Parse(strings.TrimSpace(r.Href))
			if err != nil {
				continue
			}
			abs := self.ResolveReference(href)
			if strings.TrimRight(abs.Path, "/") == strings.TrimRight(self.Path, "/") {
				continue
			}
			var prop davProp
			for _, ps := range r.Propstat {
				if ps.Status == "" || strings.Contains(ps.Status, " 200") {
					prop = ps.Prop
					break
				}
			}
			name := path.Base(strings.TrimRight(abs.Path, "/"))
			if prop.DisplayName != "" {
				name = prop.DisplayName
			}
			size, _ := strconv.ParseInt(strings.TrimSpace(prop.ContentLength), 10, 64)
			out = append(out, SideEntry{Name: name, Dir: prop.ResourceType.Collection != nil || strings.HasSuffix(href.Path, "/"), Size: size})
		}
		return out, nil
	}
	return nil, ErrSideUnsupported
}

// Read returns a small file of the folder (at most 32 MB).
func (f SideFolder) Read(name string) ([]byte, error) {
	if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return nil, os.ErrNotExist
	}
	switch f.kind {
	case "local":
		fh, err := os.Open(filepath.Join(f.path, name))
		if err != nil {
			return nil, err
		}
		defer fh.Close()
		return io.ReadAll(io.LimitReader(fh, maxSideRead))
	case "smb":
		share, rel, _ := strings.Cut(f.path, "/")
		var out []byte
		err := withSMB(f.srv, func(c *smbConn) error {
			sh, err := c.share(share)
			if err != nil {
				return err
			}
			fh, err := sh.Open(strings.TrimPrefix(rel+"/"+name, "/"))
			if err != nil {
				return err
			}
			defer fh.Close()
			out, err = io.ReadAll(io.LimitReader(fh, maxSideRead))
			return err
		})
		return out, err
	case "rfs":
		return rfsRead(f.srv, slashClean(f.path+"/"+name), maxSideRead)
	case "dav":
		resp, err := davDo(f.srv, http.MethodGet, f.path+url.PathEscape(name), nil)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return nil, os.ErrNotExist
		}
		return io.ReadAll(io.LimitReader(resp.Body, maxSideRead))
	}
	return nil, ErrSideUnsupported
}
