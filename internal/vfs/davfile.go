package vfs

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// ErrDavNotFound is returned by DavGet when the file does not exist yet.
var ErrDavNotFound = errors.New("not found")

// davURL is the URL of name inside the server's folder.
func davURL(srv store.MountServer, name string) string {
	return strings.TrimRight(EndpointOf(srv).BaseURL("WebDAV"), "/") + "/" + name
}

func davDo(srv store.MountServer, method, target string, body []byte) (*http.Response, error) {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, target, r)
	if err != nil {
		return nil, userErr(i18n.T("vfs.err.badAddress"), err)
	}
	davAuth(req, srv)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := clientFor(srv).Do(req)
	if err != nil {
		return nil, Humanize(err, EndpointOf(srv).Port)
	}
	return resp, nil
}

// DavGet reads a small file from a WebDAV folder.
func DavGet(srv store.MountServer, name string) ([]byte, error) {
	resp, err := davDo(srv, http.MethodGet, davURL(srv, name), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrDavNotFound
	}
	if resp.StatusCode >= 400 {
		return nil, httpStatusErr(resp.StatusCode, "WebDAV")
	}
	return io.ReadAll(io.LimitReader(resp.Body, 32<<20))
}

// DavPut writes a small file to a WebDAV folder, creating the folder when
// it does not exist.
func DavPut(srv store.MountServer, name string, data []byte) error {
	put := func() (int, error) {
		resp, err := davDo(srv, http.MethodPut, davURL(srv, name), data)
		if err != nil {
			return 0, err
		}
		resp.Body.Close()
		return resp.StatusCode, nil
	}
	code, err := put()
	if err != nil {
		return err
	}
	if code == http.StatusConflict || code == http.StatusNotFound {
		// The folder is missing: make it (and its parents, and the folders
		// name itself goes through), then try again.
		base := davURL(srv, name)
		base = base[:strings.LastIndex(base, "/")]
		root := EndpointOf(srv)
		root.Path = ""
		prefix := strings.TrimRight(root.BaseURL("WebDAV"), "/")
		acc := prefix
		for _, seg := range strings.Split(strings.TrimPrefix(base, prefix), "/") {
			if seg == "" {
				continue
			}
			acc += "/" + seg
			if resp, err := davDo(srv, "MKCOL", acc+"/", nil); err == nil {
				resp.Body.Close()
			}
		}
		if code, err = put(); err != nil {
			return err
		}
	}
	if code >= 400 {
		return httpStatusErr(code, "WebDAV")
	}
	return nil
}

// DavList names the files directly inside a folder of the WebDAV folder
// (sub "" = the folder itself; segments already escaped). A folder that
// does not exist yet lists nothing.
func DavList(srv store.MountServer, sub string) ([]string, error) {
	target := davURL(srv, sub)
	if !strings.HasSuffix(target, "/") {
		target += "/"
	}
	return davListAt(srv, target)
}

// davListAt names the files directly inside the folder at URL target
// (ending in "/"); a folder that does not exist lists nothing.
func davListAt(srv store.MountServer, target string) ([]string, error) {
	req, err := http.NewRequest("PROPFIND", target, strings.NewReader(propfindBody))
	if err != nil {
		return nil, userErr(i18n.T("vfs.err.badAddress"), err)
	}
	req.Header.Set("Depth", "1")
	req.Header.Set("Content-Type", "application/xml; charset=utf-8")
	davAuth(req, srv)
	resp, err := clientFor(srv).Do(req)
	if err != nil {
		return nil, Humanize(err, EndpointOf(srv).Port)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode >= 400 {
		return nil, httpStatusErr(resp.StatusCode, "WebDAV")
	}
	if resp.StatusCode != 207 {
		return nil, &UserError{Message: i18n.T("vfs.err.notWebdav"), Detail: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, Humanize(err, 0)
	}
	var ms davMultistatus
	if err := xml.Unmarshal(body, &ms); err != nil {
		return nil, userErr(i18n.T("vfs.err.badWebdavData"), err)
	}
	self, _ := url.Parse(target)
	var out []string
	for _, r := range ms.Responses {
		href, err := url.Parse(strings.TrimSpace(r.Href))
		if err != nil {
			continue
		}
		if self != nil && strings.TrimRight(href.Path, "/") == strings.TrimRight(self.Path, "/") {
			continue
		}
		dir := strings.HasSuffix(href.Path, "/")
		for _, ps := range r.Propstat {
			dir = dir || ps.Prop.ResourceType.Collection != nil
		}
		if dir {
			continue
		}
		p := strings.TrimRight(href.Path, "/")
		out = append(out, p[strings.LastIndex(p, "/")+1:])
	}
	return out, nil
}

// DavDelete removes a file from the WebDAV folder (gone already is fine).
func DavDelete(srv store.MountServer, name string) error {
	resp, err := davDo(srv, http.MethodDelete, davURL(srv, name), nil)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 400 && resp.StatusCode != http.StatusNotFound {
		return httpStatusErr(resp.StatusCode, "WebDAV")
	}
	return nil
}
