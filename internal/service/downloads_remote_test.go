package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/rfstest"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// An FTP film downloads with its subtitle; an NFS folder downloads whole.
func TestDownloadRemoteServers(t *testing.T) {
	film, sub := randBytes(700<<10), []byte("1\n00:00:01,000 --> 00:00:02,000\nhi\n")
	f := rfstest.StartFTP(t, "", "", rfstest.Files{"/Movies/Film 2020.mkv": film, "/Movies/Film 2020.zh.srt": sub, "/Movies/Other.srt": []byte("x")})
	n := rfstest.StartNFS(t, "/export", rfstest.Files{"/Show/S01E01.mkv": film[:300<<10], "/Show/S01E02.mkv": film[300<<10:]})
	ftpSrv := store.MountServer{ID: "ftp", Name: "FTP", Protocol: "FTP", Host: f.Host, Port: f.Port}
	nfsSrv := store.MountServer{ID: "nfs", Name: "NFS", Protocol: "NFS", Host: n.Host, Port: n.Port, MountPort: n.Port, Path: "/export"}
	dt := newDLTest(t, ftpSrv, nfsSrv)
	t.Cleanup(func() { stopDownloads(t, dt.d) })
	dt.d.start()

	addr := fmt.Sprintf("ftp://%s:%d/Movies/Film 2020.mkv", f.Host, f.Port)
	req := DownloadRequest{ServerID: "ftp", Path: addr, Title: "Film", Year: 2020}
	folder := DownloadRequest{ServerID: "nfs", Path: "/Show", Title: "Show", Folder: true}
	if _, err := dt.d.add([]DownloadRequest{req, folder}); err != nil {
		t.Fatal(err)
	}
	it := waitState(t, dt.d, dlID("ftp", addr), "done")
	if got, _ := os.ReadFile(it.LocalPath); !bytes.Equal(got, film) {
		t.Fatal("film content differs")
	}
	if got, _ := os.ReadFile(filepath.Join(filepath.Dir(it.LocalPath), "Film 2020.zh.srt")); !bytes.Equal(got, sub) {
		t.Fatal("subtitle not downloaded next to the film")
	}
	var folderID string
	for _, x := range dt.d.state().Items {
		if x.ServerID == "nfs" {
			folderID = x.ID
		}
	}
	fi := waitState(t, dt.d, folderID, "done")
	if fi.Bytes != int64(len(film)) {
		t.Fatalf("folder bytes %d, want %d", fi.Bytes, len(film))
	}
	noPartials(t, dt.dir)
}

// A stopped SFTP transfer resumes from the partial file, and a partial of
// another version of the file starts over.
func TestDownloadRemoteResume(t *testing.T) {
	data := randBytes(3 << 20)
	s := rfstest.StartSFTP(t, "alice", "pw", nil, rfstest.Files{"/m/big.mkv": data})
	srv := store.MountServer{ID: "sftp", Protocol: "SFTP", Host: s.Host, Port: s.Port, Username: "alice", Password: "pw", HostKey: s.Fingerprint}
	dt := newDLTest(t, srv)
	t.Cleanup(func() { stopDownloads(t, dt.d) })
	src := dlFile{Addr: fmt.Sprintf("sftp://%s:%d/m/big.mkv", s.Host, s.Port), Size: int64(len(data))}
	partial := filepath.Join(t.TempDir(), "big.mkv"+dlPartSuffix)

	errStop := errors.New("stop")
	_, err := dt.d.fetch(context.Background(), srv, dlEntry{}, src, partial, func(cur, total int64) error {
		if cur >= 1<<20 {
			return errStop
		}
		return nil
	})
	if !errors.Is(err, errStop) {
		t.Fatalf("first run: %v", err)
	}
	have := partialSize(partial)
	if have < 1<<20 || have >= int64(len(data)) {
		t.Fatalf("partial %d bytes", have)
	}
	if tag := readPartialTag(partial); !strings.HasPrefix(tag, fmt.Sprintf("sftp:%d:", len(data))) {
		t.Fatalf("tag %q", tag)
	}

	first := int64(-1)
	n, err := dt.d.fetch(context.Background(), srv, dlEntry{}, src, partial, func(cur, total int64) error {
		if first < 0 {
			first = cur
		}
		return nil
	})
	if err != nil || n != int64(len(data)) || first != have {
		t.Fatalf("resume: %d bytes, from %d (want %d), %v", n, first, have, err)
	}
	if got, _ := os.ReadFile(partial); !bytes.Equal(got, data) {
		t.Fatal("content differs after resuming")
	}

	writePartialTag(partial, "sftp:1:1")
	first = -1
	if _, err := dt.d.fetch(context.Background(), srv, dlEntry{}, src, partial, func(cur, total int64) error {
		if first < 0 {
			first = cur
		}
		return nil
	}); err != nil || first != 0 {
		t.Fatalf("changed file: from %d, %v", first, err)
	}
	if got, _ := os.ReadFile(partial); !bytes.Equal(got, data) {
		t.Fatal("content differs after starting over")
	}
}
