package service

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// resolvePlayable turns what the library and history store — stable
// addresses such as smb://host/share/file or a WebDAV URL — into what mpv
// opens: a URL of this run's local gateway. DisplayPath keeps the stable
// address, for history.
func (a *AppAPI) resolvePlayable(req mpv.PlayRequest) (mpv.PlayRequest, error) {
	if req.DisplayPath == "" {
		req.DisplayPath = req.Path
	}
	// An NFS item of an earlier version: the UNC path of Windows' NFS client.
	if srv, ok := a.serverByID(req.ServerID); ok && srv.Protocol == "NFS" {
		if addr, ok := vfs.NFSFromUNC(srv, req.Path); ok {
			req.Path = addr
		}
	}
	if discReq, handled, err := a.resolveDiscPlayable(req); handled || err != nil {
		return discReq, err
	}
	p := req.Path

	// A gateway URL of an earlier run (old history entries): move it to
	// this run's gateway, and remember the stable form if we can.
	if strings.HasPrefix(p, "http://127.0.0.1:") && strings.Contains(p, "/stream/") {
		if i := strings.Index(p, "/stream/"); i > 0 {
			req.Path = a.gateway.BaseURL + p[i:]
		}
		return req, nil
	}

	srv, ok := a.serverByID(req.ServerID)
	if !ok {
		return req, nil
	}
	switch srv.Protocol {
	case "SMB":
		lower := strings.ToLower(p)
		if !strings.HasPrefix(lower, "smb://") {
			return req, nil
		}
		rest := p[len("smb://"):]
		_, sharePath, found := strings.Cut(rest, "/")
		if !found || sharePath == "" {
			return req, errors.New(i18n.T("svc.err.smbParse", p))
		}
		req.Path = fmt.Sprintf("%s/stream/smb/%s?path=%s", a.gateway.BaseURL, url.PathEscape(srv.ID), url.QueryEscape(sharePath))
	case "WebDAV":
		if u, err := url.Parse(p); err == nil && (u.Scheme == "http" || u.Scheme == "https") && strings.EqualFold(u.Hostname(), vfs.EndpointOf(srv).Host) {
			req.Path = fmt.Sprintf("%s/stream/webdav/%s?target=%s", a.gateway.BaseURL, url.PathEscape(srv.ID), url.QueryEscape(p))
		}
	case "NFS", "SFTP", "FTP":
		if cp, ok := vfs.RemoteConnPath(srv, p); ok {
			req.Path = vfs.RemoteStreamURL(a.gateway.BaseURL, srv, cp)
		}
	case "Jellyfin", "Emby", "Plex":
		// A stream address is signed with the current session: the history
		// keeps it without its token, and an old token may have expired.
		if !store.IsMediaStream(p) {
			return req, nil
		}
		bare := store.StripMediaToken(p)
		u, err := url.Parse(bare)
		if err != nil || !strings.EqualFold(u.Hostname(), vfs.EndpointOf(srv).Host) {
			return req, nil
		}
		param := store.MediaTokenParam(srv.Protocol)
		tok, _, err := vfs.MediaServerToken(srv)
		if err != nil {
			if strings.Contains(p, param+"=") {
				return req, nil // try the address as it was
			}
			return req, err
		}
		q := u.Query()
		q.Set(param, tok)
		u.RawQuery = q.Encode()
		req.Path = u.String()
		req.DisplayPath = bare
	}
	return req, nil
}

// isRemoteFSPath reports whether p is an address of serverID's NFS, SFTP
// or FTP server.
func (a *AppAPI) isRemoteFSPath(serverID, p string) bool {
	srv, ok := a.serverByID(serverID)
	if !ok || !vfs.IsRemoteFS(srv.Protocol) {
		return false
	}
	_, ok = vfs.RemoteConnPath(srv, p)
	return ok
}
