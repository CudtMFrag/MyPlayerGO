//go:build !windows && !darwin

package winx

// StartWindowDrag is a no-op on unsupported platforms.
func StartWindowDrag(hwnd uintptr) {}

// VideoHost is a stub on unsupported platforms.
type VideoHost struct{}

// NewVideoHost returns an error on unsupported platforms.
func NewVideoHost(parent uintptr) (*VideoHost, error) {
	return nil, errUnsupported
}

// Size returns zero dimensions on unsupported platforms.
func (v *VideoHost) Size() (int32, int32) { return 0, 0 }

// Hold is a no-op on unsupported platforms.
func (v *VideoHost) Hold() {}

// Release is a no-op on unsupported platforms.
func (v *VideoHost) Release() {}

// HWND returns 0 on unsupported platforms.
func (v *VideoHost) HWND() uintptr { return 0 }

// SetInsets is a no-op on unsupported platforms.
func (v *VideoHost) SetInsets(in Insets) {}

// Layout is a no-op on unsupported platforms.
func (v *VideoHost) Layout() {}

// Show is a no-op on unsupported platforms.
func (v *VideoHost) Show() {}

// Hide is a no-op on unsupported platforms.
func (v *VideoHost) Hide() {}

// Destroy is a no-op on unsupported platforms.
func (v *VideoHost) Destroy() {}

// ObserveFullScreen is a no-op on non-macOS platforms.
func ObserveFullScreen(parent uintptr, cb func(phase string)) func() { return func() {} }
