//go:build live

package vfs

import (
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"testing"
	"time"

	"github.com/hirochachacha/go-smb2"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// go test -tags live -run TestLiveSMBFileStore -v ./internal/vfs with
// MPG_FS_SMB_ADDR (host:port), MPG_FS_SMB_SHARE (a writable share),
// MPG_FS_SMB_USER and MPG_FS_SMB_PASS: the FileStore contract on a real
// SMB server, in a new folder of the share that is removed afterwards.
func TestLiveSMBFileStore(t *testing.T) {
	addr, share := os.Getenv("MPG_FS_SMB_ADDR"), os.Getenv("MPG_FS_SMB_SHARE")
	if addr == "" || share == "" {
		t.Skip("MPG_FS_SMB_ADDR / MPG_FS_SMB_SHARE not set")
	}
	host, ps, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	port, _ := strconv.Atoi(ps)
	srv := store.MountServer{ID: "live-smb-fs", Name: "SMB", Protocol: "SMB", Host: host, Port: port,
		Username: os.Getenv("MPG_FS_SMB_USER"), Password: os.Getenv("MPG_FS_SMB_PASS")}

	// The share list holds no files.
	var ue *UserError
	if err := (FileStore{Server: srv, Dir: "/"}).Put("a.json", []byte("x")); !errors.As(err, &ue) {
		t.Fatalf("store at the share list: %v", err)
	}
	if err := MakeFolder(srv, "/"); !errors.As(err, &ue) {
		t.Fatalf("folder at the share list: %v", err)
	}

	// The share as browsing names it.
	root, err := ListDir(srv, "http://gw", "/")
	if err != nil {
		t.Fatal(err)
	}
	sharePath := ""
	for _, e := range root.Entries {
		if e.Kind == "share" && e.Name == share {
			sharePath = e.Path
		}
	}
	if sharePath == "" {
		t.Fatalf("no share %q in %+v", share, root.Entries)
	}
	work := fmt.Sprintf("mpg-filestore-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_ = withSMBShare(srv, share, func(sh *smb2.Share) error { return sh.RemoveAll(work) })
	})
	dir := joinPath(sharePath, work+"/同步 文件夹")
	for i := 0; i < 2; i++ {
		if err := MakeFolder(srv, dir); err != nil {
			t.Fatalf("make folder (%d): %v", i, err)
		}
	}
	l, err := ListDir(srv, "http://gw", joinPath(sharePath, work))
	if err != nil || len(l.Entries) != 1 || l.Entries[0].Path != dir {
		t.Fatalf("listing: %v %+v", err, l.Entries)
	}
	exerciseFileStore(t, srv, dir)

	// A server set up with the share: its root folder is the share.
	inShare := srv
	inShare.Path = share
	s := FileStore{Server: inShare, Dir: "/" + work}
	if err := s.Put("via share.json", []byte("s")); err != nil {
		t.Fatal(err)
	}
	if b, err := (FileStore{Server: srv, Dir: joinPath(sharePath, work)}).Get("via share.json"); err != nil || string(b) != "s" {
		t.Fatalf("same file from the share list server: %q %v", b, err)
	}
	if names, err := (FileStore{Server: inShare}).List(work); err != nil || !sameNames(names, "via share.json") {
		t.Fatalf("list from the share's root: %v %v", names, err)
	}
}
