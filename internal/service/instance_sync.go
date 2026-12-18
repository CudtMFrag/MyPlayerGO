package service

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"strings"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// Extra players reuse the main process for what they can't keep themselves
// (their store is read-only): settings changed in one, and 观影票根 made in
// one, are sent over the instance link (instance_link.go); the main process
// saves them and tells its windows and the other players, which reload.

// SettingsState is what the pages follow when settings change in another
// player.
type SettingsState struct {
	Settings             store.SoftwareSettings       `json:"settings"`
	DefaultSubtitleStyle store.SubtitleStyleSettings  `json:"defaultSubtitleStyle"`
	DefaultHdrMap        store.HdrToneMappingSettings `json:"defaultHdrMap"`
}

var (
	// SettingsChangedEvent: settings changed in another process.
	SettingsChangedEvent = mygo.NewEvent[SettingsState]("myplayergo:settings-changed")
	// TicketsChangedEvent: the 票夹 changed in another process.
	TicketsChangedEvent = mygo.NewEvent[int64]("myplayergo:tickets-changed")
)

// settingsPatch is the settings fields an extra player changed (JSON field
// name → new value; null: back to the zero value).
type settingsPatch struct {
	Settings map[string]json.RawMessage `json:"settings,omitempty"`
	Subtitle map[string]json.RawMessage `json:"subtitle,omitempty"`
	Hdr      map[string]json.RawMessage `json:"hdr,omitempty"`
}

func (p settingsPatch) empty() bool {
	return len(p.Settings) == 0 && len(p.Subtitle) == 0 && len(p.Hdr) == 0
}

func diffSettings(before, after store.State) settingsPatch {
	return settingsPatch{
		Settings: diffFields(before.Settings, after.Settings),
		Subtitle: diffFields(before.DefaultSubtitleStyle, after.DefaultSubtitleStyle),
		Hdr:      diffFields(before.DefaultHdrMap, after.DefaultHdrMap),
	}
}

func fieldsOf(v any) map[string]json.RawMessage {
	m := map[string]json.RawMessage{}
	if b, err := json.Marshal(v); err == nil {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

// diffFields lists the JSON fields that differ (an omitted field that was
// set comes back as null).
func diffFields(before, after any) map[string]json.RawMessage {
	b, a := fieldsOf(before), fieldsOf(after)
	out := map[string]json.RawMessage{}
	for k, v := range a {
		if old, ok := b[k]; !ok || !bytes.Equal(old, v) {
			out[k] = v
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out[k] = json.RawMessage("null")
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// mergeFields sets the patched fields of *dst, keeping the others.
func mergeFields[T any](dst *T, patch map[string]json.RawMessage) error {
	if len(patch) == 0 {
		return nil
	}
	m := fieldsOf(*dst)
	for k, v := range patch {
		if string(v) == "null" {
			delete(m, k)
		} else {
			m[k] = v
		}
	}
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		return err
	}
	*dst = out
	return nil
}

func (a *AppAPI) settingsState() SettingsState {
	st := a.store.Snapshot()
	return SettingsState{Settings: st.Settings, DefaultSubtitleStyle: st.DefaultSubtitleStyle, DefaultHdrMap: st.DefaultHdrMap}
}

// applySettingsPatch saves settings an extra player changed (main process),
// then tells this process's windows and the other players.
func (a *AppAPI) applySettingsPatch(origin string, p settingsPatch) error {
	prev := a.store.Snapshot().Settings
	var merr error
	err := a.store.Update(func(st *store.State) {
		merr = errors.Join(mergeFields(&st.Settings, p.Settings), mergeFields(&st.DefaultSubtitleStyle, p.Subtitle), mergeFields(&st.DefaultHdrMap, p.Hdr))
	})
	if err == nil {
		err = merr
	}
	s := a.store.Snapshot().Settings
	i18n.SetLang(s.Language)
	a.emitPlayerPrefs()
	if s.EndAction != prev.EndAction && a.mpv.IsRunning() {
		_ = a.mpv.SetEndAction(s.EndAction)
	}
	a.updatePrefsChanged(prev, s)
	SettingsChangedEvent.Broadcast(a.settingsState())
	a.settingsChanged(origin)
	return err
}

// settingsChanged tells the extra players (all but origin) to reload the
// settings the main process saved.
func (a *AppAPI) settingsChanged(origin string) {
	if a.isInstance() {
		return
	}
	if h := theHubLoaded(); h != nil {
		h.broadcast("settings", origin)
	}
}

// settingsReload follows the settings the main process saved (an extra
// player).
func (a *AppAPI) settingsReload() {
	a.store.Reload()
	i18n.SetLang(a.store.Snapshot().Settings.Language)
	a.emitPlayerPrefs()
	SettingsChangedEvent.Broadcast(a.settingsState())
}

// ticketsChanged tells this process's windows and the extra players (all but
// origin) that the 票夹 changed (main process).
func (a *AppAPI) ticketsChanged(origin string) {
	TicketsChangedEvent.Broadcast(0)
	if h := theHubLoaded(); h != nil {
		h.broadcast("tickets", origin)
	}
}

// ticketsReload follows the 票夹 the main process saved (an extra player).
func (a *AppAPI) ticketsReload() {
	ts := a.tickets()
	ts.mu.Lock()
	ts.load()
	ts.mu.Unlock()
	TicketsChangedEvent.Broadcast(0)
}

// instanceTicketLink is the main process's channel when this is an extra
// player (nil otherwise).
func (a *AppAPI) instanceTicketLink() *instanceLink {
	if !a.isInstance() {
		return nil
	}
	return childLink.Load()
}

// portableImage makes an image address the main process can read: this
// process's own gateway is unknown to it, so such images go as data URLs.
func (a *AppAPI) portableImage(src string) string {
	if src == "" || a.gateway == nil || !strings.HasPrefix(src, a.gateway.BaseURL+"/") {
		return src
	}
	data, mime, err := a.fetchTicketImage(src)
	if err != nil {
		return ""
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// forwardTicketSave hands a pass made in an extra player to the main
// process, which keeps the 票夹.
func (a *AppAPI) forwardTicketSave(l *instanceLink, t Ticket, posterURL string) (Ticket, error) {
	isNew := t.ID == ""
	if isNew {
		posterURL = a.portableImage(posterURL)
		t.Logo = a.portableImage(t.Logo)
	}
	var saved Ticket
	if err := l.ask("/instance/ticket-save", map[string]any{"id": l.info.ID, "ticket": t, "poster": posterURL}, &saved); err != nil {
		return t, errors.New(i18n.T("ticket.err.save", err.Error()))
	}
	ts := a.tickets()
	if isNew {
		ts.markMade(saved.Path, a.mpv.CurrentRequest())
	}
	ts.mu.Lock()
	ts.load()
	ts.mu.Unlock()
	return saved, nil
}

// forwardTicketPrompt asks the main process's library window to offer the
// pass of the film this extra player just finished (its player closed).
func (a *AppAPI) forwardTicketPrompt(l *instanceLink, p TicketPrompt) {
	allowForeground(os.Getppid())
	_ = l.post("/instance/ticket-prompt", map[string]any{"id": l.info.ID, "prompt": p})
}

// forwardTicketOpen shows a pass in the main process's library window (an
// extra player's 查看).
func (a *AppAPI) forwardTicketOpen(l *instanceLink, id string) error {
	allowForeground(os.Getppid())
	return l.post("/instance/ticket-open", map[string]string{"id": l.info.ID, "ticket": id})
}
