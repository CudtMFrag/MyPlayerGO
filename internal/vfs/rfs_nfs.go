package vfs

import (
	"context"
	"io/fs"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/nfs3"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// nfsConn is a mounted NFSv3 export (internal/nfs3), with AUTH_UNIX as the
// server's UID/GID.
type nfsConn struct{ c *nfs3.Client }

func dialNFS(srv store.MountServer, timeout time.Duration) (*nfsConn, error) {
	e := EndpointOf(srv)
	if e.Host == "" {
		return nil, &UserError{Message: i18n.T("vfs.err.hostRequired")}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	c, err := nfs3.Dial(ctx, nfs3.Config{
		Host: e.Host, Port: e.Port, Export: nfsExport(srv), MountPort: srv.MountPort,
		UID: uint32(max(srv.UID, 0)), GID: uint32(max(srv.GID, 0)),
	})
	if err != nil {
		return nil, err
	}
	return &nfsConn{c: c}, nil
}

func (n *nfsConn) ReadDir(p string) ([]fs.FileInfo, error) {
	return n.c.ReadDir(context.Background(), p)
}

func (n *nfsConn) Stat(p string) (fs.FileInfo, error) {
	return n.c.Stat(context.Background(), p)
}

func (n *nfsConn) Open(p string) (rfsFile, error) {
	return n.c.Open(context.Background(), p)
}

func (n *nfsConn) Close() error { return n.c.Close() }
