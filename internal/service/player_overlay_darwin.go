//go:build darwin

package service

// On macOS, WKWebView composites directly above the layer-backed video NSView
// in the same NSWindow, so no separate transparent overlay window is needed.
const (
	playerPageURL      = "/?mode=player&unified=1"
	playerNeedsOverlay = false
	playerNeedsCurtain = false
)
