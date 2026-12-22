package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/drives"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// driveFlows are the ways to sign in: each tells the job's sheet what to
// show, waits for the user, and gives what the drive's driver needs beside
// its Kind's Addition.
var driveFlows map[drives.Flow]func(ctx context.Context, j *driveJob) (map[string]any, error)

func init() {
	driveFlows = map[drives.Flow]func(ctx context.Context, j *driveJob) (map[string]any, error){
		drives.FlowCookie: signInCookie,
		drives.Flow115:    signIn115,
		drives.FlowAliyun: signInAliyun,
		drives.FlowDriver: signInDriver,
		drives.FlowPage:   signInPage,
	}
}

func pause(ctx context.Context, d time.Duration) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(d):
		return nil
	}
}

/* ---------- A window with the drive's page ---------- */

// open makes the job's window, hidden, at url. preload runs in its pages.
func (j *driveJob) open(ctx context.Context, url, preload string) (*mygo.Window, *mygo.Session) {
	j.a.mu.Lock()
	parent := j.a.mainWin
	j.a.mu.Unlock()
	session := mygo.NewEphemeralSession()
	page := mygo.PageOptions{Session: session, Untrusted: true, PreloadScript: preload, PreloadAllFrames: preload == qrFrames}
	if runtime.GOOS == "darwin" {
		page.BackgroundThrottling = mygo.ThrottlingOff // WebKit stops a hidden page's timers
	}
	win := mygo.NewWindow(mygo.WindowOptions{
		Title: i18n.T("drive.name." + j.kind.ID), URL: url, Width: 1120, Height: 780,
		Hidden: true, Parent: parent, DisableMinimize: true, Page: page,
	})
	// Signing in may lead over other sites (the account's, WeChat's).
	win.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
		if u := e.URL; !strings.HasPrefix(u, "https://") && !strings.HasPrefix(u, "http://127.0.0.1:") && !strings.HasPrefix(u, "about:") {
			e.PreventDefault()
		}
	})
	// Closing the page goes back to the sheet; the sheet ends it.
	win.OnClose(func(e *mygo.CloseEvent) {
		if ctx.Err() == nil {
			e.PreventDefault()
			win.Hide()
		}
	})
	j.mu.Lock()
	j.win = win
	j.mu.Unlock()
	return win, session
}

// qrScan is a function in a page: its QR code, a square canvas or image, and
// what the page says of it.
const qrScan = `() => {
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
	return out;
}`

// qrFrames is for a page whose QR code is in a frame from another of its
// sites (UC): the frame looks for it and tells the page.
const qrFrames = `if (window === top) {
	addEventListener('message', (e) => { if (e.data && e.data.mpgQR) window.__mpgQR = e.data.mpgQR; });
} else if (/(^|\.)(uc|quark)\.cn$/.test(location.hostname)) {
	const scan = ` + qrScan + `;
	setInterval(() => { const r = scan(); if (r.qr || r.scanned || r.expired) top.postMessage({ mpgQR: r }, '*'); }, 700);
}`

// driveQRScript looks for the QR code in the page and in its frames. TAB is
// replaced by the page's choice that shows it, when another comes first.
const driveQRScript = `(() => {
	const tab = TAB;
	// The page may not listen yet: chosen again until a code came, a few times.
	const tries = window.__mpgTab || (window.__mpgTab = { n: 0, at: 0 });
	if (tab && !window.__mpgQR && tries.n < 8 && Date.now() - tries.at > 1500) {
		const e = [...document.querySelectorAll('*')].find((x) => !x.children.length && x.textContent.trim() === tab);
		if (e) { tries.n++; tries.at = Date.now(); e.click(); }
	}
	const own = (` + qrScan + `)(), framed = window.__mpgQR || {};
	return JSON.stringify({ qr: own.qr || framed.qr || '', scanned: own.scanned || !!framed.scanned, expired: own.expired || !!framed.expired });
})()`

type driveQR struct {
	QR      string `json:"qr"`
	Scanned bool   `json:"scanned"`
	Expired bool   `json:"expired"`
}

func evalJSON(w *mygo.Window, script string, out any) {
	if v, err := w.Page().Eval(script); err == nil {
		if s, ok := v.(string); ok {
			_ = json.Unmarshal([]byte(s), out)
		}
	}
}

// signInCookie: the drive's page, whose QR code the sheet shows.
func signInCookie(ctx context.Context, j *driveJob) (map[string]any, error) {
	win, session := j.open(ctx, j.kind.LoginURL, qrFrames)
	script := strings.Replace(driveQRScript, "TAB", strconv.Quote(j.kind.Tab), 1)
	loaded, scanned := time.Now(), false
	for {
		if err := pause(ctx, drivePoll); err != nil {
			return nil, err
		}
		if driveCookie(session, j.kind) != "" {
			break
		}
		var q driveQR
		evalJSON(win, script, &q)
		if !strings.HasPrefix(q.QR, "data:image/") {
			q.QR = ""
		}
		if q.Scanned && !scanned {
			loaded = time.Now() // the phone is asked: as long again to confirm
		}
		scanned = q.Scanned
		age := time.Since(loaded)
		switch {
		// An expired page is given time to load anew before it is asked to again.
		case q.Expired && age > driveReload || age > driveQRLife && !win.IsVisible():
			loaded, scanned = time.Now(), false
			_ = win.Page().LoadURL(j.kind.LoginURL)
		case q.Expired:
		case q.Scanned:
			j.tell(DriveSignIn{Phase: "scanned", QR: j.qr()})
		case q.QR != "":
			j.tell(DriveSignIn{Phase: "qr", QR: q.QR})
		}
	}
	mygo.RunOnMain(win.Hide)
	j.tell(DriveSignIn{Phase: "opening"})
	// The page goes on setting cookies for a moment after the sign-in: the
	// drive says when they are enough.
	m := drives.Default.Load()
	var err error
	for try := 0; try < 4; try++ {
		if perr := pause(ctx, time.Duration(try*try+1)*700*time.Millisecond); perr != nil {
			return nil, perr
		}
		err = m.SignIn(ctx, j.host, j.kind.Driver, merged(j.kind.Addition, map[string]any{"cookie": driveCookie(session, j.kind)}))
		if err == nil || !errors.Is(err, drives.ErrSignIn) {
			break
		}
	}
	j.took = err == nil
	return nil, err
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

// tokenCatch keeps the token TokenSite hands back in its address, which its
// own page reads and removes at once.
const tokenCatch = `if (location.origin === '` + drives.TokenSite + `' && location.hash.length > 20) sessionStorage.setItem('mpg-token', location.hash.slice(1));`

// signInPage: the user allows OpenList on the drive's page.
func signInPage(ctx context.Context, j *driveJob) (map[string]any, error) {
	win, _ := j.open(ctx, drives.TokenSite+"/", tokenCatch)
	ask := fmt.Sprintf(`(() => {
	// A page that hasn't begun to load has no origin yet.
	if (location.origin !== '%s') return JSON.stringify({ away: /^https?:/.test(location.origin) });
	const t = sessionStorage.getItem('mpg-token');
	if (t) return JSON.stringify({ token: t });
	if (!window.__mpg && document.readyState !== 'loading') {
		window.__mpg = { };
		fetch('/%s/requests?client_uid=&client_key=&secret_key=&driver_txt=%s&server_use=true').then((r) => r.json()).then((d) => {
			if (/^https:/.test(d.text || '')) location.href = d.text; else window.__mpg = { error: String(d.text || 'no answer') };
		}).catch((e) => { window.__mpg = { error: String(e) }; });
	}
	return JSON.stringify(window.__mpg || {});
})()`, drives.TokenSite, j.kind.Token, j.kind.TokenDriver)
	shown := false
	for {
		if err := pause(ctx, drivePoll); err != nil {
			return nil, err
		}
		var st struct {
			Away  bool   `json:"away"`
			Token string `json:"token"`
			Error string `json:"error"`
		}
		evalJSON(win, ask, &st)
		switch {
		case st.Error != "":
			return nil, &vfs.UserError{Message: i18n.T("drive.err.tokenSite", st.Error)}
		case st.Token != "":
			mygo.RunOnMain(win.Hide)
			return tokenOf(st.Token)
		case st.Away && !shown:
			shown = true
			win.Show()
			win.Focus()
			j.tell(DriveSignIn{Phase: "page"})
		}
	}
}

// tokenOf reads what TokenSite put in its address (base64 of JSON).
func tokenOf(s string) (map[string]any, error) {
	if u, err := url.PathUnescape(s); err == nil {
		s = u
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		b, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
	}
	var t struct {
		Refresh string `json:"refresh_token"`
		Error   string `json:"message_err"`
	}
	if err != nil || json.Unmarshal(b, &t) != nil || t.Refresh == "" {
		return nil, &vfs.UserError{Message: i18n.T("drive.err.tokenSite", strings.TrimSpace(t.Error))}
	}
	return map[string]any{"refresh_token": t.Refresh}, nil
}

/* ---------- QR codes from a sign-in service ---------- */

// driveHTTP asks the drives' sign-in services (tests swap the addresses).
var (
	driveHTTP    = &http.Client{Timeout: 45 * time.Second}
	qr115API     = "https://qrcodeapi.115.com"
	aliyunTokens = drives.TokenSite
)

func getJSON(ctx context.Context, hc *http.Client, url string, out any) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return 0, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(out)
}

// picture is an image as the page shows it (a data: address).
func picture(ctx context.Context, hc *http.Client, url string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	kind := http.DetectContentType(b)
	if err != nil || resp.StatusCode != http.StatusOK || !strings.HasPrefix(kind, "image/") {
		return "", fmt.Errorf("no QR code (HTTP %d)", resp.StatusCode)
	}
	return "data:" + kind + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}

// signIn115: 115's QR service; OpenList turns the scanned code into the
// sign-in.
func signIn115(ctx context.Context, j *driveJob) (map[string]any, error) {
	for {
		var tok struct {
			Data struct {
				UID  string          `json:"uid"`
				Time json.RawMessage `json:"time"`
				Sign string          `json:"sign"`
			} `json:"data"`
		}
		if _, err := getJSON(ctx, driveHTTP, qr115API+"/api/1.0/web/1.0/token/", &tok); err != nil {
			return nil, err
		}
		if tok.Data.UID == "" {
			return nil, errors.New("115 gave no QR code")
		}
		uid := url.QueryEscape(tok.Data.UID)
		img, err := picture(ctx, driveHTTP, qr115API+"/api/1.0/web/1.0/qrcode?uid="+uid)
		if err != nil {
			return nil, err
		}
		j.tell(DriveSignIn{Phase: "qr", QR: img})
		status := qr115API + "/get/status/?uid=" + uid + "&time=" + url.QueryEscape(strings.Trim(string(tok.Data.Time), `"`)) + "&sign=" + url.QueryEscape(tok.Data.Sign)
		expired, fails := false, 0
		for !expired {
			if err := pause(ctx, time.Second); err != nil {
				return nil, err
			}
			var st struct {
				State int `json:"state"`
				Data  struct {
					Status *int `json:"status"`
				} `json:"data"`
			}
			if _, err := getJSON(ctx, driveHTTP, status+"&_="+strconv.FormatInt(time.Now().Unix(), 10), &st); err != nil {
				if fails++; fails > 5 {
					return nil, err
				}
				continue
			}
			fails = 0
			switch {
			case st.State == 0 || st.Data.Status != nil && *st.Data.Status < 0:
				expired = true // a new code
			case st.Data.Status == nil || *st.Data.Status == 0:
			case *st.Data.Status == 1:
				j.tell(DriveSignIn{Phase: "scanned", QR: img})
			case *st.Data.Status == 2:
				return map[string]any{"qrcode_token": tok.Data.UID}, nil
			}
		}
	}
}

// signInAliyun: 阿里云盘's QR code for OpenList's app, from TokenSite.
func signInAliyun(ctx context.Context, j *driveJob) (map[string]any, error) {
	extra := map[string]any{}
	if j.opts["space"] == "backup" {
		extra["drive_type"] = "backup"
	}
	for {
		jar, _ := cookiejar.New(nil)
		hc := &http.Client{Timeout: driveHTTP.Timeout, Transport: driveHTTP.Transport, Jar: jar}
		var q struct {
			Text string `json:"text"`
			SID  string `json:"sid"`
		}
		if _, err := getJSON(ctx, hc, aliyunTokens+"/alicloud/requests?client_uid=&client_key=&driver_txt=alicloud_qr&server_use=true", &q); err != nil {
			return nil, &vfs.UserError{Message: i18n.T("drive.err.tokenSite", err)}
		}
		if q.SID == "" {
			return nil, &vfs.UserError{Message: i18n.T("drive.err.tokenSite", q.Text)}
		}
		img, err := picture(ctx, hc, q.Text)
		if err != nil {
			return nil, err
		}
		j.tell(DriveSignIn{Phase: "qr", QR: img})
		shown, fails, expired := time.Now(), 0, false
		for !expired {
			if err := pause(ctx, 2*time.Second); err != nil {
				return nil, err
			}
			var st struct {
				Text    string `json:"text"`
				Refresh string `json:"refresh_token"`
			}
			if _, err := getJSON(ctx, hc, aliyunTokens+"/alicloud/callback?grant_type=authorization_code&code="+url.QueryEscape(q.SID), &st); err != nil {
				if fails++; fails > 5 {
					return nil, err
				}
				continue
			}
			fails = 0
			switch {
			case st.Refresh != "":
				extra["refresh_token"] = st.Refresh
				return extra, nil
			case strings.Contains(st.Text, "ScanSuccess"):
				j.tell(DriveSignIn{Phase: "scanned", QR: img})
			case strings.Contains(st.Text, "Expired"), time.Since(shown) > driveQRLife && strings.Contains(st.Text, "WaitLogin"):
				expired = true
			case strings.Contains(st.Text, "WaitLogin"):
			default:
				return nil, &vfs.UserError{Message: i18n.T("drive.err.tokenSite", st.Text)}
			}
		}
	}
}

/* ---------- QR codes OpenList's driver makes ---------- */

var driverQR = regexp.MustCompile(`data:image/[a-z]+;base64,[A-Za-z0-9+/=]+`)

// signInDriver: the driver answers with a QR code until it was scanned; each
// try waits for that a while by itself.
func signInDriver(ctx context.Context, j *driveJob) (map[string]any, error) {
	m := drives.Default.Load()
	created := false
	drop := func() {
		if created {
			_ = m.Remove(context.WithoutCancel(ctx), j.host)
		}
	}
	// A try is always waited for: OpenList saves the drive when it ends, and
	// one removed before that would come back.
	try := func() (fresh bool, err error) {
		done := make(chan struct{})
		go func() {
			defer close(done)
			c, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Minute)
			defer cancel()
			fresh, err = m.Try(c, j.host, j.kind.Driver, j.kind.Addition)
		}()
		select {
		case <-done:
			return fresh, err
		case <-ctx.Done():
			go func() {
				<-done
				if created || fresh {
					_ = m.Remove(context.WithoutCancel(ctx), j.host)
				}
			}()
			return false, ctx.Err()
		}
	}
	for plain := 0; ; {
		fresh, err := try()
		created = created || fresh
		if err == nil {
			j.took = true
			return nil, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		msg := err.Error()
		if img := driverQR.FindString(msg); img != "" {
			plain = 0
			phase := "qr"
			if strings.Contains(msg, "has been scanned") {
				phase = "scanned"
			}
			j.tell(DriveSignIn{Phase: phase, QR: img})
			continue
		}
		// An expired code comes as words: the next try makes a new one.
		if plain++; plain > 1 || !strings.Contains(msg, "expired") {
			drop()
			return nil, err
		}
		if err := pause(ctx, time.Second); err != nil {
			drop()
			return nil, err
		}
	}
}

// tidyDriverError is a driver's own words, without OpenList's around them
// and without the page some drivers put in their errors.
func tidyDriverError(s string) string {
	for _, w := range []string{"OpenList: ", "failed init storage but storage is already created: ", "failed init storage: ", "failed drop storage: ", " (500)"} {
		s = strings.ReplaceAll(s, w, "")
	}
	if i := strings.Index(s, "<"); i > 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}
