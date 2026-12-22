import { useEffect, useMemo, useReducer, useState } from 'react';
import { desktopBridge, isMyGoDesktop, onDesktopEvent } from './bridge';
import type { ItemDetail, MediaItem, MetaView, ScrapeStatus } from '../types/app';

/*
 * Scraped matches (TMDB) of files on the user's own shares, kept here for
 * every page: a card asks for its file, requests are batched, the answers
 * and later matches (myplayergo:meta) re-render whoever shows that file.
 */

const known = new Map<string, MetaView | null>();
const pending = new Map<string, string>();
const listeners = new Set<() => void>();
let flushTimer = 0;
let subscribed = false;

function emit() {
  listeners.forEach((f) => f());
}

function subscribe() {
  if (subscribed || !isMyGoDesktop()) return;
  subscribed = true;
  onDesktopEvent<{ key: string; meta: MetaView | null }>('myplayergo:meta', (c) => {
    known.set(c.key, c.meta ?? null);
    emit();
  });
}

function flush() {
  flushTimer = 0;
  if (!pending.size) return;
  const reqs = [...pending].map(([key, name]) => ({ key, name }));
  pending.clear();
  void desktopBridge
    .metaLookup(reqs)
    .then((res) => {
      for (const r of reqs) if (!known.has(r.key) || res[r.key]) known.set(r.key, res[r.key] ?? null);
      emit();
    })
    .catch(() => {});
}

/** The key of a file: its server and path. */
export function metaKey(item: Pick<MediaItem, 'serverId' | 'path'>): string {
  return `${item.serverId}|${item.path}`;
}

/** Whether a file is scraped (files on shares, WebDAV or this PC, not
 * media-server items or URL streams). */
export function scrapable(item: MediaItem): boolean {
  if (!item.isRealFile || item.remoteId || !item.path) return false;
  // Films and episodes only: a song is never matched against TMDB.
  if (item.kind === 'music' || /\.(mp3|flac|m4a|aac|alac|wav|aiff?|ape|ogg|oga|opus|wma|dsf|dff|wv)$/i.test(item.path.split('?')[0])) return false;
  return !/^https?:/i.test(item.path) || /\/stream\/webdav\//.test(item.streamUrl ?? '');
}

/** The file name of a path (a URL's last segment, decoded). */
export function fileName(p: string): string {
  const n = p.split('?')[0].split(/[\\/]/).pop() || p;
  try {
    return /^https?:/i.test(p) ? decodeURIComponent(n) : n;
  } catch {
    return n;
  }
}

/* Whether matched files show their scraped title (设置 › 刮削 › 显示刮削后的片名). */
let showScraped = true;

/** Follows the setting; every card showing a match re-renders. */
export function setShowScrapedTitle(on: boolean) {
  if (on === showScraped) return;
  showScraped = on;
  // New objects, so memoized cards (useMemo on the match) lay it over again.
  for (const [k, v] of known) if (v) known.set(k, { ...v });
  emit();
}

/** Whether matched files show their scraped title. */
export function showsScrapedTitle(): boolean {
  return showScraped;
}

function ask(item: MediaItem) {
  const key = metaKey(item);
  if (known.has(key) || pending.has(key)) return;
  subscribe();
  pending.set(key, fileName(item.path));
  if (!flushTimer) flushTimer = window.setTimeout(flush, 40);
}

/** The match of a file, or null (none yet). */
export function useMeta(item: MediaItem | null | undefined): MetaView | null {
  const [, force] = useReducer((x: number) => x + 1, 0);
  useEffect(() => {
    listeners.add(force);
    return () => {
      listeners.delete(force);
    };
  }, []);
  const ok = Boolean(item && isMyGoDesktop() && scrapable(item));
  useEffect(() => {
    if (ok && item) ask(item);
  }, [ok, item]);
  return ok && item ? known.get(metaKey(item)) ?? null : null;
}

/** The matches of several files at once (the home page's hero picks among
 * them); asks for the ones not known yet, like the cards do. */
export function useMetaList(items: MediaItem[]): (MetaView | null)[] {
  const [, force] = useReducer((x: number) => x + 1, 0);
  useEffect(() => {
    listeners.add(force);
    return () => {
      listeners.delete(force);
    };
  }, []);
  const desk = isMyGoDesktop();
  useEffect(() => {
    if (desk) for (const it of items) if (scrapable(it)) ask(it);
  }, [desk, items]);
  return items.map((it) => (desk && scrapable(it) ? known.get(metaKey(it)) ?? null : null));
}

/** A file with its match laid over it: artwork, title, year. The file's own
 * artwork (a poster next to it, a server's) stays first. With 显示刮削后的片名
 * off the file keeps its own title. */
export function withMeta(item: MediaItem, m: MetaView | null): MediaItem {
  if (!m) return item;
  const ep = m.kind === 'tv' && m.season && m.episode ? `S${String(m.season).padStart(2, '0')}E${String(m.episode).padStart(2, '0')}` : '';
  return {
    ...item,
    title: (showScraped && m.title) || item.title,
    originalTitle: (showScraped && m.originalTitle) || item.originalTitle,
    year: m.year || item.year,
    kind: m.kind === 'tv' ? 'series' : item.kind,
    episodeLabel: ep || item.episodeLabel,
    posterUrl: item.posterUrl || m.posterUrl,
    backdropUrl: item.backdropUrl || m.stillUrl || m.backdropUrl,
    logoUrl: item.logoUrl || m.logoUrl,
  };
}

/** A card's item with its match. */
export function useMetaItem(item: MediaItem): MediaItem {
  const m = useMeta(item);
  return useMemo(() => withMeta(item, m), [item, m]);
}

/** Forgets the files found without a match (a key was just set; those
 * with only a poster of their own included), or
 * everything (the cache was cleared), so they are asked again. */
export function resetMetaMisses(all = false) {
  for (const [k, v] of known) if (all || v === null || v.source === 'local') known.delete(k);
  emit();
}

/** The match known for a file right now (no request), or null. */
export function metaOf(item: Pick<MediaItem, 'serverId' | 'path'>): MetaView | null {
  return known.get(metaKey(item)) ?? null;
}

/** Records a change made here (a match picked, one cleared). */
export function setMeta(key: string, m: MetaView | null) {
  known.set(key, m);
  emit();
}

/* ---------- The match picker ---------- */

let pickerItem: MediaItem | null = null;
let pickerCustom = false;
const pickerListeners = new Set<() => void>();

/** Opens 修正匹配 for a file; custom opens straight on 自定义信息. */
export function openMatchPicker(item: MediaItem, opts?: { custom?: boolean }) {
  pickerItem = item;
  pickerCustom = Boolean(opts?.custom);
  pickerListeners.forEach((f) => f());
}

export function closeMatchPicker() {
  pickerItem = null;
  pickerCustom = false;
  pickerListeners.forEach((f) => f());
}

export function useMatchPicker(): MediaItem | null {
  const [, force] = useReducer((x: number) => x + 1, 0);
  useEffect(() => {
    pickerListeners.add(force);
    return () => {
      pickerListeners.delete(force);
    };
  }, []);
  return pickerItem;
}

/** Whether the picker was opened on 自定义信息. */
export function matchPickerWantsCustom(): boolean {
  return pickerCustom;
}

/* ---------- Re-scraping ---------- */

/** Matches files again (重新刮削); their user-edited data stays. Resolves to how many were queued. */
export function rescrapeItems(items: MediaItem[]): Promise<number> {
  const reqs = items.filter(scrapable).map((it) => ({ key: metaKey(it), name: fileName(it.path) }));
  if (!reqs.length) return Promise.resolve(0);
  subscribe();
  return desktopBridge.metaRescrape(reqs);
}

/** Drops a file's match, the user's own data included, and matches it
 * again automatically (恢复自动匹配). */
export function resetMatch(item: MediaItem): Promise<void> {
  const key = metaKey(item);
  subscribe();
  setMeta(key, null);
  return desktopBridge.metaReset(key, fileName(item.path));
}

/* ---------- The scraping queue's progress ---------- */

const IDLE: ScrapeStatus = { running: false, total: 0, done: 0, matched: 0, unmatched: 0, failed: 0, current: '' };
let scrapeStatus: ScrapeStatus = IDLE;
let scrapeSubscribed = false;
const scrapeListeners = new Set<(s: ScrapeStatus) => void>();

function subscribeScrape() {
  if (scrapeSubscribed || !isMyGoDesktop()) return;
  scrapeSubscribed = true;
  onDesktopEvent<ScrapeStatus>('myplayergo:scrape', (s) => {
    scrapeStatus = s ?? IDLE;
    scrapeListeners.forEach((f) => f(scrapeStatus));
  });
  void desktopBridge
    .metaScrapeStatus()
    .then((s) => {
      scrapeStatus = s ?? IDLE;
      scrapeListeners.forEach((f) => f(scrapeStatus));
    })
    .catch(() => {});
}

/** The scraping queue's live progress (total, done, matched, the file being matched). */
export function useScrapeStatus(): ScrapeStatus {
  const [s, setS] = useState(scrapeStatus);
  useEffect(() => {
    subscribeScrape();
    scrapeListeners.add(setS);
    setS(scrapeStatus);
    return () => {
      scrapeListeners.delete(setS);
    };
  }, []);
  return s;
}

/** A match in the shape the detail page reads (as a media server's).
 * fileTitle: the file's own title, shown instead of the scraped one when
 * 显示刮削后的片名 is off. */
export function metaToDetail(m: MetaView, fileTitle?: string): ItemDetail {
  const ep = m.kind === 'tv' && m.season && m.episode;
  const own = !showScraped && fileTitle ? fileTitle : '';
  return {
    id: String(m.id),
    type: m.kind === 'tv' ? (ep ? 'Episode' : 'Series') : 'Movie',
    name: own || (ep && m.episodeTitle ? m.episodeTitle : m.title),
    seriesName: ep && !own ? m.title : undefined,
    episodeLabel: ep ? `S${String(m.season).padStart(2, '0')}E${String(m.episode).padStart(2, '0')}` : undefined,
    originalTitle: own ? '' : m.originalTitle,
    overview: (ep && m.episodeOverview) || m.overview,
    tagline: m.tagline,
    genres: m.genres,
    year: m.year,
    runtimeSec: m.runtimeMin * 60,
    rating: m.rating,
    officialRating: m.officialRating ?? '',
    posterUrl: m.posterUrl,
    backdropUrl: m.backdropUrl,
    logoUrl: m.logoUrl,
    people: m.cast.map((p) => ({ name: p.name, role: p.role, type: 'Actor', imageUrl: p.imageUrl })),
    played: false,
    positionSec: 0,
  };
}