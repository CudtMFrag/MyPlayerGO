import type { DanmakuComment, DanmakuState, DanmakuStyle } from '../components/player/danmaku';
import { t } from '../i18n';
import type {
  AnalysisMode,
  AnalysisOverlays,
  BDJStatus,
  DirListing,
  DriveFormInfo,
  DriveSignInState,
  EnhanceCaps,
  EnhanceSettings,
  NvidiaInterpStatus,
  ExtensionCatalog,
  ExtensionItem,
  ExtensionProgress,
  FullscreenHide,
  HdrPreset,
  FolderShortcut,
  FontFolder,
  HdrToneMappingSettings,
  HistoryEntry,
  LocalProfile,
  MediaItem,
  MountServer,
  MpvLiveSnapshot,
  PlayerWindowState,
  ItemDetail,
  MSHome,
  MSItem,
  MSPage,
  MSPerson,
  MetaCandidate,
  FolderCover,
  FolderEpisode,
  MetaCustom,
  MetaGuess,
  MetaSuggestion,
  MetaView,
  ScrapeStatus,
  MSQuery,
  MSUser,
  PlexAccount,
  PlexPin,
  PlexServer,
  ProbeResult,
  SidebarPin,
  ServerTestResult,
  SoftwareSettings,
  SubtitleStyleSettings,
  SubTransState,
  SubSyncState,
  WatchedItem,
} from '../types/app';

declare global {
  interface Window {
    mygo?: {
      platform?: string;
      call?: (method: string, ...args: unknown[]) => Promise<unknown>;
      on?: (event: string, fn: (payload: unknown) => void) => () => void;
    };
  }
}

/** What the turntable screen shows about a music file (PlayerMusicInfo). */
/** An account found in a sync folder (to add it here, or to see its username is taken). */
export interface RemoteAccount {
  id: string;
  username: string;
  name: string;
  emoji?: string;
  avatar?: string;
  signature?: string;
  /** It has an 账户密码 (adding it asks for it). */
  hasPassword?: boolean;
}

export interface MusicInfo {
  key: string;
  title: string;
  artist: string;
  album: string;
  albumArtist?: string;
  genre?: string;
  year?: number;
  track?: number;
  trackTotal?: number;
  disc?: number;
  discTotal?: number;
  coverUrl?: string;
  coverSource?: 'embedded' | 'folder';
  bitDepth?: number;
  sampleRate?: number;
}

export interface NowPlaying {
  running: boolean;
  title: string;
  playing: boolean;
  timePos: number;
  duration: number;
  mediaId: string;
}

/** An extra player process (multiple players allowed), as the library
 * window's mini player lists it. */
export interface InstancePlayer extends NowPlaying {
  id: string;
  /** Its window is hidden (background play). */
  hidden: boolean;
}

export interface BackendStatePayload {
  servers: MountServer[];
  shortcuts: FolderShortcut[];
  fontFolders: FontFolder[];
  extensions: ExtensionItem[];
  profiles: LocalProfile[];
  activeProfileId: string;
  favoriteIds: string[];
  history: HistoryEntry[];
  settings: SoftwareSettings;
  defaultSubtitleStyle: SubtitleStyleSettings;
  defaultHdrMap: HdrToneMappingSettings;
  pins: SidebarPin[];
  /** The sidebar's order of pinned servers and folders ("server:<id>", "pin:<id>", "shortcut:<id>"). */
  sidebarOrder?: string[];
  watched?: string[];
  gatewayBase: string;
  mpvVersion: string;
  mpvAvailable: boolean;
  portableDir: string;
}

/** What 恢复默认 resets (internal/store/reset.go): a settings page, the player's subtitle style or HDR mapping, or everything. */
export type SettingsResetScope = 'appearance' | 'general' | 'playback' | 'subtitle' | 'hdr' | 'fonts' | 'library' | 'lab' | 'player' | 'app' | 'all';

/** The subtitle style and HDR mapping after 恢复默认 (to the player pages). */
export interface PlayerDefaults {
  defaultSubtitleStyle: SubtitleStyleSettings;
  defaultHdrMap: HdrToneMappingSettings;
}

export function isMyGoDesktop(): boolean {
  return typeof window !== 'undefined' && typeof window.mygo?.call === 'function';
}

export function getDesktopPlatform(): 'windows' | 'darwin' | 'linux' | 'web' {
  const p = window.mygo?.platform;
  // mygo names Windows "win32" (as Node does).
  if (p === 'windows' || p === 'win32') return 'windows';
  if (p === 'darwin' || p === 'linux') return p;
  return 'web';
}

export function isMacOS(): boolean {
  const p = getDesktopPlatform();
  if (p !== 'web') return p === 'darwin';
  return typeof navigator !== 'undefined' && /mac/i.test(navigator.platform || navigator.userAgent);
}

/** Formats a primary shortcut label ("⌘K" on macOS, "Ctrl K" elsewhere). */
export function modKbd(key: string): string {
  return isMacOS() ? `⌘${key}` : `Ctrl ${key}`;
}

/** True when the platform's primary shortcut modifier is held (Cmd on macOS, Ctrl elsewhere). */
export function hasModKey(e: { ctrlKey: boolean; metaKey: boolean }): boolean {
  return isMacOS() ? e.metaKey : e.ctrlKey;
}

async function rpc<T>(method: string, ...args: unknown[]): Promise<T> {
  if (!window.mygo?.call) {
    throw new Error(`Desktop bridge unavailable for ${method}`);
  }
  return (await window.mygo.call(`AppAPI.${method}`, ...args)) as T;
}

/** Subscribes to a Go event; returns the unsubscribe function. */
export function onDesktopEvent<T>(name: string, fn: (payload: T) => void): () => void {
  return window.mygo?.on?.(name, (p) => fn(p as T)) ?? (() => {});
}

/** The message of a rejected call, without the bridge's prefix. */
export function errorMessage(err: unknown): string {
  const m = err instanceof Error ? err.message : String(err ?? '');
  return m.replace(/^AppAPI\.\w+:\s*/, '').trim() || t('common.operationFailed');
}

/** What the player pages read from the settings. */
export interface ScreenshotResult {
  path?: string;
  copied: boolean;
  cancelled?: boolean;
}

/** A metadata source (never carries a key). */
export interface MetaProvider {
  id: string;
  name: string;
  desc: string;
  needsKey: boolean;
  ready: boolean;
  builtinKey: boolean;
}

/** A file's own bit rates in bits a second (0: it doesn't say). */
export interface FileRates {
  overall: number;
  video: number;
  /** Worked out, not written in the file. */
  videoAbout: boolean;
  /** Per audio track, in the file's order. */
  audio: number[];
}

/** Which film 在线字幕 is about. */
export interface OnlineSubFilm {
  serverId: string;
  path: string;
  itemId: string;
  file: string;
  title: string;
  originalTitle: string;
  year: number;
  season: number;
  episode: number;
  durationSec: number;
}
export interface OnlineSubState {
  /** Subtitle files next to the film. */
  beside: string[];
  /** The one the app loads with it; temp: until the app is closed. */
  name: string;
  temp: boolean;
}
export type OnlineSubSourceId = 'xunlei' | 'assrt' | 'opensubtitles';
export interface OnlineSub {
  id: string;
  source: OnlineSubSourceId;
  /** Orders the results of all sources together. */
  score: number;
  name: string;
  ext: string;
  lang: string;
  durationSec: number;
  best: boolean;
}

export interface PlayerPrefs {
  showNetSpeed: boolean;
  screenshotButton: boolean;
  hdrSplash: boolean;
  seekForwardSec: number;
  seekBackSec: number;
  keyframeSeek: boolean;
  language?: 'zh-CN' | 'en-US';
  /** 关闭模糊: no blur anywhere (solid panels, no blur under the islands). */
  blurOff?: boolean;
  /** 全屏时隐藏播放器界面 (the settings' fullscreenHideChrome). */
  hideChrome?: FullscreenHide;
  /** The app's theme resolved to light or dark (the music screen follows it). */
  theme?: 'light' | 'dark';
}

/** How much a media server holds. */
export interface MSCounts {
  movies: number;
  series: number;
  episodes: number;
  albums: number;
  songs: number;
  boxsets: number;
}

let blurSeq = 0;
/** Orders the island-blur calls (they may reach Go out of order). */
function nextBlurSeq(): number {
  blurSeq = Math.max(blurSeq + 1, Date.now());
  return blurSeq;
}

export const desktopBridge = {
  isDesktop: isMyGoDesktop,

  getState: () => rpc<BackendStatePayload>('GetState'),
  saveSettings: (settings: SoftwareSettings) => rpc<void>('SaveSettings', settings),
  saveSubtitleDefaults: (s: SubtitleStyleSettings) => rpc<void>('SaveSubtitleDefaults', s),
  saveHdrDefaults: (h: HdrToneMappingSettings) => rpc<void>('SaveHdrDefaults', h),
  /** 恢复默认设置: one scope back to its defaults; returns the new state. */
  settingsReset: (scope: SettingsResetScope) => rpc<BackendStatePayload>('SettingsReset', scope),
  setTheme: (theme: string) => rpc<void>('SetTheme', theme),

  pickVideoFile: () => rpc<string>('PickVideoFile'),
  pickFolder: (title: string) => rpc<string>('PickFolder', title),
  pickSubtitleFile: () => rpc<string>('PickSubtitleFile'),

  // Servers
  saveServers: (servers: MountServer[]) => rpc<void>('SaveServers', servers),
  upsertServer: (server: MountServer) => rpc<MountServer>('UpsertServer', server),
  deleteServer: (id: string) => rpc<void>('DeleteServer', id),
  testServer: (server: MountServer) => rpc<ServerTestResult>('TestServer', server),
  parseServerAddress: (protocol: string, address: string) =>
    rpc<Pick<MountServer, 'scheme' | 'host' | 'port' | 'path'>>('ParseServerAddress', protocol, address),
  listDirectory: (serverId: string, path: string) => rpc<DirListing>('ListDirectory', serverId, path),
  /** Makes a folder on a server (新建文件夹 when choosing a sync folder). */
  serverMakeFolder: (serverId: string, path: string) => rpc<void>('ServerMakeFolder', serverId, path),
  listLocalDirectory: (shortcutId: string, path: string) => rpc<DirListing>('ListLocalDirectory', shortcutId, path),
  browseServer: (serverId: string, subPath: string) => rpc<MediaItem[]>('BrowseServer', serverId, subPath),

  saveShortcuts: (shortcuts: FolderShortcut[]) => rpc<void>('SaveShortcuts', shortcuts),
  savePins: (pins: SidebarPin[]) => rpc<void>('SavePins', pins),
  saveSidebarOrder: (keys: string[]) => rpc<void>('SaveSidebarOrder', keys),
  probeMedia: (serverId: string, path: string) => rpc<ProbeResult>('ProbeMedia', serverId, path),
  /** What the containers of these files declare (Dolby Vision, transfer), by path. */
  mediaFacts: (serverId: string, paths: string[]) => rpc<Record<string, import('./facts').VideoFacts>>('MediaFacts', serverId, paths),
  revealInExplorer: (path: string) => rpc<void>('RevealInExplorer', path),
  onlineSubState: (f: OnlineSubFilm) => rpc<OnlineSubState>('OnlineSubState', f),
  onlineSubSearch: (f: OnlineSubFilm, query: string, src: OnlineSubSourceId) => rpc<{ query: string; list: OnlineSub[] }>('OnlineSubSearch', f, query, src),
  onlineSubSources: () => rpc<{ id: OnlineSubSourceId; ready: boolean; on: boolean }[]>('OnlineSubSources'),
  onlineSubSetSource: (src: OnlineSubSourceId, on: boolean) => rpc<void>('OnlineSubSetSource', src, on),
  /** The playing film (no path: it takes no subtitles from outside). */
  onlineSubPlaying: () => rpc<OnlineSubFilm>('OnlineSubPlaying'),
  /** Shows one over the playing film at once. */
  onlineSubApply: (id: string, save: boolean) => rpc<{ place: '' | 'beside' | 'app'; name: string }>('OnlineSubApply', id, save),
  onlineSubUse: (f: OnlineSubFilm, id: string) => rpc<void>('OnlineSubUse', f, id),
  onlineSubSave: (f: OnlineSubFilm, id: string) => rpc<{ place: 'beside' | 'app'; name: string }>('OnlineSubSave', f, id),
  onlineSubForget: (f: OnlineSubFilm) => rpc<void>('OnlineSubForget', f),
  mediaServerDetail: (serverId: string, itemId: string) => rpc<ItemDetail>('MediaServerDetail', serverId, itemId),
  // Jellyfin / Emby
  msHome: (serverId: string) => rpc<MSHome>('MSHome', serverId),
  msUser: (serverId: string) => rpc<MSUser>('MSUser', serverId),
  msItems: (serverId: string, q: MSQuery) => rpc<MSPage>('MSItems', serverId, { parentId: '', types: [], sortBy: 'name', sortOrder: 'asc', filters: [], genres: [], personIds: [], studioIds: [], tags: [], years: [], search: '', start: 0, limit: 120, recursive: false, ...q }),
  msItem: (serverId: string, id: string) => rpc<MSItem>('MSItem', serverId, id),
  msSeasons: (serverId: string, seriesId: string) => rpc<MSItem[]>('MSSeasons', serverId, seriesId),
  msEpisodes: (serverId: string, seriesId: string, seasonId: string) => rpc<MSItem[]>('MSEpisodes', serverId, seriesId, seasonId),
  msNextUp: (serverId: string, seriesId: string) => rpc<MSItem | null>('MSNextUp', serverId, seriesId),
  msSimilar: (serverId: string, id: string) => rpc<MSItem[]>('MSSimilar', serverId, id),
  msGenres: (serverId: string, parentId: string) => rpc<string[]>('MSGenres', serverId, parentId),
  msPerson: (serverId: string, id: string) => rpc<MSPerson>('MSPerson', serverId, id),
  msCounts: (serverId: string) => rpc<MSCounts>('MSCounts', serverId),
  // Plex: signing in with a Plex account, then picking one of its servers
  driveSignInStart: (kind: string, serverId: string, opts: Record<string, string>) => rpc<DriveSignInState>('DriveSignInStart', kind, serverId, opts),
  /** 更多网盘: every other drive OpenList knows, and what each asks for. */
  driveForms: () => rpc<DriveFormInfo[]>('DriveForms'),
  driveFormOf: (kind: string) => rpc<DriveFormInfo>('DriveFormOf', kind),
  driveSignInForm: (kind: string, serverId: string, name: string, values: Record<string, string>) => rpc<MountServer>('DriveSignInForm', kind, serverId, name, values),
  driveSignInCancel: (id: number) => rpc<void>('DriveSignInCancel', id),
  /** Shows the drive's own page, for its other ways to sign in. */
  driveSignInPage: (id: number) => rpc<void>('DriveSignInPage', id),
  plexSignInStart: () => rpc<PlexPin>('PlexSignInStart'),
  plexSignInCheck: (id: number) => rpc<PlexAccount>('PlexSignInCheck', id),
  plexServers: (token: string) => rpc<PlexServer[]>('PlexServers', token),
  openExternal: (url: string) => rpc<void>('OpenExternal', url),
  // Scraping
  metaLookup: (reqs: { key: string; name: string }[]) => rpc<Record<string, MetaView>>('MetaLookup', reqs),
  metaSearch: (query: string, year: number, kind: string, source = '') => rpc<MetaCandidate[]>('MetaSearch', query, year, kind, source),
  metaBackdrop: (key: string) => rpc<string>('MetaBackdrop', key),
  metaGuess: (name: string) => rpc<MetaGuess>('MetaGuess', name),
  metaApply: (key: string, source: string, kind: string, id: number, season: number, episode: number) => rpc<MetaView>('MetaApply', key, source || 'tmdb', kind, id, season, episode),
  metaProviders: () => rpc<MetaProvider[]>('MetaProviders'),
  metaForget: (key: string) => rpc<void>('MetaForget', key),
  metaTestKey: (key: string) => rpc<void>('MetaTestKey', key),
  metaCacheInfo: () => rpc<{ bytes: number; files: number }>('MetaCacheInfo'),
  metaClear: () => rpc<void>('MetaClear'),
  metaSuggest: (key: string, name: string) => rpc<MetaSuggestion>('MetaSuggest', key, name),
  metaPreview: (source: string, kind: string, id: number) => rpc<MetaView>('MetaPreview', source || 'tmdb', kind, id),
  metaRescrape: (reqs: { key: string; name: string }[]) => rpc<number>('MetaRescrape', reqs),
  metaReset: (key: string, name: string) => rpc<void>('MetaReset', key, name),
  metaSaveCustom: (key: string, c: MetaCustom) => rpc<MetaView>('MetaSaveCustom', key, c),
  metaPickImage: () => rpc<string>('MetaPickImage'),
  metaScrapeFolder: (kind: 'server' | 'shortcut', id: string, path: string, force: boolean) =>
    rpc<{ videos: number; queued: number }>('MetaScrapeFolder', kind, id, path, force),
  folderCover: (kind: 'server' | 'shortcut', id: string, path: string, fresh: boolean) => rpc<FolderCover>('FolderCover', kind, id, path, fresh),
  folderEpisodes: (kind: 'server' | 'shortcut', id: string, path: string) => rpc<FolderEpisode[]>('FolderEpisodes', kind, id, path),
  metaRescrapeAll: () => rpc<number>('MetaRescrapeAll'),
  metaClearMisses: () => rpc<number>('MetaClearMisses'),
  metaScrapeStatus: () => rpc<ScrapeStatus>('MetaScrapeStatus'),
  metaScrapeStop: () => rpc<void>('MetaScrapeStop'),
  metaRetryFailed: () => rpc<number>('MetaRetryFailed'),
  setCaptionDark: (dark: boolean) => rpc<void>('SetCaptionDark', dark),
  msSetPlayed: (serverId: string, id: string, played: boolean) => rpc<void>('MSSetPlayed', serverId, id, played),
  msSetFavorite: (serverId: string, id: string, fav: boolean) => rpc<void>('MSSetFavorite', serverId, id, fav),
  speedTestStart: (serverId: string, path: string, isFile: boolean) => rpc<number>('SpeedTestStart', serverId, path, isFile),
  speedTestCancel: () => rpc<void>('SpeedTestCancel'),
  frameThumbCacheInfo: () => rpc<{ bytes: number; files: number }>('FrameThumbCacheInfo'),
  clearFrameThumbs: () => rpc<void>('ClearFrameThumbs'),
  scanFolder: (folderPath: string, shortcutId: string) => rpc<MediaItem[]>('ScanFolder', folderPath, shortcutId),
  scanAllSources: () => rpc<MediaItem[]>('ScanAllSources'),
  getCachedLibrary: () => rpc<MediaItem[]>('GetCachedLibrary'),

  addFontFolder: (folderPath: string) => rpc<FontFolder>('AddFontFolder', folderPath),
  rescanFontFolder: (folderId: string) => rpc<FontFolder>('RescanFontFolder', folderId),
  saveFontFolders: (folders: FontFolder[]) => rpc<void>('SaveFontFolders', folders),

  saveFavorites: (ids: string[]) => rpc<void>('SaveFavorites', ids),
  setWatched: (items: WatchedItem[], on: boolean) => rpc<void>('SetWatched', items, on),
  saveHistory: (entries: HistoryEntry[]) => rpc<void>('SaveHistory', entries),
  saveProfiles: (profiles: LocalProfile[], activeId: string) => rpc<void>('SaveProfiles', profiles, activeId),
  accountTestSync: (p: LocalProfile) => rpc<ServerTestResult>('AccountTestSync', p),
  accountSyncNow: () => rpc<{ lastSynced: string; changed: boolean }>('AccountSyncNow'),
  accountListRemote: (p: LocalProfile) => rpc<RemoteAccount[]>('AccountListRemote', p),
  /** The first 创建账户: names the default account (which keeps everything). */
  accountNameDefault: (p: LocalProfile) => rpc<BackendStatePayload>('AccountNameDefault', p),
  /** 添加账户: creates an account and switches to it. */
  accountCreate: (p: LocalProfile, copyPrefs: boolean) => rpc<BackendStatePayload>('AccountCreate', p, copyPrefs),
  accountSwitch: (id: string) => rpc<BackendStatePayload>('AccountSwitch', id),
  accountRemove: (id: string, deleteCloud: boolean) => rpc<BackendStatePayload>('AccountRemove', id, deleteCloud),
  /** 账户密码: set (current ''), change, or remove (next '') the active cloud account's. */
  accountPasswordSet: (current: string, next: string) => rpc<{ lastSynced: string; changed: boolean }>('AccountPasswordSet', current, next),
  /** 账户密码 set on another PC, entered here. */
  accountPasswordEnter: (pass: string) => rpc<{ lastSynced: string; changed: boolean }>('AccountPasswordEnter', pass),
  /** 开启云同步 / 更改位置: mode 'new' (username: 另存为新账户) or 'merge' with the folder's account of its username. */
  accountCloudEnable: (loc: LocalProfile, mode: 'new' | 'merge', username: string) => rpc<BackendStatePayload>('AccountCloudEnable', loc, mode, username),
  /** 停止云同步: back to a local account, the cloud file left alone. */
  accountCloudDisable: (id: string) => rpc<BackendStatePayload>('AccountCloudDisable', id),
  /** 从云端添加: the folder's account as a new account here (its 账户密码 when it has one). */
  accountAddFromCloud: (loc: LocalProfile, remoteId: string, pass: string) => rpc<BackendStatePayload>('AccountAddFromCloud', loc, remoteId, pass),
  /** 登录云端账户: mode '' becomes the account on a fresh install, else answers ask (nothing changed); 'merge' joins it, 'new' adds it. */
  accountSignIn: (loc: LocalProfile, remoteId: string, pass: string, mode: '' | 'merge' | 'new') => rpc<BackendStatePayload & { ask?: boolean }>('AccountSignIn', loc, remoteId, pass, mode),
  saveExtensions: (exts: ExtensionItem[]) => rpc<void>('SaveExtensions', exts),
  /** Downloads an extension (progress: myplayergo:extension-progress); returns the updated list. */
  extensionInstall: (id: string) => rpc<ExtensionItem[]>('ExtensionInstall', id),
  extensionUninstall: (id: string) => rpc<ExtensionItem[]>('ExtensionUninstall', id),
  subTransGet: () => rpc<SubTransState>('SubTransGet'),
  subTransStart: () => rpc<SubTransState>('SubTransStart'),
  subSyncGet: () => rpc<SubSyncState>('SubSyncGet'),
  subSyncStart: (extend: boolean) => rpc<void>('SubSyncStart', extend),
  subSyncCancel: () => rpc<void>('SubSyncCancel'),
  subSyncRestore: () => rpc<void>('SubSyncRestore'),
  subTransStop: () => rpc<SubTransState>('SubTransStop'),
  subTransOptions: (lang: string, both: boolean) => rpc<SubTransState>('SubTransOptions', lang, both),
  subTransTest: (s: SoftwareSettings) => rpc<string>('SubTransTest', s),
  extensionStatus: (id: string) => rpc<ExtensionProgress>('ExtensionStatus', id),
  /** The extension catalogue (cached by Go for a few minutes unless refresh). */
  extensionCatalog: (refresh = false) => rpc<ExtensionCatalog>('ExtensionCatalog', refresh),
  exportConfig: () => rpc<string>('ExportConfig'),
  importConfig: () => rpc<BackendStatePayload>('ImportConfig'),

  // Player
  playMedia: (req: {
    path: string;
    title: string;
    serverId: string;
    mediaId: string;
    startSec: number;
    hasBlurayMenu: boolean;
    standalone: boolean;
    reportItemId?: string;
    logoUrl?: string;
    blurayMenu?: boolean;
    forceDirect?: boolean;
    discPlaylist?: string;
    /** Multiple players allowed: open another player if one plays. */
    newWindow?: boolean;
  }) => rpc<MpvLiveSnapshot>('PlayMedia', req),
  /** Whether the file played has a previous / next one in its folder (the taskbar thumbnail's buttons). */
  playerSetQueue: (hasPrev: boolean, hasNext: boolean) => rpc<void>('PlayerSetQueue', hasPrev, hasNext),
  searchIndexCount: () => rpc<number>('SearchIndexCount'),
  searchClearIndex: () => rpc<void>('SearchClearIndex'),
  searchRecrawl: () => rpc<void>('SearchRecrawl'),
  stopMpv: () => rpc<void>('StopMpv'),
  getMpvSnapshot: () => rpc<MpvLiveSnapshot>('GetMpvSnapshot'),
  mpvSetPause: (paused: boolean) => rpc<void>('MpvSetPause', paused),
  mpvTogglePause: () => rpc<void>('MpvTogglePause'),
  mpvSeek: (seconds: number, relative: boolean) => rpc<void>('MpvSeek', seconds, relative),
  mpvSeekFast: (seconds: number) => rpc<void>('MpvSeekFast', seconds),
  mpvSeekKeyframe: (dir: 1 | -1) => rpc<void>('MpvSeekKeyframe', dir),
  mpvSetVolume: (vol: number, muted: boolean) => rpc<void>('MpvSetVolume', vol, muted),
  mpvSetSpeed: (speed: number) => rpc<void>('MpvSetSpeed', speed),
  mpvSetReverse: (on: boolean) => rpc<void>('MpvSetReverse', on),
  mpvSetTrack: (kind: 'audio' | 'sub' | 'sub2', id: number) => rpc<void>('MpvSetTrack', kind, id),
  mpvAddSubtitle: (subPath: string) => rpc<void>('MpvAddSubtitle', subPath),
  mpvSetSubDelay: (ms: number) => rpc<void>('MpvSetSubDelay', Math.round(ms)),
  mpvApplySubtitleStyle: (style: SubtitleStyleSettings) => rpc<void>('MpvApplySubtitleStyle', style),
  mpvSetAudioOptions: (device: string, passthrough: boolean, delayMs: number) =>
    rpc<void>('MpvSetAudioOptions', device, passthrough, delayMs),
  mpvApplyHdrMap: (hdr: HdrToneMappingSettings) => rpc<void>('MpvApplyHdrMap', hdr),
  mpvSetAnalysisMode: (mode: AnalysisMode) => rpc<void>('MpvSetAnalysisMode', mode),
  mpvSetAnalysisOverlays: (o: AnalysisOverlays) => rpc<void>('MpvSetAnalysisOverlays', o),
  mpvSetDoviEL: (enabled: boolean) => rpc<void>('MpvSetDoviEL', enabled),
  // 画质增强
  mpvApplyEnhance: (e: EnhanceSettings) => rpc<void>('MpvApplyEnhance', e),
  enhanceCaps: () => rpc<EnhanceCaps>('EnhanceCaps'),
  nvidiaInterpStatus: () => rpc<NvidiaInterpStatus>('NvidiaInterpStatus'),
  nvidiaVfxInstall: (accepted: boolean) => rpc<void>('NvidiaVfxInstall', accepted),
  nvidiaVfxCancel: () => rpc<void>('NvidiaVfxCancel'),
  /** The installed HDR mapping presets (extensions). */
  hdrPresets: () => rpc<HdrPreset[]>('HdrPresets'),
  mpvToggleOsdStats: () => rpc<void>('MpvToggleOsdStats'),
  mpvOpenBlurayMenu: () => rpc<void>('MpvOpenBlurayMenu'),
  mpvDiscNav: (action: string, x = -1, y = -1) => rpc<void>('MpvDiscNav', action, x, y),
  mpvSwitchDiscMode: (menu: boolean, playlist = '') => rpc<MpvLiveSnapshot>('MpvSwitchDiscMode', menu, playlist),
  bdjRuntimeStatus: () => rpc<BDJStatus>('BDJRuntimeStatus'),
  mpvSetChapter: (index: number) => rpc<void>('MpvSetChapter', index),
  mpvSetAspect: (mode: string) => rpc<void>('MpvSetAspect', mode),
  /** `floats`: how many of the first rects float (cards, menus, prompts) rather than being islands; HDR 分析's panels make room only for islands. */
  mpvSetIslandBlur: (b: { mode: 'show' | 'hide' | 'off'; rects?: number[]; title?: number[]; level?: number; floats?: number }) =>
    rpc<void>('MpvSetIslandBlur', { rects: [], title: [], level: 1, floats: 0, ...b, seq: nextBlurSeq() }),

  playerSetInsets: (top: number, right: number, bottom: number, left: number) =>
    rpc<void>('PlayerSetInsets', top, right, bottom, left),
  playerWindowAction: (action: 'minimize' | 'maximize' | 'close' | 'fullscreen' | 'exit-fullscreen' | 'library' | 'start-drag' | 'background') =>
    rpc<void>('PlayerWindowAction', action),
  playerPopupLayer: (mode: 'off' | 'passive' | 'interactive') => rpc<void>('PlayerPopupSet', mode, nextBlurSeq()),
  playerPopupHot: (rects: { x: number; y: number; width: number; height: number }[]) => rpc<void>('PlayerPopupHot', rects, nextBlurSeq()),
  playerGetWindowState: () => rpc<PlayerWindowState>('PlayerGetWindowState'),
  playerScreenshot: () => rpc<ScreenshotResult>('PlayerScreenshot'),
  playerScreenshotDir: () => rpc<string>('PlayerScreenshotDir'),
  subtitleFonts: () => rpc<{ family: string; label: string }[]>('SubtitleFonts'),
  mpvStats: () => rpc<Record<string, unknown>>('MpvStats'),
  danmakuGet: () => rpc<DanmakuState>('DanmakuGet'),
  danmakuComments: () => rpc<DanmakuComment[]>('DanmakuComments'),
  danmakuSetOn: (on: boolean) => rpc<void>('DanmakuSetOn', on),
  danmakuSetStyle: (s: DanmakuStyle) => rpc<void>('DanmakuSetStyle', s),
  danmakuSetServer: (addr: string) => rpc<void>('DanmakuSetServer', addr),
  danmakuReload: () => rpc<void>('DanmakuReload'),
  danmakuSetOffset: (ms: number) => rpc<void>('DanmakuSetOffset', ms),
  danmakuSearch: (q: string) => rpc<{ id: number; bangumi: string; title: string; type: string; episodes: number }[]>('DanmakuSearch', q),
  danmakuEpisodesOf: (bangumi: string) => rpc<{ list: { id: number; title: string; number: string }[]; current: number }>('DanmakuEpisodesOf', bangumi),
  danmakuPick: (bangumi: string, e: { id: number; title: string; number: string }) => rpc<void>('DanmakuPick', bangumi, e),
  danmakuOpenFile: () => rpc<void>('DanmakuOpenFile'),
  /** The playing file's own bit rates (read once per file). */
  playerFileRates: () => rpc<FileRates>('PlayerFileRates'),
  playerThumbnail: (sec: number) => rpc<string>('PlayerThumbnail', sec),
  playerThumbnailNear: (sec: number) => rpc<string>('PlayerThumbnailNear', sec),
  playerPreviewEnabled: () => rpc<boolean>('PlayerPreviewEnabled'),
  /** The playing music file's tags and cover (read once per file). */
  playerMusicInfo: () => rpc<MusicInfo>('PlayerMusicInfo'),
  /** The windowed player's caption buttons: light or dark glyphs. */
  playerCaptionTheme: (theme: 'light' | 'dark') => rpc<void>('PlayerCaptionTheme', theme),
  playerPrefs: () => rpc<PlayerPrefs>('PlayerPrefs'),
  playerShowNetSpeed: (on: boolean) => rpc<void>('PlayerShowNetSpeed', on),
  showMainWindow: () => rpc<void>('ShowMainWindow'),
  showPlayer: () => rpc<void>('ShowPlayer'),
  getNowPlaying: () => rpc<NowPlaying>('GetNowPlaying'),
  /** The extra players; updates come as 'myplayergo:players'. */
  getPlayers: () => rpc<InstancePlayer[]>('GetPlayers'),
  playerCommand: (id: string, cmd: 'toggle' | 'show' | 'stop') => rpc<void>('PlayerCommand', id, cmd),
};
