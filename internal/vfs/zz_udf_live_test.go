//go:build live

package vfs

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// go test -tags live -run TestLiveUDF -v ./internal/vfs with MPG_STATE (a
// state.json) and MPG_UDF_ISOS (share/path of one or more Blu-ray ISOs on
// its first SMB server, separated by |). Reads each ISO's UDF file system
// without mounting it. Credentials are never printed.
func TestLiveUDF(t *testing.T) {
	raw, err := os.ReadFile(os.Getenv("MPG_STATE"))
	if err != nil {
		t.Skip("MPG_STATE not set")
	}
	var st store.State
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	var srv store.MountServer
	for _, s := range st.Servers {
		if s.Protocol == "SMB" {
			srv = s
			migrateServer(&srv)
			break
		}
	}
	isos := os.Getenv("MPG_UDF_ISOS")
	if isos == "" {
		t.Skip("MPG_UDF_ISOS not set")
	}
	for _, name := range strings.Split(isos, "|") {
		f, err := OpenSMBFile(srv, name)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		u, err := OpenUDF(f.f)
		if err != nil {
			t.Fatalf("%s: udf: %v", name, err)
		}
		t.Logf("%s: %d partition maps %+v", name, len(u.maps), func() []int {
			k := []int{}
			for _, m := range u.maps {
				k = append(k, m.kind, len(m.meta))
			}
			return k
		}())
		root, err := u.ReadDir("")
		if err != nil {
			t.Fatalf("root: %v", err)
		}
		for _, e := range root {
			t.Logf("  / %s dir=%v", e.Name(), e.IsDir())
		}
		streams, _ := u.ReadDir("BDMV/STREAM")
		for _, e := range streams {
			t.Logf("  STREAM/%s %d", e.Name(), e.Size())
		}
		info, err := ReadDisc(ISODiscFS{U: u})
		if err != nil {
			t.Fatalf("ReadDisc: %v", err)
		}
		if m := info.Main(); m != nil {
			t.Logf("  main %s %.0fs clips=%v chapters=%d streams=%d", m.Playlist, m.Duration, m.Clips, len(m.Chapters), len(m.Streams))
			if len(m.Clips) > 0 {
				uf, err := u.Open("BDMV/STREAM/" + m.Clips[0].Clip + ".m2ts")
				if err != nil {
					t.Fatalf("open clip: %v", err)
				}
				b := make([]byte, 192*4)
				if _, err := uf.ReadAt(b, 0); err != nil {
					t.Fatalf("read clip: %v", err)
				}
				t.Logf("  clip size %d, sync bytes %x %x %x", uf.Size(), b[4], b[196], b[388])
				mid := make([]byte, 192*2)
				if _, err := uf.ReadAt(mid, (uf.Size()/2/192)*192); err == nil {
					t.Logf("  mid sync %x %x", mid[4], mid[196])
				}
			}
		}
		f.f.Close()
	}
}
