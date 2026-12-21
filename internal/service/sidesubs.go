package service

import (
	"sort"
	"strings"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// mpv finds a local file's subtitles by itself (--sub-auto), but a file it
// opens through the gateway is a URL with no folder to look in: the app
// lists the folder on the server and hands mpv the subtitles named after
// the video ("film.mkv" → "film.ass", "film.SC.ass", "film.zh.srt").

// sideSubExts are the subtitles loaded with a remote video. VobSub (.idx
// with its .sub) is left out: mpv finds the .sub by renaming the .idx,
// which a gateway address can't follow.
var sideSubExts = map[string]bool{".ass": true, ".ssa": true, ".srt": true, ".vtt": true, ".sup": true}

// sideSubsWait is how long playback waits for the folder listing; a slow
// server plays without its subtitles rather than late.
const sideSubsWait = 2500 * time.Millisecond

// pickSideSubs returns the subtitles of video (its name in the listing),
// sorted by name.
func pickSideSubs(entries []vfs.RemoteFile, video string) []vfs.RemoteFile {
	base := strings.TrimSuffix(video, extOf(video))
	if base == "" {
		return nil
	}
	var out []vfs.RemoteFile
	for _, e := range entries {
		if e.Dir || len(e.Rel) <= len(base) || !strings.EqualFold(e.Rel[:len(base)], base) {
			continue
		}
		rest := e.Rel[len(base):]
		if !strings.HasPrefix(rest, ".") || !sideSubExts[strings.ToLower(extOf(rest))] {
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return out
}

func extOf(name string) string {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		return name[i:]
	}
	return ""
}

// sideSubtitles returns gateway addresses of the subtitles next to the
// remote video req plays (DisplayPath, an address of srv), or nil.
func (a *AppAPI) sideSubtitles(req mpv.PlayRequest) []string {
	if !a.store.Snapshot().Settings.AutoLoadExternalSub || req.Live || req.LocalCopy || req.DiscDevice != "" || req.BlurayMenu {
		return nil
	}
	srv, ok := a.serverByID(req.ServerID)
	if !ok || !sideSubsProtocol(srv) || req.Path == req.DisplayPath || vfs.IsAudioFile(req.DisplayPath) {
		return nil
	}
	dir, name := vfs.ParentAddress(req.DisplayPath)
	if dir == "" || name == "" {
		return nil
	}
	type listing struct {
		entries []vfs.RemoteFile
		err     error
	}
	done := make(chan listing, 1)
	go func() {
		e, err := vfs.ListRemote(srv, dir)
		done <- listing{e, err}
	}()
	var l listing
	select {
	case l = <-done:
	case <-time.After(sideSubsWait):
		return nil
	}
	if l.err != nil {
		return nil
	}
	var out []string
	for _, e := range pickSideSubs(l.entries, name) {
		if u, ok := a.fileGatewayURL(srv, e.Addr); ok {
			out = append(out, u)
		}
	}
	return out
}

func sideSubsProtocol(srv store.MountServer) bool {
	switch srv.Protocol {
	case "SMB", "WebDAV", "NFS", "SFTP", "FTP":
		return true
	}
	return false
}
