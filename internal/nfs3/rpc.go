package nfs3

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"sync"
	"time"
)

// ONC RPC over one TCP connection: calls are written whole under a lock
// and answered in any order, matched by XID, so many calls can be in
// flight at once (parallel READs of one file).

const (
	progPortmap = 100000
	progNFS     = 100003
	progMount   = 100005

	authNone = 0
	authUnix = 1

	maxRecord = 4 << 20 // larger than any reply asked for
)

// ErrClosed: the connection is gone (closed, reset, or a read failed).
var ErrClosed = errors.New("nfs: connection closed")

// RPCError is a call the server refused at the RPC level.
type RPCError struct {
	Auth   bool   // the credentials were refused
	Status uint32 // accept_stat, or auth_stat when Auth
}

func (e *RPCError) Error() string {
	if e.Auth {
		return fmt.Sprintf("nfs: credentials refused (auth_stat %d)", e.Status)
	}
	switch e.Status {
	case 1:
		return "nfs: program unavailable"
	case 2:
		return "nfs: program version mismatch"
	case 3:
		return "nfs: procedure unavailable"
	case 4:
		return "nfs: garbage arguments"
	}
	return fmt.Sprintf("nfs: rpc error %d", e.Status)
}

// cred is the credential sent with every call.
type cred struct {
	flavor uint32
	body   []byte
}

func unixCred(uid, gid uint32) cred {
	var w xdrW
	w.u32(uint32(time.Now().Unix()))
	w.str("myplayergo") // machine name
	w.u32(uid)
	w.u32(gid)
	w.u32(1) // auxiliary groups
	w.u32(gid)
	return cred{flavor: authUnix, body: w.b}
}

type rpcReply struct {
	body []byte
	err  error
}

type rpcConn struct {
	conn net.Conn
	wmu  sync.Mutex

	mu      sync.Mutex
	xid     uint32
	pending map[uint32]chan rpcReply
	err     error // set once the connection failed
}

// dialRPC connects to addr, from a port below 1024 when it can (many
// servers only answer those; Windows allows it without admin rights).
func dialRPC(ctx context.Context, addr string) (*rpcConn, error) {
	conn, err := dialReserved(ctx, addr)
	if err != nil {
		return nil, err
	}
	c := &rpcConn{conn: conn, xid: rand.Uint32(), pending: map[uint32]chan rpcReply{}}
	go c.readLoop()
	return c, nil
}

func dialReserved(ctx context.Context, addr string) (net.Conn, error) {
	start := 512 + rand.IntN(512)
	for i := 0; i < 24; i++ {
		if ctx.Err() != nil {
			break
		}
		port := 512 + (start-512+i*37)%512
		d := net.Dialer{LocalAddr: &net.TCPAddr{Port: port}}
		conn, err := d.DialContext(ctx, "tcp", addr)
		if err == nil {
			return conn, nil
		}
		if !localPortErr(err) {
			return nil, err
		}
	}
	var d net.Dialer
	return d.DialContext(ctx, "tcp", addr)
}

// localPortErr: binding or using the chosen local port failed (taken, in
// TIME_WAIT towards this server, or not allowed), as opposed to the server
// being unreachable.
func localPortErr(err error) bool {
	var oe *net.OpError
	if !errors.As(err, &oe) {
		return false
	}
	if oe.Op == "bind" {
		return true
	}
	s := err.Error()
	for _, k := range []string{"address already in use", "Only one usage of each socket address", "permission denied", "access permissions", "cannot assign requested address", "requested address is not valid"} {
		if containsFold(s, k) {
			return true
		}
	}
	return false
}

func containsFold(s, sub string) bool {
	n := len(sub)
	for i := 0; i+n <= len(s); i++ {
		match := true
		for j := 0; j < n; j++ {
			a, b := s[i+j], sub[j]
			if 'A' <= a && a <= 'Z' {
				a += 'a' - 'A'
			}
			if 'A' <= b && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}

func (c *rpcConn) Close() error {
	c.fail(ErrClosed)
	return c.conn.Close()
}

// fail ends every pending call with err.
func (c *rpcConn) fail(err error) {
	c.mu.Lock()
	if c.err == nil {
		c.err = err
	}
	for x, ch := range c.pending {
		delete(c.pending, x)
		ch <- rpcReply{err: c.err}
	}
	c.mu.Unlock()
}

func (c *rpcConn) readLoop() {
	var hdr [4]byte
	for {
		var rec []byte
		for {
			if _, err := io.ReadFull(c.conn, hdr[:]); err != nil {
				c.fail(fmt.Errorf("%w: %v", ErrClosed, err))
				_ = c.conn.Close()
				return
			}
			mark := binary.BigEndian.Uint32(hdr[:])
			n := int(mark & 0x7fffffff)
			if len(rec)+n > maxRecord {
				c.fail(fmt.Errorf("%w: reply too large", ErrClosed))
				_ = c.conn.Close()
				return
			}
			start := len(rec)
			rec = append(rec, make([]byte, n)...)
			if _, err := io.ReadFull(c.conn, rec[start:]); err != nil {
				c.fail(fmt.Errorf("%w: %v", ErrClosed, err))
				_ = c.conn.Close()
				return
			}
			if mark&0x80000000 != 0 {
				break
			}
		}
		if len(rec) < 8 {
			continue
		}
		xid := binary.BigEndian.Uint32(rec)
		c.mu.Lock()
		ch := c.pending[xid]
		delete(c.pending, xid)
		c.mu.Unlock()
		if ch != nil {
			ch <- rpcReply{body: rec[4:]}
		}
	}
}

// call sends one call and waits for its reply's results.
func (c *rpcConn) call(ctx context.Context, prog, vers, proc uint32, cr cred, args []byte) (*xdrR, error) {
	ch := make(chan rpcReply, 1)
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return nil, err
	}
	c.xid++
	xid := c.xid
	c.pending[xid] = ch
	c.mu.Unlock()

	var w xdrW
	w.u32(0) // record mark, set below
	w.u32(xid)
	w.u32(0) // CALL
	w.u32(2) // RPC version
	w.u32(prog)
	w.u32(vers)
	w.u32(proc)
	w.u32(cr.flavor)
	w.opaque(cr.body)
	w.u32(authNone) // verifier
	w.u32(0)
	w.b = append(w.b, args...)
	binary.BigEndian.PutUint32(w.b, 0x80000000|uint32(len(w.b)-4))

	c.wmu.Lock()
	if dl, ok := ctx.Deadline(); ok {
		_ = c.conn.SetWriteDeadline(dl)
	} else {
		_ = c.conn.SetWriteDeadline(time.Time{})
	}
	_, err := c.conn.Write(w.b)
	c.wmu.Unlock()
	if err != nil {
		c.fail(fmt.Errorf("%w: %v", ErrClosed, err))
		_ = c.conn.Close()
		return nil, c.err
	}

	var rep rpcReply
	select {
	case rep = <-ch:
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, xid)
		c.mu.Unlock()
		return nil, ctx.Err()
	}
	if rep.err != nil {
		return nil, rep.err
	}
	r := &xdrR{b: rep.body}
	if r.u32() != 1 { // REPLY
		return nil, errShort
	}
	switch r.u32() {
	case 0: // MSG_ACCEPTED
		r.u32()       // verifier flavor
		r.opaque(400) // verifier body
		st := r.u32() // accept_stat
		if r.err != nil {
			return nil, r.err
		}
		if st != 0 {
			return nil, &RPCError{Status: st}
		}
		return r, nil
	default: // MSG_DENIED
		if r.u32() == 1 { // AUTH_ERROR
			return nil, &RPCError{Auth: true, Status: r.u32()}
		}
		return nil, &RPCError{Status: 2}
	}
}

// portmapGetPort asks the portmapper on host (port 111) where prog/vers
// listens over TCP.
func portmapGetPort(ctx context.Context, host string, prog, vers uint32) (int, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, "111"))
	if err != nil {
		return 0, err
	}
	c := &rpcConn{conn: conn, xid: rand.Uint32(), pending: map[uint32]chan rpcReply{}}
	go c.readLoop()
	defer c.Close()
	var w xdrW
	w.u32(prog)
	w.u32(vers)
	w.u32(6) // TCP
	w.u32(0)
	r, err := c.call(ctx, progPortmap, 2, 3, cred{flavor: authNone}, w.b)
	if err != nil {
		return 0, err
	}
	port := r.u32()
	if r.err != nil {
		return 0, r.err
	}
	if port == 0 || port > 65535 {
		return 0, errors.New("nfs: service not registered with the portmapper")
	}
	return int(port), nil
}
