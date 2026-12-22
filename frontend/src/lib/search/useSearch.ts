import { useEffect, useMemo, useState, useSyncExternalStore } from 'react';
import { useApp } from '../../context/AppStore';
import { t, useLocale } from '../../i18n';
import { desktopBridge } from '../bridge';
import { useIptv } from '../iptv';
import { showsScrapedTitle } from '../meta';
import { idSource } from '../workKey';
import { mediaFromHistory } from '../../views/HomeView';
import type { MediaItem, MetaCandidate, MountServer, MSItem } from '../../types/app';
import { cjkVersion, loadCjk, onCjk } from './cjk';
import { search } from './store';
import { buildActions, buildChannels, buildFiles, buildLibrary, epCode, orderGroups, scopeHas, type ActionDef, type Doc, type Group, type GroupId, type Hit, type LibraryDocs, type Result } from './engine';
import { fold, parseQuery, prepare, score, type Query } from './match';
import { mockFileIndex, mockMetas, mockMSItems, mockOnline } from './mock';
import { SCOPES, useFileIndex, useMetaAll, type FileIndex, type Scope, type SMeta } from './sources';

/* The search's documents, kept between openings (rebuilt only when what
   they come from changes), and the remote searches. */

/** Bumps when the Chinese tables arrive; starts loading them. */
export function useCjk(active: boolean): number {
  const v = useSyncExternalStore(onCjk, cjkVersion);
  useEffect(() => {
    if (active) void loadCjk();
  }, [active]);
  return v;
}

/** A value recomputed only when its inputs change, kept across mounts. */
const memo = new Map<string, { deps: unknown[]; value: unknown }>();
function kept<T>(key: string, deps: unknown[], make: () => T): T {
  const hit = memo.get(key);
  if (hit && hit.deps.length === deps.length && hit.deps.every((d, i) => Object.is(d, deps[i]))) return hit.value as T;
  const value = make();
  memo.set(key, { deps, value });
  return value;
}

export function isMediaServer(s: MountServer): boolean {
  return s.protocol === 'Jellyfin' || s.protocol === 'Emby' || s.protocol === 'Plex';
}

/** The app's pages and actions that the search finds; keywords in both languages. */
function actionDefs(): ActionDef[] {
  const set = t('nav.settings');
  const sec = (id: string, icon: ActionDef['icon'], kw: string): ActionDef => ({ id: `settings:${id}`, icon, label: t(`settings.sections.${id}` as 'settings.sections.general'), place: set, keywords: `设置 settings ${kw}` });
  return [
    sec('appearance', 'appearance', '外观 主题 深色 浅色 强调色 颜色 一致性 theme dark light accent color appearance'),
    sec('general', 'settings', '通用 语言 托盘 启动 多开 缓存 language tray startup general cache'),
    sec('playback', 'play', '播放 音频 声道 HDR 色调映射 亮度 跳转 快进 快退 解码 截图 结束 全屏 隐藏 界面 控制栏 边缘 audio tone mapping seek decode screenshot playback fullscreen hide controls'),
    sec('shortcuts', 'text-cursor', '快捷键 键盘 按键 shortcuts hotkeys keyboard keys'),
    sec('fonts', 'subtitles', '字幕 字体 字幕字体 在线字幕 外挂字幕 射手网 密钥 subtitle online key opensubtitles assrt fonts typeface'),
    sec('library', 'database', '媒体库 刮削 封面 海报 元数据 TMDB 缩略图 library scrape scraping metadata posters covers thumbnails'),
    sec('lab', 'wand', '实验室 插件 扩展 扩展插件 下载 蓝光 菜单 蓝光菜单 画质 交互 专业 字体 画面增强 HDR分析 亮度伪色图 色域伪色图 伪色图 lab extensions plugins download bluray menu enhance hdr analysis false color'),
    sec('account', 'user', '账户 同步 配置 迁移 导入 导出 account profile sync import export'),
    sec('agent', 'sparkles', 'AI 智能体 接入 令牌 提示词 接口 控制 agent api token prompt claude codex cursor'),
    sec('about', 'info', '关于 版本 更新 反馈 about version update feedback'),
    { id: 'open-file', icon: 'folder-open', label: t('header.openLocalFile'), keywords: '打开 本地 文件 播放 open local file play' },
    { id: 'theme-light', icon: 'sun', label: t('search.action.themeLight'), keywords: '浅色 亮色 主题 外观 light theme mode' },
    { id: 'theme-dark', icon: 'moon', label: t('search.action.themeDark'), keywords: '深色 暗色 夜间 主题 外观 dark theme mode night' },
    { id: 'theme-system', icon: 'monitor', label: t('search.action.themeSystem'), keywords: '跟随系统 主题 外观 system theme auto' },
    { id: 'nav:home', icon: 'home', label: t('nav.home'), place: t('search.action.go'), keywords: '首页 主页 home' },
    { id: 'nav:history', icon: 'history', label: t('nav.history'), place: t('search.action.go'), keywords: '历史 记录 看过 history recent watched' },
    { id: 'nav:favorites', icon: 'heart', label: t('nav.favorites'), place: t('search.action.go'), keywords: '收藏 喜欢 favorites liked' },
    { id: 'nav:iptv', icon: 'tv', label: t('iptv.nav'), place: t('search.action.go'), keywords: '电视 直播 频道 节目 iptv live tv channels' },
    { id: 'nav:servers', icon: 'server', label: t('nav.servers'), place: t('search.action.go'), keywords: '网络共享 服务器 添加 连接 SMB WebDAV NFS Jellyfin Emby Plex servers shares add connect' },
    { id: 'refresh-library', icon: 'rotate-cw', label: t('search.action.refreshLibrary'), keywords: '刷新 重新扫描 媒体库 refresh rescan library' },
    { id: 'reindex', icon: 'scan', label: t('search.action.reindex'), keywords: '重新索引 文件 搜索 reindex files search index crawl' },
  ];
}

export interface Corpus {
  docs: Doc[];
  library: LibraryDocs;
  files: FileIndex | null;
  metas: Map<string, SMeta>;
}

/** The library, file and action documents (kept between openings). */
function useLocalDocs(active: boolean) {
  const { media, servers, shortcuts, isDesktop, settings } = useApp();
  const locale = useLocale();
  const cjk = useCjk(active);
  const realMetas = useMetaAll(active);
  const realFiles = useFileIndex(active);
  const showScraped = settings.showScrapedTitle !== false && showsScrapedTitle();
  const metas = isDesktop ? realMetas : kept('mockMetas', [media], () => mockMetas(media));
  const files = isDesktop ? realFiles : kept('mockFiles', [media], () => mockFileIndex(media));
  const library = kept('lib', [media, metas, showScraped, cjk, locale], () => buildLibrary(media, metas, showScraped));
  const fileDocs = kept('files', [files, servers, shortcuts, metas, library.keys, showScraped, cjk], () => buildFiles(files, servers, shortcuts, metas, library.keys, showScraped));
  const actionDocs = kept('actions', [cjk, locale], () => buildActions(actionDefs()));
  return { library, fileDocs, actionDocs, files, metas, cjk, locale };
}

/** Builds the documents ahead of the first search (mounted after start-up). */
export function useSearchWarmup() {
  useLocalDocs(true);
}

/** Every local document of the search. Call only while search UI shows. */
export function useSearchCorpus(): Corpus {
  const { library, fileDocs, actionDocs, files, metas, cjk, locale } = useLocalDocs(true);
  const { data: iptv } = useIptv();
  const channelDocs = kept('channels', [iptv?.channels, cjk, locale], () => buildChannels(iptv?.channels ?? []));
  const docs = kept('all', [library, fileDocs, channelDocs, actionDocs], () => [...library.docs, ...channelDocs, ...fileDocs, ...actionDocs]);
  return { docs, library, files, metas };
}

/* ---------- Remote searches ---------- */

interface RemoteState<T> {
  q: string;
  items: T[];
  loading: boolean;
  error: string;
}

const cache = new Map<string, unknown[]>();
function remember(key: string, v: unknown[]) {
  cache.set(key, v);
  if (cache.size > 60) cache.delete(cache.keys().next().value as string);
}

function msHit(item: MSItem, server: MountServer, q: Query): Hit {
  const ep = item.type === 'Episode';
  const title = ep ? `${item.seriesName || item.name} ${epCode(item.parentIndex, item.index)}`.trim() : item.name;
  const p = prepare({ fields: [{ text: item.name, w: 1, py: true, fuzzy: true }, { text: item.originalTitle, w: 0.85, py: true, fuzzy: true }, { text: item.seriesName, w: 0.7, py: true, fuzzy: true }], year: item.year });
  return {
    key: `ms:${server.id}:${item.id}`,
    group: 'servers',
    title,
    sub: [ep ? item.name : item.originalTitle && item.originalTitle !== item.name ? item.originalTitle : '', server.name].filter(Boolean).join('  '),
    side: item.year ? String(item.year) : undefined,
    art: (ep ? item.thumbUrl || item.posterUrl : item.posterUrl || item.thumbUrl) ?? undefined,
    shape: ep ? 'wide' : 'poster',
    icon: item.type === 'Series' ? 'tv' : 'film',
    score: Math.max(0.5, score(p, q)),
    ms: item,
  };
}

function onlineHit(c: MetaCandidate, q: Query): Hit {
  const p = prepare({ fields: [{ text: c.title, w: 1, py: true, fuzzy: true }, { text: c.originalTitle, w: 0.85, py: true, fuzzy: true }], year: c.year });
  return {
    key: `online:${c.source}:${c.kind}:${c.id}`,
    group: 'online',
    title: c.title,
    sub: [c.originalTitle && c.originalTitle !== c.title ? c.originalTitle : '', c.kind === 'tv' ? t('common.series') : t('common.movie')].filter(Boolean).join('  '),
    side: c.year ? String(c.year) : undefined,
    art: c.posterUrl || undefined,
    shape: 'poster',
    icon: c.kind === 'tv' ? 'tv' : 'film',
    badges: [t('search.online')],
    score: Math.max(0.4, score(p, q)) + Math.min(0.3, (c.score || 0) / 300),
    online: c,
  };
}

/** Whether a remote result agrees with the query's year and season/episode
 * (the servers search by words only). */
function remoteFits(year: number | undefined, season: number | undefined, episode: number | undefined, isEpisode: boolean, q: Query): boolean {
  if (q.year && year && year !== q.year) return false;
  if ((q.season || q.episode) && !isEpisode) return false;
  if (q.season && season !== q.season) return false;
  if (q.episode && episode !== q.episode) return false;
  return true;
}

/** The query text for remote searches: without the year (passed apart). */
function remoteText(raw: string): string {
  return raw
    .replace(/(^|\s)(19|20)\d{2}(?=\s|$)/, ' ')
    .replace(/(^|\s)(s\d{1,2}\s?e(p\s?)?\d{1,4}|\d{1,2}x\d{2,3}|s\d{1,2}|e(p)?\d{1,4}|season\s?\d{1,2}|episode\s?\d{1,4})(?=\s|$)/gi, ' ')
    .replace(/第\s*[\d零〇一二两三四五六七八九十百]+\s*[季集话話]/g, ' ')
    .replace(/\s+/g, ' ')
    .trim();
}

export interface Remote {
  servers: Hit[];
  online: Hit[];
  loadingServers: string[];
  loadingOnline: boolean;
  errors: string[];
}

/**
 * Searches the media servers (their own search) and TMDB, 250 ms after the
 * last keystroke; results come in as each answers.
 */
export function useRemoteSearch(raw: string, wantServers: boolean, wantOnlineAsked: boolean): Remote {
  const { servers, isDesktop, settings } = useApp();
  // Online (TMDB) search turned off in the settings.
  const wantOnline = wantOnlineAsked && !settings.searchOnlineOff;
  const realMetas = useMetaAll(wantOnline);
  const msServers = useMemo(() => servers.filter(isMediaServer), [servers]);
  const [ms, setMs] = useState<Record<string, RemoteState<MSItem>>>({});
  const [online, setOnline] = useState<RemoteState<MetaCandidate>>({ q: '', items: [], loading: false, error: '' });
  const text = raw.trim();
  const q = useMemo(() => parseQuery(text), [text]);

  useEffect(() => {
    // Nothing to ask for (empty, or only a year or an episode number).
    if (!remoteText(text)) {
      setMs({});
      setOnline({ q: '', items: [], loading: false, error: '' });
      return;
    }
    let dead = false;
    const timers: number[] = [];
    if (wantServers) {
      for (const s of msServers) {
        const key = `ms|${s.id}|${text}`;
        const hit = cache.get(key) as MSItem[] | undefined;
        if (hit) {
          setMs((m) => ({ ...m, [s.id]: { q: text, items: hit, loading: false, error: '' } }));
          continue;
        }
        setMs((m) => ({ ...m, [s.id]: { q: text, items: m[s.id]?.items ?? [], loading: true, error: '' } }));
        timers.push(
          window.setTimeout(() => {
            const run = isDesktop
              ? desktopBridge.msItems(s.id, { search: remoteText(text), recursive: true, types: ['Movie', 'Series', 'Episode', 'BoxSet'], limit: 16 }).then((p) => p.items)
              : new Promise<MSItem[]>((ok) => window.setTimeout(() => ok(mockMSItems(s, text)), 380));
            void run
              .then((items) => {
                remember(key, items);
                if (!dead) setMs((m) => ({ ...m, [s.id]: { q: text, items, loading: false, error: '' } }));
              })
              .catch((e) => {
                if (!dead) setMs((m) => ({ ...m, [s.id]: { q: text, items: [], loading: false, error: e instanceof Error ? e.message : String(e) } }));
              });
          }, 250),
        );
      }
    }
    if (wantOnline) {
      const key = `tmdb|${text}`;
      const hit = cache.get(key) as MetaCandidate[] | undefined;
      if (hit) setOnline({ q: text, items: hit, loading: false, error: '' });
      else {
        setOnline((o) => ({ q: text, items: o.items, loading: true, error: '' }));
        timers.push(
          window.setTimeout(() => {
            const pq = parseQuery(text);
            const words = remoteText(text);
            const run = isDesktop
              ? desktopBridge.metaSearch(words, pq.year, '', 'tmdb').catch(() => desktopBridge.metaSearch(words, pq.year, '', ''))
              : new Promise<MetaCandidate[]>((ok) => window.setTimeout(() => ok(mockOnline(text)), 450));
            void run
              .then((items) => {
                remember(key, items);
                if (!dead) setOnline({ q: text, items, loading: false, error: '' });
              })
              .catch((e) => {
                if (!dead) setOnline({ q: text, items: [], loading: false, error: e instanceof Error ? e.message : String(e) });
              });
          }, 250),
        );
      }
    }
    return () => {
      dead = true;
      timers.forEach((id) => window.clearTimeout(id));
    };
  }, [text, wantServers, wantOnline, msServers, isDesktop]);

  // Films the library has already are not offered again as online results
  // (the same entry, or the same title and year from another source).
  const have = useMemo(() => {
    const s = new Set<string>();
    for (const m of realMetas.values()) {
      s.add(`${idSource(m)}|${m.kind}|${m.id}`);
      if (m.year) for (const ti of [m.title, m.originalTitle]) if (ti) s.add(`t|${fold(ti)}|${m.year}`);
    }
    return s;
  }, [realMetas]);

  return useMemo(() => {
    const serverHits: Hit[] = [];
    const loadingServers: string[] = [];
    const errors: string[] = [];
    if (wantServers)
      for (const s of msServers) {
        const st = ms[s.id];
        if (!st || st.q !== text) continue;
        if (st.loading) loadingServers.push(s.name);
        if (st.error) errors.push(t('search.err.server', { name: s.name }));
        for (const it of st.items) if (remoteFits(it.year, it.parentIndex, it.index, it.type === 'Episode', q)) serverHits.push(msHit(it, s, q));
      }
    serverHits.sort((a, b) => b.score - a.score);
    const onlineHits = wantOnline && online.q === text ? online.items.filter((c) => remoteFits(c.year, 0, 0, false, q) && !have.has(`${c.source || 'tmdb'}|${c.kind}|${c.id}`) && !(c.year && (have.has(`t|${fold(c.title)}|${c.year}`) || (c.originalTitle && have.has(`t|${fold(c.originalTitle)}|${c.year}`))))).map((c) => onlineHit(c, q)) : [];
    if (wantOnline && online.q === text && online.error) errors.push(t('search.err.online'));
    return { servers: serverHits, online: onlineHits, loadingServers, loadingOnline: wantOnline && online.loading, errors };
  }, [ms, online, msServers, text, q, wantServers, wantOnline, have]);
}

/** Recently played files, newest first, as library items (for the empty panel). */
export function useRecentPlayed(limit: number): { item: MediaItem; progress: number }[] {
  const { history, media } = useApp();
  return useMemo(
    () =>
      [...history]
        .sort((a, b) => b.playedAt - a.playedAt)
        .slice(0, limit)
        .map((h) => ({
          item: media.find((m) => m.path === h.path || m.id === h.mediaId) ?? mediaFromHistory(h),
          progress: h.durationSec > 0 ? h.positionSec / h.durationSec : 0,
        })),
    [history, media, limit],
  );
}

/** The scopes worth offering: media servers and TV only when there are some. */
export function useOfferedScopes(): Scope[] {
  const { servers, settings } = useApp();
  const { data } = useIptv();
  const ms = servers.some(isMediaServer);
  const tv = (data?.channels.length ?? 0) > 0;
  const online = !settings.searchOnlineOff;
  const files = !settings.searchIndexOff;
  // Keep the search's history setting where the store can see it.
  useEffect(() => search.setHistoryOff(Boolean(settings.searchHistoryOff)), [settings.searchHistoryOff]);
  return useMemo(() => SCOPES.filter((s) => (s !== 'servers' || ms) && (s !== 'iptv' || tv) && (s !== 'online' || online) && (s !== 'files' || files)), [ms, tv, online, files]);
}

/** Which scope a group's "全部" opens on the results page. */
export const GROUP_SCOPE: Record<GroupId, Scope> = { films: 'library', series: 'library', episodes: 'library', music: 'library', people: 'library', channels: 'iptv', servers: 'servers', folders: 'files', files: 'files', actions: 'all', online: 'online' };

/** Local results with the remote ones added as groups, ordered by best hit. */
export function withRemote(local: Result, remote: Remote, scope: Scope, perGroup: (g: GroupId) => number): Group[] {
  const groups = local.groups.map((g) => ({ ...g, hits: g.hits.slice(0, perGroup(g.id)) }));
  if (scopeHas(scope, 'servers') && remote.servers.length) groups.push({ id: 'servers', hits: remote.servers.slice(0, perGroup('servers')), total: remote.servers.length });
  orderGroups(groups);
  // Online results come after everything the user has.
  if ((scope === 'online' || scope === 'all') && remote.online.length) groups.push({ id: 'online', hits: remote.online.slice(0, perGroup('online')), total: remote.online.length });
  return groups;
}
