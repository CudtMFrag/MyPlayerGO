//go:build live

package vfs

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"testing"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// go test -tags live -run TestLiveSegments -v ./internal/vfs with
// MPG_STATE=<state.json>: what the configured Jellyfin / Emby servers say
// about a few episodes' intros and credits (read-only; no credentials or
// tokens are printed).
func TestLiveSegments(t *testing.T) {
	raw, err := os.ReadFile(os.Getenv("MPG_STATE"))
	if err != nil {
		t.Skip("MPG_STATE not set")
	}
	var st store.State
	if err := json.Unmarshal(raw, &st); err != nil {
		t.Fatal(err)
	}
	for _, srv := range st.Servers {
		if srv.Protocol != "Jellyfin" && srv.Protocol != "Emby" {
			continue
		}
		migrateServer(&srv)
		info, err := mbPublicInfo(srv)
		t.Logf("server %q %s: product=%q version=%q err=%v", srv.Name, srv.Protocol, info.ProductName, info.Version, err)
		if err != nil {
			continue
		}
		_ = mbCall(srv, func(s mbSession) error {
			q := url.Values{}
			q.Set("IncludeItemTypes", "Episode")
			q.Set("Recursive", "true")
			q.Set("Limit", os.Getenv("SEG_LIMIT"))
			q.Set("SortBy", os.Getenv("SEG_SORT"))
			q.Set("SortOrder", "Descending")
			var r struct {
				Items []mbItem `json:"Items"`
			}
			if err := mbGetJSON(srv, s, fmt.Sprintf("%s/Users/%s/Items?%s", mbBase(srv), s.userID, q.Encode()), &r); err != nil {
				t.Logf("  list: %v", err)
				return nil
			}
			for i, it := range r.Items {
				ep, err := MediaServerEpisodeSkip(srv, it.ID)
				t.Logf("  %s S%02dE%02d type=%s dur=%.0f chapters=%d source=%q segments=%v err=%v", it.SeriesName, it.ParentIndex, it.IndexNumber, ep.Type, ep.Duration, len(ep.Chapters), ep.Source, ep.Segments, err)
				for _, c := range ep.Chapters[:min(len(ep.Chapters), 12)] {
					t.Logf("     ch %7.1f %q %s", c.Start, c.Name, c.Marker)
				}
				if i == 0 {
					for _, p := range []string{"/MediaSegments/" + it.ID, "/Episode/" + it.ID + "/Timestamps", "/Episode/" + it.ID + "/IntroSkipperSegments", "/Episode/" + it.ID + "/IntroTimestamps/v1"} {
						st, body, err := mbGetRaw(srv, s, mbBase(srv)+p)
						if len(body) > 300 {
							body = body[:300]
						}
						t.Logf("  raw %s -> %d %s %v", p[:min(len(p), 20)], st, body, err)
					}
				}
			}
			return nil
		})
	}
}
