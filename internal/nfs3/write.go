package nfs3

import (
	"context"
	"errors"
	"path"
	"strings"
)

// Writing: small files created whole, folders, removal and renaming, for
// callers that keep a few files on the export.

// NFSv3 procedures and constants used here (RFC 1813).
const (
	procWrite  = 7
	procCreate = 8
	procMkdir  = 9
	procRemove = 12
	procRename = 14

	createGuarded  = 1
	stableFileSync = 2
)

// skipWcc reads past a wcc_data (pre_op_attr, post_op_attr).
func skipWcc(r *xdrR) {
	if r.bool() {
		r.u64() // size
		r.u64() // mtime
		r.u64() // ctime
	}
	postOpAttr(r)
}

// sattr writes a sattr3 that sets only the mode (servers such as Linux's
// create with mode 0 otherwise).
func sattr(w *xdrW, mode uint32) {
	w.u32(1)
	w.u32(mode)
	w.u32(0) // uid
	w.u32(0) // gid
	w.u32(0) // size
	w.u32(0) // atime: DONT_CHANGE
	w.u32(0) // mtime
}

// parent resolves the folder of p and returns its handle and p's name.
func (c *Client) parent(ctx context.Context, p string) ([]byte, string, error) {
	p = clean(p)
	if p == "" {
		return nil, "", &Error{Op: "lookup", Status: 22} // the export's root has no parent
	}
	dir, name := path.Split(p)
	fh, a, err := c.resolve(ctx, strings.TrimSuffix(dir, "/"))
	if err != nil {
		return nil, "", err
	}
	if a.Type != ftypeDir {
		return nil, "", &Error{Op: "lookup", Status: errNotDir}
	}
	return fh, name, nil
}

// forget drops p and everything below it from the handle cache.
func (c *Client) forget(p string) {
	p = clean(p)
	c.mu.Lock()
	defer c.mu.Unlock()
	for k := range c.cache {
		if k == p || strings.HasPrefix(k, p+"/") {
			delete(c.cache, k)
		}
	}
}

// create makes the new file name in folder dfh and returns its handle.
func (c *Client) create(ctx context.Context, dfh []byte, name string) ([]byte, error) {
	var w xdrW
	w.opaque(dfh)
	w.str(name)
	w.u32(createGuarded)
	sattr(&w, 0o644)
	r, err := c.call(ctx, procCreate, w.b)
	if err != nil {
		return nil, err
	}
	if st := r.u32(); st != 0 {
		return nil, &Error{Op: "create", Status: st}
	}
	var fh []byte
	if r.bool() {
		fh = append([]byte(nil), r.opaque(64)...)
	}
	return fh, r.err
}

// WriteFile writes data to a new file p, replacing one that exists (it is
// removed first), each piece stable on the server's disk when
// acknowledged.
func (c *Client) WriteFile(ctx context.Context, p string, data []byte) error {
	dfh, name, err := c.parent(ctx, p)
	if err != nil {
		return err
	}
	c.forget(p)
	fh, err := c.create(ctx, dfh, name)
	var ne *Error
	if errors.As(err, &ne) && ne.Status == errExist {
		if err := c.Remove(ctx, p); err != nil {
			return err
		}
		fh, err = c.create(ctx, dfh, name)
	}
	if err != nil {
		return err
	}
	if fh == nil { // the server didn't send the new file's handle
		if fh, _, err = c.resolve(ctx, p); err != nil {
			return err
		}
	}
	step := int(c.wtmax)
	for off := 0; off < len(data); {
		end := min(off+step, len(data))
		var w xdrW
		w.opaque(fh)
		w.u64(uint64(off))
		w.u32(uint32(end - off))
		w.u32(stableFileSync)
		w.opaque(data[off:end])
		r, err := c.call(ctx, procWrite, w.b)
		if err != nil {
			return err
		}
		if st := r.u32(); st != 0 {
			return &Error{Op: "write", Status: st}
		}
		skipWcc(r)
		n := int(r.u32())
		if r.err != nil {
			return r.err
		}
		if n <= 0 {
			return &Error{Op: "write", Status: 5}
		}
		off += min(n, end-off)
	}
	return nil
}

// Mkdir creates folder p (its parent must exist). An existing p fails
// with an Error that is fs.ErrExist.
func (c *Client) Mkdir(ctx context.Context, p string) error {
	dfh, name, err := c.parent(ctx, p)
	if err != nil {
		return err
	}
	var w xdrW
	w.opaque(dfh)
	w.str(name)
	sattr(&w, 0o755)
	r, err := c.call(ctx, procMkdir, w.b)
	if err != nil {
		return err
	}
	if st := r.u32(); st != 0 {
		return &Error{Op: "mkdir", Status: st}
	}
	return r.err
}

// Remove removes file p.
func (c *Client) Remove(ctx context.Context, p string) error {
	dfh, name, err := c.parent(ctx, p)
	if err != nil {
		return err
	}
	var w xdrW
	w.opaque(dfh)
	w.str(name)
	r, err := c.call(ctx, procRemove, w.b)
	if err != nil {
		return err
	}
	c.forget(p)
	if st := r.u32(); st != 0 {
		return &Error{Op: "remove", Status: st}
	}
	return r.err
}

// Rename renames from to to, replacing a file at to in one step.
func (c *Client) Rename(ctx context.Context, from, to string) error {
	ffh, fname, err := c.parent(ctx, from)
	if err != nil {
		return err
	}
	tfh, tname, err := c.parent(ctx, to)
	if err != nil {
		return err
	}
	var w xdrW
	w.opaque(ffh)
	w.str(fname)
	w.opaque(tfh)
	w.str(tname)
	r, err := c.call(ctx, procRename, w.b)
	if err != nil {
		return err
	}
	c.forget(from)
	c.forget(to)
	if st := r.u32(); st != 0 {
		return &Error{Op: "rename", Status: st}
	}
	return r.err
}
