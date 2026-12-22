import { useEffect, useReducer } from 'react';
import { desktopBridge, isMacOS, isMyGoDesktop, onDesktopEvent } from '../../lib/bridge';
import { featuresFromSnapshot } from '../../lib/features';
import { fileName, metaKey, scrapable } from '../../lib/meta';
import { prettyTitle } from '../../lib/servers';
import { idSource } from '../../lib/workKey';
import { t } from '../../i18n';
import type { HistoryEntry, ItemDetail, MediaItem, MetaView, MountServer, MpvLiveSnapshot } from '../../types/app';
import { mockCall } from './ticketMock';

/*
 * 观影票根: the passes of the 票夹, the one being shown, and how a pass is
 * made from what was watched (a film that just ended, a history entry, a
 * film's page). The pass is drawn by ticketPaint; Go keeps the list
 * (data/tickets) and saves or copies the PNG.
 */

/** A pass, as Go stores it (internal/service/tickets.go). */
export interface Ticket {
  id: string;
  no: number;
  mediaId?: string;
  path?: string;
  serverId?: string;
  remoteId?: string;
  kind: 'movie' | 'episode';
  title: string;
  originalTitle?: string;
  year?: number;
  episode?: string;
  /** Cached poster file (data/tickets), served at TicketImageBase. */
  poster?: string;
  /** Cached title logo file (as the poster); a new pass carries the
   * logo's address here, which Go copies. */
  logo?: string;
  color?: string;
  startedAt: number;
  endedAt: number;
  durationSec: number;
  venue?: string;
  picture?: string;
  sound?: string;
  link?: string;
  rating?: number;
  review?: string;
  createdAt: number;
}

/** What Go sends when a finished film's player closes. */
export interface TicketPrompt {
  mediaId: string;
  path: string;
  serverId: string;
  remoteId?: string;
  title: string;
  startedAt: number;
  endedAt: number;
  durationSec: number;
  snap: MpvLiveSnapshot;
}

export async function call<T>(method: string, ...args: unknown[]): Promise<T> {
  if (!isMyGoDesktop()) return mockCall<T>(method, args);
  return (await window.mygo!.call!(`AppAPI.${method}`, ...args)) as T;
}

/* ---------- The wallet ---------- */

let list: Ticket[] = [];
let loaded = false;
let loading: Promise<void> | null = null;
let imageBase = '';
const listeners = new Set<() => void>();
const emit = () => listeners.forEach((f) => f());

let following = false;

export function reloadTickets(): Promise<void> {
  // A pass saved in another process (an extra player's, kept by the main
  // process): Go says so, and this window's 票夹 reloads.
  if (!following) {
    following = true;
    onDesktopEvent<number>('myplayergo:tickets-changed', () => void reloadTickets());
  }
  loading = Promise.all([call<Ticket[]>('TicketList'), imageBase ? Promise.resolve(imageBase) : call<string>('TicketImageBase')])
    .then(([l, base]) => {
      list = l ?? [];
      imageBase = base ?? '';
      loaded = true;
      emit();
    })
    .catch(() => {
      loaded = true;
      emit();
    });
  return loading;
}

function ensureLoaded(): Promise<void> {
  if (loaded) return Promise.resolve();
  return loading ?? reloadTickets();
}

export const ensureTicketsLoaded = ensureLoaded;

/* A pass saved or deleted in one window (the player's prompt, say): the
   others reload their 票夹. */
const CHANGED_KEY = 'myplayergo.tickets-changed';

function announceChange() {
  try {
    localStorage.setItem(CHANGED_KEY, String(Date.now()));
  } catch {
    /* storage unavailable */
  }
}

if (typeof window !== 'undefined')
  window.addEventListener('storage', (e) => {
    if (e.key === CHANGED_KEY && loaded) void reloadTickets();
  });

/** The passes, newest first (loads them on first use). */
export function useTickets(): { tickets: Ticket[]; loaded: boolean } {
  const [, force] = useReducer((x: number) => x + 1, 0);
  useEffect(() => {
    listeners.add(force);
    void ensureLoaded();
    return () => {
      listeners.delete(force);
    };
  }, []);
  return { tickets: list, loaded };
}

export function ticketsNow(): Ticket[] {
  return list;
}

function imageOf(file?: string): string {
  if (!file) return '';
  if (/^(data:|blob:|https?:)/.test(file)) return file;
  return imageBase ? imageBase + encodeURIComponent(file) : '';
}

/** Where a saved pass's poster is loaded from. */
export function posterOf(tk: Ticket): string {
  return imageOf(tk.poster);
}

/** Where a saved pass's title logo is loaded from ('' without one). */
export function logoOf(tk: Ticket): string {
  return imageOf(tk.logo);
}

export async function saveTicket(tk: Ticket, posterSrc = ''): Promise<Ticket> {
  const saved = await call<Ticket>('TicketSave', tk, posterSrc);
  await ensureLoaded();
  const i = list.findIndex((x) => x.id === saved.id);
  list = i >= 0 ? list.map((x) => (x.id === saved.id ? saved : x)) : [saved, ...list].sort((a, b) => b.endedAt - a.endedAt);
  emit();
  announceChange();
  return saved;
}

export async function deleteTicket(id: string): Promise<void> {
  await call<void>('TicketDelete', id);
  list = list.filter((x) => x.id !== id);
  emit();
  announceChange();
}

/* ---------- Counts and easter eggs ---------- */

/** The film a pass is of (for 第 N 次观看). */
export function filmKey(tk: Pick<Ticket, 'path' | 'mediaId' | 'title' | 'year' | 'episode'>): string {
  return tk.path || tk.mediaId || `${tk.title}|${tk.year ?? ''}|${tk.episode ?? ''}`;
}

/** The work (a show counts once in 今年第 N 部). */
function workKey(tk: Ticket): string {
  return tk.kind === 'episode' ? `tv|${tk.title}` : filmKey(tk);
}

/** 第 N 次观看 and 今年第 N 部, from the wallet (a pass not saved yet counts too). */
export function countsFor(tk: Ticket, all: Ticket[]): { viewing: number; yearN: number; year: number } {
  const pool = [...all.filter((x) => x.id !== tk.id || !tk.id), tk].filter((x, i, a) => a.indexOf(x) === i);
  const key = filmKey(tk);
  const viewing = pool.filter((x) => filmKey(x) === key && x.endedAt <= tk.endedAt).length;
  const year = new Date(tk.endedAt).getFullYear();
  const works = new Set<string>();
  for (const x of pool) if (new Date(x.endedAt).getFullYear() === year && x.endedAt <= tk.endedAt) works.add(workKey(x));
  return { viewing: Math.max(1, viewing), yearN: Math.max(1, works.size), year };
}

/** The seat: the row is the hour the film began, the letter its ten
 * minutes (21:37 → 21D), as on a boarding pass. */
export function seatOf(startedAt: number): string {
  const d = new Date(startedAt);
  return `${d.getHours() || 24}${'ABCDEF'[Math.min(5, Math.floor(d.getMinutes() / 10))]}`;
}

/** The serial a pass will get. */
export function nextNo(all: Ticket[]): number {
  return all.reduce((m, x) => Math.max(m, x.no), 0) + 1;
}

/** A pass of the same sitting already in the wallet. */
export function existingFor(tk: Pick<Ticket, 'path' | 'mediaId' | 'title' | 'year' | 'episode' | 'endedAt'>, all: Ticket[] = list): Ticket | undefined {
  const key = filmKey(tk);
  return all.find((x) => filmKey(x) === key && Math.abs(x.endedAt - tk.endedAt) < 6 * 3600e3);
}

/* ---------- The picture and sound of what played ---------- */

function resLabel(w: number, h: number): string {
  if (w >= 7000 || h >= 4000) return '8K';
  if (w >= 3800 || h >= 2000) return '4K';
  if (w >= 1900 || h >= 1000) return '1080P';
  if (w >= 1200 || h >= 700) return '720P';
  return w || h ? 'SD' : '';
}

/** "4K Dolby Vision P7 FEL" and "Dolby Atmos 7.1" from mpv's state. */
export function specOf(s: MpvLiveSnapshot): { picture: string; sound: string } {
  const pic: string[] = [];
  const r = resLabel(s.videoWidth, s.videoHeight);
  if (r) pic.push(r);
  const hf = s.hdrFormat || '';
  if (s.doviProfile > 0) pic.push(`Dolby Vision P${s.doviProfile}${s.doviProfile === 7 && s.doviEl ? ` ${s.doviEl}` : ''}`);
  else if (/hdr10\+/i.test(hf)) pic.push('HDR10+');
  else if (hf === 'HDR10' || hf === 'HLG') pic.push(hf);
  const snd: string[] = [];
  const names: Record<string, string> = { atmos: 'Dolby Atmos', dtsx: 'DTS:X', truehd: 'Dolby TrueHD', ddp: 'Dolby Digital Plus', dd: 'Dolby Digital', dtshd: 'DTS-HD MA', dts: 'DTS' };
  let ch = '';
  for (const f of featuresFromSnapshot(s)) {
    if (names[f.kind] && snd.length === 0) snd.push(names[f.kind]);
    if (f.kind === 'channels') ch = f.label;
  }
  const a = s.tracks.find((x) => x.type === 'audio' && x.selected);
  if (!snd.length && a?.codec) snd.push(a.codec.toUpperCase().replace(/^PCM.*/, 'PCM'));
  if (snd.length) snd.push(ch || (a?.channelCount === 1 ? '1.0' : a?.channelCount === 2 ? '2.0' : ''));
  return { picture: pic.join(' '), sound: snd.filter(Boolean).join(' ') };
}

/** From what a history entry recorded (no live state). */
function pictureFromHistory(h?: string): string {
  if (!h || h === 'SDR') return '';
  if (/vision|dovi/i.test(h)) return 'Dolby Vision';
  return h;
}

/* ---------- Making a pass ---------- */

export interface DraftSource {
  mediaId: string;
  path: string;
  serverId: string;
  remoteId?: string;
  title: string;
  startedAt: number;
  endedAt: number;
  durationSec: number;
  snap?: MpvLiveSnapshot;
  hdrFormat?: string;
  /** The library's item when known (its own poster first). */
  item?: MediaItem;
}

export interface DraftContext {
  servers: MountServer[];
  media: MediaItem[];
  gatewayBase: string;
}

export interface Draft {
  ticket: Ticket;
  /** What the pass draws (a data URL, so the canvas can be exported). */
  poster: string;
  /** The poster to keep with the pass when it is added. */
  posterSrc: string;
  /** The title logo, drawable and to keep ('' without one). */
  logo: string;
  logoSrc: string;
}

function isMediaServer(s?: MountServer): boolean {
  return Boolean(s && (s.protocol === 'Jellyfin' || s.protocol === 'Emby' || s.protocol === 'Plex'));
}

function looseItem(src: DraftSource, server?: MountServer): MediaItem {
  const webdav = server?.protocol === 'WebDAV' && /^https?:/i.test(src.path);
  return {
    id: src.mediaId,
    title: prettyTitle(src.title || fileName(src.path)),
    originalTitle: '',
    year: 0,
    kind: 'movie',
    durationSec: src.durationSec,
    progress: 0,
    resolution: '',
    hdrFormat: 'SDR',
    container: 'FILE',
    videoCodec: '',
    audioCodec: '',
    fileSize: '',
    bitrateMbps: 0,
    maxCll: 0,
    maxFall: 0,
    gamut: 'Rec.709',
    hasBlurayMenu: false,
    serverId: src.serverId,
    path: src.path,
    streamUrl: webdav ? '/stream/webdav/' : src.path,
    isRealFile: !/^https?:/i.test(src.path) || webdav,
    remoteId: src.remoteId,
    posterTheme: { base: '#333', mid: '#444', accent: '#555' },
  } as MediaItem;
}

/** Reads an image as a data URL (a canvas can't export a picture from
 * another origin). */
export async function drawable(url: string): Promise<string> {
  if (!url || url.startsWith('data:')) return url;
  try {
    return await call<string>('TicketFetchImage', url);
  } catch {
    return '';
  }
}

/** A pass for what was watched: the scraped or media server's title,
 * poster and year, where it played, its picture and sound. */
export async function buildDraft(src: DraftSource, ctx: DraftContext): Promise<Draft> {
  const server = ctx.servers.find((s) => s.id === src.serverId);
  const lib = src.item ?? ctx.media.find((m) => (src.mediaId && m.id === src.mediaId) || m.path === src.path);
  const base = lib ?? looseItem(src, server);
  let meta: MetaView | null = null;
  if (scrapable(base) && isMyGoDesktop()) {
    try {
      const key = metaKey(base);
      const res = await desktopBridge.metaLookup([{ key, name: fileName(base.path) }]);
      meta = res[key] ?? null;
    } catch {
      meta = null;
    }
  }
  let detail: ItemDetail | null = null;
  if (isMediaServer(server) && src.remoteId && isMyGoDesktop()) {
    detail = await desktopBridge.mediaServerDetail(src.serverId, src.remoteId).catch(() => null);
  }

  let kind: Ticket['kind'] = 'movie';
  let title = lib?.title || prettyTitle(src.title || fileName(src.path));
  let originalTitle = lib?.originalTitle && lib.originalTitle !== title ? lib.originalTitle : '';
  let year = lib?.year || 0;
  let episode = '';
  let poster = lib?.posterUrl || '';
  // The title logo: the library's, the scraped one, a media server's, the
  // one the player shows.
  let logo = lib?.logoUrl || '';
  let link = '';
  if (meta) {
    const ep = meta.kind === 'tv' && meta.season && meta.episode;
    kind = ep ? 'episode' : 'movie';
    title = meta.title || title;
    originalTitle = meta.originalTitle && meta.originalTitle !== meta.title ? meta.originalTitle : '';
    year = meta.year || year;
    if (ep) episode = `S${String(meta.season).padStart(2, '0')}E${String(meta.episode).padStart(2, '0')}${meta.episodeTitle && meta.episodeTitle !== meta.title ? ` ${meta.episodeTitle}` : ''}`;
    poster = poster || meta.posterUrl || '';
    logo = logo || meta.logoUrl || '';
    if (idSource(meta) === 'tmdb' && meta.id > 0) link = `https://www.themoviedb.org/${meta.kind === 'tv' ? 'tv' : 'movie'}/${meta.id}`;
  } else if (detail) {
    const ep = detail.type === 'Episode' && detail.seriesName;
    kind = ep ? 'episode' : 'movie';
    title = (ep ? detail.seriesName : detail.name) || title;
    originalTitle = !ep && detail.originalTitle && detail.originalTitle !== detail.name ? detail.originalTitle : '';
    year = detail.year || year;
    if (ep) episode = `${detail.episodeLabel ?? ''}${detail.name && detail.name !== detail.seriesName ? ` ${detail.name}` : ''}`.trim();
    poster = detail.posterUrl || '';
    logo = detail.logoUrl || logo;
    // An episode's own image is a wide still: the show's poster fits the pass.
    if (ep && src.remoteId && ctx.gatewayBase) {
      const it = await desktopBridge.msItem(src.serverId, src.remoteId).catch(() => null);
      if (it?.seriesId) poster = `${ctx.gatewayBase}/proxy/image/${encodeURIComponent(src.serverId)}/${encodeURIComponent(it.seriesId)}?type=Primary&w=600`;
    }
    const tmdb = detail.externalLinks?.find((l) => /tmdb|themoviedb/i.test(`${l.name} ${l.url ?? ''}`));
    const imdb = detail.externalLinks?.find((l) => /imdb/i.test(`${l.name} ${l.url ?? ''}`));
    link = (tmdb?.url || imdb?.url || '') as string;
  }
  logo = logo || src.snap?.logoUrl || '';
  if (!poster && isMediaServer(server) && src.remoteId && ctx.gatewayBase) poster = `${ctx.gatewayBase}/proxy/image/${encodeURIComponent(src.serverId)}/${encodeURIComponent(src.remoteId)}?type=Primary&w=600`;

  const spec = src.snap ? specOf(src.snap) : { picture: pictureFromHistory(src.hdrFormat || lib?.hdrFormat), sound: '' };
  const localSrc = /^[a-z]:[\\/]|^\\\\/i.test(src.path) || ((!src.serverId || src.serverId === 'local') && src.path.startsWith('/'));
  const venue = server?.name || (localSrc ? t(isMacOS() ? 'ticket.venueLocalMac' : 'ticket.venueLocal') : t('ticket.venueStream'));
  const ticket: Ticket = {
    id: '',
    no: 0,
    mediaId: src.mediaId || undefined,
    path: src.path || undefined,
    serverId: src.serverId || undefined,
    remoteId: src.remoteId || undefined,
    kind,
    title,
    originalTitle: originalTitle || undefined,
    year: year || undefined,
    episode: episode || undefined,
    startedAt: src.startedAt,
    endedAt: src.endedAt,
    durationSec: src.durationSec || lib?.durationSec || (meta ? meta.runtimeMin * 60 : 0),
    venue,
    picture: spec.picture || undefined,
    sound: spec.sound || undefined,
    link: link || undefined,
    createdAt: 0,
  };
  const [posterData, logoData] = await Promise.all([drawable(poster), drawable(logo)]);
  return { ticket, poster: posterData, posterSrc: poster, logo: logoData, logoSrc: logoData ? logo : '' };
}

/** The sitting a history entry records: it ended when it was saved, and
 * began as long before as was played. */
export function sourceFromHistory(h: HistoryEntry, item?: MediaItem): DraftSource {
  const watched = Math.min(h.positionSec || h.durationSec, h.durationSec || h.positionSec) || 0;
  return {
    mediaId: h.mediaId,
    path: h.path,
    serverId: h.serverId,
    remoteId: h.remoteId,
    title: h.title,
    startedAt: h.playedAt - watched * 1000,
    endedAt: h.playedAt,
    durationSec: h.durationSec,
    hdrFormat: h.hdrFormat,
    item,
  };
}

/** A film's page: its last sitting in the history, else now. */
export function sourceFromItem(item: MediaItem, history: HistoryEntry[]): DraftSource {
  const h = history.find((x) => x.mediaId === item.id || x.path === item.path);
  if (h) return sourceFromHistory(h, item);
  const now = Date.now();
  return {
    mediaId: item.id,
    path: item.path,
    serverId: item.serverId,
    remoteId: item.remoteId,
    title: item.title,
    startedAt: now - (item.durationSec || 0) * 1000,
    endedAt: now,
    durationSec: item.durationSec,
    hdrFormat: item.hdrFormat,
    item,
  };
}

/* ---------- The pass on screen ---------- */

export interface SheetState {
  mode: 'new' | 'view';
  ticket: Ticket;
  /** Drawable poster (data URL or a CORS-enabled address). */
  poster: string;
  posterSrc?: string;
  /** Drawable title logo, and the one to keep with a new pass. */
  logo?: string;
  logoSrc?: string;
  /** Came from a film that just ended (the 观影完成 greeting). */
  auto?: boolean;
  seq: number;
}

let sheet: SheetState | null = null;
let sheetSeq = 0;
const sheetListeners = new Set<() => void>();

export function openTicketSheet(s: Omit<SheetState, 'seq'>) {
  sheet = { ...s, seq: ++sheetSeq };
  sheetListeners.forEach((f) => f());
}

export function closeTicketSheet() {
  sheet = null;
  sheetListeners.forEach((f) => f());
}

export function useTicketSheet(): SheetState | null {
  const [, force] = useReducer((x: number) => x + 1, 0);
  useEffect(() => {
    sheetListeners.add(force);
    return () => {
      sheetListeners.delete(force);
    };
  }, []);
  return sheet;
}

/** Opens a saved pass. */
export function openSavedTicket(tk: Ticket) {
  openTicketSheet({ mode: 'view', ticket: tk, poster: posterOf(tk), logo: logoOf(tk) });
}

/** Makes (or, when this sitting already has one, opens) a pass. */
export async function offerTicket(src: DraftSource, ctx: DraftContext, opts: { auto?: boolean } = {}): Promise<'opened' | 'existing' | 'skipped'> {
  await ensureLoaded();
  const probe = { path: src.path, mediaId: src.mediaId, title: src.title, endedAt: src.endedAt };
  const have = existingFor(probe);
  if (have) {
    if (opts.auto) return 'skipped';
    openSavedTicket(have);
    return 'existing';
  }
  const d = await buildDraft(src, ctx);
  const again = existingFor(d.ticket);
  if (again) {
    if (opts.auto) return 'skipped';
    openSavedTicket(again);
    return 'existing';
  }
  openTicketSheet({ mode: 'new', ticket: d.ticket, poster: d.poster, posterSrc: d.posterSrc, logo: d.logo, logoSrc: d.logoSrc, auto: opts.auto });
  return 'opened';
}

/* ---------- Opening the 票夹 tab of 播放记录 from elsewhere ---------- */

let walletWantedAt = 0;

export function requestWallet() {
  walletWantedAt = Date.now();
  window.dispatchEvent(new CustomEvent('myplayergo:open-wallet'));
}

/** Whether the 票夹 tab was just asked for (the page opening for it). */
export function consumeWalletRequest(): boolean {
  return Date.now() - walletWantedAt < 1500;
}

/** Subscribes to the player's 查看 (show a saved pass). */
export function onTicketOpen(fn: (p: { id: string }) => void): () => void {
  return onDesktopEvent<{ id: string }>('myplayergo:ticket-open', fn);
}

/** Subscribes to Go's prompt (a finished film's player closed). */
export function onTicketPrompt(fn: (p: TicketPrompt) => void): () => void {
  return onDesktopEvent<TicketPrompt>('myplayergo:ticket-prompt', fn);
}
