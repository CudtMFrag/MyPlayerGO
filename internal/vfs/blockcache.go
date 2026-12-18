package vfs

import (
	"container/list"
	"io"
	"sync"
)

// A small process-wide cache of file blocks (chunkSize each, aligned) for
// the gateway's network sources. mpv's HTTP stream opens a new request for
// every seek, and a badly interleaved file (all audio at the start, video
// after it) makes it seek back and forth hundreds of times: without the
// cache every request re-read its blocks from the share. Blocks being read
// are shared too, so two requests never read the same block twice. Evicted
// blocks' buffers are reused once no reader holds them, so streaming a film
// at full speed makes no garbage.

const blockCacheBytes = 32 << 20

type blockKey struct {
	file string
	idx  int64
}

type cacheBlock struct {
	key     blockKey
	buf     *[]byte // from blockBufs; data is a prefix of it
	data    []byte
	err     error
	done    chan struct{}
	elem    *list.Element
	refs    int  // readers copying from data (guarded by blockCache)
	evicted bool // out of the cache: the last reader returns buf
}

var blockBufs = sync.Pool{New: func() any { b := make([]byte, chunkSize); return &b }}

type blockCacheT struct {
	sync.Mutex
	m     map[blockKey]*cacheBlock
	lru   list.List // front = most recent; only finished blocks
	bytes int64
}

var blockCache = blockCacheT{m: map[blockKey]*cacheBlock{}}

// cachedBlock returns block idx of file, reading it with fill (into the
// buffer it is given) when it is neither cached nor being read. Failed reads
// are not kept. Call release once done with the data.
func cachedBlock(file string, idx int64, fill func(buf []byte) ([]byte, error)) (data []byte, release func(), err error) {
	k := blockKey{file, idx}
	c := &blockCache
	c.Lock()
	b := c.m[k]
	if b != nil {
		if b.elem != nil {
			c.lru.MoveToFront(b.elem)
		}
		b.refs++
		c.Unlock()
		<-b.done
	} else {
		b = &cacheBlock{key: k, done: make(chan struct{}), refs: 1, buf: blockBufs.Get().(*[]byte)}
		c.m[k] = b
		c.Unlock()
		d, ferr := fill(*b.buf)
		c.Lock()
		b.data, b.err = d, ferr
		if ferr != nil {
			delete(c.m, k)
			b.evicted = true
		} else {
			b.elem = c.lru.PushFront(b)
			c.bytes += int64(len(d))
			for c.bytes > blockCacheBytes && c.lru.Len() > 1 {
				c.evictLocked(c.lru.Back().Value.(*cacheBlock))
			}
		}
		c.Unlock()
		close(b.done)
	}
	release = func() {
		c.Lock()
		b.refs--
		if b.refs == 0 && b.evicted && b.buf != nil {
			blockBufs.Put(b.buf)
			b.buf, b.data = nil, nil
		}
		c.Unlock()
	}
	if b.err != nil {
		release()
		return nil, func() {}, b.err
	}
	return b.data, release, nil
}

// evictLocked takes b out of the cache; its buffer is reused at once when
// no reader holds it. blockCache held.
func (c *blockCacheT) evictLocked(b *cacheBlock) {
	c.lru.Remove(b.elem)
	b.elem = nil
	delete(c.m, b.key)
	c.bytes -= int64(len(b.data))
	b.evicted = true
	if b.refs == 0 && b.buf != nil {
		blockBufs.Put(b.buf)
		b.buf, b.data = nil, nil
	}
}

// dropCachedFile forgets every block of file (it changed while playing).
func dropCachedFile(file string) {
	c := &blockCache
	c.Lock()
	for k, b := range c.m {
		if k.file == file && b.elem != nil {
			c.evictLocked(b)
		}
	}
	c.Unlock()
}

// blockReader reads src through the block cache. file identifies the
// content (server, path, size and modification time).
type blockReader struct {
	file string
	src  io.ReaderAt
	size int64
}

func (r blockReader) ReadAt(p []byte, off int64) (int, error) {
	if off >= r.size {
		return 0, io.EOF
	}
	n := 0
	for n < len(p) && off < r.size {
		idx := off / chunkSize
		base := idx * chunkSize
		data, release, err := cachedBlock(r.file, idx, func(buf []byte) ([]byte, error) {
			buf = buf[:min(int64(chunkSize), r.size-base)]
			m, err := r.src.ReadAt(buf, base)
			if m == len(buf) {
				return buf, nil
			}
			if err == nil {
				err = io.ErrUnexpectedEOF
			}
			return nil, err
		})
		if err != nil {
			return n, err
		}
		c := copy(p[n:], data[off-base:])
		release()
		n += c
		off += int64(c)
	}
	if n < len(p) {
		return n, io.EOF
	}
	return n, nil
}
