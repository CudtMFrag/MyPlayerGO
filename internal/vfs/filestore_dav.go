package vfs

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// FileStore on WebDAV: browsing path p is the URL browsing uses
// (webdavURL), each segment escaped. Put sends the temp file with PUT and
// renames it with MOVE (Overwrite: T).

// davItemURL is the URL of the file at browsing path p.
func davItemURL(srv store.MountServer, p string) string {
	return strings.TrimSuffix(webdavURL(srv, p), "/")
}

// davSend sends one request; header pairs are name, value.
func davSend(srv store.MountServer, method, target string, body []byte, header ...string) (int, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, target, r)
	if err != nil {
		return 0, userErr(i18n.T("vfs.err.badAddress"), err)
	}
	davAuth(req, srv)
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	resp, err := clientFor(srv).Do(req)
	if err != nil {
		return 0, Humanize(err, EndpointOf(srv).Port)
	}
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
	resp.Body.Close()
	return resp.StatusCode, nil
}

// davWriteStatus words an HTTP error answer to a write.
func davWriteStatus(code int) error {
	switch code {
	case http.StatusForbidden:
		return &UserError{Message: i18n.T("vfs.err.noWritePermission"), Detail: "HTTP 403"}
	case http.StatusInsufficientStorage:
		return &UserError{Message: i18n.T("vfs.err.diskFull"), Detail: "HTTP 507"}
	}
	return httpStatusErr(code, "WebDAV")
}

// davMkcols makes folder p and its missing parents — from the site's root,
// so the server's own folder is made too when it doesn't exist yet (a
// fresh sync folder); the status of the last MKCOL is returned (201 made,
// 405 there already).
func davMkcols(srv store.MountServer, p string) (int, error) {
	item := davItemURL(srv, p)
	base := item
	if u, err := url.Parse(item); err == nil {
		base = u.Scheme + "://" + u.Host
	}
	code := http.StatusMethodNotAllowed
	acc := base
	for _, seg := range strings.Split(strings.Trim(item[len(base):], "/"), "/") {
		if seg == "" {
			continue
		}
		acc += "/" + seg
		c, err := davSend(srv, "MKCOL", acc+"/", nil)
		if err != nil {
			return 0, err
		}
		code = c
	}
	return code, nil
}

func davMakeFolder(srv store.MountServer, p string) error {
	code, err := davMkcols(srv, p)
	if err != nil {
		return err
	}
	if code == http.StatusCreated {
		return nil
	}
	// 405 is "there already" on most servers; make sure it is a folder.
	ms, err := propfind(srv, webdavURL(srv, p), "0")
	if err == nil {
		for _, r := range ms.Responses {
			for _, ps := range r.Propstat {
				if ps.Prop.ResourceType.Collection != nil {
					return nil
				}
			}
			if strings.HasSuffix(strings.TrimSpace(r.Href), "/") {
				return nil
			}
		}
	}
	if code >= 400 && code != http.StatusMethodNotAllowed {
		return davWriteStatus(code)
	}
	return &UserError{Message: i18n.T("vfs.err.notFolder", p)}
}

func davStoreList(srv store.MountServer, p string) ([]string, error) {
	return davListAt(srv, webdavURL(srv, p))
}

func davStoreGet(srv store.MountServer, p string) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, davItemURL(srv, p), nil)
	if err != nil {
		return nil, userErr(i18n.T("vfs.err.badAddress"), err)
	}
	davAuth(req, srv)
	resp, err := clientFor(srv).Do(req)
	if err != nil {
		return nil, Humanize(err, EndpointOf(srv).Port)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrFileNotFound
	}
	if resp.StatusCode >= 400 {
		return nil, httpStatusErr(resp.StatusCode, "WebDAV")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, fileStoreMax))
	if err != nil {
		return nil, Humanize(err, EndpointOf(srv).Port)
	}
	return b, nil
}

func davStorePut(srv store.MountServer, p string, data []byte) error {
	target := davItemURL(srv, p)
	tmp := davItemURL(srv, storeTempName(p))
	code, err := davSend(srv, http.MethodPut, tmp, data)
	if err != nil {
		return err
	}
	if code == http.StatusConflict || code == http.StatusNotFound {
		// The folder is missing: make it and its parents, then try again.
		if _, err := davMkcols(srv, p[:strings.LastIndex(p, "/")+1]); err != nil {
			return err
		}
		if code, err = davSend(srv, http.MethodPut, tmp, data); err != nil {
			return err
		}
	}
	if code >= 400 {
		return davWriteStatus(code)
	}
	move := func() (int, error) {
		return davSend(srv, "MOVE", tmp, nil, "Destination", target, "Overwrite", "T")
	}
	code, err = move()
	if err == nil && code == http.StatusPreconditionFailed {
		// The server won't move onto an existing file: remove it first.
		if code, err = davSend(srv, http.MethodDelete, target, nil); err == nil && (code < 400 || code == http.StatusNotFound) {
			code, err = move()
		}
	}
	if err == nil && (code == http.StatusMethodNotAllowed || code == http.StatusNotImplemented) {
		// No MOVE on this server: write the file in place.
		_, _ = davSend(srv, http.MethodDelete, tmp, nil)
		if code, err = davSend(srv, http.MethodPut, target, data); err == nil && code < 400 {
			return nil
		}
		if err != nil {
			return err
		}
		return davWriteStatus(code)
	}
	if err != nil || code >= 400 {
		_, _ = davSend(srv, http.MethodDelete, tmp, nil)
		if err != nil {
			return err
		}
		return davWriteStatus(code)
	}
	return nil
}

func davStoreDelete(srv store.MountServer, p string) error {
	code, err := davSend(srv, http.MethodDelete, davItemURL(srv, p), nil)
	if err != nil {
		return err
	}
	if code >= 400 && code != http.StatusNotFound {
		return davWriteStatus(code)
	}
	return nil
}
