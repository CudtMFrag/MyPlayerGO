package service

import (
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/winx"
)

// resolveDiscPlayable recognizes Blu-ray BDMV folders and ISO images across
// local drives, SMB shares, WebDAV and NFS/SFTP/FTP, resolving them to full
// interactive menu mode (bd:// + --disc-menu=yes) or direct/EDL main-feature
// playback (handling seamless-branching "肉酱盘" playlists with chapters and
// MPLS stream languages).
func (a *AppAPI) resolveDiscPlayable(req mpv.PlayRequest) (mpv.PlayRequest, bool, error) {
	p := req.Path
	if p == "" {
		return req, false, nil
	}
	lower := strings.ToLower(p)
	wantMenu := req.BlurayMenu || (!req.ForceDirect && req.DiscPlaylist == "" && a.store.Snapshot().Settings.BlurayMenuEnabled)
	// Menus need the 蓝光菜单 extension: without it (or switched off) the
	// disc plays its main feature directly, and the player says why.
	if wantMenu {
		if note := a.discMenuMissing(); note != "" {
			wantMenu, req.BlurayMenu, req.DiscNotice = false, false, note
		}
	}

	// ---- 0. A media server's disc image (Jellyfin, Emby and Plex hand out
	// the original ISO whole, with ranges): menus read the image through the
	// gateway, direct playback the main title's clips inside it. A disc
	// folder can't be read that way (no API lists or reads its files): it
	// plays the server's own stream.
	if srv, ok := a.serverByID(req.ServerID); ok && vfs.IsMediaServer(srv.Protocol) && req.HasBlurayMenu && vfs.OnHTTPServer(srv, p) {
		bare := store.StripMediaToken(p)
		_, closeISO, err := vfs.OpenISODisc(srv, "http", bare)
		if err != nil {
			if req.BlurayMenu {
				return req, true, errors.New(i18n.T("svc.err.msDiscFolder"))
			}
			req.HasBlurayMenu = false
			return req, false, nil
		}
		closeISO()
		if wantMenu && a.mpv.HTTPDiscs() {
			req.DiscDevice = vfs.HTTPImageURL(a.gateway.BaseURL, srv.ID, bare)
			req.BlurayMenu = true
			return req, true, nil
		}
		if out, done, err := a.playISODirect(req, srv, "http", bare); done {
			if wantMenu && req.BlurayMenu {
				out.DiscNotice = i18n.T("svc.disc.remoteNoMenu")
			}
			return out, true, err
		}
		req.HasBlurayMenu = false
		return req, false, nil
	}

	// ---- 1. ISO image ----
	if strings.HasSuffix(lower, ".iso") {
		req.HasBlurayMenu = true
		if strings.HasPrefix(lower, "smb://") {
			srv, ok := a.serverByID(req.ServerID)
			if !ok {
				return req, true, errors.New(i18n.T("svc.err.smbNotFound"))
			}
			// Without the menu, the image's main title plays from its own
			// .m2ts files (read out of the ISO by the gateway): mpv then sees
			// a Dolby Vision profile 7 disc's enhancement layer and pairs it,
			// which libbluray's bd:// doesn't.
			if !wantMenu {
				if _, sharePath, ok := strings.Cut(p[len("smb://"):], "/"); ok {
					if out, done, err := a.playISODirect(req, srv, "smb", sharePath); done {
						return out, true, err
					}
				}
			}
			// Menus: libbluray reads the image over the gateway (any mpv of
			// ours), else through Windows' own SMB client.
			if wantMenu && a.mpv.HTTPDiscs() {
				if _, sharePath, ok := strings.Cut(p[len("smb://"):], "/"); ok {
					req.DiscDevice = fmt.Sprintf("%s/stream/smb/%s?path=%s", a.gateway.BaseURL, url.PathEscape(srv.ID), url.QueryEscape(sharePath))
					req.BlurayMenu = true
					return req, true, nil
				}
			}
			unc, err := smbToUNC(srv, p)
			if err != nil {
				return req, true, err
			}
			req.DiscDevice = unc
			req.BlurayMenu = wantMenu
			return req, true, nil
		}
		if srv, ok := a.serverByID(req.ServerID); ok && vfs.IsRemoteFS(srv.Protocol) {
			if cp, ok := vfs.RemoteConnPath(srv, p); ok {
				if wantMenu && a.mpv.HTTPDiscs() {
					req.DiscDevice = vfs.RemoteStreamURL(a.gateway.BaseURL, srv, cp)
					req.BlurayMenu = true
					return req, true, nil
				}
				// Without menus the main title plays from the image's own
				// clips.
				out, done, err := a.playISODirect(req, srv, "rfs", cp)
				if !done {
					return req, true, errors.New(i18n.T("svc.err.remoteIso"))
				}
				if wantMenu && req.BlurayMenu {
					out.DiscNotice = i18n.T("svc.disc.remoteNoMenu")
				}
				return out, true, err
			}
		}
		if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
			if srv, ok := a.serverByID(req.ServerID); ok && srv.Protocol == "WebDAV" && vfs.OnHTTPServer(srv, p) {
				if wantMenu && a.mpv.HTTPDiscs() {
					req.DiscDevice = fmt.Sprintf("%s/stream/webdav/%s?target=%s", a.gateway.BaseURL, url.PathEscape(srv.ID), url.QueryEscape(p))
					req.BlurayMenu = true
					return req, true, nil
				}
				if out, done, err := a.playISODirect(req, srv, "http", p); done {
					if wantMenu && req.BlurayMenu {
						out.DiscNotice = i18n.T("svc.disc.remoteNoMenu")
					}
					return out, true, err
				}
			}
			if req.BlurayMenu {
				return req, true, errors.New(i18n.T("svc.err.webdavIsoMenu"))
			}
			if req.FromMenu {
				// No direct playback of one playlist from a WebDAV image: the
				// menu goes on playing what it picked.
				return req, true, errors.New(i18n.T("svc.err.discNoTitle"))
			}
			return req, false, nil
		}
		if !wantMenu {
			if out, done, err := a.playISODirect(req, store.MountServer{ID: "local"}, "local", p); done {
				return out, true, err
			}
		}
		req.DiscDevice = p
		req.BlurayMenu = wantMenu
		return req, true, nil
	}

	// ---- 2. SMB BDMV folder ----
	if strings.HasPrefix(lower, "smb://") {
		srv, ok := a.serverByID(req.ServerID)
		if !ok || srv.Protocol != "SMB" {
			return req, false, nil
		}
		rest := p[len("smb://"):]
		_, sharePath, found := strings.Cut(rest, "/")
		if !found || sharePath == "" {
			return req, false, nil
		}
		sharePath = trimBDMVLeaf(sharePath)
		looksBDMV := req.HasBlurayMenu || req.BlurayMenu || req.DiscPlaylist != "" ||
			strings.HasSuffix(lower, "/bdmv") || strings.HasSuffix(lower, "/index.bdmv") || mayBeDiscFolder(p)
		if !looksBDMV {
			return req, false, nil
		}
		discFS := vfs.SMBDiscFS{Srv: srv, SharePath: sharePath}
		info, err := vfs.ReadDiscCached("smb|"+srv.ID+"|"+sharePath, discFS)
		if err != nil {
			// If the caller explicitly asked for a disc/menu, surface the error.
			if req.BlurayMenu || req.DiscPlaylist != "" {
				return req, true, err
			}
			return req, false, nil
		}
		req.HasBlurayMenu = true
		req.DiscTitles = buildDiscTitleItems(info)
		if wantMenu && a.mpv.HTTPDiscs() {
			req.BlurayMenu = true
			req.DiscDevice = a.gateway.RegisterDisc(srv, "smb://"+vfs.EndpointOf(srv).Host+"/"+sharePath)
			return req, true, nil
		}
		if wantMenu {
			unc, err := smbToUNC(srv, "smb://"+vfs.EndpointOf(srv).Host+"/"+sharePath)
			if err != nil {
				if req.BlurayMenu {
					return req, true, err
				}
				// Default setting asked for menu, but UNC failed: fall back cleanly to direct play.
			} else if _, statErr := os.Stat(filepath.Join(unc, "BDMV", "index.bdmv")); statErr == nil {
				req.BlurayMenu = true
				req.DiscDevice = unc
				return req, true, nil
			} else if req.BlurayMenu {
				return req, true, errors.New(i18n.T("svc.err.smbMenuAccess", statErr))
			}
		}
		clipURL := func(clip string) string {
			relClip := strings.TrimRight(sharePath, "/") + "/BDMV/STREAM/" + clip + ".m2ts"
			return fmt.Sprintf("%s/stream/smb/%s?dovi=1&path=%s", a.gateway.BaseURL, url.PathEscape(srv.ID), url.QueryEscape(relClip))
		}
		out, err := applyDirectDisc(req, info, clipURL)
		return out, true, err
	}

	// ---- 2b. NFS / SFTP / FTP BDMV folder (direct play: no menus) ----
	if srv, ok := a.serverByID(req.ServerID); ok && vfs.IsRemoteFS(srv.Protocol) && strings.Contains(p, "://") {
		cp, ok := vfs.RemoteConnPath(srv, p)
		if !ok {
			return req, false, nil
		}
		looksBDMV := req.HasBlurayMenu || req.BlurayMenu || req.DiscPlaylist != "" ||
			strings.HasSuffix(lower, "/bdmv") || strings.HasSuffix(lower, "/index.bdmv") || mayBeDiscFolder(p)
		if !looksBDMV {
			return req, false, nil
		}
		cp = "/" + trimBDMVLeaf(cp)
		info, err := vfs.ReadDiscCached("rfs|"+srv.ID+"|"+cp, vfs.RFSDiscFS{Srv: srv, Dir: cp})
		if err != nil {
			if req.BlurayMenu || req.DiscPlaylist != "" {
				return req, true, err
			}
			return req, false, nil
		}
		req.HasBlurayMenu = a.mpv.HTTPDiscs()
		req.DiscTitles = buildDiscTitleItems(info)
		if wantMenu && req.HasBlurayMenu {
			req.BlurayMenu = true
			req.DiscDevice = a.gateway.RegisterDisc(srv, vfs.RemoteAddress(srv, cp))
			return req, true, nil
		}
		if req.BlurayMenu {
			req.DiscNotice = i18n.T("svc.disc.remoteNoMenu")
		}
		clipURL := func(clip string) string {
			return vfs.RemoteStreamURL(a.gateway.BaseURL, srv, strings.TrimRight(cp, "/")+"/BDMV/STREAM/"+clip+".m2ts") + "&dovi=1"
		}
		out, err := applyDirectDisc(req, info, clipURL)
		return out, true, err
	}

	// ---- 3. WebDAV BDMV folder ----
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		srv, ok := a.serverByID(req.ServerID)
		if !ok || srv.Protocol != "WebDAV" || !vfs.OnHTTPServer(srv, p) {
			return req, false, nil
		}
		looksBDMV := req.HasBlurayMenu || req.BlurayMenu || req.DiscPlaylist != "" ||
			strings.HasSuffix(lower, "/bdmv") || strings.HasSuffix(lower, "/index.bdmv") || mayBeDiscFolder(p)
		if !looksBDMV {
			return req, false, nil
		}
		discURL := trimBDMVLeafURL(p)
		discFS := vfs.DAVDiscFS{Srv: srv, Base: discURL}
		info, err := vfs.ReadDiscCached("dav|"+srv.ID+"|"+discURL, discFS)
		if err != nil {
			if req.BlurayMenu || req.DiscPlaylist != "" {
				return req, true, err
			}
			return req, false, nil
		}
		req.HasBlurayMenu = a.mpv.HTTPDiscs()
		req.DiscTitles = buildDiscTitleItems(info)
		if wantMenu && req.HasBlurayMenu {
			req.BlurayMenu = true
			req.DiscDevice = a.gateway.RegisterDisc(srv, discURL)
			return req, true, nil
		}
		if req.BlurayMenu {
			return req, true, errors.New(i18n.T("svc.err.webdavDiscMenu"))
		}
		clipURL := func(clip string) string {
			target := strings.TrimRight(discURL, "/") + "/BDMV/STREAM/" + clip + ".m2ts"
			return fmt.Sprintf("%s/stream/webdav/%s?target=%s", a.gateway.BaseURL, url.PathEscape(srv.ID), url.QueryEscape(target))
		}
		out, err := applyDirectDisc(req, info, clipURL)
		return out, true, err
	}

	// ---- 4. Local / UNC / NFS BDMV folder ----
	root := localBDMVRoot(p)
	if root == "" {
		return req, false, nil
	}
	if !req.LocalCopy {
		req.DisplayPath = root // a downloaded disc keeps its original address
	}
	discFS := vfs.LocalDiscFS{Root: root}
	info, err := vfs.ReadDiscCached("local|"+root, discFS)
	if err != nil {
		if wantMenu {
			req.BlurayMenu = true
			req.DiscDevice = root
			req.HasBlurayMenu = true
			return req, true, nil
		}
		return req, true, err
	}
	req.HasBlurayMenu = true
	req.DiscTitles = buildDiscTitleItems(info)
	if wantMenu {
		req.BlurayMenu = true
		req.DiscDevice = root
		return req, true, nil
	}
	clipURL := func(clip string) string {
		return vfs.LocalClipURL(a.gateway.BaseURL, filepath.Join(root, "BDMV", "STREAM", clip+".m2ts"))
	}
	out, err := applyDirectDisc(req, info, clipURL)
	return out, true, err
}

// mayBeDiscFolder: an address that names no media file can only be a
// folder, and a folder that plays is a disc (one recorded in the history
// or handed in by the AI API, which don't say so).
func mayBeDiscFolder(p string) bool {
	if strings.Contains(p, "?") {
		return false // a stream address
	}
	return !vfs.IsMediaFile(strings.TrimRight(p, `/\`))
}

// playISODirect plays an ISO's main title (or req.DiscPlaylist) from the
// .m2ts files inside it. done is false when the image can't be read that
// way (not UDF, no BDMV): the caller falls back to libbluray.
func (a *AppAPI) playISODirect(req mpv.PlayRequest, srv store.MountServer, src, isoPath string) (mpv.PlayRequest, bool, error) {
	key := "iso|" + src + "|" + srv.ID + "|" + isoPath
	u, closeISO, err := vfs.OpenISODisc(srv, src, isoPath)
	if err != nil {
		return req, false, nil
	}
	defer closeISO()
	info, err := vfs.ReadDiscCached(key, vfs.ISODiscFS{U: u})
	if err != nil || info.Main() == nil {
		return req, false, nil
	}
	req.DiscTitles = buildDiscTitleItems(info)
	clipURL := func(clip string) string {
		return vfs.ISOStreamURL(a.gateway.BaseURL, src, srv.ID, isoPath, "BDMV/STREAM/"+clip+".m2ts")
	}
	out, err := applyDirectDisc(req, info, clipURL)
	out.HasBlurayMenu = true
	return out, true, err
}

func applyDirectDisc(req mpv.PlayRequest, info *vfs.DiscInfo, clipURL func(clip string) string) (mpv.PlayRequest, error) {
	t := info.Title(req.DiscPlaylist)
	if t == nil && req.FromMenu && req.DiscPlaylist != "" {
		// The title the menu started isn't among those direct playback
		// knows (a short extra): the menu plays it, not the main feature.
		return req, errors.New(i18n.T("svc.err.discNoTitle"))
	}
	if t == nil {
		t = info.Main()
	}
	if t == nil || len(t.Clips) == 0 {
		return req, errors.New(i18n.T("svc.err.discNoTitle"))
	}
	req.BlurayMenu = false
	req.ForceDirect = true
	req.DiscPlaylist = t.Playlist
	req.Path = vfs.DiscTarget(t, clipURL)
	req.DiscStreams = toDiscStreamMetas(t.Streams)
	if len(t.Chapters) > 0 {
		if f, err := writeChaptersTemp(vfs.DiscChapters(t)); err == nil {
			req.ChaptersFile = f
		}
	}
	return req, nil
}

func writeChaptersTemp(content string) (string, error) {
	dir := filepath.Join(os.TempDir(), "myplayergo-chapters")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, "bd-*.ffmetadata")
	if err != nil {
		return "", err
	}
	name := f.Name()
	_, werr := f.WriteString(content)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(name)
		if werr != nil {
			return "", werr
		}
		return "", cerr
	}
	return name, nil
}

func toDiscStreamMetas(in []vfs.DiscStream) []mpv.DiscStreamMeta {
	if len(in) == 0 {
		return nil
	}
	out := make([]mpv.DiscStreamMeta, 0, len(in))
	for _, s := range in {
		out = append(out, mpv.DiscStreamMeta{
			PID:      s.PID,
			Kind:     s.Kind,
			Codec:    s.Codec,
			Lang:     s.Lang,
			Channels: s.Channels,
		})
	}
	return out
}

func buildDiscTitleItems(info *vfs.DiscInfo) []mpv.DiscTitleItem {
	if info == nil || len(info.Titles) == 0 {
		return nil
	}
	mainDur := info.Titles[0].Duration
	out := make([]mpv.DiscTitleItem, 0, len(info.Titles))
	extraIdx := 0
	for i, t := range info.Titles {
		label := i18n.T("disc.mainFeature")
		if i > 0 {
			if mainDur > 0 && t.Duration >= mainDur*0.85 {
				label = i18n.T("disc.altVersion", t.Playlist)
			} else {
				extraIdx++
				label = i18n.T("disc.extra", extraIdx)
			}
		}
		out = append(out, mpv.DiscTitleItem{
			Playlist: t.Playlist,
			Label:    label,
			Duration: t.Duration,
			Chapters: len(t.Chapters),
			Clips:    len(t.Clips),
			Main:     t.Main,
		})
	}
	return out
}

func localBDMVRoot(p string) string {
	clean := filepath.Clean(p)
	if _, err := os.Stat(filepath.Join(clean, "BDMV", "index.bdmv")); err == nil {
		return clean
	}
	if strings.EqualFold(filepath.Base(clean), "BDMV") {
		parent := filepath.Dir(clean)
		if _, err := os.Stat(filepath.Join(parent, "BDMV", "index.bdmv")); err == nil {
			return parent
		}
	}
	if strings.EqualFold(filepath.Base(clean), "index.bdmv") {
		parent := filepath.Dir(filepath.Dir(clean))
		if _, err := os.Stat(filepath.Join(parent, "BDMV", "index.bdmv")); err == nil {
			return parent
		}
	}
	return ""
}

func trimBDMVLeaf(sharePath string) string {
	s := strings.Trim(strings.ReplaceAll(sharePath, "\\", "/"), "/")
	lower := strings.ToLower(s)
	if strings.HasSuffix(lower, "/bdmv/index.bdmv") {
		return s[:len(s)-len("/bdmv/index.bdmv")]
	}
	if strings.HasSuffix(lower, "/bdmv") {
		return s[:len(s)-len("/bdmv")]
	}
	return s
}

func trimBDMVLeafURL(u string) string {
	s := strings.TrimRight(u, "/")
	lower := strings.ToLower(s)
	if strings.HasSuffix(lower, "/bdmv/index.bdmv") {
		return s[:len(s)-len("/bdmv/index.bdmv")]
	}
	if strings.HasSuffix(lower, "/bdmv") {
		return s[:len(s)-len("/bdmv")]
	}
	return s
}

func smbToUNC(srv store.MountServer, smbURL string) (string, error) {
	rest := smbURL[len("smb://"):]
	_, sharePath, ok := strings.Cut(rest, "/")
	if !ok || sharePath == "" {
		return "", errors.New(i18n.T("svc.err.smbPathParse", smbURL))
	}
	sharePath = strings.Trim(strings.ReplaceAll(sharePath, "\\", "/"), "/")
	share, rel, _ := strings.Cut(sharePath, "/")
	if share == "" {
		return "", errors.New(i18n.T("svc.err.smbShareMissing", smbURL))
	}
	host := vfs.EndpointOf(srv).Host
	if err := winx.ConnectSMBShare(host, share, srv.Username, srv.Password); err != nil {
		return "", errors.New(i18n.T("svc.err.smbConnect", err))
	}
	unc := `\\` + host + `\` + share
	if rel != "" {
		unc += `\` + strings.ReplaceAll(rel, "/", `\`)
	}
	return unc, nil
}

// discMenuMissing is why disc menus can't open ("" when they can): the
// 蓝光菜单 extension isn't installed, or is switched off.
func (a *AppAPI) discMenuMissing() string {
	for _, e := range a.store.Snapshot().Extensions {
		if e.ID != extBDJ {
			continue
		}
		switch {
		case !a.extInstalled(extBDJ):
			return i18n.T("svc.disc.menuMissing")
		case !e.Enabled:
			return i18n.T("svc.disc.menuOff")
		}
		return ""
	}
	if !a.extInstalled(extBDJ) {
		return i18n.T("svc.disc.menuMissing")
	}
	return ""
}

// BDJRuntimeStatus reports whether the bundled or custom Java + libbluray-j2se
// runtime for Blu-ray menus is ready.
func (a *AppAPI) BDJRuntimeStatus() mpv.BDJStatus {
	return a.mpv.BDJStatus()
}

// MpvDiscNav forwards Blu-ray menu navigation commands and mouse coordinates.
func (a *AppAPI) MpvDiscNav(action string, x, y float64) error {
	return a.mpv.DiscNav(action, x, y)
}

// MpvSwitchDiscMode reloads the currently playing Blu-ray disc in either
// interactive menu mode (menu=true) or direct/EDL mode for a specific playlist.
func (a *AppAPI) MpvSwitchDiscMode(menu bool, playlist string) (mpv.LiveSnapshot, error) {
	cur := a.mpv.CurrentRequest()
	src := cur.DisplayPath
	if src == "" {
		src = cur.Path
	}
	if src == "" {
		return mpv.LiveSnapshot{}, errors.New(i18n.T("svc.err.noDiscPlaying"))
	}
	next := mpv.PlayRequest{
		Path:          src,
		DisplayPath:   src,
		Title:         cur.Title,
		ServerID:      cur.ServerID,
		MediaID:       cur.MediaID,
		StartSec:      0,
		HasBlurayMenu: true,
		LogoURL:       cur.LogoURL,
		BlurayMenu:    menu,
		ForceDirect:   !menu,
		DiscPlaylist:  playlist,
		// Back to the menu from the film: its top menu, not the intros.
		MenuTop: menu,
	}
	return a.PlayMedia(next)
}

// discHandoff reopens the disc whose menu just started its feature in
// direct playback of that playlist, at the same moment and with the
// audio the menu chose (see mpv/disc_handoff.go). When the disc can't be
// read directly the menu playback simply goes on.
func (a *AppAPI) discHandoff(playlist string, pos float64, audioPID int) {
	cur := a.mpv.CurrentRequest()
	if !cur.BlurayMenu || !a.mpv.IsRunning() {
		return // closed meanwhile
	}
	src := cur.DisplayPath
	if src == "" {
		src = cur.Path
	}
	next := mpv.PlayRequest{
		Path:           src,
		DisplayPath:    src,
		Title:          cur.Title,
		ServerID:       cur.ServerID,
		MediaID:        cur.MediaID,
		StartSec:       pos,
		HasBlurayMenu:  true,
		LogoURL:        cur.LogoURL,
		ForceDirect:    true,
		DiscPlaylist:   playlist,
		FromMenu:       true,
		PreferAudioPID: audioPID,
	}
	if _, err := a.PlayMedia(next); err != nil {
		log.Printf("disc handoff to %s failed: %v", playlist, err)
		a.mpv.HandoffFailed()
	}
}
