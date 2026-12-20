package vfs

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// HostKeyLearned is called with an SFTP server's host key fingerprint the
// first time the app connects to it (package service saves it on the
// server). Later connections refuse a different key.
var HostKeyLearned func(serverID, fingerprint string)

// sftpConn is one SSH connection with its SFTP session.
type sftpConn struct {
	ssh *ssh.Client
	c   *sftp.Client
}

// sftpSigner reads the server's private key: pasted text, or the path of
// a key file.
func sftpSigner(srv store.MountServer) (ssh.Signer, error) {
	k := strings.TrimSpace(srv.PrivateKey)
	var pem []byte
	if strings.Contains(k, "-----BEGIN") || strings.HasPrefix(k, "PuTTY-User-Key-File") {
		pem = []byte(k)
	} else {
		p := k
		if rest, ok := strings.CutPrefix(p, "~"); ok {
			if home, err := os.UserHomeDir(); err == nil {
				p = filepath.Join(home, rest)
			}
		}
		f, err := os.Open(p)
		if err != nil {
			return nil, &UserError{Message: i18n.T("vfs.err.keyFile"), Detail: err.Error()}
		}
		pem, err = io.ReadAll(io.LimitReader(f, 1<<20))
		_ = f.Close()
		if err != nil {
			return nil, &UserError{Message: i18n.T("vfs.err.keyFile"), Detail: err.Error()}
		}
	}
	if strings.HasPrefix(strings.TrimSpace(string(pem)), "PuTTY-User-Key-File") {
		return nil, &UserError{Message: i18n.T("vfs.err.keyFormat"), Detail: "PuTTY .ppk"}
	}
	var signer ssh.Signer
	var err error
	if srv.KeyPassphrase != "" {
		signer, err = ssh.ParsePrivateKeyWithPassphrase(pem, []byte(srv.KeyPassphrase))
	} else {
		signer, err = ssh.ParsePrivateKey(pem)
	}
	if err != nil {
		var miss *ssh.PassphraseMissingError
		if errors.As(err, &miss) {
			return nil, &UserError{Message: i18n.T("vfs.err.keyPassphrase")}
		}
		if strings.Contains(err.Error(), "decryption password incorrect") {
			return nil, &UserError{Message: i18n.T("vfs.err.keyPassphraseWrong")}
		}
		return nil, &UserError{Message: i18n.T("vfs.err.keyFormat"), Detail: err.Error()}
	}
	return signer, nil
}

// dialSFTP connects and signs in. fingerprint is the server's host key
// (SHA256:…). learn: a first key is passed to HostKeyLearned.
func dialSFTP(srv store.MountServer, timeout time.Duration, learn bool) (*sftpConn, string, error) {
	e := EndpointOf(srv)
	if e.Host == "" {
		return nil, "", &UserError{Message: i18n.T("vfs.err.hostRequired")}
	}
	var auth []ssh.AuthMethod
	if strings.TrimSpace(srv.PrivateKey) != "" {
		signer, err := sftpSigner(srv)
		if err != nil {
			return nil, "", err
		}
		auth = append(auth, ssh.PublicKeys(signer))
	}
	if srv.Password != "" {
		pw := srv.Password
		auth = append(auth, ssh.Password(pw), ssh.KeyboardInteractive(func(_, _ string, qs []string, _ []bool) ([]string, error) {
			out := make([]string, len(qs))
			for i := range out {
				out[i] = pw
			}
			return out, nil
		}))
	}
	var seen string
	var mismatch error
	cfg := &ssh.ClientConfig{
		User: srv.Username,
		Auth: auth,
		HostKeyCallback: func(_ string, _ net.Addr, key ssh.PublicKey) error {
			seen = ssh.FingerprintSHA256(key)
			if want := strings.TrimSpace(srv.HostKey); want != "" && want != seen {
				mismatch = &UserError{Message: i18n.T("vfs.err.hostKeyChanged"), Detail: i18n.T("vfs.err.hostKeyDetail", want, seen)}
				return mismatch
			}
			return nil
		},
		Timeout: timeout,
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var d net.Dialer
	tcp, err := d.DialContext(ctx, "tcp", e.HostPort())
	if err != nil {
		return nil, "", Humanize(err, e.Port)
	}
	_ = tcp.SetDeadline(time.Now().Add(timeout))
	cc, chans, reqs, err := ssh.NewClientConn(tcp, e.HostPort(), cfg)
	if err != nil {
		_ = tcp.Close()
		if mismatch != nil {
			return nil, seen, mismatch
		}
		return nil, seen, err
	}
	client := ssh.NewClient(cc, chans, reqs)
	// The deadline also covers starting the SFTP subsystem: a server that
	// logs in and then never answers there would hang the dial.
	sc, err := sftp.NewClient(client, sftp.UseConcurrentReads(true), sftp.MaxConcurrentRequestsPerFile(16))
	if err != nil {
		_ = client.Close()
		return nil, seen, err
	}
	_ = tcp.SetDeadline(time.Time{})
	if learn && strings.TrimSpace(srv.HostKey) == "" && srv.ID != "" && HostKeyLearned != nil {
		HostKeyLearned(srv.ID, seen)
	}
	return &sftpConn{ssh: client, c: sc}, seen, nil
}

func (s *sftpConn) ReadDir(p string) ([]fs.FileInfo, error) {
	infos, err := s.c.ReadDir(p)
	if err != nil {
		return nil, err
	}
	out := infos[:0]
	for _, fi := range infos {
		if fi.Mode()&fs.ModeSymlink != 0 {
			// Listed as the link itself: use what it points to (a broken link is left out).
			t, err := s.c.Stat(path.Join(p, fi.Name()))
			if err != nil {
				if isRFSTransportErr(err) {
					return nil, err
				}
				continue
			}
			fi = rfsInfo{name: fi.Name(), size: t.Size(), mod: t.ModTime(), dir: t.IsDir()}
		}
		out = append(out, fi)
	}
	return out, nil
}

func (s *sftpConn) Stat(p string) (fs.FileInfo, error) { return s.c.Stat(p) }

func (s *sftpConn) Open(p string) (rfsFile, error) {
	f, err := s.c.Open(p)
	if err != nil {
		return nil, err
	}
	st, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if st.IsDir() {
		_ = f.Close()
		return nil, &fs.PathError{Op: "open", Path: p, Err: errors.New("is a directory")}
	}
	return &sftpFile{f: f, size: st.Size(), mod: st.ModTime()}, nil
}

func (s *sftpConn) Close() error {
	_ = s.c.Close()
	return s.ssh.Close()
}

type sftpFile struct {
	f    *sftp.File
	size int64
	mod  time.Time
}

func (f *sftpFile) ReadAt(p []byte, off int64) (int, error) { return f.f.ReadAt(p, off) }
func (f *sftpFile) Size() int64                             { return f.size }
func (f *sftpFile) ModTime() time.Time                      { return f.mod }
func (f *sftpFile) Close() error                            { return f.f.Close() }
