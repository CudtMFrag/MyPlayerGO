//go:build darwin

package service

import _ "embed"

// trayPNG is a 36x36 monochrome template glyph (18pt @2x) for the macOS menu bar.
//
//go:embed assets/tray_darwin.png
var trayPNG []byte

const (
	trayIconIsTemplate     = true
	trayLeftClickOpensMenu = true
)
