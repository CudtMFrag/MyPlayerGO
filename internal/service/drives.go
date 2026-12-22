package service

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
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
 * 网盘. A sign-in runs here and tells the app's sheet its phases; how each
 * drive does it is in driveflows.go. Where that is a page of the drive's, it
 * opens in a window with a session of its own that is thrown away afterwards,
 * hidden while the sheet can show its QR code. The page is a stranger's: it
 * can call nothing of the app. What comes out goes to OpenList on this
 * computer (package drives) and is no part of the state file or of the
 * account sync.
 */

// extDrives is the 网盘 extension (OpenList).
const extDrives = "ext-cloud-drives"

// DriveSignIn is a sign-in under way. Phase: "loading", "qr" (QR is shown),
// "scanned" (to be confirmed on the phone), "page" (goes on in the window
// that opened), "opening" (signed in, the drive is being connected), "done"
// (Server is saved), "error", "cancelled".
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
	driveReload = 6 * time.Second
	drivePoll   = 700 * time.Millisecond
)

// driveJob is one sign-in: what it is for, and how it speaks to the sheet.
type driveJob struct {
	id     int64
	a      *AppAPI
	kind   drives.Kind
	opts   map[string]string
	host   string
	cancel context.CancelFunc

	mu   sync.Mutex
	last DriveSignIn
	win  *mygo.Window // the drive's page, for the flows with one
	took bool         // the flow connected the drive itself (FlowDriver)
}

// tell sends the sheet a phase that is new.
func (j *driveJob) tell(st DriveSignIn) {
	st.ID, st.Kind = j.id, j.kind.ID
	j.mu.Lock()
	same := st == j.last
	j.last = st
	j.mu.Unlock()
	if !same {
		DriveSignInEvent.Broadcast(st)
	}
}

// qr is the code shown last.
func (j *driveJob) qr() string {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.last.QR
}

var driveJobs struct {
	sync.Mutex
	last int64
	cur  *driveJob
}

// drivesReady says what keeps the drives from being used, in words.
func (a *AppAPI) drivesReady() error {
	if !drives.ProgramValid(drives.ProgramDir(a.store.DataDir)) {
		return vfs.Humanize(drives.ErrNoProgram, 0)
	}
	if !DrivesOn(a.store) {
		return vfs.Humanize(drives.ErrOff, 0)
	}
	return nil
}

// DrivesOn says the 网盘 extension is switched on.
func DrivesOn(st *store.Manager) bool {
	for _, e := range st.Snapshot().Extensions {
		if e.ID == extDrives {
			return e.Enabled
		}
	}
	return true
}

// drivesSwitched follows the extension's switch: off, OpenList ends and the
// drives say why they are closed; on, they are asked again.
func (a *AppAPI) drivesSwitched(on bool) {
	if !on {
		stopDrives()
	}
	go func() {
		for _, s := range a.store.Snapshot().Servers {
			if vfs.IsDrive(s) {
				_, _ = a.ListDirectory(s.ID, "/") // records the status
			}
		}
	}()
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
// given (its sign-in is replaced), or for a new one with serverID "". opts
// are choices made before ("space" of 阿里云盘). A sign-in already under way
// ends.
func (a *AppAPI) DriveSignInStart(kind, serverID string, opts map[string]string) (DriveSignIn, error) {
	k, ok := drives.KindByID(kind)
	if !ok || driveFlows[k.Flow] == nil {
		return DriveSignIn{}, fmt.Errorf("unknown drive %q", kind)
	}
	if at := os.Getenv("MPG_DRIVES_LOGIN"); at != "" && os.Getenv("MPG_DEBUG_DIR") != "" {
		k.LoginURL, k.CookieURL = at, at // tests: a sign-in page of their own
	}
	host, err := a.driveHost(kind, serverID)
	if err != nil {
		return DriveSignIn{}, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), driveSignInLimit)
	job := &driveJob{a: a, kind: k, opts: opts, host: host, cancel: cancel}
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
	go job.run(ctx, serverID)
	return st, nil
}

// driveHost is the address of the server, or a new one, once the extension
// is there.
func (a *AppAPI) driveHost(kind, serverID string) (string, error) {
	if err := a.drivesReady(); err != nil {
		return "", err
	}
	if serverID == "" {
		return drives.NewHost(kind), nil
	}
	s, ok := a.serverByID(serverID)
	host := vfs.EndpointOf(s).Host
	if !ok || drives.KindOf(host) != kind {
		return "", errors.New(i18n.T("svc.err.serverNotFound"))
	}
	return host, nil
}

func driveJobByID(id int64) *driveJob {
	driveJobs.Lock()
	defer driveJobs.Unlock()
	if j := driveJobs.cur; j != nil && j.id == id {
		return j
	}
	return nil
}

// DriveSignInCancel ends the sign-in id.
func (a *AppAPI) DriveSignInCancel(id int64) {
	if j := driveJobByID(id); j != nil {
		j.cancel()
	}
}

// DriveSignInPage shows the drive's own page, for its other ways to sign in.
func (a *AppAPI) DriveSignInPage(id int64) {
	j := driveJobByID(id)
	if j == nil {
		return
	}
	j.mu.Lock()
	w := j.win
	j.mu.Unlock()
	if w != nil {
		w.Show()
		w.Focus()
	}
}

// run signs in, connects the drive and saves the server.
func (j *driveJob) run(ctx context.Context, serverID string) {
	defer func() {
		j.cancel()
		driveJobs.Lock()
		if driveJobs.cur == j {
			driveJobs.cur = nil
		}
		driveJobs.Unlock()
		j.mu.Lock()
		w := j.win
		j.mu.Unlock()
		if w != nil {
			w.Destroy()
		}
	}()
	srv, err := j.signIn(ctx, serverID)
	switch {
	case ctx.Err() != nil:
		j.tell(DriveSignIn{Phase: "cancelled"})
	case err != nil:
		j.tell(DriveSignIn{Phase: "error", Error: driveErrorText(err)})
	default:
		j.tell(DriveSignIn{Phase: "done", Server: &srv})
		go func() { _, _ = j.a.ListDirectory(srv.ID, "/") }() // its status
	}
}

func (j *driveJob) signIn(ctx context.Context, serverID string) (store.MountServer, error) {
	m := drives.Default.Load()
	if m == nil {
		return store.MountServer{}, drives.ErrNoProgram
	}
	extra, err := driveFlows[j.kind.Flow](ctx, j)
	if err != nil {
		return store.MountServer{}, err
	}
	j.tell(DriveSignIn{Phase: "opening"})
	if !j.took {
		if err := m.SignIn(ctx, j.host, j.kind.Driver, merged(j.kind.Addition, extra)); err != nil {
			return store.MountServer{}, err
		}
	}
	return j.a.saveDrive(j.host, j.kind.ID, i18n.T("drive.name."+j.kind.ID), serverID)
}

// merged is a with b's entries over it.
func merged(a, b map[string]any) map[string]any {
	out := make(map[string]any, len(a)+len(b))
	for k, v := range a {
		out[k] = v
	}
	for k, v := range b {
		out[k] = v
	}
	return out
}

func driveErrorText(err error) string {
	if errors.Is(err, drives.ErrSignIn) || errors.Is(err, drives.ErrNoProgram) || errors.Is(err, drives.ErrOff) {
		return vfs.Humanize(err, 0).Message
	}
	var ue *vfs.UserError
	if errors.As(err, &ue) {
		return ue.Message
	}
	return i18n.T("drive.err.open", tidyDriverError(err.Error()))
}

// saveDrive saves the server of a drive that is connected now.
func (a *AppAPI) saveDrive(host, kind, name, serverID string) (store.MountServer, error) {
	srv, known := a.serverByID(serverID)
	if !known {
		srv = store.MountServer{Name: a.driveName(name), Protocol: "WebDAV", Scheme: "http", Host: host, Path: drives.DavPath(host), Pinned: true}
	}
	srv.NeedsLogin, srv.Status, srv.LastError = false, "idle", ""
	return a.UpsertServer(srv)
}

// TidyDrives drops sign-ins no server of any account uses any more (an
// account was removed, or the app ended during a sign-in). When in doubt it
// drops nothing.
func (a *AppAPI) TidyDrives() {
	time.Sleep(20 * time.Second)
	m := drives.Default.Load()
	if m == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	hosts, err := m.Hosts(ctx)
	if err != nil {
		return
	}
	used, ok := a.usedDrives()
	for _, h := range hosts {
		if ok && !used[h] {
			_ = m.Remove(ctx, h)
		}
	}
}

// usedDrives are the addresses of the drives of every account, and of the
// one being signed in to; ok false when an account couldn't be read.
func (a *AppAPI) usedDrives() (used map[string]bool, ok bool) {
	used = map[string]bool{}
	add := func(servers []store.MountServer) {
		for _, s := range servers {
			if vfs.IsDrive(s) {
				used[strings.ToLower(vfs.EndpointOf(s).Host)] = true
			}
		}
	}
	st := a.store.Snapshot()
	active := a.store.ActiveAccountID()
	for _, p := range st.Profiles {
		if p.ID == active {
			continue
		}
		other, err := a.store.AccountFileOf(p.ID)
		if err != nil {
			return nil, false
		}
		add(other.Servers)
	}
	add(st.Servers)
	driveJobs.Lock()
	if driveJobs.cur != nil {
		used[driveJobs.cur.host] = true
	}
	driveJobs.Unlock()
	return used, true
}

/* ---------- Drives that are filled in ---------- */

// DriveForm is a drive signed in to by filling in what its driver asks for.
type DriveForm struct {
	Kind   string         `json:"kind"`
	Driver string         `json:"driver"`
	Fields []drives.Field `json:"fields"`
	// More are fields most people leave alone.
	More []drives.Field `json:"more"`
	// TokenURL: where a token is to be had ("" when none is asked for).
	TokenURL string `json:"tokenUrl,omitempty"`
}

// driveFormOf sorts a driver's fields: what signs in, what else may matter,
// and (dropped) what only concerns uploads and OpenList's own pages.
func driveFormOf(kind, driver string, fields []drives.Field) DriveForm {
	f := DriveForm{Kind: kind, Driver: driver, Fields: []drives.Field{}, More: []drives.Field{}}
	for _, x := range fields {
		n := strings.ToLower(x.Name)
		has := func(words ...string) bool {
			for _, w := range words {
				if strings.Contains(n, w) {
					return true
				}
			}
			return false
		}
		if x.Name == "api_url_address" && strings.HasPrefix(x.Default, drives.TokenSite) {
			f.TokenURL = drives.TokenSite
		}
		switch {
		case has("order", "sort", "upload", "chunk", "thumb", "hide_", "trash", "remove", "rapid", "usage", "transfer", "real_size", "folder_size", "page_size", "client_type"):
		case x.Required && x.Default == "", has("username", "password", "passwd", "email", "phone", "cookie", "authorization", "refresh_token"), x.Name == "address", x.Name == "sms_code", x.Name == "verify_code", x.Name == "send_code", x.Name == "two_fa_code", x.Name == "region":
			f.Fields = append(f.Fields, x)
		default:
			f.More = append(f.More, x)
		}
	}
	if f.TokenURL != "" && !slices.ContainsFunc(f.Fields, func(x drives.Field) bool { return x.Name == "refresh_token" }) {
		f.TokenURL = ""
	}
	return f
}

// DriveForms are the drives of 更多网盘, read from OpenList itself: one it
// learns appears here without a new version of the app.
func (a *AppAPI) DriveForms() ([]DriveForm, error) {
	if err := a.drivesReady(); err != nil {
		return nil, err
	}
	all, err := a.driveFields()
	if err != nil {
		return nil, err
	}
	out := []DriveForm{}
	for driver, fields := range all {
		if drives.Offered(driver) {
			out = append(out, driveFormOf(drives.Slug(driver), driver, fields))
		}
	}
	slices.SortFunc(out, func(x, y DriveForm) int { return strings.Compare(x.Kind, y.Kind) })
	return out, nil
}

func (a *AppAPI) driveFields() (map[string][]drives.Field, error) {
	m := drives.Default.Load()
	if m == nil {
		return nil, drives.ErrNoProgram
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	return m.Drivers(ctx)
}

// DriveFormOf is the form of one drive: a kind of the app's own that is
// filled in (123云盘), or one of 更多网盘 by its driver.
func (a *AppAPI) DriveFormOf(kind string) (DriveForm, error) {
	if err := a.drivesReady(); err != nil {
		return DriveForm{}, err
	}
	all, err := a.driveFields()
	if err != nil {
		return DriveForm{}, err
	}
	for driver, fields := range all {
		k, own := drives.KindByID(kind)
		if own && k.Driver == driver || !own && drives.Offered(driver) && drives.Slug(driver) == kind {
			return driveFormOf(kind, driver, fields), nil
		}
	}
	return DriveForm{}, fmt.Errorf("unknown drive %q", kind)
}

// DriveSignInForm connects a drive with what was filled in, for the server
// given or a new one. name is what the page calls the drive.
func (a *AppAPI) DriveSignInForm(kind, serverID, name string, values map[string]string) (store.MountServer, error) {
	host, err := a.driveHost(kind, serverID)
	if err != nil {
		return store.MountServer{}, err
	}
	all, err := a.driveFields()
	if err != nil {
		return store.MountServer{}, err
	}
	driver, base := "", map[string]any{}
	if k, ok := drives.KindByID(kind); ok {
		if k.Flow != drives.FlowForm {
			return store.MountServer{}, fmt.Errorf("%q isn't filled in", kind)
		}
		driver, base = k.Driver, k.Addition
	} else {
		for d := range all {
			if drives.Offered(d) && drives.Slug(d) == kind {
				driver = d
			}
		}
	}
	if driver == "" {
		return store.MountServer{}, fmt.Errorf("unknown drive %q", kind)
	}
	add := map[string]any{}
	for _, f := range all[driver] {
		v, given := values[f.Name]
		if !given || v == "" {
			v = f.Default
		}
		if f.Required && strings.TrimSpace(v) == "" && f.Type != "bool" {
			if f.Type != "select" {
				return store.MountServer{}, &vfs.UserError{Message: i18n.T("drive.err.fill", f.Name)}
			}
			v, _, _ = strings.Cut(f.Options, ",")
		}
		if x, ok := fieldValue(f, v); ok {
			add[f.Name] = x
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	if err := drives.Default.Load().SignIn(ctx, host, driver, merged(add, base)); err != nil {
		if errors.Is(err, drives.ErrSignIn) {
			return store.MountServer{}, &vfs.UserError{Message: i18n.T("drive.err.refused")}
		}
		return store.MountServer{}, errors.New(driveErrorText(err))
	}
	if name = strings.TrimSpace(name); name == "" {
		name = driver
	}
	srv, err := a.saveDrive(host, kind, name, serverID)
	if err == nil {
		go func() { _, _ = a.ListDirectory(srv.ID, "/") }()
	}
	return srv, err
}

// fieldValue is v in the type OpenList reads for the field.
func fieldValue(f drives.Field, v string) (any, bool) {
	switch f.Type {
	case "bool":
		return v == "true", true
	case "number":
		n, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64)
		return n, err == nil
	case "float":
		n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return n, err == nil
	}
	return v, v != "" || f.Required
}

// driveName is the drive's name, numbered when a server has it already.
func (a *AppAPI) driveName(base string) string {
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
