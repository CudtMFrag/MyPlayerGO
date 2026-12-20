import { useSyncExternalStore } from 'react';
import { t } from '../i18n';
import { getDesktopPlatform, isMyGoDesktop, onDesktopEvent } from './bridge';
import { formatBytes } from './servers';
import { INITIAL_MEDIA } from '../data/mockData';
import type { MediaItem, MediaKind, MountServer, MSItem } from '../types/app';

/*
 * 下载: original files of remote sources (SMB, WebDAV, Jellyfin, Emby) kept
 * on this PC. Go owns the queue (AppAPI.Downloads*) and pushes the whole
 * state as myplayergo:downloads; playing a finished item plays the local
 * copy (Go swaps the path), so the pages only start, pause and show them.
 */

export type DownloadPhase = 'queued' | 'downloading' | 'paused' | 'failed' | 'done';

export interface DownloadRequest {
  serverId: string;
  path: string;
  streamUrl?: string;
  remoteId?: string;
  mediaId?: string;
  title: string;
  originalTitle?: string;
  year?: number;
  kind?: MediaKind;
  episodeLabel?: string;
  posterUrl?: string;
  backdropUrl?: string;
  durationSec?: number;
  sizeBytes?: number;
  /** A folder: everything under it. */
  folder?: boolean;
}

export interface DownloadItem {
  id: string;
  serverId: string;
  path: string;
  remoteId?: string;
  mediaId?: string;
  title: string;
  originalTitle?: string;
  year?: number;
  kind?: MediaKind;
  episodeLabel?: string;
  seriesName?: string;
  posterUrl?: string;
  backdropUrl?: string;
  durationSec?: number;
  folder?: boolean;
  localPath: string;
  state: DownloadPhase;
  bytes: number;
  total: number;
  /** Bytes a second. */
  speed: number;
  error?: string;
  addedAt: number;
  doneAt?: number;
  /** A folder's file count and how many are done. */
  files?: number;
  filesDone?: number;
  /** A folder holding a Blu-ray: it plays as a disc. */
  disc?: boolean;
}

/** A video inside a finished folder download; path is its remote address (playing it uses the local file). */
export interface DownloadFile {
  name: string;
  path: string;
  localPath: string;
  size: number;
}

export interface DownloadsState {
  items: DownloadItem[];
  dir: string;
  freeBytes: number;
  usedBytes: number;
  active: number;
  /** Paused while something plays online (播放时暂停下载). */
  pausedForPlayback?: boolean;
}

export interface DownloadEstimate {
  count: number;
  totalBytes: number;
  /** Items whose size isn't known yet. */
  unknown: number;
  freeBytes: number;
  dir: string;
  /** Asked for but already downloaded or queued. */
  already: number;
}

const GB = 1024 ** 3;
const MB = 1024 ** 2;

/* ---------- The shared state ---------- */

const EMPTY: DownloadsState = { items: [], dir: '', freeBytes: 0, usedBytes: 0, active: 0 };
let state: DownloadsState = EMPTY;
const listeners = new Set<() => void>();
let started = false;

function setState(next: DownloadsState) {
  state = { ...next, items: next.items ?? [] };
  listeners.forEach((f) => f());
}

function subscribe(f: () => void) {
  ensureStarted();
  listeners.add(f);
  return () => {
    listeners.delete(f);
  };
}

/** One subscription app-wide: Go's events on the desktop, the mock in the browser preview. */
function ensureStarted() {
  if (started) return;
  started = true;
  if (isMyGoDesktop()) {
    onDesktopEvent<DownloadsState>('myplayergo:downloads', (s) => s && setState(s));
    void call<DownloadsState>('DownloadsGet')
      .then((s) => s && setState(s))
      .catch(() => {});
  } else {
    setState(mock.initial());
    mock.tick();
  }
}

/** The downloads, kept current. */
export function useDownloads(): DownloadsState {
  return useSyncExternalStore(subscribe, () => state);
}

/** A part of the downloads: redraws only when it changes (keep the result a primitive or a state object). */
export function useDownloadSelect<T>(sel: (s: DownloadsState) => T): T {
  return useSyncExternalStore(subscribe, () => sel(state));
}

export function downloadsNow(): DownloadsState {
  ensureStarted();
  return state;
}

/* ---------- Calls ---------- */

async function call<T>(method: string, ...args: unknown[]): Promise<T> {
  if (!window.mygo?.call) throw new Error(`Desktop bridge unavailable for ${method}`);
  return (await window.mygo.call(`AppAPI.${method}`, ...args)) as T;
}

const desk = () => isMyGoDesktop();

/** A call that returns the new state applies it at once (the event follows). */
function withState(p: Promise<DownloadsState>): Promise<DownloadsState> {
  return p.then((s) => {
    if (s) setState(s);
    return s;
  });
}

export const downloadsApi = {
  get: () => (desk() ? withState(call<DownloadsState>('DownloadsGet')) : Promise.resolve(state)),
  estimate: (reqs: DownloadRequest[]) => (desk() ? call<DownloadEstimate>('DownloadsEstimate', reqs) : Promise.resolve(mock.estimate(reqs))),
  start: (reqs: DownloadRequest[]) => (desk() ? withState(call<DownloadsState>('DownloadsStart', reqs)) : Promise.resolve(mock.start(reqs))),
  pause: (id: string) => (desk() ? call<void>('DownloadPause', id) : mock.set(id, 'pause')),
  /** Also retries a failed one. */
  resume: (id: string) => (desk() ? call<void>('DownloadResume', id) : mock.set(id, 'resume')),
  /** Stops it and deletes what was downloaded so far. */
  cancel: (id: string) => (desk() ? call<void>('DownloadCancel', id) : mock.set(id, 'remove')),
  /** Deletes the downloaded files. */
  remove: (id: string) => (desk() ? call<void>('DownloadDelete', id) : mock.set(id, 'remove')),
  reveal: (id: string) => (desk() ? call<void>('DownloadReveal', id) : Promise.resolve()),
  pauseAll: () => (desk() ? call<void>('DownloadsPauseAll') : mock.all('pause')),
  resumeAll: () => (desk() ? call<void>('DownloadsResumeAll') : mock.all('resume')),
  openDir: () => (desk() ? call<void>('DownloadsOpenDir') : Promise.resolve()),
  /** The videos of a finished folder download. */
  files: (id: string) => (desk() ? call<DownloadFile[]>('DownloadFiles', id) : Promise.resolve(mock.files(id))),
};

/** A plain folder (not a disc): opening it lists its videos. */
export const isFolderList = (d: DownloadItem) => Boolean(d.folder && !d.disc);

/* ---------- Matching and building ---------- */

export const DOWNLOAD_PROTOCOLS = new Set(['SMB', 'WebDAV', 'NFS', 'SFTP', 'FTP', 'Jellyfin', 'Emby', 'Plex']);

/** Something a download is of (a MediaItem, or a folder). */
export interface DownloadKey {
  serverId: string;
  path?: string;
  remoteId?: string;
}

export function sameDownload(d: { serverId: string; path?: string; remoteId?: string }, k: DownloadKey): boolean {
  if (d.serverId !== k.serverId) return false;
  if (k.remoteId && d.remoteId) return d.remoteId === k.remoteId;
  return Boolean(k.path) && d.path === k.path;
}

export function downloadIn(s: DownloadsState, k: DownloadKey | null | undefined): DownloadItem | undefined {
  if (!k) return undefined;
  return s.items.find((d) => sameDownload(d, k));
}

/** The download of an item, if there is one. */
export function downloadFor(k: DownloadKey | null | undefined): DownloadItem | undefined {
  return downloadIn(downloadsNow(), k);
}

/** The download of an item, kept current. */
export function useDownloadFor(k: DownloadKey | null | undefined): DownloadItem | undefined {
  return useDownloadSelect((s) => downloadIn(s, k));
}

/** A path on this computer (drive letter/UNC on Windows, or POSIX root path for local items). */
function onThisPC(p: string, serverId?: string): boolean {
  if (/^[a-zA-Z]:[\\/]/.test(p) || p.startsWith('\\\\')) return true;
  return getDesktopPlatform() !== 'windows' && p.startsWith('/') && (!serverId || serverId === 'local');
}

/** Files and folders of SMB, WebDAV, Jellyfin, Emby and Plex can be downloaded (not local folders, not live TV). */
export function canDownload(k: DownloadKey | null | undefined, servers: MountServer[]): boolean {
  if (!k || !k.serverId || k.serverId === 'local' || onThisPC(k.path || '', k.serverId)) return false;
  const srv = servers.find((s) => s.id === k.serverId);
  return Boolean(srv && DOWNLOAD_PROTOCOLS.has(srv.protocol));
}

export function requestFromItem(item: MediaItem): DownloadRequest {
  return {
    serverId: item.serverId,
    path: item.path,
    streamUrl: item.streamUrl || undefined,
    remoteId: item.remoteId || undefined,
    mediaId: item.id,
    title: item.title,
    originalTitle: item.originalTitle || undefined,
    year: item.year || undefined,
    kind: item.kind,
    episodeLabel: item.episodeLabel || undefined,
    posterUrl: item.posterUrl || undefined,
    backdropUrl: item.backdropUrl || undefined,
    durationSec: item.durationSec || undefined,
    sizeBytes: item.sizeBytes || undefined,
    // A Blu-ray folder is downloaded whole.
    folder: item.container === 'BDMV' || undefined,
  };
}

/** A media server's playable item (a film or an episode): the server's id is its remoteId. */
export function requestFromMS(item: MSItem): DownloadRequest | null {
  const m = item.media;
  if (!m) return null;
  const ep = item.type === 'Episode';
  return {
    ...requestFromItem(m),
    remoteId: item.id,
    title: ep ? item.name : m.title || item.name,
    originalTitle: (ep ? item.seriesName : item.originalTitle) || m.originalTitle || undefined,
    year: item.year || m.year || undefined,
    kind: ep ? 'series' : m.kind,
    episodeLabel: item.episodeLabel || m.episodeLabel || undefined,
    posterUrl: m.posterUrl || item.posterUrl || undefined,
    backdropUrl: item.thumbUrl || item.backdropUrl || m.backdropUrl || undefined,
    durationSec: item.runtimeSec || m.durationSec || undefined,
  };
}

export function msKey(item: MSItem): DownloadKey {
  return { serverId: item.serverId, path: item.media?.path, remoteId: item.id };
}

export function requestForFolder(serverId: string, path: string, name: string): DownloadRequest {
  return { serverId, path, title: name, folder: true };
}

/** 0..1 */
export function downloadProgress(d: DownloadItem): number {
  if (d.state === 'done') return 1;
  return d.total > 0 ? Math.max(0, Math.min(1, d.bytes / d.total)) : 0;
}

export const isRunning = (d: DownloadItem) => d.state === 'downloading' || d.state === 'queued';
export const isUnfinished = (d: DownloadItem) => d.state !== 'done';

/** The sidebar's summary: whether anything runs, the unfinished ones' progress together, and how many are done. */
export function downloadsSummary(s: DownloadsState): { running: boolean; progress: number; done: number } {
  let bytes = 0;
  let total = 0;
  let running = false;
  let done = 0;
  for (const d of s.items) {
    if (d.state === 'done') {
      done++;
      continue;
    }
    if (isRunning(d)) running = true;
    if (d.total > 0) {
      bytes += d.bytes;
      total += d.total;
    }
  }
  return { running, progress: total > 0 ? bytes / total : 0, done };
}

/** The series an episode belongs to ('' for a film). A media server's
 * episode carries its own name as the title and the series as originalTitle. */
export function seriesTitle(d: DownloadItem): string {
  if (d.seriesName) return d.seriesName;
  if (!d.episodeLabel) return '';
  return (d.remoteId ? d.originalTitle : '') || d.title;
}

const FLAT_THEME: MediaItem['posterTheme'] = { base: '#2a2c31', mid: '#3a3d44', accent: '#8a8f99', highlight: '#c9ccd2', motif: 'monolith' };

/** A finished download as something playItem plays (Go plays the local copy). */
export function itemFromDownload(d: DownloadItem, known?: MediaItem): MediaItem {
  const base = known ?? INITIAL_MEDIA.find((m) => m.id === d.mediaId);
  return {
    id: d.mediaId || base?.id || `dl-${d.id}`,
    title: d.title,
    originalTitle: d.originalTitle || base?.originalTitle || '',
    year: d.year || base?.year || 0,
    kind: d.kind || base?.kind || 'movie',
    durationSec: d.durationSec || base?.durationSec || 0,
    progress: base?.progress ?? 0,
    resolution: base?.resolution ?? '',
    hdrFormat: base?.hdrFormat ?? 'SDR',
    container: base?.container ?? 'FILE',
    videoCodec: base?.videoCodec ?? '',
    audioCodec: base?.audioCodec ?? '',
    fileSize: d.total > 0 ? formatBytes(d.total) : '',
    sizeBytes: d.total || undefined,
    bitrateMbps: base?.bitrateMbps ?? 0,
    maxCll: base?.maxCll ?? 0,
    maxFall: base?.maxFall ?? 0,
    gamut: base?.gamut ?? 'Rec.709',
    hasBlurayMenu: base?.hasBlurayMenu ?? false,
    serverId: d.serverId,
    path: d.path,
    streamUrl: base?.streamUrl,
    remoteId: d.remoteId,
    posterUrl: d.posterUrl || base?.posterUrl,
    backdropUrl: d.backdropUrl || base?.backdropUrl,
    logoUrl: base?.logoUrl,
    episodeLabel: d.episodeLabel,
    isRealFile: true,
    posterTheme: base?.posterTheme ?? FLAT_THEME,
    audioTracks: base?.audioTracks ?? [],
    subtitleTracks: base?.subtitleTracks ?? [],
    chapters: base?.chapters ?? [],
    sampleDialogue: base?.sampleDialogue ?? { main: '', secondary: '', assSign: '' },
  };
}

/* ---------- Words ---------- */

export function formatSpeed(bps: number): string {
  return `${formatBytes(Math.max(1, bps))}/s`;
}

/** 剩余 5 分钟 */
export function formatEta(sec: number): string {
  if (!isFinite(sec) || sec <= 0) return '';
  if (sec < 60) return t('downloads.etaUnderMinute');
  const h = Math.floor(sec / 3600);
  const m = Math.max(1, Math.round((sec % 3600) / 60));
  return t('downloads.eta', { time: h > 0 ? t('time.hrMin', { h, m }) : t('time.minOnly', { m }) });
}

/** What a task is doing, in one line: 1.2 GB / 4.5 GB，12 MB/s，剩余 5 分钟 (or 等待中 / 已暂停 / the error). */
export function statusLine(d: DownloadItem): string {
  if (d.state === 'failed') return d.error || t('downloads.failed');
  const sizes = d.total > 0 ? `${formatBytes(Math.max(d.bytes, 1))} / ${formatBytes(d.total)}` : d.bytes > 0 ? formatBytes(d.bytes) : '';
  const sep = t('downloads.sep');
  if (d.state === 'queued') return [t('downloads.queued'), d.bytes > 0 ? sizes : ''].filter(Boolean).join(sep);
  if (d.state === 'paused') return [t('downloads.paused'), sizes].filter(Boolean).join(sep);
  // A running task with a note is reconnecting.
  if (d.error && d.speed <= 0) return [d.error, sizes].filter(Boolean).join(sep);
  const parts = [sizes];
  if (d.speed > 0) parts.push(formatSpeed(d.speed));
  if (d.speed > 0 && d.total > d.bytes) parts.push(formatEta((d.total - d.bytes) / d.speed));
  return parts.filter(Boolean).join(sep);
}

/* ---------- Browser preview ---------- */

/*
 * ?downloads=mock: a mix of tasks (downloading, queued, paused, failed, done);
 * ?downloads=active: only unfinished ones; ?downloads=done: only finished;
 * none of these: an empty list (starting downloads still works).
 * ?dlfree=low: little room left (the confirm sheet's warning);
 * ?dlplayback=1: paused for playback; ?still=1: no ticking.
 */
const mock = (() => {
  const q = typeof window !== 'undefined' && !isMyGoDesktop() ? new URLSearchParams(window.location.search) : new URLSearchParams();
  const mode = q.get('downloads') || '';
  const free = q.get('dlfree') === 'low' ? 24 * GB : 412 * GB;
  const media = (id: string) => INITIAL_MEDIA.find((m) => m.id === id)!;
  const sizeOf = (m: MediaItem | undefined) => {
    const r = /([\d.]+)\s*(GB|MB)/i.exec(m?.fileSize || '');
    return r ? Math.round(Number(r[1]) * (r[2].toUpperCase() === 'GB' ? GB : MB)) : 0;
  };
  const now = Date.now();
  let seq = 0;
  const fromMedia = (id: string, patch: Partial<DownloadItem>): DownloadItem => {
    const m = media(id);
    return {
      id: `mock-${++seq}`,
      serverId: m.serverId,
      path: m.path,
      remoteId: m.remoteId,
      mediaId: m.id,
      title: m.title,
      originalTitle: m.originalTitle,
      year: m.year,
      kind: m.kind,
      episodeLabel: m.episodeLabel,
      durationSec: m.durationSec,
      folder: m.container === 'BDMV' || undefined,
      localPath: `D:\\MyPlayerGO Downloads\\${m.originalTitle || m.title}`,
      state: 'done',
      bytes: sizeOf(m),
      total: sizeOf(m),
      speed: 0,
      addedAt: now - 86400000 * 3,
      ...patch,
    };
  };
  const episode = (n: number, done: boolean, patch: Partial<DownloadItem> = {}): DownloadItem =>
    fromMedia('m-frieren', {
      serverId: 'srv-emby',
      path: `/Emby/Anime/Frieren/Season 1/Frieren.S01E${String(n).padStart(2, '0')}.mkv`,
      remoteId: `frieren-${n}`,
      title: '葬送的芙莉莲',
      seriesName: '葬送的芙莉莲',
      episodeLabel: `S01E${String(n).padStart(2, '0')}`,
      localPath: `D:\\MyPlayerGO Downloads\\Frieren\\S01E${String(n).padStart(2, '0')}.mkv`,
      bytes: done ? Math.round(2.6 * GB) + n * 37 * MB : 0,
      total: Math.round(2.6 * GB) + n * 37 * MB,
      doneAt: done ? now - 3600000 * n : undefined,
      ...patch,
    });
  const all = (): DownloadItem[] => [
    fromMedia('m-dune2', { state: 'downloading', bytes: Math.round(38.2 * GB), speed: 23.6 * MB, addedAt: now - 1800000 }),
    fromMedia('m-severance', {
      path: '/Emby/Series/Severance/S02',
      remoteId: undefined,
      title: '人生切割术 第 2 季',
      episodeLabel: undefined,
      folder: true,
      files: 10,
      filesDone: 3,
      state: 'downloading',
      bytes: Math.round(25.7 * GB),
      total: Math.round(84.3 * GB),
      speed: 11.2 * MB,
      addedAt: now - 1700000,
    }),
    episode(15, false, { state: 'queued', addedAt: now - 1650000 }),
    fromMedia('m-interstellar', { state: 'queued', bytes: 0, addedAt: now - 1600000 }),
    fromMedia('m-oppenheimer', { state: 'paused', bytes: Math.round(27.6 * GB), addedAt: now - 1500000 }),
    fromMedia('m-2001', { state: 'failed', bytes: Math.round(12.1 * GB), error: '连接已断开：服务器没有响应', addedAt: now - 1400000 }),
    fromMedia('m-br2049', { doneAt: now - 86400000 }),
    fromMedia('m-severance', { path: '/Share/Docs/Planet', remoteId: undefined, title: '地球脉动', originalTitle: '', episodeLabel: undefined, kind: 'movie', folder: true, files: 6, filesDone: 6, total: Math.round(31.4 * GB), doneAt: now - 7200000 }),
    episode(12, true),
    episode(13, true),
    episode(14, true),
    fromMedia('m-spiderverse', { serverId: 'srv-webdav', doneAt: now - 86400000 * 2 }),
    fromMedia('m-severance', { doneAt: now - 86400000 * 4, seriesName: '人生切割术' }),
  ];
  const summarize = (items: DownloadItem[]): DownloadsState => ({
    items,
    dir: 'D:\\MyPlayerGO Downloads',
    freeBytes: free,
    usedBytes: items.reduce((n, d) => n + d.bytes, 0),
    active: items.filter(isRunning).length,
    pausedForPlayback: q.get('dlplayback') === '1' && items.some(isUnfinished) ? true : undefined,
  });
  const initial = (): DownloadsState => {
    const items = mode === 'mock' ? all() : mode === 'active' ? all().filter(isUnfinished) : mode === 'done' ? all().filter((d) => d.state === 'done') : [];
    if (q.get('dlplayback') === '1') for (const d of items) d.speed = 0;
    return summarize(items);
  };
  const update = (fn: (items: DownloadItem[]) => DownloadItem[]) => setState(summarize(fn(state.items.map((d) => ({ ...d })))));
  // Queued tasks start while fewer than two run.
  const promote = (items: DownloadItem[]) => {
    let running = items.filter((d) => d.state === 'downloading').length;
    for (const d of items) {
      if (running >= 2) break;
      if (d.state === 'queued') {
        d.state = 'downloading';
        d.speed = 14 * MB;
        running++;
      }
    }
    return items;
  };
  return {
    initial,
    tick() {
      if (q.get('still') === '1' || q.get('dlplayback') === '1') return;
      window.setInterval(() => {
        if (!state.items.some((d) => d.state === 'downloading' || d.state === 'queued')) return;
        update((items) => {
          for (const d of items) {
            if (d.state !== 'downloading') continue;
            d.speed = Math.max(2 * MB, d.speed * (0.92 + Math.random() * 0.16));
            d.bytes = Math.min(d.total, d.bytes + d.speed);
            if (d.files) d.filesDone = Math.min(d.files, Math.floor((d.bytes / d.total) * d.files));
            if (d.bytes >= d.total) {
              d.state = 'done';
              d.speed = 0;
              d.doneAt = Date.now();
            }
          }
          return promote(items);
        });
      }, 1000);
    },
    files(id: string): DownloadFile[] {
      const d = state.items.find((x) => x.id === id);
      const n = d?.files || 4;
      return Array.from({ length: n }, (_, i) => ({ name: `Planet.Earth.II.E0${i + 1}.2160p.mkv`, path: `${d?.path || ''}/E0${i + 1}.mkv`, localPath: `${d?.localPath || ''}\E0${i + 1}.mkv`, size: Math.round((4 + i * 0.7) * GB) }));
    },
    estimate(reqs: DownloadRequest[]): DownloadEstimate {
      const fresh = reqs.filter((r) => !downloadIn(state, r));
      let totalBytes = 0;
      let unknown = 0;
      for (const r of fresh) {
        const n = r.sizeBytes || sizeOf(INITIAL_MEDIA.find((m) => m.id === r.mediaId));
        if (n > 0) totalBytes += n;
        else unknown++;
      }
      return { count: fresh.length, totalBytes, unknown, freeBytes: free, dir: 'D:\\MyPlayerGO Downloads', already: reqs.length - fresh.length };
    },
    start(reqs: DownloadRequest[]): DownloadsState {
      update((items) => {
        for (const r of reqs) {
          if (items.some((d) => sameDownload(d, r))) continue;
          const total = r.sizeBytes || sizeOf(INITIAL_MEDIA.find((m) => m.id === r.mediaId)) || Math.round(4.2 * GB);
          items.push({ ...r, id: `mock-${++seq}`, localPath: `D:\\MyPlayerGO Downloads\\${r.title}`, state: 'queued', bytes: 0, total, speed: 0, addedAt: Date.now(), files: r.folder ? 6 : undefined, filesDone: r.folder ? 0 : undefined });
        }
        return promote(items);
      });
      return state;
    },
    async set(id: string, op: 'pause' | 'resume' | 'remove') {
      update((items) => {
        if (op === 'remove') return promote(items.filter((d) => d.id !== id));
        const d = items.find((x) => x.id === id);
        if (d && op === 'pause' && d.state !== 'done') {
          d.state = 'paused';
          d.speed = 0;
        }
        if (d && op === 'resume' && (d.state === 'paused' || d.state === 'failed')) {
          d.state = 'queued';
          d.error = undefined;
        }
        return promote(items);
      });
    },
    async all(op: 'pause' | 'resume') {
      update((items) => {
        for (const d of items) {
          if (op === 'pause' && isRunning(d)) {
            d.state = 'paused';
            d.speed = 0;
          }
          if (op === 'resume' && d.state === 'paused') d.state = 'queued';
        }
        return promote(items);
      });
    },
  };
})();
