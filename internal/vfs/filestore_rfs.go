package vfs

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// FileStore on NFS, SFTP and FTP: browsing paths map to conn paths
// (rfsBrowse: below the export's root for NFS, below the server's folder
// for SFTP and FTP), on the pooled connections. Put renames the temp file
// onto the target: NFS RENAME and SFTP posix-rename replace it in one
// step; plain SFTP rename and FTP RNFR/RNTO may refuse an existing target,
// which is then removed just before the rename.

// rfsWriter is a connection that can change files.
type rfsWriter interface {
	// WriteFile creates p, or empties it, and writes data.
	WriteFile(p string, data []byte) error
	// Rename may refuse to replace an existing file.
	Rename(from, to string) error
	Remove(p string) error
	// Mkdir makes one folder; its parent exists.
	Mkdir(p string) error
}

func (n *nfsConn) WriteFile(p string, data []byte) error {
	return n.c.WriteFile(context.Background(), p, data)
}

func (n *nfsConn) Rename(from, to string) error {
	return n.c.Rename(context.Background(), from, to)
}

func (n *nfsConn) Remove(p string) error { return n.c.Remove(context.Background(), p) }
func (n *nfsConn) Mkdir(p string) error  { return n.c.Mkdir(context.Background(), p) }

func (s *sftpConn) WriteFile(p string, data []byte) error {
	f, err := s.c.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func (s *sftpConn) Rename(from, to string) error {
	if _, ok := s.c.HasExtension("posix-rename@openssh.com"); ok {
		return s.c.PosixRename(from, to)
	}
	return s.c.Rename(from, to)
}

func (s *sftpConn) Remove(p string) error { return s.c.Remove(p) }
func (s *sftpConn) Mkdir(p string) error  { return s.c.Mkdir(p) }

func (f *ftpConn) WriteFile(p string, data []byte) error {
	return f.c.Stor(p, bytes.NewReader(data))
}

func (f *ftpConn) Rename(from, to string) error { return f.c.Rename(from, to) }
func (f *ftpConn) Remove(p string) error        { return f.c.Delete(p) }
func (f *ftpConn) Mkdir(p string) error         { return f.c.MakeDir(p) }

// rfsWriterOf is c as an rfsWriter.
func rfsWriterOf(srv store.MountServer, c rfsConn) (rfsWriter, error) {
	w, ok := c.(rfsWriter)
	if !ok {
		return nil, unsupportedStore(srv)
	}
	return w, nil
}

// rfsMkdirAll makes folder p and its missing parents on c.
func rfsMkdirAll(c rfsConn, w rfsWriter, p string) error {
	p = slashClean(p)
	if p == "/" {
		return nil
	}
	fi, err := c.Stat(p)
	if err == nil {
		if fi.IsDir() {
			return nil
		}
		return &UserError{Message: i18n.T("vfs.err.notFolder", path.Base(p))}
	}
	if isRFSTransportErr(err) {
		return err
	}
	if err := rfsMkdirAll(c, w, path.Dir(p)); err != nil {
		return err
	}
	if err := w.Mkdir(p); err != nil {
		if isRFSTransportErr(err) {
			return err
		}
		if fi, serr := c.Stat(p); serr == nil && fi.IsDir() {
			return nil // made meanwhile, or the server said "exists" its own way
		}
		return err
	}
	return nil
}

// rfsGone reports whether p is missing on c.
func rfsGone(c rfsConn, p string) bool {
	_, err := c.Stat(p)
	return errors.Is(err, fs.ErrNotExist)
}

func rfsStoreList(srv store.MountServer, p string) ([]string, error) {
	infos, err := rfsList(srv, rfsBrowse(srv, p))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, readErr(srv, err)
	}
	var out []string
	for _, fi := range infos {
		if !fi.IsDir() {
			out = append(out, fi.Name())
		}
	}
	return out, nil
}

func rfsStoreGet(srv store.MountServer, p string) ([]byte, error) {
	b, err := rfsRead(srv, rfsBrowse(srv, p), fileStoreMax)
	if errors.Is(err, fs.ErrNotExist) || IsNotFound(err) {
		return nil, ErrFileNotFound
	}
	if err != nil {
		return nil, readErr(srv, err)
	}
	return b, nil
}

func rfsStorePut(srv store.MountServer, p string, data []byte) error {
	cp := rfsBrowse(srv, p)
	tmp := storeTempName(cp)
	err := withRFS(srv, func(c rfsConn) error {
		w, err := rfsWriterOf(srv, c)
		if err != nil {
			return err
		}
		if err := w.WriteFile(tmp, data); err != nil {
			if isRFSTransportErr(err) {
				return err
			}
			// The folder may be missing: make it, then try again.
			if merr := rfsMkdirAll(c, w, path.Dir(cp)); merr != nil {
				return merr
			}
			if err := w.WriteFile(tmp, data); err != nil {
				if !isRFSTransportErr(err) {
					_ = w.Remove(tmp)
				}
				return err
			}
		}
		err = w.Rename(tmp, cp)
		if err != nil && !isRFSTransportErr(err) {
			if fi, serr := c.Stat(cp); serr == nil && !fi.IsDir() {
				// The server won't rename onto an existing file.
				rerr := w.Remove(cp)
				if err = w.Rename(tmp, cp); err != nil && rerr != nil && !isRFSTransportErr(err) {
					err = rerr
				}
			}
		}
		if err != nil && !isRFSTransportErr(err) {
			_ = w.Remove(tmp)
		}
		return err
	})
	return writeErr(srv, err)
}

func rfsStoreDelete(srv store.MountServer, p string) error {
	cp := rfsBrowse(srv, p)
	err := withRFS(srv, func(c rfsConn) error {
		w, err := rfsWriterOf(srv, c)
		if err != nil {
			return err
		}
		if err := w.Remove(cp); err != nil {
			if isRFSTransportErr(err) || !rfsGone(c, cp) {
				return err
			}
		}
		return nil
	})
	return writeErr(srv, err)
}

func rfsMakeFolder(srv store.MountServer, p string) error {
	err := withRFS(srv, func(c rfsConn) error {
		w, err := rfsWriterOf(srv, c)
		if err != nil {
			return err
		}
		return rfsMkdirAll(c, w, rfsBrowse(srv, p))
	})
	return writeErr(srv, err)
}
