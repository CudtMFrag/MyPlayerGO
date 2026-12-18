//go:build windows

package winx

import (
	"bytes"
	"image/png"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The taskbar thumbnail's toolbar (ITaskbarList3::ThumbBarAddButtons): the
// buttons under a window's preview when the pointer rests on its taskbar
// button, as media players show previous / play-pause / next. Clicks come
// as WM_COMMAND to the window, which is subclassed for them; Explorer
// restarting (TaskbarButtonCreated) gets the buttons added again.

var (
	ole32                         = windows.NewLazySystemDLL("ole32.dll")
	procCoCreateInstance          = ole32.NewProc("CoCreateInstance")
	procSetWindowLongPtrW         = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW           = user32.NewProc("CallWindowProcW")
	procRegisterWindowMessageW    = user32.NewProc("RegisterWindowMessageW")
	procCreateIconFromResourceEx  = user32.NewProc("CreateIconFromResourceEx")
	procDestroyIcon               = user32.NewProc("DestroyIcon")
	procGetSystemMetricsForDpi    = user32.NewProc("GetSystemMetricsForDpi")
	clsidTaskbarList              = windows.GUID{Data1: 0x56FDF344, Data2: 0xFD6D, Data3: 0x11d0, Data4: [8]byte{0x95, 0x8A, 0x00, 0x60, 0x97, 0xC9, 0xA0, 0x90}}
	iidTaskbarList3               = windows.GUID{Data1: 0xEA1AFB91, Data2: 0x9E28, Data3: 0x4B86, Data4: [8]byte{0x90, 0xE9, 0x9E, 0x9F, 0x8A, 0x5E, 0xEF, 0xAF}}
	msgTaskbarButtonCreated uint32
)

const (
	thbIcon     = 0x2
	thbTooltip  = 0x4
	thbFlags    = 0x8
	thbfEnabled = 0x0
	thbfDisable = 0x1
	thbnClicked = 0x1800
	wmCommand   = 0x0111
	gwlpWndProc = ^uintptr(3) // -4

	vtHrInit       = 3
	vtThumbBarAdd  = 15
	vtThumbBarUpd  = 16
	vtRelease      = 2
	clsctxInproc   = 0x1
	smCxSmIcon     = 49
	thumbButtonMax = 7
)

type thumbButton struct {
	mask   uint32
	id     uint32
	bitmap uint32
	_      uint32
	icon   uintptr
	tip    [260]uint16
	flags  uint32
	_      uint32
}

// ThumbButton is one button: a PNG icon (white on transparent), a tooltip.
type ThumbButton struct {
	ID       int
	PNG      []byte
	Tip      string
	Disabled bool
}

// ThumbBar is a window's thumbnail toolbar. Call its methods on the UI
// thread (mygo.RunOnMain).
type ThumbBar struct {
	hwnd    uintptr
	tbl     uintptr // ITaskbarList3*
	added   bool
	buttons []ThumbButton
	icons   map[string]uintptr // by PNG identity and size
	onClick func(id int)
}

var (
	thumbMu   sync.Mutex
	thumbBars = map[uintptr]*ThumbBar{}
	// The window procedures replaced, kept for the window's life (its last
	// messages, WM_DESTROY among them, must still reach its own).
	thumbOld = map[uintptr]uintptr{}
	thumbProc = syscall.NewCallback(thumbWndProc)
)

// NewThumbBar prepares the toolbar of hwnd; onClick gets a button's ID.
func NewThumbBar(hwnd uintptr, onClick func(id int)) *ThumbBar {
	if msgTaskbarButtonCreated == 0 {
		name, _ := windows.UTF16PtrFromString("TaskbarButtonCreated")
		r, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(name)))
		msgTaskbarButtonCreated = uint32(r)
	}
	t := &ThumbBar{hwnd: hwnd, onClick: onClick, icons: map[string]uintptr{}}
	var p uintptr
	hr, _, _ := procCoCreateInstance.Call(uintptr(unsafe.Pointer(&clsidTaskbarList)), 0, clsctxInproc, uintptr(unsafe.Pointer(&iidTaskbarList3)), uintptr(unsafe.Pointer(&p)))
	if int32(hr) < 0 || p == 0 {
		return t
	}
	t.tbl = p
	comCall(p, vtHrInit)
	thumbMu.Lock()
	thumbBars[hwnd] = t
	_, subclassed := thumbOld[hwnd]
	thumbMu.Unlock()
	if !subclassed {
		old, _, _ := procSetWindowLongPtrW.Call(hwnd, gwlpWndProc, thumbProc)
		thumbMu.Lock()
		thumbOld[hwnd] = old
		thumbMu.Unlock()
	}
	return t
}

func comCall(obj uintptr, slot int, args ...uintptr) uintptr {
	// obj points at the COM object, whose first word is its vtable.
	this := *(**uintptr)(unsafe.Pointer(&obj))
	vtbl := *(**[1 << 10]uintptr)(unsafe.Pointer(this))
	fn := vtbl[slot]
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{obj}, args...)...)
	return r
}

func thumbWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	thumbMu.Lock()
	t := thumbBars[hwnd]
	old := thumbOld[hwnd]
	thumbMu.Unlock()
	if t != nil {
		switch {
		case uint32(msg) == wmCommand && (wp>>16)&0xFFFF == thbnClicked:
			if f := t.onClick; f != nil {
				go f(int(wp & 0xFFFF))
			}
			return 0
		case msgTaskbarButtonCreated != 0 && uint32(msg) == msgTaskbarButtonCreated:
			t.added = false
			t.apply()
		}
	}
	if old == 0 {
		r, _, _ := procDefWindowProcW.Call(hwnd, msg, wp, lp)
		return r
	}
	r, _, _ := procCallWindowProcW.Call(old, hwnd, msg, wp, lp)
	if uint32(msg) == 0x0082 { // WM_NCDESTROY: the handle may be reused
		thumbMu.Lock()
		delete(thumbOld, hwnd)
		delete(thumbBars, hwnd)
		thumbMu.Unlock()
	}
	return r
}

// Set shows these buttons (at most 7; the first call fixes how many).
func (t *ThumbBar) Set(buttons []ThumbButton) {
	if t == nil || t.tbl == 0 {
		return
	}
	if len(buttons) > thumbButtonMax {
		buttons = buttons[:thumbButtonMax]
	}
	t.buttons = buttons
	t.apply()
}

func (t *ThumbBar) apply() {
	if t.tbl == 0 || len(t.buttons) == 0 {
		return
	}
	size := 16
	if r, _, _ := procGetSystemMetricsForDpi.Call(smCxSmIcon, uintptr(thumbDPI(t.hwnd))); r > 0 {
		size = int(r)
	}
	arr := make([]thumbButton, len(t.buttons))
	for i, b := range t.buttons {
		tb := &arr[i]
		tb.mask = thbIcon | thbTooltip | thbFlags
		tb.id = uint32(b.ID)
		tb.icon = t.icon(b.PNG, size)
		tip, _ := windows.UTF16FromString(b.Tip)
		copy(tb.tip[:259], tip)
		if b.Disabled {
			tb.flags = thbfDisable
		} else {
			tb.flags = thbfEnabled
		}
	}
	slot := vtThumbBarUpd
	if !t.added {
		slot = vtThumbBarAdd
	}
	hr := comCall(t.tbl, slot, t.hwnd, uintptr(len(arr)), uintptr(unsafe.Pointer(&arr[0])))
	if int32(hr) >= 0 {
		t.added = true
	}
}

func (t *ThumbBar) icon(data []byte, size int) uintptr {
	if len(data) == 0 {
		return 0
	}
	key := string(rune(size)) + string(data[len(data)-16:])
	if h, ok := t.icons[key]; ok {
		return h
	}
	if _, err := png.DecodeConfig(bytes.NewReader(data)); err != nil {
		return 0
	}
	h, _, _ := procCreateIconFromResourceEx.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), 1, 0x00030000, uintptr(size), uintptr(size), 0)
	t.icons[key] = h
	return h
}

func thumbDPI(hwnd uintptr) uint32 {
	if r, _, _ := procGetDpiForWindow.Call(hwnd); r != 0 {
		return uint32(r)
	}
	return 96
}

// Close drops the toolbar's resources (the window is closing).
func (t *ThumbBar) Close() {
	if t == nil {
		return
	}
	thumbMu.Lock()
	if thumbBars[t.hwnd] == t {
		delete(thumbBars, t.hwnd)
	}
	thumbMu.Unlock()
	for _, h := range t.icons {
		if h != 0 {
			procDestroyIcon.Call(h)
		}
	}
	t.icons = map[string]uintptr{}
	if t.tbl != 0 {
		comCall(t.tbl, vtRelease)
		t.tbl = 0
	}
}
