package mpv

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"time"
)

// Windows named pipes opened by os.OpenFile are synchronous handles: a read
// in flight blocks a write on the same handle. So MyPlayerGO talks to mpv
// over two connections to its IPC server:
//
//   - cmdConn: strictly request -> response, events disabled;
//   - eventConn: registers its observers once, then only reads events.
type cmdConn struct {
	mu  sync.Mutex
	f   *os.File
	r   *bufio.Reader
	seq atomic.Int64
}

type ipcLine struct {
	RequestID *int64          `json:"request_id"`
	Error     string          `json:"error"`
	Data      json.RawMessage `json:"data"`
	Event     string          `json:"event"`
	Name      string          `json:"name"`
	ID        int64           `json:"id"`
	Reason    string          `json:"reason"`
	FileError string          `json:"file_error"`
	Args      []string        `json:"args"`
}

var errNotConnected = errors.New("mpv IPC not connected")

func dialPipe(path string, timeout time.Duration) (*os.File, error) {
	deadline := time.Now().Add(timeout)
	for {
		f, err := os.OpenFile(path, os.O_RDWR, 0)
		if err == nil {
			return f, nil
		}
		if time.Now().After(deadline) {
			return nil, err
		}
		time.Sleep(40 * time.Millisecond)
	}
}

func newCmdConn(f *os.File) *cmdConn {
	c := &cmdConn{f: f, r: bufio.NewReaderSize(f, 256*1024)}
	_, _ = c.call(time.Second, "disable_event", "all")
	return c
}

// call sends one command and waits for its reply.
func (c *cmdConn) call(timeout time.Duration, args ...any) (json.RawMessage, error) {
	if c == nil {
		return nil, errNotConnected
	}
	type result struct {
		data json.RawMessage
		err  error
	}
	done := make(chan result, 1)
	go func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.f == nil {
			done <- result{err: errNotConnected}
			return
		}
		id := c.seq.Add(1)
		// A single map is a command with named arguments ({"name": ...}).
		var cmd any = args
		if len(args) == 1 {
			if m, ok := args[0].(map[string]any); ok {
				cmd = m
			}
		}
		payload, err := json.Marshal(map[string]any{"command": cmd, "request_id": id})
		if err != nil {
			done <- result{err: err}
			return
		}
		if _, err := c.f.Write(append(payload, '\n')); err != nil {
			done <- result{err: err}
			return
		}
		for i := 0; i < 64; i++ {
			line, err := c.r.ReadBytes('\n')
			if err != nil {
				done <- result{err: err}
				return
			}
			var msg ipcLine
			if json.Unmarshal(line, &msg) != nil || msg.RequestID == nil {
				continue
			}
			if *msg.RequestID != id {
				continue
			}
			if msg.Error != "" && msg.Error != "success" {
				done <- result{err: errors.New(msg.Error)}
				return
			}
			done <- result{data: msg.Data}
			return
		}
		done <- result{err: errors.New("mpv IPC: no reply")}
	}()
	select {
	case r := <-done:
		return r.data, r.err
	case <-time.After(timeout):
		return nil, errors.New("mpv IPC timeout")
	}
}

func (c *cmdConn) close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	f := c.f
	c.f = nil
	c.mu.Unlock()
	if f != nil {
		_ = f.Close()
	}
}

// eventConn reads mpv's events. Its observers are registered before the
// read loop starts and nothing is written afterwards.
type eventConn struct {
	f *os.File
}

func newEventConn(f *os.File, observe []string) (*eventConn, error) {
	for i, name := range observe {
		payload, _ := json.Marshal(map[string]any{"command": []any{"observe_property", i + 1, name}})
		if _, err := f.Write(append(payload, '\n')); err != nil {
			return nil, err
		}
	}
	return &eventConn{f: f}, nil
}

func (e *eventConn) loop(onLine func(ipcLine)) {
	sc := bufio.NewScanner(e.f)
	sc.Buffer(make([]byte, 0, 256*1024), 8*1024*1024)
	for sc.Scan() {
		var msg ipcLine
		if json.Unmarshal(sc.Bytes(), &msg) != nil || msg.Event == "" {
			continue
		}
		onLine(msg)
	}
}

func (e *eventConn) close() {
	if e != nil && e.f != nil {
		_ = e.f.Close()
	}
}
