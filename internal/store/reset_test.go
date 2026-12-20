package store

import (
	"reflect"
	"strings"
	"testing"
)

// Every setting belongs to a reset scope or is kept on purpose: a field
// added later must be given one, or 恢复默认 would silently skip it.
func TestResetScopesCoverEverySetting(t *testing.T) {
	seen := map[string]string{}
	for scope, keys := range resetScopes {
		for _, k := range keys {
			if prev, dup := seen[k]; dup {
				t.Errorf("%s is in scopes %s and %s", k, prev, scope)
			}
			seen[k] = scope
		}
	}
	for _, k := range ResetKept {
		if scope, dup := seen[k]; dup {
			t.Errorf("%s is kept but also reset by %s", k, scope)
		}
		seen[k] = "kept"
	}
	typ := reflect.TypeOf(SoftwareSettings{})
	fields := map[string]bool{}
	for i := 0; i < typ.NumField(); i++ {
		k := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
		fields[k] = true
		if _, ok := seen[k]; !ok {
			t.Errorf("setting %s has no reset scope (add it to resetScopes or ResetKept)", k)
		}
	}
	for k := range seen {
		if !fields[k] {
			t.Errorf("reset key %s is not a setting", k)
		}
	}
}

func changedState() State {
	st := DefaultState()
	s := &st.Settings
	s.Theme, s.Accent, s.Motion, s.BlurOff = "dark", "#ff0000", "reduced", true
	s.Language, s.HomeStyle, s.CloseToTray = "en-US", "media", false
	s.SeekForwardSec, s.HwdecMode, s.EndAction, s.SkipAutoIntro, s.ScreenshotFolder = 30, "software", "close", true, `D:\shots`
	s.FallbackFont = "SimHei"
	s.ScrapeProviders, s.SearchExclude, s.CacheSizeMb, s.ScrapeAuto = []string{"bangumi"}, []string{"Extras"}, 2048, false
	s.BlurayMenuEnabled = true
	s.DownloadDir, s.DownloadConcurrency, s.DownloadDeleteWatched = `D:\dl`, 3, true
	s.TmdbKey, s.FileAssociation, s.AccountEnabled, s.JavaHomePath, s.HiddenTips = "secret-key", true, true, `C:\jdk`, []string{"tip"}
	st.DefaultSubtitleStyle.FontSize, st.DefaultSubtitleStyle.TextColor = 60, "#FFFFFF"
	st.DefaultHdrMap.ToneMode, st.DefaultHdrMap.ClipPeak = "bright", 4000
	st.Servers = []MountServer{{ID: "srv-1", Password: "pw"}}
	st.History = []HistoryEntry{{Path: "a.mkv"}}
	st.FavoriteIDs = []string{"m1"}
	st.Pins = []SidebarPin{{ID: "p1"}}
	st.Shortcuts = []FolderShortcut{{ID: "sc1"}}
	st.FontFolders = []FontFolder{{ID: "ff1"}}
	st.Profiles[0].SyncPassword = "pw2"
	return st
}

func assertKept(t *testing.T, st State) {
	t.Helper()
	s := st.Settings
	if s.TmdbKey != "secret-key" || !s.FileAssociation || !s.AccountEnabled || s.JavaHomePath != `C:\jdk` || len(s.HiddenTips) != 1 {
		t.Errorf("kept settings changed: %+v", s)
	}
	if len(st.Servers) != 1 || st.Servers[0].Password != "pw" || len(st.History) != 1 || len(st.FavoriteIDs) != 1 || len(st.Pins) != 1 || len(st.Shortcuts) != 1 || len(st.FontFolders) != 1 || st.Profiles[0].SyncPassword != "pw2" {
		t.Errorf("user data changed")
	}
}

func TestResetScopes(t *testing.T) {
	def := DefaultState()
	cases := map[string]func(t *testing.T, st State){
		"appearance": func(t *testing.T, st State) {
			if st.Settings.Theme != def.Settings.Theme || st.Settings.Accent != "graphite" || st.Settings.BlurOff || st.Settings.Motion != "full" {
				t.Errorf("appearance not reset: %+v", st.Settings)
			}
			if st.Settings.Language != "en-US" || st.Settings.HwdecMode != "software" {
				t.Errorf("appearance reset touched other settings")
			}
		},
		"general": func(t *testing.T, st State) {
			if st.Settings.Language != "zh-CN" || st.Settings.HomeStyle != "library" || !st.Settings.CloseToTray {
				t.Errorf("general not reset")
			}
			if st.Settings.Theme != "dark" {
				t.Errorf("general reset touched the theme")
			}
		},
		"playback": func(t *testing.T, st State) {
			s := st.Settings
			if s.SeekForwardSec != 10 || s.HwdecMode != def.Settings.HwdecMode || s.EndAction != "pause" || s.SkipAutoIntro || s.ScreenshotFolder != "" {
				t.Errorf("playback not reset: %+v", s)
			}
			if st.DefaultSubtitleStyle.FontSize != 60 || st.DefaultHdrMap.ToneMode != "bright" || s.BlurayMenuEnabled != true {
				t.Errorf("playback reset touched subtitles, HDR or disc menus")
			}
		},
		"subtitle": func(t *testing.T, st State) {
			if !reflect.DeepEqual(st.DefaultSubtitleStyle, def.DefaultSubtitleStyle) || st.DefaultHdrMap.ToneMode != "bright" {
				t.Errorf("subtitle reset wrong")
			}
		},
		"hdr": func(t *testing.T, st State) {
			if !reflect.DeepEqual(st.DefaultHdrMap, def.DefaultHdrMap) || st.DefaultSubtitleStyle.FontSize != 60 {
				t.Errorf("hdr reset wrong")
			}
		},
		"fonts": func(t *testing.T, st State) {
			if st.Settings.FallbackFont != def.Settings.FallbackFont {
				t.Errorf("fonts not reset")
			}
		},
		"library": func(t *testing.T, st State) {
			s := st.Settings
			if !reflect.DeepEqual(s.ScrapeProviders, DefaultScrapeProviders) || len(s.SearchExclude) != 0 || s.CacheSizeMb != 512 || !s.ScrapeAuto {
				t.Errorf("library not reset: %+v", s)
			}
			if s.DownloadDir != "" || s.DownloadConcurrency != 0 || s.DownloadDeleteWatched {
				t.Errorf("library: downloads not reset: %+v", s)
			}
		},
		"lab": func(t *testing.T, st State) {
			if st.Settings.BlurayMenuEnabled {
				t.Errorf("lab not reset")
			}
		},
		"player": func(t *testing.T, st State) {
			s := st.Settings
			if s.SeekForwardSec != 10 || s.HwdecMode != def.Settings.HwdecMode || s.FallbackFont != def.Settings.FallbackFont || s.BlurayMenuEnabled {
				t.Errorf("player not reset: %+v", s)
			}
			if !reflect.DeepEqual(st.DefaultSubtitleStyle, def.DefaultSubtitleStyle) || !reflect.DeepEqual(st.DefaultHdrMap, def.DefaultHdrMap) {
				t.Errorf("player: subtitle/HDR not reset")
			}
			if s.Theme != "dark" || s.Language != "en-US" || s.CacheSizeMb == 512 {
				t.Errorf("player reset touched app settings")
			}
		},
		"app": func(t *testing.T, st State) {
			s := st.Settings
			if s.Theme != def.Settings.Theme || s.Language != "zh-CN" || s.CacheSizeMb != 512 || !reflect.DeepEqual(s.ScrapeProviders, DefaultScrapeProviders) {
				t.Errorf("app not reset: %+v", s)
			}
			if s.HwdecMode != "software" || st.DefaultSubtitleStyle.FontSize != 60 || st.DefaultHdrMap.ToneMode != "bright" {
				t.Errorf("app reset touched the player")
			}
		},
		"all": func(t *testing.T, st State) {
			want := def.Settings
			want.TmdbKey, want.FileAssociation, want.AccountEnabled, want.JavaHomePath, want.HiddenTips = "secret-key", true, true, `C:\jdk`, []string{"tip"}
			if !reflect.DeepEqual(st.Settings, want) {
				t.Errorf("all: settings\n got %+v\nwant %+v", st.Settings, want)
			}
			if !reflect.DeepEqual(st.DefaultSubtitleStyle, def.DefaultSubtitleStyle) || !reflect.DeepEqual(st.DefaultHdrMap, def.DefaultHdrMap) {
				t.Errorf("all: subtitle/HDR not reset")
			}
		},
	}
	for _, scope := range ResetScopes() {
		check, ok := cases[scope]
		if !ok {
			t.Errorf("no test for scope %s", scope)
			continue
		}
		t.Run(scope, func(t *testing.T) {
			st := changedState()
			if err := ResetSettings(&st, scope); err != nil {
				t.Fatal(err)
			}
			check(t, st)
			assertKept(t, st)
		})
	}
	st := changedState()
	if err := ResetSettings(&st, "nope"); err == nil {
		t.Errorf("unknown scope accepted")
	}
}
