//go:build windows

package winx

import (
	"errors"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// GPUAdapter is one graphics adapter as DXGI lists it. The first one is
// the adapter D3D11 picks by default, so it is the one mpv renders on
// (unless Windows' per-app graphics preference reorders them for mpv).
type GPUAdapter struct {
	Name string `json:"name"`
	// Vendor is "nvidia", "amd", "intel" or "other".
	Vendor      string `json:"vendor"`
	VendorID    uint32 `json:"vendorId"`
	DeviceID    uint32 `json:"deviceId"`
	DedicatedMB uint64 `json:"dedicatedMb"`
}

var (
	dxgi                   = windows.NewLazySystemDLL("dxgi.dll")
	procCreateDXGIFactory1 = dxgi.NewProc("CreateDXGIFactory1")
)

// IID_IDXGIFactory1 {770aae78-f26f-4dba-a829-253c83d1b387}
var iidIDXGIFactory1 = windows.GUID{
	Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba,
	Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87},
}

// comObj is a COM interface pointer: its first word is the vtable.
type comObj struct {
	vtbl *[16]uintptr
}

// Vtable slots: IUnknown (0-2), IDXGIObject (3-6), then
// IDXGIFactory 7-11 and IDXGIFactory1::EnumAdapters1 at 12;
// IDXGIAdapter 7-9 and IDXGIAdapter1::GetDesc1 at 10.
const (
	slotRelease         = 2
	slotEnumAdapters1   = 12
	slotAdapterDesc1    = 10
	dxgiErrNotFound     = 0x887A0002
	adapterFlagSoftware = 2
)

type dxgiAdapterDesc1 struct {
	Description           [128]uint16
	VendorID              uint32
	DeviceID              uint32
	SubSysID              uint32
	Revision              uint32
	DedicatedVideoMemory  uintptr
	DedicatedSystemMemory uintptr
	SharedSystemMemory    uintptr
	LuidLow               uint32
	LuidHigh              int32
	Flags                 uint32
}

func (o *comObj) release() {
	if o != nil {
		_, _, _ = syscall.SyscallN(o.vtbl[slotRelease], uintptr(unsafe.Pointer(o)))
	}
}

// VendorName maps a PCI vendor id to a short name.
func VendorName(id uint32) string {
	switch id {
	case 0x10DE:
		return "nvidia"
	case 0x1002, 0x1022:
		return "amd"
	case 0x8086:
		return "intel"
	}
	return "other"
}

// GPUAdapters lists the hardware graphics adapters in DXGI's order
// (software adapters such as the Basic Render Driver are left out).
func GPUAdapters() ([]GPUAdapter, error) {
	if err := procCreateDXGIFactory1.Find(); err != nil {
		return nil, err
	}
	var f *comObj
	hr, _, _ := procCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&f)))
	if int32(hr) < 0 || f == nil {
		return nil, errors.New("CreateDXGIFactory1 failed")
	}
	defer f.release()

	var out []GPUAdapter
	seen := map[[4]uint32]bool{}
	for i := uintptr(0); i < 16; i++ {
		var a *comObj
		hr, _, _ := syscall.SyscallN(f.vtbl[slotEnumAdapters1], uintptr(unsafe.Pointer(f)), i, uintptr(unsafe.Pointer(&a)))
		if uint32(hr) == dxgiErrNotFound || int32(hr) < 0 || a == nil {
			break
		}
		var d dxgiAdapterDesc1
		hr, _, _ = syscall.SyscallN(a.vtbl[slotAdapterDesc1], uintptr(unsafe.Pointer(a)), uintptr(unsafe.Pointer(&d)))
		a.release()
		if int32(hr) < 0 || d.Flags&adapterFlagSoftware != 0 {
			continue
		}
		// One GPU can be listed more than once (on some systems once per
		// display, each with its own LUID): keep the first.
		key := [4]uint32{d.VendorID, d.DeviceID, d.SubSysID, d.Revision}
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, GPUAdapter{
			Name:        strings.TrimSpace(windows.UTF16ToString(d.Description[:])),
			Vendor:      VendorName(d.VendorID),
			VendorID:    d.VendorID,
			DeviceID:    d.DeviceID,
			DedicatedMB: uint64(d.DedicatedVideoMemory) >> 20,
		})
	}
	return out, nil
}
