// Package nfs3 is a small read-only NFSv3 client (RFC 1813) over ONC RPC
// on TCP (RFC 5531): MOUNT, LOOKUP, GETATTR, READDIRPLUS, READ, READLINK
// and FSINFO, with AUTH_UNIX credentials.
package nfs3

import (
	"encoding/binary"
	"errors"
)

// xdrW builds an XDR-encoded message (RFC 4506).
type xdrW struct{ b []byte }

func (w *xdrW) u32(v uint32) { w.b = binary.BigEndian.AppendUint32(w.b, v) }
func (w *xdrW) u64(v uint64) { w.b = binary.BigEndian.AppendUint64(w.b, v) }

func (w *xdrW) opaque(p []byte) {
	w.u32(uint32(len(p)))
	w.fixed(p)
}

// fixed writes p padded to a multiple of four bytes, without a length.
func (w *xdrW) fixed(p []byte) {
	w.b = append(w.b, p...)
	if pad := (4 - len(p)%4) % 4; pad > 0 {
		w.b = append(w.b, make([]byte, pad)...)
	}
}

func (w *xdrW) str(s string) { w.opaque([]byte(s)) }

var errShort = errors.New("nfs: truncated reply")

// xdrR reads an XDR message; the first error sticks and later reads return
// zero values.
type xdrR struct {
	b   []byte
	err error
}

func (r *xdrR) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || n > len(r.b) {
		r.err = errShort
		return nil
	}
	p := r.b[:n]
	r.b = r.b[n:]
	return p
}

func (r *xdrR) u32() uint32 {
	p := r.take(4)
	if p == nil {
		return 0
	}
	return binary.BigEndian.Uint32(p)
}

func (r *xdrR) u64() uint64 {
	p := r.take(8)
	if p == nil {
		return 0
	}
	return binary.BigEndian.Uint64(p)
}

func (r *xdrR) bool() bool { return r.u32() != 0 }

// opaque reads a variable-length opaque of at most max bytes.
func (r *xdrR) opaque(max int) []byte {
	n := r.u32()
	if r.err != nil {
		return nil
	}
	if int64(n) > int64(max) {
		r.err = errShort
		return nil
	}
	p := r.take(int(n))
	r.take((4 - int(n)%4) % 4)
	return p
}

func (r *xdrR) str(max int) string { return string(r.opaque(max)) }
