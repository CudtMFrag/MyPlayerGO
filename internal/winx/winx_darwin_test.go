//go:build darwin

package winx

import "testing"

func TestDragTargetOriginAndMenuBarClamp(t *testing.T) {
	origin := nsPoint{X: 200, Y: 300}
	press := nsPoint{X: 500, Y: 400}
	// Moving pointer right by +40 and down by +25 (CG y down) moves AppKit
	// window origin right by +40 and down by -25 (AppKit y up).
	got := dragTargetOrigin(origin, press, nsPoint{X: 540, Y: 425})
	if got.X != 240 || got.Y != 275 {
		t.Fatalf("dragTargetOrigin = %+v, want {240 275}", got)
	}

	// Moving pointer up past the menu bar clamps the window top to visibleTop.
	clamped := clampBelowMenuBar(nsPoint{X: 200, Y: 600}, 500, 1000)
	if clamped.Y != 500 {
		t.Fatalf("clampBelowMenuBar Y = %v, want 500", clamped.Y)
	}
	below := clampBelowMenuBar(nsPoint{X: 200, Y: 400}, 500, 1000)
	if below.Y != 400 {
		t.Fatalf("clampBelowMenuBar should not shift window already below menu bar: %+v", below)
	}
}
