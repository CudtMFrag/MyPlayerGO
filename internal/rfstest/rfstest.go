// Package rfstest runs small NFS, SFTP and FTP servers on loopback for
// tests of the remote file layer. Only tests import it.
package rfstest

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"io"
	"net"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-git/go-billy/v5"
	"github.com/pkg/sftp"
	nfs "github.com/willscott/go-nfs"
	nfshelper "github.com/willscott/go-nfs/helpers"
	nfsmemfs "github.com/willscott/go-nfs/helpers/memfs"
	"golang.org/x/crypto/ssh"
)

// Files maps absolute slash paths to contents; folders are implied.
type Files map[string][]byte

// conns tracks a server's connections so a test can drop them all.
type conns struct {
	mu sync.Mutex
	cs []net.Conn
}

func (c *conns) add(n net.Conn) {
	c.mu.Lock()
	c.cs = append(c.cs, n)
	c.mu.Unlock()
}

// Drop closes every connection open to the server (it keeps listening).
func (c *conns) Drop() {
	c.mu.Lock()
	for _, n := range c.cs {
		_ = n.Close()
	}
	c.cs = nil
	c.mu.Unlock()
}

func hostPort(t testing.TB, ln net.Listener) (string, int) {
	t.Helper()
	h, p, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	n, _ := strconv.Atoi(p)
	return h, n
}

/* ---------- SFTP ---------- */

// SFTP is an SSH server with an in-memory SFTP file system.
type SFTP struct {
	conns
	Host        string
	Port        int
	Fingerprint string // the host key, SHA256:…
	ln          net.Listener
}

// StartSFTP serves files to user with password pass, or with the private
// key whose public half is authorized (nil: none).
func StartSFTP(t testing.TB, user, pass string, authorized ssh.PublicKey, files Files) *SFTP {
	t.Helper()
	_, priv, _ := ed25519.GenerateKey(rand.Reader)
	hostKey, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &ssh.ServerConfig{
		PasswordCallback: func(m ssh.ConnMetadata, p []byte) (*ssh.Permissions, error) {
			if m.User() == user && string(p) == pass && pass != "" {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		},
		PublicKeyCallback: func(m ssh.ConnMetadata, k ssh.PublicKey) (*ssh.Permissions, error) {
			if authorized != nil && m.User() == user && string(k.Marshal()) == string(authorized.Marshal()) {
				return nil, nil
			}
			return nil, fmt.Errorf("denied")
		},
	}
	cfg.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &SFTP{ln: ln, Fingerprint: ssh.FingerprintSHA256(hostKey.PublicKey())}
	s.Host, s.Port = hostPort(t, ln)
	handlers := sftp.InMemHandler()
	handlers.FileGet = plainGet{handlers.FileGet}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.add(c)
			go s.serve(c, cfg, handlers)
		}
	}()
	t.Cleanup(func() { _ = ln.Close(); s.Drop() })

	// Fill the file system through a client.
	cc, err := ssh.Dial("tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)), &ssh.ClientConfig{
		User: user, Auth: []ssh.AuthMethod{ssh.Password(pass)}, HostKeyCallback: ssh.InsecureIgnoreHostKey(),
	})
	if err != nil {
		t.Fatal(err)
	}
	sc, err := sftp.NewClient(cc)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range sortedKeys(files) {
		_ = sc.MkdirAll(path.Dir(p))
		f, err := sc.Create(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(files[p]); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
	_ = sc.Close()
	_ = cc.Close()
	return s
}

func (s *SFTP) serve(c net.Conn, cfg *ssh.ServerConfig, h sftp.Handlers) {
	_, chans, reqs, err := ssh.NewServerConn(c, cfg)
	if err != nil {
		_ = c.Close()
		return
	}
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "no")
			continue
		}
		ch, in, err := nc.Accept()
		if err != nil {
			continue
		}
		go func() {
			for req := range in {
				ok := req.Type == "subsystem" && len(req.Payload) >= 4 && string(req.Payload[4:]) == "sftp"
				_ = req.Reply(ok, nil)
				if ok {
					go func() {
						srv := sftp.NewRequestServer(ch, h)
						_ = srv.Serve()
						_ = srv.Close()
					}()
				}
			}
		}()
	}
}

func sortedKeys(f Files) []string {
	out := make([]string, 0, len(f))
	for k := range f {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

/* ---------- NFS ---------- */

// NFS is an NFSv3 server (MOUNT on the same port) for one export.
type NFS struct {
	conns
	Host string
	Port int
}

type exportOnly struct {
	nfs.Handler
	export string
}

func (h exportOnly) Mount(ctx context.Context, c net.Conn, req nfs.MountRequest) (nfs.MountStatus, billy.Filesystem, []nfs.AuthFlavor) {
	st, fsys, auths := h.Handler.Mount(ctx, c, req)
	if string(req.Dirpath) != h.export {
		st = nfs.MountStatusErrNoEnt // go-nfs still wants the file system here
	}
	return st, fsys, auths
}

type trackedListener struct {
	net.Listener
	c *conns
}

func (l trackedListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err == nil {
		l.c.add(c)
	}
	return c, err
}

// StartNFS serves files (paths below the export's root) as export.
func StartNFS(t testing.TB, export string, files Files) *NFS {
	t.Helper()
	mem := nfsmemfs.New() // keeps modification times (go-billy's memfs reports the current time)
	for _, p := range sortedKeys(files) {
		_ = mem.MkdirAll(path.Dir(strings.TrimPrefix(p, "/")), 0o755)
		f, err := mem.Create(strings.TrimPrefix(p, "/"))
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write(files[p])
		_ = f.Close()
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &NFS{}
	s.Host, s.Port = hostPort(t, ln)
	h := nfshelper.NewCachingHandler(exportOnly{nfshelper.NewNullAuthHandler(mem), export}, 4096)
	go func() { _ = nfs.Serve(trackedListener{ln, &s.conns}, h) }()
	t.Cleanup(func() { _ = ln.Close(); s.Drop() })
	return s
}

/* ---------- FTP ---------- */

// FTP is a minimal FTP server (MLSD, SIZE, MDTM, REST, RETR, EPSV/PASV).
type FTP struct {
	conns
	Host string
	Port int

	user, pass string
	files      Files
	mod        time.Time

	mu    sync.Mutex
	retrs []int64 // the offset of every RETR
}

// StartFTP serves files to user/pass (user "" = anonymous only).
func StartFTP(t testing.TB, user, pass string, files Files) *FTP {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &FTP{user: user, pass: pass, files: files, mod: time.Date(2024, 1, 2, 3, 4, 5, 0, time.UTC)}
	s.Host, s.Port = hostPort(t, ln)
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.add(c)
			go s.serve(c)
		}
	}()
	t.Cleanup(func() { _ = ln.Close(); s.Drop() })
	return s
}

// Retrs is the offset of every transfer started so far.
func (s *FTP) Retrs() []int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]int64(nil), s.retrs...)
}

func (s *FTP) isDir(p string) bool {
	p = path.Clean("/" + p)
	if p == "/" {
		return true
	}
	for k := range s.files {
		if strings.HasPrefix(k, p+"/") {
			return true
		}
	}
	return false
}

func (s *FTP) serve(c net.Conn) {
	defer c.Close()
	r := bufio.NewReader(c)
	reply := func(format string, a ...any) { _, _ = fmt.Fprintf(c, format+"\r\n", a...) }
	reply("220 ready")
	var (
		data   net.Listener
		rest   int64
		user   string
		logged bool
	)
	accept := func() net.Conn {
		if data == nil {
			return nil
		}
		_ = data.(*net.TCPListener).SetDeadline(time.Now().Add(5 * time.Second))
		dc, err := data.Accept()
		_ = data.Close()
		data = nil
		if err != nil {
			return nil
		}
		s.add(dc)
		return dc
	}
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimRight(line, "\r\n")
		cmd, arg, _ := strings.Cut(line, " ")
		cmd = strings.ToUpper(cmd)
		if !logged && cmd != "USER" && cmd != "PASS" && cmd != "QUIT" && cmd != "FEAT" {
			reply("530 log in first")
			continue
		}
		switch cmd {
		case "USER":
			user = arg
			reply("331 password please")
		case "PASS":
			if (s.user == "" && user == "anonymous") || (user == s.user && arg == s.pass) {
				logged = true
				reply("230 logged in")
			} else {
				reply("530 login incorrect")
			}
		case "FEAT":
			reply("211-Features:\r\n MLST type*;size*;modify*;\r\n SIZE\r\n MDTM\r\n REST STREAM\r\n UTF8\r\n EPSV\r\n211 End")
		case "TYPE", "OPTS", "NOOP":
			reply("200 ok")
		case "PWD":
			reply(`257 "/"`)
		case "CWD":
			if s.isDir(arg) {
				reply("250 ok")
			} else {
				reply("550 no such folder")
			}
		case "EPSV", "PASV":
			ln, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				reply("425 can't open")
				continue
			}
			data = ln
			port := ln.Addr().(*net.TCPAddr).Port
			if cmd == "EPSV" {
				reply("229 Entering Extended Passive Mode (|||%d|)", port)
			} else {
				reply("227 Entering Passive Mode (127,0,0,1,%d,%d)", port/256, port%256)
			}
		case "MLSD":
			p := path.Clean("/" + arg)
			if !s.isDir(p) {
				reply("550 not a folder")
				continue
			}
			reply("150 listing")
			dc := accept()
			if dc == nil {
				reply("425 no data connection")
				continue
			}
			seen := map[string]bool{}
			for _, k := range sortedKeys(s.files) {
				rel, ok := strings.CutPrefix(k, strings.TrimSuffix(p, "/")+"/")
				if !ok {
					continue
				}
				name, _, isDir := strings.Cut(rel, "/")
				if seen[name] {
					continue
				}
				seen[name] = true
				stamp := s.mod.Format("20060102150405")
				if isDir {
					fmt.Fprintf(dc, "type=dir;modify=%s; %s\r\n", stamp, name)
				} else {
					fmt.Fprintf(dc, "type=file;size=%d;modify=%s; %s\r\n", len(s.files[k]), stamp, name)
				}
			}
			_ = dc.Close()
			reply("226 done")
		case "SIZE":
			if b, ok := s.files[path.Clean("/"+arg)]; ok {
				reply("213 %d", len(b))
			} else {
				reply("550 not a file")
			}
		case "MDTM":
			if _, ok := s.files[path.Clean("/"+arg)]; ok {
				reply("213 %s", s.mod.Format("20060102150405"))
			} else {
				reply("550 not a file")
			}
		case "REST":
			rest, _ = strconv.ParseInt(arg, 10, 64)
			reply("350 restarting at %d", rest)
		case "RETR":
			b, ok := s.files[path.Clean("/"+arg)]
			if !ok {
				reply("550 no such file")
				rest = 0
				continue
			}
			s.mu.Lock()
			s.retrs = append(s.retrs, rest)
			s.mu.Unlock()
			reply("150 sending")
			dc := accept()
			if dc == nil {
				reply("425 no data connection")
				continue
			}
			from := min(rest, int64(len(b)))
			rest = 0
			_, werr := io.Copy(dc, strings.NewReader(string(b[from:])))
			_ = dc.Close()
			if werr != nil {
				reply("426 transfer aborted")
			} else {
				reply("226 done")
			}
		case "QUIT":
			reply("221 bye")
			return
		default:
			reply("502 not implemented")
		}
	}
}

// plainGet hides the in-memory files' TransferError: a read cut short by
// a dropped connection would otherwise fail the file for good.
type plainGet struct{ sftp.FileReader }

type plainReaderAt struct{ io.ReaderAt }

func (g plainGet) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	ra, err := g.FileReader.Fileread(r)
	if err != nil {
		return nil, err
	}
	return plainReaderAt{ra}, nil
}
