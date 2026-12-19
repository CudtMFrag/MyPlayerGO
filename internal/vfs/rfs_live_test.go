//go:build live

package vfs

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// Real NFS, SFTP and FTP servers on this machine (Docker): MPG_LIVE_SHARE
// is the local copy of what they serve, compared byte for byte.
//
//	go test -tags live -run TestLiveRemote ./internal/vfs
func liveServers() []store.MountServer {
	return []store.MountServer{
		{ID: "live-nfs", Name: "NFS", Protocol: "NFS", Host: "127.0.0.1", Path: "/export/media", MountPort: 32767},
		{ID: "live-sftp", Name: "SFTP", Protocol: "SFTP", Host: "127.0.0.1", Port: 2222, Path: "/share", Username: "tester", Password: "secret"},
		{ID: "live-ftp", Name: "FTP", Protocol: "FTP", Host: "127.0.0.1", Port: 2121, Username: "tester", Password: "secret"},
		{ID: "live-ftp-anon", Name: "FTP anon", Protocol: "FTP", Host: "127.0.0.1", Port: 2121},
		{ID: "live-ftps", Name: "FTPS", Protocol: "FTP", Scheme: "ftps", Host: "127.0.0.1", Port: 2122, Username: "tester", Password: "secret", SkipTLSVerify: true},
	}
}

// A server restarting under pooled connections (a NAS reboot): the next
// listing and read reconnect by themselves.
func TestLiveReconnect(t *testing.T) {
	if os.Getenv("MPG_LIVE_SHARE") == "" {
		t.Skip("MPG_LIVE_SHARE not set")
	}
	containers := map[string]string{"NFS": "mpg-nfs", "SFTP": "mpg-sftp", "FTP": "mpg-ftp"}
	st := store.NewManager(t.TempDir())
	var servers []store.MountServer
	for _, s := range liveServers() {
		if containers[s.Name] != "" {
			servers = append(servers, NormalizeServer(s))
		}
	}
	_ = st.Update(func(s *store.State) { s.Servers = servers })
	gw, err := StartGateway(st)
	if err != nil {
		t.Fatal(err)
	}
	defer gw.Close()
	for _, srv := range servers {
		t.Run(srv.Name, func(t *testing.T) {
			if _, err := ListDir(srv, gw.BaseURL, "/Movies"); err != nil {
				t.Fatal(err)
			}
			if out, err := exec.Command("docker", "restart", "-t", "1", containers[srv.Name]).CombinedOutput(); err != nil {
				t.Fatalf("restart: %v %s", err, out)
			}
			start := time.Now()
			var l Listing
			for time.Since(start) < 60*time.Second {
				if l, err = ListDir(srv, gw.BaseURL, "/TV/Demo Show/Season 01"); err == nil {
					break
				}
				time.Sleep(time.Second)
			}
			if err != nil || len(l.Entries) != 2 {
				t.Fatalf("after restart: %+v %v", l, err)
			}
			t.Logf("listed again %v after the restart", time.Since(start).Round(time.Millisecond))
			resp, err := http.Get(l.Entries[0].Media.StreamURL)
			if err != nil {
				t.Fatal(err)
			}
			n, err := io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if err != nil || n != l.Entries[0].Size {
				t.Fatalf("read after restart: %d of %d, %v", n, l.Entries[0].Size, err)
			}
		})
	}
}

func TestLiveRemote(t *testing.T) {
	share := os.Getenv("MPG_LIVE_SHARE")
	if share == "" {
		t.Skip("MPG_LIVE_SHARE not set")
	}
	var servers []store.MountServer
	for _, s := range liveServers() {
		servers = append(servers, NormalizeServer(s))
	}
	st := store.NewManager(t.TempDir())
	_ = st.Update(func(s *store.State) { s.Servers = servers })
	gw, err := StartGateway(st)
	if err != nil {
		t.Fatal(err)
	}
	defer gw.Close()

	for _, srv := range servers {
		t.Run(srv.Name, func(t *testing.T) {
			start := time.Now()
			if r := TestServer(srv); !r.OK {
				t.Fatalf("connection test: %+v", r)
			} else {
				t.Logf("connection test ok in %v: %s", time.Since(start).Round(time.Millisecond), r.Message)
			}
			root, err := ListDir(srv, gw.BaseURL, "/")
			if err != nil {
				t.Fatalf("list /: %v", err)
			}
			names := []string{}
			for _, e := range root.Entries {
				names = append(names, e.Name)
			}
			if strings.Join(names, ",") != "Movies,TV,动画" {
				t.Fatalf("root: %v", names)
			}
			cn, err := ListDir(srv, gw.BaseURL, "/动画/测试 番剧")
			if err != nil || len(cn.Entries) != 1 || cn.Entries[0].Media == nil {
				t.Fatalf("Chinese folder: %+v %v", cn, err)
			}
			film, err := ListDir(srv, gw.BaseURL, "/Movies/Ticket Test Film (2024)")
			if err != nil {
				t.Fatal(err)
			}
			var m *MediaItem
			for _, e := range film.Entries {
				if e.Media != nil {
					m = e.Media
				}
			}
			if m == nil || m.SizeBytes != 66826550 {
				t.Fatalf("film entry: %+v", film.Entries)
			}
			t.Logf("film address %s", m.Path)

			// Sidecar subtitle next to the film.
			side, name, err := SideFolderOf(srv, m.Path)
			if err != nil {
				t.Fatal(err)
			}
			list, err := side.List()
			if err != nil || len(list) != 2 {
				t.Fatalf("sidecars of %s: %+v %v", name, list, err)
			}
			sub, err := side.Read("Ticket.Test.Film.2024.zh.srt")
			want, _ := os.ReadFile(filepath.Join(share, "Movies", "Ticket Test Film (2024)", "Ticket.Test.Film.2024.zh.srt"))
			if err != nil || !bytes.Equal(sub, want) {
				t.Fatalf("subtitle: %v", err)
			}

			// The stream through the gateway: the whole file, then random
			// ranges back and forth (several at once, as mpv's cache asks).
			local, _ := os.ReadFile(filepath.Join(share, "Movies", "Ticket Test Film (2024)", "Ticket.Test.Film.2024.mkv"))
			url := m.StreamURL
			start = time.Now()
			resp, err := http.Get(url)
			if err != nil {
				t.Fatal(err)
			}
			all, err := io.ReadAll(resp.Body)
			resp.Body.Close()
			if err != nil || !bytes.Equal(all, local) {
				t.Fatalf("whole file: %d bytes, %v", len(all), err)
			}
			t.Logf("whole file %.1f MB in %v", float64(len(all))/1e6, time.Since(start).Round(time.Millisecond))
			rng := rand.New(rand.NewPCG(1, 2))
			var wg sync.WaitGroup
			errs := make(chan error, 40)
			for i := 0; i < 40; i++ {
				off := rng.Int64N(int64(len(local)) - 1)
				n := 1 + rng.Int64N(min(4<<20, int64(len(local))-off))
				wg.Add(1)
				go func(off, n int64) {
					defer wg.Done()
					req, _ := http.NewRequest("GET", url, nil)
					req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+n-1))
					resp, err := http.DefaultClient.Do(req)
					if err != nil {
						errs <- err
						return
					}
					b, err := io.ReadAll(resp.Body)
					resp.Body.Close()
					if err != nil || resp.StatusCode != 206 || !bytes.Equal(b, local[off:off+n]) {
						errs <- fmt.Errorf("range %d+%d: status %d, %d bytes, %v", off, n, resp.StatusCode, len(b), err)
					}
				}(off, n)
			}
			wg.Wait()
			close(errs)
			for err := range errs {
				t.Error(err)
			}

			// A folder walked for a download, and the home page scan.
			addr, err := FolderAddress(srv, "/TV")
			if err != nil {
				t.Fatal(err)
			}
			files, err := WalkRemote(context.Background(), srv, addr)
			if err != nil || len(files) != 2 || files[0].Size != 32602876 {
				t.Fatalf("walk %s: %+v %v", addr, files, err)
			}
			if n, err := StatRemote(srv, files[1].Addr); err != nil || n != 32602875 {
				t.Fatalf("stat %s: %d %v", files[1].Addr, n, err)
			}
			if _, err := StatRemote(srv, addr+"/missing.mkv"); !IsNotFound(err) {
				t.Fatalf("missing file: %v", err)
			}
			s2 := srv
			s2.LibraryPaths = []string{"/Movies", "/TV"}
			items, err := Scan(s2, gw.BaseURL, 200)
			if err != nil || len(items) != 4 {
				t.Fatalf("scan: %d %v", len(items), err)
			}
		})
	}
}
