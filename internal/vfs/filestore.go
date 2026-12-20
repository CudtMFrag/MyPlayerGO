package vfs

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"net/textproto"
	"path"
	"strings"

	"github.com/hirochachacha/go-smb2"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/nfs3"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// ErrFileNotFound is what FileStore.Get returns for a missing file. It is
// ErrDavNotFound, so either name matches it.
var ErrFileNotFound = ErrDavNotFound

// fileStoreMax is the largest file FileStore.Get reads.
const fileStoreMax = 32 << 20

// CanStoreFiles reports whether a server of this protocol can hold the
// account's sync files: "WebDAV", "SMB", "SFTP", "NFS", "FTP" (not 本地,
// Jellyfin, Emby, Plex).
func CanStoreFiles(protocol string) bool {
	switch protocol {
	case "WebDAV", "SMB", "SFTP", "NFS", "FTP":
		return true
	}
	return false
}

// FileStore is one folder on a server that holds small files.
//
// Dir is the folder exactly as browsing names it: the Path of a folder
// Entry returned by ListDir(srv, …) for that server (and what ListDir
// accepts as p). "" or "/" means the server's own root folder as ListDir
// shows it. Names passed to the methods are slash-separated paths relative
// to Dir, not escaped, may contain spaces and CJK, and may have
// sub-folders ("tickets/abc.png"); "." and ".." segments are resolved and
// can't leave Dir.
type FileStore struct {
	Server store.MountServer
	Dir    string
}

// at is the browsing path of name inside the store.
func (s FileStore) at(name string) string {
	return cleanSlash(cleanSlash(s.Dir) + cleanSlash(name))
}

// List names the files directly inside sub ("" = Dir itself): files only,
// no folders, no temp files of an unfinished Put. A folder that does not
// exist yet lists nothing (nil, nil).
func (s FileStore) List(sub string) ([]string, error) {
	var (
		names []string
		err   error
	)
	switch s.Server.Protocol {
	case "WebDAV":
		names, err = davStoreList(s.Server, s.at(sub))
	case "SMB":
		names, err = smbStoreList(s.Server, s.Dir, s.at(sub))
	case "NFS", "SFTP", "FTP":
		names, err = rfsStoreList(s.Server, s.at(sub))
	default:
		return nil, unsupportedStore(s.Server)
	}
	if err != nil {
		return nil, err
	}
	out := names[:0]
	for _, n := range names {
		if !isStoreTemp(n) {
			out = append(out, n)
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// Get reads a file (at most 32 MiB). Missing: ErrFileNotFound.
func (s FileStore) Get(name string) ([]byte, error) {
	switch s.Server.Protocol {
	case "WebDAV":
		return davStoreGet(s.Server, s.at(name))
	case "SMB":
		return smbStoreGet(s.Server, s.Dir, s.at(name))
	case "NFS", "SFTP", "FTP":
		return rfsStoreGet(s.Server, s.at(name))
	}
	return nil, unsupportedStore(s.Server)
}

// Put writes a file, creating missing folders on the way (Dir included),
// and replaces an existing one so that a reader never sees a half-written
// file: it writes a temp file in the same folder, then renames it over the
// target; where the protocol can't rename onto an existing file, it removes
// the target first, then renames. The temp file is removed on failure.
func (s FileStore) Put(name string, data []byte) error {
	if cleanSlash(name) == "/" {
		return &UserError{Message: i18n.T("vfs.err.badAddress"), Detail: name}
	}
	p := s.at(name)
	switch s.Server.Protocol {
	case "WebDAV":
		return davStorePut(s.Server, p, data)
	case "SMB":
		return smbStorePut(s.Server, s.Dir, p, data)
	case "NFS", "SFTP", "FTP":
		return rfsStorePut(s.Server, p, data)
	}
	return unsupportedStore(s.Server)
}

// Delete removes a file; one that is already gone is not an error.
func (s FileStore) Delete(name string) error {
	if cleanSlash(name) == "/" {
		return nil
	}
	p := s.at(name)
	switch s.Server.Protocol {
	case "WebDAV":
		return davStoreDelete(s.Server, p)
	case "SMB":
		return smbStoreDelete(s.Server, s.Dir, p)
	case "NFS", "SFTP", "FTP":
		return rfsStoreDelete(s.Server, p)
	}
	return unsupportedStore(s.Server)
}

// MakeFolder creates folder p (as browsing names folders, see
// FileStore.Dir) and its parents on srv; an existing folder is fine.
func MakeFolder(srv store.MountServer, p string) error {
	p = cleanSlash(p)
	switch srv.Protocol {
	case "WebDAV":
		return davMakeFolder(srv, p)
	case "SMB":
		return smbMakeFolder(srv, p)
	case "NFS", "SFTP", "FTP":
		return rfsMakeFolder(srv, p)
	}
	return unsupportedStore(srv)
}

func unsupportedStore(srv store.MountServer) error {
	return &UserError{Message: i18n.T("vfs.err.unsupportedProtoX", srv.Protocol)}
}

/* ---------- Temp files ---------- */

// storeTempMark is in the name of every temp file of a Put:
// ".<name>.mpg-tmp-<random>", hidden like other dot files when browsing.
const storeTempMark = ".mpg-tmp-"

func storeTempName(target string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	dir, base := path.Split(target)
	return dir + "." + base + storeTempMark + hex.EncodeToString(b[:])
}

func isStoreTemp(name string) bool {
	return strings.HasPrefix(name, ".") && strings.Contains(name, storeTempMark)
}

/* ---------- Errors ---------- */

// NTSTATUS codes of failed writes.
const (
	statusMediaWriteProtected = 0xC00000A2
	statusDiskFull            = 0xC000007F
)

// isNoWrite reports whether err says the account may not write there.
func isNoWrite(err error) bool {
	if errors.Is(err, fs.ErrPermission) {
		return true
	}
	var re *smb2.ResponseError
	if errors.As(err, &re) {
		return re.Code == statusAccessDenied || re.Code == statusMediaWriteProtected
	}
	var ne *nfs3.Error
	if errors.As(err, &ne) {
		return ne.Status == 30 // read-only file system
	}
	var tp *textproto.Error
	if errors.As(err, &tp) {
		return tp.Code == 532 || tp.Code == 550 || tp.Code == 553
	}
	return false
}

func isDiskFull(err error) bool {
	var re *smb2.ResponseError
	if errors.As(err, &re) {
		return re.Code == statusDiskFull
	}
	var ne *nfs3.Error
	if errors.As(err, &ne) {
		return ne.Status == 28 || ne.Status == 69 // no space, quota
	}
	var tp *textproto.Error
	if errors.As(err, &tp) {
		return tp.Code == 452 || tp.Code == 552
	}
	return strings.Contains(strings.ToLower(err.Error()), "no space left")
}

// writeErr words a failed write (put, delete, new folder) for the user.
func writeErr(srv store.MountServer, err error) error {
	if err == nil {
		return nil
	}
	var ue *UserError
	if errors.As(err, &ue) {
		return ue
	}
	if isNoWrite(err) {
		return userErr(i18n.T("vfs.err.noWritePermission"), err)
	}
	if isDiskFull(err) {
		return userErr(i18n.T("vfs.err.diskFull"), err)
	}
	return Humanize(err, EndpointOf(srv).Port)
}

// readErr words a failed read or listing for the user; "not found" stays
// recognisable (IsNotFound).
func readErr(srv store.MountServer, err error) error {
	if err == nil {
		return nil
	}
	return Humanize(err, EndpointOf(srv).Port)
}
