//go:build !windows

package winx

import "errors"

var errUnsupported = errors.New("winx: not supported on this system")

// GPUAdapter describes a graphics adapter.
type GPUAdapter struct {
	Name        string `json:"name"`
	Vendor      string `json:"vendor"`
	VendorID    uint32 `json:"vendorId"`
	DeviceID    uint32 `json:"deviceId"`
	DedicatedMB uint64 `json:"dedicatedMb"`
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

// GPUAdapters is Windows-only (DXGI); on other platforms it returns an error.
func GPUAdapters() ([]GPUAdapter, error) {
	return nil, errUnsupported
}

// SetFileAssociation is Windows-only; on other platforms it returns an error.
func SetFileAssociation(enable bool, exe string) error {
	return errUnsupported
}

// SetAssociations is Windows-only; on other platforms it returns an error.
func SetAssociations(video, audio bool, exe string) error {
	return errUnsupported
}

// AssociationsRegistered reports false on non-Windows platforms.
func AssociationsRegistered() (video, audio bool) {
	return false, false
}

// RegisteredExe reports no registered executable on non-Windows platforms.
func RegisteredExe() string {
	return ""
}

// ConnectSMBShare is Windows-only (WNet); on other platforms it returns an error.
func ConnectSMBShare(host, share, username, password string) error {
	return errUnsupported
}

// ThumbButton is one taskbar thumbnail toolbar button.
type ThumbButton struct {
	ID       int
	PNG      []byte
	Tip      string
	Disabled bool
}

// ThumbBar is a no-op stub on non-Windows platforms.
type ThumbBar struct{}

// NewThumbBar returns a no-op ThumbBar on non-Windows platforms.
func NewThumbBar(hwnd uintptr, onClick func(id int)) *ThumbBar {
	return &ThumbBar{}
}

// Set is a no-op on non-Windows platforms.
func (t *ThumbBar) Set(buttons []ThumbButton) {}

// Close is a no-op on non-Windows platforms.
func (t *ThumbBar) Close() {}

// Insets are the distances, in DIPs, between the video surface and the edges
// of the player window's client area.
type Insets struct {
	Top, Right, Bottom, Left float64
}
