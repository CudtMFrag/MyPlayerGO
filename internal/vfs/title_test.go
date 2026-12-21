package vfs

import "testing"

func TestPrettyTitle(t *testing.T) {
	cases := map[string]string{
		"Test.Movie.2025.2160p.DV.HDR.TrueHD.Atmos.mkv":                                                  "Test Movie (2025)",
		"【01 F1狂飙飞车 裁剪】F1.The.Movie.2025.2160p.iTunes.WEB-DL.DDP.5.1.Atmos.DV.H.265-DreamHD_cut.mkv":     "【01 F1狂飙飞车 裁剪】F1 The Movie (2025)",
		"Blade Runner 2049 (2017).mkv":                                                                   "Blade Runner 2049 (2017)",
		"葬送的芙莉莲 E14.mkv":                                                                                 "葬送的芙莉莲 E14",
		"[Airota&Nekomoe kissaten&LoliHouse] Adachi to Shimamura - 02 [BDRip 1080p HEVC-10bit FLAC].mkv": "[Airota&Nekomoe kissaten&LoliHouse] Adachi to Shimamura - 02",
		"[Group] Show - 05 [1080p][HEVC].mkv":                                                            "[Group] Show - 05",
		"Dune.Part.Two.2024.UHD.BluRay.REMUX.mkv":                                                        "Dune Part Two (2024)",
	}
	for in, want := range cases {
		if got := PrettyTitle(in); got != want {
			t.Errorf("PrettyTitle(%q) = %q, want %q", in, got, want)
		}
	}
}
