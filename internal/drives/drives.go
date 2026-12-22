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

// ErrNoProgram: the 网盘 extension isn't installed. ErrOff: it is switched
// off. ErrSignIn: the drive isn't signed in on this computer, or its sign-in
// has expired.
var (
	ErrNoProgram = errors.New("the cloud drive extension is not installed")
	ErrOff       = errors.New("the cloud drive extension is switched off")
	ErrSignIn    = errors.New("the drive is not signed in")
)

// Flow is how a drive is signed in to.
type Flow string

const (
	// FlowCookie: on the drive's own page, whose QR code the app shows; its
	// session's cookies are the sign-in.
	FlowCookie Flow = "cookie"
	// Flow115 and FlowAliyun: a QR code from the drive's sign-in service.
	Flow115    Flow = "115"
	FlowAliyun Flow = "aliyun"
	// FlowDriver: OpenList's driver makes the QR code.
	FlowDriver Flow = "driver"
	// FlowPage: the drive's page asks the user to allow OpenList; the token
	// comes back through OpenList's own service (TokenSite).
	FlowPage Flow = "page"
	// FlowForm: what the driver asks for is typed in.
	FlowForm Flow = "form"
)

// TokenSite is the OpenList team's service that holds the app secrets some
// drives want, and hands out and renews their tokens.
const TokenSite = "https://api.oplist.org"

// Kind is a drive the app has a sign-in of its own for.
type Kind struct {
	ID     string
	Driver string // OpenList's name for it
	Flow   Flow
	// FlowCookie: the drive's sign-in page; the session has signed in once a
	// request to CookieURL would carry the cookie Cookie.
	LoginURL  string
	CookieURL string
	Cookie    string
	// Tab is the page's choice that shows its QR code, when another comes
	// first.
	Tab string
	// FlowPage: the drive's part of TokenSite, and its name for the driver.
	Token, TokenDriver string
	// Addition is what OpenList's driver needs besides the sign-in itself.
	Addition map[string]any
}

func quarkAddition() map[string]any {
	return map[string]any{"root_folder_id": "0", "order_by": "none", "order_direction": "asc", "use_transcoding_address": false, "only_list_video_file": false}
}

// Kinds are the drives with a sign-in of their own.
var Kinds = []Kind{
	{
		ID: "quark", Driver: "Quark", Flow: FlowCookie,
		LoginURL: "https://pan.quark.cn/", CookieURL: "https://drive.quark.cn/", Cookie: "__pus",
		Addition: quarkAddition(),
	},
	{
		ID: "uc", Driver: "UC", Flow: FlowCookie,
		LoginURL: "https://drive.uc.cn/", CookieURL: "https://pc-api.uc.cn/", Cookie: "__pus", Tab: "UC扫码",
		Addition: quarkAddition(),
	},
	{
		ID: "115", Driver: "115 Cloud", Flow: Flow115,
		// The sign-in takes the place of one on the same kind of device: a
		// kind few people use.
		Addition: map[string]any{"qrcode_source": "alipaymini", "root_folder_id": "0", "page_size": 1000, "limit_rate": 2},
	},
	{
		ID: "tianyi", Driver: "189CloudPC", Flow: FlowDriver,
		Addition: map[string]any{"login_type": "qrcode", "root_folder_id": "-11", "type": "personal", "order_by": "filename", "order_direction": "asc", "upload_method": "stream", "upload_thread": "3"},
	},
	{
		ID: "baidu", Driver: "BaiduNetdisk", Flow: FlowPage, Token: "baiduyun", TokenDriver: "baiduyun_go",
		Addition: map[string]any{"root_folder_path": "/", "order_by": "name", "order_direction": "asc", "download_api": "official", "custom_crack_ua": "netdisk", "use_online_api": true, "api_url_address": TokenSite + "/baiduyun/renewapi", "upload_thread": "3", "use_dynamic_upload_api": true, "upload_api": "https://d.pcs.baidu.com"},
	},
	{
		ID: "aliyun", Driver: "AliyundriveOpen", Flow: FlowAliyun,
		Addition: map[string]any{"drive_type": "resource", "root_folder_id": "root", "use_online_api": true, "alipan_type": "default", "api_url_address": TokenSite + "/alicloud/renewapi", "remove_way": "trash", "livp_download_format": "jpeg", "callback_concurrency": 1},
	},
	{
		ID: "pan123", Driver: "123Pan", Flow: FlowForm,
		Addition: map[string]any{"root_folder_id": "0", "UploadThread": 3, "platform": "web"},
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

// notDrives are OpenList's drivers that aren't a cloud drive to sign in to:
// what the app connects to by itself, tools over other drives, shared
// links, and other forms of the kinds above.
var notDrives = map[string]bool{
	"115 Open": true, "123 Open": true, "123PanLink": true, "189Cloud": true, "189CloudTV": true, "Aliyundrive": true, "QuarkOpen": true, "QuarkTV": true, "UCTV": true,
	"AList V3": true, "OpenList": true, "Alias": true, "AutoIndex": true, "Chunk": true, "Crypt": true, "Local": true, "Strm": true, "Template": true, "UrlTree": true, "Virtual": true,
	"Emby": true, "FTP": true, "SFTP": true, "SMB": true, "WebDav": true,
	"BaiduPhoto": true, "GooglePhoto": true, "GitHub API": true, "GitHub Releases": true, "CNB Releases": true, "cloudflare_imgbed": true, "IPFS API": true, "Misskey": true, "NeteaseMusic": true,
	"ThunderExpert": true, "ThunderBrowserExpert": true, "ThunderXExpert": true, "OnedriveAPP": true, "Onedrive Sharelink": true, "Lanzou": true,
}

// Offered says a driver of OpenList is offered under 更多网盘. One that is new
// to the app is.
func Offered(driver string) bool {
	if notDrives[driver] || strings.HasSuffix(driver, "Share") {
		return false
	}
	for _, k := range Kinds {
		if k.Driver == driver {
			return false
		}
	}
	return Slug(driver) != ""
}

// Slug is the kind in the address of a drive the app has no Kind for: the
// driver's name in small letters and digits.
func Slug(driver string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, strings.ToLower(driver))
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
