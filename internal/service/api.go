package service

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/fonts"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/winx"
)

type BackendStatePayload struct {
	Servers              []store.MountServer          `json:"servers"`
	Shortcuts            []store.FolderShortcut       `json:"shortcuts"`
	FontFolders          []store.FontFolder           `json:"fontFolders"`
	Extensions           []store.ExtensionItem        `json:"extensions"`
	Profiles             []store.LocalProfile         `json:"profiles"`
	ActiveProfileID      string                       `json:"activeProfileId"`
	FavoriteIDs          []string                     `json:"favoriteIds"`
	History              []store.HistoryEntry         `json:"history"`
	Settings             store.SoftwareSettings       `json:"settings"`
	DefaultSubtitleStyle store.SubtitleStyleSettings  `json:"defaultSubtitleStyle"`
	DefaultHdrMap        store.HdrToneMappingSettings `json:"defaultHdrMap"`
	Pins                 []store.SidebarPin           `json:"pins"`
	SidebarOrder         []string                     `json:"sidebarOrder"`
	Watched              []string                     `json:"watched"`
	GatewayBase          string                       `json:"gatewayBase"`
	MpvVersion           string                       `json:"mpvVersion"`
	MpvAvailable         bool                         `json:"mpvAvailable"`
	PortableDir          string                       `json:"portableDir"`
}

type AppAPI struct {
	store   *store.Manager
	fonts   *fonts.Indexer
	gateway *vfs.Gateway
	mpv     *mpv.Controller
	subSync subSyncSession

	mu            sync.Mutex
	mainWin       *mygo.Window
	mainFactory   func() *mygo.Window
	standaloneApp bool
	// instance: this process is an extra player (multiple players allowed).
	instance bool
	player   *playerShell

	lastNowPlaying   NowPlaying
	lastNowPlayingAt time.Time
	frames           *frameThumbs

	// dl is the download queue (downloads.go), made on first use.
	dlOnce sync.Once
	dl     atomic.Pointer[downloads]
}

func NewAppAPI(st *store.Manager, fi *fonts.Indexer, gw *vfs.Gateway, mc *mpv.Controller, standalone bool) *AppAPI {
	api := &AppAPI{
		store:         st,
		fonts:         fi,
		gateway:       gw,
		mpv:           mc,
		standaloneApp: standalone,
	}

	i18n.SetLang(st.Snapshot().Settings.Language)
	api.setupPlex()
	api.migrateNFSPaths()
	// The OLED 暗室 preset is no longer published: its files go too.
	_ = os.RemoveAll(mpv.HdrPresetDir(st.DataDir, extOLEDRetired))
	api.syncExtensions()
	api.startFrameThumbs()
	if _, extra := ParseInstanceArgs(os.Args[1:]); !extra {
		api.dropTempSubs()
		api.dropExtLeftovers()
	}
	mc.OnState = api.onMpvState
	mc.OnExit = func(lastTime, dur float64, req mpv.PlayRequest) {
		api.recordHistory(req, lastTime, dur, true)
		api.downloadsObserve(mpv.LiveSnapshot{}) // playback over: downloads carry on
	}
	mc.OnFileEnded = func(lastTime, dur float64, req mpv.PlayRequest, _ string) {
		api.recordHistory(req, lastTime, dur, true)
	}
	vfs.HostKeyLearned = api.rememberHostKey
	mc.OnOSD = api.onMpvOSD
	mc.OnDiscFeature = api.discHandoff
	mc.OnLevel = api.emitAudioLevel
	mc.LevelWanted = api.levelWanted
	mc.OnEOF = func() {
		// A live channel that ends dropped: iptv.go reconnects it.
		if mc.Snapshot().Live {
			return
		}
		// A short title picked in a disc's menu (a test clip, an extra)
		// ends back in the menu, as on a disc player.
		if s := mc.Snapshot(); s.DiscFromMenu && s.Duration > 0 && s.Duration < 20*60 {
			go func() { _, _ = api.MpvSwitchDiscMode(true, "") }()
			return
		}
		// A song that ends goes on to the next one of its folder.
		if s := withAudio(mc.Snapshot()); s.Audio && queueHasNext() && api.skipFile(1) {
			return
		}
		if st.Snapshot().Settings.EndAction == "close" && !mc.Snapshot().DiscMenuMode {
			api.closePlayerWindow()
		}
	}
	return api
}

var (
	FileDroppedEvent    = mygo.NewEvent[map[string]string]("myplayergo:file-dropped")
	HistoryUpdatedEvent = mygo.NewEvent[[]store.HistoryEntry]("myplayergo:history-updated")
	WatchedUpdatedEvent = mygo.NewEvent[[]string]("myplayergo:watched-updated")
)

func (a *AppAPI) SetMainWindow(w *mygo.Window) {
	a.mu.Lock()
	a.mainWin = w
	a.mu.Unlock()
}

func (a *AppAPI) GetState() BackendStatePayload {
	st := a.store.Snapshot()
	return BackendStatePayload{
		Servers:              st.Servers,
		Shortcuts:            visibleShortcuts(st),
		FontFolders:          st.FontFolders,
		Extensions:           st.Extensions,
		Profiles:             st.Profiles,
		ActiveProfileID:      st.ActiveProfileID,
		FavoriteIDs:          st.FavoriteIDs,
		History:              visibleHistory(st.History, st),
		Settings:             st.Settings,
		DefaultSubtitleStyle: st.DefaultSubtitleStyle,
		DefaultHdrMap:        st.DefaultHdrMap,
		Pins:                 visiblePins(st),
		SidebarOrder:         st.SidebarOrder,
		Watched:              st.Watched,
		GatewayBase:          a.gateway.BaseURL,
		MpvVersion:           a.mpv.Version(),
		MpvAvailable:         a.mpv.Available(),
		PortableDir:          a.store.DataDir,
	}
}

func (a *AppAPI) SaveSettings(s store.SoftwareSettings) error {
	prev := a.store.Snapshot().Settings
	s.ScreenshotFolder = expandUserPath(s.ScreenshotFolder)
	s.DownloadDir = expandUserPath(s.DownloadDir)
	if runtime.GOOS == "windows" && s.FileAssociation != prev.FileAssociation {
		if exe, err := os.Executable(); err == nil {
			if err := winx.SetFileAssociation(s.FileAssociation, exe); err != nil {
				return err
			}
		}
	}
	err := a.store.Update(func(st *store.State) { st.Settings = s })
	i18n.SetLang(s.Language)
	a.emitPlayerPrefs()
	if s.EndAction != prev.EndAction && a.mpv.IsRunning() {
		_ = a.mpv.SetEndAction(s.EndAction)
	}
	a.updatePrefsChanged(prev, a.store.Snapshot().Settings)
	a.settingsChanged("")
	return err
}

func (a *AppAPI) SaveSubtitleDefaults(s store.SubtitleStyleSettings) error {
	defer a.settingsChanged("")
	return a.store.Update(func(st *store.State) { st.DefaultSubtitleStyle = s })
}

func (a *AppAPI) SaveHdrDefaults(h store.HdrToneMappingSettings) error {
	defer a.settingsChanged("")
	return a.store.Update(func(st *store.State) { st.DefaultHdrMap = h })
}

func (a *AppAPI) SetTheme(theme string) {
	src := mygo.ThemeSystem
	switch theme {
	case "light":
		src = mygo.ThemeLight
	case "dark":
		src = mygo.ThemeDark
	}
	mygo.Theme.SetSource(src)
	a.mu.Lock()
	mw := a.mainWin
	a.mu.Unlock()
	if mw != nil {
		mw.SetWindowButtonsTheme(src)
	}
	// The music screen follows the theme (also the OS theme, under 系统:
	// the library page calls this again when it changes).
	a.emitPlayerPrefs()
}

// NotifyThemeUpdated propagates an OS appearance change to open player windows.
func (a *AppAPI) NotifyThemeUpdated() {
	a.emitPlayerPrefs()
}

func (a *AppAPI) PickVideoFile() (string, error) {
	a.mu.Lock()
	mw := a.mainWin
	a.mu.Unlock()
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: mw,
		Title:  i18n.T("dialog.openMedia.title"),
		Filters: []mygo.FileFilter{
			{Name: i18n.T("dialog.openMedia.filterAll"), Extensions: []string{"mkv", "mp4", "m4v", "mov", "avi", "ts", "m2ts", "iso", "webm", "flv", "wmv", "mp3", "flac", "m4a", "aac", "alac", "wav", "aif", "aiff", "ape", "ogg", "oga", "opus", "wma", "dsf", "dff", "wv"}},
			{Name: i18n.T("dialog.openMedia.filterVideo"), Extensions: []string{"mkv", "mp4", "m4v", "mov", "avi", "ts", "m2ts", "iso", "webm", "flv", "wmv"}},
			{Name: i18n.T("dialog.openMedia.filterMusic"), Extensions: []string{"mp3", "flac", "m4a", "aac", "alac", "wav", "aif", "aiff", "ape", "ogg", "oga", "opus", "wma", "dsf", "dff", "wv"}},
			{Name: i18n.T("dialog.openMedia.filterAny"), Extensions: []string{"*"}},
		},
	})
	if err != nil || len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

func (a *AppAPI) PickFolder(title string) (string, error) {
	a.mu.Lock()
	mw := a.mainWin
	a.mu.Unlock()
	if title == "" {
		title = i18n.T("dialog.openFolder.title")
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:    mw,
		Title:     title,
		Directory: true,
	})
	if err != nil || len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

func (a *AppAPI) PickSubtitleFile() (string, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Title: i18n.T("dialog.openSub.title"),
		Filters: []mygo.FileFilter{
			{Name: i18n.T("dialog.openSub.filter"), Extensions: []string{"ass", "ssa", "srt", "vtt", "sup"}},
		},
	})
	if err != nil || len(paths) == 0 {
		return "", nil
	}
	return paths[0], nil
}

func (a *AppAPI) SaveServers(servers []store.MountServer) error {
	for i := range servers {
		servers[i] = vfs.NormalizeServer(servers[i])
	}
	err := a.store.Update(func(st *store.State) { st.Servers = servers })
	a.syncServerGone()
	return err
}

// UpsertServer adds a server or replaces the one with its ID, and returns
// it tidied (address recomputed, defaults applied).
func (a *AppAPI) UpsertServer(srv store.MountServer) (store.MountServer, error) {
	srv = vfs.NormalizeServer(srv)
	if srv.ID == "" {
		srv.ID = "srv-" + strconv.FormatInt(time.Now().UnixMilli(), 36)
	}
	// A synced server stops asking once its login is filled in.
	if srv.NeedsLogin && (srv.Username != "" || srv.Password != "" || srv.PrivateKey != "") {
		srv.NeedsLogin, srv.Status, srv.LastError = false, "idle", ""
	}
	err := a.store.Update(func(st *store.State) {
		for i := range st.Servers {
			if st.Servers[i].ID == srv.ID {
				st.Servers[i] = srv
				return
			}
		}
		st.Servers = append(st.Servers, srv)
	})
	return srv, err
}

// rememberHostKey saves an SFTP server's host key the first time the app
// connects to it (trust on first use).
func (a *AppAPI) rememberHostKey(id, fingerprint string) {
	_ = a.store.Update(func(st *store.State) {
		for i := range st.Servers {
			if st.Servers[i].ID == id && st.Servers[i].HostKey == "" {
				st.Servers[i].HostKey = fingerprint
			}
		}
	})
}

// DeleteServer removes a server. The one the account syncs through takes
// the account's cloud sync with it (the page asks first).
func (a *AppAPI) DeleteServer(id string) error {
	gone, _ := a.serverByID(id)
	err := a.store.Update(func(st *store.State) {
		out := st.Servers[:0]
		for _, s := range st.Servers {
			if s.ID != id {
				out = append(out, s)
			}
		}
		st.Servers = out
	})
	a.syncServerGone()
	if err == nil && vfs.IsDrive(gone) {
		forgetDrive(gone)
	}
	return err
}

// TestServer checks a server's address and credentials (it need not be
// saved yet).
func (a *AppAPI) TestServer(srv store.MountServer) vfs.TestResult {
	return vfs.TestServer(srv)
}

// ParseServerAddress splits a pasted address into the editor's fields.
func (a *AppAPI) ParseServerAddress(protocol, address string) store.MountServer {
	scheme, host, port, path := vfs.ParseAddress(protocol, address)
	return store.MountServer{Protocol: protocol, Scheme: scheme, Host: host, Port: port, Path: path}
}

func (a *AppAPI) serverByID(id string) (store.MountServer, bool) {
	for _, s := range a.store.Snapshot().Servers {
		if s.ID == id {
			return s, true
		}
	}
	return store.MountServer{}, false
}

// ListDirectory lists one folder of a server for the browser.
func (a *AppAPI) ListDirectory(serverID, path string) (vfs.Listing, error) {
	srv, ok := a.serverByID(serverID)
	if !ok {
		return vfs.Listing{}, errors.New(i18n.T("svc.err.serverNotFound"))
	}
	start := time.Now()
	l, err := vfs.ListDir(srv, a.gateway.BaseURL, path)
	a.markServer(serverID, err, int(time.Since(start).Milliseconds()), -1)
	if err != nil {
		if srv.NeedsLogin && !vfs.IsDrive(srv) {
			return vfs.Listing{}, errors.New(i18n.T("svc.err.needsLogin"))
		}
		return vfs.Listing{}, err
	}
	a.searchRecordListing("server", serverID, l) // search: names of what was listed
	return l, nil
}

// ListLocalDirectory lists a folder of a local shortcut.
func (a *AppAPI) ListLocalDirectory(shortcutID, path string) (vfs.Listing, error) {
	for _, sc := range a.store.Snapshot().Shortcuts {
		if sc.ID == shortcutID {
			l, err := vfs.ListLocalFolder(sc.Name, sc.Path, path)
			if err == nil {
				a.searchRecordListing("shortcut", shortcutID, l) // search: names of what was listed
			}
			return l, err
		}
	}
	return vfs.Listing{}, errors.New(i18n.T("svc.err.folderNotFound"))
}

// markServer records a server's last status after talking to it, and
// tells the pages when it changed.
func (a *AppAPI) markServer(id string, err error, latency int, items int) {
	changed := false
	_ = a.store.Update(func(st *store.State) {
		for i := range st.Servers {
			if st.Servers[i].ID != id {
				continue
			}
			before := st.Servers[i]
			if err != nil {
				st.Servers[i].Status = "error"
				st.Servers[i].LastError = vfs.Humanize(err, 0).Message
				if vfs.NeedsSignIn(err) {
					st.Servers[i].NeedsLogin = true
				} else if st.Servers[i].NeedsLogin && !vfs.IsDrive(st.Servers[i]) {
					st.Servers[i].LastError = needsLoginText(st.Servers[i])
				}
			} else {
				st.Servers[i].Status = "online"
				st.Servers[i].LastError = ""
				st.Servers[i].NeedsLogin = false // open to guests
				if latency >= 0 {
					st.Servers[i].LatencyMs = latency
				}
			}
			if items >= 0 {
				st.Servers[i].ItemCount = items
			}
			after := st.Servers[i]
			changed = before.Status != after.Status || before.LastError != after.LastError || before.NeedsLogin != after.NeedsLogin ||
				before.ItemCount != after.ItemCount
		}
	})
	if changed {
		a.emitServerStatus()
	}
}

// BrowseServer scans a server for the library wall.
func (a *AppAPI) BrowseServer(serverID, _ string) ([]vfs.MediaItem, error) {
	srv, ok := a.serverByID(serverID)
	if !ok {
		return []vfs.MediaItem{}, nil
	}
	if len(vfs.LibraryRoots(srv)) == 0 {
		// Nothing of it is in the library: a scan would ask the server
		// nothing (and once called that "online"). A refresh still checks
		// it: its root is listed, which records the status.
		if _, err := a.ListDirectory(serverID, "/"); err != nil {
			return []vfs.MediaItem{}, err
		}
		return []vfs.MediaItem{}, nil
	}
	items, err := vfs.Scan(srv, a.gateway.BaseURL, vfs.ScanLimit)
	a.markServer(serverID, err, -1, len(items))
	if err != nil {
		return []vfs.MediaItem{}, err
	}
	if items == nil {
		items = []vfs.MediaItem{}
	}
	tagShows(items)
	return items, nil
}

// listSingleServer scans srv's library folders for the library wall. A
// server with none in the library is not asked, and its status is left to
// the launch check and the browser (a scan that asked nothing marked
// unreachable servers online).
func (a *AppAPI) listSingleServer(srv store.MountServer) ([]vfs.MediaItem, error) {
	if len(vfs.LibraryRoots(srv)) == 0 {
		return []vfs.MediaItem{}, nil
	}
	items, err := vfs.Scan(srv, a.gateway.BaseURL, vfs.ScanLimit)
	a.markServer(srv.ID, err, -1, len(items))
	return items, err
}

// SaveSidebarOrder stores the order of the sidebar's pinned servers and
// folders (the page's keys, as shown). Keys of items the page doesn't show
// (a folder of another system) keep their place after those; keys of
// items that are gone are dropped.
func (a *AppAPI) SaveSidebarOrder(keys []string) error {
	return a.store.Update(func(st *store.State) {
		st.SidebarOrder = mergeSidebarOrder(*st, keys)
	})
}

// sidebarKeys are the keys of what the sidebar can list.
func sidebarKeys(st store.State) map[string]bool {
	ok := map[string]bool{}
	for _, s := range st.Servers {
		ok["server:"+s.ID] = true
	}
	for _, p := range st.Pins {
		ok["pin:"+p.ID] = true
	}
	for _, sc := range st.Shortcuts {
		ok["shortcut:"+sc.ID] = true
	}
	return ok
}

// mergeSidebarOrder puts keys first, then the saved keys keys left out,
// dropping duplicates and keys of items that are gone.
func mergeSidebarOrder(st store.State, keys []string) []string {
	ok := sidebarKeys(st)
	seen := map[string]bool{}
	out := []string{}
	for _, list := range [][]string{keys, st.SidebarOrder} {
		for _, k := range list {
			if ok[k] && !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out
}

// SavePins stores the folders pinned to the sidebar.
func (a *AppAPI) SavePins(pins []store.SidebarPin) error {
	if pins == nil {
		pins = []store.SidebarPin{}
	}
	return a.store.Update(func(st *store.State) {
		hidden := hiddenShortcuts(*st)
		st.Pins = withHidden(pins, st.Pins, func(p store.SidebarPin) bool { return !pinHere(p, hidden) }, func(p store.SidebarPin) string { return p.ID })
	})
}

func expandUserPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "~" || strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			if p == "~" {
				return h
			}
			return filepath.Join(h, p[2:])
		}
	}
	return p
}

func (a *AppAPI) SaveShortcuts(shortcuts []store.FolderShortcut) error {
	for i := range shortcuts {
		shortcuts[i].Path = expandUserPath(shortcuts[i].Path)
	}
	return a.store.Update(func(st *store.State) {
		st.Shortcuts = withHidden(shortcuts, st.Shortcuts, func(sc store.FolderShortcut) bool { return !localPathHere(sc.Path) }, func(sc store.FolderShortcut) string { return sc.ID })
	})
}

func (a *AppAPI) ScanFolder(folderPath, shortcutID string) ([]vfs.MediaItem, error) {
	items, err := vfs.ScanLocalDir(expandUserPath(folderPath), shortcutID)
	if err != nil {
		return []vfs.MediaItem{}, err
	}
	tagShows(items)
	return items, nil
}

func (a *AppAPI) ScanAllSources() []vfs.MediaItem {
	st := a.store.Snapshot()
	var all []vfs.MediaItem
	for _, sc := range st.Shortcuts {
		if (sc.SourceLabel == "本地" || sc.SourceLabel == "") && localPathHere(sc.Path) {
			if items, err := vfs.ScanLocalDir(sc.Path, sc.ID); err == nil {
				for i := range items {
					items[i].Library = sc.Name
					items[i].LibraryPath = sc.Path
				}
				all = append(all, items...)
			}
		}
	}
	// Servers are scanned at the same time, so one offline NAS does not
	// hold the others up.
	results := make([][]vfs.MediaItem, len(st.Servers))
	var wg sync.WaitGroup
	for i, srv := range st.Servers {
		wg.Add(1)
		go func(i int, srv store.MountServer) {
			defer wg.Done()
			if items, err := a.listSingleServer(srv); err == nil {
				results[i] = items
			}
		}(i, srv)
	}
	wg.Wait()
	for _, r := range results {
		all = append(all, r...)
	}
	tagShows(all)
	if all == nil {
		all = []vfs.MediaItem{}
	}
	a.saveLibraryCache(all)
	return all
}

// libraryCacheVersion 2: only folders the user added (tagged by library).
const libraryCacheVersion = 2

type libraryCache struct {
	Version int             `json:"version"`
	Gateway string          `json:"gateway"`
	Items   []vfs.MediaItem `json:"items"`
}

func (a *AppAPI) libraryCachePath() string {
	return filepath.Join(a.store.AccountDir(), "library-cache.json")
}

func (a *AppAPI) saveLibraryCache(items []vfs.MediaItem) {
	raw, err := json.Marshal(libraryCache{Version: libraryCacheVersion, Gateway: a.gateway.BaseURL, Items: items})
	if err == nil {
		_ = os.WriteFile(a.libraryCachePath(), raw, 0o644)
	}
}

// GetCachedLibrary returns the library as last indexed, at once, while a
// fresh scan runs; its gateway URLs are moved to this run's gateway.
func (a *AppAPI) GetCachedLibrary() []vfs.MediaItem {
	raw, err := os.ReadFile(a.libraryCachePath())
	if err != nil {
		return []vfs.MediaItem{}
	}
	var c libraryCache
	if json.Unmarshal(raw, &c) != nil || c.Items == nil || c.Version != libraryCacheVersion {
		return []vfs.MediaItem{}
	}
	if c.Gateway != "" && c.Gateway != a.gateway.BaseURL {
		for i := range c.Items {
			c.Items[i].StreamURL = strings.Replace(c.Items[i].StreamURL, c.Gateway, a.gateway.BaseURL, 1)
			c.Items[i].PosterURL = strings.Replace(c.Items[i].PosterURL, c.Gateway, a.gateway.BaseURL, 1)
			c.Items[i].BackdropURL = strings.Replace(c.Items[i].BackdropURL, c.Gateway, a.gateway.BaseURL, 1)
		}
	}
	return c.Items
}

func (a *AppAPI) AddFontFolder(folderPath string) (store.FontFolder, error) {
	folderPath = expandUserPath(folderPath)
	id := "ff-" + time.Now().Format("20060102150405")
	cnt, fams, err := a.fonts.ScanFolder(id, folderPath)
	if err != nil {
		return store.FontFolder{}, err
	}
	if fams == nil {
		fams = []string{}
	}
	ff := store.FontFolder{
		ID:        id,
		Path:      folderPath,
		Enabled:   true,
		Recursive: true,
		FontCount: cnt,
		Status:    "indexed",
		Families:  fams,
	}
	_ = a.store.Update(func(st *store.State) {
		st.FontFolders = append(st.FontFolders, ff)
	})
	return ff, nil
}

func (a *AppAPI) RescanFontFolder(folderID string) (store.FontFolder, error) {
	st := a.store.Snapshot()
	var target store.FontFolder
	for _, f := range st.FontFolders {
		if f.ID == folderID {
			target = f
			break
		}
	}
	if target.ID == "" {
		return store.FontFolder{}, os.ErrNotExist
	}
	cnt, fams, err := a.fonts.ScanFolder(target.ID, target.Path)
	if err != nil {
		return target, err
	}
	if fams == nil {
		fams = []string{}
	}
	target.FontCount = cnt
	target.Families = fams
	target.Status = "indexed"
	_ = a.store.Update(func(s *store.State) {
		for i := range s.FontFolders {
			if s.FontFolders[i].ID == folderID {
				s.FontFolders[i] = target
			}
		}
	})
	return target, nil
}

func (a *AppAPI) SaveFontFolders(folders []store.FontFolder) error {
	for i := range folders {
		folders[i].Path = expandUserPath(folders[i].Path)
	}
	err := a.store.Update(func(st *store.State) { st.FontFolders = folders })
	go a.fonts.RebuildAll(folders)
	return err
}

func (a *AppAPI) SaveFavorites(ids []string) error {
	return a.store.Update(func(st *store.State) { st.FavoriteIDs = ids })
}

func (a *AppAPI) SaveHistory(entries []store.HistoryEntry) error {
	return a.store.Update(func(st *store.State) {
		servers := serverIDs(*st)
		st.KeepWatched(st.History) // finished files stay watched without their entry
		st.History = withHidden(entries, st.History, func(h store.HistoryEntry) bool { return !historyHere(h, servers) }, func(h store.HistoryEntry) string { return h.MediaID })
	})
}

// SetWatched marks files watched or not (标记为已看 / 标记为未看). A media
// server's items are marked on the server instead (MSSetPlayed).
func (a *AppAPI) SetWatched(items []store.WatchedItem, on bool) error {
	err := a.store.Update(func(st *store.State) { st.SetWatched(items, on) })
	broadcastHistory(a, a.store.Snapshot().History)
	return err
}

func (a *AppAPI) SaveProfiles(profiles []store.LocalProfile, activeID string) error {
	// Switching to a cloud account syncs it (its editor syncs on save).
	kick := false
	err := a.store.Update(func(st *store.State) {
		old := map[string]store.LocalProfile{}
		for _, p := range st.Profiles {
			old[p.ID] = p
		}
		for i := range profiles {
			p := &profiles[i]
			o, had := old[p.ID]
			if !had {
				continue
			}
			// A page edits who the account is (display name, avatar,
			// signature) and 自动同步. Its username never changes, and its
			// folder and sync status are set by the cloud calls and the sync
			// (accountcloud.go), never by a page's (maybe older) copy.
			name, emoji, avatar, sig, autoOff := strings.TrimSpace(p.Name), p.Emoji, p.Avatar, cutSignature(p.Signature), p.AutoSyncOff
			*p = o
			if name != "" {
				p.Name = name
				p.Initials = strings.ToUpper(string([]rune(name)[:1]))
			}
			p.Emoji, p.Avatar, p.Signature, p.AutoSyncOff = emoji, avatar, sig, autoOff
		}
		if activeID != st.ActiveProfileID {
			for _, p := range profiles {
				kick = kick || (p.ID == activeID && p.SyncEnabled && hasSyncLocation(p))
			}
		}
		st.Profiles = profiles
		st.ActiveProfileID = activeID
	})
	if kick && !a.isInstance() {
		a.accountSyncSoon()
	}
	return err
}

func (a *AppAPI) SaveExtensions(exts []store.ExtensionItem) error {
	return a.saveExtensions(exts)
}

func (a *AppAPI) ExportConfig() (string, error) {
	a.mu.Lock()
	mw := a.mainWin
	a.mu.Unlock()
	dir := a.store.PortableRoot
	if runtime.GOOS == "darwin" {
		if h, err := os.UserHomeDir(); err == nil && h != "" {
			dir = filepath.Join(h, "Desktop")
		}
	}
	outPath, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent:      mw,
		Title:       i18n.T("dialog.exportConfig.title"),
		DefaultPath: filepath.Join(dir, "myplayergo-config.json"),
		Filters:     []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil || outPath == "" {
		return "", nil
	}
	// The active account with this PC's settings; 电视直播 keeps its own
	// file (iptv.go) and rides along under "iptv".
	raw, err := json.MarshalIndent(struct {
		store.State
		iptvExport
	}{a.store.Snapshot(), iptvExport{Iptv: a.iptvForExport()}}, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(outPath, raw, 0o644); err != nil {
		return "", err
	}
	return outPath, nil
}

func (a *AppAPI) ImportConfig() (BackendStatePayload, error) {
	a.mu.Lock()
	mw := a.mainWin
	a.mu.Unlock()
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent:  mw,
		Title:   i18n.T("dialog.importConfig.title"),
		Filters: []mygo.FileFilter{{Name: "JSON", Extensions: []string{"json"}}},
	})
	if err != nil || len(paths) == 0 {
		return a.GetState(), nil
	}
	raw, err := os.ReadFile(paths[0])
	if err != nil {
		return a.GetState(), err
	}
	var imported store.State
	if err := json.Unmarshal(raw, &imported); err != nil {
		return a.GetState(), err
	}
	// Into the active account (and this PC's settings); the accounts
	// themselves stay as they are.
	_ = a.store.Update(func(st *store.State) {
		imported.Profiles, imported.ActiveProfileID = st.Profiles, st.ActiveProfileID
		imported.Settings.AccountEnabled, imported.Settings.Onboarding = st.Settings.AccountEnabled, st.Settings.Onboarding
		*st = imported
	})
	a.importIptvConfig(raw)
	i18n.SetLang(imported.Settings.Language)
	a.emitPlayerPrefs()
	go a.fonts.RebuildAll(imported.FontFolders)
	return a.GetState(), nil
}

// --- mpv controls used by the player pages ---

func (a *AppAPI) MpvSetPause(paused bool) error              { return a.mpv.SetPause(paused) }
func (a *AppAPI) MpvSeek(sec float64, rel bool) error        { return a.mpv.Seek(sec, rel) }
func (a *AppAPI) MpvSetVolume(vol float64, muted bool) error { return a.mpv.SetVolume(vol, muted) }
func (a *AppAPI) MpvSetSpeed(speed float64) error            { return a.mpv.SetSpeed(speed) }
func (a *AppAPI) MpvSetTrack(kind string, id int) error      { return a.mpv.SetTrack(kind, id) }
func (a *AppAPI) MpvAddSubtitle(path string) error           { return a.mpv.AddSubtitle(path) }
func (a *AppAPI) MpvApplySubtitleStyle(s store.SubtitleStyleSettings) error {
	return a.mpv.ApplySubtitleStyle(s)
}
func (a *AppAPI) MpvSetAudioOptions(dev string, pass bool, delay int) error {
	return a.mpv.SetAudioOptions(dev, pass, delay)
}
func (a *AppAPI) MpvApplyHdrMap(h store.HdrToneMappingSettings) error {
	return a.mpv.ApplyHdrMap(h)
}

// HdrPresets are the installed HDR mapping presets (extensions).
func (a *AppAPI) HdrPresets() []mpv.HdrPreset       { return mpv.HdrPresets(a.store.DataDir) }
func (a *AppAPI) MpvSetAnalysisMode(m string) error { return a.mpv.SetAnalysisMode(m) }
func (a *AppAPI) MpvSetAnalysisOverlays(o mpv.AnalysisOverlays) error {
	return a.mpv.SetAnalysisOverlays(o)
}
func (a *AppAPI) MpvSetDoviEL(enabled bool) error { return a.mpv.SetDoviEL(enabled) }
func (a *AppAPI) MpvToggleOsdStats() error        { return a.mpv.ToggleOsdStats() }
func (a *AppAPI) MpvOpenBlurayMenu() error        { return a.mpv.OpenBlurayMenu() }
func (a *AppAPI) MpvSetChapter(idx int) error     { return a.mpv.SetChapter(idx) }

// ShowMainWindow brings the library window forward, creating it when the
// app was started as a standalone player.
func (a *AppAPI) ShowMainWindow() {
	if a.isInstance() {
		return // an extra player has no library window
	}
	a.mu.Lock()
	mw := a.mainWin
	factory := a.mainFactory
	a.mu.Unlock()
	if (mw == nil || mw.IsDestroyed()) && factory != nil {
		mw = factory()
		a.mu.Lock()
		a.mainWin = mw
		a.standaloneApp = false
		a.mu.Unlock()
	}
	if mw != nil && !mw.IsDestroyed() {
		if mw.IsMinimized() {
			mw.Restore()
		}
		mw.Show()
		mw.Focus()
	}
}

// SetMainWindowFactory gives the API a way to open the library window.
// (A function, not a method: bound methods must take JSON values.)
func SetMainWindowFactory(a *AppAPI, f func() *mygo.Window) {
	a.mu.Lock()
	a.mainFactory = f
	a.mu.Unlock()
}
