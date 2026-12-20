//go:build windows

// Package winx holds the few raw Win32 pieces MyPlayerGO needs beyond MyGo:
// the native child surface mpv renders into, inside our own player window.
package winx

import (
	"errors"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procRegisterClassExW = user32.NewProc("RegisterClassExW")
	procCreateWindowExW  = user32.NewProc("CreateWindowExW")
	procDefWindowProcW   = user32.NewProc("DefWindowProcW")
	procDestroyWindow    = user32.NewProc("DestroyWindow")
	procSetWindowPos     = user32.NewProc("SetWindowPos")
	// ShowWindowAsync, not ShowWindow: the surface belongs to the UI
	// thread, and these calls come from mpv's state goroutine, timers and
	// RPCs. ShowWindow from another thread waits for the UI thread to
	// handle it, so a UI thread itself waiting on that goroutine (an mpv
	// reply, a lock) froze the whole window: buttons dead, the picture
	// playing on.
	procShowWindow       = user32.NewProc("ShowWindowAsync")
	procGetClientRect    = user32.NewProc("GetClientRect")
	procGetDpiForWindow  = user32.NewProc("GetDpiForWindow")
	procIsWindow         = user32.NewProc("IsWindow")
	procLoadCursorW      = user32.NewProc("LoadCursorW")
	procGetStockObject   = gdi32.NewProc("GetStockObject")
	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procGetWindow        = user32.NewProc("GetWindow")
	procReleaseCapture   = user32.NewProc("ReleaseCapture")
	procPostMessageW     = user32.NewProc("PostMessageW")
	procGetCursorPos     = user32.NewProc("GetCursorPos")
	procGetAsyncKeyState = user32.NewProc("GetAsyncKeyState")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
)

const (
	wsChild        = 0x40000000
	wsVisible      = 0x10000000
	wsDisabled     = 0x08000000
	wsClipSiblings = 0x04000000
	wsClipChildren = 0x02000000

	wsExNoActivate = 0x08000000

	swpNoSize         = 0x0001
	swpNoMove         = 0x0002
	swpNoZOrder       = 0x0004
	swpNoActivate     = 0x0010
	swpShowWindow     = 0x0040
	swpHideWindow     = 0x0080
	swpNoOwnerZOrder  = 0x0200
	swpAsyncWindowPos = 0x4000
	gwChild           = 5

	swHide = 0
	swShow = 5

	wmNCHitTest     = 0x0084
	wmMouseActive   = 0x0021
	wmNCLButtonDown = 0x00A1
	htTransparent   = ^uintptr(0) // -1
	htCaption       = 2
	maNoActivate    = 3

	blackBrush = 4
	idcArrow   = 32512
)

type wndClassExW struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   windows.Handle
	Icon       windows.Handle
	Cursor     windows.Handle
	Background windows.Handle
	MenuName   *uint16
	ClassName  *uint16
	IconSm     windows.Handle
}

type rect struct{ Left, Top, Right, Bottom int32 }
type point struct{ X, Y int32 }

// StartWindowDrag hands an active left-button press over to Windows' native
// caption move loop, so dragging the picture moves the windowed player with
// full Aero Snap and multi-monitor DPI support. Call on the UI thread.
//
// The press is checked first: the request comes from the page through an
// RPC, and if the button was already released by then, Windows' move loop
// would wait for the next press and swallow it (the next click on a button
// seemed to do nothing).
func StartWindowDrag(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	vk := uintptr(0x01) // VK_LBUTTON (physical; swapped buttons use the right one)
	if swapped, _, _ := procGetSystemMetrics.Call(23 /* SM_SWAPBUTTON */); swapped != 0 {
		vk = 0x02
	}
	if st, _, _ := procGetAsyncKeyState.Call(vk); st&0x8000 == 0 {
		return
	}
	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	lparam := uintptr(uint16(pt.X)) | (uintptr(uint16(pt.Y)) << 16)
	procReleaseCapture.Call()
	procPostMessageW.Call(hwnd, wmNCLButtonDown, htCaption, lparam)
}

var (
	classOnce sync.Once
	classErr  error
	className = windows.StringToUTF16Ptr("MyPlayerGOVideoSurface")
)

func hostWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch msg {
	case wmNCHitTest:
		// The surface is disabled, so Windows already hands the mouse to the
		// player window underneath; this keeps it so for messages of our own
		// thread too.
		return htTransparent
	case wmMouseActive:
		return maNoActivate
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

func registerClass() error {
	classOnce.Do(func() {
		inst, _, _ := procGetModuleHandleW.Call(0)
		brush, _, _ := procGetStockObject.Call(blackBrush)
		cursor, _, _ := procLoadCursorW.Call(0, idcArrow)
		wc := wndClassExW{
			WndProc:    windows.NewCallback(hostWndProc),
			Instance:   windows.Handle(inst),
			Cursor:     windows.Handle(cursor),
			Background: windows.Handle(brush),
			ClassName:  className,
		}
		wc.Size = uint32(unsafe.Sizeof(wc))
		if atom, _, err := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom == 0 {
			classErr = err
		}
	})
	return classErr
}

// VideoHost is a black, disabled child window of the player window that mpv
// renders into (--wid). Being disabled, it never takes the mouse or the
// keyboard: clicks over the picture reach the player page underneath, so
// all interaction stays in our own UI.
type VideoHost struct {
	mu     sync.Mutex
	hwnd   uintptr
	parent uintptr
	// insets of the picture inside the parent's client area, in DIPs.
	insets  Insets
	visible bool
	// held hides the surface for a moment whatever visible says (Hold /
	// Release): while mpv redraws at a new shape, Windows would otherwise
	// stretch its last frame to the new size.
	held bool
	// w, h is the surface's size in pixels after the last layout.
	w, h int32
}

// Size is the surface's size in pixels.
func (v *VideoHost) Size() (int32, int32) {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.w, v.h
}

// Hold hides the picture until Release, without changing whether it is
// meant to be shown.
func (v *VideoHost) Hold() {
	v.mu.Lock()
	v.held = true
	h := v.hwnd
	v.mu.Unlock()
	if h != 0 {
		procShowWindow.Call(h, swHide)
	}
}

// Release ends a Hold: the picture shows again if it is meant to.
func (v *VideoHost) Release() {
	v.mu.Lock()
	was := v.held
	v.held = false
	show := v.visible
	h := v.hwnd
	v.mu.Unlock()
	if was && show && h != 0 {
		procShowWindow.Call(h, swShow)
		v.Layout()
	}
}

// Insets are the distances, in DIPs, between the picture and the edges of
// the player window's client area: the room our top and bottom bars and
// the inspector take.
type Insets struct {
	Top, Right, Bottom, Left float64
}

// NewVideoHost creates the surface inside parent. Call it on the UI thread
// (mygo.RunOnMain) so the window's messages are pumped by MyGo's loop.
func NewVideoHost(parent uintptr) (*VideoHost, error) {
	if parent == 0 {
		return nil, errors.New("winx: no parent window")
	}
	if err := registerClass(); err != nil {
		return nil, err
	}
	inst, _, _ := procGetModuleHandleW.Call(0)
	hwnd, _, err := procCreateWindowExW.Call(
		wsExNoActivate,
		uintptr(unsafe.Pointer(className)),
		0,
		wsChild|wsDisabled|wsClipSiblings|wsClipChildren,
		0, 0, 1, 1,
		parent, 0, inst, 0,
	)
	if hwnd == 0 {
		return nil, err
	}
	return &VideoHost{hwnd: hwnd, parent: parent}, nil
}

// HWND is the handle mpv receives as --wid.
func (v *VideoHost) HWND() uintptr {
	v.mu.Lock()
	defer v.mu.Unlock()
	return v.hwnd
}

func (v *VideoHost) alive() bool {
	if v.hwnd == 0 {
		return false
	}
	ok, _, _ := procIsWindow.Call(v.hwnd)
	return ok != 0
}

// SetInsets places the surface inside the parent's client area, leaving
// the given room around it.
func (v *VideoHost) SetInsets(in Insets) {
	v.mu.Lock()
	v.insets = in
	v.mu.Unlock()
	v.Layout()
}

// Layout re-applies the insets to the current client size. Call it when
// the parent resizes or changes display.
func (v *VideoHost) Layout() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if !v.alive() {
		return
	}
	var cr rect
	procGetClientRect.Call(v.parent, uintptr(unsafe.Pointer(&cr)))
	scale := 1.0
	if procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(v.parent); d >= 96 {
			scale = float64(d) / 96.0
		}
	}
	px := func(f float64) int32 { return int32(f*scale + 0.5) }
	x := cr.Left + px(v.insets.Left)
	y := cr.Top + px(v.insets.Top)
	w := (cr.Right - px(v.insets.Right)) - x
	h := (cr.Bottom - px(v.insets.Bottom)) - y
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	v.w, v.h = w, h
	flags := uintptr(swpNoActivate | swpNoOwnerZOrder | swpAsyncWindowPos)
	if v.visible && !v.held {
		flags |= swpShowWindow
	}
	// HWND_TOP keeps the picture above the page's composition surface.
	procSetWindowPos.Call(v.hwnd, 0, uintptr(x), uintptr(y), uintptr(w), uintptr(h), flags)
	// mpv's own window inside the surface follows it only when an event
	// from another process reaches it, a few frames late, which showed as
	// the picture stretching and then settling on full screen: size it in
	// the same step.
	if child, _, _ := procGetWindow.Call(v.hwnd, gwChild); child != 0 {
		procSetWindowPos.Call(child, 0, 0, 0, uintptr(w), uintptr(h), uintptr(swpNoActivate|swpNoZOrder|swpNoOwnerZOrder|swpAsyncWindowPos))
	}
}

// Show reveals the surface; Hide hides it (e.g. before mpv has a frame).
func (v *VideoHost) Show() {
	v.mu.Lock()
	v.visible = true
	h := v.hwnd
	held := v.held
	v.mu.Unlock()
	if h != 0 && !held {
		procShowWindow.Call(h, swShow)
	}
	v.Layout()
}

func (v *VideoHost) Hide() {
	v.mu.Lock()
	v.visible = false
	h := v.hwnd
	v.mu.Unlock()
	if h != 0 {
		procShowWindow.Call(h, swHide)
	}
}

// Destroy removes the surface. Call it on the UI thread.
func (v *VideoHost) Destroy() {
	v.mu.Lock()
	h := v.hwnd
	v.hwnd = 0
	v.mu.Unlock()
	if h != 0 {
		procDestroyWindow.Call(h)
	}
}

// ObserveFullScreen is a no-op on Windows.
func ObserveFullScreen(parent uintptr, cb func(phase string)) func() { return func() {} }
