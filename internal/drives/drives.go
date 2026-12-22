// Package drives connects cloud drives (网盘). The 网盘 extension brings
// OpenList (https://github.com/OpenListTeam/OpenList, AGPL-3.0), a program of
// its own that knows the drives; this package starts it when a drive is
// asked for, keeps it to this computer, and ends it with the app.
//
// To the rest of the app a drive is a WebDAV server at an address that
// exists nowhere, http://quark-1a2b3c4d5e.drive.invalid/dav/quark-1a2b3c4d5e:
// the same on every computer of an account, whatever port OpenList has
// today. Transport sends what is asked of it to OpenList, with its password.
// The sign-in itself stays in OpenList's own data on this computer.
package drives

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
)

// HostSuffix ends every drive's address (".invalid" is reserved: it never
// resolves, so a request that missed Transport goes nowhere).
const HostSuffix = ".drive.invalid"

// ErrNoProgram: the 网盘 extension isn't installed. ErrSignIn: the drive
// isn't signed in on this computer, or its sign-in has expired.
var (
	ErrNoProgram = errors.New("the cloud drive extension is not installed")
	ErrSignIn    = errors.New("the drive is not signed in")
)

// Kind is a drive the app has a sign-in for.
type Kind struct {
	ID     string
	Driver string // OpenList's name for it
	// LoginURL is the drive's own sign-in page; the session has signed in
	// once a request to CookieURL would carry the cookie Cookie.
	LoginURL  string
	CookieURL string
	Cookie    string
	// Mount fills in what OpenList's driver needs, from that Cookie header.
	Mount func(cookie string) map[string]any
}

// Kinds are the drives offered.
var Kinds = []Kind{
	{
		ID: "quark", Driver: "Quark",
		LoginURL: "https://pan.quark.cn/", CookieURL: "https://drive.quark.cn/", Cookie: "__pus",
		Mount: func(cookie string) map[string]any {
			return map[string]any{"cookie": cookie, "root_folder_id": "0", "order_by": "none", "order_direction": "asc", "use_transcoding_address": false, "only_list_video_file": false}
		},
	},
}

// KindByID finds a kind.
func KindByID(id string) (Kind, bool) {
	for _, k := range Kinds {
		if k.ID == id {
			return k, true
		}
	}
	return Kind{}, false
}

// NewHost makes the address of a drive added now.
func NewHost(kind string) string {
	var b [5]byte
	_, _ = rand.Read(b[:])
	return kind + "-" + hex.EncodeToString(b[:]) + HostSuffix
}

// IsHost says host is a drive's address.
func IsHost(host string) bool { return KindOf(host) != "" }

// KindOf is the kind of a drive's address, "" for any other host.
func KindOf(host string) string {
	name, ok := strings.CutSuffix(strings.ToLower(host), HostSuffix)
	if !ok {
		return ""
	}
	kind, id, ok := strings.Cut(name, "-")
	if !ok || kind == "" || id == "" || strings.ContainsAny(name, "./\\:") {
		return ""
	}
	return kind
}

// mountOf is the drive's folder in OpenList, "/quark-1a2b3c4d5e".
func mountOf(host string) string { return "/" + strings.TrimSuffix(strings.ToLower(host), HostSuffix) }

// DavPath is the WebDAV path of a drive's own folder.
func DavPath(host string) string { return "/dav" + mountOf(host) }
