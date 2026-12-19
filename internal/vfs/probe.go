package vfs

import (
	"os"
	"strings"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// TestResult is what "测试连接" shows.
type TestResult struct {
	OK         bool     `json:"ok"`
	LatencyMs  int      `json:"latencyMs"`
	Message    string   `json:"message"`
	Detail     string   `json:"detail,omitempty"`
	Shares     []string `json:"shares,omitempty"`
	ServerName string   `json:"serverName,omitempty"`
	Version    string   `json:"version,omitempty"`
	// HostKey is an SFTP server's host key fingerprint, for the editor to remember.
	HostKey string `json:"hostKey,omitempty"`
}

func failed(start time.Time, err error, port int) TestResult {
	ue := Humanize(err, port)
	return TestResult{OK: false, LatencyMs: int(time.Since(start).Milliseconds()), Message: ue.Message, Detail: ue.Detail}
}

// TestServer checks that a server answers and accepts its credentials.
func TestServer(srv store.MountServer) TestResult {
	srv = NormalizeServer(srv)
	start := time.Now()
	e := EndpointOf(srv)
	if e.Host == "" && srv.Protocol != "本地" {
		return TestResult{Message: i18n.T("vfs.err.hostRequired")}
	}
	switch srv.Protocol {
	case "SMB":
		// Fresh session: credentials may have just changed.
		tcp, sess, err := dialSMBSession(srv, 8*time.Second)
		if err != nil {
			return failed(start, err, e.Port)
		}
		latency := int(time.Since(start).Milliseconds())
		names, lerr := sess.ListSharenames()
		_ = sess.Logoff()
		_ = tcp.Close()
		shares := []string{}
		for _, n := range names {
			if !strings.HasSuffix(n, "$") {
				shares = append(shares, n)
			}
		}
		naturalSortStrings(shares)
		share, _ := smbLocate(srv, "/")
		if share != "" {
			if err := checkSMBShare(srv, share); err != nil {
				r := failed(start, err, e.Port)
				r.Shares = shares
				return r
			}
			return TestResult{OK: true, LatencyMs: latency, Message: i18n.T("vfs.probe.smbShareOk", share), Shares: shares}
		}
		if lerr != nil {
			return TestResult{OK: true, LatencyMs: latency, Message: i18n.T("vfs.probe.smbNoList"), Detail: lerr.Error()}
		}
		if len(shares) == 0 {
			return TestResult{OK: true, LatencyMs: latency, Message: i18n.T("vfs.probe.smbNoShares")}
		}
		return TestResult{OK: true, LatencyMs: latency, Message: i18n.T("vfs.probe.smbFoundShares", len(shares)), Shares: shares}

	case "WebDAV":
		if err := checkWebDAV(srv); err != nil {
			return failed(start, err, e.Port)
		}
		return TestResult{OK: true, LatencyMs: int(time.Since(start).Milliseconds()), Message: i18n.T("vfs.probe.connected")}

	case "Jellyfin", "Emby":
		info, err := mbPublicInfo(srv)
		if err != nil {
			return failed(start, err, e.Port)
		}
		latency := int(time.Since(start).Milliseconds())
		product := strings.ToLower(info.ProductName)
		if product != "" && !strings.Contains(product, strings.ToLower(srv.Protocol)) {
			other := "Emby"
			if strings.Contains(product, "jellyfin") {
				other = "Jellyfin"
			}
			return TestResult{LatencyMs: latency, Message: i18n.T("vfs.probe.wrongMsProto", other, other), ServerName: info.ServerName, Version: info.Version}
		}
		if srv.Username == "" && srv.Password == "" {
			return TestResult{OK: true, LatencyMs: latency, Message: i18n.T("vfs.probe.msNeedLogin"), ServerName: info.ServerName, Version: info.Version}
		}
		if _, err := mbAuth(srv, true); err != nil {
			r := failed(start, err, e.Port)
			r.ServerName, r.Version = info.ServerName, info.Version
			return r
		}
		name := info.ServerName
		if name == "" {
			name = srv.Protocol
		}
		return TestResult{OK: true, LatencyMs: latency, Message: i18n.T("vfs.probe.msLoggedIn", name), ServerName: info.ServerName, Version: info.Version}

	case "Plex":
		return testPlex(srv, start)

	case "NFS", "SFTP", "FTP":
		return testRFS(srv, start)

	case "本地":
		root := localRoot(srv)
		if _, err := os.ReadDir(root); err != nil {
			return failed(start, err, 0)
		}
		return TestResult{OK: true, LatencyMs: int(time.Since(start).Milliseconds()), Message: i18n.T("vfs.probe.dirAccessible")}
	}
	return TestResult{Message: i18n.T("vfs.err.unsupportedProto")}
}
