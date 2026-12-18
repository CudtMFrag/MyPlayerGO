import { useEffect, useSyncExternalStore } from 'react';
import { isMyGoDesktop, onDesktopEvent } from '../bridge';
import type { MediaItem, MetaView } from '../../types/app';

/*
 * What the search reads from the Go side: every scraped match at once, the
 * index of file and folder names on the shares, and its own preferences
 * (recent searches, the scope last used).
 */

async function call<T>(method: string, ...args: unknown[]): Promise<T> {
  if (!window.mygo?.call) throw new Error(`Desktop bridge unavailable for ${method}`);
  return (await window.mygo.call(`AppAPI.${method}`, ...args)) as T;
}

export type Scope = 'all' | 'library' | 'files' | 'servers' | 'iptv' | 'online';
export const SCOPES: Scope[] = ['all', 'library', 'files', 'servers', 'iptv', 'online'];

/* ---------- Scraped matches ---------- */

export interface SMeta {
  key: string;
  source: string;
  id: number;
  kind: string;
  title: string;
  originalTitle?: string;
  year?: number;
  season?: number;
  episode?: number;
  episodeTitle?: string;
  genres?: string[];
  cast?: string[];
  castImages?: string[];
  directors?: string[];
  posterUrl?: string;
  stillUrl?: string;
  rating?: number;
}

function fromView(v: MetaView): SMeta {
  return {
    key: v.key,
    source: v.source,
    id: v.id,
    kind: v.kind,
    title: v.title,
    originalTitle: v.originalTitle,
    year: v.year,
    season: v.season,
    episode: v.episode,
    episodeTitle: v.episodeTitle,
    genres: v.genres,
    cast: v.cast.slice(0, 12).map((p) => p.name),
    castImages: v.cast.slice(0, 12).map((p) => p.imageUrl ?? ''),
    directors: v.directors,
    posterUrl: v.posterUrl,
    stillUrl: v.stillUrl,
    rating: v.rating,
  };
}

let metas = new Map<string, SMeta>();
let metaVersion = 0;
let metaState: 'idle' | 'loading' | 'ready' = 'idle';
const metaSubs = new Set<() => void>();
const emitMeta = () => {
  metaVersion++;
  metaSubs.forEach((f) => f());
};

function loadMetas() {
  if (metaState !== 'idle' || !isMyGoDesktop()) return;
  metaState = 'loading';
  onDesktopEvent<{ key: string; meta: MetaView | null }>('myplayergo:meta', (c) => {
    if (!c?.key) return;
    const next = new Map(metas);
    if (c.meta) next.set(c.key, fromView(c.meta));
    else next.delete(c.key);
    metas = next;
    emitMeta();
  });
  void call<SMeta[]>('SearchMetaAll')
    .then((list) => {
      const next = new Map(metas);
      for (const m of list ?? []) if (!next.has(m.key)) next.set(m.key, m);
      metas = next;
      metaState = 'ready';
      emitMeta();
    })
    .catch(() => {
      metaState = 'idle';
    });
}

/** The match of a file key known to the search right now (no request). */
export function knownMeta(key: string): SMeta | undefined {
  return metas.get(key);
}

/** Every scraped match by file key ("serverId|path"); loads on first use. */
export function useMetaAll(active: boolean): Map<string, SMeta> {
  useSyncExternalStore(
    (f) => {
      metaSubs.add(f);
      return () => metaSubs.delete(f);
    },
    () => metaVersion,
  );
  useEffect(() => {
    if (active) loadMetas();
  }, [active]);
  return metas;
}

/* ---------- File index ---------- */

/** [source index, path, dir (0/1), size, mod] */
export type FileRow = [number, string, number, number, number];

export interface FileIndex {
  version: number;
  sources: string[];
  rows: FileRow[];
  crawling: boolean;
}

let files: FileIndex | null = null;
let filesVersion = 0;
let filesBusy = false;
let filesStale = true;
let lastFetch = 0;
let fileListen = false;
let activeCount = 0;
const fileSubs = new Set<() => void>();
const emitFiles = () => {
  filesVersion++;
  fileSubs.forEach((f) => f());
};

function fetchFiles() {
  if (filesBusy || !isMyGoDesktop()) return;
  filesBusy = true;
  filesStale = false;
  lastFetch = Date.now();
  void call<FileIndex & { unchanged?: boolean }>('SearchFileIndex', files?.version ?? 0)
    .then((r) => {
      if (!r) return;
      if (r.unchanged && files) {
        if (files.crawling !== r.crawling) {
          files = { ...files, crawling: r.crawling };
          emitFiles();
        }
        return;
      }
      files = { version: r.version, sources: r.sources ?? [], rows: (r.rows ?? []) as FileRow[], crawling: r.crawling };
      emitFiles();
    })
    .catch(() => {
      filesStale = true;
    })
    .finally(() => {
      filesBusy = false;
    });
}

let staleTimer = 0;
function onStale() {
  filesStale = true;
  if (!activeCount) return;
  // While the search is open, changes come in at most every few seconds.
  window.clearTimeout(staleTimer);
  staleTimer = window.setTimeout(fetchFiles, Math.max(0, 4000 - (Date.now() - lastFetch)));
}

/** Starts the file index early (the first call also starts Go's crawl). */
export function primeFileIndex() {
  if (!fileListen && isMyGoDesktop()) {
    fileListen = true;
    onDesktopEvent<number>('myplayergo:search-index', onStale);
  }
  if (filesStale) fetchFiles();
}

/** The file index; refreshed while some search UI is active. */
export function useFileIndex(active: boolean): FileIndex | null {
  useSyncExternalStore(
    (f) => {
      fileSubs.add(f);
      return () => fileSubs.delete(f);
    },
    () => filesVersion,
  );
  useEffect(() => {
    if (!active) return;
    activeCount++;
    primeFileIndex();
    return () => {
      activeCount--;
    };
  }, [active]);
  return files;
}

/** A playable item for an indexed file (its folder is listed again). */
export function resolveFile(src: string, path: string): Promise<MediaItem> {
  return call<MediaItem>('SearchResolveFile', src, path);
}

export function recrawlFiles(): Promise<void> {
  return call<void>('SearchRecrawl');
}

/* ---------- Preferences ---------- */

export interface SearchPrefs {
  recent: string[];
  scope: Scope;
}

const PREFS_KEY = 'mpg.search.prefs';

export async function loadPrefs(): Promise<SearchPrefs> {
  const fallback: SearchPrefs = { recent: [], scope: 'all' };
  try {
    const p = isMyGoDesktop() ? await call<SearchPrefs>('SearchPrefs') : (JSON.parse(localStorage.getItem(PREFS_KEY) || 'null') as SearchPrefs | null);
    if (!p) return fallback;
    return { recent: Array.isArray(p.recent) ? p.recent.filter((x) => typeof x === 'string') : [], scope: SCOPES.includes(p.scope) ? p.scope : 'all' };
  } catch {
    return fallback;
  }
}

export function savePrefs(p: SearchPrefs) {
  if (isMyGoDesktop()) void call<void>('SearchSavePrefs', p).catch(() => {});
  else localStorage.setItem(PREFS_KEY, JSON.stringify(p));
}
