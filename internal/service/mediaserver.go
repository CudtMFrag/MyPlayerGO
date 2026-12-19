package service

import (
	"errors"
	"strings"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// The Jellyfin / Emby pages: home rows, libraries, series, user data.

func (a *AppAPI) mediaServer(id string) (store.MountServer, error) {
	srv, ok := a.serverByID(id)
	if !ok {
		return srv, errors.New(i18n.T("svc.err.serverNotFound"))
	}
	if !vfs.IsMediaServer(srv.Protocol) {
		return srv, errors.New(i18n.T("svc.err.notMediaServer"))
	}
	return srv, nil
}

// MSHome returns a media server's home page.
func (a *AppAPI) MSHome(serverID string) (vfs.MSHome, error) {
	srv, err := a.mediaServer(serverID)
	if err != nil {
		return vfs.MSHome{}, err
	}
	h, err := vfs.MediaServerHome(srv, a.gateway.BaseURL)
	a.markServer(serverID, err, -1, -1)
	return h, err
}

// MSCounts returns how much a media server holds (films, series, episodes).
func (a *AppAPI) MSCounts(serverID string) (vfs.MSCounts, error) {
	srv, err := a.mediaServer(serverID)
	if err != nil {
		return vfs.MSCounts{}, err
	}
	return vfs.MediaServerCounts(srv)
}

// MSUser returns the signed-in user of a media server (name and avatar).
func (a *AppAPI) MSUser(serverID string) (vfs.MSUser, error) {
	srv, err := a.mediaServer(serverID)
	if err != nil {
		return vfs.MSUser{}, err
	}
	return vfs.MediaServerUser(srv, a.gateway.BaseURL)
}

// MSItems runs a query against a media server.
func (a *AppAPI) MSItems(serverID string, q vfs.MSQuery) (vfs.MSPage, error) {
	srv, err := a.mediaServer(serverID)
	if err != nil {
		return vfs.MSPage{Items: []vfs.MSItem{}}, err
	}
	return vfs.MediaServerItems(srv, a.gateway.BaseURL, q)
}

// MSItem returns one item.
func (a *AppAPI) MSItem(serverID, id string) (vfs.MSItem, error) {
	srv, err := a.mediaServer(serverID)
	if err != nil {
		return vfs.MSItem{}, err
	}
	return vfs.MediaServerItem(srv, a.gateway.BaseURL, id)
}

// MSSeasons lists a series' seasons.
func (a *AppAPI) MSSeasons(serverID, seriesID string) ([]vfs.MSItem, error) {
	srv, err := a.mediaServer(serverID)
	if err != nil {
		return []vfs.MSItem{}, err
	}
	return vfs.MediaServerSeasons(srv, a.gateway.BaseURL, seriesID)
}

// MSEpisodes lists a season's episodes.
func (a *AppAPI) MSEpisodes(serverID, seriesID, seasonID string) ([]vfs.MSItem, error) {
	srv, err := a.mediaServer(serverID)
	if err != nil {
		return []vfs.MSItem{}, err
	}
	return vfs.MediaServerEpisodes(srv, a.gateway.BaseURL, seriesID, seasonID)
}

// MSNextUp is the next episode of a series, or null.
func (a *AppAPI) MSNextUp(serverID, seriesID string) (*vfs.MSItem, error) {
	srv, err := a.mediaServer(serverID)
	if err != nil {
		return nil, err
	}
	return vfs.MediaServerNextUp(srv, a.gateway.BaseURL, seriesID)
}

// MSSimilar lists items like this one.
func (a *AppAPI) MSSimilar(serverID, id string) ([]vfs.MSItem, error) {
	srv, err := a.mediaServer(serverID)
	if err != nil {
		return []vfs.MSItem{}, err
	}
	return vfs.MediaServerSimilar(srv, a.gateway.BaseURL, id)
}

// MSGenres lists a library's genres.
func (a *AppAPI) MSGenres(serverID, parentID string) ([]string, error) {
	srv, err := a.mediaServer(serverID)
	if err != nil {
		return []string{}, err
	}
	return vfs.MediaServerGenres(srv, parentID)
}

// OpenExternal opens a web page (an item's IMDb or TMDB page) in the
// browser; only http(s) addresses.
func (a *AppAPI) OpenExternal(url string) error {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return errors.New(i18n.T("svc.err.webUrlOnly"))
	}
	return mygo.Shell.OpenExternal(url)
}

// SetCaptionDark draws the library window's caption buttons for a dark
// page (a film's page, whatever the app's theme), or for the app's theme.
func (a *AppAPI) SetCaptionDark(dark bool) {
	a.mu.Lock()
	w := a.mainWin
	a.mu.Unlock()
	if w == nil || w.IsDestroyed() {
		return
	}
	if dark {
		w.SetWindowButtonsTheme(mygo.ThemeDark)
	} else {
		w.SetWindowButtonsTheme(mygo.ThemeSystem)
	}
}

// MSPerson returns an actor's or a director's page.
func (a *AppAPI) MSPerson(serverID, id string) (vfs.MSPerson, error) {
	srv, err := a.mediaServer(serverID)
	if err != nil {
		return vfs.MSPerson{Links: []vfs.MSLink{}}, err
	}
	return vfs.MediaServerPerson(srv, a.gateway.BaseURL, id)
}

// MSSetPlayed marks an item watched or unwatched on the server.
func (a *AppAPI) MSSetPlayed(serverID, id string, played bool) error {
	srv, err := a.mediaServer(serverID)
	if err != nil {
		return err
	}
	return vfs.MediaServerSetPlayed(srv, id, played)
}

// MSSetFavorite adds an item to the server's favourites or removes it.
func (a *AppAPI) MSSetFavorite(serverID, id string, fav bool) error {
	srv, err := a.mediaServer(serverID)
	if err != nil {
		return err
	}
	if srv.Protocol == "Plex" {
		return a.setPlexFavorite(serverID, id, fav)
	}
	return vfs.MediaServerSetFavorite(srv, id, fav)
}
