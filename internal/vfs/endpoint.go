package vfs

import (
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/streamua"
)

func init() {
	store.MigrateServer = migrateServer
}

// DefaultPort is the port a protocol uses when the user gives none.
func DefaultPort(protocol, scheme string) int {
	switch protocol {
	case "SMB":
		return 445
	case "NFS":
		return 2049
	case "SFTP":
		return 22
	case "FTP":
		return 21
	case "Jellyfin", "Emby":
		if scheme == "https" {
			return 8920
		}
		return 8096
	case "Plex":
		return 32400
	case "WebDAV":
		if scheme == "http" {
			return 80
		}
		return 443
	}
	return 0
}

func usesHTTP(protocol string) bool {
	return protocol == "WebDAV" || IsMediaServer(protocol)
}

// Endpoint is a server's address split into parts, defaults applied.
type Endpoint struct {
	Scheme string
	Host   string
	Port   int
	Path   string
}

func EndpointOf(srv store.MountServer) Endpoint {
	e := Endpoint{Scheme: srv.Scheme, Host: strings.TrimSpace(srv.Host), Port: srv.Port, Path: strings.TrimSpace(srv.Path)}
	if e.Host == "" && srv.Address != "" {
		tmp := srv
		migrateServer(&tmp)
		e = Endpoint{Scheme: tmp.Scheme, Host: tmp.Host, Port: tmp.Port, Path: tmp.Path}
	}
	if usesHTTP(srv.Protocol) && e.Scheme == "" {
		if srv.Protocol == "WebDAV" {
			e.Scheme = "https"
		} else {
			e.Scheme = "http"
		}
	}
	if e.Port == 0 {
		e.Port = DefaultPort(srv.Protocol, e.Scheme)
	}
	return e
}

// HostPort is host:port, with IPv6 hosts bracketed.
func (e Endpoint) HostPort() string { return net.JoinHostPort(e.Host, strconv.Itoa(e.Port)) }

// BaseURL is scheme://host[:port]/path for HTTP protocols, without a
// trailing slash. Default ports are left out.
func (e Endpoint) BaseURL(protocol string) string {
	host := e.Host
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if e.Port != 0 && e.Port != defaultHTTPPort(e.Scheme) {
		host += ":" + strconv.Itoa(e.Port)
	}
	p := "/" + strings.Trim(strings.ReplaceAll(e.Path, "\\", "/"), "/")
	if p == "/" {
		p = ""
	}
	return e.Scheme + "://" + host + p
}

// OnHTTPServer reports whether target is an address of srv's own HTTP
// server (same scheme, host and port): its login goes nowhere else.
func OnHTTPServer(srv store.MountServer, target string) bool {
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	e := EndpointOf(srv)
	port := defaultHTTPPort(u.Scheme)
	if p := u.Port(); p != "" {
		port, _ = strconv.Atoi(p)
	}
	want := e.Port
	if want == 0 {
		want = defaultHTTPPort(e.Scheme)
	}
	return strings.EqualFold(u.Scheme, e.Scheme) && strings.EqualFold(u.Hostname(), e.Host) && port == want
}

// davAuth adds srv's login to req, only when req goes to srv itself.
func davAuth(req *http.Request, srv store.MountServer) {
	if srv.Username != "" && OnHTTPServer(srv, req.URL.String()) {
		req.SetBasicAuth(srv.Username, srv.Password)
	}
}

func defaultHTTPPort(scheme string) int {
	if scheme == "https" {
		return 443
	}
	return 80
}

// DisplayAddress is the one-line form of the endpoint shown in the UI.
func DisplayAddress(srv store.MountServer) string {
	e := EndpointOf(srv)
	if e.Host == "" {
		return ""
	}
	switch srv.Protocol {
	case "SMB":
		s := "smb://" + e.Host
		if e.Port != 445 {
			s += ":" + strconv.Itoa(e.Port)
		}
		if p := strings.Trim(strings.ReplaceAll(e.Path, "\\", "/"), "/"); p != "" {
			s += "/" + p
		}
		return s
	case "NFS", "SFTP", "FTP":
		return remoteDisplay(srv, e)
	case "本地":
		return e.Path
	default:
		return e.BaseURL(srv.Protocol)
	}
}

// ParseAddress splits an address the user typed or pasted — smb://host/share,
// \\host\share\dir, host/share, http(s)://host:port/path, host:/export —
// into endpoint parts for a protocol.
func ParseAddress(protocol, addr string) (scheme, host string, port int, path string) {
	a := strings.TrimSpace(addr)
	if a == "" {
		return
	}
	switch protocol {
	case "SMB":
		a = strings.TrimPrefix(a, "smb://")
		a = strings.ReplaceAll(a, "\\", "/")
		a = strings.TrimLeft(a, "/")
		hostPart, rest, _ := strings.Cut(a, "/")
		host, port = splitHostPort(hostPart)
		path = strings.Trim(rest, "/")
		return
	case "NFS":
		a = strings.TrimPrefix(a, "nfs://")
		a = strings.ReplaceAll(a, "\\", "/")
		a = strings.TrimLeft(a, "/")
		if h, p, ok := strings.Cut(a, ":/"); ok {
			host, path = h, "/"+p
			return
		}
		hostPart, rest, _ := strings.Cut(a, "/")
		host, port = splitHostPort(hostPart)
		path = "/" + strings.Trim(rest, "/")
		return
	case "SFTP", "FTP":
		return parseRemoteAddress(protocol, a)
	}
	if !strings.Contains(a, "://") {
		def := "http"
		if protocol == "WebDAV" {
			def = "https"
		}
		a = def + "://" + a
	}
	u, err := url.Parse(a)
	if err != nil {
		return
	}
	scheme = strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		scheme = "http"
	}
	host = u.Hostname()
	if p := u.Port(); p != "" {
		port, _ = strconv.Atoi(p)
	}
	path = strings.TrimRight(u.Path, "/")
	return
}

func splitHostPort(s string) (string, int) {
	if h, p, err := net.SplitHostPort(s); err == nil {
		n, _ := strconv.Atoi(p)
		return h, n
	}
	return strings.Trim(s, "[]"), 0
}

// migrateServer fills Scheme/Host/Port/Path from Address for servers saved
// before the fields existed, and refreshes Address from the fields.
func migrateServer(s *store.MountServer) {
	if strings.TrimSpace(s.Host) == "" && strings.TrimSpace(s.Address) != "" {
		s.Scheme, s.Host, s.Port, s.Path = ParseAddress(s.Protocol, s.Address)
	}
	if s.Port == DefaultPort(s.Protocol, s.Scheme) {
		s.Port = 0
	}
	if s.Host != "" {
		s.Address = DisplayAddress(*s)
	}
}

// NormalizeServer tidies a server the UI saved.
func NormalizeServer(s store.MountServer) store.MountServer {
	s.Name = strings.TrimSpace(s.Name)
	s.Remark = strings.TrimSpace(s.Remark)
	s.Host = strings.TrimSpace(s.Host)
	s.Path = strings.TrimSpace(s.Path)
	s.UserAgent = streamua.Clean(s.UserAgent)
	if !usesHTTP(s.Protocol) {
		s.UserAgent = ""
	}
	if s.Protocol == "SMB" {
		s.Path = strings.Trim(strings.ReplaceAll(s.Path, "\\", "/"), "/")
	}
	if IsRemoteFS(s.Protocol) {
		s.Path = strings.Trim(strings.ReplaceAll(s.Path, "\\", "/"), "/")
		if s.Path != "" || s.Protocol == "NFS" {
			s.Path = "/" + s.Path
		}
	}
	if usesHTTP(s.Protocol) && s.Scheme == "" {
		s.Scheme = "http"
		if s.Protocol == "WebDAV" {
			s.Scheme = "https"
		}
	}
	if s.Protocol == "FTP" && strings.EqualFold(s.Scheme, "ftps") {
		s.Scheme = "ftps"
	} else if !usesHTTP(s.Protocol) {
		s.Scheme = ""
	}
	migrateServer(&s)
	if s.Name == "" {
		s.Name = s.Host
	}
	return s
}

func describe(srv store.MountServer) string {
	return fmt.Sprintf("%s %s", srv.Protocol, DisplayAddress(srv))
}
