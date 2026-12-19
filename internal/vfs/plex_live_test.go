//go:build live

package vfs

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
)

// A real Plex Media Server on this machine (Docker), reached from a network
// it lets in without a token: MPG_LIVE_PLEX is its address, MPG_LIVE_SHARE
// the local copy of its media.
//
//	go test -tags live -run TestLivePlex ./internal/vfs
func TestLivePlex(t *testing.T) {
	addr, share := os.Getenv("MPG_LIVE_PLEX"), os.Getenv("MPG_LIVE_SHARE")
	if addr == "" || share == "" {
		t.Skip("MPG_LIVE_PLEX / MPG_LIVE_SHARE not set")
	}
	u, _ := url.Parse(addr)
	port, _ := strconv.Atoi(u.Port())
	srv := NormalizeServer(store.MountServer{ID: "live-plex", Name: "Plex", Protocol: "Plex", Scheme: u.Scheme, Host: u.Hostname(), Port: port, Username: "tester", Password: "local-network"})
	st := store.NewManager(t.TempDir())
	_ = st.Update(func(s *store.State) { s.Servers = []store.MountServer{srv} })
	gw, err := StartGateway(st)
	if err != nil {
		t.Fatal(err)
	}
	defer gw.Close()
	oldTV := plexTVBase
	plexTVBase = "http://127.0.0.1:1" // no plex.tv account here
	defer func() { plexTVBase = oldTV }()

	r := TestServer(srv)
	t.Logf("connection test: %+v", r)
	if !r.OK || r.Version == "" {
		t.Fatal("connection test failed")
	}
	noTok := srv
	noTok.Password = ""
	if r := TestServer(noTok); !r.OK {
		t.Fatalf("without a token: %+v", r)
	}

	h, err := MediaServerHome(srv, gw.BaseURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("home: %d views, %d latest rows, resume %d, next up %d, featured %d", len(h.Views), len(h.Latest), len(h.Resume), len(h.NextUp), len(h.Featured))
	for _, v := range h.Views {
		t.Logf("  view %s %q %s items=%d episodes=%d", v.ID, v.Name, v.CollectionType, v.ItemCount, v.EpisodeCount)
	}
	if len(h.Views) != 2 || h.Views[0].ItemCount != 2 || h.Views[1].ItemCount != 1 || h.Views[1].EpisodeCount != 2 || len(h.Latest) != 2 {
		t.Fatal("home doesn't match the libraries")
	}

	// A library, sorted and filtered as the list page asks.
	for _, q := range []MSQuery{
		{ParentID: h.Views[0].ID, Types: []string{"Movie"}, SortBy: "added", SortOrder: "desc"},
		{ParentID: h.Views[0].ID, Types: []string{"Movie"}, SortBy: "name", Filters: []string{"unplayed"}},
		{ParentID: h.Views[0].ID, Types: []string{"Movie"}, SortBy: "premiere", SortOrder: "desc", Filters: []string{"played"}},
		{ParentID: h.Views[0].ID, Types: []string{"Movie"}, SortBy: "runtime", Filters: []string{"resumable"}},
		{ParentID: h.Views[0].ID, Types: []string{"Movie"}, SortBy: "random"},
		{Recursive: true, Types: []string{"Movie", "Series"}, SortBy: "name"},
		{Recursive: true, Types: []string{"Movie", "Series", "Episode"}, Search: "demo"},
	} {
		page, err := MediaServerItems(srv, gw.BaseURL, q)
		if err != nil {
			t.Fatalf("query %+v: %v", q, err)
		}
		names := []string{}
		for _, it := range page.Items {
			names = append(names, it.Type+":"+it.Name)
		}
		t.Logf("query sort=%s filters=%v search=%q: total %d %v", q.SortBy, q.Filters, q.Search, page.Total, names)
	}
	genres, err := MediaServerGenres(srv, "")
	t.Logf("genres %v %v", genres, err)

	// The film: details, streams, the file through its stream address.
	films, _ := MediaServerItems(srv, gw.BaseURL, MSQuery{ParentID: h.Views[0].ID, Types: []string{"Movie"}, SortBy: "name"})
	var film MSItem
	for _, it := range films.Items {
		if strings.Contains(it.Media.Path, "Ticket.Test.Film") {
			film = it
		}
	}
	if film.Media == nil {
		t.Fatalf("film not found: %+v", films.Items)
	}
	d, err := MediaServerDetail(srv, gw.BaseURL, film.ID)
	if err != nil || len(d.Sources) != 1 {
		t.Fatalf("detail: %+v %v", d, err)
	}
	for _, s := range d.Sources[0].Streams {
		t.Logf("  stream %s %s %dx%d ch=%d lang=%s range=%s", s.Type, s.Codec, s.Width, s.Height, s.Channels, s.Language, s.VideoRangeType)
	}
	local, _ := os.ReadFile(filepath.Join(share, "Movies", "Ticket Test Film (2024)", "Ticket.Test.Film.2024.mkv"))
	req, _ := http.NewRequest("GET", film.Media.StreamURL, nil)
	req.Header.Set("Range", "bytes=1000000-1999999")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 206 || !bytes.Equal(b, local[1000000:2000000]) {
		t.Fatalf("ranged read: %d, %d bytes", resp.StatusCode, len(b))
	}
	dl, err := PlexDownloadURL(srv, film.ID)
	if err != nil {
		t.Fatal(err)
	}
	resp, err = http.Get(dl)
	if err != nil {
		t.Fatal(err)
	}
	all, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(all, local) {
		t.Fatalf("download: %d bytes of %d", len(all), len(local))
	}

	// Its poster through the gateway (Plex makes one from the file).
	for _, img := range []string{film.PosterURL, gw.BaseURL + "/proxy/image/live-plex/" + film.ID + "?type=Primary"} {
		if img == "" {
			continue
		}
		resp, err := http.Get(img)
		if err != nil {
			t.Fatal(err)
		}
		n, _ := io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		t.Logf("image %s: %d %s %d bytes", img[strings.Index(img, "/proxy"):], resp.StatusCode, resp.Header.Get("Content-Type"), n)
	}

	// Progress and watched state go back to the server (Plex keeps no
	// resume point under a minute).
	if err := ReportPlayback(srv, film.ID, 90, false); err != nil {
		t.Fatal(err)
	}
	if err := ReportPlayback(srv, film.ID, 120, true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	it, _ := MediaServerItem(srv, gw.BaseURL, film.ID)
	t.Logf("after reporting 120 s: position %d, played %v", it.PositionSec, it.Played)
	if it.PositionSec < 115 || it.PositionSec > 125 {
		t.Errorf("resume point not saved on the server: %d", it.PositionSec)
	}
	h2, _ := MediaServerHome(srv, gw.BaseURL)
	t.Logf("continue watching now: %d", len(h2.Resume))
	if len(h2.Resume) == 0 {
		t.Error("the film doesn't show in continue watching")
	}
	if err := MediaServerSetPlayed(srv, film.ID, true); err != nil {
		t.Fatal(err)
	}
	if it, _ := MediaServerItem(srv, gw.BaseURL, film.ID); !it.Played {
		t.Error("not marked watched")
	}
	if err := MediaServerSetPlayed(srv, film.ID, false); err != nil {
		t.Fatal(err)
	}
	if it, _ := MediaServerItem(srv, gw.BaseURL, film.ID); it.Played {
		t.Error("still watched after unmarking")
	}

	// The show: seasons, episodes, next up, markers, folders, the home scan.
	shows, _ := MediaServerItems(srv, gw.BaseURL, MSQuery{ParentID: h.Views[1].ID, Types: []string{"Series"}})
	if len(shows.Items) != 1 {
		t.Fatalf("shows: %+v", shows)
	}
	show := shows.Items[0]
	seasons, err := MediaServerSeasons(srv, gw.BaseURL, show.ID)
	if err != nil || len(seasons) != 1 {
		t.Fatalf("seasons: %+v %v", seasons, err)
	}
	eps, err := MediaServerEpisodes(srv, gw.BaseURL, show.ID, seasons[0].ID)
	if err != nil || len(eps) != 2 || eps[0].EpisodeLabel != "S01E01" || eps[0].Media == nil {
		t.Fatalf("episodes: %+v %v", eps, err)
	}
	if all, _ := MediaServerEpisodes(srv, gw.BaseURL, show.ID, ""); len(all) != 2 {
		t.Fatalf("all episodes: %d", len(all))
	}
	_ = MediaServerSetPlayed(srv, eps[0].ID, true)
	next, err := MediaServerNextUp(srv, gw.BaseURL, show.ID)
	if err != nil || next == nil || next.ID != eps[1].ID {
		t.Fatalf("next up: %+v %v", next, err)
	}
	h3, _ := MediaServerHome(srv, gw.BaseURL)
	t.Logf("home next up after watching E01: %d", len(h3.NextUp))
	_ = MediaServerSetPlayed(srv, eps[0].ID, false)
	ep, err := MediaServerEpisodeSkip(srv, eps[1].ID)
	if err != nil || ep.Type != "Episode" || ep.Season != 1 || ep.Episode != 2 || ep.SeriesID != show.ID {
		t.Fatalf("episode skip info: %+v %v", ep, err)
	}
	t.Logf("episode markers: %+v (Plex Pass detects intros; none expected here)", ep.Segments)
	if list, err := MediaServerSeasonEpisodes(srv, show.ID, seasons[0].ID); err != nil || len(list) != 2 {
		t.Fatalf("season episodes: %+v %v", list, err)
	}
	l, err := ListDir(srv, gw.BaseURL, fmt.Sprintf("/%s/%s/%s", h.Views[1].ID, show.ID, seasons[0].ID))
	if err != nil || len(l.Entries) != 2 || len(l.Crumbs) != 4 {
		t.Fatalf("folders: %+v %v", l, err)
	}
	s2 := srv
	s2.LibraryPaths = []string{"/" + h.Views[0].ID, "/" + h.Views[1].ID}
	items, err := Scan(s2, gw.BaseURL, 200)
	if err != nil || len(items) != 4 {
		t.Fatalf("scan: %d %v", len(items), err)
	}
	if c, err := MediaServerCounts(srv); err != nil || c.Movies != 2 || c.Series != 1 || c.Episodes != 2 {
		t.Fatalf("counts: %+v %v", c, err)
	}
}
