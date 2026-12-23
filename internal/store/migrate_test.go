package store

import (
	"os"
	"strings"
	"testing"
)

func TestMigrateResetsOldPeakDefault(t *testing.T) {
	st := DefaultState()
	st.SchemaVersion = 2
	st.DefaultHdrMap.TargetPeak = 800
	st.DefaultSubtitleStyle.TextColor = ""
	migrateState(&st)
	if st.DefaultHdrMap.TargetPeak != 0 {
		t.Fatalf("an untouched 800-nit default should become automatic, got %d", st.DefaultHdrMap.TargetPeak)
	}
	if st.DefaultSubtitleStyle.TextColor != DefaultSubtitleGrey {
		t.Fatalf("missing subtitle colour should get the default, got %q", st.DefaultSubtitleStyle.TextColor)
	}
}

func TestMigrateKeepsChosenPeak(t *testing.T) {
	st := DefaultState()
	st.SchemaVersion = 2
	st.DefaultHdrMap.TargetPeak = 1000
	migrateState(&st)
	if st.DefaultHdrMap.TargetPeak != 1000 {
		t.Fatalf("a peak the user chose must stay, got %d", st.DefaultHdrMap.TargetPeak)
	}
}

func extByID(t *testing.T, list []ExtensionItem) map[string]ExtensionItem {
	t.Helper()
	ids := map[string]ExtensionItem{}
	for _, e := range list {
		if _, dup := ids[e.ID]; dup {
			t.Fatalf("duplicate %s", e.ID)
		}
		ids[e.ID] = e
	}
	return ids
}

func TestMigrate11To13(t *testing.T) {
	st := DefaultState()
	st.SchemaVersion = 11
	// An 11 state: the older entries, one changed by the user, and an ext-rtx
	// entry that somehow exists already, switched off. 12 adds the other
	// three 画质增强 entries, 13 merges all four.
	st.Extensions = []ExtensionItem{
		{ID: "ext-bdj-menu", Name: "蓝光菜单运行时", Installed: true, Enabled: false},
		{ID: "ext-hdr-falsecolor", Name: "HDR 分析", Installed: true, Enabled: true},
		{ID: "ext-rtx", Name: "mine", Enabled: false},
	}
	migrateState(&st)
	if st.SchemaVersion != currentSchema {
		t.Fatalf("schema %d", st.SchemaVersion)
	}
	ids := extByID(t, st.Extensions)
	if len(st.Extensions) != 7 {
		t.Fatalf("want 7 entries, got %d: %+v", len(st.Extensions), st.Extensions)
	}
	if ids["ext-bdj-menu"].Enabled {
		t.Fatal("existing entries must stay as they were")
	}
	// A download since 15: installed once the app finds its files.
	e := ids[EnhanceExtensionID]
	if e.Enhance == nil || e.Kind != "download" || !e.Enabled || e.Installed || e.Category != "quality" {
		t.Fatalf("enhance: %+v", e)
	}
	if f := *e.Enhance; !f.Anime4K || f.Anime4KInstalled || !f.SdrToHdr || !f.HdrToSdr || f.RTX {
		t.Fatalf("parts: %+v", f)
	}
}

func TestMigrate13MergesEnhanceExtensions(t *testing.T) {
	st := DefaultState()
	st.SchemaVersion = 12
	st.Extensions = []ExtensionItem{
		{ID: "ext-bdj-menu", Name: "蓝光菜单运行时", Installed: true, Enabled: true},
		{ID: "ext-anime4k", Name: "Anime4K 动漫超分", Installed: true, Enabled: false, Kind: "download"},
		{ID: "ext-sdr2hdr", Installed: true, Enabled: true, Kind: "builtin"},
		{ID: "ext-hdr2sdr", Installed: true, Enabled: false, Kind: "builtin"},
		{ID: "ext-rtx", Installed: true, Enabled: true, Kind: "builtin"},
		{ID: "ext-oled-preset", Installed: true, Enabled: true},
	}
	migrateState(&st)
	if st.SchemaVersion != currentSchema {
		t.Fatalf("schema %d", st.SchemaVersion)
	}
	got := []string{}
	for _, e := range st.Extensions {
		got = append(got, e.ID)
	}
	// 画面增强 takes the place of the first old entry.
	if strings.Join(got, ",") != "ext-bdj-menu,ext-enhance,ext-oled-preset,ext-subtitle-translate,ext-nvidia-interp,ext-cloud-drives,ext-subtitle-sync" {
		t.Fatalf("order: %v", got)
	}
	f := st.Extensions[1].Enhance
	if f == nil || f.Anime4K || !f.Anime4KInstalled || !f.SdrToHdr || f.HdrToSdr || !f.RTX {
		t.Fatalf("parts: %+v", f)
	}
	// Running it again (a 13 state) changes nothing.
	before := *f
	migrateState(&st)
	if len(st.Extensions) != 7 || *st.Extensions[1].Enhance != before {
		t.Fatal("13 state should not change")
	}
	// Forced through 13 again, an ext-enhance already there is kept.
	st.SchemaVersion = 12
	st.Extensions[1].Enhance.RTX = false
	migrateState(&st)
	if len(st.Extensions) != 7 || st.Extensions[1].Enhance.RTX {
		t.Fatalf("existing ext-enhance replaced: %+v", st.Extensions)
	}
}

func TestLoadDoesNotLeakDefaultEnhance(t *testing.T) {
	dir := t.TempDir()
	m := NewManager(dir)
	// A 12 file whose entry at ext-enhance's default index is another one.
	raw := `{"schemaVersion":12,"extensions":[
		{"id":"ext-bdj-menu","installed":true,"enabled":true},
		{"id":"ext-hdr-falsecolor","installed":true,"enabled":true},
		{"id":"ext-oled-preset","installed":true,"enabled":true},
		{"id":"ext-mine","installed":true,"enabled":true},
		{"id":"ext-anime4k","installed":true,"enabled":true,"kind":"download"}
	]}`
	if err := os.WriteFile(m.StatePath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	m = NewManager(dir)
	ids := extByID(t, m.Snapshot().Extensions)
	if ids["ext-mine"].Enhance != nil {
		t.Fatal("ext-mine picked up the default's parts")
	}
	if e := ids[EnhanceExtensionID]; e.Enhance == nil || !e.Enhance.Anime4KInstalled {
		t.Fatalf("enhance: %+v", e)
	}
}

func TestMigrate15NothingBuiltIn(t *testing.T) {
	st := DefaultState()
	st.SchemaVersion = 14
	st.Extensions = []ExtensionItem{
		{ID: "ext-bdj-menu", Name: "蓝光菜单", Category: "interact", Version: "1.5.1", Installed: true, Enabled: false, Kind: "download"},
		{ID: "ext-hdr-falsecolor", Name: "HDR 分析", Category: "pro", Version: "3.1.0", Size: "内置", Installed: true, Enabled: true, Kind: "builtin"},
		{ID: "ext-oled-preset", Category: "quality", Version: "1.2.0", Size: "8 KB", Author: "CineLab", Installed: true, Enabled: true, Kind: "builtin"},
		{ID: EnhanceExtensionID, Category: "quality", Size: "内置", Installed: true, Enabled: false, Kind: "builtin", Enhance: &EnhanceFeatures{Anime4K: true, Anime4KInstalled: true}},
		{ID: "ext-mine", Name: "mine", Category: "font", Installed: true, Kind: "builtin"},
	}
	migrateState(&st)
	ids := extByID(t, st.Extensions)
	for _, id := range []string{"ext-hdr-falsecolor", EnhanceExtensionID} {
		if e := ids[id]; e.Kind != "download" || e.Installed || e.Size == "内置" || e.Size == "" {
			t.Errorf("%s: %+v", id, e)
		}
	}
	// The switches stay; 蓝光菜单 and unknown entries are left alone.
	if e := ids[EnhanceExtensionID]; e.Enabled || e.Enhance == nil || !e.Enhance.Anime4K {
		t.Errorf("enhance: %+v", e)
	}
	if b := ids["ext-bdj-menu"]; !b.Installed || b.Enabled {
		t.Errorf("bdj: %+v", b)
	}
	if m := ids["ext-mine"]; m.Kind != "builtin" || !m.Installed {
		t.Errorf("mine: %+v", m)
	}
}

func TestDefaultStateHasEnhanceExtension(t *testing.T) {
	ids := extByID(t, DefaultState().Extensions)
	e, ok := ids[EnhanceExtensionID]
	if !ok || e.Enhance == nil || !e.Enhance.Anime4K || e.Enhance.Anime4KInstalled || !e.Enhance.RTX {
		t.Fatalf("default enhance: %+v", e)
	}
	for _, id := range []string{"ext-anime4k", "ext-sdr2hdr", "ext-hdr2sdr", "ext-rtx"} {
		if _, ok := ids[id]; ok {
			t.Fatalf("defaults still hold %s", id)
		}
	}
}

func TestMigrate14Extensions(t *testing.T) {
	st := DefaultState()
	st.SchemaVersion = 13
	st.Settings.UpdateCheckDays = 0
	st.Extensions = []ExtensionItem{
		{ID: "ext-bdj-menu", Name: "蓝光菜单运行时", Category: "runtime", Installed: true, Enabled: false},
		{ID: "ext-hdr-falsecolor", Name: "HDR 分析", Category: "shader", Size: "650 KB", Installed: true, Enabled: true},
		{ID: "ext-oled-preset", Category: "preset", Installed: true, Enabled: true},
		{ID: EnhanceExtensionID, Category: "enhance", Installed: true, Enabled: true, Kind: "builtin"},
		{ID: "ext-anime-fonts", Category: "fontpack"},
		{ID: "ext-mine", Name: "mine", Category: "something"},
	}
	migrateState(&st)
	ids := extByID(t, st.Extensions)
	want := map[string]string{"ext-bdj-menu": "interact", "ext-hdr-falsecolor": "pro", "ext-oled-preset": "quality", EnhanceExtensionID: "quality", "ext-anime-fonts": "font", "ext-mine": "something"}
	for id, c := range want {
		if ids[id].Category != c {
			t.Errorf("%s: category %q, want %q", id, ids[id].Category, c)
		}
	}
	if b := ids["ext-bdj-menu"]; b.Name != "蓝光菜单" || b.Kind != "download" || b.Enabled {
		t.Fatalf("bdj: %+v", b)
	}
	// 14 made it built in, 15 a download.
	if h := ids["ext-hdr-falsecolor"]; h.Kind != "download" || h.Installed || h.Size == "内置" {
		t.Fatalf("hdr: %+v", h)
	}
	if st.Settings.UpdateCheckDays != DefaultUpdateCheckDays {
		t.Fatalf("check days %d", st.Settings.UpdateCheckDays)
	}
	// A name the user gave it stays.
	st2 := DefaultState()
	st2.SchemaVersion = 13
	st2.Extensions = []ExtensionItem{{ID: "ext-bdj-menu", Name: "我的蓝光", Category: "runtime"}}
	migrateState(&st2)
	if st2.Extensions[0].Name != "我的蓝光" {
		t.Fatalf("renamed: %+v", st2.Extensions[0])
	}
}

// The OLED 暗室 preset is withdrawn: its entry goes, and the HDR settings
// it set lose its 1000-nit peak (a plain peak would treat SDR as HDR). A
// peak the user set without a preset stays.
func TestRetiredOLEDPresetDropped(t *testing.T) {
	st := DefaultState()
	st.Extensions = append(st.Extensions, ExtensionItem{ID: "ext-oled-preset", Installed: true, Enabled: true})
	st.DefaultHdrMap.Preset, st.DefaultHdrMap.TargetPeak, st.DefaultHdrMap.Algorithm = RetiredHdrPresetID, 1000, "bt.2390"
	normalizeState(&st)
	if _, ok := extByID(t, st.Extensions)["ext-oled-preset"]; ok {
		t.Error("the retired entry stayed")
	}
	if h := st.DefaultHdrMap; h.Preset != "" || h.TargetPeak != 0 {
		t.Errorf("hdr: %+v", h)
	}
	st.DefaultHdrMap.TargetPeak = 600
	normalizeState(&st)
	if st.DefaultHdrMap.TargetPeak != 600 {
		t.Error("a peak set by hand was dropped")
	}
}
