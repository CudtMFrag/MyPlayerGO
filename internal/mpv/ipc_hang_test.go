package mpv

import (
	"bufio"
	"io"
	"os"
	"testing"
	"time"
)

// An mpv that takes commands but never answers: calls time out without
// queueing behind the stuck one, and closing doesn't wait for it.
func TestCmdConnHungMpv(t *testing.T) {
	r1, w1, err := os.Pipe() // commands go here (drained, never answered)
	if err != nil {
		t.Fatal(err)
	}
	r2, w2, err := os.Pipe() // replies would come from here
	if err != nil {
		t.Fatal(err)
	}
	defer w2.Close()
	go func() { _, _ = io.Copy(io.Discard, r1) }()
	c := &cmdConn{turn: make(chan struct{}, 1), f: w1, r: bufio.NewReader(r2)}

	start := time.Now()
	if _, err := c.call(100*time.Millisecond, "get_property", "pause"); err == nil {
		t.Fatal("a call mpv never answers should fail")
	}
	// The first read still hangs: the next calls wait their turn only as
	// long as their own timeout.
	for i := 0; i < 3; i++ {
		if _, err := c.call(50*time.Millisecond, "get_property", "pause"); err == nil {
			t.Fatal("expected a timeout")
		}
	}
	closed := make(chan struct{})
	go func() {
		c.close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("close waited for the hung read")
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("took %v", d)
	}
	// mpv going away ends the hung read.
	_ = w2.Close()
}
