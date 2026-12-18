import { useEffect, useState, useSyncExternalStore } from 'react';
import { getLocale, t } from '../i18n';
import { onDesktopEvent } from './bridge';

/* ---------- Types (mirror internal/iptv) ---------- */

export interface IptvProgramme {
  title: string;
  desc?: string;
  category?: string;
  /** unix ms */
  start: number;
  stop: number;
}

export interface IptvChannel {
  id: string;
  sourceId: string;
  number: number;
  name: string;
  tvgId?: string;
  tvgName?: string;
  logo?: string;
  group?: string;
  url: string;
  userAgent?: string;
  referrer?: string;
  now?: IptvProgramme;
  next?: IptvProgramme;
}

export interface IptvSource {
  id: string;
  name: string;
  url: string;
  epgUrl?: string;
  userAgent?: string;
  /** 0 = every 24 h, -1 = never by itself */
  refreshHours?: number;
  updatedAt?: number;
  epgUpdatedAt?: number;
  channelCount: number;
  groupCount: number;
  epgChannels: number;
  lastError?: string;
  epgError?: string;
  playlistEpg?: string;
}

export interface IptvData {
  sources: IptvSource[];
  channels: IptvChannel[];
  favorites: string[];
  recent: string[];
  busy: string[];
}

/**
 * Which list a channel is picked in; channel up/down in the player steps
 * through it: '' all, 'fav:', 'recent:', 'grp:<sourceId>\u0000<group>'.
 */
export type IptvListKey = string;
export const KEEP_CONTEXT = '\u0000keep';
export const groupKey = (sourceId: string, group: string): IptvListKey => `grp:${sourceId}\u0000${group}`;

/* ---------- Calls ---------- */

const desktop = () => typeof window !== 'undefined' && typeof window.mygo?.call === 'function';

async function call<T>(method: string, ...args: unknown[]): Promise<T> {
  if (!window.mygo?.call) throw new Error(`Desktop bridge unavailable for ${method}`);
  return (await window.mygo.call(`AppAPI.${method}`, ...args)) as T;
}

export const iptvApi = {
  getData: () => call<IptvData>('IptvGetData'),
  saveSource: (s: Partial<IptvSource>) => call<IptvSource>('IptvSaveSource', s),
  removeSource: (id: string) => call<void>('IptvRemoveSource', id),
  refresh: (id = '') => call<void>('IptvRefresh', id),
  setFavorite: (id: string, on: boolean) => call<string[]>('IptvSetFavorite', id, on),
  guide: (id: string, n = 4) => call<IptvProgramme[]>('IptvGuide', id, n),
  channelInfo: (id: string) => call<IptvChannel>('IptvChannelInfo', id),
  play: (id: string, list: IptvListKey) => call<unknown>('IptvPlay', id, list),
  playAdjacent: (dir: 1 | -1) => call<IptvChannel>('IptvPlayAdjacent', dir),
  playNumber: (n: number) => call<IptvChannel>('IptvPlayNumber', n),
  contextChannels: () => call<IptvChannel[]>('IptvContextChannels'),
  pickFile: () => call<string>('IptvPickPlaylistFile'),
};

/* ---------- Shared store (one load for every component of a window) ---------- */

let data: IptvData | null = null;
let loading = false;
let loadErr = '';
const subs = new Set<() => void>();
let version = 0;
const emit = () => {
  version += 1;
  subs.forEach((f) => f());
};

let reloadTimer = 0;
export function reloadIptv(soon = false) {
  if (!desktop()) {
    // Browser preview: ?iptvData=<url of an IptvData JSON> (a big playlist
    // for timing), else the mock.
    const u = typeof window !== 'undefined' ? new URLSearchParams(window.location.search).get('iptvData') : null;
    if (!data && u && !loading) {
      loading = true;
      void fetch(u)
        .then((r) => r.json() as Promise<IptvData>)
        .then((d) => {
          data = d;
        })
        .catch(() => {
          data = mockData();
        })
        .finally(() => {
          loading = false;
          emit();
        });
      return;
    }
    if (!data && !loading) data = mockData();
    emit();
    return;
  }
  window.clearTimeout(reloadTimer);
  reloadTimer = window.setTimeout(
    () => {
      loading = true;
      emit();
      iptvApi
        .getData()
        .then((d) => {
          data = d;
          loadErr = '';
        })
        .catch((e) => {
          loadErr = e instanceof Error ? e.message : String(e);
        })
        .finally(() => {
          loading = false;
          emit();
        });
    },
    soon ? 250 : 0,
  );
}

let listening = false;
function listen() {
  if (listening || !desktop()) return;
  listening = true;
  onDesktopEvent<number>('myplayergo:iptv-changed', () => reloadIptv(true));
}

/** Patches the kept data at once (an optimistic change). */
export function patchIptv(p: Partial<IptvData>) {
  if (!data) return;
  data = { ...data, ...p };
  emit();
}

export function useIptv(): { data: IptvData | null; loading: boolean; error: string } {
  useSyncExternalStore(
    (f) => {
      subs.add(f);
      return () => subs.delete(f);
    },
    () => version,
  );
  useEffect(() => {
    listen();
    if (!data && !loading) reloadIptv();
  }, []);
  return { data, loading, error: loadErr };
}

/** Sets a favourite (kept data first, then the backend). */
export async function setIptvFavorite(id: string, on: boolean) {
  if (data) patchIptv({ favorites: on ? [...data.favorites.filter((x) => x !== id), id] : data.favorites.filter((x) => x !== id) });
  if (desktop()) {
    const favs = await iptvApi.setFavorite(id, on);
    patchIptv({ favorites: favs });
  }
}

/* ---------- Formatting ---------- */

export function clockTime(ms: number): string {
  return new Date(ms).toLocaleTimeString(getLocale(), { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' });
}

/** How far a programme is (0..1) at `at`. */
export function progOf(p: IptvProgramme | undefined, at = Date.now()): number {
  if (!p || p.stop <= p.start) return 0;
  return Math.max(0, Math.min(1, (at - p.start) / (p.stop - p.start)));
}

export function minutesLeft(p: IptvProgramme, at = Date.now()): number {
  return Math.max(1, Math.round((p.stop - at) / 60000));
}

/** A flat, muted tile colour for a channel without a logo. */
export function monogramHue(name: string): number {
  let h = 0;
  for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) >>> 0;
  return h % 360;
}

/** Up to two letters (or one CJK character pair) for a logo tile. */
export function monogram(name: string): string {
  const clean = name.replace(/[\s\-_()[\]|.]+/g, ' ').trim();
  if (!clean) return 'TV';
  const cjk = clean.match(/[\u4e00-\u9fff]/g);
  if (cjk && cjk.length >= 2 && !/^[A-Za-z]/.test(clean)) return cjk.slice(0, 2).join('');
  const m = clean.match(/^([A-Za-z]+)[\s]*([0-9]+)?/);
  if (m) return (m[1].slice(0, m[2] ? 4 : 3) + (m[2] ?? '')).toUpperCase().slice(0, 6);
  return clean.slice(0, 2).toUpperCase();
}

/**
 * Lookups over a channel list, built once per list (a playlist can hold
 * tens of thousands of channels; a favourite set keeps the same list).
 */
interface ChannelIndex {
  byId: Map<string, IptvChannel>;
  /** groupKey(source, group) → its channels, in playlist order */
  groups: Map<IptvListKey, IptvChannel[]>;
  /** source ID → its groups in playlist order, with counts */
  sourceGroups: Map<string, { name: string; count: number }[]>;
}
const indexCache = new WeakMap<IptvChannel[], ChannelIndex>();

function channelIndex(d: IptvData): ChannelIndex {
  let ix = indexCache.get(d.channels);
  if (ix) return ix;
  ix = { byId: new Map(), groups: new Map(), sourceGroups: new Map() };
  const entry = new Map<IptvListKey, { name: string; count: number }>();
  for (const c of d.channels) {
    ix.byId.set(c.id, c);
    let sg = ix.sourceGroups.get(c.sourceId);
    if (!sg) ix.sourceGroups.set(c.sourceId, (sg = []));
    for (const g of splitGroups(c.group)) {
      const k = groupKey(c.sourceId, g);
      const list = ix.groups.get(k);
      if (list) {
        list.push(c);
        entry.get(k)!.count += 1;
      } else {
        const e = { name: g, count: 1 };
        ix.groups.set(k, [c]);
        entry.set(k, e);
        sg.push(e);
      }
    }
  }
  indexCache.set(d.channels, ix);
  return ix;
}

/** The channels of a list, in order. */
export function channelsOf(d: IptvData, key: IptvListKey): IptvChannel[] {
  const ix = channelIndex(d);
  const pick = (ids: string[]) => ids.map((id) => ix.byId.get(id)).filter((c): c is IptvChannel => Boolean(c));
  if (key === 'fav:') return pick(d.favorites);
  if (key === 'recent:') return pick(d.recent);
  if (key.startsWith('grp:')) return ix.groups.get(key) ?? [];
  return d.channels;
}

/** A group-title's groups: some playlists list several, "News;Science". */
export function splitGroups(group?: string): string[] {
  const out = [...new Set((group ?? '').split(';').map((g) => g.trim()).filter(Boolean))];
  return out.length ? out : [''];
}

/** A source's groups in playlist order, with counts. */
export function groupsOf(d: IptvData, sourceId: string): { name: string; count: number }[] {
  return channelIndex(d).sourceGroups.get(sourceId) ?? [];
}

/* ---------- Logo tones ---------- */

/**
 * How a logo's ink reads (internal/iptv/logotone.go): 'light' marks on clear
 * want a dark plate, 'dark' ones a light plate; '' unknown. Worked out once
 * per logo and kept (also across runs).
 */
export type LogoTone = 'light' | 'dark' | 'opaque' | 'mixed' | '';
const TONE_KEY = 'mpg.iptv.logoTones';
const TONE_MAX = 6000;
let toneMem: Map<string, LogoTone> | null = null;
const tonePending = new Map<string, Promise<LogoTone>>();
let toneSaveTimer = 0;

function tones(): Map<string, LogoTone> {
  if (toneMem) return toneMem;
  toneMem = new Map();
  try {
    const raw = JSON.parse(localStorage.getItem(TONE_KEY) ?? '{}') as Record<string, LogoTone>;
    for (const [k, v] of Object.entries(raw)) if (/^https?:/i.test(k)) toneMem.set(k, v);
  } catch {
    /* a broken cache starts over */
  }
  return toneMem;
}

function keepTone(url: string, tone: LogoTone) {
  const m = tones();
  m.delete(url);
  m.set(url, tone);
  // Oldest first: drop the oldest beyond the cap.
  while (m.size > TONE_MAX) m.delete(m.keys().next().value as string);
  window.clearTimeout(toneSaveTimer);
  toneSaveTimer = window.setTimeout(() => {
    try {
      // Unknown ones are asked again next run (the logo may load then);
      // inline (data:) logos are quick to measure and too long to keep.
      localStorage.setItem(TONE_KEY, JSON.stringify(Object.fromEntries([...tones()].filter(([k, v]) => v && /^https?:/i.test(k)))));
    } catch {
      /* storage full: the run still has them */
    }
  }, 800);
}

/** The kept tone of a logo (undefined: not worked out yet). */
export function logoToneCached(url: string): LogoTone | undefined {
  return tones().get(url);
}

/** Works out a logo's tone: the backend reads remote logos (no CORS limits), the page reads what it can draw itself. */
export function logoTone(url: string): Promise<LogoTone> {
  const kept = tones().get(url);
  if (kept !== undefined) return Promise.resolve(kept);
  let p = tonePending.get(url);
  if (p) return p;
  const remote = /^https?:/i.test(url);
  p = (remote && desktop() ? call<string>('IptvLogoTone', url).catch(() => '') : Promise.resolve(''))
    .then((t) => (t ? (t as LogoTone) : canvasTone(url)))
    .then((t) => {
      keepTone(url, t);
      tonePending.delete(url);
      return t;
    });
  tonePending.set(url, p);
  return p;
}

/** The tone from the page's own drawing (data: logos, SVG, logos served with CORS). */
function canvasTone(url: string): Promise<LogoTone> {
  return new Promise((resolve) => {
    const img = new Image();
    if (!url.startsWith('data:') && !url.startsWith('blob:')) img.crossOrigin = 'anonymous';
    img.referrerPolicy = 'no-referrer';
    img.onerror = () => resolve('');
    img.onload = () => {
      try {
        const w = 96;
        const h = 48;
        const cv = document.createElement('canvas');
        cv.width = w;
        cv.height = h;
        const ctx = cv.getContext('2d', { willReadFrequently: true });
        if (!ctx) return resolve('');
        const iw = img.naturalWidth || w;
        const ih = img.naturalHeight || h;
        const k = Math.min(w / iw, h / ih);
        ctx.drawImage(img, (w - iw * k) / 2, (h - ih * k) / 2, iw * k, ih * k);
        const px = ctx.getImageData(0, 0, w, h).data;
        // The same rule as the backend's ToneOf, over the drawn box.
        let cover = 0;
        let light = 0;
        let dark = 0;
        const area = (iw * k * ih * k) / (w * h);
        for (let i = 0; i < px.length; i += 4) {
          const a = px[i + 3] / 255;
          if (a < 0.0625) continue;
          cover += a;
          const lum = (0.2126 * px[i] + 0.7152 * px[i + 1] + 0.0722 * px[i + 2]) / 255;
          if (lum > 0.66) light += a;
          else if (lum < 0.25) dark += a;
        }
        if (!cover) return resolve('');
        if (cover / (w * h * Math.max(area, 0.01)) > 0.92) return resolve('opaque');
        if (light / cover > 0.72) return resolve('light');
        if (dark / cover > 0.72) return resolve('dark');
        resolve('mixed');
      } catch {
        resolve(''); // a tainted canvas: no CORS
      }
    };
    img.src = url;
  });
}

/* ---------- Live reconnect (internal/service/iptv.go) ---------- */

export interface IptvLiveState {
  channelId: string;
  /** '' playing, 'reconnecting', 'failed' */
  state: '' | 'reconnecting' | 'failed';
  attempt: number;
  max: number;
  seq: number;
}

/**
 * The playing channel's reconnect state. `sim` (the browser preview) reads
 * ?liveState=reconnecting|failed.
 */
export function useIptvLive(channelId: string, sim: boolean): IptvLiveState | null {
  const [st, setSt] = useState<IptvLiveState | null>(null);
  useEffect(() => {
    if (!channelId) {
      setSt(null);
      return;
    }
    if (sim || !desktop()) {
      const q = new URLSearchParams(window.location.search).get('liveState');
      setSt(q === 'reconnecting' || q === 'failed' ? { channelId, state: q, attempt: 3, max: 8, seq: 1 } : null);
      return;
    }
    let alive = true;
    let seq = -1;
    const take = (s: IptvLiveState) => {
      if (!alive || s.seq < seq) return;
      seq = s.seq;
      setSt(s.channelId === channelId ? s : null);
    };
    const off = onDesktopEvent<IptvLiveState>('myplayergo:iptv-live', take);
    void call<IptvLiveState>('IptvLiveState')
      .then(take)
      .catch(() => {});
    return () => {
      alive = false;
      off();
    };
  }, [channelId, sim]);
  return st;
}

export const iptvLiveRetry = () => call<void>('IptvLiveRetry');

export const groupLabel = (g: string) => g || t('iptv.ungrouped');

/* ---------- Browser preview data ---------- */

function mockData(): IptvData {
  const now = Date.now();
  const H = 3600e3;
  // Logos as real playlists carry them: wordmarks, mostly white on clear.
  const svg = (body: string, w = 200, h = 80) => `data:image/svg+xml;utf8,${encodeURIComponent(`<svg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 ${w} ${h}'>${body}</svg>`)}`;
  const word = (text: string, color = '#fff', size = 40, weight = 800) => svg(`<text x='50%' y='54%' dominant-baseline='middle' text-anchor='middle' font-family='Arial, sans-serif' font-weight='${weight}' font-size='${size}' fill='${color}'>${text}</text>`);
  const LOGO = {
    bbc: svg("<g fill='#fff'><rect x='6' y='18' width='44' height='44'/><rect x='56' y='18' width='44' height='44'/><rect x='106' y='18' width='44' height='44'/></g><g font-family='Arial' font-weight='800' font-size='34' fill='#b80000' text-anchor='middle'><text x='28' y='52'>B</text><text x='78' y='52'>B</text><text x='128' y='52'>C</text></g><text x='158' y='52' font-family='Arial' font-weight='700' font-size='20' fill='#fff'>NEWS</text>", 210, 80),
    cctv1: word('CCTV-1', '#fff', 44),
    cctv5: word('CCTV-5', '#e8b23a', 44),
    hunan: word('湖南卫视', '#ffb21f', 38),
    redbull: word('Red Bull TV', '#fff', 30, 700),
    nasa: svg("<circle cx='40' cy='40' r='34' fill='#0b3d91'/><text x='40' y='47' text-anchor='middle' font-family='Arial' font-weight='800' font-size='20' fill='#fff'>NASA</text><text x='86' y='50' font-family='Arial' font-weight='700' font-size='26' fill='#fff'>TV</text>", 130, 80),
    aje: word('AL JAZEERA', '#fa9000', 26, 800),
    f24: word('FRANCE 24', '#15171a', 30, 800),
  };
  const slot = (offsetMin: number, lenMin: number, title: string, desc?: string): IptvProgramme => {
    const start = Math.floor((now + offsetMin * 60e3) / 60e3) * 60e3;
    return { title, desc, start, stop: start + lenMin * 60e3 };
  };
  const ch = (n: number, name: string, group: string, prog?: [number, number, string, string?], next?: string, logo?: string): IptvChannel => {
    const p = prog ? slot(prog[0], prog[1], prog[2], prog[3]) : undefined;
    return {
      id: `mock-${n}`,
      sourceId: n < 100 ? 'src-a' : 'src-b',
      number: n,
      name,
      group,
      logo,
      url: `https://example.com/live/${n}.m3u8`,
      now: p,
      next: p && next ? { title: next, start: p.stop, stop: p.stop + H } : undefined,
    };
  };
  const channels: IptvChannel[] = [
    ch(1, 'CCTV-1 综合', '央视', [-38, 60, '新闻30分', '国内外重要新闻'], '今日说法', LOGO.cctv1),
    ch(2, 'CCTV-2 财经', '央视', [-12, 45, '第一时间', '财经资讯'], '对话'),
    ch(3, 'CCTV-4 中文国际', '央视', [-50, 60, '中国新闻'], '远方的家'),
    ch(5, 'CCTV-5 体育', '央视', [-80, 120, '足球之夜'], 'NBA 常规赛', LOGO.cctv5),
    ch(6, 'CCTV-6 电影', '央视', [-65, 110, '电影：流浪地球'], '中国电影报道'),
    ch(9, 'CCTV-9 纪录', '央视', [-20, 50, '航拍中国'], '自然传奇'),
    ch(13, 'CCTV-13 新闻', '央视', [-5, 30, '新闻直播间'], '东方时空'),
    ch(21, '湖南卫视', '卫视', [-30, 90, '天天向上'], '快乐大本营', LOGO.hunan),
    ch(22, '浙江卫视', '卫视', [-15, 60, '奔跑吧'], '王牌对王牌'),
    ch(23, '东方卫视', '卫视', [-44, 60, '新闻报道'], '极限挑战'),
    ch(24, '江苏卫视', '卫视'),
    ch(25, '北京卫视', '卫视', [-2, 60, '养生堂'], '北京新闻'),
    ch(101, 'BBC News', 'News', [-25, 30, 'BBC News at Six', 'The latest national and international news'], 'Newsnight', LOGO.bbc),
    ch(102, 'Al Jazeera English', 'News', [-10, 30, 'NewsHour'], 'Inside Story', LOGO.aje),
    ch(103, 'France 24', 'News', [-28, 30, 'Live News'], 'The Debate', LOGO.f24),
    ch(104, 'DW English', 'News', [-40, 60, 'Focus on Europe'], 'DW News'),
    ch(111, 'Red Bull TV', 'Sports', [-55, 90, 'Cliff Diving World Series'], 'Crashed Ice', LOGO.redbull),
    ch(121, 'NASA TV', 'Science', [-15, 60, 'Space Station Live'], 'This Week @NASA', LOGO.nasa),
    ch(131, 'Classic Movies', 'Movies'),
  ];
  return {
    sources: [
      { id: 'src-a', name: '国内频道', url: 'https://example.com/cn.m3u', epgUrl: 'https://example.com/epg.xml.gz', channelCount: 12, groupCount: 2, epgChannels: 11, updatedAt: now - 2 * H, epgUpdatedAt: now - 2 * H },
      { id: 'src-b', name: 'World', url: 'D:\\IPTV\\world.m3u8', channelCount: 7, groupCount: 4, epgChannels: 5, updatedAt: now - 26 * H },
    ],
    channels,
    favorites: ['mock-1', 'mock-5', 'mock-101', 'mock-21'],
    recent: ['mock-101', 'mock-1', 'mock-6'],
    busy: [],
  };
}

/** The browser preview's channel list for the player (a mock live channel). */
export function useMockLive(): IptvData {
  const [d] = useState(() => data ?? (data = mockData()));
  return d;
}
