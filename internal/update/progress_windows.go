//go:build windows

package update

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The helper's window: one line and a progress bar, from the moment the app
// closes until the new version starts (Setup itself runs unseen). Plain
// Win32 and GDI, since the helper loads no web view.

var (
	user32 = windows.NewLazySystemDLL("user32.dll")
	gdi32  = windows.NewLazySystemDLL("gdi32.dll")
	dwmapi = windows.NewLazySystemDLL("dwmapi.dll")

	pRegisterClassExW              = user32.NewProc("RegisterClassExW")
	pCreateWindowExW               = user32.NewProc("CreateWindowExW")
	pDefWindowProcW                = user32.NewProc("DefWindowProcW")
	pGetMessageW                   = user32.NewProc("GetMessageW")
	pTranslateMessage              = user32.NewProc("TranslateMessage")
	pDispatchMessageW              = user32.NewProc("DispatchMessageW")
	pPostMessageW                  = user32.NewProc("PostMessageW")
	pPostQuitMessage               = user32.NewProc("PostQuitMessage")
	pDestroyWindow                 = user32.NewProc("DestroyWindow")
	pShowWindow                    = user32.NewProc("ShowWindow")
	pSetTimer                      = user32.NewProc("SetTimer")
	pInvalidateRect                = user32.NewProc("InvalidateRect")
	pBeginPaint                    = user32.NewProc("BeginPaint")
	pEndPaint                      = user32.NewProc("EndPaint")
	pFillRect                      = user32.NewProc("FillRect")
	pDrawTextW                     = user32.NewProc("DrawTextW")
	pGetClientRect                 = user32.NewProc("GetClientRect")
	pSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	pGetDpiForSystem               = user32.NewProc("GetDpiForSystem")
	pSystemParametersInfoW         = user32.NewProc("SystemParametersInfoW")
	pLoadCursorW                   = user32.NewProc("LoadCursorW")
	pLoadIconW                     = user32.NewProc("LoadIconW")
	pCreateSolidBrush              = gdi32.NewProc("CreateSolidBrush")
	pDeleteObject                  = gdi32.NewProc("DeleteObject")
	pCreateFontW                   = gdi32.NewProc("CreateFontW")
	pSelectObject                  = gdi32.NewProc("SelectObject")
	pSetBkMode                     = gdi32.NewProc("SetBkMode")
	pSetTextColor                  = gdi32.NewProc("SetTextColor")
	pCreateCompatibleDC            = gdi32.NewProc("CreateCompatibleDC")
	pCreateCompatibleBitmap        = gdi32.NewProc("CreateCompatibleBitmap")
	pBitBlt                        = gdi32.NewProc("BitBlt")
	pDeleteDC                      = gdi32.NewProc("DeleteDC")
	pRoundRect                     = gdi32.NewProc("RoundRect")
	pGetStockObject                = gdi32.NewProc("GetStockObject")
	pDwmSetWindowAttribute         = dwmapi.NewProc("DwmSetWindowAttribute")
)

type wndClassEx struct {
	Size, Style                        uint32
	WndProc                            uintptr
	ClsExtra, WndExtra                 int32
	Instance, Icon, Cursor, Background windows.Handle
	MenuName, ClassName                *uint16
	IconSm                             windows.Handle
}

type msg struct {
	Hwnd    windows.Handle
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      struct{ X, Y int32 }
}

type rect struct{ Left, Top, Right, Bottom int32 }

type paintStruct struct {
	Hdc         windows.Handle
	Erase       int32
	Paint       rect
	Restore     int32
	IncUpdate   int32
	RgbReserved [32]byte
}

// progressWindow shows "正在更新…" and a bar; frac < 0 sweeps.
type progressWindow struct {
	hwnd  windows.Handle
	title string
	frac  atomic.Int64 // permille, -1 = indeterminate
	tick  int
	dark  bool
	scale float64
	font  uintptr
}

const (
	wmDestroy = 0x0002
	wmPaint   = 0x000F
	wmClose   = 0x0010
	wmTimer   = 0x0113
	wmApp     = 0x8000
)

var curWin *progressWindow

func rgb(r, g, b byte) uintptr { return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 }

func appsLight() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return true
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AppsUseLightTheme")
	return err != nil || v != 0
}

// showProgress runs the window on its own locked thread until close() is
// called; it returns at once.
func showProgress(title string) *progressWindow {
	w := &progressWindow{title: title, dark: !appsLight()}
	w.frac.Store(-1)
	ready := make(chan struct{})
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		w.run(ready)
	}()
	<-ready
	return w
}

func (w *progressWindow) set(frac float64) {
	if frac < 0 {
		w.frac.Store(-1)
		return
	}
	w.frac.Store(int64(min(frac, 1) * 1000))
}

func (w *progressWindow) close() {
	if w != nil && w.hwnd != 0 {
		pPostMessageW.Call(uintptr(w.hwnd), wmApp, 0, 0)
	}
}

func (w *progressWindow) run(ready chan struct{}) {
	defer func() {
		select {
		case <-ready:
		default:
			close(ready)
		}
	}()
	pSetProcessDpiAwarenessContext.Call(^uintptr(3)) // per-monitor v2
	dpi, _, _ := pGetDpiForSystem.Call()
	if dpi == 0 {
		dpi = 96
	}
	w.scale = float64(dpi) / 96
	px := func(v int) int32 { return int32(float64(v)*w.scale + 0.5) }

	var inst windows.Handle
	_ = windows.GetModuleHandleEx(0, nil, &inst)
	cls, _ := windows.UTF16PtrFromString("MyPlayerGOUpdate")
	curWin = w
	icon, _, _ := pLoadIconW.Call(uintptr(inst), 1)
	cursor, _, _ := pLoadCursorW.Call(0, 32512)
	wc := wndClassEx{
		WndProc:   syscall.NewCallback(wndProc),
		Instance:  windows.Handle(inst),
		Icon:      windows.Handle(icon),
		IconSm:    windows.Handle(icon),
		Cursor:    windows.Handle(cursor),
		ClassName: cls,
	}
	wc.Size = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	var work rect
	pSystemParametersInfoW.Call(0x0030, 0, uintptr(unsafe.Pointer(&work)), 0) // SPI_GETWORKAREA
	ww, wh := px(380), px(104)
	x := work.Left + (work.Right-work.Left-ww)/2
	y := work.Top + (work.Bottom-work.Top-wh)/2
	title, _ := windows.UTF16PtrFromString("MyPlayerGO")
	const wsPopup, wsExToolWindow, wsExTopmost = 0x80000000, 0x00000080, 0x00000008
	hwnd, _, _ := pCreateWindowExW.Call(wsExTopmost, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(title)), wsPopup,
		uintptr(x), uintptr(y), uintptr(ww), uintptr(wh), 0, 0, uintptr(inst), 0)
	if hwnd == 0 {
		return
	}
	w.hwnd = windows.Handle(hwnd)
	// Rounded corners and a border colour of Windows 11.
	corner := int32(2)
	pDwmSetWindowAttribute.Call(hwnd, 33, uintptr(unsafe.Pointer(&corner)), 4)
	if w.dark {
		on := int32(1)
		pDwmSetWindowAttribute.Call(hwnd, 20, uintptr(unsafe.Pointer(&on)), 4)
	}
	face, _ := windows.UTF16PtrFromString("Microsoft YaHei UI")
	w.font, _, _ = pCreateFontW.Call(uintptr(-px(14)), 0, 0, 0, 500, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(face)))
	pShowWindow.Call(hwnd, 5)
	pSetTimer.Call(hwnd, 1, 16, 0)
	close(ready)

	var m msg
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	pDeleteObject.Call(w.font)
}

func wndProc(hwnd, umsg, wparam, lparam uintptr) uintptr {
	w := curWin
	switch umsg {
	case wmTimer:
		w.tick++
		pInvalidateRect.Call(hwnd, 0, 0)
		return 0
	case wmPaint:
		w.paint(hwnd)
		return 0
	case wmApp, wmClose:
		pDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, umsg, wparam, lparam)
	return r
}

func (w *progressWindow) paint(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	defer pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	var rc rect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	// Double-buffered.
	mem, _, _ := pCreateCompatibleDC.Call(hdc)
	bmp, _, _ := pCreateCompatibleBitmap.Call(hdc, uintptr(rc.Right), uintptr(rc.Bottom))
	old, _, _ := pSelectObject.Call(mem, bmp)
	px := func(v float64) int32 { return int32(v*w.scale + 0.5) }

	bg, ink, track, fill := rgb(255, 255, 255), rgb(28, 29, 33), rgb(232, 232, 235), rgb(28, 29, 33)
	if w.dark {
		bg, ink, track, fill = rgb(31, 32, 36), rgb(236, 236, 240), rgb(52, 53, 58), rgb(236, 236, 240)
	}
	brush := func(c uintptr, r rect, round bool) {
		b, _, _ := pCreateSolidBrush.Call(c)
		if round {
			nullPen, _, _ := pGetStockObject.Call(8) // NULL_PEN
			op, _, _ := pSelectObject.Call(mem, nullPen)
			ob, _, _ := pSelectObject.Call(mem, b)
			h := uintptr(r.Bottom - r.Top)
			pRoundRect.Call(mem, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right+1), uintptr(r.Bottom+1), h, h)
			pSelectObject.Call(mem, ob)
			pSelectObject.Call(mem, op)
		} else {
			pFillRect.Call(mem, uintptr(unsafe.Pointer(&r)), b)
		}
		pDeleteObject.Call(b)
	}
	brush(bg, rc, false)

	pSelectObject.Call(mem, w.font)
	pSetBkMode.Call(mem, 1)
	pSetTextColor.Call(mem, ink)
	text, _ := windows.UTF16FromString(w.title)
	tr := rect{px(24), px(26), rc.Right - px(24), px(52)}
	pDrawTextW.Call(mem, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)-1), uintptr(unsafe.Pointer(&tr)), 0x24) // DT_SINGLELINE|DT_VCENTER

	bar := rect{px(24), px(66), rc.Right - px(24), px(72)}
	brush(track, bar, true)
	width := bar.Right - bar.Left
	if f := w.frac.Load(); f >= 0 {
		fr := bar
		fr.Right = bar.Left + int32(int64(width)*max(f, 30)/1000)
		brush(fill, fr, true)
	} else {
		// A segment sweeping across.
		seg := width / 3
		pos := int32(w.tick*int(px(3))) % (width + seg)
		fr := rect{bar.Left + pos - seg, bar.Top, bar.Left + pos, bar.Bottom}
		fr.Left, fr.Right = max(fr.Left, bar.Left), min(fr.Right, bar.Right)
		if fr.Right > fr.Left {
			brush(fill, fr, true)
		}
	}
	pBitBlt.Call(hdc, 0, 0, uintptr(rc.Right), uintptr(rc.Bottom), mem, 0, 0, 0x00CC0020) // SRCCOPY
	pSelectObject.Call(mem, old)
	pDeleteObject.Call(bmp)
	pDeleteDC.Call(mem)
}

// countFiles counts the files under dir (an estimate of how many Setup
// writes, for the bar).
func countFiles(dir string) int {
	n := 0
	_ = filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

// installedSoFar counts the files Setup has written, from its log.
func installedSoFar(log string) int {
	raw, err := os.ReadFile(log)
	if err != nil {
		return 0
	}
	return strings.Count(string(raw), "Dest filename:")
}
