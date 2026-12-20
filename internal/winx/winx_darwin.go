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
	nsWindowBelow                 = ^uintptr(0) // NSWindowBelow = -1
	nsWindowStyleMaskFullScreen   = 1 << 14
	nsWindowOcclusionStateVisible = 1 << 1
	nsEventLeftMouseDown          = 1
	nsEventLeftMouseUp            = 2
	nsEventLeftMouseDragged       = 6
	nsEventMaskLeftMouseAll       = (1 << nsEventLeftMouseDown) | (1 << nsEventLeftMouseUp) | (1 << nsEventLeftMouseDragged)
)

var (
	objcOnce    sync.Once
	msgSendAddr uintptr
	poolPushFn  uintptr
	poolPopFn   uintptr
	mainNPFn    uintptr

	msgRect            func(obj objc.ID, sel objc.SEL) nsRect
	msgSetRect         func(obj objc.ID, sel objc.SEL, r nsRect)
	msgInitRect        func(obj objc.ID, sel objc.SEL, r nsRect) objc.ID
	msgPoint           func(obj objc.ID, sel objc.SEL) nsPoint
	msgSetPoint        func(obj objc.ID, sel objc.SEL, p nsPoint)
	msgFloat           func(obj objc.ID, sel objc.SEL) float64
	msgStrUTF8         func(cls objc.ID, sel objc.SEL, s string) objc.ID
	msgNumBool         func(cls objc.ID, sel objc.SEL, b bool) objc.ID
	cgEventGetLocation func(event uintptr) nsPoint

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
		if libCG, cgErr := purego.Dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", purego.RTLD_GLOBAL|purego.RTLD_NOW); cgErr == nil {
			purego.RegisterLibFunc(&cgEventGetLocation, libCG, "CGEventGetLocation")
		}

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
		purego.RegisterFunc(&msgPoint, msgSendAddr)
		purego.RegisterFunc(&msgSetPoint, msgSendAddr)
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

// winDragState tracks the active left-button press so StartWindowDrag can move
// the window smoothly even after the pointer has already moved >= 5 px before
// the async WebView IPC arrives (AppKit's performWindowDragWithEvent: drops
// drags once the cursor has moved past ~1 pt since mouseDown, and [NSApp
// currentEvent] is often no longer a mouse event by the time IPC runs).
// Accessed exclusively on the AppKit main thread.
type winDragState struct {
	down   bool
	active bool
	win    objc.ID
	press  nsPoint // CG display coordinates (top-left origin, y down)
	at     nsPoint // CG display coordinates
	origin nsPoint // AppKit window origin when drag activated (bottom-left, y up)
}

var (
	winDrag      winDragState
	dragMonToken objc.ID
	dragMonBlock objc.Block
)

func dragTargetOrigin(origin, press, at nsPoint) nsPoint {
	return nsPoint{
		X: origin.X + (at.X - press.X),
		Y: origin.Y - (at.Y - press.Y),
	}
}

func clampBelowMenuBar(origin nsPoint, winHeight, visibleTop float64) nsPoint {
	if origin.Y+winHeight > visibleTop {
		origin.Y = visibleTop - winHeight
	}
	return origin
}

func primaryScreenTop() float64 {
	screens := send(objc.ID(objc.GetClass("NSScreen")), "screens")
	if screens == 0 || sendInt(screens, "count") == 0 {
		return 0
	}
	primary := msgRect(send(screens, "objectAtIndex:", 0), sel("frame"))
	return primary.Origin.Y + primary.Size.Height
}

func currentCGPoint() nsPoint {
	p := msgPoint(objc.ID(objc.GetClass("NSEvent")), sel("mouseLocation"))
	return nsPoint{X: p.X, Y: primaryScreenTop() - p.Y}
}

func eventCGPoint(ev objc.ID) nsPoint {
	if ev != 0 && cgEventGetLocation != nil {
		if cg := send(ev, "CGEvent"); cg != 0 {
			return cgEventGetLocation(uintptr(cg))
		}
	}
	return currentCGPoint()
}

func leftMouseButtonPressed() bool {
	mask := uintptr(send(objc.ID(objc.GetClass("NSEvent")), "pressedMouseButtons"))
	return (mask & 1) != 0
}

func moveDraggedWindowMain() {
	if !winDrag.active || winDrag.win == 0 {
		return
	}
	frame := msgRect(winDrag.win, sel("frame"))
	target := dragTargetOrigin(winDrag.origin, winDrag.press, winDrag.at)
	screens := send(objc.ID(objc.GetClass("NSScreen")), "screens")
	if screens != 0 {
		n := sendInt(screens, "count")
		if n > 0 {
			primary := msgRect(send(screens, "objectAtIndex:", 0), sel("frame"))
			appPt := nsPoint{X: winDrag.at.X, Y: primary.Origin.Y + primary.Size.Height - winDrag.at.Y}
			for i := 0; i < n; i++ {
				s := send(screens, "objectAtIndex:", uintptr(i))
				f := msgRect(s, sel("frame"))
				if appPt.X >= f.Origin.X && appPt.X < f.Origin.X+f.Size.Width &&
					appPt.Y >= f.Origin.Y && appPt.Y < f.Origin.Y+f.Size.Height {
					v := msgRect(s, sel("visibleFrame"))
					target = clampBelowMenuBar(target, frame.Size.Height, v.Origin.Y+v.Size.Height)
					break
				}
			}
		}
	}
	msgSetPoint(winDrag.win, sel("setFrameOrigin:"), target)
}

func ensureDragMonitorMain() {
	if dragMonToken != 0 {
		return
	}
	dragMonBlock = objc.NewBlock(func(_ objc.Block, ev objc.ID) objc.ID {
		switch sendInt(ev, "type") {
		case nsEventLeftMouseDown:
			pt := eventCGPoint(ev)
			winDrag = winDragState{
				down:  true,
				win:   send(ev, "window"),
				press: pt,
				at:    pt,
			}
		case nsEventLeftMouseDragged:
			if winDrag.active {
				if !leftMouseButtonPressed() {
					winDrag = winDragState{}
					return ev
				}
				winDrag.at = eventCGPoint(ev)
				moveDraggedWindowMain()
				return 0
			}
			if winDrag.down && send(ev, "window") == winDrag.win {
				winDrag.at = eventCGPoint(ev)
			}
		case nsEventLeftMouseUp:
			winDrag = winDragState{}
		}
		return ev
	})
	tok := send(
		objc.ID(objc.GetClass("NSEvent")),
		"addLocalMonitorForEventsMatchingMask:handler:",
		nsEventMaskLeftMouseAll,
		uintptr(dragMonBlock),
	)
	if tok != 0 {
		dragMonToken = send(tok, "retain")
	}
}

// StartWindowDrag begins moving the window with the active left-button press.
// Safe to call from any goroutine (including async WebView IPC handlers).
func StartWindowDrag(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	initObjC()
	drag := func() {
		withPool(func() {
			ensureDragMonitorMain()
			nsWin := objc.ID(hwnd)
			if !sendBool(nsWin, "isMovable") {
				return
			}
			if (uintptr(send(nsWin, "styleMask")) & nsWindowStyleMaskFullScreen) != 0 {
				return
			}
			if !leftMouseButtonPressed() {
				winDrag = winDragState{}
				return
			}
			if !winDrag.down || winDrag.win != nsWin {
				pt := currentCGPoint()
				winDrag = winDragState{
					down:  true,
					win:   nsWin,
					press: pt,
					at:    pt,
				}
			} else {
				winDrag.at = currentCGPoint()
			}
			winDrag.origin = msgRect(nsWin, sel("frame")).Origin
			winDrag.active = true
			moveDraggedWindowMain()
		})
	}
	if isMainThread() {
		drag()
		return
	}
	go mygo.RunOnMain(drag)
}

// WindowVisibleOnScreen reports whether parent (NSWindow*) is currently
// visible on screen (not hidden, not minimized, and not fully occluded).
func WindowVisibleOnScreen(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	initObjC()
	visible := false
	check := func() {
		withPool(func() {
			win := objc.ID(hwnd)
			if !sendBool(win, "isVisible") || sendBool(win, "isMiniaturized") {
				return
			}
			state := uintptr(send(win, "occlusionState"))
			visible = (state & nsWindowOcclusionStateVisible) != 0
		})
	}
	if isMainThread() {
		check()
	} else {
		mygo.RunOnMain(check)
	}
	return visible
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
			ensureDragMonitorMain()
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
