//go:build darwin

package store

import "testing"

func TestDarwinDefaultsAndNormalization(t *testing.T) {
	def := DefaultState()
	if def.Settings.FallbackFont != "PingFang SC" {
		t.Fatalf("DefaultState FallbackFont = %q, want PingFang SC", def.Settings.FallbackFont)
	}
	if def.Settings.HwdecMode != "videotoolbox" {
		t.Fatalf("DefaultState HwdecMode = %q, want videotoolbox", def.Settings.HwdecMode)
	}

	st := DefaultState()
	st.Settings.FallbackFont = "Microsoft YaHei"
	st.Settings.HwdecMode = "d3d11va"
	normalizeState(&st)
	if !hasMacFont("msyh*") && st.Settings.FallbackFont != "PingFang SC" {
		t.Fatalf("normalizeState FallbackFont = %q, want PingFang SC", st.Settings.FallbackFont)
	}
	if st.Settings.HwdecMode != "videotoolbox" {
		t.Fatalf("normalizeState HwdecMode = %q, want videotoolbox", st.Settings.HwdecMode)
	}

	st.Settings.FallbackFont = "Hiragino Sans GB"
	st.Settings.HwdecMode = "software"
	normalizeState(&st)
	if st.Settings.FallbackFont != "Hiragino Sans GB" {
		t.Fatalf("normalizeState overwrote custom FallbackFont: %q", st.Settings.FallbackFont)
	}
	if st.Settings.HwdecMode != "software" {
		t.Fatalf("normalizeState overwrote custom HwdecMode: %q", st.Settings.HwdecMode)
	}
}
