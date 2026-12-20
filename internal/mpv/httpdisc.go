package mpv

import (
	"bytes"
	"io"
	"os"
	"sync"
)

// MyPlayerGO's mpv build opens Blu-ray discs served over HTTP
// (--bluray-device=http://…, libbluray reading through callbacks), so disc
// menus work on every source through the gateway. Another mpv only opens
// a path; the build is told apart by a message only the patch contains.
const httpDiscMarker = "Opening Blu-ray folder over HTTP."

var httpDisc struct {
	once sync.Once
	ok   bool
	test *bool // set by tests
}

// SetHTTPDiscsForTest makes HTTPDiscs answer v (nil: look at the binary).
func SetHTTPDiscsForTest(v *bool) { httpDisc.test = v }

// HTTPDiscs reports whether this mpv opens discs served over HTTP.
func (c *Controller) HTTPDiscs() bool {
	if httpDisc.test != nil {
		return *httpDisc.test
	}
	if c == nil {
		return false
	}
	httpDisc.once.Do(func() {
		bin := c.libmpvPath
		if bin == "" {
			bin = c.mpvExe
		}
		httpDisc.ok = fileContains(bin, []byte(httpDiscMarker))
	})
	return httpDisc.ok
}

// fileContains scans a file for needle without reading it all at once.
func fileContains(path string, needle []byte) bool {
	if path == "" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	buf := make([]byte, 4<<20)
	keep := len(needle) - 1
	n := 0
	for {
		m, err := f.Read(buf[n:])
		n += m
		if bytes.Contains(buf[:n], needle) {
			return true
		}
		if err == io.EOF || err != nil && m == 0 {
			return false
		}
		if n > keep {
			copy(buf, buf[n-keep:n])
			n = keep
		}
	}
}
