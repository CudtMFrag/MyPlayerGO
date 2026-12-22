package store

import (
	"encoding/json"
	"fmt"
)

// 恢复默认设置: a scope names the settings of one page of the settings
// (by their JSON keys); ResetSettings puts them back to DefaultState's
// values. "all" resets every scope.
//
// What is never reset, in any scope: the user's data and secrets (servers
// and their passwords, history, favourites, pins, shortcuts, profiles,
// font folders, extensions; tickets and IPTV live in their own files) and
// the settings in ResetKept.
var resetScopes = map[string][]string{
	"appearance": {"theme", "accent", "windowMaterial", "motion", "blurOff"},
	"general":    {"language", "homeStyle", "closeToTray", "standaloneOnOpen", "windowFrameMode", "updateCheckOff", "updateCheckDays", "updateDownloadOff", "extAutoUpdateOff"},
	"playback": {
		"audioLangs", "subLangs", "autoLoadExternalSub", "preferredAudioLang", "preferredSubLang",
		"seekForwardSec", "seekBackSec", "seekShortSec", "seekLongSec", "keyframeSeek",
		"skipAutoIntro", "skipAutoOutro", "skipNext",
		"hwdecMode", "rememberProgress", "hideHdrSplash", "ticketPromptOff", "multiInstance", "endAction", "scrubPreview", "showNetSpeed", "fullscreenHideChrome",
		"subFindSource", "danmakuOff", "danmaku",
		"screenshotButton", "screenshotMode", "screenshotFolder", "screenshotCopy",
	},
	"fonts": {"fallbackFont"},
	"library": {
		"frameThumbs", "cacheSizeMb", "prefetchThreads",
		"scrapeEnabled", "scrapeAuto", "scrapeNfoOnline", "showScrapedTitle", "scrapeProviders", "scrapeLanguage", "scrapeRegion", "scraperSource", "writeNfo",
		"searchIndexOff", "searchExclude", "searchOnlineOff", "searchHistoryOff",
		"downloadDir", "downloadConcurrency", "downloadLimitMBps", "downloadKeepWhilePlaying", "downloadDeleteWatched",
	},
	"lab": {"blurayMenuEnabled", "discMenuKeep", "subTransEngine", "subTransProtocol", "subTransLang", "subTransBoth"},
}

// ResetKept are settings no reset touches: the TMDB key (a secret the user
// pasted), the file association (registered with Windows), the account
// switch, the Java folder the user picked, dismissed hints, and whether
// this PC has been through the first-launch 引导.
var ResetKept = []string{"tmdbKey", "danmakuServer", "assrtKey", "openSubKey", "subTransBaseUrl", "subTransModel", "subTransKey", "fileAssociation", "accountEnabled", "javaHomePath", "hiddenTips", "onboarding"}

// ResetScopes lists the scopes ResetSettings takes, "subtitle" and "hdr"
// (the player's subtitle style and HDR mapping) and "all" included.
func ResetScopes() []string {
	out := make([]string, 0, len(resetScopes)+3)
	for k := range resetScopes {
		out = append(out, k)
	}
	return append(out, "subtitle", "hdr", "player", "app", "all")
}

// ResetSettings puts one scope of st back to its defaults.
func ResetSettings(st *State, scope string) error {
	def := DefaultState()
	switch scope {
	case "subtitle":
		st.DefaultSubtitleStyle = def.DefaultSubtitleStyle
		return nil
	case "hdr":
		st.DefaultHdrMap = def.DefaultHdrMap
		return nil
	case "all":
		st.DefaultSubtitleStyle = def.DefaultSubtitleStyle
		st.DefaultHdrMap = def.DefaultHdrMap
		var keys []string
		for _, k := range resetScopes {
			keys = append(keys, k...)
		}
		return copySettingKeys(&st.Settings, def.Settings, keys)
	// The three resets the settings page offers:
	// "player" (playback, subtitle style, HDR mapping, subtitle font, disc
	// menus), "app" (appearance, general, library) and "all".
	case "player":
		st.DefaultSubtitleStyle = def.DefaultSubtitleStyle
		st.DefaultHdrMap = def.DefaultHdrMap
		return copySettingKeys(&st.Settings, def.Settings, append(append(append([]string(nil), resetScopes["playback"]...), resetScopes["fonts"]...), resetScopes["lab"]...))
	case "app":
		return copySettingKeys(&st.Settings, def.Settings, append(append(append([]string(nil), resetScopes["appearance"]...), resetScopes["general"]...), resetScopes["library"]...))
	}
	keys, ok := resetScopes[scope]
	if !ok {
		return fmt.Errorf("unknown settings scope %q", scope)
	}
	return copySettingKeys(&st.Settings, def.Settings, keys)
}

// copySettingKeys copies the named JSON fields of def into s.
func copySettingKeys(s *SoftwareSettings, def SoftwareSettings, keys []string) error {
	cur, err := settingsMap(*s)
	if err != nil {
		return err
	}
	d, err := settingsMap(def)
	if err != nil {
		return err
	}
	for _, k := range keys {
		if v, ok := d[k]; ok {
			cur[k] = v
		} else {
			// An omitempty field at its zero value.
			delete(cur, k)
		}
	}
	raw, err := json.Marshal(cur)
	if err != nil {
		return err
	}
	var out SoftwareSettings
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	*s = out
	return nil
}

func settingsMap(s SoftwareSettings) (map[string]json.RawMessage, error) {
	raw, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	m := map[string]json.RawMessage{}
	return m, json.Unmarshal(raw, &m)
}
