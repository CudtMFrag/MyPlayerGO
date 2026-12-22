package main

import (
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"

	"github.com/WhiteBr1ck/MyPlayerGO/frontend"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/drives"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/fonts"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/mpv"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/service"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/store"
	"github.com/WhiteBr1ck/MyPlayerGO/internal/vfs"
)

func parseInitialMediaArg(args []string) string { return mediaArgIn(args, "") }

// mediaArgIn is the first argument naming an existing file or folder, a
// relative one taken from wd (a later launch's folder, "" for ours).
func mediaArgIn(args []string, wd string) string {
	for _, a := range args {
		if strings.HasPrefix(a, "-") || strings.TrimSpace(a) == "" {
			continue
		}
		if wd != "" && !filepath.IsAbs(a) {
			a = filepath.Join(wd, a)
		}
		if _, err := os.Stat(a); err == nil {
			return a
		}
	}
	return ""
}

// webviewArguments keep the page looking and moving the same on every PC,
// whatever Windows' "Animation effects" setting: smooth scrolling stays on
// and pages are not told to reduce motion.
const webviewArguments = "--enable-smooth-scrolling --force-prefers-no-reduced-motion --disable-features=OverlayScrollbar"

func main() {
	if code, ok := runCommand(os.Args[1:]); ok {
		os.Exit(code)
	}
	// A relaunch (an update, a data move) inherits the variable already set.
	if prev := os.Getenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS"); !strings.Contains(prev, webviewArguments) {
		os.Setenv("WEBVIEW2_ADDITIONAL_BROWSER_ARGUMENTS", strings.TrimSpace(prev+" "+webviewArguments))
	}

	// MPG_APP_NAME (tests) gives a second copy its own WebView2 profile,
	// window state and update cache.
	appName := "MyPlayerGO"
	if n := strings.TrimSpace(os.Getenv("MPG_APP_NAME")); n != "" {
		appName = n
	}
	mygo.App.SetName(appName)
	mygo.App.SetVersion(buildinfo.Version)
	installAppMenu()

	// One MyPlayerGO at a time: a later launch hands its command line (a
	// file opened from Explorer, or nothing) to the running one, which
	// plays it or shows its window (OnSecondInstance below), and exits.
	// Extra players (multiple players allowed) are that app's own processes.
	// An extra player (multiple players allowed): a player only, reading the
	// active account without ever writing it (the main process moves data
	// into accounts on its first launch). Only a complete request skips the
	// lock; a malformed one would otherwise run a second, writing main app.
	instanceReq, instanceMode := service.ParseInstanceArgs(os.Args[1:])
	if !instanceMode && slices.Contains(os.Args[1:], service.InstanceFlag) {
		return
	}
	if !instanceMode && !mygo.App.RequestSingleInstanceLock() {
		return
	}

	// Where the data lives (store.ResolveLayout); the main process first
	// finishes a data move or import started before a restart.
	portableRoot := store.ResolvePortableRoot()
	layout := store.ResolveLayout(portableRoot)
	var moveErr error
	if !instanceMode {
		layout, moveErr = store.ApplyPending(layout)
	}
	service.SetLayout(layout, moveErr)
	st := store.OpenManager(portableRoot, layout.DataDir, instanceMode)
	if st.MigrateErr != nil {
		log.Printf("moving the data into accounts failed (still using state.json): %v", st.MigrateErr)
	}
	// 网盘: OpenList starts when a drive is asked for, and ends with the app.
	cloud := drives.New(st.DataDir)
	cloud.On = func() bool { return service.DrivesOn(st) }
	drives.Default.Store(cloud)
	defer cloud.Close()

	fontIndexer := fonts.NewIndexer(filepath.Join(st.DataDir, "font-stage"))
	go fontIndexer.RebuildAll(st.Snapshot().FontFolders)

	gw, err := vfs.StartGateway(st)
	if err != nil {
		log.Fatalf("failed to start local VFS gateway: %v", err)
	}
	defer gw.Close()

	mpvCtrl := mpv.NewController(portableRoot, st, fontIndexer)

	// Check if launched directly with a file/BDMV/ISO argument -> separated standalone player mode!
	directFile := parseInitialMediaArg(os.Args[1:])
	standaloneMode := instanceMode || (directFile != "" && st.Snapshot().Settings.StandaloneOnOpen)

	api := service.NewAppAPI(st, fontIndexer, gw, mpvCtrl, standaloneMode)
	defer api.CloseFrameThumbs()
	if !instanceMode {
		cloud.Started = api.TidyDrives
	}
	mygo.Bind(api)
	service.StartDebugBridge(api)
	// AI 接入: the local agent API (when turned on); never in an extra player.
	if !instanceMode {
		// Server statuses from an earlier run say nothing about now.
		api.ResetServerStatus()
		service.StartAgentAPI(api)
		service.StartUpdater(api)
		service.StartDownloads(api)
		if layout.Installed {
			syncFileAssociation(st)
		}
	}

	if distFS, err := fs.Sub(frontend.Dist, "dist"); err == nil {
		mygo.SetFrontend(distFS)
	}

	// Apply saved theme source before opening windows
	switch st.Snapshot().Settings.Theme {
	case "light":
		mygo.Theme.SetSource(mygo.ThemeLight)
	case "dark":
		mygo.Theme.SetSource(mygo.ThemeDark)
	default:
		mygo.Theme.SetSource(mygo.ThemeSystem)
	}

	stopAndQuit := func() {
		if !mpvCtrl.IsRunning() {
			mygo.App.Quit()
			return
		}
		go func() {
			mpvCtrl.Stop()
			mygo.RunOnMain(mygo.App.Quit)
		}()
	}

	openMainWindow := func() *mygo.Window {
		// The saved theme from the first frame: the window's colour, and the
		// page's (index.html reads ?theme), so it never flashes the other one.
		theme := service.BootTheme(st.Snapshot().Settings.Theme)
		opts := mygo.WindowOptions{
			Title:           "MyPlayerGO",
			URL:             "/?theme=" + theme,
			Width:           1320,
			Height:          840,
			MinWidth:        960,
			MinHeight:       620,
			TitleBarStyle:   mygo.TitleBarHidden,
			TitleBarHeight:  46,
			BackgroundColor: service.WindowBackground(theme),
			StateKey:        "main",
			// Shown once the page has painted (OnReadyToShow below).
			Hidden: true,
		}
		if runtime.GOOS == "darwin" {
			opts.TrafficLightPosition = &mygo.Point{X: 12, Y: 14}
		}
		// The default look is drawn by the app itself, so it is identical on
		// every PC whatever its transparency setting; the system material is
		// an opt-in.
		if st.Snapshot().Settings.WindowMaterial == "system" {
			opts.Transparent = true
			opts.Vibrancy = mygo.VibrancyGlass
			opts.BackgroundColor = ""
		}
		win := mygo.NewWindow(opts)
		api.SetMainWindow(win)
		var shown sync.Once
		show := func() { shown.Do(win.Show) }
		win.OnReadyToShow(show)
		time.AfterFunc(3*time.Second, show)

		win.OnFileDrop(func(e *mygo.FileDropEvent) {
			if len(e.Paths) == 0 {
				return
			}
			p := e.Paths[0]
			service.FileDroppedEvent.Broadcast(map[string]string{
				"path":  p,
				"title": filepath.Base(p),
			})
		})

		// With 关闭时最小化到托盘 on, closing hides the window; the tray's
		// 退出 (or a quit) ends the app.
		win.OnClose(func(e *mygo.CloseEvent) {
			if service.HideToTray(api) {
				e.PreventDefault()
				win.Hide()
			}
		})
		win.OnClosed(func() {
			// Keep a film that is playing; the app ends with the player.
			if !service.HandOffToPlayer(api) {
				stopAndQuit()
			}
		})
		return win
	}
	service.SetMainWindowFactory(api, openMainWindow)

	mygo.Theme.OnUpdated(api.NotifyThemeUpdated)
	registerMacHooks(api, instanceMode)
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if runtime.GOOS == "darwin" && mpvCtrl.IsRunning() {
			e.PreventDefault()
			stopAndQuit()
			return
		}
		api.CloseFrameThumbs()
		service.MarkQuitting()
		service.AccountSyncOnQuit(api)
	})
	if instanceMode {
		api.SetInstance()
	}
	mygo.App.WhenReady(func() {
		if instanceMode {
			go func() { _, _ = api.PlayMedia(instanceReq) }()
			return
		}
		service.EnsureTray(api, stopAndQuit)
		api.StartAccountSync()
		if standaloneMode {
			// Opened from a file: only the player, no library window.
			go func() {
				_, _ = api.PlayMedia(mpv.PlayRequest{
					Path:       directFile,
					Title:      filepath.Base(directFile),
					ServerID:   "local",
					MediaID:    "file:" + directFile,
					Standalone: true,
				})
			}()
			return
		}

		openMainWindow()
		api.StartServerChecks()

		if directFile != "" {
			go func() {
				_, _ = api.PlayMedia(mpv.PlayRequest{
					Path:     directFile,
					Title:    filepath.Base(directFile),
					ServerID: "local",
					MediaID:  "file:" + directFile,
				})
			}()
		}
	})
	// A later launch: play the file it was given (in a new player when
	// multiple players are allowed and one plays), else show the library.
	// args are its arguments, without the program.
	mygo.App.OnSecondInstance(func(args []string, wd string) {
		if instanceMode {
			return
		}
		if f := mediaArgIn(args, wd); f != "" {
			go func() {
				_, _ = api.PlayMedia(mpv.PlayRequest{
					Path:      f,
					Title:     filepath.Base(f),
					ServerID:  "local",
					MediaID:   "file:" + f,
					NewWindow: true,
				})
			}()
			return
		}
		api.ShowMainWindow()
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
