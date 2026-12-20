package vfs

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/hirochachacha/go-smb2"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// Helpers for downloads (package service): remote files are named by their
// stable address, smb://host/share/dir/file or a WebDAV URL.

// RemoteFile is a file (or folder) of a remote folder.
type RemoteFile struct {
	// Rel is the path below the folder listed, "/"-separated, with the
	// names as they are (not URL-escaped).
	Rel  string
	Addr string
	Size int64
	Dir  bool
}

// StreamClient is the HTTP client for long transfers from srv (no overall
// timeout; the server's certificate choice applied).
func StreamClient(srv store.MountServer) *http.Client { return streamClientFor(srv) }

// MediaServerBase is a Jellyfin/Emby server's base URL.
func MediaServerBase(srv store.MountServer) string { return mbBase(srv) }

// HTTPStatusError words an HTTP error status for the user.
func HTTPStatusError(code int, protocol string) error { return httpStatusErr(code, protocol) }

// SMBSharePath is the "share/dir/file" part of an smb:// address.
func SMBSharePath(addr string) (string, bool) {
	if !strings.HasPrefix(strings.ToLower(addr), "smb://") {
		return "", false
	}
	_, sharePath, ok := strings.Cut(addr[len("smb://"):], "/")
	sharePath = strings.Trim(strings.ReplaceAll(sharePath, "\\", "/"), "/")
	return sharePath, ok && sharePath != ""
}

// FolderAddress turns a folder of srv — its stable address, or a browsing
// path such as "/Movies/2024" — into its stable address (no trailing slash).
func FolderAddress(srv store.MountServer, p string) (string, error) {
	switch srv.Protocol {
	case "SMB":
		if _, ok := SMBSharePath(p); ok {
			return strings.TrimRight(p, "/"), nil
		}
		if strings.Contains(p, "://") {
			break
		}
		share, rel := smbLocate(srv, p)
		if share == "" {
			break
		}
		return strings.TrimRight("smb://"+EndpointOf(srv).Host+"/"+share+"/"+rel, "/"), nil
	case "WebDAV":
		if strings.HasPrefix(p, "http://") || strings.HasPrefix(p, "https://") {
			return strings.TrimRight(p, "/"), nil
		}
		if strings.Contains(p, "://") {
			break
		}
		return strings.TrimRight(webdavURL(srv, p), "/"), nil
	case "NFS", "SFTP", "FTP":
		if _, ok := rfsConnPathOf(srv, p); ok {
			return strings.TrimRight(p, "/"), nil
		}
		if strings.Contains(p, "://") {
			break
		}
		return strings.TrimRight(RemoteAddress(srv, rfsBrowse(srv, p)), "/"), nil
	}
	return "", &UserError{Message: i18n.T("vfs.err.pathNotFound"), Detail: p}
}

// ListRemote lists one folder of srv (SMB, WebDAV, NFS, SFTP, FTP) by its address.
func ListRemote(srv store.MountServer, dirAddr string) ([]RemoteFile, error) {
	dirAddr = strings.TrimRight(dirAddr, "/")
	switch srv.Protocol {
	case "NFS", "SFTP", "FTP":
		return listRemoteRFS(srv, dirAddr)
	case "SMB":
		sharePath, ok := SMBSharePath(dirAddr)
		if !ok {
			return nil, ErrSideUnsupported
		}
		share, rel, _ := strings.Cut(sharePath, "/")
		if rel == "" {
			rel = "."
		}
		var out []RemoteFile
		err := withSMB(srv, func(c *smbConn) error {
			sh, err := c.share(share)
			if err != nil {
				return err
			}
			infos, err := sh.ReadDir(rel)
			if err != nil {
				return err
			}
			out = make([]RemoteFile, 0, len(infos))
			for _, fi := range infos {
				out = append(out, RemoteFile{Rel: fi.Name(), Addr: dirAddr + "/" + fi.Name(), Size: fi.Size(), Dir: fi.IsDir()})
			}
			return nil
		})
		if err != nil {
			return nil, Humanize(err, EndpointOf(srv).Port)
		}
		return out, nil
	case "WebDAV":
		ms, err := propfind(srv, dirAddr+"/", "1")
		if err != nil {
			return nil, err
		}
		self, err := url.Parse(dirAddr + "/")
		if err != nil {
			return nil, userErr(i18n.T("vfs.err.badAddress"), err)
		}
		var out []RemoteFile
		for _, r := range ms.Responses {
			href, err := url.Parse(strings.TrimSpace(r.Href))
			if err != nil {
				continue
			}
			abs := self.ResolveReference(href)
			var prop davProp
			for _, ps := range r.Propstat {
				if ps.Status == "" || strings.Contains(ps.Status, " 200") {
					prop = ps.Prop
					break
				}
			}
			if strings.TrimRight(abs.Path, "/") == strings.TrimRight(self.Path, "/") {
				// The address itself: a file there is no folder to list
				// (servers answer a file's PROPFIND with just the file).
				if len(ms.Responses) == 1 && prop.ResourceType.Collection == nil && !strings.HasSuffix(href.Path, "/") {
					return nil, &UserError{Message: i18n.T("vfs.err.pathNotFound"), Detail: dirAddr, missing: true}
				}
				continue
			}
			name := path.Base(strings.TrimRight(abs.Path, "/"))
			if name == "" || name == "/" || name == "." {
				continue
			}
			size, _ := strconv.ParseInt(strings.TrimSpace(prop.ContentLength), 10, 64)
			dir := prop.ResourceType.Collection != nil || strings.HasSuffix(href.Path, "/")
			out = append(out, RemoteFile{Rel: name, Addr: strings.TrimRight(abs.String(), "/"), Size: size, Dir: dir})
		}
		return out, nil
	}
	return nil, ErrSideUnsupported
}

// skippedRemote are system folders and files no download wants.
func skippedRemote(name string) bool {
	switch strings.ToLower(name) {
	case "@eadir", "#recycle", "$recycle.bin", "system volume information", ".ds_store", "thumbs.db", "desktop.ini":
		return true
	}
	return false
}

// WalkRemote lists every file below a folder of srv, keeping the structure
// in Rel.
func WalkRemote(ctx context.Context, srv store.MountServer, dirAddr string) ([]RemoteFile, error) {
	var out []RemoteFile
	var walk func(addr, rel string, depth int) error
	walk = func(addr, rel string, depth int) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if depth > 32 {
			return errors.New("folder too deep")
		}
		entries, err := ListRemote(srv, addr)
		if err != nil {
			return err
		}
		// In name order (servers list in their own order), so a season
		// downloads from its first episode on.
		sort.SliceStable(entries, func(i, j int) bool { return naturalLess(entries[i].Rel, entries[j].Rel) })
		for _, e := range entries {
			if skippedRemote(e.Rel) {
				continue
			}
			childRel := e.Rel
			if rel != "" {
				childRel = rel + "/" + e.Rel
			}
			if e.Dir {
				if err := walk(e.Addr, childRel, depth+1); err != nil {
					return err
				}
				continue
			}
			e.Rel = childRel
			out = append(out, e)
		}
		return nil
	}
	if err := walk(strings.TrimRight(dirAddr, "/"), "", 0); err != nil {
		return nil, err
	}
	return out, nil
}

// StatRemote is the size of a file of srv.
func StatRemote(srv store.MountServer, addr string) (int64, error) {
	switch srv.Protocol {
	case "NFS", "SFTP", "FTP":
		return statRemoteRFS(srv, addr)
	case "SMB":
		sharePath, ok := SMBSharePath(addr)
		if !ok {
			return 0, ErrSideUnsupported
		}
		share, rel, _ := strings.Cut(sharePath, "/")
		var size int64
		err := withSMB(srv, func(c *smbConn) error {
			sh, err := c.share(share)
			if err != nil {
				return err
			}
			fi, err := sh.Stat(rel)
			if err != nil {
				return err
			}
			size = fi.Size()
			return nil
		})
		if err != nil {
			return 0, Humanize(err, EndpointOf(srv).Port)
		}
		return size, nil
	case "WebDAV":
		ms, err := propfind(srv, addr, "0")
		if err != nil {
			return 0, err
		}
		for _, r := range ms.Responses {
			for _, ps := range r.Propstat {
				if n, err := strconv.ParseInt(strings.TrimSpace(ps.Prop.ContentLength), 10, 64); err == nil && n > 0 {
					return n, nil
				}
			}
		}
		return 0, nil
	}
	return 0, ErrSideUnsupported
}

// IsNotFound reports whether err says the remote file or folder doesn't
// exist.
func IsNotFound(err error) bool {
	if errors.Is(err, os.ErrNotExist) {
		return true
	}
	var ue *UserError
	if errors.As(err, &ue) && ue.missing {
		return true
	}
	var re *smb2.ResponseError
	if errors.As(err, &re) {
		return re.Code == statusObjectNameNotFound || re.Code == statusObjectPathNotFound
	}
	return false
}

// ParentAddress splits a file's address into its folder's and its name
// (unescaped for WebDAV URLs).
func ParentAddress(addr string) (dir, name string) {
	addr = strings.TrimRight(addr, "/")
	i := strings.LastIndexByte(addr, '/')
	if i < 0 {
		return "", addr
	}
	dir, name = addr[:i], addr[i+1:]
	if strings.HasPrefix(addr, "http://") || strings.HasPrefix(addr, "https://") {
		if dec, err := url.PathUnescape(name); err == nil {
			name = dec
		}
	}
	return dir, name
}

// NaturalLess orders names as people do ("E2" before "E10").
func NaturalLess(a, b string) bool { return naturalLess(a, b) }
