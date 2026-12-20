package vfs

import (
	"io"
	"os"
	"path"

	"github.com/hirochachacha/go-smb2"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// FileStore on SMB: browsing paths map to a share and a path inside it
// (smbLocate). The share list itself ("/" of a server set up without a
// share) holds no files: a store there is refused. go-smb2 renames without
// replacing, so Put removes an existing target just before renaming the
// temp file onto it.

// smbStoreLoc maps browsing path p of a store whose folder is dir.
func smbStoreLoc(srv store.MountServer, dir, p string) (share, rel string, err error) {
	if s, _ := smbLocate(srv, dir); s == "" {
		return "", "", &UserError{Message: i18n.T("vfs.err.smbPickShare")}
	}
	share, rel = smbLocate(srv, p)
	return share, rel, nil
}

// withSMBShare runs fn on share of srv's pooled session.
func withSMBShare(srv store.MountServer, share string, fn func(sh *smb2.Share) error) error {
	return withSMB(srv, func(c *smbConn) error {
		sh, err := c.share(share)
		if err != nil {
			return err
		}
		return fn(sh)
	})
}

func smbStoreList(srv store.MountServer, dir, p string) ([]string, error) {
	share, rel, err := smbStoreLoc(srv, dir, p)
	if err != nil {
		return nil, err
	}
	var out []string
	err = withSMBShare(srv, share, func(sh *smb2.Share) error {
		d := rel
		if d == "" {
			d = "."
		}
		infos, err := sh.ReadDir(d)
		if err != nil {
			return err
		}
		out = out[:0]
		for _, fi := range infos {
			if !fi.IsDir() {
				out = append(out, fi.Name())
			}
		}
		return nil
	})
	if IsNotFound(err) {
		return nil, nil
	}
	if err != nil {
		return nil, readErr(srv, err)
	}
	return out, nil
}

func smbStoreGet(srv store.MountServer, dir, p string) ([]byte, error) {
	share, rel, err := smbStoreLoc(srv, dir, p)
	if err != nil {
		return nil, err
	}
	var out []byte
	err = withSMBShare(srv, share, func(sh *smb2.Share) error {
		f, err := sh.Open(rel)
		if err != nil {
			return err
		}
		defer f.Close()
		out, err = io.ReadAll(io.LimitReader(f, fileStoreMax))
		return err
	})
	if IsNotFound(err) {
		return nil, ErrFileNotFound
	}
	if err != nil {
		return nil, readErr(srv, err)
	}
	return out, nil
}

// smbWrite writes data to rel, replacing what is there.
func smbWrite(sh *smb2.Share, rel string, data []byte) error {
	f, err := sh.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func smbStorePut(srv store.MountServer, dir, p string, data []byte) error {
	share, rel, err := smbStoreLoc(srv, dir, p)
	if err != nil {
		return err
	}
	if rel == "" {
		return &UserError{Message: i18n.T("vfs.err.smbPickShare")}
	}
	tmp := storeTempName(rel)
	err = withSMBShare(srv, share, func(sh *smb2.Share) error {
		if err := smbWrite(sh, tmp, data); err != nil {
			if isTransportErr(err) {
				return err
			}
			// The folder may be missing: make it, then try again.
			if d := path.Dir(rel); d != "." {
				if merr := sh.MkdirAll(d, 0o755); merr != nil {
					return merr
				}
			}
			if err := smbWrite(sh, tmp, data); err != nil {
				_ = sh.Remove(tmp)
				return err
			}
		}
		err := sh.Rename(tmp, rel)
		if err != nil && !isTransportErr(err) {
			if fi, serr := sh.Stat(rel); serr == nil && !fi.IsDir() {
				if err = sh.Remove(rel); err == nil || IsNotFound(err) {
					err = sh.Rename(tmp, rel)
				}
			}
		}
		if err != nil {
			_ = sh.Remove(tmp)
		}
		return err
	})
	return writeErr(srv, err)
}

func smbStoreDelete(srv store.MountServer, dir, p string) error {
	share, rel, err := smbStoreLoc(srv, dir, p)
	if err != nil {
		return err
	}
	if rel == "" {
		return nil
	}
	err = withSMBShare(srv, share, func(sh *smb2.Share) error { return sh.Remove(rel) })
	if err == nil || IsNotFound(err) {
		return nil
	}
	return writeErr(srv, err)
}

func smbMakeFolder(srv store.MountServer, p string) error {
	share, rel := smbLocate(srv, p)
	if share == "" {
		return &UserError{Message: i18n.T("vfs.err.smbPickShare")}
	}
	err := withSMBShare(srv, share, func(sh *smb2.Share) error {
		if rel == "" {
			_, err := sh.Stat(".")
			return err
		}
		return sh.MkdirAll(rel, 0o755)
	})
	return writeErr(srv, err)
}
