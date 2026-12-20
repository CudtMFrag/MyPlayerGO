//go:build darwin

package winx

import (
	"errors"
	"math"
	"runtime"
	"sync"
	"sync/atomic"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
	"github.com/egoist/mygo"
)

type nsPoint struct{ X, Y float64 }
type nsSize struct{ Width, Height float64 }
type nsRect struct {
	Origin nsPoint
	Size   nsSize
}

const (
	nsWindowBelow           = ^uintptr(0) // NSWindowBelow = -1
	nsEventLeftMouseDown    = 1
	nsEventLeftMouseDragged = 6
)

var (
	objcOnce    sync.Once
	msgSendAddr uintptr
	poolPushFn  uintptr
	poolPopFn   uintptr
	mainNPFn    uintptr

	msgRect     func(obj objc.ID, sel objc.SEL) nsRect
	msgSetRect  func(obj objc.ID, sel objc.SEL, r nsRect)
	msgInitRect func(obj objc.ID, sel objc.SEL, r nsRect) objc.ID
	msgFloat    func(obj objc.ID, sel objc.SEL) float64
	msgStrUTF8  func(cls objc.ID, sel objc.SEL, s string) objc.ID
	msgNumBool  func(cls objc.ID, sel objc.SEL, b bool) objc.ID

	selMu    sync.RWMutex
	selCache = map[string]objc.SEL{}
)

func initObjC() {
	objcOnce.Do(func() {
		libObjC, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		if err != nil {
			panic("winx: dlopen libobjc: " + err.Error())
		}
		_, _ = purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		_, _ = purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_NOW)
		_, _ = purego.Dlopen("/System/Library/Frameworks/WebKit.framework/WebKit", purego.RTLD_GLOBAL|purego.RTLD_NOW)

		msgSendAddr, err = purego.Dlsym(libObjC, "objc_msgSend")
		if err != nil {
			panic("winx: dlsym objc_msgSend: " + err.Error())
		}
		stret := msgSendAddr
		if runtime.GOARCH == "amd64" {
			stret, err = purego.Dlsym(libObjC, "objc_msgSend_stret")
			if err != nil {
				panic("winx: dlsym objc_msgSend_stret: " + err.Error())
			}
		}
		poolPushFn, err = purego.Dlsym(libObjC, "objc_autoreleasePoolPush")
		if err != nil {
			panic("winx: dlsym objc_autoreleasePoolPush: " + err.Error())
		}
		poolPopFn, err = purego.Dlsym(libObjC, "objc_autoreleasePoolPop")
		if err != nil {
			panic("winx: dlsym objc_autoreleasePoolPop: " + err.Error())
		}
		mainNPFn, err = purego.Dlsym(purego.RTLD_DEFAULT, "pthread_main_np")
		if err != nil {
			panic("winx: dlsym pthread_main_np: " + err.Error())
		}

		purego.RegisterFunc(&msgRect, stret)
		purego.RegisterFunc(&msgSetRect, msgSendAddr)
		purego.RegisterFunc(&msgInitRect, msgSendAddr)
		purego.RegisterFunc(&msgFloat, msgSendAddr)
		purego.RegisterFunc(&msgStrUTF8, msgSendAddr)
		purego.RegisterFunc(&msgNumBool, msgSendAddr)
	})
}

func sel(name string) objc.SEL {
	selMu.RLock()
	s, ok := selCache[name]
	selMu.RUnlock()
	if ok {
		return s
	}
	s = objc.RegisterName(name)
	selMu.Lock()
	selCache[name] = s
	selMu.Unlock()
	return s
}

func send(obj objc.ID, name string, args ...uintptr) objc.ID {
	var a [8]uintptr
	a[0] = uintptr(obj)
	a[1] = uintptr(sel(name))
	n := copy(a[2:], args)
	r, _, _ := purego.SyscallN(msgSendAddr, a[:n+2]...)
	return objc.ID(r)
}

func sendBool(obj objc.ID, name string, args ...uintptr) bool {
	return byte(send(obj, name, args...)) != 0
}

func sendInt(obj objc.ID, name string, args ...uintptr) int {
	return int(send(obj, name, args...))
}

func withPool(fn func()) {
	pool, _, _ := purego.SyscallN(poolPushFn)
	defer purego.SyscallN(poolPopFn, pool)
	fn()
}

func isMainThread() bool {
	initObjC()
	r, _, _ := purego.SyscallN(mainNPFn)
	return r != 0
}

func nsString(s string) objc.ID {
	return msgStrUTF8(objc.ID(objc.GetClass("NSString")), sel("stringWithUTF8String:"), s)
}

func nsNumberBool(b bool) objc.ID {
	return msgNumBool(objc.ID(objc.GetClass("NSNumber")), sel("numberWithBool:"), b)
}

// SystemLightTheme reports whether macOS is currently using light appearance.
// Reads the global AppleInterfaceStyle preference directly so it is safe
// before App.Run() and unaffected by per-app NSApplication appearance overrides.
func SystemLightTheme() bool {
	initObjC()
	light := true
	withPool(func() {
		defaults := send(objc.ID(objc.GetClass("NSUserDefaults")), "standardUserDefaults")
		if defaults == 0 {
			return
		}
		style := send(defaults, "stringForKey:", uintptr(nsString("AppleInterfaceStyle")))
		if style == 0 {
			return
		}
		if sendBool(style, "isEqualToString:", uintptr(nsString("Dark"))) {
			light = false
		}
	})
	return light
}

// StartWindowDrag hands an active left-button press over to AppKit's native
// window drag loop. Safe to call from any goroutine.
func StartWindowDrag(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	initObjC()
	drag := func() {
		withPool(func() {
			app := send(objc.ID(objc.GetClass("NSApplication")), "sharedApplication")
			ev := send(app, "currentEvent")
			if ev == 0 {
				return
			}
			t := sendInt(ev, "type")
			if t == nsEventLeftMouseDown || t == nsEventLeftMouseDragged {
				send(objc.ID(hwnd), "performWindowDragWithEvent:", uintptr(ev))
			}
		})
	}
	if isMainThread() {
		drag()
		return
	}
	go mygo.RunOnMain(drag)
}

// VideoHost is a layer-backed NSView inserted below the player window's
// WKWebView so libmpv (gpu-context=macvk, --wid=<NSView*>) renders underneath
// the transparent HTML controls.
type VideoHost struct {
	mu      sync.Mutex
	view    objc.ID
	insets  Insets
	visible bool
	held    bool
	w, h    int32
	pending atomic.Bool
}

// NewVideoHost creates a layer-backed NSView inside parent (NSWindow*) below
// its WKWebView and clears the web view's under-page background so the video
// shows through. Call on the AppKit main thread (mygo.RunOnMain).
func NewVideoHost(parent uintptr) (*VideoHost, error) {
	if parent == 0 {
		return nil, errors.New("winx: no parent window")
	}
	initObjC()

	var (
		host *VideoHost
		err  error
	)
	setup := func() {
		withPool(func() {
			nsWin := objc.ID(parent)
			contentView := send(nsWin, "contentView")
			if contentView == 0 {
				err = errors.New("winx: window has no contentView")
				return
			}
			send(contentView, "setWantsLayer:", 1)

			// Locate the WKWebView subview created by mygo so we can make its
			// background transparent and place the video view directly below it.
			var webView objc.ID
			subviews := send(contentView, "subviews")
			count := sendInt(subviews, "count")
			wkClass := objc.GetClass("WKWebView")
			for i := 0; i < count; i++ {
				sv := send(subviews, "objectAtIndex:", uintptr(i))
				if wkClass != 0 && sendBool(sv, "isKindOfClass:", uintptr(wkClass)) {
					webView = sv
					break
				}
			}
			if webView == 0 && count > 0 {
				webView = send(subviews, "objectAtIndex:", 0)
			}
			if webView != 0 {
				send(webView, "setValue:forKey:", uintptr(nsNumberBool(false)), uintptr(nsString("drawsBackground")))
				if sendBool(webView, "respondsToSelector:", uintptr(sel("setUnderPageBackgroundColor:"))) {
					clearColor := send(objc.ID(objc.GetClass("NSColor")), "clearColor")
					send(webView, "setUnderPageBackgroundColor:", uintptr(clearColor))
				}
			}

			bounds := msgRect(contentView, sel("bounds"))
			if bounds.Size.Width < 1 {
				bounds.Size.Width = 1
			}
			if bounds.Size.Height < 1 {
				bounds.Size.Height = 1
			}
			allocView := send(objc.ID(objc.GetClass("NSView")), "alloc")
			view := msgInitRect(allocView, sel("initWithFrame:"), bounds)
			if view == 0 {
				err = errors.New("winx: failed to allocate NSView")
				return
			}
			send(view, "setWantsLayer:", 1)
			if layer := send(view, "layer"); layer != 0 {
				black := send(objc.ID(objc.GetClass("NSColor")), "blackColor")
				if cgBlack := send(black, "CGColor"); cgBlack != 0 {
					send(layer, "setBackgroundColor:", uintptr(cgBlack))
				}
			}
			send(view, "setHidden:", 1)

			if webView != 0 {
				send(contentView, "addSubview:positioned:relativeTo:", uintptr(view), nsWindowBelow, uintptr(webView))
			} else {
				send(contentView, "addSubview:", uintptr(view))
			}

			scale := msgFloat(nsWin, sel("backingScaleFactor"))
			if scale <= 0 {
				scale = 1
			}
			host = &VideoHost{
				view: view,
				w:    int32(math.Round(bounds.Size.Width * scale)),
				h:    int32(math.Round(bounds.Size.Height * scale)),
			}
		})
	}
	if isMainThread() {
		setup()
	} else {
		mygo.RunOnMain(setup)
	}
	if err != nil {
		return nil, err
	}
	return host, nil
}

// HWND returns the NSView pointer passed to libmpv as --wid.
func (v *VideoHost) HWND() uintptr {
	v.mu.Lock()
	defer v.mu.Unlock()
	return uintptr(v.view)
}

// Size returns the video surface size in backing pixels.
func (v *VideoHost) Size() (int32, int32) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.w, v.h
}

// Hold hides the surface until Release without altering its desired visibility.
func (v *VideoHost) Hold() {
	v.mu.Lock()
	v.held = true
	v.mu.Unlock()
	v.scheduleApply()
}

// Release ends a Hold and restores the surface if visible.
func (v *VideoHost) Release() {
	v.mu.Lock()
	was := v.held
	v.held = false
	v.mu.Unlock()
	if was {
		v.scheduleApply()
	}
}

// SetInsets updates the insets (in CSS pixels / AppKit points) around the
// video surface and lays it out.
func (v *VideoHost) SetInsets(in Insets) {
	v.mu.Lock()
	v.insets = in
	v.mu.Unlock()
	v.scheduleApply()
}

// Layout re-applies the current insets to the parent view's bounds.
func (v *VideoHost) Layout() {
	v.scheduleApply()
}

// Show reveals the video surface.
func (v *VideoHost) Show() {
	v.mu.Lock()
	v.visible = true
	v.mu.Unlock()
	v.scheduleApply()
}

// Hide hides the video surface.
func (v *VideoHost) Hide() {
	v.mu.Lock()
	v.visible = false
	v.mu.Unlock()
	v.scheduleApply()
}

// Destroy removes the NSView from its superview and releases our reference.
// Call after libmpv has terminated so mpv never accesses a freed view.
func (v *VideoHost) Destroy() {
	v.mu.Lock()
	view := v.view
	v.view = 0
	v.mu.Unlock()
	if view == 0 {
		return
	}
	cleanup := func() {
		withPool(func() {
			send(view, "removeFromSuperview")
			send(view, "release")
		})
	}
	if isMainThread() {
		cleanup()
		return
	}
	mygo.RunOnMain(cleanup)
}

func (v *VideoHost) scheduleApply() {
	if isMainThread() {
		v.applyMain()
		return
	}
	if v.pending.CompareAndSwap(false, true) {
		go mygo.RunOnMain(func() {
			v.pending.Store(false)
			v.applyMain()
		})
	}
}

func (v *VideoHost) applyMain() {
	v.mu.Lock()
	view := v.view
	in := v.insets
	show := v.visible && !v.held
	v.mu.Unlock()
	if view == 0 {
		return
	}
	withPool(func() {
		superview := send(view, "superview")
		win := send(view, "window")
		if superview != 0 {
			bounds := msgRect(superview, sel("bounds"))
			flipped := sendBool(superview, "isFlipped")
			wPts := bounds.Size.Width - in.Left - in.Right
			hPts := bounds.Size.Height - in.Top - in.Bottom
			if wPts < 1 {
				wPts = 1
			}
			if hPts < 1 {
				hPts = 1
			}
			xPts := bounds.Origin.X + in.Left
			yPts := bounds.Origin.Y + in.Bottom
			if flipped {
				yPts = bounds.Origin.Y + in.Top
			}
			frame := nsRect{
				Origin: nsPoint{X: xPts, Y: yPts},
				Size:   nsSize{Width: wPts, Height: hPts},
			}
			cur := msgRect(view, sel("frame"))
			if math.Abs(cur.Origin.X-frame.Origin.X) > 0.01 ||
				math.Abs(cur.Origin.Y-frame.Origin.Y) > 0.01 ||
				math.Abs(cur.Size.Width-frame.Size.Width) > 0.01 ||
				math.Abs(cur.Size.Height-frame.Size.Height) > 0.01 {
				msgSetRect(view, sel("setFrame:"), frame)
			}

			scale := 1.0
			if win != 0 {
				if s := msgFloat(win, sel("backingScaleFactor")); s > 0 {
					scale = s
				}
			}
			wPx := int32(math.Round(wPts * scale))
			hPx := int32(math.Round(hPts * scale))
			v.mu.Lock()
			if v.view == view {
				v.w, v.h = wPx, hPx
			}
			v.mu.Unlock()
		}
		hidden := uintptr(1)
		if show {
			hidden = 0
		}
		if sendBool(view, "isHidden") != (hidden != 0) {
			send(view, "setHidden:", hidden)
		}
	})
}

var (
	fsObsOnce sync.Once
	fsObsCls  objc.Class
	fsObsMu   sync.Mutex
	fsObsMap  = map[objc.ID]func(string){}
)

func initFullScreenObserverClass() {
	fsObsOnce.Do(func() {
		initObjC()
		dispatch := func(self objc.ID, phase string) {
			fsObsMu.Lock()
			cb := fsObsMap[self]
			fsObsMu.Unlock()
			if cb != nil {
				cb(phase)
			}
		}
		cls, err := objc.RegisterClass(
			"MPGFullScreenObserver",
			objc.GetClass("NSObject"),
			nil,
			nil,
			[]objc.MethodDef{
				{Cmd: sel("onWillEnter:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { dispatch(self, "will-enter") }},
				{Cmd: sel("onDidEnter:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { dispatch(self, "did-enter") }},
				{Cmd: sel("onWillExit:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { dispatch(self, "will-exit") }},
				{Cmd: sel("onDidExit:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { dispatch(self, "did-exit") }},
				{Cmd: sel("onDidFailEnter:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { dispatch(self, "fail-enter") }},
				{Cmd: sel("onDidFailExit:"), Fn: func(self objc.ID, _ objc.SEL, _ objc.ID) { dispatch(self, "fail-exit") }},
			},
		)
		if err == nil {
			fsObsCls = cls
		}
	})
}

// ObserveFullScreen subscribes to AppKit's native full-screen lifecycle
// notifications (will-enter, did-enter, will-exit, did-exit, fail-enter,
// fail-exit) for parent (NSWindow*). Call the returned stop function on close.
func ObserveFullScreen(parent uintptr, cb func(phase string)) func() {
	if parent == 0 || cb == nil {
		return func() {}
	}
	initFullScreenObserverClass()
	if fsObsCls == 0 {
		return func() {}
	}
	var obs objc.ID
	attach := func() {
		withPool(func() {
			obs = send(send(objc.ID(fsObsCls), "alloc"), "init")
			if obs == 0 {
				return
			}
			fsObsMu.Lock()
			fsObsMap[obs] = cb
			fsObsMu.Unlock()
			nc := send(objc.ID(objc.GetClass("NSNotificationCenter")), "defaultCenter")
			pairs := [][2]string{
				{"onWillEnter:", "NSWindowWillEnterFullScreenNotification"},
				{"onDidEnter:", "NSWindowDidEnterFullScreenNotification"},
				{"onWillExit:", "NSWindowWillExitFullScreenNotification"},
				{"onDidExit:", "NSWindowDidExitFullScreenNotification"},
				{"onDidFailEnter:", "NSWindowDidFailToEnterFullScreenNotification"},
				{"onDidFailExit:", "NSWindowDidFailToExitFullScreenNotification"},
			}
			for _, p := range pairs {
				send(nc, "addObserver:selector:name:object:", uintptr(obs), uintptr(sel(p[0])), uintptr(nsString(p[1])), parent)
			}
		})
	}
	if isMainThread() {
		attach()
	} else {
		mygo.RunOnMain(attach)
	}
	if obs == 0 {
		return func() {}
	}
	var stopOnce sync.Once
	return func() {
		stopOnce.Do(func() {
			detach := func() {
				withPool(func() {
					nc := send(objc.ID(objc.GetClass("NSNotificationCenter")), "defaultCenter")
					send(nc, "removeObserver:", uintptr(obs))
					fsObsMu.Lock()
					delete(fsObsMap, obs)
					fsObsMu.Unlock()
					send(obs, "release")
				})
			}
			if isMainThread() {
				detach()
			} else {
				mygo.RunOnMain(detach)
			}
		})
	}
}
