<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/brand/logo-dark.png" />
    <img src="assets/brand/logo-light.png" width="72" height="72" alt="MyPlayerGO Logo" />
  </picture>
  <h1>MyPlayerGO</h1>
  <p><strong>An out-of-the-box desktop player and poster-wall media library, built with MyGO and mpv.</strong></p>
  <p>Local / SMB / WebDAV / NFS / SFTP / FTP / Jellyfin / Emby / Plex<br />Dual-Layer Dolby Vision · Blu-ray Menus · HDR Tone Mapping · Live HDR Analysis · Multi-Source Scraping · Offline Downloads · IPTV · Cloud Sync · AI API</p>

  <p>
    <a href="https://github.com/WhiteBr1ck/MyPlayerGO/releases"><img src="https://img.shields.io/github/v/release/WhiteBr1ck/MyPlayerGO?label=Release&color=2563eb" height="20" alt="Release" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/github/license/WhiteBr1ck/MyPlayerGO?label=License&color=16a34a" height="20" alt="GPL-3.0 License" /></a>
    <img src="https://img.shields.io/badge/Core-mpv%20%2B%20libplacebo-0f172a" height="20" alt="mpv + libplacebo" />
    <img src="https://img.shields.io/badge/Platform-Windows%2010%2F11%20%7C%20macOS%20(Apple%20Silicon)-475569" height="20" alt="Windows 10/11 & macOS Apple Silicon" />
  </p>

  <p><a href="README.md">简体中文</a> | <strong>English</strong></p>
  <p>
    <a href="#features">Features</a> |
    <a href="#screenshots">Screenshots</a> |
    <a href="#visuals-and-interaction">Visuals</a> |
    <a href="#extensions">Extensions</a> |
    <a href="#ai-integration-off-by-default">AI API</a> |
    <a href="#installation-and-updates">Install</a> |
    <a href="#configuration">Configuration</a> |
    <a href="#changelog">Changelog</a>
  </p>
</div>

<p align="center">
  <img src="docs/images/hero-main.png" alt="MyPlayerGO main library view" width="100%" />
</p>

---

## Features

- **Playback**
  - **Video Formats**: MKV, MP4, M4V, MOV, TS, M2TS, AVI, WebM, FLV, WMV, and other common containers.
  - **Blu-ray Discs**: BDMV folders and ISO images across local disks, every network share (SMB, WebDAV, NFS, SFTP, FTP), and media servers (Jellyfin, Emby, Plex) support both direct main-feature playback and full interactive HDMV / BD-J menus (with the Blu-ray Menu extension), including multi-segment seamless branching discs and automatic direct-play handoff to keep Dolby Vision enhancement layers.
  - **HDR & Dolby Vision**: HDR10, HDR10+, HLG, and Dolby Vision (Profiles 4, 5, 7, and 8, including dual-layer Profile 7 FEL / MEL), with native HDR output on Windows and macOS XDR displays.
  - **Audio Formats**: Lossless and Hi-Res audio (FLAC, ALAC, WAV, AIFF, APE, WavPack, DSD DSF/DFF) plus MP3, AAC, Opus, Ogg, and WMA.
- **Network Protocols**: Local folders, SMB, WebDAV, NFS (built-in NFSv3 client—works on Windows Home with no OS setup), SFTP (password or private key), FTP / FTPS, and Jellyfin, Emby, and Plex media servers (with multi-version selection and progress sync).
- **Poster Wall & Scraping**: Automatic artwork and metadata from TMDB, Bangumi, TVmaze, iTunes, and local NFO files (including romaji anime matching on TMDB), with manual rematch and lock. Global search supports Pinyin, Simplified/Traditional Chinese, typo tolerance, year, `SxxExx`, and online TMDB lookup.
- **Picture Enhancement**: Tunable HDR tone mapping; live HDR luminance stats with nit readouts right beside peak/min markers, CIE 1976 chromaticity scatter plot, luminance waveform, luminance false color, and gamut false color; optional Anime4K, SDR-to-HDR, and NVIDIA RTX Video Super Resolution / RTX HDR.
- **Subtitles**: Internal and external ASS, SSA, SRT, VTT, PGS (SUP), and SUB+IDX, with automatic loading of sidecar subtitles next to videos on SMB, WebDAV, NFS, SFTP, and FTP shares; dual subtitles, style overrides, horizontal/vertical scaling, bitmap subtitle position protection, and HDR subtitle dimming. Load local `.ttf / .otf / .ttc / .otc` font folders directly for ASS rendering without installing fonts to the OS.
- **Intro & Credits Skip**: Reads media server markers and chapter names to detect intros, recaps, credits, and previews, with one-click skip, auto-skip, and auto-play next episode.
- **Offline Downloads**: Download files, matching external subtitles, whole seasons, or entire folders (including Blu-ray discs) from SMB, WebDAV, NFS, SFTP, FTP, Jellyfin, Emby, and Plex, with resume, speed limits, and concurrency control. Downloaded titles play from disk while keeping original library progress, with optional pause-while-playing and delete-after-watching.
- **Live TV (IPTV)**: Remote or local M3U / M3U8 playlists and XMLTV EPG guides with channel groups, favorites, watch history, live Now / Up Next bars, custom User-Agent, and scheduled refresh.
- **Accounts & Cloud Sync**: Local multi-profile switching and cross-device cloud sync stored in any SMB, WebDAV, SFTP, NFS, or FTP folder to sync watch history, favorites, servers, and settings across Windows and macOS devices.
- **AI Integration**: Turn it on and paste the generated prompt into Claude Code, Codex, Cursor, or any script to search your library, play titles, switch audio/subtitle tracks, scrape metadata, or query watch stats.
- **Standalone Player Mode**: Works cleanly without building a library. Associate video or audio files to double-click or drag-and-drop directly into a standalone player window without opening the library shell, with optional multi-window playback.
- **Ready Out of the Box**: Bundles mpv, libplacebo, and MediaInfo so 4K HDR, dual-layer Dolby Vision, and Blu-ray discs play immediately with zero config files or scripts. Includes a first-run setup guide and one-click in-app extensions.

---

## Screenshots

<table>
  <tr>
    <th width="50%">Library Home (Dark)</th>
    <th width="50%">Themes, Accent Colors & Settings (Light)</th>
  </tr>
  <tr>
    <td>
      <img src="docs/images/card-home-dark.png" alt="Dark library home" width="100%" />
      <p>Browse local folders, SMB, WebDAV, NFS, SFTP, FTP, Jellyfin, Emby, and Plex in one place, switch between 3 home layouts, and search globally.</p>
    </td>
    <td>
      <img src="docs/images/card-settings-light.png" alt="Light theme and settings" width="100%" />
      <p>Light, Dark, and System themes with custom accent colors; 10 settings categories with cross-category search and per-section reset.</p>
    </td>
  </tr>
  <tr>
    <th>Windowed Playback with Independent Bars</th>
    <th>Detail View, Multi-Source Metadata & MediaInfo</th>
  </tr>
  <tr>
    <td>
      <img src="docs/images/card-player-windowed.png" alt="Windowed player UI" width="100%" />
      <p>Top and bottom bars stay completely outside the video frame in windowed mode so neither picture nor subtitles are covered. Includes scrub thumbnails, network speed, chapters, and screenshots.</p>
    </td>
    <td>
      <img src="docs/images/card-detail-mediainfo.png" alt="Movie details and MediaInfo" width="100%" />
      <p>Fetches posters, logos, cast, and episode details automatically, with built-in MediaInfo inspection for full codec, Dolby Vision, and audio track specs.</p>
    </td>
  </tr>
  <tr>
    <th>HDR Tone Mapping & Enhancement</th>
    <th>Live HDR Analysis Overlays (Extension)</th>
  </tr>
  <tr>
    <td>
      <img src="docs/images/card-hdr-enhance.png" alt="HDR and enhancement panel" width="100%" />
      <p>Switch between 4 HDR tone-mapping looks, enable live split-screen comparison, or toggle Anime4K, SDR-to-HDR, and RTX upscaling.</p>
    </td>
    <td>
      <img src="docs/images/card-hdr-analysis.png" alt="Live HDR analysis overlays" width="100%" />
      <p>Real-time overlays for frame brightness stats (with peak/min nit labels), CIE 1976 gamut scatter plot, luminance waveform monitor, luminance false color, and gamut false color.</p>
    </td>
  </tr>
  <tr>
    <th>Live TV (M3U + XMLTV EPG)</th>
    <th>Offline Downloads & Multi-Protocol Cloud Sync</th>
  </tr>
  <tr>
    <td>
      <img src="docs/images/card-iptv.png" alt="IPTV channels and EPG" width="100%" />
      <p>Browse channels by group, pin favorites, and see live progress bars for the current program and what is up next.</p>
    </td>
    <td>
      <img src="docs/images/card-downloads-sync.png" alt="Offline downloads view" width="100%" />
      <p>Save remote movies and Blu-ray folders locally for offline playback; sync watch state and preferences across devices via your own SMB, WebDAV, SFTP, NFS, or FTP share.</p>
    </td>
  </tr>
  <tr>
    <th colspan="2">Interactive Blu-ray Menus Across All Protocols (HDMV / BD-J Extension)</th>
  </tr>
  <tr>
    <td colspan="2">
      <img src="docs/images/card-bluray-menu.png" alt="Interactive Blu-ray disc menu" width="100%" />
      <p>Open full HDMV and BD-J interactive menus for BDMV folders and ISO images from local disks, SMB, WebDAV, NFS, SFTP, FTP, or media servers—navigate titles, chapters, audio, subtitles, and extras by keyboard or mouse, or switch directly to the main feature with Dolby Vision enhancement layers intact.</p>
    </td>
  </tr>
</table>

---

## Visuals and Interaction

<table>
  <tr>
    <th width="50%">Progressive Blur</th>
    <th width="50%">Live On-Video Frosted Glass</th>
  </tr>
  <tr>
    <td>
      <img src="docs/images/visual-progressive-blur.png" alt="Progressive top bar blur" width="100%" />
      <p>Scrolling lists transition smoothly from sharp to blurred under the floating header with no hard divider line; opening dialogs gradually blurs the background inward so focus stays on the sheet.</p>
    </td>
    <td>
      <img src="docs/images/visual-island-glass.png" alt="Real-time frosted glass over video" width="100%" />
      <p>Fullscreen control islands, popovers, and stat cards blur the live playing video directly behind them, fade cleanly in and out, stay readable over bright scenes, and can be turned off in Settings.</p>
    </td>
  </tr>
  <tr>
    <th>Movie Tickets & Wallet (Optional)</th>
    <th>Independent Motion & Gliding Hover</th>
  </tr>
  <tr>
    <td>
      <img src="docs/images/visual-ticket-wallet.webp" alt="Movie ticket wallet animation" width="100%" />
      <p>Finishing a film or episode creates a keepsake ticket tinted from its poster, stamped with its title logo, source, video/audio specs, and a QR code, with ratings, short notes, and image export. Tickets stack by month in the Wallet: hovering gently parts neighboring passes, and clicking opens the full ticket and review card.</p>
    </td>
    <td>
      <img src="docs/images/visual-motion.webp" alt="Gliding tooltip and sidebar pill" width="100%" />
      <p>Animations and translucency work independently of Windows visual-effect settings. Tooltips show labels and shortcuts and glide smoothly between adjacent buttons instead of blinking out and back in; sidebar and tab highlights follow the pointer continuously.</p>
    </td>
  </tr>
</table>

---

## Extensions

| Extension | Category | Size | Description |
| --- | --- | --- | --- |
| Blu-ray Menu | Interaction | ~45 MB | Full interactive BDMV / ISO Blu-ray menus (includes libbluray BD-J and runtime) |
| Picture Enhancement | Quality | ~0.3 MB | Unlocks Anime4K, SDR-to-HDR, HDR-to-SDR tuning, and NVIDIA RTX / Intel upscaling |
| HDR Analysis | Pro | ~0.2 MB | Real-time luminance stats (with peak/min nit readouts), CIE 1976 gamut plot, waveform scope, luminance false color, and gamut false color |

> Extensions install on demand from **Settings › Extensions**. Installed extensions update automatically in the background when a new version is out (waiting until playback ends if a video is playing), and auto-updates can be turned off in Settings.

---

## Useless (But Cool)

<p align="center">
  <img src="docs/images/card-turntable.webp" alt="Vinyl turntable music stage" width="100%" />
</p>

<p align="center">
  <img src="docs/images/card-hdr-splash.webp" alt="HDR format splash badge" width="100%" />
</p>

- **Vinyl Turntable Music Stage**: Audio playback automatically switches to a record player view with cover art spinning on the center label, a tonearm that drops on play and lifts on pause, and lossless / Hi-Res format badges beside it.
- **HDR Format Opening Badge**: Starting an HDR film briefly glides its format badge (Dolby Vision / HDR10+ / HDR10 / HLG) into the top-right corner, carrying cleanly across windowed and fullscreen switches. Can be disabled in Settings.

---

## AI Integration (Off by Default)

Enable **Settings › AI Integration** and click **Copy Prompt** to hand control to Claude Code, Codex, Cursor, or your own scripts—search your library, start playback, switch audio/subtitle tracks, trigger scraping, tune IPTV, or inspect ticket stats without installing plugins or configuring MCP.

The API listens on localhost only, never exposes server passwords or secrets by default, and supports read-only mode. Destructive actions (clearing history, resetting settings, full library rescrape) require manual confirmation in the app window. See [AI Integration Guide](docs/agent-api.md) for the full endpoint reference.

---

## Installation and Updates

> Platform support: Available for **Windows 10 / 11 (64-bit)** and **macOS (Apple Silicon)**. Windows builds use the system WebView2 runtime (built into Windows 11).

### Windows

Download `MyPlayerGO-<version>-windows-x64-setup.exe` from [Releases](https://github.com/WhiteBr1ck/MyPlayerGO/releases) and finish the three-step installer (Options, Installing, Done). It installs per-user by default with no admin prompt, offers optional video/audio file associations, and launches a short first-run setup guide for appearance, account, and media servers.

### macOS (Apple Silicon)

Download `MyPlayerGO-<version>-macos-arm64.dmg` from [Releases](https://github.com/WhiteBr1ck/MyPlayerGO/releases) and drag **MyPlayerGO.app** into **Applications**.

> macOS builds are not Apple-notarized yet: if first launch is blocked, open **System Settings › Privacy & Security** and click **Open Anyway**. If macOS reports the app as damaged, run:
> ```bash
> xattr -dr com.apple.quarantine /Applications/MyPlayerGO.app
> ```
> Future updates install automatically inside the app.

### Updates

- Windows and macOS installs check for updates every 3 days by default (adjustable or off in **Settings › About**) and verify file integrity automatically.
- Clicking **Check for Updates** shows the new version and bilingual release notes first, then downloads and restarts to install once you click **Download and Install**.

---

## Configuration

All settings are organized into 10 live-updating categories with cross-category search and per-section reset.

<details>
<summary><strong>View all settings and data directories</strong></summary>

### Appearance

| Option | Default | Notes |
| --- | --- | --- |
| Theme | Light | Light, Dark, or Follow System |
| Accent Color | Graphite | Built-in presets or custom hex color |
| Home Layout | Library | Choose between Welcome, Library, and Media Hub |
| Language | Simplified Chinese | Simplified Chinese and English |
| Window Material / Motion | Solid / Full | Independent of OS settings; blur can be turned off to save GPU work |

### General & Downloads

| Option | Default | Notes |
| --- | --- | --- |
| Minimize to Tray on Close | On | Keeps the app running in the system tray when closed |
| Multiple Player Windows | Off | Opens a new standalone window when playing another title from the library |
| Screenshot Mode | Clipboard | Copy to clipboard, Save As dialog, or save to a folder (with optional copy) |
| Download Directory | `Videos\MyPlayerGO` / `~/Movies/MyPlayerGO` | Custom path supported (accepts `~`); downloaded files stay local and are not cloud-synced |
| Concurrent Downloads / Speed Limit | `2` / Unlimited | 1–3 concurrent jobs; limit to Unlimited or 2 / 5 / 10 / 20 MB/s |
| Pause While Playing / Delete After Watching | On / Off | Yields bandwidth during streaming; optionally cleans up finished local copies |

### Playback, Subtitles & HDR

| Option | Default | Notes |
| --- | --- | --- |
| Hardware Decoding | `d3d11va` / `videotoolbox` | Enabled by default on Windows and macOS for 4K and dual-layer Dolby Vision playback |
| Remember Progress / On Finish | On / Pause | Stay on last frame, close window, or loop at end of playback |
| Hide Controls in Full Screen | `3 s` | Never, after 1 / 2 / 3 / 5 seconds, or only while the pointer is at the top or bottom edge |
| Seek Forward / Back Step | `10 s` / `10 s` | Custom step duration and optional keyframe seeking |
| Preferred Audio / Subtitles | Original / zh-Hans→zh-Hant→en | Matches track languages in order and auto-loads external subtitles |
| Subtitle Styling & HDR Dimming | Bottom / On | Dual subtitles, ASS overrides, bitmap position protection, and HDR glare reduction |
| Subtitle Font Folders | Empty | Add local font directories for direct ASS font matching |
| HDR Tone Mapping | Standard | 4 looks, peak brightness, gamut mode, and live split comparison |
| Blu-ray Menus / Direct Handoff | Off / On | Requires Blu-ray Menu extension; hands back to direct playback after menu selection to keep enhancement layers |
| Skip Intro / Credits | Prompt | Detects server markers and chapter titles; prompt, auto-skip, or auto-next |
| Scrub Thumbnails / Net Speed | Auto / Off | Thumbnails default to local files only to avoid extra network traffic |

### Library, Search, Accounts & AI

| Option | Default | Notes |
| --- | --- | --- |
| Cache Size / Prefetch Threads | `512 MB` / `8` | Controls network streaming buffer size and concurrency |
| Metadata Scraping | On (Auto) | Matches via TMDB → Bangumi → TVmaze → iTunes; optional custom TMDB key and NFO writing |
| Global Search & Exclusions | On | Exclude directory keywords or disable online search / search history |
| Accounts & Cloud Sync | Off (Local Profile) | Multi-account switching, cloud sync via any SMB / WebDAV / SFTP / NFS / FTP folder, and optional encrypted credential sync |
| AI Integration | Off | Localhost HTTP API on port 47800 by default, with port override, read-only mode, and token reset |

### Data Directories

| Path / Variable | Description |
| --- | --- |
| `%LOCALAPPDATA%\Programs\MyPlayerGO\` | Default Windows per-user install location |
| `%APPDATA%\MyPlayerGO\` | Default Windows data directory (settings, history, servers, metadata cache, tickets, extensions); movable to another drive in **Settings › About** |
| `~/Library/Application Support/MyPlayerGO/` | Default macOS data directory |
| `<portable dir>\data\` | Default Windows portable data directory |
| `Videos\MyPlayerGO\` / `~/Movies/MyPlayerGO/` | Default Windows / macOS offline downloads folder |
| `MPG_DATA_DIR` | Environment variable to override the data directory |

</details>

---

## Changelog

### v0.0.15

**Features**
- **Player** Added "Hide Player Controls in Full Screen" setting (Never, 1 / 2 / 3 / 5 s, or only at the top/bottom edge)
- **Subtitles** Videos on SMB, WebDAV, NFS, SFTP, and FTP shares automatically load matching sidecar subtitles and show their file names in the subtitle menu
- **HDR Analysis** Peak and minimum markers now display nit values inline (`1001 nits`, `0.05 nits`); renamed false-color overlays to Luminance False Color and Gamut False Color

**Improvements & Fixes**
- **Sync & Scraping** Redesigned the sync folder picker; romaji anime titles now match TMDB directly; faster fragmented MP4 seeking and mid-stream recovery on WebDAV
- **macOS** Switched to `.dmg` installer with built-in TMDB key, smoother video-area dragging, faster cold start, and fixed card/ticket shadow flicker
- **Playback** Fixed WebDAV Blu-ray ISO direct play ending early, `[Group]` file names restarting mpv on episode switch, and paused-at-end state carrying into the next file

### v0.0.14

- **Multi-Device Sync** Cloud sync can now live in any SMB, WebDAV, SFTP, NFS, or FTP folder of your account; local-file history from another OS is preserved without cluttering the current device
- **Progress Bar** Smooth compositor-driven scrubbing with lower CPU/power use and no jump-back on slow network sources; fixed Dolby Vision Profile 5 scrub thumbnails on macOS

### v0.0.13

- **macOS** First native Apple Silicon release with VideoToolbox hardware decoding, native HDR / dual-layer Dolby Vision output on XDR displays, Blu-ray menu extension, menu bar, Finder Open With, and in-app updates
- **Media Servers** Added multi-version selection (remembered per film) and on-demand Blu-ray ISO menu or direct playback for Jellyfin, Emby, and Plex

### v0.0.12

- **Blu-ray Menus** Upgraded to a custom-built mpv runtime so BDMV folders and ISO images on SMB, WebDAV, NFS, SFTP, and FTP open full interactive HDMV / BD-J menus with cleaner main-feature handoff and tighter credential isolation

### v0.0.11

- **Network Protocols** Added Plex account sign-in and full library browsing, SFTP (password/key auth and host key pinning), FTP / FTPS, and a built-in NFSv3 client requiring no Windows NFS feature or admin rights

<details>
<summary>Earlier versions (v0.0.1 - v0.0.10)</summary>

### v0.0.10
- **Updates** Release to verify the updated in-app update flow; identical in features to `v0.0.9`

### v0.0.9
- **Extensions** Installed extensions update automatically in the background (waiting until playback ends if active); configurable in Settings
- **Updates** Clearer inline status button on the Check for Updates row without shifting row height while downloading

### v0.0.8
- **UI & Stability** Restored frosted-glass back button on detail pages, fixed sidebar scrollbar jitter, title logos and token isolation on history replay, plus download, concurrent SMB, account-switch, and mpv exit fixes

### v0.0.7
- **Folders** Eliminated skeleton flashes on fast folders; previously opened folders render immediately on return and refresh silently in the background

### v0.0.6
- **Startup & Tray** Enforced single-instance startup with Explorer double-click handoff to the running window; fixed tray menu positioning alongside top status bars

### v0.0.5
- **Offline Downloads** Added resumable downloads for movies, matching subtitles, full seasons, unwatched episodes, and entire folders from SMB, WebDAV, Jellyfin, and Emby, with speed limits, pause-while-playing, and delete-after-watching

### v0.0.4
- **Updates** Manual update checks now preview the version and bilingual release notes before downloading; unified `v0.0.x` version display

### v0.0.3
- **Onboarding & Extensions** Added first-run setup guide and direct cloud account sign-in; split HDR Analysis, Picture Enhancement, and OLED Dark-Room Preset into on-demand downloads

### v0.0.2
- **Updates** Verified in-app auto-update path from `v0.0.1` to `v0.0.2`

### v0.0.1
- **Initial Release** Built on mpv with HDR tone mapping, subtitle styling, intro/credits skip, multi-protocol poster library, IPTV, WebDAV cloud sync, and in-app updates

</details>

---

## License and Links

- **License**: [GPL-3.0-or-later](LICENSE)
- **Third-Party Notices**: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)
- **Feedback & Issues**: [GitHub Issues](https://github.com/WhiteBr1ck/MyPlayerGO/issues) (please include OS version, app version, and reproduction steps)
