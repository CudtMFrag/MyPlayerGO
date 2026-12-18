package service

import (
	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// PlayerDefaults are the subtitle style and HDR mapping, sent to the player
// pages when 恢复默认 changes them under an open player.
type PlayerDefaults struct {
	DefaultSubtitleStyle store.SubtitleStyleSettings  `json:"defaultSubtitleStyle"`
	DefaultHdrMap        store.HdrToneMappingSettings `json:"defaultHdrMap"`
}

var PlayerDefaultsEvent = mygo.NewEvent[PlayerDefaults]("myplayergo:player-defaults")

// SettingsReset puts one scope of the settings back to its defaults
// ("appearance", "general", "playback", "subtitle", "hdr", "fonts",
// "library", "lab" or "all"; see store.ResetSettings for what each covers
// and what is never touched), tells the open windows, and returns the new
// state for the library window. "agent" (AI 接入, data/agent.json) is the
// only scope that touches the agent API and its token; "all" leaves it.
func (a *AppAPI) SettingsReset(scope string) (BackendStatePayload, error) {
	if scope == "agent" {
		return a.GetState(), a.agentReset()
	}
	prev := a.store.Snapshot()
	var resetErr error
	err := a.store.Update(func(st *store.State) { resetErr = store.ResetSettings(st, scope) })
	if resetErr != nil {
		return a.GetState(), resetErr
	}
	if err != nil {
		return a.GetState(), err
	}
	next := a.store.Snapshot()
	i18n.SetLang(next.Settings.Language)
	a.emitPlayerPrefs()
	a.updatePrefsChanged(prev.Settings, next.Settings)
	if a.mpv.IsRunning() {
		if next.Settings.EndAction != prev.Settings.EndAction {
			_ = a.mpv.SetEndAction(next.Settings.EndAction)
		}
		if next.DefaultSubtitleStyle != prev.DefaultSubtitleStyle {
			_ = a.mpv.ApplySubtitleStyle(next.DefaultSubtitleStyle)
		}
		if next.DefaultHdrMap != prev.DefaultHdrMap {
			_ = a.mpv.ApplyHdrMap(next.DefaultHdrMap)
		}
	}
	if next.DefaultSubtitleStyle != prev.DefaultSubtitleStyle || next.DefaultHdrMap != prev.DefaultHdrMap {
		p := PlayerDefaults{DefaultSubtitleStyle: next.DefaultSubtitleStyle, DefaultHdrMap: next.DefaultHdrMap}
		for _, w := range a.playerWindows() {
			_ = PlayerDefaultsEvent.Emit(w, p)
		}
	}
	return a.GetState(), nil
}
