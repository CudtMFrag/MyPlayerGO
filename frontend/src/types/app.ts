export type ThemePreference = 'light' | 'dark' | 'system';
export type ResolvedTheme = 'light' | 'dark';

export type MainNavId = 'home'
  | 'servers'
  | 'history'
  | 'favorites'
  | 'downloads'
  | 'iptv'
  | 'search'
  | 'settings'
  | `server:${string}`
  | `shortcut:${string}`
  | `pin:${string}`
  | `browse:${string}`;

export type ProtocolType = 'SMB' | 'WebDAV' | 'NFS' | 'SFTP' | 'FTP' | 'Jellyfin' | 'Emby' | 'Plex' | '本地';

export type HdrFormat = 'DV P7 FEL' | 'DV P8.1' | 'DV P5' | 'HDR10' | 'SDR';
export type ContainerType = 'BDMV' | 'ISO' | 'MKV' | 'MP4' | 'FILE';
export type MediaKind = 'movie' | 'series' | 'anime' | 'music';

export interface MediaTrack {
  id: string;
  mpvId?: number;
  label: string;
  language: string;
  codec: string;
  isDefault?: boolean;
  isForced?: boolean;
  type?: 'ass' | 'srt' | 'pgs';
  requiredFonts?: string[];
}

export interface MediaItem {
  /** A media server's own watched mark. */
  watched?: boolean;
  id: string;
  title: string;
  originalTitle: string;
  year: number;
  kind: MediaKind;
  durationSec: number;
  progress: number;
  lastPlayedAt?: number;
  resolution: '4K' | '1080P' | string;
  hdrFormat: HdrFormat;
  container: ContainerType;
  videoCodec: string;
  audioCodec: string;
  fileSize: string;
  bitrateMbps: number;
  maxCll: number;
  maxFall: number;
  gamut: 'BT.2020' | 'DCI-P3' | 'Rec.709';
  hasBlurayMenu: boolean;
  serverId: string;
  shortcutId?: string;
  path: string;
  streamUrl?: string;
  posterUrl?: string;
  isRealFile?: boolean;
  episodeLabel?: string;
  sizeBytes?: number;
  remoteId?: string;
  /** The title's logo (a media server's, or scraped), for the player. */
  logoUrl?: string;
  /** The home-page library (a folder the user added) it was indexed from. */
  library?: string;
  libraryPath?: string;
  /** The folder of the show it is an episode of (a library scan's files); the home shows it as one poster. */
  showPath?: string;
  /** That folder is one season, better known by its own name. */
  showSeason?: boolean;
  /** A wide image (media-server backdrop) when known. */
  backdropUrl?: string;
  /** When it was added or last changed (ms), for 最近添加. */
  modTime?: number;
  posterTheme: {
    base: string;
    mid: string;
    accent: string;
    highlight: string;
    motif: 'beam'
      | 'horizon'
      | 'monolith'
      | 'orbital'
      | 'city'
      | 'prism'
      | 'wave'
      | 'ring'
      | 'grid'
      | 'corridor';
  };
  audioTracks: MediaTrack[];
  subtitleTracks: MediaTrack[];
  chapters: { title: string; timeSec: number }[];
  sampleDialogue: {
    main: string;
    secondary: string;
    assSign: string;
  };
}

/** 字幕翻译 as the player shows it (Go: service.SubTransState). */
export interface SubSyncState {
  phase: '' | 'running' | 'done' | 'unchanged' | 'error';
  error?: string;
}

export interface SubTransState {
  phase: '' | 'reading' | 'translating' | 'done' | 'error';
  done: number;
  total: number;
  error?: string;
  engine: 'microsoft' | 'ai';
  model?: string;
  /** false: the AI service isn't set up. */
  ready: boolean;
  lang: string;
  both: boolean;
}

/** A file marked watched or not (Go: store.WatchedItem). */
export interface WatchedItem {
  id: string;
  path: string;
  /** A media server's item: the server keeps the mark. */
  remote?: boolean;
}

export interface HistoryEntry {
  mediaId: string;
  title: string;
  path: string;
  serverId: string;
  container: ContainerType;
  hdrFormat: HdrFormat;
  durationSec: number;
  positionSec: number;
  playedAt: number;
  isRealFile?: boolean;
  /** The Jellyfin/Emby item, for its artwork. */
  remoteId?: string;
}

export type HttpScheme = 'http' | 'https';

export interface MountServer {
  id: string;
  name: string;
  /** Free-form note shown under the name. */
  remark?: string;
  protocol: ProtocolType;
  /** http / https for WebDAV, Jellyfin and Emby; ftps for FTP with TLS. */
  scheme?: HttpScheme | 'ftps';
  host: string;
  /** 0 / undefined: the protocol's default port. */
  port?: number;
  /** SMB: share[/folder]; WebDAV: /dav/path; Jellyfin/Emby: base path; NFS: export; SFTP/FTP: folder. */
  path?: string;
  /** Display form of the endpoint, derived from the fields above. */
  address: string;
  username?: string;
  password?: string;
  /** SFTP: a pasted private key or a key file's path, and its passphrase. */
  privateKey?: string;
  keyPassphrase?: string;
  /** SFTP: the host key remembered on first connection (SHA256:…). */
  hostKey?: string;
  /** NFS: AUTH_UNIX identity, and the MOUNT port (0: ask the portmapper). */
  uid?: number;
  gid?: number;
  mountPort?: number;
  skipTlsVerify?: boolean;
  /** What the app and mpv call themselves to an HTTP server (empty: their own names). */
  userAgent?: string;
  pinned: boolean;
  status: 'online' | 'idle' | 'error' | 'checking';
  itemCount: number;
  latencyMs: number;
  lastError?: string;
  identityLabel?: string;
  /** Folders indexed into the home page (empty: the configured root). */
  libraryPaths?: string[];
  /** Came from the account's sync without its login: the user still has to enter it. */
  needsLogin?: boolean;
}

export interface ServerTestResult {
  ok: boolean;
  latencyMs: number;
  message: string;
  detail?: string;
  /** SMB shares found on the host, when the path names none. */
  shares?: string[];
  /** SFTP: the server's host key fingerprint. */
  hostKey?: string;
  /** Server name / version reported by Jellyfin/Emby. */
  serverName?: string;
  version?: string;
}

export type DirEntryKind = 'folder' | 'video' | 'audio' | 'disc' | 'library' | 'series' | 'season' | 'share';

export interface DirEntry {
  name: string;
  path: string;
  kind: DirEntryKind;
  size: number;
  modTime: number;
  posterUrl?: string;
  year?: number;
  childCount?: number;
  media?: MediaItem;
}

/** What a folder of a share shows for itself. */
export interface FolderCover {
  /** The poster in it. */
  posterUrl?: string;
  /** The one film in it. */
  film?: MediaItem;
  /** A show's folder. */
  series?: boolean;
  /** The show it holds, in it or in season folders: an episode to match and every episode's media ID, in order. */
  show?: { sample: MediaItem; ids: string[]; season?: boolean };
}

/** An episode of a show's folder, with the numbers its name gives. */
export interface FolderEpisode {
  item: MediaItem;
  season: number;
  episode: number;
}

export interface DirListing {
  serverId: string;
  path: string;
  title: string;
  /** Breadcrumb trail from the root to path. */
  crumbs: { name: string; path: string }[];
  entries: DirEntry[];
}

/** A folder pinned to the sidebar. */
export interface SidebarPin {
  id: string;
  /** The server id, or the local shortcut id when kind is 'shortcut'. */
  serverId: string;
  kind: 'server' | 'shortcut';
  path: string;
  name: string;
}

export interface ProbeVideo {
  codec: string;
  profile: string;
  width: number;
  height: number;
  fps: number;
  pixelFormat: string;
  primaries: string;
  transfer: string;
  matrix: string;
  range: string;
  hdrFormat: string;
  doviProfile: number;
  doviEl?: string;
  maxCll: number;
  maxFall: number;
  aspect: string;
}

export interface ProbeResult {
  format: string;
  durationSec: number;
  sizeBytes: number;
  bitrateMbps: number;
  video?: ProbeVideo;
  tracks: MpvTrack[];
  chapters: number;
  metadata: Record<string, string>;
  chapterList?: { start: number; title: string }[];
  /** The 媒体信息 sheet's content (MediaInfo's, else built from the mpv probe). */
  report?: MediaInfoReport;
}

/** One label/value line; key is the MediaInfo field (or "mpg.*"). */
export interface MediaInfoRow {
  key: string;
  label: string;
  value: string;
}

export interface MediaInfoSection {
  kind: 'general' | 'video' | 'audio' | 'text' | 'image' | 'menu' | 'other';
  /** 通用, 视频 #1, 音频 #2, 文本, 菜单 */
  title: string;
  /** Short words for the section's header ("英语", "TrueHD", "7.1"). */
  summary?: string[];
  rows: MediaInfoRow[];
}

export interface MediaInfoChip {
  text: string;
  kind: 'res' | 'hdr' | 'codec' | 'audio' | 'feature' | 'size' | 'duration';
}

export interface MediaInfoReport {
  /** "MediaInfo 26.10" or "mpv" */
  engine: string;
  chips: MediaInfoChip[];
  sections: MediaInfoSection[];
}

export interface ItemPerson {
  id?: string;
  name: string;
  role: string;
  type: string;
  imageUrl?: string;
}

/** A genre or studio (id + name), or a page elsewhere (name + url). */
export interface MSLink {
  id?: string;
  name: string;
  url?: string;
}

/** A stream of a media source, as the server describes it. */
export interface MSStream {
  type: 'Video' | 'Audio' | 'Subtitle' | string;
  index: number;
  codec: string;
  profile?: string;
  title?: string;
  displayTitle?: string;
  language?: string;
  width?: number;
  height?: number;
  bitDepth?: number;
  bitRate?: number;
  frameRate?: number;
  aspectRatio?: string;
  videoRange?: string;
  videoRangeType?: string;
  colorPrimaries?: string;
  colorTransfer?: string;
  colorSpace?: string;
  dvProfile?: number;
  channels?: number;
  channelLayout?: string;
  sampleRate?: number;
  isDefault?: boolean;
  isForced?: boolean;
  isExternal?: boolean;
}

/** One version (file) of a film. */
export interface MSSource {
  id: string;
  name: string;
  path?: string;
  container: string;
  size?: number;
  bitrate?: number;
  streams: MSStream[];
  /** Plays this version (signed for this session). */
  streamUrl?: string;
  /** A disc image or folder (an ISO, a BDMV folder). */
  disc?: boolean;
}

/** An actor's or a director's page. */
export interface MSPerson {
  id: string;
  name: string;
  overview?: string;
  born?: string;
  died?: string;
  birthplace?: string;
  imageUrl?: string;
  links: MSLink[];
}

/** A media server's details of a film or episode. */
export interface ItemDetail {
  id: string;
  type?: string;
  name: string;
  originalTitle: string;
  overview: string;
  tagline: string;
  genres: string[];
  genreLinks?: MSLink[];
  studios?: string[];
  studioLinks?: MSLink[];
  tags?: string[];
  externalLinks?: MSLink[];
  premiereDate?: string;
  endDate?: string;
  dateAdded?: string;
  status?: string;
  criticRating?: number;
  seasonCount?: number;
  episodeCount?: number;
  sources?: MSSource[];
  year: number;
  runtimeSec: number;
  rating: number;
  officialRating: string;
  posterUrl?: string;
  backdropUrl?: string;
  logoUrl?: string;
  people: ItemPerson[];
  seriesName?: string;
  episodeLabel?: string;
  played: boolean;
  positionSec: number;
}

/* ---------- Jellyfin / Emby / Plex ---------- */

/** A cloud drive's sign-in under way (service/drives.go). */
export interface DriveSignInState {
  id: number;
  kind: string;
  phase: 'loading' | 'qr' | 'scanned' | 'page' | 'opening' | 'done' | 'error' | 'cancelled';
  qr?: string;
  error?: string;
  server?: MountServer;
}

/** Something a drive's driver asks for (OpenList's own description). */
export interface DriveField {
  name: string;
  type: string;
  default: string;
  options: string;
  required: boolean;
  help: string;
}

/** A drive signed in to by filling in its fields. */
export interface DriveFormInfo {
  kind: string;
  driver: string;
  fields: DriveField[];
  more: DriveField[];
  tokenUrl?: string;
}

/** A Plex sign-in in progress: the user confirms the code on authUrl. */
export interface PlexPin {
  id: number;
  code: string;
  authUrl: string;
}

/** The Plex account that signed in (token empty while it waits). */
export interface PlexAccount {
  token: string;
  username: string;
}

/** A server the Plex account can use, with the address that answered. */
export interface PlexServer {
  name: string;
  owned: boolean;
  token: string;
  scheme: 'http' | 'https';
  host: string;
  port: number;
  local: boolean;
  relay: boolean;
  online: boolean;
  version?: string;
  clientId: string;
}

export type MSType = 'Movie' | 'Series' | 'Season' | 'Episode' | 'BoxSet' | 'CollectionFolder' | 'Folder' | 'Video' | 'UserView' | string;

/** One item of a media server. */
export interface MSItem {
  id: string;
  serverId: string;
  type: MSType;
  collectionType?: string | null;
  name: string;
  originalTitle?: string | null;
  year?: number;
  overview?: string | null;
  genres: string[];
  posterUrl?: string | null;
  backdropUrl?: string | null;
  thumbUrl?: string | null;
  logoUrl?: string | null;
  rating?: number;
  officialRating?: string | null;
  runtimeSec?: number;
  positionSec?: number;
  played: boolean;
  favorite: boolean;
  unplayedCount?: number;
  childCount?: number;
  seriesId?: string | null;
  seriesName?: string | null;
  seasonId?: string | null;
  seasonName?: string | null;
  index?: number;
  parentIndex?: number;
  episodeLabel?: string | null;
  premiereDate?: string | null;
  dateCreated?: number;
  status?: string | null;
  /** What a library or a series holds. */
  itemCount?: number;
  episodeCount?: number;
  /** Set for playable items. */
  media?: MediaItem | null;
}

export interface MSUser {
  id: string;
  name: string;
  avatarUrl?: string | null;
  isAdmin: boolean;
}

export interface MSShelf {
  view: MSItem;
  items: MSItem[];
}

export interface MSHome {
  serverId: string;
  serverName: string;
  product: string;
  user: MSUser;
  views: MSItem[];
  resume: MSItem[];
  nextUp: MSItem[];
  latest: MSShelf[];
  featured: MSItem[];
  favorites: MSItem[];
}

export type MSSort = 'name' | 'added' | 'premiere' | 'rating' | 'runtime' | 'played' | 'random';
export type MSFilter = 'unplayed' | 'played' | 'favorite' | 'resumable';

export interface MSQuery {
  parentId?: string;
  types?: string[];
  sortBy?: MSSort;
  sortOrder?: 'asc' | 'desc';
  filters?: MSFilter[];
  genres?: string[];
  personIds?: string[];
  studioIds?: string[];
  tags?: string[];
  years?: number[];
  search?: string;
  start?: number;
  limit?: number;
  recursive?: boolean;
}

export interface MSPage {
  items: MSItem[];
  total: number;
}

export interface SpeedTestProgress {
  id: number;
  phase: 'finding' | 'latency' | 'reading' | 'done' | 'error';
  file: string;
  latencyMs: number;
  bytes: number;
  elapsedMs: number;
  /** Megabytes per second. */
  mbps: number;
  peakMbps: number;
  error?: string;
}

export interface FolderShortcut {
  id: string;
  name: string;
  sourceLabel: ProtocolType;
  path: string;
  itemCount: number;
}

export interface FontFolder {
  id: string;
  path: string;
  enabled: boolean;
  recursive: boolean;
  fontCount: number;
  status: 'indexed' | 'scanning';
  families: string[];
}

/** 画质, 交互, 专业, 字体. */
export type ExtensionCategory = 'quality' | 'interact' | 'pro' | 'font';

export interface ExtensionItem {
  id: string;
  name: string;
  category: ExtensionCategory;
  version: string;
  size: string;
  author: string;
  installed: boolean;
  enabled: boolean;
  tag: string;
  /** builtin: part of the app, a switch only. download: fetched on request, can be removed. */
  kind?: 'builtin' | 'download';
  /** The installed copy doesn't fit this build (HDR 分析's shader): not used until updated. */
  outdated?: boolean;
  /** 画面增强 (ext-enhance) only: its parts' switches. */
  enhance?: EnhanceFeatures | null;
}

/** 画面增强's parts. One works only while the extension is on too; Anime4K
 * also needs its download (anime4kInstalled follows the disk). */
export interface EnhanceFeatures {
  anime4k: boolean;
  anime4kInstalled: boolean;
  sdrToHdr: boolean;
  hdrToSdr: boolean;
  interp: boolean;
  rtx: boolean;
}

/** A switchable part of 画面增强. */
export type EnhanceFeatureKey = 'anime4k' | 'sdrToHdr' | 'hdrToSdr' | 'interp' | 'rtx';

/** An extension download's state (phase '' when none runs). */
/** The extension catalogue (ExtensionCatalog): state ok | none (not published) | unavailable. */
export interface ExtensionCatalog {
  state: 'ok' | 'none' | 'unavailable';
  items: { id: string; version: string; size: number; newer: boolean; compatible: boolean; minApp?: string; platformUnavailable?: boolean }[];
  /** Installed version of each downloadable extension ('' when not installed). */
  installed: Record<string, string>;
}

export interface ExtensionProgress {
  id: string;
  phase: '' | 'download' | 'verify' | 'extract' | 'done' | 'error';
  bytes: number;
  total: number;
  error?: string;
}

export interface LocalProfile {
  id: string;
  /** 用户名: the account's identity (its sync file's name), chosen when it is made, never changed. */
  username?: string;
  /** 显示名称: shown everywhere, editable and synced. */
  name: string;
  initials: string;
  /** 自定义签名: an optional short line shown under the name instead of the sync status. */
  signature?: string;
  /** The avatar when there is no picture. */
  emoji?: string;
  /** A picture, as a small data URL. */
  avatar?: string;
  /** A cloud account (云端账户, synced through the WebDAV folder below); off: a local one. */
  syncEnabled: boolean;
  /** The sync folder in one line (display). */
  syncTarget: string;
  lastSynced: string;
  syncScheme?: HttpScheme;
  syncHost?: string;
  syncPort?: number;
  syncPath?: string;
  syncUser?: string;
  syncPassword?: string;
  syncSkipTls?: boolean;
  /** Or a folder on one of the account's own servers (replaces the WebDAV fields above). */
  syncServerId?: string;
  /** That folder, as browsing names it. */
  syncFolder?: string;
  /** The account's ID in its sync folder (set by the sync). */
  syncId?: string;
  /** No sync on start, every few minutes and on quit. */
  autoSyncOff?: boolean;
  /** Why the last sync failed. */
  syncError?: string;
  /** This PC holds the 账户密码's key (the servers' logins sync). */
  loginSync?: boolean;
  /** The cloud account has an 账户密码 (without loginSync, this PC needs it). */
  loginRemote?: boolean;
}

export type AssOverrideScope = 'text-only' | 'ass-dialogue' | 'force-all';
export type ToneMappingAlgo = 'bt.2446a' | 'spline' | 'st2094-40' | 'reinhard' | 'clip';
export type GamutMappingMode = 'perceptual' | 'relative' | 'saturation' | 'clip';
export type AnalysisMode = 'off' | 'false-color' | 'gamut-warning';
/** HDR 分析's measuring overlays, each on its own (drawn by mpv over the picture). */
export interface AnalysisOverlays {
  /** The frame's brightest and darkest spots, marked with their nits. */
  markers: boolean;
  /** Average / brightest / darkest light of the frame. */
  card: boolean;
  /** CIE 1976 u′v′ chart of the frame with gamut coverage. */
  cie: boolean;
  /** Waveform: light in nits across the picture. */
  scope: boolean;
  /** 采样频率: measurements a second; 0 is every frame. */
  rate?: number;
}

export interface SubtitleStyleSettings {
  fontSize: number;
  scaleX: number;
  scaleY: number;
  letterSpacing: number;
  verticalPos: number;
  outlineWidth: number;
  assOverrideScope: AssOverrideScope;
  delayMs: number;
  /** #rrggbb */
  textColor: string;
  outlineColor: string;
  bold: boolean;
  italic: boolean;
  /** The border and the drop shadow of text subtitles (widths in mpv's units). */
  outline: boolean;
  shadow: boolean;
  shadowOffset: number;
  /** Every subtitle's size, ASS and pictures too, in percent. */
  globalScale: number;
  /** Where the second subtitle sits: the top, or just above the main one. */
  secondaryPos: 'top' | 'bottom';
  /** Text subtitles' font family ('' = the fallback font). */
  fontFamily: string;
  /** A translucent box behind text subtitles, and its opacity in percent. */
  background: boolean;
  backgroundOpacity: number;
  /** On an HDR display, subtitles stay at SDR white instead of the display's peak. */
  sdrPeak: boolean;
  /** Subtitle brightness while sdrPeak holds it down, in % of SDR white (unset = 100). */
  sdrPeakLevel?: number;
  /** The position moves dialogue only; picture subtitles (PGS) stay put. */
  posDialogueOnly: boolean;
}

export interface HdrToneMappingSettings {
  algorithm: ToneMappingAlgo;
  /** The display's peak in nits; 0 = automatic. */
  targetPeak: number;
  computePeak: boolean;
  gamutMode: GamutMappingMode;
  contrastRecovery: number;
  splitCompare: boolean;
  splitPosition: number;
  /** The HDR look. */
  toneMode: ToneMode;
  /** Where the film's highlights are cut before mapping, in nits; 0 follows the display. */
  clipPeak: number;
  /** The mapping preset (an extension) these settings came from: its curve, contrast recovery and display peak apply while it is installed. */
  preset?: string;
}

/** An HDR mapping preset an extension brings (HdrPresets). */
export interface HdrPreset {
  id: string;
  name: string;
  nameEn?: string;
  hdr: HdrToneMappingSettings;
}

export type ToneMode = 'standard' | 'detail' | 'bright' | 'dynamic';

export interface SoftwareSettings {
  theme: ThemePreference;
  windowFrameMode: 'floating' | 'fullscreen';
  language: 'zh-CN' | 'en-US';
  fileAssociation: boolean;
  standaloneOnOpen: boolean;
  preferredAudioLang: string;
  preferredSubLang: string;
  autoLoadExternalSub: boolean;
  hwdecMode: 'd3d11va' | 'auto-copy' | 'd3d11va-copy' | 'videotoolbox' | 'auto' | 'software';
  rememberProgress: boolean;
  fallbackFont: string;
  cacheSizeMb: number;
  prefetchThreads: number;
  scraperSource: 'TMDB' | 'Bangumi' | 'TMDB + Bangumi';
  writeNfo: boolean;
  javaHomePath: string;
  /** "graphite" (default), a preset id, or #rrggbb. */
  accent: string;
  /** "solid": drawn by the app (identical on every PC); "system": Windows material. */
  windowMaterial: 'solid' | 'system';
  /** The app's own motion level, independent of Windows' animation setting. */
  motion: 'full' | 'reduced';
  /** 关闭模糊: every blur off (solid panels), for slower PCs. */
  blurOff?: boolean;
  /** Frames over the progress bar: 'auto' = local files only. */
  scrubPreview: 'auto' | 'on' | 'off';
  /** Stills for files without artwork: 'auto' = files on this PC only. */
  frameThumbs: 'auto' | 'on' | 'off';
  /** Keeps the network speed in the player's top bar. */
  showNetSpeed: boolean;
  homeStyle: HomeStyle;
  /** Hint banners the user closed. */
  hiddenTips: string[];
  /** Shows the account (avatar, name, sync); off by default. */
  accountEnabled: boolean;
  /** The first-launch 引导 on this PC: 'pending' shows it (Go settles it when the state opens). */
  onboarding?: 'pending' | 'done' | '';
  /** Preferred track languages, in order ("orig": the film's own). */
  audioLangs: string[];
  subLangs: string[];
  /** Arrow keys' jump, and the buttons' / J L's, in seconds. */
  seekShortSec: number;
  seekLongSec: number;
  /** 快进 and 快退 (buttons, arrow keys, J and L), in seconds. */
  seekForwardSec: number;
  seekBackSec: number;
  /** Jumps land on keyframes: instant, a little less exact. */
  keyframeSeek: boolean;
  /** Closing the library window keeps the app in the notification area. */
  closeToTray: boolean;
  /** Match films on the user's shares with TMDB. */
  scrapeEnabled: boolean;
  /** TMDB v3 API key or v4 read token. */
  tmdbKey: string;
  /** Enabled metadata sources, most trusted first. */
  scrapeProviders: string[];
  /** The camera in the player's toolbar. */
  screenshotButton: boolean;
  /** No HDR format mark when an HDR film starts. */
  hideHdrSplash?: boolean;
  /** No 观影票根 offered when a finished film's player closes. */
  ticketPromptOff?: boolean;
  /** 跳过片头/片尾 (episodes): skip without asking; the outro's button
   * doesn't play the next episode; no background audio analysis. */
  skipAutoIntro?: boolean;
  skipAutoOutro?: boolean;
  skipNext?: boolean;
  /** Playing from the library while a file plays opens another player. */
  multiInstance?: boolean;
  /** Search: no file-name index (nor crawl); folder names / path words left out of it; no TMDB scope; no recent searches. */
  searchIndexOff?: boolean;
  searchExclude?: string[];
  searchOnlineOff?: boolean;
  searchHistoryOff?: boolean;
  /** clipboard, saveas (ask each time) or folder (straight into screenshotFolder). */
  screenshotMode: 'clipboard' | 'saveas' | 'folder';
  screenshotFolder: string;
  /** The saving modes copy the picture too. */
  screenshotCopy: boolean;
  /** What the player does when a file ends. */
  endAction: EndAction;
  /** When the player's bars hide in full screen (absent: 3 seconds). */
  fullscreenHideChrome?: FullscreenHide;
  /** Matched films show their scraped title instead of the file name. */
  showScrapedTitle: boolean;
  /** Match files as they are shown; off = only when the user asks. */
  scrapeAuto: boolean;
  /** Fill what an NFO next to a film lacks from the network; off = the NFO as it is. */
  scrapeNfoOnline?: boolean;
  /** Language of scraped titles/overviews ('' = zh-CN) and preferred release country ('' = none). */
  scrapeLanguage: string;
  scrapeRegion: string;
  /** Open Blu-ray discs into their interactive menu by default instead of skipping straight to the main feature. */
  blurayMenuEnabled?: boolean;
  /** Keep the disc in its menu while the feature plays (no handover to direct playback). */
  discMenuKeep?: boolean;
  /** 字幕翻译: '' = Microsoft, 'ai' = the user's own AI service (protocol, address, model, key). */
  subTransEngine?: '' | 'ai';
  subTransProtocol?: string;
  subTransBaseUrl?: string;
  subTransModel?: string;
  subTransKey?: string;
  /** Target language ('' = zh-CN), and the original under the translation. */
  subTransLang?: string;
  subTransBoth?: boolean;
  /** 弹幕: the server's address (its token is part of it). */
  danmakuServer?: string;
  danmakuOff?: boolean;
  /** 在线字幕: the user's keys. */
  assrtKey?: string;
  openSubKey?: string;
  /** 关于 › 更新: 自动检查更新 off, 检查频率 in days (1, 3, 7), 自动下载更新 off. */
  updateCheckOff?: boolean;
  updateCheckDays: number;
  updateDownloadOff?: boolean;
  /** 扩展插件 › 自动更新扩展 off (this computer's). */
  extAutoUpdateOff?: boolean;
  /** 下载: the folder ('' = the default, reported in DownloadsState.dir). */
  downloadDir: string;
  /** Downloads at once (0 = 2). */
  downloadConcurrency: number;
  /** Speed limit in MB/s (0 = none). */
  downloadLimitMBps: number;
  /** Downloads keep going while something plays online (off: they pause). */
  downloadKeepWhilePlaying: boolean;
  /** A download is deleted once it was watched to the end. */
  downloadDeleteWatched: boolean;
}

export type EndAction = 'pause' | 'close' | 'loop';

/** 全屏时隐藏播放器界面: seconds after the pointer stops, never, or only
 * while the pointer is near the top or bottom edge. */
export type FullscreenHide = 'never' | '1' | '2' | '3' | '5' | 'edge';

/** welcome: a launch page; library: your own shelves; media: media servers first. */
export type HomeStyle = 'welcome' | 'library' | 'media';

export type DrawerTabId = 'subtitle' | 'audio' | 'hdr-map' | 'hdr-analysis' | 'chapters';

export interface PlayerSession {
  mediaId: string;
  standalone: boolean;
  isRealMpv?: boolean;
  playing: boolean;
  currentTimeSec: number;
  durationSec: number;
  volume: number;
  muted: boolean;
  playbackRate: number;
  audioTrackId: string;
  subtitleTrackId: string;
  audioDelayMs: number;
  audioDevice: string;
  audioDevices: { name: string; description: string }[];
  audioPassthrough: boolean;
  analysisMode: AnalysisMode;
  showTelemetryCard: boolean;
  showBlurayMenu: boolean;
  activeDrawerTab: DrawerTabId | null;
}

export interface MpvTrack {
  id: number;
  type: 'video' | 'audio' | 'sub';
  title: string;
  lang: string;
  codec: string;
  codecDesc?: string;
  profile?: string;
  selected: boolean;
  external: boolean;
  default?: boolean;
  forced?: boolean;
  image?: boolean;
  channels?: string;
  channelCount?: number;
  sampleRate?: number;
  width?: number;
  height?: number;
  fps?: number;
  doviProfile?: number;
}

export interface DiscTitleItem {
  playlist: string;
  label: string;
  duration: number;
  chapters: number;
  clips: number;
  main: boolean;
}

export interface BDJStatus {
  ready: boolean;
  jarReady: boolean;
  javaReady: boolean;
  javaHome?: string;
  javaSource: 'builtin' | 'custom' | 'system' | 'none';
  javaVersion?: string;
  jarPath?: string;
  runtimeSizeMb?: number;
}

export interface MpvLiveSnapshot {
  running: boolean;
  loading: boolean;
  title: string;
  path: string;
  mediaId: string;
  serverId: string;
  playing: boolean;
  timePos: number;
  duration: number;
  volume: number;
  muted: boolean;
  speed: number;
  audioId: number;
  subId: number;
  secondarySubId: number;
  audioDelayMs: number;
  subDelayMs: number;
  audioDevice: string;
  audioPassthrough: boolean;
  audioDevices: { name: string; description: string }[];
  tracks: MpvTrack[];
  chapters: { title: string; time: number }[];
  chapter: number;
  videoWidth: number;
  videoHeight: number;
  videoCodec: string;
  fps: number;
  bitrateMbps: number;
  /** Bytes a second the cache fills at. */
  netSpeed: number;
  hdrFormat: string;
  primaries: string;
  transfer: string;
  sigPeak: number;
  maxCll: number;
  maxFall: number;
  doviProfile: number;
  doviEl?: string;
  doviElDisabled?: boolean;
  hwdecCurrent: string;
  buffering: boolean;
  cacheEnd: number;
  seeking: boolean;
  eof: boolean;
  error: string;
  hasBlurayMenu: boolean;
  discMenuMode?: boolean;
  discMenuActive?: boolean;
  /** The menu's feature is being handed over to direct playback. */
  discHandoff?: boolean;
  /** This direct playback came from the disc's menu. */
  discFromMenu?: boolean;
  /** Why a disc asked to open in its menu plays directly (蓝光菜单 missing or off). */
  discNotice?: string;
  discPlaylist?: string;
  discTitles?: DiscTitleItem[];
  analysisMode: AnalysisMode;
  analysisOverlays?: AnalysisOverlays;
  splitCompare: boolean;
  /** fit, fill, stretch, original, or a forced ratio ("16:9"). */
  aspectMode?: string;
  /** Playing backward. */
  reverse?: boolean;
  /** The automatic performance step-down in use (0/absent: none; 1, 2). */
  /** The film's peak (nits, 0 unknown), the display's peak mpv maps to, and whether it gets HDR. */
  srcPeak?: number;
  targetPeak?: number;
  targetHdr?: boolean;
  /** The selected subtitle can be stretched. */
  subStretchable?: boolean;
  /** The title's logo, shown in place of the title text. */
  logoUrl?: string;
  /** A music file: no picture, the player shows the turntable. */
  audio?: boolean;
  /** An IPTV channel (no timeline); channelId says which. */
  live?: boolean;
  channelId?: string;
  /** Output level (dBFS, about -60..0, updated a few times a second) for the turntable's VU meter; undefined when unknown. */
  audioLevel?: number;
  matchedFonts: { name: string; matched: boolean; path?: string }[];
  startSec: number;
  updatedAt: number;
}

export interface PlayerWindowState {
  fullscreen: boolean;
  transitioning?: boolean;
  maximized: boolean;
  onTop: boolean;
  focused: boolean;
}
/* ---------- Scraping ---------- */

export interface MetaPerson {
  name: string;
  role: string;
  imageUrl?: string;
}

/** A file's match (TMDB), with servable image URLs. */
export interface MetaView {
  key: string;
  source: string;
  id: number;
  kind: 'movie' | 'tv' | string;
  title: string;
  originalTitle: string;
  year: number;
  overview: string;
  tagline: string;
  genres: string[];
  rating: number;
  runtimeMin: number;
  posterUrl?: string;
  backdropUrl?: string;
  logoUrl?: string;
  cast: MetaPerson[];
  season?: number;
  episode?: number;
  episodeTitle?: string;
  episodeOverview?: string;
  stillUrl?: string;
  locked: boolean;
  studios?: string[];
  directors?: string[];
  officialRating?: string;
  /** An NFO or artwork next to the file was used. */
  local?: boolean;
  /** The user's own data (自定义信息): re-scraping leaves it alone. */
  custom?: boolean;
}

export interface MetaCandidate {
  source: string;
  id: number;
  kind: string;
  title: string;
  originalTitle: string;
  year: number;
  overview: string;
  posterUrl: string;
  score: number;
}

export interface MetaGuess {
  title: string;
  altTitle: string;
  year: number;
  season: number;
  episode: number;
  kind: string;
  /** The kind comes from a marker (剧场版, S01E02), not a default. */
  kindSure?: boolean;
  /** 0-100: how surely the name names a film or series at all. */
  confidence?: number;
  /** A recording, test clip or hash name: never matched automatically. */
  junk?: boolean;
}

/** The match picker's first search: the file's guess and its candidates. */
export interface MetaSuggestion {
  guess: MetaGuess;
  candidates: MetaCandidate[];
}

/** The user's own data for a file (自定义信息). poster/backdrop: '' keeps
 * the current picture, 'none' removes it, else a URL or a local file path. */
export interface MetaCustom {
  title: string;
  originalTitle: string;
  year: number;
  kind: 'movie' | 'tv';
  season: number;
  episode: number;
  overview: string;
  poster: string;
  backdrop: string;
}

/** Anime4K's presets: Mode A/B/C and the doubled A+A/B+B/C+A. */
export type Anime4KMode = '' | 'a' | 'b' | 'c' | 'aa' | 'bb' | 'ca';

/** 画质增强 (mpv.Enhance). */
export interface EnhanceSettings {
  anime4k: Anime4KMode;
  /** The HQ shader chains (strong GPUs) instead of the fast ones. */
  anime4kHq: boolean;
  /** SDR films expanded on an HDR output; peak in nits, 0 the display's. */
  sdrToHdr: boolean;
  sdrToHdrPeak: number;
  /** HDR films on an SDR output; '' / 0 keep the 画面与 HDR panel's choice. */
  hdrCurve: '' | 'bt.2446a' | 'spline' | 'st2094-40';
  hdrContrast: number;
  hdrHighlights: '' | 'keep' | 'film';
  hdrSaturation: number;
  nvidiaVsr: boolean;
  nvidiaHdr: boolean;
  intelVsr: boolean;
  /** 插帧: off, mpv's own up to the display's rate, AMD's driver (twice the film's rate), or NVIDIA AI 插帧. */
  interp: '' | 'motion' | 'amd' | 'nvidia';
  /** How many times the film's rate NVIDIA AI 插帧 makes (4: up to 1080p). */
  interpRate?: 2 | 4;
}

export interface GpuAdapter {
  name: string;
  vendor: 'nvidia' | 'amd' | 'intel' | 'other';
  vendorId: number;
  deviceId: number;
  dedicatedMb: number;
}

/** What the 画质增强 panel may offer on this computer. */
export interface EnhanceCaps {
  gpuName: string;
  gpuVendor: '' | GpuAdapter['vendor'];
  adapters: GpuAdapter[] | null;
  anime4k: boolean;
  nvidiaVsr: boolean;
  nvidiaHdr: boolean;
  /** An AMD GPU renders: its driver can interpolate. */
  amdFrc?: boolean;
  /** NVIDIA AI 插帧 is installed and runs on this card. */
  nvidiaInterp?: boolean;
  intelVsr: boolean;
  /** Why the hardware features are off, when they are. */
  hwNote: string;
  current: EnhanceSettings;
  /** The extension list (the player's panels offer the downloads of 画面增强 and HDR 分析). */
  extensions: ExtensionItem[] | null;
}

/** What NVIDIA AI 插帧 still needs: the card, and NVIDIA's own libraries (downloaded apart). */
export interface NvidiaInterpStatus {
  supported: boolean;
  driver?: string;
  libraries: boolean;
  version: string;
  size: number;
  licenseUrl: string;
  termsUrl: string;
}

/** The scraping queue's progress since it last went idle. */
export interface ScrapeStatus {
  running: boolean;
  total: number;
  done: number;
  matched: number;
  unmatched: number;
  failed: number;
  current: string;
  lastError?: string;
  /** Failed files (source errors) that can be retried. */
  retryable?: number;
}
