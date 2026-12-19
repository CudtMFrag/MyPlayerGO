package service

import (
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

// Plex: signing in with a Plex account (plex.tv's code page in the
// browser), finding the account's servers, and the favourites MyPlayerGO
// keeps for them (Plex has none).

const plexClientFile = "plex-client-id"

func (a *AppAPI) setupPlex() {
	p := filepath.Join(a.store.DataDir, plexClientFile)
	id := ""
	if raw, err := os.ReadFile(p); err == nil {
		id = strings.TrimSpace(string(raw))
	}
	if id == "" {
		id = vfs.NewPlexClientID()
		if !a.store.ReadOnly {
			_ = os.WriteFile(p, []byte(id+"\n"), 0o644)
		}
	}
	vfs.SetPlexClientID(id)
	vfs.PlexFavorites = func(serverID string) []string {
		var out []string
		prefix := serverID + "|"
		for _, f := range a.store.Snapshot().MSFavorites {
			if strings.HasPrefix(f, prefix) {
				out = append(out, f[len(prefix):])
			}
		}
		return out
	}
}

// PlexSignInStart begins signing in with a Plex account: the page opens
// AuthURL in the browser and asks PlexSignInCheck until it is confirmed.
func (a *AppAPI) PlexSignInStart() (vfs.PlexPin, error) {
	return vfs.PlexStartSignIn()
}

// PlexSignInCheck reports the account once the sign-in is confirmed (an
// empty token while it waits).
func (a *AppAPI) PlexSignInCheck(id int64) (vfs.PlexAccount, error) {
	return vfs.PlexCheckSignIn(id)
}

// PlexServers lists the servers a Plex account can use, each with the
// address that answered from here.
func (a *AppAPI) PlexServers(token string) ([]vfs.PlexServer, error) {
	return vfs.PlexServers(token)
}

// setPlexFavorite adds a Plex item to the favourites MyPlayerGO keeps, or
// removes it.
func (a *AppAPI) setPlexFavorite(serverID, id string, fav bool) error {
	key := serverID + "|" + id
	return a.store.Update(func(st *store.State) {
		i := slices.Index(st.MSFavorites, key)
		switch {
		case fav && i < 0:
			st.MSFavorites = append([]string{key}, st.MSFavorites...)
		case !fav && i >= 0:
			st.MSFavorites = slices.Delete(st.MSFavorites, i, i+1)
		}
	})
}
