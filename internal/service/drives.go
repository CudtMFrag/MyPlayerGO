package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/drives"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

/*
 * 网盘. Signing in happens on the drive's own page, in a hidden window with
 * a session of its own that is thrown away afterwards: the app's sheet shows
 * that page's QR code, and the window itself only for the page's other ways
 * to sign in. The page is a stranger's: it can call nothing of the app. The
 * session's cookies go to OpenList on this computer (package drives), and
 * nowhere else: they are no part of the state file or of the account sync.
 */

// extDrives is the 网盘 extension (OpenList).
const extDrives = "ext-cloud-drives"

// DriveSignIn is a sign-in under way. Phase: "loading", "qr" (QR is shown),
// "scanned" (to be confirmed on the phone), "opening" (signed in, the drive
// is being connected), "done" (Server is saved), "error", "cancelled".
type DriveSignIn struct {
	ID     int64              `json:"id"`
	Kind   string             `json:"kind"`
	Phase  string             `json:"phase"`
	QR     string             `json:"qr,omitempty"`
	Error  string             `json:"error,omitempty"`
	Server *store.MountServer `json:"server,omitempty"`
}

// DriveSignInEvent: the sign-in's phase or its QR code changed.
var DriveSignInEvent = mygo.NewEvent[DriveSignIn]("myplayergo:drive-signin")

const (
	driveSignInLimit = 10 * time.Minute
	// driveQRLife is how long a QR code is shown before the page is loaded
	// anew (they expire on the drive's side, without a word at times).
	driveQRLife = 150 * time.Second
	drivePoll   = 700 * time.Millisecond
)

type driveJob struct {
	id     int64
	cancel context.CancelFunc
	win    *mygo.Window
}

var driveJobs struct {
	sync.Mutex
	last int64
	cur  *driveJob
}

func driveInstalled(st *store.Manager) bool {
	return drives.ProgramValid(drives.ProgramDir(st.DataDir))
}

// needsLoginText is what a server that waits for its login says.
func needsLoginText(s store.MountServer) string {
	if vfs.IsDrive(s) {
		return i18n.T("drive.err.signIn")
	}
	return i18n.T("svc.err.needsLogin")
}

// forgetDrive drops a removed server's sign-in, in the background.
func forgetDrive(s store.MountServer) {
	m := drives.Default.Load()
	if m == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		_ = m.Remove(ctx, vfs.EndpointOf(s).Host)
	}()
}

// DriveSignInStart begins signing in to a drive of this kind: for the server
// given (its sign-in is replaced), or for a new one with serverID "". A
// sign-in already under way ends.
func (a *AppAPI) DriveSignInStart(kind, serverID string) (DriveSignIn, error) {
	k, ok := drives.KindByID(kind)
	if !ok {
		return DriveSignIn{}, fmt.Errorf("unknown drive %q", kind)
	}
	if at := os.Getenv("MPG_DRIVES_LOGIN"); at != "" && os.Getenv("MPG_DEBUG_DIR") != "" {
		k.LoginURL, k.CookieURL = at, at // tests: a sign-in page of their own
	}
	if !driveInstalled(a.store) {
		return DriveSignIn{}, errors.New(i18n.T("drive.err.noProgram"))
	}
	if serverID != "" {
		if s, ok := a.serverByID(serverID); !ok || drives.KindOf(vfs.EndpointOf(s).Host) != kind {
			return DriveSignIn{}, errors.New(i18n.T("svc.err.serverNotFound"))
		}
	}
	a.mu.Lock()
	parent := a.mainWin
	a.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), driveSignInLimit)
	session := mygo.NewEphemeralSession()
	page := mygo.PageOptions{Session: session, Untrusted: true}
	if runtime.GOOS == "darwin" {
		page.BackgroundThrottling = mygo.ThrottlingOff // WebKit stops a hidden page's timers
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title: i18n.T("drive.name." + kind), URL: k.LoginURL, Width: 1120, Height: 780,
		Hidden: true, Parent: parent, DisableMinimize: true,
		Page: page,
	})
	// Closing the page goes back to the sheet; the sheet ends it.
	win.OnClose(func(e *mygo.CloseEvent) {
		if ctx.Err() == nil {
			e.PreventDefault()
			win.Hide()
		}
	})
	job := &driveJob{cancel: cancel, win: win}
	driveJobs.Lock()
	driveJobs.last++
	job.id = driveJobs.last
	old := driveJobs.cur
	driveJobs.cur = job
	driveJobs.Unlock()
	if old != nil {
		old.cancel()
	}
	st := DriveSignIn{ID: job.id, Kind: kind, Phase: "loading"}
	go a.driveSignIn(ctx, job, k, session, serverID)
	return st, nil
}

// DriveSignInCancel ends the sign-in id.
func (a *AppAPI) DriveSignInCancel(id int64) {
	driveJobs.Lock()
	j := driveJobs.cur
	driveJobs.Unlock()
	if j != nil && j.id == id {
		j.cancel()
	}
}

// DriveSignInPage shows the drive's own page, for its other ways to sign in.
func (a *AppAPI) DriveSignInPage(id int64) {
	driveJobs.Lock()
	j := driveJobs.cur
	driveJobs.Unlock()
	if j != nil && j.id == id {
		j.win.Show()
		j.win.Focus()
	}
}

// driveQRScript finds the page's QR code, a square canvas or image, and
// what it says of it.
const driveQRScript = `(() => {
	const say = document.body ? document.body.innerText : '';
	const out = { qr: '', scanned: /扫描成功|扫码成功|已扫码|手机上确认|手机上点击确认/.test(say), expired: /二维码(已)?(失效|过期)|点击刷新/.test(say) };
	for (const e of document.querySelectorAll('canvas, img')) {
		const r = e.getBoundingClientRect();
		if (r.width < 90 || r.width > 420 || Math.abs(r.width - r.height) > 4) continue;
		try {
			let c = e;
			if (e.tagName === 'IMG') {
				if (!e.naturalWidth) continue;
				c = document.createElement('canvas');
				c.width = e.naturalWidth; c.height = e.naturalHeight;
				c.getContext('2d').drawImage(e, 0, 0);
			}
			// A QR code is black and white, half and half.
			const n = 48, t = document.createElement('canvas'); t.width = t.height = n;
			const g = t.getContext('2d'); g.fillStyle = '#fff'; g.fillRect(0, 0, n, n); g.imageSmoothingEnabled = false; g.drawImage(c, 0, 0, n, n);
			const d = g.getImageData(0, 0, n, n).data;
			let dark = 0, light = 0;
			for (let i = 0; i < d.length; i += 4) { const v = d[i] + d[i + 1] + d[i + 2]; if (v < 150) dark++; else if (v > 615) light++; }
			if (dark < n * n * 0.25 || dark + light < n * n * 0.8) continue;
			out.qr = c.toDataURL('image/png');
			break;
		} catch (x) { /* another site's picture */ }
	}
	return JSON.stringify(out);
})()`

type driveQR struct {
	QR      string `json:"qr"`
	Scanned bool   `json:"scanned"`
	Expired bool   `json:"expired"`
}

func (a *AppAPI) driveSignIn(ctx context.Context, job *driveJob, k drives.Kind, session *mygo.Session, serverID string) {
	last := DriveSignIn{}
	tell := func(st DriveSignIn) {
		st.ID, st.Kind = job.id, k.ID
		if st == last {
			return
		}
		last = st
		DriveSignInEvent.Broadcast(st)
	}
	defer func() {
		job.cancel()
		driveJobs.Lock()
		if driveJobs.cur == job {
			driveJobs.cur = nil
		}
		driveJobs.Unlock()
		job.win.Destroy()
	}()

	loaded := time.Now()
	cookie := ""
	for cookie == "" {
		select {
		case <-ctx.Done():
			tell(DriveSignIn{Phase: "cancelled"})
			return
		case <-time.After(drivePoll):
		}
		if c := driveCookie(session, k); c != "" {
			cookie = c
			break
		}
		var q driveQR
		if v, err := job.win.Page().Eval(driveQRScript); err == nil {
			if s, ok := v.(string); ok {
				_ = json.Unmarshal([]byte(s), &q)
			}
		}
		switch {
		case q.Scanned:
			tell(DriveSignIn{Phase: "scanned", QR: last.QR})
			loaded = time.Now() // the phone is asked; leave the page alone
		case q.Expired || time.Since(loaded) > driveQRLife && !job.win.IsVisible():
			loaded = time.Now()
			_ = job.win.Page().LoadURL(k.LoginURL)
		case q.QR != "":
			tell(DriveSignIn{Phase: "qr", QR: q.QR})
		}
	}

	mygo.RunOnMain(job.win.Hide)
	tell(DriveSignIn{Phase: "opening"})
	srv, err := a.connectDrive(ctx, k, session, cookie, serverID)
	if err != nil {
		if ctx.Err() != nil {
			tell(DriveSignIn{Phase: "cancelled"})
			return
		}
		tell(DriveSignIn{Phase: "error", Error: driveErrorText(err)})
		return
	}
	tell(DriveSignIn{Phase: "done", Server: &srv})
	go func() { _, _ = a.ListDirectory(srv.ID, "/") }() // its status
}

func driveErrorText(err error) string {
	if errors.Is(err, drives.ErrSignIn) || errors.Is(err, drives.ErrNoProgram) {
		return vfs.Humanize(err, 0).Message
	}
	return i18n.T("drive.err.open", err)
}

// driveCookie is the Cookie header of a session that has signed in, "" for
// one that hasn't.
func driveCookie(session *mygo.Session, k drives.Kind) string {
	list, err := session.Cookies.List(mygo.CookieFilter{URL: k.CookieURL})
	if err != nil {
		return ""
	}
	in := false
	parts := make([]string, 0, len(list))
	for _, c := range list {
		in = in || c.Name == k.Cookie && c.Value != ""
		parts = append(parts, c.Name+"="+c.Value)
	}
	if !in {
		return ""
	}
	return strings.Join(parts, "; ")
}

// connectDrive hands the sign-in to OpenList and saves the server.
func (a *AppAPI) connectDrive(ctx context.Context, k drives.Kind, session *mygo.Session, cookie, serverID string) (store.MountServer, error) {
	m := drives.Default.Load()
	if m == nil {
		return store.MountServer{}, drives.ErrNoProgram
	}
	srv, known := a.serverByID(serverID)
	if !known {
		host := drives.NewHost(k.ID)
		srv = store.MountServer{Name: a.driveName(k.ID), Protocol: "WebDAV", Scheme: "http", Host: host, Path: drives.DavPath(host), Pinned: true}
	}
	host := vfs.EndpointOf(srv).Host
	// The page goes on setting cookies for a moment after the sign-in.
	var err error
	for try := 0; try < 4; try++ {
		select {
		case <-ctx.Done():
			return srv, ctx.Err()
		case <-time.After(time.Duration(try*try+1) * 700 * time.Millisecond):
		}
		if c := driveCookie(session, k); c != "" {
			cookie = c
		}
		if err = m.SignIn(ctx, host, cookie); err == nil || !errors.Is(err, drives.ErrSignIn) {
			break
		}
	}
	if err != nil {
		return srv, err
	}
	srv.NeedsLogin, srv.Status, srv.LastError = false, "idle", ""
	return a.UpsertServer(srv)
}

// driveName is the drive's name, numbered when a server has it already.
func (a *AppAPI) driveName(kind string) string {
	base := i18n.T("drive.name." + kind)
	taken := map[string]bool{}
	for _, s := range a.store.Snapshot().Servers {
		taken[s.Name] = true
	}
	name := base
	for i := 2; taken[name]; i++ {
		name = base + " " + strconv.Itoa(i)
	}
	return name
}

// stopDrives ends OpenList: its files are about to be replaced or removed.
func stopDrives() {
	if m := drives.Default.Load(); m != nil {
		m.Stop()
	}
}
