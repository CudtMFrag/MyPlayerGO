package vfs

import (
	"os"
	"path/filepath"
	"testing"
)

func TestScanLocalDirDetectsBDMVAndMKV(t *testing.T) {
	root := t.TempDir()
	// Create a BDMV movie folder
	bdmvDir := filepath.Join(root, "Blade.Runner.2049.2017.UHD.DV.FEL", "BDMV")
	if err := os.MkdirAll(bdmvDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bdmvDir, "index.bdmv"), []byte("INDX"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Create an MKV file
	mkv := filepath.Join(root, "Dune.Part.Two.2024.2160p.DoVi.TrueHD.Atmos.mkv")
	if err := os.WriteFile(mkv, []byte("fake"), 0o644); err != nil {
		t.Fatal(err)
	}

	items, err := ScanLocalDir(root, "sc-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items (1 BDMV + 1 MKV), got %d", len(items))
	}
	foundBDMV := false
	foundMKV := false
	for _, it := range items {
		if it.Container == "BDMV" && it.HasBlurayMenu && it.HdrFormat == "DV P7 FEL" {
			foundBDMV = true
		}
		if it.Container == "MKV" && it.Resolution == "4K" && it.AudioCodec == "TrueHD Atmos" {
			foundMKV = true
		}
	}
	if !foundBDMV || !foundMKV {
		t.Fatalf("unexpected scan items: %+v", items)
	}
}
