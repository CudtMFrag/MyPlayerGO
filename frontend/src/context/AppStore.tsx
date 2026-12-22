import React, { createContext, useCallback, useContext, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { extLabel, getMessages, normalizeLocale, profileNameLabel, setLocale, t } from '../i18n';
import {
  DEFAULT_HDR_MAP,
  DEFAULT_SUBTITLE_STYLE,
  INITIAL_EXTENSIONS,
  INITIAL_FAVORITE_IDS,
  INITIAL_FONT_FOLDERS,
  INITIAL_HISTORY,
  INITIAL_MEDIA,
  INITIAL_PROFILES,
  INITIAL_SERVERS,
  INITIAL_SHORTCUTS,
  INITIAL_SOFTWARE_SETTINGS,
} from '../data/mockData';
import { isCloudAccount, syncLocationLabel } from '../lib/syncLocation';
import { desktopBridge, errorMessage, isMyGoDesktop, onDesktopEvent, type BackendStatePayload, type RemoteAccount, type SettingsResetScope } from '../lib/bridge';
import { applyAccent } from '../lib/accent';
import { applyBlurOff } from '../lib/blurPref';
import { queueFor, queueState, queueStep } from '../lib/queue';
import { metaOf } from '../lib/meta';
import { mockListDirectory, mockTestServer, displayAddress, playablePath } from '../lib/servers';
import type {
  AnalysisMode,
  DirListing,
  EnhanceFeatureKey,
  ExtensionItem,
  ExtensionProgress,
  FolderShortcut,
  FontFolder,
  HdrToneMappingSettings,
  HistoryEntry,
  LocalProfile,
  MainNavId,
  MediaItem,
  MountServer,
  PlayerSession,
  ProtocolType,
  ResolvedTheme,
  ServerTestResult,
  SidebarPin,
  SoftwareSettings,
  SubtitleStyleSettings,
  WatchedItem,
} from '../types/app';

interface AppContextValue {
  isDesktop: boolean;
  mpvVersion: string;
  mpvAvailable: boolean;
  portableDir: string;
  /** The local gateway's base URL (frame thumbnails, posters). */
  gatewayBase: string;
  booted: boolean;

  nav: MainNavId;
  setNav: (nav: MainNavId) => void;
  sidebarCollapsed: boolean;
  setSidebarCollapsed: (v: boolean) => void;
  resolvedTheme: ResolvedTheme;
  settings: SoftwareSettings;
  updateSettings: (patch: Partial<SoftwareSettings>) => void;
  /** 恢复默认设置: one scope (a settings page, subtitles, HDR, or all) back to its defaults; user data and keys stay. */
  resetSettings: (scope: SettingsResetScope) => Promise<void>;
  searchQuery: string;
  setSearchQuery: (q: string) => void;

  media: MediaItem[];
  refreshLibrary: () => Promise<void>;
  scanning: boolean;

  servers: MountServer[];
  saveServer: (server: MountServer) => Promise<MountServer>;
  /** Removes a server; the one the account syncs through asks first (force: asked already). */
  deleteServer: (id: string, force?: boolean) => void;
  /** The sync server waiting for 移除 to be confirmed. */
  syncServerDelete: MountServer | null;
  setSyncServerDelete: (s: MountServer | null) => void;
  toggleServerPin: (id: string) => void;
  testServer: (server: MountServer) => Promise<ServerTestResult>;
  listDirectory: (serverId: string, path: string) => Promise<DirListing>;
  /** Makes a folder on a server: '' or why it failed. */
  serverMakeFolder: (serverId: string, path: string) => Promise<string>;
  refreshServer: (serverId: string) => Promise<void>;

  /** Folders pinned to the sidebar. */
  pins: SidebarPin[];
  /** The sidebar's order of pinned servers and folders (its nav keys); unnamed items follow. */
  sidebarOrder: string[];
  saveSidebarOrder: (keys: string[]) => void;
  isPinned: (kind: SidebarPin['kind'], serverId: string, path: string) => boolean;
  togglePin: (target: Omit<SidebarPin, 'id'>) => void;
  /** Folders of a server shown on the home page (added by the user). */
  isHomeFolder: (serverId: string, path: string) => boolean;
  toggleHomeFolder: (serverId: string, path: string) => void;
  /** Tool sheets opened from context menus. */
  infoTarget: InfoTarget | null;
  openMediaInfo: (t: InfoTarget | null) => void;
  speedTarget: SpeedTarget | null;
  openSpeedTest: (t: SpeedTarget | null) => void;

  shortcuts: FolderShortcut[];
  addShortcut: (name: string, sourceLabel: ProtocolType, path: string) => void;
  pickAndAddShortcut: () => Promise<void>;
  removeShortcut: (id: string) => void;

  favoriteIds: Set<string>;
  toggleFavorite: (mediaId: string) => void;

  history: HistoryEntry[];
  removeHistory: (mediaId: string) => void;
  /** Media IDs of the files watched to the end or marked so (components/watched.ts). */
  watchedIds: Set<string>;
  markWatched: (items: WatchedItem[], on: boolean) => void;
  clearHistory: () => void;

  fontFolders: FontFolder[];
  addFontFolder: (path: string) => Promise<void>;
  pickAndAddFontFolder: () => Promise<void>;
  toggleFontFolder: (id: string) => void;
  rescanFontFolder: (id: string) => Promise<void>;
  removeFontFolder: (id: string) => void;
  availableFontFamilies: Set<string>;

  extensions: ExtensionItem[];
  /** Downloads in flight, by extension id. */
  extProgress: Record<string, ExtensionProgress>;
  /** Downloads an extension (or its update). */
  installExtension: (id: string) => void;
  uninstallExtension: (id: string) => void;
  toggleExtension: (id: string) => void;
  /** Switches a part of 画面增强 on or off. */
  setEnhanceFeature: (key: EnhanceFeatureKey, on: boolean) => void;

  profiles: LocalProfile[];
  activeProfileId: string;
  activeProfile: LocalProfile;
  /** Switches to another account (Go saves this one, stops playback and loads the other). */
  setActiveProfileId: (id: string) => void;
  /** The first 创建账户: names the default account, which keeps everything. */
  nameDefaultAccount: (p: LocalProfile) => Promise<boolean>;
  /** 添加账户: a new account (this one's preferences copied, or from scratch), switched to. */
  createProfile: (p: LocalProfile, copyPrefs: boolean) => Promise<boolean>;
  /** Removes an account and its data on this PC (never the last one); deleteCloud: its sync file too. */
  removeProfile: (id: string, deleteCloud: boolean) => Promise<boolean>;
  /** An account operation (switch, create, remove) is running. */
  switchingAccount: boolean;
  /** The account sheet: 创建账户 (the default account), 添加账户, or editing the active one. */
  accountSheet: AccountSheetMode | null;
  setAccountSheet: (m: AccountSheetMode | null) => void;
  /** 账户密码: set / change / remove (next '') — '' when it worked, else the reason. */
  accountPasswordSet: (current: string, next: string) => Promise<string>;
  /** 账户密码 set on another PC, entered here ('' or the reason). */
  accountPasswordEnter: (pass: string) => Promise<string>;
  /** 开启云同步 / 更改位置 for the active account ('' or the reason). */
  accountCloudEnable: (loc: LocalProfile, mode: 'new' | 'merge', username: string) => Promise<string>;
  /** 停止云同步: a local account again (data kept, cloud file left). */
  accountCloudDisable: (id: string) => Promise<boolean>;
  /** 从云端添加: the folder's account as a new account here, switched to ('' or the reason). */
  accountAddFromCloud: (loc: LocalProfile, remoteId: string, pass: string) => Promise<string>;
  /** 登录云端账户: '' done, 'ask' (this PC's account has data: merge or add), else the reason. */
  accountSignIn: (loc: LocalProfile, remoteId: string, pass: string, mode: '' | 'merge' | 'new') => Promise<string>;
  /** Accounts already in a sync folder. */
  accountListRemote: (p: LocalProfile) => Promise<RemoteAccount[]>;
  updateProfileSync: (id: string, syncEnabled: boolean, syncTarget: string) => void;
  /** Changes who the account is (display name, avatar, signature) and 自动同步. */
  updateProfile: (id: string, patch: Partial<LocalProfile>) => void;
  accountSyncNow: () => Promise<void>;
  accountTestSync: (p: LocalProfile) => Promise<ServerTestResult>;
  syncing: boolean;

  defaultSubtitleStyle: SubtitleStyleSettings;
  subtitleStyle: SubtitleStyleSettings;
  updateSubtitleStyle: (patch: Partial<SubtitleStyleSettings>) => void;
  saveSubtitleStyleAsDefault: () => void;
  resetSubtitleStyle: () => void;

  defaultHdrMap: HdrToneMappingSettings;
  hdrMap: HdrToneMappingSettings;
  updateHdrMap: (patch: Partial<HdrToneMappingSettings>) => void;
  saveHdrMapAsDefault: () => void;

  player: PlayerSession | null;
  activeMedia: MediaItem | null;
  openLocalFilePicker: () => Promise<void>;
  openPlayer: (mediaId: string, opts?: { standalone?: boolean; forceSimulator?: boolean }) => void;
  /** serverResume: the item's progress came from a media server and wins over local history. */
  playItem: (item: MediaItem, opts?: { standalone?: boolean; forceSimulator?: boolean; fromStart?: boolean;
      serverResume?: boolean;
      blurayMenu?: boolean;
      forceDirect?: boolean;
    }) => void;
  playRawPath: (path: string, title?: string, opts?: { standalone?: boolean }) => Promise<void>;
  closePlayer: () => void;
  updatePlayer: (patch: Partial<PlayerSession>) => void;
  setAnalysisMode: (mode: AnalysisMode) => void;

  toast: string | null;
  showToast: (msg: string) => void;
}

export interface InfoTarget {
  title: string;
  serverId: string;
  path: string;
  /** What to show as its location (a file path, never a URL with a token). */
  display?: string;
}

export interface SpeedTarget {
  label: string;
  serverId: string;
  path: string;
  isFile: boolean;
}

const AppContext = createContext<AppContextValue | null>(null);

/** 画面增强, and the download of its Anime4K part. */
const ENHANCE_ID = 'ext-enhance';

export const AVATAR_EMOJI = ['🦦', '🐋', '🎞️', '🍿', '🐈', '🧳', '🍊', '🦊', '🐧', '🦉', '🌙', '🌿', '🎧', '🪐', '🐳', '🌻'];

/** What the account sheet does: 创建账户 names the default account, 添加账户 adds one, edit changes the active one, signin = 登录云端账户. */
export type AccountSheetMode = 'create' | 'add' | 'edit' | 'signin';

/** A friendly random name and emoji for a new account. */

export function randomIdentity(): { name: string; emoji: string } {
  const { randomAdj: adj, randomNoun: noun } = getMessages().account;
  const i = Math.floor(Math.random() * noun.length);
  const name = adj[Math.floor(Math.random() * adj.length)] + noun[i];
  const byNoun = ['🦦', '🐋', '🎞️', '🍿', '🐈', '🧳', '🍊', '🦊', '🐧', '🦉'];
  return { name, emoji: byNoun[i] };
}

/** Browser-preview URL parameters (?nav=servers&theme=dark&accent=blue…), for design review. */
const previewParams = typeof window !== 'undefined' && !isMyGoDesktop() ? new URLSearchParams(window.location.search) : new URLSearchParams();

/** The browser preview's WebDAV folder (从云端添加, 开启云同步's username check). */
const MOCK_REMOTE_ACCOUNTS: RemoteAccount[] = [
  { id: 'aaaa1111', username: '客厅观影', name: '客厅观影', emoji: '🐋', hasPassword: true },
  { id: 'bbbb2222', username: 'Kid', name: '小朋友', emoji: '🐣', signature: '周末才能看' },
];

/** Accounts in the preview: ?profile=<id> active, ?sig= its signature, ?syncerr=1 a failed sync, ?pw=need|set its 账户密码. */
function previewProfiles(): LocalProfile[] {
  const id = previewParams.get('profile');
  return INITIAL_PROFILES.map((p) => {
    if (p.id !== (id || INITIAL_PROFILES[0].id)) return { ...p, username: p.username ?? p.name };
    const pw = previewParams.get('pw');
    return {
      ...p,
      username: p.username ?? p.name,
      signature: previewParams.get('sig') ?? p.signature,
      syncError: previewParams.get('syncerr') ? '无法连接到 dav.example.com' : p.syncError,
      loginRemote: pw === 'need' || pw === 'set' || p.loginRemote,
      loginSync: pw === 'set' || p.loginSync,
    };
  });
}

export const AppProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const isDesktop = isMyGoDesktop();
  const [booted, setBooted] = useState(!isDesktop);
  const [mpvVersion, setMpvVersion] = useState('mpv');
  const [mpvAvailable, setMpvAvailable] = useState(false);
  const [portableDir, setPortableDir] = useState('');
  const [gatewayBase, setGatewayBase] = useState('');

  const [nav, setNavState] = useState<MainNavId>(() => (previewParams.get('nav') as MainNavId) || 'home');
  const [sidebarCollapsed, setSidebarCollapsed] = useState(previewParams.get('collapsed') === '1');
  const [settings, setSettings] = useState<SoftwareSettings>(() => {
    const init: SoftwareSettings = {
      ...INITIAL_SOFTWARE_SETTINGS,
      windowFrameMode: isDesktop ? 'fullscreen' : previewParams.get('frame') === 'full' ? 'fullscreen' : 'floating',
      ...(previewParams.get('theme') ? { theme: previewParams.get('theme') as SoftwareSettings['theme'] } : {}),
      // Until the saved settings load: the theme Go opened the window in (index.html).
      ...(isDesktop && document.documentElement.style.colorScheme ? { theme: document.documentElement.getAttribute('data-theme') as SoftwareSettings['theme'] } : {}),
      ...(previewParams.get('accent') ? { accent: previewParams.get('accent')! } : {}),
      ...(previewParams.get('lang') ? { language: normalizeLocale(previewParams.get('lang')) } : {}),
      ...(previewParams.get('profile') || previewParams.get('account') ? { accountEnabled: true } : {}),
    };
    setLocale(init.language);
    return init;
  });
  const [systemDark, setSystemDark] = useState<boolean>(() => {
    if (typeof window === 'undefined' || !window.matchMedia) return false;
    return window.matchMedia('(prefers-color-scheme: dark)').matches;
  });
  const [searchQuery, setSearchQuery] = useState('');

  // ?fresh=1: the preview as a first launch (no servers, folders, history or library).
  const freshPreview = previewParams.get('fresh') === '1';
  const [media, setMedia] = useState<MediaItem[]>(() => (isDesktop || freshPreview ? [] : INITIAL_MEDIA));
  const [scanning, setScanning] = useState(false);
  const [servers, setServers] = useState<MountServer[]>(() => (isDesktop || freshPreview ? [] : INITIAL_SERVERS));
  const [shortcuts, setShortcuts] = useState<FolderShortcut[]>(() => (isDesktop || freshPreview ? [] : INITIAL_SHORTCUTS));
  const [pins, setPins] = useState<SidebarPin[]>([]);
  const [sidebarOrder, setSidebarOrder] = useState<string[]>([]);
  const [infoTarget, setInfoTarget] = useState<InfoTarget | null>(null);
  const [speedTarget, setSpeedTarget] = useState<SpeedTarget | null>(null);
  const [favoriteIdList, setFavoriteIdList] = useState<string[]>(() => (isDesktop || freshPreview ? [] : INITIAL_FAVORITE_IDS));
  const [watchedIds, setWatchedIds] = useState<Set<string>>(() => new Set());
  const [history, setHistory] = useState<HistoryEntry[]>(() => (isDesktop || freshPreview ? [] : INITIAL_HISTORY));
  const [fontFolders, setFontFolders] = useState<FontFolder[]>(() => (isDesktop ? [] : INITIAL_FONT_FOLDERS));
  const [extensions, setExtensions] = useState<ExtensionItem[]>(INITIAL_EXTENSIONS);
  const [profiles, setProfiles] = useState<LocalProfile[]>(() => (isDesktop ? INITIAL_PROFILES : previewProfiles()));
  const [activeProfileId, setActiveProfileId] = useState<string>(() => (!isDesktop && previewParams.get('profile')) || INITIAL_PROFILES[0].id);

  const [defaultSubtitleStyle, setDefaultSubtitleStyle] = useState<SubtitleStyleSettings>(DEFAULT_SUBTITLE_STYLE);
  const [subtitleStyle, setSubtitleStyle] = useState<SubtitleStyleSettings>(DEFAULT_SUBTITLE_STYLE);
  const [defaultHdrMap, setDefaultHdrMap] = useState<HdrToneMappingSettings>(DEFAULT_HDR_MAP);
  const [hdrMap, setHdrMap] = useState<HdrToneMappingSettings>(DEFAULT_HDR_MAP);

  const [player, setPlayer] = useState<PlayerSession | null>(null);
  const [toast, setToast] = useState<string | null>(null);
  const toastTimer = useRef<number>(0);

  const showToast = useCallback((msg: string) => {
    setToast(msg);
    window.clearTimeout(toastTimer.current);
    toastTimer.current = window.setTimeout(() => setToast(null), 2400);
  }, []);

  const setNav = useCallback((next: MainNavId) => {
    setNavState(next);
  }, []);

  // Hydrate from Go.
  useEffect(() => {
    if (isDesktop) document.documentElement.setAttribute('data-mygo', 'true');
    if (!isDesktop) return;
    let cancelled = false;
    // The active account's state with this PC's (at start, and after a switch).
    const apply = (st: BackendStatePayload) => {
      setMpvVersion(st.mpvVersion || 'mpv');
      setMpvAvailable(st.mpvAvailable);
      setPortableDir(st.portableDir || '');
      setGatewayBase(st.gatewayBase || '');
      setServers(st.servers || []);
      setShortcuts(st.shortcuts || []);
      setPins(st.pins || []);
      setSidebarOrder(st.sidebarOrder || []);
      setFontFolders(st.fontFolders || []);
      if (st.extensions?.length) setExtensions(st.extensions);
      if (st.profiles?.length) {
        setProfiles(st.profiles);
        setActiveProfileId(st.activeProfileId || st.profiles[0].id);
      }
      setFavoriteIdList(st.favoriteIds || []);
      setHistory(st.history || []);
      setWatchedIds(new Set(st.watched || []));
      if (st.settings) {
        const next = { ...INITIAL_SOFTWARE_SETTINGS, ...st.settings, windowFrameMode: 'fullscreen' as const };
        setLocale(next.language);
        setSettings(next);
      }
      if (st.defaultSubtitleStyle) {
        setDefaultSubtitleStyle(st.defaultSubtitleStyle);
        setSubtitleStyle(st.defaultSubtitleStyle);
      }
      if (st.defaultHdrMap) {
        setDefaultHdrMap(st.defaultHdrMap);
        setHdrMap(st.defaultHdrMap);
      }
    };
    // The library: the index kept from last time at once, then a fresh scan
    // (a scan of the account switched away from is dropped).
    let libraryGen = 0;
    const loadLibrary = async () => {
      const gen = ++libraryGen;
      const current = () => !cancelled && gen === libraryGen;
      try {
        const cached = await desktopBridge.getCachedLibrary();
        if (current() && cached?.length) setMedia(cached);
      } catch {
        // no cache yet
      }
      try {
        setScanning(true);
        const scanned = await desktopBridge.scanAllSources();
        if (current() && scanned) setMedia(scanned);
        const fresh = await desktopBridge.getState();
        if (current()) setServers(fresh.servers || []);
      } catch {
        // offline sources are skipped
      } finally {
        if (current()) setScanning(false);
      }
    };
    (async () => {
      try {
        const st = await desktopBridge.getState();
        if (cancelled) return;
        apply(st);
      } catch (err) {
        console.error('Failed to hydrate desktop state', err);
      } finally {
        if (!cancelled) setBooted(true);
      }
      await loadLibrary();
    })();
    // Another account became active: the page follows it as a whole.
    const offSwitched = onDesktopEvent<BackendStatePayload>('myplayergo:account-switched', (st) => {
      if (!st) return;
      apply(st);
      setMedia([]);
      setNavState('home');
      void loadLibrary();
    });

    // Previous / next file (the taskbar thumbnail's buttons, the end of a song).
    const offSkip = onDesktopEvent<number>('myplayergo:player-skip', (dir) => {
      const next = queueStep(dir > 0 ? 1 : -1);
      if (next) playItemRef.current(next, { fromQueue: true, fromStart: /\.(mp3|flac|m4a|aac|wav|aiff?|ape|ogg|opus|wma|dsf|dff|wv)$/i.test(next.path || '') });
    });
    const offDrop = onDesktopEvent<{ path?: string; title?: string }>('myplayergo:file-dropped', (p) => {
      if (p?.path) void playRawPathRef.current(p.path, p.title);
    });
    const offHist = onDesktopEvent<HistoryEntry[]>('myplayergo:history-updated', (list) => {
      if (Array.isArray(list)) setHistory(list);
    });
    const offWatched = onDesktopEvent<string[]>('myplayergo:watched-updated', (list) => {
      if (Array.isArray(list)) setWatchedIds((prev) => (prev.size === list.length && list.every((id) => prev.has(id)) ? prev : new Set(list)));
    });
    // Servers' statuses as this run learns them (the launch check, a
    // listing that worked or failed): only those fields, so a server being
    // edited keeps the rest.
    type ServerStatus = Pick<MountServer, 'id' | 'status' | 'lastError' | 'latencyMs' | 'needsLogin' | 'itemCount'>;
    const offStatus = onDesktopEvent<ServerStatus[]>('myplayergo:server-status', (list) => {
      if (!Array.isArray(list)) return;
      const byId = new Map(list.map((s) => [s.id, s]));
      setServers((prev) => {
        let changed = false;
        const next = prev.map((s) => {
          const u = byId.get(s.id);
          if (!u || (s.status === u.status && (s.lastError ?? '') === (u.lastError ?? '') && s.latencyMs === u.latencyMs && Boolean(s.needsLogin) === Boolean(u.needsLogin) && s.itemCount === u.itemCount)) return s;
          changed = true;
          return { ...s, status: u.status, lastError: u.lastError, latencyMs: u.latencyMs, needsLogin: u.needsLogin, itemCount: u.itemCount };
        });
        return changed ? next : prev;
      });
    });
    // Settings changed in another player process (saved by the main process):
    // this window follows them (without saving them back).
    const offSettings = onDesktopEvent<{ settings?: SoftwareSettings; defaultSubtitleStyle?: SubtitleStyleSettings; defaultHdrMap?: HdrToneMappingSettings }>('myplayergo:settings-changed', (p) => {
      if (p?.settings) setSettings((prev) => ({ ...prev, ...p.settings, windowFrameMode: prev.windowFrameMode }));
      if (p?.defaultSubtitleStyle) setDefaultSubtitleStyle(p.defaultSubtitleStyle);
      if (p?.defaultHdrMap) setDefaultHdrMap(p.defaultHdrMap);
    });
    // A sync ran (also the automatic ones): the accounts' status, and this
    // PC's lists when it changed them (pages save whole lists: never keep a stale one).
    const offSynced = onDesktopEvent<{ profiles?: LocalProfile[]; changed?: boolean }>('myplayergo:account-synced', (p) => {
      if (p?.profiles?.length) setProfiles(p.profiles);
      if (!p?.changed) return;
      void desktopBridge
        .getState()
        .then((st) => {
          setServers(st.servers || []);
          setShortcuts(st.shortcuts || []);
          setPins(st.pins || []);
          setSidebarOrder(st.sidebarOrder || []);
          setFavoriteIdList(st.favoriteIds || []);
          setHistory(st.history || []);
          setWatchedIds(new Set(st.watched || []));
        })
        .catch(() => {});
    });
    return () => {
      cancelled = true;
      offDrop();
      offSkip();
      offHist();
      offWatched();
      offStatus();
      offSettings();
      offSynced();
      offSwitched();
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [isDesktop]);

  useEffect(() => {
    const mq = window.matchMedia('(prefers-color-scheme: dark)');
    const handler = (e: MediaQueryListEvent) => setSystemDark(e.matches);
    mq.addEventListener('change', handler);
    return () => mq.removeEventListener('change', handler);
  }, []);

  const resolvedTheme: ResolvedTheme = settings.theme === 'system' ? (systemDark ? 'dark' : 'light') : settings.theme;

  useEffect(() => {
    const root = document.documentElement;
    root.setAttribute('data-theme', resolvedTheme);
    applyAccent(settings.accent || 'graphite', resolvedTheme);
    root.setAttribute('data-motion', settings.motion === 'reduced' ? 'reduced' : 'full');
    root.setAttribute('data-material', isDesktop ? settings.windowMaterial || 'solid' : 'solid');
    applyBlurOff(Boolean(settings.blurOff));
    if (isDesktop) void desktopBridge.setTheme(settings.theme).catch(() => {});
  }, [resolvedTheme, settings.theme, settings.accent, settings.motion, settings.windowMaterial, settings.blurOff, isDesktop]);

  useLayoutEffect(() => {
    setLocale(settings.language);
  }, [settings.language]);

  const updateSettings = useCallback(
    (patch: Partial<SoftwareSettings>) => {
      if (patch.language) setLocale(patch.language);
      setSettings((prev) => {
        const next = { ...prev, ...patch };
        if (isDesktop) void desktopBridge.saveSettings(next).catch(() => {});
        return next;
      });
    },
    [isDesktop],
  );

  const resetSettings = useCallback(
    async (scope: SettingsResetScope) => {
      if (!isDesktop) {
        // Preview: the mock defaults (the real scopes live in Go).
        if (scope === 'subtitle' || scope === 'all') setSubtitleStyle(DEFAULT_SUBTITLE_STYLE);
        if (scope === 'hdr' || scope === 'all') setHdrMap(DEFAULT_HDR_MAP);
        if (scope === 'all') setSettings((prev) => ({ ...INITIAL_SOFTWARE_SETTINGS, windowFrameMode: prev.windowFrameMode, tmdbKey: prev.tmdbKey, fileAssociation: prev.fileAssociation, accountEnabled: prev.accountEnabled, javaHomePath: prev.javaHomePath, hiddenTips: prev.hiddenTips }));
        return;
      }
      const st = await desktopBridge.settingsReset(scope);
      if (st.settings) {
        // Go leaves false omitempty fields out: start from the defaults, not from prev.
        setLocale(st.settings.language);
        setSettings((prev) => ({ ...INITIAL_SOFTWARE_SETTINGS, ...st.settings, windowFrameMode: prev.windowFrameMode }));
      }
      if (st.defaultSubtitleStyle) {
        setDefaultSubtitleStyle(st.defaultSubtitleStyle);
        setSubtitleStyle(st.defaultSubtitleStyle);
      }
      if (st.defaultHdrMap) {
        setDefaultHdrMap(st.defaultHdrMap);
        setHdrMap(st.defaultHdrMap);
      }
    },
    [isDesktop],
  );

  const refreshLibrary = async () => {
    if (!isDesktop) {
      showToast(t('toast.libraryRefreshed'));
      return;
    }
    try {
      setScanning(true);
      const scanned = await desktopBridge.scanAllSources();
      setMedia(scanned || []);
      const fresh = await desktopBridge.getState();
      setServers(fresh.servers || []);
      showToast(t('toast.libraryIndexed', { count: (scanned || []).length }));
    } catch {
      showToast(t('toast.scanFailed'));
    } finally {
      setScanning(false);
    }
  };

  /* ---------- Servers ---------- */

  const saveServer = async (server: MountServer): Promise<MountServer> => {
    if (isDesktop) {
      const saved = await desktopBridge.upsertServer(server);
      setServers((prev) => {
        const i = prev.findIndex((s) => s.id === saved.id);
        if (i < 0) return [...prev, saved];
        const next = prev.slice();
        next[i] = saved;
        return next;
      });
      void refreshServer(saved.id, true);
      return saved;
    }
    const saved: MountServer = {
      ...server,
      id: server.id || `srv-${Date.now()}`,
      address: displayAddress(server),
      status: 'online',
      latencyMs: server.latencyMs || 6,
    };
    setServers((prev) => {
      const i = prev.findIndex((s) => s.id === saved.id);
      if (i < 0) return [...prev, saved];
      const next = prev.slice();
      next[i] = saved;
      return next;
    });
    return saved;
  };

  const [syncServerDelete, setSyncServerDelete] = useState<MountServer | null>(null);
  const deleteServer = (id: string, force = false) => {
    const target = servers.find((s) => s.id === id);
    const me = profiles.find((p) => p.id === activeProfileId);
    if (!force && target && me?.syncServerId === id && isCloudAccount(me)) {
      setSyncServerDelete(target);
      return;
    }
    setSyncServerDelete(null);
    setServers((prev) => prev.filter((s) => s.id !== id));
    setMedia((prev) => prev.filter((m) => m.serverId !== id));
    if (isDesktop) void desktopBridge.deleteServer(id).catch(() => {});
    if (nav === `server:${id}`) setNav('servers');
    setPins((prev) => {
      const next = prev.filter((p) => !(p.kind === 'server' && p.serverId === id));
      if (next.length !== prev.length) persistPins(next);
      return next;
    });
    showToast(target ? t('toast.serverRemoved', { name: target.name }) : t('toast.serverRemovedGeneric'));
  };

  const toggleServerPin = (id: string) => {
    const target = servers.find((s) => s.id === id);
    if (!target) return;
    void saveServer({ ...target, pinned: !target.pinned }).catch(() => {});
  };

  const testServer = async (server: MountServer): Promise<ServerTestResult> => {
    if (!isDesktop) return mockTestServer(server);
    try {
      return await desktopBridge.testServer(server);
    } catch (err) {
      return { ok: false, latencyMs: 0, message: errorMessage(err) };
    }
  };

  // Stable identity, and server state touched only when it really changes:
  // views reload when listDirectory changes, so a new function per render
  // (or a new servers array per listing) made pages re-fetch forever.
  const serversRef = useRef(servers);
  serversRef.current = servers;
  const mediaRef = useRef(media);
  mediaRef.current = media;
  const setServerStatus = useCallback((serverId: string, status: MountServer['status'], lastError: string) => {
    setServers((prev) => {
      const i = prev.findIndex((s) => s.id === serverId);
      if (i < 0 || (prev[i].status === status && (prev[i].lastError ?? '') === lastError)) return prev;
      const next = prev.slice();
      next[i] = { ...prev[i], status, lastError };
      return next;
    });
  }, []);
  const listDirectory = useCallback(
    async (serverId: string, path: string): Promise<DirListing> => {
      if (!isDesktop) {
        const srv = serversRef.current.find((s) => s.id === serverId);
        return mockListDirectory(srv, path, mediaRef.current);
      }
      try {
        const l = await desktopBridge.listDirectory(serverId, path);
        setServerStatus(serverId, 'online', '');
        return l;
      } catch (err) {
        const msg = errorMessage(err);
        setServerStatus(serverId, 'error', msg);
        throw new Error(msg);
      }
    },
    [isDesktop, setServerStatus],
  );

  const serverMakeFolder = async (serverId: string, path: string): Promise<string> => {
    if (!isDesktop) return '';
    try {
      await desktopBridge.serverMakeFolder(serverId, path);
      return '';
    } catch (err) {
      return errorMessage(err);
    }
  };

  const refreshServer = async (serverId: string, quiet = false) => {
    if (!isDesktop) {
      if (!quiet) showToast(t('toast.synced'));
      return;
    }
    setServers((prev) => prev.map((s) => (s.id === serverId ? { ...s, status: 'checking' } : s)));
    try {
      const items = await desktopBridge.browseServer(serverId, '');
      setMedia((prev) => [...prev.filter((m) => m.serverId !== serverId), ...(items || [])]);
      if (!quiet) showToast(t('toast.serverSynced', { count: (items || []).length }));
    } catch (err) {
      if (!quiet) showToast(errorMessage(err));
    } finally {
      try {
        const fresh = await desktopBridge.getState();
        setServers(fresh.servers || []);
      } catch {
        // ignore
      }
    }
  };

  /* ---------- Sidebar pins / home folders ---------- */

  const persistPins = (next: SidebarPin[]) => {
    if (isDesktop) void desktopBridge.savePins(next).catch(() => {});
  };
  const isPinned = (kind: SidebarPin['kind'], serverId: string, path: string) =>
    kind === 'server' && path === '/'
      ? Boolean(servers.find((s) => s.id === serverId)?.pinned)
      : pins.some((p) => p.kind === kind && p.serverId === serverId && p.path === path);
  const saveSidebarOrder = (keys: string[]) => {
    setSidebarOrder(keys);
    if (isDesktop) void desktopBridge.saveSidebarOrder(keys).catch(() => {});
  };
  const togglePin = (target: Omit<SidebarPin, 'id'>) => {
    // A server's root is the server itself: its own pinned flag.
    if (target.kind === 'server' && target.path === '/') {
      const srv = servers.find((s) => s.id === target.serverId);
      if (srv) {
        void saveServer({ ...srv, pinned: !srv.pinned });
        showToast(srv.pinned ? t('toast.unpinned', { name: srv.name }) : t('toast.pinned', { name: srv.name }));
      }
      return;
    }
    const exists = pins.find((p) => p.kind === target.kind && p.serverId === target.serverId && p.path === target.path);
    const next = exists ? pins.filter((p) => p !== exists) : [...pins, { ...target, id: `pin-${Date.now().toString(36)}` }];
    setPins(next);
    persistPins(next);
    if (exists && nav === `pin:${exists.id}`) setNav('home');
    showToast(exists ? t('toast.unpinned', { name: target.name }) : t('toast.pinned', { name: target.name }));
  };
  const isHomeFolder = (serverId: string, path: string) => Boolean(servers.find((s) => s.id === serverId)?.libraryPaths?.includes(path));
  const toggleHomeFolder = (serverId: string, path: string) => {
    const srv = servers.find((s) => s.id === serverId);
    if (!srv) return;
    const cur = srv.libraryPaths ?? [];
    const on = cur.includes(path);
    const next = on ? cur.filter((p) => p !== path) : [...cur, path];
    if (on) setMedia((prev) => prev.filter((m) => !(m.serverId === serverId && m.libraryPath === path)));
    void saveServer({ ...srv, libraryPaths: next }).then(() => showToast(on ? t('toast.removedFromHome') : t('toast.addedToHome')));
  };

  /* ---------- Shortcuts ---------- */

  const addShortcut = (name: string, sourceLabel: ProtocolType, path: string) => {
    const created: FolderShortcut = { id: `sc-${Date.now()}`, name, sourceLabel, path, itemCount: 0 };
    setShortcuts((prev) => {
      const next = [...prev, created];
      if (isDesktop) {
        void desktopBridge
          .saveShortcuts(next)
          .then(() => desktopBridge.scanFolder(path, created.id))
          .then((items) => {
            const list = items || [];
            setMedia((m) => [...m.filter((x) => x.shortcutId !== created.id), ...list]);
            setShortcuts((cur) => {
              const updated = cur.map((s) => (s.id === created.id ? { ...s, itemCount: list.length } : s));
              void desktopBridge.saveShortcuts(updated).catch(() => {});
              return updated;
            });
          })
          .catch(() => {});
      }
      return next;
    });
    showToast(t('toast.folderAdded', { name }));
  };

  const pickAndAddShortcut = async () => {
    if (!isDesktop) return;
    try {
      const dir = await desktopBridge.pickFolder(t('toast.pickMediaFolder'));
      if (!dir) return;
      const parts = dir.replace(/[/\\]+$/, '').split(/[/\\]/);
      addShortcut(parts[parts.length - 1] || dir, '本地', dir);
    } catch {
      // canceled
    }
  };

  const removeShortcut = (id: string) => {
    setShortcuts((prev) => {
      const next = prev.filter((s) => s.id !== id);
      if (isDesktop) void desktopBridge.saveShortcuts(next).catch(() => {});
      return next;
    });
    setMedia((prev) => prev.filter((m) => m.shortcutId !== id));
    if (nav === `shortcut:${id}`) setNav('home');
    setPins((prev) => {
      const next = prev.filter((p) => !(p.kind === 'shortcut' && p.serverId === id));
      if (next.length !== prev.length) persistPins(next);
      return next;
    });
  };

  /* ---------- Favorites / history ---------- */

  const favoriteIds = useMemo(() => new Set(favoriteIdList), [favoriteIdList]);

  const toggleFavorite = (mediaId: string) => {
    const exists = favoriteIdList.includes(mediaId);
    const next = exists ? favoriteIdList.filter((x) => x !== mediaId) : [mediaId, ...favoriteIdList];
    setFavoriteIdList(next);
    if (isDesktop) void desktopBridge.saveFavorites(next).catch(() => {});
    showToast(exists ? t('toast.unfavorited') : t('toast.favorited'));
  };

  const recordHistory = (entry: HistoryEntry) => {
    setHistory((prev) => {
      const next = [entry, ...prev.filter((h) => h.path !== entry.path)].slice(0, 100);
      if (isDesktop) void desktopBridge.saveHistory(next).catch(() => {});
      return next;
    });
  };

  const removeHistory = (mediaId: string) => {
    setHistory((prev) => {
      const next = prev.filter((h) => h.mediaId !== mediaId);
      if (isDesktop) void desktopBridge.saveHistory(next).catch(() => {});
      return next;
    });
  };

  // Go sends the list and the history back as they became.
  const markWatched = (items: WatchedItem[], on: boolean) => {
    const before = watchedIds;
    const own = items.filter((x) => !x.remote);
    setWatchedIds((prev) => {
      const next = new Set(prev);
      own.forEach((x) => (on ? next.add(x.id) : next.delete(x.id)));
      return next;
    });
    if (!isDesktop) {
      const hit = new Set(own.map((x) => x.path));
      setHistory((prev) => prev.map((h) => (hit.has(h.path) ? { ...h, positionSec: on ? h.durationSec : h.positionSec >= h.durationSec * 0.95 ? 0 : h.positionSec } : h)));
      return;
    }
    desktopBridge.setWatched(items, on).catch((e) => {
      setWatchedIds(before);
      showToast(errorMessage(e));
    });
  };

  const clearHistory = () => {
    setHistory([]);
    if (isDesktop) void desktopBridge.saveHistory([]).catch(() => {});
    showToast(t('toast.historyCleared'));
  };

  /* ---------- Fonts ---------- */

  const addFontFolder = async (path: string) => {
    const trimmed = path.trim();
    if (!trimmed) return;
    if (isDesktop) {
      try {
        const created = await desktopBridge.addFontFolder(trimmed);
        setFontFolders((prev) => [...prev, created]);
        showToast(t('toast.fontsIndexed', { count: created.fontCount }));
      } catch {
        showToast(t('toast.fontsScanFailed'));
      }
      return;
    }
    const created: FontFolder = {
      id: `ff-${Date.now()}`,
      path: trimmed,
      enabled: true,
      recursive: true,
      fontCount: 48,
      status: 'indexed',
      families: ['华康少女文字W5', '霞鹜文楷 GB'],
    };
    setFontFolders((prev) => [...prev, created]);
    showToast(t('toast.extFontsIndexed'));
  };

  const pickAndAddFontFolder = async () => {
    if (!isDesktop) return;
    try {
      const dir = await desktopBridge.pickFolder(t('toast.pickFontFolder'));
      if (dir) await addFontFolder(dir);
    } catch {
      // canceled
    }
  };

  const toggleFontFolder = (id: string) => {
    setFontFolders((prev) => {
      const next = prev.map((f) => (f.id === id ? { ...f, enabled: !f.enabled } : f));
      if (isDesktop) void desktopBridge.saveFontFolders(next).catch(() => {});
      return next;
    });
  };

  const rescanFontFolder = async (id: string) => {
    setFontFolders((prev) => prev.map((f) => (f.id === id ? { ...f, status: 'scanning' } : f)));
    if (isDesktop) {
      try {
        const updated = await desktopBridge.rescanFontFolder(id);
        setFontFolders((prev) => prev.map((f) => (f.id === id ? updated : f)));
        showToast(t('toast.fontsReindexed', { count: updated.fontCount }));
      } catch {
        setFontFolders((prev) => prev.map((f) => (f.id === id ? { ...f, status: 'indexed' } : f)));
      }
      return;
    }
    window.setTimeout(() => {
      setFontFolders((prev) => prev.map((f) => (f.id === id ? { ...f, status: 'indexed' } : f)));
      showToast(t('toast.fontsRefreshed'));
    }, 450);
  };

  const removeFontFolder = (id: string) => {
    setFontFolders((prev) => {
      const next = prev.filter((f) => f.id !== id);
      if (isDesktop) void desktopBridge.saveFontFolders(next).catch(() => {});
      return next;
    });
  };

  const availableFontFamilies = useMemo(() => {
    const set = new Set<string>();
    for (const folder of fontFolders) {
      if (folder.enabled) for (const fam of folder.families) set.add(fam);
    }
    const fontPack = extensions.find((e) => e.id === 'ext-anime-fonts');
    if (fontPack?.installed && fontPack.enabled) {
      set.add('华康少女文字W5');
      set.add('方正准圆_GBK');
      set.add('方正兰亭黑_GBK');
    }
    return set;
  }, [fontFolders, extensions]);

  /* ---------- Extensions / profiles ---------- */

  const persistExtensions = (next: ExtensionItem[]) => {
    if (isDesktop) void desktopBridge.saveExtensions(next).catch(() => {});
  };
  const [extProgress, setExtProgress] = useState<Record<string, ExtensionProgress>>({});
  // Downloads started from the player window, and list changes from Go.
  useEffect(() => {
    if (!isDesktop) return;
    const offProg = onDesktopEvent<ExtensionProgress>('myplayergo:extension-progress', (p) => {
      setExtProgress((prev) => {
        const next = { ...prev };
        if (p.phase === 'done' || p.phase === 'error') delete next[p.id];
        else next[p.id] = p;
        return next;
      });
    });
    const offList = onDesktopEvent<ExtensionItem[]>('myplayergo:extensions', (list) => {
      if (list?.length) setExtensions(list);
    });
    return () => {
      offProg();
      offList();
    };
  }, [isDesktop]);
  const installExtension = (id: string) => {
    const target = extensions.find((e) => e.id === id);
    const name = target ? extLabel(target.id, target.name) : '';
    if (target?.kind === 'download' && isDesktop) {
      if (extProgress[id]) return;
      setExtProgress((prev) => ({
        ...prev,
        [id]: { id, phase: 'download', bytes: 0, total: 0 },
      }));
      desktopBridge
        .extensionInstall(id)
        .then((list) => {
          setExtensions(list);
          showToast(t('toast.extInstalled', { name }));
        })
        .catch((err) => showToast(errorMessage(err)))
        .finally(() =>
          setExtProgress((prev) => {
            const next = { ...prev };
            delete next[id];
            return next;
          }),
        );
      return;
    }
    // The browser preview: 画面增强's Anime4K part comes with it.
    setExtensions((prev) => {
      const next = prev.map((e) => (e.id === id ? { ...e, installed: true, enabled: true, ...(e.enhance ? { enhance: { ...e.enhance, anime4kInstalled: true } } : {}) } : e));
      persistExtensions(next);
      return next;
    });
    if (target) showToast(t('toast.extInstalled', { name }));
  };
  const uninstallExtension = (id: string) => {
    const target = extensions.find((e) => e.id === id);
    if (target?.kind === 'builtin') return;
    const name = target ? extLabel(target.id, target.name) : '';
    if (target?.kind === 'download' && isDesktop) {
      desktopBridge
        .extensionUninstall(id)
        .then((list) => {
          setExtensions(list);
          showToast(t('toast.extUninstalled', { name }));
        })
        .catch((err) => showToast(errorMessage(err)));
      return;
    }
    setExtensions((prev) => {
      const next = prev.map((e) => (e.id === id ? { ...e, installed: false, enabled: false, ...(e.enhance ? { enhance: { ...e.enhance, anime4kInstalled: false } } : {}) } : e));
      persistExtensions(next);
      return next;
    });
  };
  const toggleExtension = (id: string) => {
    setExtensions((prev) => {
      const next = prev.map((e) => (e.id === id ? { ...e, enabled: !e.enabled } : e));
      persistExtensions(next);
      return next;
    });
  };
  const setEnhanceFeature = (key: EnhanceFeatureKey, on: boolean) => {
    setExtensions((prev) => {
      const next = prev.map((e) => (e.id === ENHANCE_ID && e.enhance ? { ...e, enhance: { ...e.enhance, [key]: on } } : e));
      persistExtensions(next);
      return next;
    });
  };

  const activeProfile = useMemo(() => profiles.find((p) => p.id === activeProfileId) ?? profiles[0], [profiles, activeProfileId]);

  // Accounts: Go does the work (each account is a folder of data); the state
  // it returns, and AccountSwitchedEvent for every window, bring the page along.
  const [switchingAccount, setSwitchingAccount] = useState(false);
  const [accountSheet, setAccountSheet] = useState<AccountSheetMode | null>(() => (previewParams.get('account') as AccountSheetMode | null) || null);
  const lastAccountError = useRef('');
  // quiet: the caller shows the reason itself (lastAccountError).
  const accountOp = async (run: () => Promise<BackendStatePayload>, done?: (st: BackendStatePayload) => void, quiet = false) => {
    setSwitchingAccount(true);
    try {
      const st = await run();
      if (st.profiles?.length) {
        setProfiles(st.profiles);
        setActiveProfileId(st.activeProfileId || st.profiles[0].id);
      }
      if (st.settings) setSettings((prev) => ({ ...INITIAL_SOFTWARE_SETTINGS, ...st.settings, windowFrameMode: prev.windowFrameMode }));
      done?.(st);
      return true;
    } catch (e) {
      lastAccountError.current = errorMessage(e);
      if (!quiet) showToast(errorMessage(e));
      return false;
    } finally {
      setSwitchingAccount(false);
    }
  };
  const nameDefaultAccount = async (p: LocalProfile) => {
    if (!isDesktop) {
      setProfiles((prev) => prev.map((x) => (x.id === activeProfileId ? { ...p, id: x.id } : x)));
      setSettings((prev) => ({ ...prev, accountEnabled: true }));
      return true;
    }
    return accountOp(() => desktopBridge.accountNameDefault(p));
  };
  const createProfile = async (p: LocalProfile, copyPrefs: boolean) => {
    const name = p.name.trim();
    if (!name) return false;
    if (!isDesktop) {
      const created = { ...p, id: `prof-${Date.now()}`, name, initials: name.slice(0, 1).toUpperCase() };
      setProfiles((prev) => [...prev, created]);
      setActiveProfileId(created.id);
      return true;
    }
    return accountOp(() => desktopBridge.accountCreate({ ...p, name }, copyPrefs), () => showToast(t('toast.switchedProfile', { name })));
  };
  const switchProfile = (id: string) => {
    if (id === activeProfileId || switchingAccount) return;
    if (!isDesktop) {
      setActiveProfileId(id);
      return;
    }
    void accountOp(
      () => desktopBridge.accountSwitch(id),
      (st) => {
        const p = st.profiles.find((x) => x.id === id);
        if (p) showToast(t('toast.switchedProfile', { name: profileNameLabel(p.name) }));
      },
    );
  };
  const removeProfile = async (id: string, deleteCloud: boolean) => {
    if (profiles.length < 2) return false;
    if (!isDesktop) {
      const next = profiles.filter((p) => p.id !== id);
      setProfiles(next);
      if (id === activeProfileId) setActiveProfileId(next[0].id);
      return true;
    }
    return accountOp(() => desktopBridge.accountRemove(id, deleteCloud));
  };
  const accountListRemote = async (p: LocalProfile): Promise<RemoteAccount[]> => {
    if (!isDesktop) return MOCK_REMOTE_ACCOUNTS;
    return desktopBridge.accountListRemote(p).catch(() => []);
  };
  // Cloud operations that keep their sheet open on failure: '' or the reason.
  const accountOpReason = async (run: () => Promise<BackendStatePayload>, done?: (st: BackendStatePayload) => void): Promise<string> => {
    let reason = '';
    const ok = await accountOp(run, done, true);
    if (!ok) reason = lastAccountError.current || t('account.syncFailed');
    lastAccountError.current = '';
    return reason;
  };
  const accountCloudEnable = async (loc: LocalProfile, mode: 'new' | 'merge', username: string) => {
    if (!isDesktop) {
      setProfiles((prev) => prev.map((x) => (x.id === activeProfileId ? { ...x, ...loc, syncEnabled: true, syncTarget: syncLocationLabel(loc, serversRef.current), username: mode === 'new' && username ? username : x.username, lastSynced: '2026-12-18 08:00' } : x)));
      return '';
    }
    return accountOpReason(() => desktopBridge.accountCloudEnable(loc, mode, username), (st) => {
      const p = st.profiles.find((x) => x.id === st.activeProfileId);
      showToast(p?.syncError ? `${t('account.syncFailed')}：${p.syncError}` : t('toast.synced'));
    });
  };
  const accountCloudDisable = async (id: string) => {
    if (!isDesktop) {
      setProfiles((prev) => prev.map((x) => (x.id === id ? { ...x, syncEnabled: false, syncId: '', lastSynced: '未启用', syncError: '' } : x)));
      return true;
    }
    return accountOp(() => desktopBridge.accountCloudDisable(id));
  };
  const accountAddFromCloud = async (loc: LocalProfile, remoteId: string, pass: string) => {
    if (!isDesktop) {
      const r = MOCK_REMOTE_ACCOUNTS.find((x) => x.id === remoteId);
      if (r?.hasPassword && pass !== 'password') return pass ? '账户密码不正确' : '请输入这个账户的密码';
      const created: LocalProfile = { ...loc, id: `prof-${Date.now()}`, username: r?.username, name: r?.name ?? '', initials: (r?.name ?? '?').slice(0, 1), emoji: r?.emoji, signature: r?.signature, syncEnabled: true, syncTarget: syncLocationLabel(loc, serversRef.current), syncId: remoteId, lastSynced: '2026-12-18 08:00', loginRemote: r?.hasPassword, loginSync: r?.hasPassword };
      setProfiles((prev) => [...prev, created]);
      setActiveProfileId(created.id);
      return '';
    }
    return accountOpReason(
      () => desktopBridge.accountAddFromCloud(loc, remoteId, pass),
      (st) => {
        const p = st.profiles.find((x) => x.id === st.activeProfileId);
        if (p) showToast(t('toast.switchedProfile', { name: profileNameLabel(p.name) }));
      },
    );
  };
  const accountSignIn = async (loc: LocalProfile, remoteId: string, pass: string, mode: '' | 'merge' | 'new') => {
    if (!isDesktop) {
      // Preview: ?signin=ask plays a PC that already has data.
      if (mode === 'new') return accountAddFromCloud(loc, remoteId, pass);
      const r = MOCK_REMOTE_ACCOUNTS.find((x) => x.id === remoteId);
      if (r?.hasPassword && pass !== 'password') return pass ? '账户密码不正确' : '请输入这个账户的密码';
      if (mode === '' && previewParams.get('signin') === 'ask') return 'ask';
      setProfiles((prev) => prev.map((x) => (x.id === activeProfileId ? { ...x, ...loc, username: r?.username, name: r?.name ?? x.name, initials: (r?.name ?? '?').slice(0, 1), emoji: r?.emoji, avatar: '', signature: r?.signature, syncEnabled: true, syncTarget: syncLocationLabel(loc, serversRef.current), syncId: remoteId, lastSynced: '2026-12-18 08:00', loginRemote: r?.hasPassword, loginSync: r?.hasPassword } : x)));
      setSettings((prev) => ({ ...prev, accountEnabled: true }));
      return '';
    }
    let ask = false;
    const reason = await accountOpReason(
      async () => {
        const st = await desktopBridge.accountSignIn(loc, remoteId, pass, mode);
        ask = Boolean(st.ask);
        return st;
      },
      (st) => {
        if (ask) return;
        // Go synced before answering: the account's records are in the reply.
        setServers(st.servers || []);
        setShortcuts(st.shortcuts || []);
        setPins(st.pins || []);
        setSidebarOrder(st.sidebarOrder || []);
        setFavoriteIdList(st.favoriteIds || []);
        setHistory(st.history || []);
        setWatchedIds(new Set(st.watched || []));
        const p = st.profiles.find((x) => x.id === st.activeProfileId);
        if (p) showToast(t('toast.signedIn', { name: profileNameLabel(p.name) }));
      },
    );
    if (!reason && !ask && mode !== 'new') {
      // The same account with new servers: index them (a new account comes with account-switched).
      void desktopBridge
        .scanAllSources()
        .then((m) => m && setMedia(m))
        .catch(() => {});
    }
    return reason || (ask ? 'ask' : '');
  };

  const persistProfiles =(next: LocalProfile[], activeId = activeProfileId) => {
    if (isDesktop) void desktopBridge.saveProfiles(next, activeId).catch(() => {});
  };
  const updateProfile = (id: string, patch: Partial<LocalProfile>) => {
    setProfiles((prev) => {
      const next = prev.map((p) =>
        p.id === id
          ? {
              ...p,
              ...patch,
              initials: (patch.name ?? p.name).slice(0, 1).toUpperCase(),
            }
          : p,
      );
      persistProfiles(next);
      return next;
    });
  };
  const [syncing, setSyncing] = useState(false);
  const accountSyncNow = async () => {
    if (!isDesktop) {
      showToast(t('toast.synced'));
      return;
    }
    setSyncing(true);
    try {
      // The account-synced event brings the accounts and the lists.
      await desktopBridge.accountSyncNow();
      showToast(t('toast.synced'));
    } catch (e) {
      showToast(errorMessage(e));
    } finally {
      setSyncing(false);
    }
  };
  // 账户密码: '' when it worked, else why (shown in the sheet). The sync
  // that follows brings the account's new status (account-synced).
  const passwordOp = async (run: () => Promise<unknown>, mock: Partial<LocalProfile>): Promise<string> => {
    if (!isDesktop) {
      setProfiles((prev) => prev.map((x) => (x.id === activeProfileId ? { ...x, ...mock } : x)));
      return '';
    }
    setSyncing(true);
    try {
      await run();
      return '';
    } catch (e) {
      return errorMessage(e);
    } finally {
      setSyncing(false);
    }
  };
  const accountPasswordSet = (current: string, next: string) =>
    passwordOp(() => desktopBridge.accountPasswordSet(current, next), next ? { loginSync: true, loginRemote: true } : { loginSync: false, loginRemote: false });
  const accountPasswordEnter = (pass: string) => passwordOp(() => desktopBridge.accountPasswordEnter(pass), { loginSync: true });
  const accountTestSync = async (p: LocalProfile): Promise<ServerTestResult> => {
    if (!isDesktop) return { ok: true, latencyMs: 12, message: t('servers.mock.connected') };
    try {
      return await desktopBridge.accountTestSync(p);
    } catch (e) {
      return { ok: false, latencyMs: 0, message: errorMessage(e) };
    }
  };

  const updateProfileSync = (id: string, syncEnabled: boolean, syncTarget: string) => {
    setProfiles((prev) => {
      const next = prev.map((p) =>
        p.id === id ? { ...p, syncEnabled, syncTarget, lastSynced: syncEnabled ? t('time.justNow') : '未启用' } : p,
      );
      if (isDesktop) void desktopBridge.saveProfiles(next, activeProfileId).catch(() => {});
      return next;
    });
    showToast(syncEnabled ? t('toast.syncEnabled') : t('toast.syncDisabled'));
  };

  /* ---------- Subtitle / HDR defaults ---------- */

  const updateSubtitleStyle = (patch: Partial<SubtitleStyleSettings>) => {
    setSubtitleStyle((prev) => {
      const next = { ...prev, ...patch };
      if (isDesktop) void desktopBridge.mpvApplySubtitleStyle(next).catch(() => {});
      return next;
    });
  };
  const saveSubtitleStyleAsDefault = () => {
    setDefaultSubtitleStyle(subtitleStyle);
    if (isDesktop) void desktopBridge.saveSubtitleDefaults(subtitleStyle).catch(() => {});
    showToast(t('toast.subDefaultSaved'));
  };
  const resetSubtitleStyle = () => {
    setSubtitleStyle(defaultSubtitleStyle);
    if (isDesktop) void desktopBridge.mpvApplySubtitleStyle(defaultSubtitleStyle).catch(() => {});
  };
  const updateHdrMap = (patch: Partial<HdrToneMappingSettings>) => {
    setHdrMap((prev) => {
      const next = { ...prev, ...patch };
      if (isDesktop) void desktopBridge.mpvApplyHdrMap(next).catch(() => {});
      return next;
    });
  };
  const saveHdrMapAsDefault = () => {
    setDefaultHdrMap(hdrMap);
    if (isDesktop) void desktopBridge.saveHdrDefaults(hdrMap).catch(() => {});
    showToast(t('toast.hdrDefaultSaved'));
  };

  /* ---------- Playback ---------- */

  const playRawPath = async (path: string, title?: string, opts?: { standalone?: boolean }) => {
    const parts = path.replace(/[/\\]+$/, '').split(/[/\\]/);
    const cleanTitle = title || parts[parts.length - 1] || path;
    const lower = path.toLowerCase();
    const isIso = lower.endsWith('.iso');
    const isBdmv = lower.includes('bdmv');
    const prior = history.find((h) => h.path === path);
    const startSec =
      settings.rememberProgress && prior && prior.durationSec > 0 && prior.positionSec < prior.durationSec - 20
        ? Math.floor(prior.positionSec)
        : 0;
    if (isDesktop) {
      const serverId = prior?.serverId || 'local';
      // A replay from the history keeps what the first play had: the media
      // server item (its progress, skip markers, logo) and the scraped logo.
      const remoteId = prior?.remoteId || (prior ? /\/(?:Videos|Audio)\/([0-9a-f-]{16,})\//i.exec(path)?.[1] : undefined);
      try {
        await desktopBridge.playMedia({
          path,
          title: cleanTitle,
          serverId,
          mediaId: prior?.mediaId || `file:${path}`,
          startSec,
          hasBlurayMenu: isIso || isBdmv,
          standalone: opts?.standalone ?? false,
          reportItemId: remoteId || undefined,
          logoUrl: metaOf({ serverId, path })?.logoUrl || undefined,
          newWindow: Boolean(settings.multiInstance),
        });
      } catch (err) {
        showToast(errorMessage(err));
      }
    }
  };
  const playRawPathRef = useRef(playRawPath);
  playRawPathRef.current = playRawPath;

  useEffect(() => {
    const id = previewParams.get('play');
    if (id) {
      const item = INITIAL_MEDIA.find((m) => m.id === id) ?? INITIAL_MEDIA[0];
      window.setTimeout(() => startSimulatorRef.current(item, previewParams.get('standalone') === '1'), 50);
    }
  }, []);

  const openLocalFilePicker = async () => {
    if (isDesktop) {
      try {
        const picked = await desktopBridge.pickVideoFile();
        if (picked) await playRawPath(picked);
      } catch {
        // canceled
      }
      return;
    }
    playItem(media[0] ?? INITIAL_MEDIA[0], { standalone: true });
  };

  const startSimulator = (item: MediaItem, standalone: boolean) => {
    const defaultAudio = item.audioTracks.find((t) => t.isDefault) ?? item.audioTracks[0];
    const defaultSub = item.subtitleTracks.find((t) => t.isDefault) ?? item.subtitleTracks[0];
    const start = Math.round(item.durationSec * (item.progress > 0 ? item.progress : 0.14));
    recordHistory({
      mediaId: item.id,
      title: item.title,
      path: item.path,
      serverId: item.serverId,
      container: item.container,
      hdrFormat: item.hdrFormat,
      durationSec: item.durationSec,
      positionSec: start,
      playedAt: Date.now(),
      isRealFile: item.isRealFile,
    });
    setSubtitleStyle(defaultSubtitleStyle);
    setHdrMap(defaultHdrMap);
    setPlayer({
      mediaId: item.id,
      standalone,
      playing: true,
      currentTimeSec: start,
      durationSec: item.durationSec,
      volume: 82,
      muted: false,
      playbackRate: 1,
      audioTrackId: defaultAudio?.id ?? '',
      subtitleTrackId: defaultSub?.id ?? '',
      audioDelayMs: 0,
      audioDevice: t('player.audioOut.simWasapi'),
      audioDevices: [
        { name: 'wasapi/hdmi', description: t('player.audioOut.simWasapi') },
        { name: 'auto', description: t('player.audioOut.simDefaultDevice') },
      ],
      audioPassthrough: true,
      analysisMode: 'off',
      showTelemetryCard: false,
      showBlurayMenu: false,
      activeDrawerTab: null,
    });
  };

  const startSimulatorRef = useRef(startSimulator);
  startSimulatorRef.current = startSimulator;
  const extraMedia = useRef<Map<string, MediaItem>>(new Map());

  const playItem = (item: MediaItem, opts?: { standalone?: boolean; forceSimulator?: boolean; fromStart?: boolean; serverResume?: boolean; blurayMenu?: boolean; forceDirect?: boolean; fromQueue?: boolean }) => {
    extraMedia.current.set(item.id, item);
    if (!opts?.fromQueue) queueFor(item);
    if (isDesktop && !opts?.forceSimulator && item.isRealFile) {
      const prior = history.find((h) => h.path === item.path || h.mediaId === item.id);
      let startSec = 0;
      if (settings.rememberProgress && !opts?.fromStart && !opts?.blurayMenu) {
        if (opts?.serverResume || item.remoteId) {
          // The media server keeps the resume point across devices.
          if (item.progress > 0 && item.durationSec > 0) startSec = Math.floor(item.progress * item.durationSec);
        } else if (prior && (prior.durationSec <= 0 || prior.positionSec < prior.durationSec - 20)) startSec = Math.floor(prior.positionSec);
        else if (!prior && item.progress > 0 && item.durationSec > 0) startSec = Math.floor(item.progress * item.durationSec);
      }
      void desktopBridge
        .playMedia({
          path: playablePath(item),
          title: item.episodeLabel ? `${item.originalTitle || item.title} ${item.episodeLabel}` : item.title,
          serverId: item.serverId,
          mediaId: item.id,
          startSec,
          hasBlurayMenu: item.hasBlurayMenu,
          standalone: opts?.standalone ?? false,
          reportItemId: item.remoteId,
          // A library entry played without its match laid over it (the
          // history's rows) still shows the scraped logo.
          logoUrl: item.logoUrl || metaOf(item)?.logoUrl || undefined,
          blurayMenu: opts?.blurayMenu,
          forceDirect: opts?.forceDirect,
          newWindow: Boolean(settings.multiInstance) && !opts?.fromQueue,
        })
        .then(() => {
          const q = queueState();
          return desktopBridge.playerSetQueue(q.hasPrev, q.hasNext);
        })
        .catch((err) => showToast(errorMessage(err)));
      return;
    }
    startSimulator(item, opts?.standalone ?? false);
  };

  const playItemRef = useRef(playItem);
  playItemRef.current = playItem;

  const openPlayer = (mediaId: string, opts?: { standalone?: boolean; forceSimulator?: boolean }) => {
    const item = media.find((m) => m.id === mediaId) ?? extraMedia.current.get(mediaId) ?? INITIAL_MEDIA.find((m) => m.id === mediaId);
    if (item) playItem(item, opts);
  };

  const closePlayer = () => {
    if (player) {
      const target = media.find((m) => m.id === player.mediaId);
      if (target && target.durationSec > 0) {
        const nextProgress = Math.min(0.99, Math.max(0.02, player.currentTimeSec / target.durationSec));
        setMedia((prev) => prev.map((m) => (m.id === player.mediaId ? { ...m, progress: nextProgress } : m)));
      }
    }
    setPlayer(null);
  };

  const updatePlayer = (patch: Partial<PlayerSession>) => {
    setPlayer((prev) => (prev ? { ...prev, ...patch } : prev));
  };

  const setAnalysisMode = (mode: AnalysisMode) => {
    setPlayer((prev) =>
      prev ? { ...prev, analysisMode: mode, showTelemetryCard: mode !== 'off' ? true : prev.showTelemetryCard } : prev,
    );
    if (isDesktop) void desktopBridge.mpvSetAnalysisMode(mode).catch(() => {});
  };

  const activeMedia = useMemo(
    () => (player
        ? (media.find((m) => m.id === player.mediaId) ??
          extraMedia.current.get(player.mediaId) ??
          INITIAL_MEDIA.find((m) => m.id === player.mediaId) ??
          null)
        : null),
    [player, media],
  );

  const value: AppContextValue = {
    isDesktop,
    mpvVersion,
    mpvAvailable,
    portableDir,
    gatewayBase,
    booted,
    nav,
    setNav,
    sidebarCollapsed,
    setSidebarCollapsed,
    resolvedTheme,
    settings,
    updateSettings,
    resetSettings,
    searchQuery,
    setSearchQuery,
    media,
    refreshLibrary,
    scanning,
    servers,
    saveServer,
    deleteServer,
    syncServerDelete,
    setSyncServerDelete,
    toggleServerPin,
    testServer,
    listDirectory,
    serverMakeFolder,
    refreshServer: (id: string) => refreshServer(id),
    pins,
    sidebarOrder,
    saveSidebarOrder,
    isPinned,
    togglePin,
    isHomeFolder,
    toggleHomeFolder,
    infoTarget,
    openMediaInfo: setInfoTarget,
    speedTarget,
    openSpeedTest: setSpeedTarget,
    shortcuts,
    addShortcut,
    pickAndAddShortcut,
    removeShortcut,
    favoriteIds,
    toggleFavorite,
    history,
    watchedIds,
    markWatched,
    removeHistory,
    clearHistory,
    fontFolders,
    addFontFolder,
    pickAndAddFontFolder,
    toggleFontFolder,
    rescanFontFolder,
    removeFontFolder,
    availableFontFamilies,
    extensions,
    extProgress,
    installExtension,
    uninstallExtension,
    toggleExtension,
    setEnhanceFeature,
    profiles,
    activeProfileId,
    activeProfile,
    setActiveProfileId: switchProfile,
    nameDefaultAccount,
    createProfile,
    removeProfile,
    switchingAccount,
    accountSheet,
    setAccountSheet,
    accountPasswordSet,
    accountPasswordEnter,
    accountCloudEnable,
    accountCloudDisable,
    accountAddFromCloud,
    accountSignIn,
    accountListRemote,
    updateProfileSync,
    updateProfile,
    accountSyncNow,
    accountTestSync,
    syncing,
    defaultSubtitleStyle,
    subtitleStyle,
    updateSubtitleStyle,
    saveSubtitleStyleAsDefault,
    resetSubtitleStyle,
    defaultHdrMap,
    hdrMap,
    updateHdrMap,
    saveHdrMapAsDefault,
    player,
    activeMedia,
    openLocalFilePicker,
    openPlayer,
    playItem,
    playRawPath,
    closePlayer,
    updatePlayer,
    setAnalysisMode,
    toast,
    showToast,
  };

  return <AppContext.Provider value={value}>{children}</AppContext.Provider>;
};

export function useApp(): AppContextValue {
  const ctx = useContext(AppContext);
  if (!ctx) throw new Error('useApp must be used inside AppProvider');
  return ctx;
}
