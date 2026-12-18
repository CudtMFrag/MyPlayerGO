package shaders

import (
	"encoding/hex"
	"os"
	"strings"
	"testing"
)

func TestHdrAnalysisShader(t *testing.T) {
	if err := haCheck(); err != nil {
		t.Fatal(err)
	}
	if h := atlasHex(); len(h) != 2*haAtlasW*haAtlasH {
		t.Fatalf("atlas hex is %d chars, want %d", len(h), 2*haAtlasW*haAtlasH)
	}
	// The locus's distance field: negative at D65, positive outside.
	sdf, err := hex.DecodeString(locusSDFHex())
	if err != nil || len(sdf) != 2*haSDF*haSDF {
		t.Fatalf("locus field is %d bytes, %v", len(sdf), err)
	}
	at := func(u, v float64) float64 {
		i, j := int(u/0.65*haSDF), int(v/0.65*haSDF)
		w := float64(uint16(sdf[2*(j*haSDF+i)]) | uint16(sdf[2*(j*haSDF+i)+1])<<8)
		return (w/65535 - 0.5) * 2 * haSDFRange
	}
	if d := at(0.1978, 0.4683); d >= -0.05 {
		t.Errorf("D65 is %.4f from the locus, want well inside", d)
	}
	if d := at(0.6, 0.1); d <= 0.05 {
		t.Errorf("(0.6, 0.1) is %.4f from the locus, want well outside", d)
	}
	src := hdrAnalysisGLSL()
	for _, want := range []string{"//!TEXTURE MPGHAFONT", "//!BUFFER MPGHA", "//!WHEN haFC", "//!WHEN haGW", "//!HOOK MAIN"} {
		if !strings.Contains(src, want) {
			t.Errorf("shader lacks %q", want)
		}
	}
	if strings.Contains(src, "//COMMON") || strings.Contains(src, "//REGION") {
		t.Error("shader still has a placeholder")
	}
	// MPG_HA_SHADER_OUT writes the shader out, for trying it in mpv alone.
	if out := os.Getenv("MPG_HA_SHADER_OUT"); out != "" {
		if err := os.WriteFile(out, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
