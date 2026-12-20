# macOS Port Plan

This document covers the architecture for embedding `mpv` with HDR/EDR and Dolby Vision support in a pure-Go (`CGO_ENABLED=0`) macOS build of MyPlayerGO, followed by the remaining macOS work identified during Phase 1 and a recommended implementation order.

---

## 1. Embedding mpv on macOS (Pure Go, HDR/EDR + Dolby Vision)

### 1.1 Why Windows' out-of-process `--wid` cannot be reused

On Windows, MyPlayerGO spawns `mpv.exe` with `--wid=<HWND>` pointing at a disabled child window (`internal/winx/videohost_windows.go`) and controls it over a named pipe. On macOS, WindowServer does not allow another process to attach a view or layer to a foreign `NSWindow`/`NSView`, and mpv's CLI ignores `--wid` on macOS. An embedded macOS player must load **`libmpv`** in-process.

### 1.2 What `mygo` v0.10.0 exposes on macOS

Inspection of `github.com/egoist/mygo@v0.10.0` in the module cache shows:

- `w.NativeHandle()` (`window.go`, `internal/darwin/window.go`) returns `NSWindow*` (`uintptr(w.win)`). It does not return an `NSView*` or `WKWebView*` directly.
- Inside `createContent`, `mygo` assigns a plain `NSView` (`w.view`) as `nsWindow.contentView` and adds a single full-bounds subview `w.web` (`MyGoWebView`, a `WKWebView` subclass with `NSViewWidthSizable | NSViewHeightSizable`).
- When `BackgroundColor`, `Transparent`, or `Vibrancy` is set, `mygo` already executes `[w.web setValue:@NO forKey:@"drawsBackground"]` and, for opaque windows with a background color, sets `underPageBackgroundColor` to that color.
- `mygo` already depends on `github.com/ebitengine/purego` (v0.11.1, including `purego/objc`), which calls into C/Objective-C via Go's `runtime.cgocall` without CGo (`CGO_ENABLED=0`).

From `w.NativeHandle()` (`NSWindow*`) on the AppKit main thread (`mygo.RunOnMain`), MyPlayerGO can traverse `[nsWindow contentView]` and its `MyGoWebView` subview using `purego/objc`, without modifying `mygo`.

### 1.3 Calling `libmpv` via `purego`

`libmpv.2.dylib` (loaded from `@executable_path/../Frameworks/libmpv.2.dylib` via `purego.Dlopen`) exposes a small C API (`mpv/client.h`) whose functions (`mpv_create`, `mpv_set_option_string`, `mpv_set_option`, `mpv_initialize`, `mpv_command`, `mpv_command_async`, `mpv_set_property`, `mpv_get_property_string`, `mpv_observe_property`, `mpv_wait_event`, `mpv_wakeup`, `mpv_terminate_destroy`, `mpv_free`) take only scalars, C strings, and pointers — no structs by value.

Key runtime constraints when hosting `libmpv` in-process from Go:

1. **Main-thread deadlock avoidance**: mpv's macOS Vulkan context (`MacCommon` in `video/out/mac_common.swift`) calls `DispatchQueue.main.sync` during init, reconfig, and uninit. `mpv_initialize()`, `mpv_terminate_destroy()`, and VO-blocking calls must never run on the AppKit main thread (`mygo.RunOnMain`); run them on a background goroutine while `mygo.App.Run()` pumps the main run loop.
2. **Event loop without foreign-thread callbacks**: poll `mpv_wait_event(handle, timeout)` on a dedicated goroutine (safe because `purego` enters `runtime.cgocall` on darwin) and wake it with `mpv_wakeup(handle)` on shutdown, rather than registering a Go function with `mpv_set_wakeup_callback`.
3. **C numeric locale**: `libmpv` requires `LC_NUMERIC` to be `"C"`. Call `setlocale(LC_NUMERIC, "C")` via `purego` before `mpv_create()` in case AppKit/Foundation altered it.
4. **In-process JVM signal conflict (BD-J)**: loading `libmpv` in-process means `libbluray` will `dlopen` `libjvm.dylib` inside the Go process when a BD-J disc menu opens. HotSpot installs `SIGSEGV`/`SIGBUS` handlers that can conflict with Go's signal handlers under `CGO_ENABLED=0`. This must be tested early; mitigation options are preloading `libjsig.dylib` (signal chaining) or isolating BD-J menu playback if a conflict cannot be resolved cleanly.
5. **Helper processes**: `Probe`, `thumbnailer`, and `frameThumbs` can either continue using a bundled `mpv` CLI over Unix domain sockets (implemented in Phase 1) or use separate headless `libmpv` handles (`vo=null` / `vo=image`).

### 1.4 Rendering route comparison

| Aspect | Route A: `vo=libmpv` Render API (`MPV_RENDER_API_TYPE_OPENGL`) | Route B (Recommended): `vo=gpu-next` + `gpu-api=vulkan` + `gpu-context=macvk` (MoltenVK) + `--wid=<NSView*>` |
| --- | --- | --- |
| Graphics API on macOS | OpenGL 4.1 Core (deprecated by Apple; no compute shaders or SSBOs) | Vulkan translated to native Metal via MoltenVK (`CAMetalLayer`) |
| `gpu-next` / `libplacebo` | Supported in upstream master (`libmpv_gpu_next.c`), but constrained by OpenGL 4.1 | Native `libplacebo` Vulkan path |
| Compute shaders & SSBOs | **Unsupported** on macOS OpenGL 4.1 — breaks `internal/shaders/hdr_analysis.go` (`//!STORAGE`, `//!COMPUTE`), `internal/shaders/shaders.go` (`//!STORAGE`, `//!COMPUTE`), and `--hdr-compute-peak=yes` | Fully supported via MoltenVK -> Metal compute |
| HDR / EDR & `target-colorspace-hint` | **Broken**: `libmpv_gpu_next.c` has no swapchain/display colorspace negotiation (`target-colorspace-hint=yes` does not work); manual `CAOpenGLLayer` float16 + `wantsExtendedDynamicRangeContent` lacks `CAEDRMetadata` and still fails compute shaders | **Supported**: `MetalLayer` (`video/out/mac/metal_layer.swift`) uses `rgba16Float`/`bgr10a2Unorm`, `wantsExtendedDynamicRangeContent`, `colorspace` (`itur_2100_PQ`, `itur_2100_HLG`, `displayP3`), and `edrMetadata` (`CAEDRMetadata`) driven by MoltenVK's `VK_EXT_swapchain_colorspace` and `VK_EXT_hdr_metadata` |
| Dolby Vision (P5, P7 BL+EL+RPU, P8.1) & HDR10+ | Degraded / broken without compute shaders and proper EDR colorspace signaling | Full `libplacebo` reshaping, NLQ EL composition, dynamic tone mapping, and EDR passthrough |
| VideoToolbox zero-copy hwdec | Legacy GL interop (`hwdec_mac_gl.c`) | Zero-copy `CVPixelBuffer` -> `MTLTexture` -> `PL_HANDLE_MTL_TEX` (`video/out/hwdec/hwdec_vt_pl.m`) |
| Upstream readiness | Works unpatched on master, but fails MyPlayerGO's core HDR and shader requirements | Upstream master `macvk` does not yet implement `--wid`; upstream PR `mpv-player/mpv#19011` adds `--wid` embedding into a host `NSView` (also track `#18945` for NSScreen EDR reference luma and `#18952` for a future Vulkan render API) |

**Recommendation: Route B (`libmpv` + `vo=gpu-next` + `gpu-api=vulkan` + `gpu-context=macvk` + `wid=<NSView*>`).**

Route A is ruled out because macOS OpenGL 4.1 cannot run MyPlayerGO's `//!COMPUTE` / `//!STORAGE` GLSL shaders (`hdr_analysis.go`, `shaders.go`) or `--hdr-compute-peak=yes`, and `vo=libmpv` cannot negotiate display HDR colorspace via `--target-colorspace-hint=yes`. Route B preserves full `libplacebo` HDR/EDR, Dolby Vision, VideoToolbox zero-copy hwdec, and all custom compute shaders. Until upstream merges `mpv-player/mpv#19011`, the `macvk` `--wid` patch can be carried in `build/mpv/patches/` alongside the existing HTTP Blu-ray patch.

### 1.5 Transparent Web UI above video in the same window

On macOS, Core Animation can composite `WKWebView` directly **above** the video `NSView` inside the same `NSWindow`:

```
NSWindow (opaque, backgroundColor = #0b0b0d)
 └─ contentView (mygo's w.view, NSView)
     ├─ [bottom] videoHostView (NSView, wantsLayer = YES, frame = inset rect)
     │    └─ mpv macvk subview (MetalLayer / CAMetalLayer, EDR-enabled)
     └─ [top]    webView (mygo's MyGoWebView : WKWebView, full bounds,
                          drawsBackground = NO, underPageBackgroundColor = clearColor)
```

Implementation details:

- **View insertion**: on `mygo.RunOnMain`, allocate `videoHostView`, set `wantsLayer = YES`, and insert it with `[contentView addSubview:videoHostView positioned:NSWindowBelow relativeTo:webView]`. Set `[webView setUnderPageBackgroundColor:[NSColor clearColor]]` so `WKWebView` does not paint opaque backing behind transparent CSS areas.
- **Inset layout**: AppKit view coordinates are in **points** (DIPs, no manual DPI multiplication) with a **bottom-left** origin:
  - `x = insets.Left`, `y = insets.Bottom`
  - `width = max(1, contentW - insets.Left - insets.Right)`, `height = max(1, contentH - insets.Top - insets.Bottom)`
- **Input handling & overlay removal**: because `WKWebView` sits above `videoHostView` and receives all mouse, trackpad, scroll, and keyboard events, the separate transparent `/?mode=overlay` child window (`internal/service/player.go`) is not needed on macOS — popups, inspector, hover controls, and fullscreen HUD render in the single player page. Blu-ray menu pointer events already go through JS -> Go -> mpv `DiscNav` (`internal/mpv/controller.go`), so `--input-cursor=no` and `--input-vo-keyboard=no` work identically to Windows.
- **Window drag**: replace `winx.StartWindowDrag` on macOS with `[nsWindow performWindowDragWithEvent:[NSApp currentEvent]]` when the current event is a left mouse-down/drag.
- **Must verify by hand**:
  1. Confirm on an Apple Silicon XDR display that compositing a transparent `WKWebView` over an EDR `CAMetalLayer` preserves full EDR headroom (peak > 1.0) without clipping, flicker, or color shift during HUD fade-in/out.
  2. Note that covering `CAMetalLayer` with any non-hidden view disables macOS Direct-to-Display (DTD) scanout bypass. If fullscreen power efficiency is needed later, hide `webView` while controls are auto-hidden and unhide it via an AppKit mouse-tracking area on pointer movement.

---

## 2. Remaining macOS Work (Identified in Phase 1)

### 2.1 Playback & Media Backend

- **CoreAudio output**: `audio-device-list` uses `coreaudio/...` device identifiers rather than `wasapi/...`. Review `SetAudioOptions` (`internal/mpv/controller.go`) for CoreAudio behavior: macOS does not support HDMI HBR passthrough (TrueHD / DTS-HD MA), only legacy SPDIF/encoded AC3/DTS/EAC3 on capable hardware; multi-channel PCM decoding works natively.
- **VideoToolbox hwdec**: replace Windows-only `hwdecMode` defaults/enums (`d3d11va`, `d3d11va-copy` in `internal/store`, `internal/service/agent_actions.go`, and Settings UI) with platform-aware choices (`videotoolbox`, `videotoolbox-copy`, `auto-safe`, `no`) defaulting to `videotoolbox` on macOS.
- **GPU enhancement gating**: `d3d11vpp` (NVIDIA RTX VSR / RTX Video HDR, Intel VSR) and `winx.GPUAdapters()` (DXGI) are Windows-only. Hide hardware VSR controls on macOS while keeping Anime4K, HDR->SDR, and SDR->HDR (`libplacebo`) available.
- **Blu-ray / BD-J runtime**: `internal/mpv/bdj.go` (`hasJVMDLL`, `BDJValid`) checks `jre/bin/server/jvm.dll`. On macOS OpenJDK JREs place the shared library at `lib/server/libjvm.dylib` (or `Contents/Home/lib/server/libjvm.dylib`). Extension packages (`extcat`, `build/tools/extpack`) will need per-OS/arch BD-J artifacts (`darwin-arm64` / `darwin-amd64`).
- **HTTP Blu-ray capability probe**: `internal/mpv/httpdisc.go` scans `c.mpvExe` for `"Opening Blu-ray folder over HTTP."`; update it to scan `libmpv.2.dylib` when running in-process.
- **Bundled MediaInfo**: `internal/mediainfo/run.go` (`Locate`) checks only `MediaInfo.exe`; add macOS binary lookup (`runtime/mediainfo/mediainfo` inside bundle resources and `PATH`).
- **Disc read speed**: `internal/mpv/ioread_other.go` is currently a no-op stub; optionally implement with `proc_pid_rusage` (`ri_diskio_bytesread`) if disc-menu read rate display is desired.

### 2.2 OS Integration & Platform Stubs

- **Reveal in Finder**: `internal/service/downloads.go` (`DownloadReveal`) and `internal/service/tools.go` (`RevealInExplorer`) run `explorer.exe /select,<path>`. Split per-OS to run `open -R <path>` on macOS.
- **System dark/light theme**: `internal/service/theme_other.go` (`systemLight`) and `internal/service/datadir_other.go` (`appsUseLightTheme`) currently hardcode `true` (observed on launch as `?theme=light`). Query macOS appearance (`NSApp.effectiveAppearance` or `AppleInterfaceStyle`) on darwin.
- **Disk free space**: `internal/service/datadir_other.go` (`freeBytes`) returns `(0, false)`. Implement via `syscall.Statfs` on darwin/unix.
- **System proxy**: `internal/service/proxy_other.go` (`systemProxy`) currently returns `(nil, nil)`. On macOS, delegate to `CFNetworkCopyProxiesForURL` (note that `github.com/egoist/mygo/netproxy` already implements this with PAC support in the existing dependency tree).
- **Default download directory**: `internal/service/downloads_other.go` uses `~/Videos/MyPlayerGO`; macOS convention is `~/Movies/MyPlayerGO` (or `~/Downloads/MyPlayerGO`).
- **System subtitle fonts**: `internal/service/player.go` (`SubtitleFonts`) inspects `%WINDIR%\Fonts` and Windows filenames (`msyh.ttc`, `simhei.ttf`, etc.). On macOS, scan `/System/Library/Fonts`, `/Library/Fonts`, and `~/Library/Fonts` and offer standard macOS CJK families (`PingFang SC`, `Hiragino Sans GB`, `STHeiti`, `Songti SC`, `Kaiti SC`, plus Noto/Source Han if installed).
- **File opening from Finder**: wire `mygo.App.OnOpenFile` in `cmd/myplayergo/main.go` so double-clicking a media file or dropping it on the Dock icon opens playback (macOS delivers files via AppleEvents, not `os.Args` / `OnSecondInstance`).
- **Tray / menu bar icon & window lifecycle**: provide a monochrome template icon for the macOS menu bar (`internal/service/tray.go`), and align close-window behavior with macOS conventions (Dock icon click reopens the library window).
- **Title bar & traffic lights**: `TitleBarHidden` places macOS traffic-light buttons at top-left, while the current frontend assumes Windows caption controls at top-right. Add macOS left-side traffic-light padding and hide custom min/max/close buttons on darwin.

### 2.3 Frontend Local-Path Checks & Shortcuts

- **Local-path detection**:
  - `frontend/src/components/menus.ts` (`isLocalPath`)
  - `frontend/src/lib/downloads.ts` (`onThisPC`)
  - `frontend/src/views/HistoryView.tsx` (`Source`)
  - `internal/service/framethumbs.go` (`isLocalFile`)
  - All currently check `/^[a-zA-Z]:[\\/]/` or `\\`. On macOS, local paths begin with `/`, which collides with remote share paths (`/Movies/2024`). Decide locality from `serverId` (`!serverId || serverId === 'local'`) and absence of a URL scheme, preserving Windows behavior for drive/UNC paths.
- **macOS `Cmd` shortcuts and menu bar**:
  - `frontend/src/MainApp.tsx` already listens for `e.ctrlKey || e.metaKey`, but `frontend/src/components/player/PlayerChrome.tsx` checks `e.ctrlKey` only (`Cmd+W`, `Cmd+M`, `Cmd+P`, `Cmd+S` need `e.metaKey`).
  - Shortcut labels in `MainApp.tsx`, `SearchBar.tsx`, `ContextMenu.tsx`, and `PlayerChrome.tsx` hardcode `Ctrl …` and should render `⌘…` on macOS.
  - Install a proper macOS application menu via `mygo.App.SetMenu(...)` (App / File / Edit with `RoleCut`, `RoleCopy`, `RolePaste`, `RoleSelectAll` / Window) so standard macOS keybindings work reliably in `WKWebView`.

### 2.4 File Associations (`Info.plist`)

Windows registry registration (`winx.SetAssociations`) does not apply on macOS. Declare all supported video and audio formats statically in `MyPlayerGO.app/Contents/Info.plist`:

- `CFBundleDocumentTypes` entries covering the video/audio extensions from `internal/winx/assoc_windows.go` with `LSHandlerRank = Alternate` and `CFBundleTypeRole = Viewer`.
- `UTImportedTypeDeclarations` for formats without built-in macOS UTIs (e.g. `.mkv`, `.m2ts`, `.mts`, `.flac`, `.ape`, `.dsf`, `.dff`, `.wv`, `.iso`).
- LaunchServices indexes the declarations automatically when the `.app` is copied to `/Applications`. In Settings, hide the Windows registry toggle on macOS (or display a hint to set default apps via Finder's *Get Info -> Open With*).

### 2.5 Packaging (`.app` / `.dmg`), Signing & Notarization

- **Bundle layout**:
  ```
  MyPlayerGO.app/
    Contents/
      Info.plist
      MacOS/MyPlayerGO
      Frameworks/
        libmpv.2.dylib + relocated dependency dylibs (@loader_path / @rpath)
        libvulkan.1.dylib
        libMoltenVK.dylib
      Resources/
        MyPlayerGO.icns
        vulkan/icd.d/MoltenVK_icd.json
        runtime/mediainfo/mediainfo
        runtime/mpv/mpv                  (if helper CLI stays out-of-process)
  ```
  Point `VK_DRIVER_FILES` (and `VK_ICD_FILENAMES` for older loaders) at `Contents/Resources/vulkan/icd.d/MoltenVK_icd.json` before `mpv_initialize()`, and update `store.ResolvePortableRoot()` on macOS to locate `Contents/Resources` for read-only bundled assets while user data stays in `~/Library/Application Support/MyPlayerGO`.
- **Disk image**: package into a compressed `.dmg` with `hdiutil` (or `create-dmg`) and an `/Applications` symlink.
- **Code signing & notarization**:
  - Sign with a `Developer ID Application` certificate using `--options runtime --timestamp` (Hardened Runtime is required for Apple notarization via `xcrun notarytool submit` + `xcrun stapler staple`).
  - **BD-J Java entitlements**: sign the app binary (and bundled JRE binaries/dylibs) with:
    - `com.apple.security.cs.allow-jit = true` (required by HotSpot JIT)
    - `com.apple.security.cs.allow-unsigned-executable-memory = true` (required by OpenJDK JIT code cache)
    - `com.apple.security.cs.disable-library-validation = true` if the BD-J extension's `libjvm.dylib` is downloaded outside the bundle or signed under a third-party Team ID (if we sign our own macOS BD-J JRE package with the same Developer ID Team ID, library validation can remain enabled).
  - Sign strictly **inside-out**: every `.dylib` and helper executable in `Contents/Frameworks/` and `Contents/Resources/` first, then `Contents/MacOS/MyPlayerGO`, then `MyPlayerGO.app`, then sign/notarize/staple the `.dmg`.

### 2.6 Updater

`internal/update` currently matches Windows Inno Setup assets (`MyPlayerGO-Setup-<ver>.exe`) and caches under `%LOCALAPPDATA%` (`internal/service/appupdate.go`). On macOS:

- Store update metadata/downloads in `~/Library/Caches/MyPlayerGO/updates`.
- Either (a) add a macOS release asset (`MyPlayerGO-<ver>-darwin-arm64.zip`), verify SHA-256, and replace the `.app` bundle on quit via a detached helper when the bundle path is writable (falling back to opening the release page when read-only), or (b) integrate **Sparkle 2** (`Sparkle.framework` + EdDSA-signed `appcast.xml`) for native macOS update prompts and privileged `/Applications` replacement.

### 2.7 Producing the Patched macOS `mpv` / `libmpv` Build

The existing patch `build/mpv/patches/0001-stream_bluray-open-discs-served-over-HTTP.patch` is pure C using mpv's `stream` API and `libbluray` callbacks, with no Windows dependencies; it applies directly to macOS builds.

Recommended macOS build pipeline (GitHub Actions on `macos-15` / Apple Silicon runner, matching `.github/workflows/mpv.yml` structure):

1. Install build tools (`meson`, `ninja`, `pkg-config`, `cmake`, `nasm`, `python3`, Xcode Command Line Tools with Swift compiler for `video/out/mac/*.swift`).
2. Build and pin **`libbluray` 1.5.1** (must match the `libbluray-j2se-1.5.1.jar` version shipped by the BD-J extension), plus FFmpeg, `libplacebo`, `shaderc`/`spirv-cross`, `libass`, `freetype`, `harfbuzz`, `fribidi`, `uchardet`, `vulkan-loader`, and `MoltenVK` (with `MACOSX_DEPLOYMENT_TARGET=13.0` or `14.0` set consistently across all dependencies).
3. Clone `mpv-player/mpv` at a pinned commit and apply:
   - `build/mpv/patches/0001-stream_bluray-open-discs-served-over-HTTP.patch`
   - The `macvk` `--wid` embedding patch (`mpv-player/mpv#19011`, until merged upstream).
4. Configure mpv with Meson: `-Dlibmpv=true -Dcplayer=true -Dvulkan=enabled -Dlibplacebo=enabled -Dlibbluray=enabled -Dswift-build=enabled` (and VideoToolbox + CoreAudio enabled).
5. Verify the HTTP Blu-ray marker string (`"Opening Blu-ray folder over HTTP."`) is present in `libmpv.2.dylib` (and `mpv` if bundled).
6. Collect all non-system `.dylib` dependencies into a relocatable `Frameworks/` directory and rewrite install names / rpaths to `@loader_path` (using `dylibbundler` or an `otool -L` + `install_name_tool` script, mirroring mpv's `TOOLS/osxbundle.py`), then include `MoltenVK_icd.json` pointing to `../Frameworks/libMoltenVK.dylib`.

---

## 3. Recommended Implementation Order

1. **De-risk prototype (Phase 2a — highest risk first)**: build a patched `libmpv.2.dylib` (with HTTP Blu-ray + `macvk` `--wid` patch) on Apple Silicon and run a minimal pure-Go `mygo` + `purego` harness that creates a `videoHostView` under `WKWebView`, plays a 4K HDR10 + Dolby Vision P7/P8 + Anime4K + HDR-analysis test clip, and verifies on real XDR hardware:
   - no main-thread deadlock on init/resize/fullscreen/close,
   - EDR headroom preserved with transparent `WKWebView` above `MetalLayer`,
   - VideoToolbox zero-copy (`hwdec=videotoolbox`) active,
   - compute shaders (`hdr_analysis.go`, `shaders.go`, `hdr-compute-peak`) working,
   - in-process BD-J (`libjvm.dylib`) signal compatibility with Go `CGO_ENABLED=0`.
2. **macOS `libmpv` controller & `VideoHost` (Phase 2b)**: implement `internal/mpv` in-process `libmpv` backend for darwin, macOS `VideoHost` (`NSView` under `WKWebView` + `performWindowDragWithEvent:`), remove the separate overlay window on darwin, wire CoreAudio + VideoToolbox defaults, and gate `d3d11vpp` features.
3. **Desktop polish & cross-platform fixes (Phase 3)**: fix local-path checks (`serverId`-based) in frontend + `framethumbs.go`, `open -R` Reveal in Finder, system theme/proxy/free-space/fonts/download-dir, `Cmd` shortcuts + `mygo.App.SetMenu` + `OnOpenFile`, macOS traffic-light titlebar layout, and macOS `mediainfo`/BD-J JRE detection.
4. **Packaging, signing, notarization & updater (Phase 4)**: CI workflow for macOS `libmpv` + `.app`/`.dmg` bundle, `Info.plist` file associations, inside-out Developer ID signing with JIT entitlements + notarization, macOS BD-J extension zip, and macOS auto-updater.

---

## 4. Phase 2 Status (In-Process `libmpv` Playback & `.app` Bundle)

### 4.1 What Was Built

- **Patched `libmpv` build (`build/mpv/macos/`)**:
  - `build/mpv/macos/build-libmpv.sh` and `build/mpv/macos/README.md` build `libmpv.2.dylib` and the `mpv` CLI helper from pinned `mpv-player/mpv` master (`ec87451370`, `v0.42.0-296-gec8745137`) against Homebrew dependencies (`ffmpeg` 9.1, `libplacebo` 7.387.0, `molten-vk` 1.4.2, `vulkan-loader` 1.4.370.0, `libass` 0.17.5, `luajit`, `libbluray` 1.5.0, `uchardet`, `little-cms2`).
  - Patches applied:
    1. `build/mpv/patches/0001-stream_bluray-open-discs-served-over-HTTP.patch` (HTTP Blu-ray support; marker `"Opening Blu-ray folder over HTTP."` verified in `libmpv.2.dylib` and `mpv`).
    2. `build/mpv/macos/patches/0002-mac-vulkan-wid-embedding.patch` (vendored upstream PR `mpv-player/mpv#19011`, adding `--wid=<NSView*>` embedding to `macvk`).
    3. `build/mpv/macos/patches/0003-mac-displaylink-fallback.patch` (falls back from `CVDisplayLinkCreateWithActiveCGDisplays` to `CVDisplayLinkCreateWithCGDisplay` when the former fails — observed returning `-6661` on macOS 27.2 — and guards `MacCommon.swapBuffer()` against waiting forever when `link == nil`).
- **macOS `VideoHost` (`internal/winx/winx_darwin.go`, `videohost_other.go`)**:
  - Pure-Go (`CGO_ENABLED=0`) Objective-C calls via `github.com/ebitengine/purego` and `purego/objc`.
  - Creates a retained, layer-backed `NSView` inserted into `NSWindow.contentView` below `mygo`'s `WKWebView`, clears `drawsBackground` and `underPageBackgroundColor` on the `WKWebView`, lays out the video view in AppKit points (handling flipped/unflipped coordinates and `backingScaleFactor`), updates off-main-thread calls asynchronously on the main thread without blocking, and implements `StartWindowDrag` via `performWindowDragWithEvent:`.
- **In-process `libmpv` controller (`internal/mpv/libmpv_darwin.go`, `backend.go`, `controller.go`)**:
  - Loads `libmpv.2.dylib` via `purego.Dlopen`, configures `VK_DRIVER_FILES`/`VK_ICD_FILENAMES` for bundled `MoltenVK_icd.json`, sets `LC_NUMERIC=C`, maps default Windows `hwdecMode` (`d3d11va` -> `videotoolbox`, `d3d11va-copy`/`auto-copy` -> `videotoolbox-copy`, `software` -> `no`), and stores generated runtime shaders under `DataDir` instead of writing inside the `.app` bundle.
  - Passes `--vo=gpu-next --gpu-api=vulkan --gpu-context=macvk --wid=<NSView*> --input-ipc-server=<unix-sock>` via `mpv_set_option_string`, connects the existing dual-connection JSON IPC (`cmdConn` + `eventConn`), issues `loadfile`, and runs a dedicated `mpv_wait_event` goroutine that owns `mpv_terminate_destroy` strictly off the AppKit main thread.
  - `HTTPDiscs()` scans `libmpv.2.dylib` on macOS; the bundled `mpv` CLI helper in `Contents/MacOS/mpv` continues to power `Probe`, `thumbnailer`, and `frameThumbs`.
- **Unified single-window player UI (`internal/service/player*.go`, `cmd/myplayergo/main.go`, `frontend/index.html`, `frontend/src/App.tsx`, `PlayerApp.tsx`, `PlayerChrome.tsx`)**:
  - Skips creating the separate transparent `/?mode=overlay` child window on macOS (`/?mode=player&unified=1`), keeps the video container and document surface transparent so the `MetalLayer` shows through, renders cards/tooltips/scrub previews/stats/HUD directly inside the player page in both windowed and fullscreen modes, pads the windowed top bar for macOS left traffic lights (`--mygo-titlebar-inset-left`), and keeps `mpvCtrl.Stop()` off the AppKit main thread on window/app quit.
- **Self-contained macOS `.app` bundle (`scripts/build-macos-app.sh`)**:
  - Builds the frontend and `CGO_ENABLED=0 GOOS=darwin GOARCH=arm64` binary with `buildinfo.Version` from `VERSION`, generates `MyPlayerGO.icns` from `assets/brand/logo-dark.png`, writes `Info.plist` (`io.github.whitebr1ck.myplayergo`), copies and relocates all 43 non-system dylibs (`libmpv.2.dylib`, `libMoltenVK.dylib`, `libvulkan.1.dylib`, FFmpeg, `libplacebo`, `libass`, `libbluray`, etc.) into `Contents/Frameworks/` with `@loader_path` / `@executable_path/../Frameworks` install names and zero remaining Homebrew paths, writes `Contents/Resources/vulkan/icd.d/MoltenVK_icd.json`, and ad-hoc code signs inside-out (~96 MB total).

### 4.2 Verified Working

- **SDR H.264 1080p** and **HDR10 HEVC Main10 (PQ, BT.2020, mastering display + MaxCLL/MaxFALL)** local playback inside the player window via `AppAPI.PlayMedia`:
  - `current-vo=gpu-next`, `gpu-api=vulkan`, `current-gpu-context=macvk`, `hwdec-current=videotoolbox` (zero-copy `nv12` / `p010`), `display-fps=120` Hz, `frame-drop-count=0` over 20 s steady playback on Apple Silicon.
  - HDR10 output negotiates `video-target-params` `primaries=bt.2020`, `gamma=pq`, `sig-peak=4.926`, `max-luma=1000`, and activates `MetalLayer` `Colorspace: ITUR_2100_PQ`, `HDR: active`, `CAEDRMetadata` (`0.0001..1000 nits`).
- Transparent `WKWebView` controls above the video view in windowed and fullscreen modes; no separate overlay window on macOS.
- Window resize / maximize / unmaximize and native macOS fullscreen transitions keep `osd-dimensions` synchronized to the reported insets (and zero insets in fullscreen) without crash or deadlock.
- Closing the player window terminates `libmpv` and destroys the `NSView` cleanly; reopening another file starts a fresh session.
- `ProbeMedia` and `PlayerThumbnail` (scrub preview frames) work using the bundled `mpv` CLI helper.
- Both macOS (`CGO_ENABLED=0`) and Windows (`GOOS=windows GOARCH=amd64 CGO_ENABLED=0`) builds, `go vet`, and `go test ./internal/...` pass.

### 4.3 Known Gaps & Next Steps (Phase 3 & Phase 4)

- **Settings UI & platform gating**: Settings still displays Windows `hwdecMode` labels (`d3d11va` is mapped to `videotoolbox` in `internal/mpv` on darwin, but the Settings dropdown and Windows-only `d3d11vpp` enhancement toggles have not yet been adapted for macOS).
- **Library window & OS integration (Phase 3)**: local-path checks (`/` vs drive letters) in frontend/framethumbs, library window traffic-light inset, macOS `Cmd` shortcut labels and native application menu (`SetMenu` / `OnOpenFile`), system dark/light theme detection (`theme_other.go`), Reveal in Finder (`open -R`), system proxy, disk free space (`Statfs`), macOS CJK subtitle font discovery, `~/Movies/MyPlayerGO` default download folder, monochrome tray template icon, and bundled `mediainfo`.
- **Blu-ray / BD-J on macOS**: Homebrew currently provides `libbluray` 1.5.0 rather than pinned 1.5.1, `bdj.go` still checks for Windows `jvm.dll`, and in-process HotSpot `libjvm.dylib` signal chaining under `CGO_ENABLED=0` has not yet been tested.
- **Distribution (Phase 4)**: `Info.plist` file associations (`CFBundleDocumentTypes` / `UTImportedTypeDeclarations`), Developer ID code signing + Hardened Runtime + Apple notarization, `.dmg` packaging, CI workflow, and macOS auto-updater.
- **Manual visual check pending**: visual inspection on an XDR display for EDR highlight brightness, HUD readability/fade over HDR video, and real Dolby Vision / Anime4K / HDR-analysis compute-shader playback.

---

## 5. Phase 3 Status (Desktop Polish, MediaInfo, BD-J 1.5.1 & Auto-Updater)

### 5.1 Completed in Phase 3

1. **Sidebar & page switch width bounce fix (`frontend/src/index.css`)**:
   - **Cause**: On macOS `WKWebView` with overlay scrollbars enabled, WebKit ignores `scrollbar-gutter: stable` while still reserving layout width for custom `::-webkit-scrollbar` rules (`10px` on `.main-scroll`, `8px` on `.side-scroll`) whenever content overflows. The `.anim-page` entrance keyframe (`translate3d(0, 8px, 0)`) temporarily expanded `.main-scroll`'s `scrollHeight` past `clientHeight`, allocating a `10px` scrollbar during the 300 ms transition and snapping width back afterward (and shifting `10px` between short and tall tabs).
   - **Fix**: Set `overflow-y: scroll` on `.main-scroll`, `.side-scroll`, `.iptv-rail`, and `.iptv-pane` (thumb stays transparent until hovered/scrolled; `.scroll-area` remains `overflow-y: auto` so popovers and Windows behavior stay unchanged).
2. **Light macOS app icon (`scripts/build-macos-app.sh`)**:
   - Switched icon source from `assets/brand/logo-dark.png` to `assets/brand/logo-light.png` and rendered an 824×824 rounded-square body centered on a 1024×1024 sRGB canvas (100 px margin per side with subtle downward drop shadow) via CoreGraphics before generating all `.iconset` resolutions and `MyPlayerGO.icns`.
3. **Library window traffic lights, system appearance & disk free space (`internal/winx/winx_darwin.go`, `internal/service/theme_darwin.go`, `datadir_darwin.go`, `cmd/myplayergo/main.go`, `frontend/src/components/Sidebar.tsx`, `MainApp.tsx`, `Onboarding.tsx`)**:
   - Positioned macOS traffic-light buttons (`X: 12, Y: 14`) in the library window and added a macOS-only top drag spacer (`var(--mygo-titlebar-controls-bottom, 0px)`) above the sidebar brand row (collapsing automatically in fullscreen) while keeping top-right padding balanced.
   - Implemented live macOS dark/light appearance detection (`NSUserDefaults` `AppleInterfaceStyle`) wired to `mygo.Theme.OnUpdated`, and implemented `freeBytes` via `syscall.Statfs`.
4. **macOS `⌘` shortcuts, native menu bar & Dock/OpenFile hooks (`cmd/myplayergo/menu_darwin.go`, `main.go`, `frontend/src/lib/bridge.ts`, `MainApp.tsx`, `PlayerChrome.tsx`, `SearchBar.tsx`, `ContextMenu.tsx`, `SettingsView.tsx`, `HomeView.tsx`, `i18n/`)**:
   - Installed native macOS menus via `mygo.App.SetMenu` (`RoleAppMenu`, `RoleEditMenu` so `⌘C`/`⌘V`/`⌘X`/`⌘A`/`⌘Z` work in `WKWebView` inputs, and `RoleWindow` with `⌘M` left unbound so `⌘M` reaches Blu-ray menu toggle).
   - Added `isMacOS()`, `modKbd()`, and `hasModKey()` helpers so macOS displays `⌘` instead of `Ctrl` and accepts Command chords across library and player views (Windows unchanged).
   - Wired `mygo.App.OnActivate` (Dock click reopens the library window) and `mygo.App.OnOpenFile` (Finder open / Dock drop).
5. **macOS playback settings (`frontend/src/views/SettingsView.tsx`, `EnhancePanel.tsx`, `types/app.ts`, `internal/mpv/libmpv_darwin.go`, `agent_actions.go`, `i18n/`)**:
   - Offered macOS-native hardware decoding options (`VideoToolbox` / `自动` (`Auto`) / `关闭` (`Off`)), mapping legacy `d3d11va` to `videotoolbox`, and hid Windows-only `d3d11vpp` / RTX / Intel VSR controls on macOS.
6. **Local paths, Finder reveal, system proxy, download folder & macOS CJK fonts (`frontend/src/components/menus.ts`, `lib/downloads.ts`, `views/HistoryView.tsx`, `internal/service/framethumbs.go`, `reveal_darwin.go`, `downloads_darwin.go`, `proxy_darwin.go`, `subfonts_darwin.go`, `player.go`)**:
   - Distinguished local vs. remote paths using `serverId` (`!serverId || serverId === 'local'`) so POSIX `/` paths work locally without misclassifying SMB/WebDAV remote paths.
   - Implemented "在访达中显示" / "Reveal in Finder" (`open -R`), default download folder `~/Movies/MyPlayerGO`, macOS system proxy resolution via `mygo/netproxy` (`CFNetworkCopyProxiesForURL` + PAC), and macOS CJK subtitle font discovery across `/System/Library/Fonts`, `/Library/Fonts`, `~/Library/Fonts`, and `/System/Library/AssetsV2/com_apple_MobileAsset_Font*`.
7. **Bundled MediaInfo CLI (`internal/mediainfo/run.go`, `scripts/build-macos-app.sh`)**:
   - Bundled `mediainfo` CLI and its BSD-2-Clause `LICENSE` under `Contents/Resources/runtime/mediainfo/` with all non-system dylibs (`libmediainfo`, `libzen`, etc.) relocated into `Contents/Frameworks/`, and updated `mediainfo.Locate` to search the bundle resources on macOS.
8. **Blu-ray menus (BD-J) with `libbluray` 1.5.1 (`build/mpv/macos/build-libmpv.sh`, `internal/mpv/bdj.go`, `internal/extcat/`, `build/tools/extpack/`, `internal/service/extensions.go`)**:
   - Built `libbluray` 1.5.1 from source in `build-libmpv.sh` (plus `libbluray-j2se-1.5.1.jar` and `libbluray-awt-j2se-1.5.1.jar` when JDK + Ant are installed) and linked `libmpv` against it rather than Homebrew's 1.5.0.
   - Added an optional `platform` field to `extcat` (`PlatformSpecific` on `ext-bdj-menu`, `darwin-arm64` / `windows-amd64` matching, untagged entries treated as Windows for full backwards compatibility with older Windows clients) and preserved executable bits on macOS zip extraction.
   - Updated `internal/mpv/bdj.go` to locate macOS `libjvm.dylib` (`lib/server/libjvm.dylib` and `Contents/Home/lib/server/libjvm.dylib`).
   - Verified in-process HotSpot 17 (`Temurin 17` macOS aarch64) JVM startup via `libbluray` 1.5.1 inside the `CGO_ENABLED=0` Go binary: HotSpot 17 chains cleanly to Go's pre-installed signal handlers (nil-deref `SIGSEGV` panic recovery remains intact without needing `libjsig.dylib` preloading), and `AppAPI.BDJRuntimeStatus` + synthetic BD-J disc launch boot the JVM and enter `HDMV`/`BDJLoader` cleanly.
9. **macOS auto-update (`internal/update/feed.go`, `apply_darwin.go`, `internal/service/appupdate.go`, `scripts/build-macos-app.sh`)**:
   - Extended release asset matching to pick `MyPlayerGO-<ver>-macos-(arm64|amd64|universal).zip` on macOS (preferring native architecture over universal) while keeping `MyPlayerGO-Setup-<ver>.exe` and the entire Windows flow unchanged.
   - Stored macOS update cache under `~/Library/Caches/<AppName>/updates`. The detached helper (`--apply-update`) waits for the running PID to exit, re-verifies SHA-256, extracts with `ditto -xk`, clears `com.apple.quarantine`, swaps the `.app` bundle atomically (rolling back on error), and relaunches.
   - Added `dist/MyPlayerGO-<ver>-macos-arm64.zip` and `.sha256` generation to `scripts/build-macos-app.sh`.

### 5.2 Code Signing & Notarization Requirements (When an Apple Developer Account Is Available)

Current local builds use **ad-hoc signing** (`codesign --force --sign -`), which runs locally after clearing quarantine (`xattr -dr com.apple.quarantine`) and supports self-updates, but Gatekeeper blocks ad-hoc signed downloads from the internet on other Macs. Once an Apple Developer Program account is available, public macOS releases will require:

1. **Signing identity & credentials**:
   - A **Developer ID Application** certificate (`Developer ID Application: <Team Name> (<TEAM_ID>)`) installed in the build keychain (and exported as a `.p12` secret for CI).
   - App Store Connect API key (`.p8` key ID, issuer ID) or Apple ID + app-specific password stored in `notarytool` keychain profile / CI secrets.
2. **Hardened Runtime & entitlements plist**:
   - Sign with `--options runtime --timestamp` (Hardened Runtime and secure Apple timestamp are mandatory for notarization).
   - Attach an entitlements plist (`--entitlements`) to `Contents/MacOS/MyPlayerGO` with:
     - `com.apple.security.cs.allow-jit` (`true`) — required by HotSpot JVM JIT when BD-J menus run in-process.
     - `com.apple.security.cs.allow-unsigned-executable-memory` (`true`) — required by OpenJDK JIT code cache.
     - `com.apple.security.cs.disable-library-validation` (`true`) — required if `libjvm.dylib` is loaded from a user-downloaded BD-J extension signed by a different Team ID (e.g. Eclipse Adoptium). Alternatively, re-signing the macOS BD-J extension's JRE dylibs with the same Developer ID Team ID avoids disabling library validation.
3. **Strict inside-out signing order**:
   1. Every `.dylib` under `Contents/Frameworks/` (`codesign --force --timestamp --sign "$IDENTITY"`).
   2. Helper executables: `Contents/MacOS/mpv` and `Contents/Resources/runtime/mediainfo/mediainfo` (`--options runtime --timestamp`).
   3. Main executable: `Contents/MacOS/MyPlayerGO` (`--options runtime --timestamp --entitlements entitlements.plist`).
   4. Outer bundle: `MyPlayerGO.app` (`--options runtime --timestamp --entitlements entitlements.plist`).
   5. Verify with `codesign --verify --deep --strict --verbose=2 MyPlayerGO.app`.
4. **Archive, notarize & staple**:
   - Create the zip with `ditto -c -k --sequesterRsrc --keepParent MyPlayerGO.app MyPlayerGO-<ver>-macos-arm64.zip` (note: `.zip` files cannot be stapled directly; staple the `.app` first, then re-zip it so offline Gatekeeper checks find the stapled ticket inside `MyPlayerGO.app/Contents/CodeResources` / `CodeSignature`).
   - Submit: `xcrun notarytool submit MyPlayerGO-<ver>-macos-arm64.zip --keychain-profile "<profile>" --wait`.
   - Staple the bundle: `xcrun stapler staple MyPlayerGO.app`, then regenerate `MyPlayerGO-<ver>-macos-arm64.zip` and its `.sha256` from the stapled bundle.
   - If distributing a `.dmg` as well, sign the `.dmg`, submit it to `notarytool`, and run `xcrun stapler staple` on the `.dmg` too.
   - Verify Gatekeeper acceptance with `spctl --assess --type execute --verbose=4 MyPlayerGO.app`.

### 5.3 Remaining Distribution Items

- Completed in Round 4: `Info.plist` file associations (`CFBundleDocumentTypes` / `UTImportedTypeDeclarations`), monochrome template menu-bar tray icon (`internal/service/assets/tray_darwin.png`), macOS UI defaults/copy, smooth native fullscreen transitions, windowed island blur, end-to-end HDMV/BD-J Blu-ray menus (local + WebDAV + media-server ISO), verified HDR/DV processing, and clean-exit helper teardown.
- Remaining for public release: Developer ID signing + Apple notarization (Section 5.2), macOS release asset workflow, and publishing `bdj-menu-1.0-darwin-arm64.zip` into the `extensions` GitHub release catalogue after review.

---

## 6. HDR & Dolby Vision Verification on macOS

Every HDR and Dolby Vision format was verified live inside `MyPlayerGO.app` on Apple Silicon (macOS arm64, `libmpv` v0.42.0-296, FFmpeg 9.1 / `libavutil` 61.19, `libplacebo` 7.387.0, MoltenVK 1.4.2, built-in Liquid Retina XDR display) against real 10-bit HEVC samples (`x265`, `dovi_tool`, `mkvmerge`, and dual-track Blu-ray BDMV m2ts without a DOVI PMT descriptor to exercise `internal/vfs/dovits.go`).

### 6.1 Library & Decoder Architecture Notes

- **`libplacebo` Dolby Vision reshaping & L1 metadata without `PL_HAVE_LIBDOVI`**: Homebrew's `libplacebo` 7.387.0 is built with `PL_HAVE_DOVI = 1` and `PL_HAVE_LAV_DOLBY_VISION` enabled (`PL_HAVE_LIBDOVI` is unset). Because FFmpeg 9.1 (`libavutil >= 59.12`) natively parses Dolby Vision RPU NALs (type 62) into `AV_FRAME_DATA_DOVI_METADATA` — including YCC→RGB / RGB→LMS matrices, piecewise polynomial & 3rd-order MMR reshaping curves, Profile 7 FEL NLQ parameters, source min/max PQ, and Level 1 dynamic brightness (`max_pq_y` / `avg_pq_y` via `av_dovi_find_level`) — `libplacebo`'s `pl_map_avdovi_metadata()` receives the complete RPU payload directly from FFmpeg. No separate Rust/`libdovi` dependency is needed.
- **VideoToolbox zero-copy preserves Profile 7 Enhancement Layer**: On macOS, `hwdec=videotoolbox` decodes both the 10-bit base layer (`videotoolbox[p010]`) and the 10-bit 1080p/540p enhancement layer on a second VideoToolbox decoder (`[el_pair]`), handing both `CVPixelBuffer` surfaces to `libplacebo` for NLQ composition. A/B pixel output for Profile 7 FEL under `hwdec=videotoolbox` is bit-for-bit identical (mean RGB to 0.01 precision, identical A/B MAD) to software decoding (`hwdec=no`); no software fallback is required for the EL.
- **Display EDR output**: For every HDR/DV format, MoltenVK negotiates `VK_FORMAT_A2R10G10B10_UNORM_PACK32` + `VK_COLOR_SPACE_HDR10_ST2084_EXT`, activating `MetalLayer` `Pixel Format: bgr10a2Unorm`, `Colorspace: ITUR_2100_PQ`, `HDR: active` with `CAEDRMetadata`, and `video-target-params` `primaries=bt.2020`, `gamma=pq` (`targetHdr: true`).

### 6.2 Per-Format Verification Results

| Format | Container / Path | App Badge | Processed? | hwdec | `video-out-params` / `video-target-params` | Verification Evidence (libplacebo / A/B diff) |
| --- | --- | --- | --- | --- | --- | --- |
| **HDR10** | MKV | `HDR10` | **Yes** | `videotoolbox` (`p010`) | `bt.2020-ncl / bt.2020 / pq`, `max-luma=1000` → `bgr10a2 / bt.2020 / pq` | `MetalLayer` `ITUR_2100_PQ`, `HDR: active`, `CAEDRMetadata 0.0001–1000 nits`, `targetHdr: true`. |
| **HLG** | MKV | `HLG` | **Yes** | `videotoolbox` (`p010`) | `bt.2020-ncl / bt.2020 / hlg`, `max-luma=1000` → `bgr10a2 / bt.2020 / pq` | `libplacebo` applies HLG OOTF → PQ EDR output; `ITUR_2100_PQ`, `HDR: active`, `targetHdr: true`. |
| **HDR10+** | MKV (ST 2094-40) | `HDR10+` | **Yes** | `videotoolbox` (`p010`) | `bt.2020-ncl / bt.2020 / pq`; live `scene-max-r` 400→2500, `scene-avg` 80→320 → `bgr10a2 / pq` | `libplacebo` dynamic tone map target shifts (`1069 nits, exp 0.936x` ON vs `4074 nits, exp 0.245x` with `vf format=hdr10plus=no`); rendered screenshot A/B at 400-nit target: **MAD = 13.051** (RGB `(109.55, 144.97, 112.09)` vs `(108.01, 109.67, 109.82)`). |
| **Dolby Vision P5** | MKV (IPTPQc2) | `DV P5` | **Yes** | `videotoolbox` (`p010`) | `colormatrix=dolbyvision`, `bt.2020 / pq`, `max-pq-y=0.9149`, `avg-pq-y=0.5262` → `bgr10a2 / pq` | `vo/gpu-next` GLSL trace emits `pl_shader_reshape`; A/B ON vs `vf format=dolbyvision=no` (`colormatrix=auto`): **MAD = 104.719** (RGB `(59.34, 50.78, 101.18)` vs `(109.49, 113.01, 109.58)`). |
| **Dolby Vision P8.1** | MKV (BL+RPU) | `DV P8` | **Yes** | `videotoolbox` (`p010`) | `colormatrix=dolbyvision`, `bt.2020 / pq`, `max-luma=1000.61` → `bgr10a2 / pq` | `vo/gpu-next` GLSL trace emits `pl_shader_reshape` (8-pivot poly + 3rd-order MMR chroma); A/B ON vs `dolbyvision=no` (`bt.2020-ncl`): **MAD = 0.476** (RGB `(108.20, 109.88, 109.83)` vs `(108.09, 109.59, 109.87)`). |
| **Dolby Vision P7 FEL** | MKV (BL+EL+RPU) | `DV P7 FEL` | **Yes** (BL+EL+RPU NLQ) | `videotoolbox` (`p010`, both BL & EL) | `[el_pair]` `videotoolbox[p010] dolbyvision / bt.2020 / pq` → `bgr10a2 / pq` | `[mkv]` virtual EL stream decoded on 2nd VideoToolbox decoder; GLSL trace emits both `pl_shader_reshape` and NLQ residual shader (`sign(rr) * ((abs(rr) - 0.5) * slope + thresh)`). A/B EL ON vs `MpvSetDoviEL(false)`: **MAD = 2.361** (`(108.97, 114.30, 111.47)` vs `(108.20, 109.88, 109.83)`). DV ON vs OFF: **MAD = 2.475**. Identical pixel values under `hwdec=no` (SW decode). |
| **Dolby Vision P7 FEL** | Blu-ray BDMV m2ts (`/stream/m2ts` + `dovits.go`) | `DV P7 FEL` | **Yes** (BL+EL+RPU NLQ) | `videotoolbox` (`p010`, both BL & EL) | `[el_pair]` `videotoolbox[p010] dolbyvision / bt.2020 / pq` → `bgr10a2 / pq` | `internal/vfs/dovits.go` rewrites PMT for PID `0x1015`; mpv pairs EL with BL on 2nd VideoToolbox decoder. A/B EL ON vs OFF: **MAD = 2.361**; DV ON vs OFF: **MAD = 2.475** (identical to MKV and SW decode). |
| **Dolby Vision P7 MEL** | MKV (BL+EL+RPU) | `DV P7 MEL` | **Yes** (BL+RPU; empty EL) | `videotoolbox` (`p010`, both BL & EL) | `[el_pair]` `videotoolbox[p010] dolbyvision / bt.2020 / pq` → `bgr10a2 / pq` | EL paired, identity NLQ skipped (`EL ON vs OFF MAD = 0.000` as expected for MEL), RPU reshaping active: DV ON vs OFF **MAD = 0.476**. |
| **Dolby Vision P7 MEL** | Blu-ray BDMV m2ts (`/stream/m2ts` + `dovits.go`) | `DV P7 MEL` | **Yes** (BL+RPU; empty EL) | `videotoolbox` (`p010`, both BL & EL) | `[el_pair]` `videotoolbox[p010] dolbyvision / bt.2020 / pq`, `max-pq-y=0.9679`, `avg-pq-y=0.8451` → `bgr10a2 / pq` | `dovits.go` PMT rewrite pairs EL onto BL; RPU reshaping active: DV ON vs OFF **MAD = 0.476** (RGB `(108.20, 109.88, 109.83)` vs `(108.09, 109.59, 109.87)`). |

All HDR and Dolby Vision badges displayed by MyPlayerGO on macOS reflect real active processing in `libplacebo` and Metal EDR output; no macOS badge downgrade was necessary.

### 6.3 Dolby Vision Profile 5 Scrub Thumbnails (`libplacebo` avfilter)

Homebrew's `ffmpeg` formula builds with `--disable-vulkan` and without `--enable-libplacebo`, which previously caused `internal/mpv/thumbs.go` (`hasLibplaceboFilter`) to fall back to `scale` for Dolby Vision Profile 5 scrub thumbnails (producing un-reshaped IPTPQc2 purple/green previews).

- **Single self-built FFmpeg 9.1 (`build/mpv/macos/build-libmpv.sh`)**: FFmpeg 9.1 is now built from its pinned release tarball alongside `libbluray` 1.5.1 and `mpv` into `dist/libmpv-macos/`, preserving the bundled codec/TLS/VideoToolbox/AudioToolbox configuration while enabling `--enable-vulkan --enable-libplacebo` (disabling unused embedded `*_vulkan` SPIR-V codecs/filters and debug symbols, plus a fallback definition in `build/mpv/macos/patches/ffmpeg-0001-vulkan-portability-subset.patch` for `VK_KHR_PORTABILITY_SUBSET_EXTENSION_NAME`, removed from `vulkan_beta.h` in Vulkan-Headers 1.4.370).
- **Single bundled copy (`scripts/build-macos-app.sh`)**: Both `Contents/Frameworks/libmpv.2.dylib` and `Contents/MacOS/mpv` link the same relocated FFmpeg 9.1 dylibs inside `Contents/Frameworks/` (no duplicate FFmpeg dylibs, zero Homebrew references). The thumbnailer's `mpv` helper inherits `VK_DRIVER_FILES` / `VK_ICD_FILENAMES` pointing to the bundled `Contents/Resources/vulkan/icd.d/MoltenVK_icd.json` configured by `libmpv_darwin.go`, so `vf=lavfi=[libplacebo=w=320:h=-2:apply_dolbyvision=1:tonemapping=bt.2390:colorspace=bt709:color_primaries=bt709:color_trc=bt709:range=tv:format=yuv420p]` runs headlessly over MoltenVK with no runtime Homebrew dependency.
- **Verified**: `Contents/MacOS/mpv --no-config --vf=help` lists `libplacebo`. Against a 1280×720 IPTPQc2 DV P5 sample via `AppAPI.PlayerThumbnail`, mean RGB moved from `(128.57, 108.90, 123.47)` (`MAD = 47.200` vs playback GPU screenshot `(143.58, 138.63, 123.31)`) under the old `scale` fallback to `(142.41, 136.06, 121.22)` (`MAD = 3.155`), with ~`688 ms` cold first frame and `121–147 ms` later uncached seeks (`<1 ms` cached).

---

## 7. Round 5 Fixes, Load-Speed Tuning & `.dmg` Release

### 7.1 Playback, Windowing & UI Fixes

- **WebDAV Blu-ray ISO direct play with DV P7 FEL (`internal/service/bluray.go`)**:
  - Previously, WebDAV `.iso` playback when Blu-ray menus were off or unavailable fell through to the raw WebDAV proxy (`/stream/webdav/`), causing FFmpeg's `mpegts` demuxer to fail with immediate EOF. Wired WebDAV ISOs into `playISODirect(req, srv, "http", p)` (reusing the existing `openHTTPImage` + `DoviTS` `/stream/iso/` path). Verified live on a dual-layer DV P7 FEL Blu-ray ISO over WebDAV: plays from `0:00` with `DV P7 FEL`, dual VideoToolbox `p010` decoders (`[el_pair]`), and exact-frame FEL ON vs OFF (`MpvSetDoviEL(false)`) pixel `MAD = 1.293` (`maxDiff = 62`, `sw_fallback = false`).
- **Warm-load unpause carryover (`internal/mpv/controller.go`)**:
  - `loadInto()` now resets `pause=false` when loading a new file into a reused `mpv` instance, preventing a previous file's `--keep-open=yes` EOF pause from leaving the next video stuck paused at `0:00`.
- **Reliable video-area window dragging (`internal/winx/winx_darwin.go`)**:
  - Replaced the `[NSApp currentEvent]` + `performWindowDragWithEvent:` path (which dropped async WKWebView drag requests after the `5 px` movement threshold) with an AppKit local mouse monitor tracking left-button press/drag/release in Core Graphics coordinates and updating `setFrameOrigin:` clamped below `NSScreen.visibleFrame` top.
- **Mini player audio waveform on macOS (`internal/winx/winx_darwin.go`, `internal/service/levelwanted_darwin.go`, `internal/mpv/audiolevel.go`)**:
  - Added `winx.WindowVisibleOnScreen` (`isVisible && !isMiniaturized && occlusionState&NSWindowOcclusionStateVisible != 0`) so the library sidebar's mini player waveform animates whenever the library window is visible alongside a focused player window, while pausing when hidden, minimized, or fully occluded (Windows retains `IsFocused && !IsMinimized`). Hardened `setLevelFilter(true)` to remove any existing `@mpglevel` filter before adding.
- **Ticket wallet WebKit compositing (`frontend/src/components/ticket/ticket.css`)**:
  - Kept `.tk-card` on its own compositing layer (`will-change: transform`), isolated `.tk-card-hit`, replaced `filter: drop-shadow(...)` on collapsed rounded-rect `.tk-reveal` cards with equivalent `box-shadow`, and moved `tk-rise` onto `.tk-stage .tk-pass-slot` while keeping the notched `.tk-pass` + `filter: drop-shadow(...)` on a static promoted layer so ticket and shadow animate as one unit in WebKit.
- **Cold-start load speed (`internal/mpv/ipc_other.go`, `internal/mpv/libmpv_darwin.go`)**:
  - Changed `dialIPC` retry sleep from a fixed `40 ms` to exponential backoff starting at `2 ms` (cutting `mpv` init→`loadfile` from `41–42 ms` to `17–21 ms`).
  - Disabled unused built-in Lua scripts (`ytdl`, `auto_profiles`, `commands`, `console`, `positioning`, `select`; kept `stats` for `ToggleOsdStats`), reducing startup scripts from `7` to `1`.
  - Enabled persistent on-disk `libplacebo` shader caching (`gpu-shader-cache=yes`, `gpu-shader-cache-dir=~/Library/Caches/<AppName>/mpv-shader-cache`), eliminating `44–59 ms` of SPIR-V translation on subsequent cold launches. Cold time-to-first-frame improved from `167 ms` to `156 ms` (local 4K HEVC) and from `206 ms` to `156 ms` (WebDAV 4K HDR MKV).

### 7.2 Built-in TMDB Key & `.dmg` Distribution / Auto-Updater

- **Built-in TMDB key (`scripts/build-macos-app.sh`)**:
  - Mirrors `scripts/build-installer.ps1`: reads `$MPG_TMDB_KEY` or gitignored `secrets/tmdb.key`, trims whitespace, validates `^[A-Za-z0-9._-]+$` before modifying `$APP_OUT`, injects `-X github.com/WhiteBr1ck/MyPlayerGO/internal/scrape.BuiltinTMDBKey=<key>`, and never echoes the key.
- **Compressed `.dmg` release & updater (`scripts/build-macos-app.sh`, `internal/update/feed.go`, `internal/update/apply_darwin.go`)**:
  - `scripts/build-macos-app.sh` now packages `dist/MyPlayerGO-<version>-macos-arm64.dmg` (UDZO compressed, volume name `MyPlayerGO`, containing `MyPlayerGO.app` and an `Applications` symlink) plus `.sha256`, verifying image integrity (`hdiutil verify`), layout, and deep ad-hoc signature on the mounted bundle instead of creating a `.zip`.
  - `internal/update` selects `MyPlayerGO-<version>-macos-(arm64|amd64|universal).dmg` on darwin (Windows unchanged). `apply_darwin.go` verifies SHA-256, mounts read-only hidden (`hdiutil attach -nobrowse -readonly -noautoopen`), copies `MyPlayerGO.app` out via `ditto`, detaches cleanly, clears quarantine, swaps atomically with rollback, removes the `.dmg`, and relaunches. Verified end-to-end (`0.0.14` → `0.0.99` via `MPG_UPDATE_FEED`, `4.36 s` total, zero leftover mounts).


