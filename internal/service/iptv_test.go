package service

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/iptv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// The exported config keeps the store's fields at the top level (older
// builds import it as before) and adds 电视直播 under "iptv".
func TestConfigExportShape(t *testing.T) {
	st := store.State{FavoriteIDs: []string{"m1"}}
	ix := &iptv.State{Sources: []iptv.Source{{ID: "tv-1", Name: "A", URL: "http://x/a.m3u"}}, Favorites: []string{"c1"}, Recent: []string{}}
	raw, err := json.Marshal(struct {
		store.State
		iptvExport
	}{st, iptvExport{Iptv: ix}})
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}
	if _, ok := top["iptv"]; !ok {
		t.Fatalf("no iptv key: %s", raw)
	}
	var back store.State
	if err := json.Unmarshal(raw, &back); err != nil || len(back.FavoriteIDs) != 1 {
		t.Fatalf("store part = %+v, %v", back, err)
	}
	var in iptvExport
	if err := json.Unmarshal(raw, &in); err != nil || in.Iptv == nil || in.Iptv.Sources[0].URL != "http://x/a.m3u" {
		t.Fatalf("iptv part = %+v, %v", in.Iptv, err)
	}
	// An older export has no "iptv": nothing to import.
	var old iptvExport
	_ = json.Unmarshal([]byte(`{"settings":{}}`), &old)
	if old.Iptv != nil || strings.Contains(string(raw), `"lastError"`) {
		t.Fatal("unexpected")
	}
}
