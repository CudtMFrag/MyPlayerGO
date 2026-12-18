package service

import "golang.org/x/sys/windows"

var procAllowSetForegroundWindow = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow")

// allowForeground lets process pid bring its window to the front (the
// library window's mini player asked an extra player to show itself).
func allowForeground(pid int) {
	if procAllowSetForegroundWindow.Find() == nil {
		_, _, _ = procAllowSetForegroundWindow.Call(uintptr(uint32(pid)))
	}
}
