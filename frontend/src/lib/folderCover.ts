import { useCallback, useEffect, useRef, useSyncExternalStore } from 'react';
import { desktopBridge, isMyGoDesktop } from './bridge';
import { INITIAL_MEDIA } from '../data/mockData';
import type { DirEntry, FolderCover } from '../types/app';

/*
 * What the folders of a share show for themselves in the browser: the
 * poster in them and the one film they hold. Each is a look into the
 * folder, so only those on screen are asked for, a few at a time, and one
 * scrolled past before its turn is dropped. Kept for the session.
 */

/** The browser's place: a server or a local shortcut. */
export interface FolderSource {
  kind: 'server' | 'shortcut';
  id: string;
}

interface Known {
  cover: FolderCover;
  at: number;
}

const PARALLEL = 4;
const FRESH_MS = 10 * 60_000;
const RETRY_MS = 30_000;
const EMPTY: FolderCover = {};

const known = new Map<string, Known>();
const queue: { key: string; src: FolderSource; path: string; fresh: boolean }[] = [];
const running = new Set<string>();
const listeners = new Set<() => void>();
/** Bumped by a refresh: what was read before it is read again. */
let refreshedAt = 0;

const keyOf = (src: FolderSource, path: string) => `${src.kind}:${src.id}:${path}`;

function subscribe(f: () => void) {
  listeners.add(f);
  return () => {
    listeners.delete(f);
  };
}

function emit() {
  listeners.forEach((f) => f());
}

/** Browser preview (?covers=1): every other folder's film from the mock library. */
function previewCover(path: string): FolderCover {
  if (!new URLSearchParams(window.location.search).has('covers')) return EMPTY;
  const name = path.split('/').pop() ?? '';
  const film = INITIAL_MEDIA.find((m) => name.startsWith(m.title));
  return film ? { film } : EMPTY;
}

function pump() {
  while (running.size < PARALLEL && queue.length) {
    const q = queue.shift()!;
    running.add(q.key);
    const read = isMyGoDesktop() ? desktopBridge.folderCover(q.src.kind, q.src.id, q.path, q.fresh) : Promise.resolve(previewCover(q.path));
    const startedAt = Date.now();
    read
      .then((cover) => known.set(q.key, { cover: cover ?? EMPTY, at: startedAt }))
      // Unreadable for now: what was known stays, and it is asked again soon.
      .catch(() => known.set(q.key, { cover: known.get(q.key)?.cover ?? EMPTY, at: startedAt - FRESH_MS + RETRY_MS }))
      .finally(() => {
        running.delete(q.key);
        emit();
        pump();
      });
  }
}

function ask(src: FolderSource, path: string) {
  const key = keyOf(src, path);
  const k = known.get(key);
  if (k && k.at >= refreshedAt && Date.now() - k.at < FRESH_MS) return;
  if (running.has(key) || queue.some((q) => q.key === key)) return;
  queue.push({ key, src, path, fresh: refreshedAt > 0 && (!k || k.at < refreshedAt) });
  pump();
}

function drop(src: FolderSource, path: string) {
  const i = queue.findIndex((q) => q.key === keyOf(src, path));
  if (i >= 0) queue.splice(i, 1);
}

/** 刷新: the covers on screen are read from the disk again (shown as they were meanwhile). */
export function refreshCovers() {
  refreshedAt = Date.now();
  emit();
}

/** Forgets every cover (the picture cache was cleared). */
export function forgetCovers() {
  known.clear();
  emit();
}

/** A folder's cover (undefined until known), asked for once the element
 * the returned ref is on comes near the screen. src null: never. */
export function useFolderCover<T extends HTMLElement>(src: FolderSource | null, path: string): [React.RefObject<T | null>, FolderCover | undefined] {
  const ref = useRef<T | null>(null);
  const kind = src?.kind;
  const id = src?.id;
  const cover = useSyncExternalStore(subscribe, () => (kind && id ? known.get(keyOf({ kind, id }, path))?.cover : undefined));
  const refreshed = useSyncExternalStore(subscribe, () => refreshedAt);
  useEffect(() => {
    const el = ref.current;
    if (!el || !kind || !id) return;
    const s = { kind, id };
    const root = el.closest('[data-main-scroll], .scroll-area');
    const io = new IntersectionObserver((es) => (es.some((e) => e.isIntersecting) ? ask(s, path) : drop(s, path)), { root, rootMargin: '300px' });
    io.observe(el);
    return () => {
      io.disconnect();
      drop(s, path);
    };
  }, [kind, id, path, refreshed]);
  return [ref, cover];
}

/** How many folders are looked into to tell what a place holds. */
const SAMPLE = 12;

/**
 * Whether a place keeps its films (or shows) in folders of their own: at
 * least half of its first folders have a cover. It is then a poster wall.
 * undefined while not known yet.
 */
export function useCoverWall(src: FolderSource | null, entries: DirEntry[] | undefined): boolean | undefined {
  const kind = src?.kind;
  const id = src?.id;
  const verdict = useCallback(() => {
    if (!kind || !id || !entries) return undefined;
    const sample = entries.filter((e) => e.kind === 'folder').slice(0, SAMPLE);
    if (!sample.length) return false;
    const need = Math.ceil(sample.length / 2);
    let hits = 0;
    let misses = 0;
    for (const e of sample) {
      const c = known.get(keyOf({ kind, id }, e.path))?.cover;
      if (!c) continue;
      if (c.posterUrl || c.film || c.show) hits++;
      else misses++;
    }
    if (hits >= need) return true;
    return misses > sample.length - need ? false : undefined;
  }, [kind, id, entries]);
  const refreshed = useSyncExternalStore(subscribe, () => refreshedAt);
  useEffect(() => {
    if (!kind || !id || !entries) return;
    const paths = entries.filter((e) => e.kind === 'folder').slice(0, SAMPLE).map((e) => e.path);
    paths.forEach((p) => ask({ kind, id }, p));
    return () => paths.forEach((p) => drop({ kind, id }, p));
  }, [kind, id, entries, refreshed]);
  return useSyncExternalStore(subscribe, verdict);
}
