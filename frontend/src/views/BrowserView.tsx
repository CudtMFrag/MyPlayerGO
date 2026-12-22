import React, { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useApp } from '../context/AppStore';
import { desktopBridge, errorMessage } from '../lib/bridge';
import { driveKind, inSentence } from '../lib/drives';
import { formatBytes, mockListDirectory, relativeTime, dateTime, serverType } from '../lib/servers';
import { ServerLogo } from '../components/ServerLogo';
import { Button, EmptyState, IconButton, Segmented } from '../components/ui/Primitives';
import { Glyph, Icon, type IconName } from '../components/icons/Icon';
import { MediaRow, PosterCard, WideCard } from '../components/MediaCard';
import { useContextMenu, type MenuEntry } from '../components/ui/ContextMenu';
import { useItemMenus } from '../components/menus';
import { MediaDetail } from '../components/MediaDetail';
import { groupEpisodes, LocalSeriesPage, SeriesCard, SeriesRow } from '../components/LocalSeries';
import { useMetaList } from '../lib/meta';
import { closeLocalDetail, useLocalDetail } from '../lib/detail';
import { registerFolderItems } from '../lib/queue';
import { refreshCovers, useCoverWall, useFolderCover, type FolderSource } from '../lib/folderCover';
import { WallFolder } from '../components/FolderWall';
import { FolderShowPage } from '../components/FolderShow';
import { getLocale, t, useT, type MessageKey } from '../i18n';
import type { DirEntry, DirListing, MediaItem, MetaView, MountServer } from '../types/app';

type SortKey = 'name' | 'date' | 'size';
type SortDir = 'asc' | 'desc';
export type ViewMode = 'poster' | 'icon' | 'list';

const SORT_KEY: Record<SortKey, MessageKey> = { name: 'browser.sort.name', date: 'browser.sort.date', size: 'browser.sort.size' };
const DEFAULT_DIR: Record<SortKey, SortDir> = { name: 'asc', date: 'desc', size: 'desc' };

const KIND_ICON: Record<string, IconName> = {
  folder: 'folder',
  share: 'hard-drive',
  library: 'film',
  series: 'tv',
  season: 'layers',
};

function loadView(): ViewMode {
  const q = new URLSearchParams(window.location.search).get('view');
  const v = q || localStorage.getItem('mpg.browser.view');
  if (v === 'list' || v === 'icon' || v === 'poster') return v;
  return 'poster';
}

/** The sort of each folder is remembered; new folders take the last used. */
function loadSort(key: string): { key: SortKey; dir: SortDir } {
  try {
    const raw = localStorage.getItem(`mpg.sort.${key}`) ?? localStorage.getItem('mpg.sort.last');
    if (raw) {
      const s = JSON.parse(raw);
      if (s && SORT_KEY[s.key as SortKey] && (s.dir === 'asc' || s.dir === 'desc')) return s;
    }
  } catch {
    // ignore
  }
  return { key: 'name', dir: 'asc' };
}

function saveSort(key: string, s: { key: SortKey; dir: SortDir }) {
  const raw = JSON.stringify(s);
  localStorage.setItem(`mpg.sort.${key}`, raw);
  localStorage.setItem('mpg.sort.last', raw);
}

/* ---------- Listings kept between visits ---------- */

// Folders already opened show at once, also after leaving the page, while a
// fresh listing loads behind them (key: kind, target and path).
const LISTING_CACHE_MAX = 300;
// A listing quicker than this shows without a skeleton before it.
const SKELETON_DELAY = 250;
const listingCache = new Map<string, DirListing>();

function cacheListing(key: string, l: DirListing) {
  listingCache.delete(key);
  listingCache.set(key, l);
  while (listingCache.size > LISTING_CACHE_MAX) listingCache.delete(listingCache.keys().next().value as string);
}

/** What a listing shows, to tell a fresh one that changes nothing from one that does. */
function listingSig(l: DirListing): string {
  const head = `${l.title}\n${l.crumbs.map((c) => `${c.name}|${c.path}`).join('/')}`;
  return `${head}\n${l.entries.map((e) => `${e.name}|${e.kind}|${e.path}|${e.size}|${e.modTime}|${e.posterUrl ?? ''}|${e.year ?? ''}|${e.childCount ?? ''}|${e.media ? JSON.stringify(e.media) : ''}`).join('\n')}`;
}

// How many folders and videos each folder had last time, so its skeleton
// has its shape (localStorage, the most recent few hundred).
const SHAPES_KEY = 'mpg.browser.shapes';
const SHAPES_MAX = 400;
type Shape = [folders: number, files: number, wall?: 1];

function loadShapes(): Record<string, Shape> {
  try {
    const v = JSON.parse(localStorage.getItem(SHAPES_KEY) || '{}');
    return v && typeof v === 'object' ? v : {};
  } catch {
    return {};
  }
}

function saveShape(key: string, shape: Shape) {
  const all = loadShapes();
  const prev = all[key];
  if (prev && prev[0] === shape[0] && prev[1] === shape[1] && prev[2] === shape[2]) return;
  delete all[key];
  all[key] = shape;
  const keys = Object.keys(all);
  for (let i = 0; i < keys.length - SHAPES_MAX; i++) delete all[keys[i]];
  try {
    localStorage.setItem(SHAPES_KEY, JSON.stringify(all));
  } catch {
    // full: skeletons fall back to the view's default
  }
}

/** A loading folder, laid out as it will be: its last known counts in the current view. */
const BrowseSkeleton: React.FC<{ view: ViewMode; shape?: Shape }> = ({ view, shape }) => {
  // Folders shown as posters are laid out like the films after them.
  const wall = Boolean(shape?.[2]) && view === 'poster';
  const folders = shape ? (wall ? 0 : Math.min(shape[0], 8)) : 4;
  const files = shape ? Math.min(shape[1] + (wall ? shape[0] : 0), 12) : view === 'list' ? 6 : 8;
  if (view === 'list') {
    return (
      <div className="browse-skel card p-1.5">
        {Array.from({ length: Math.max(1, Math.min(folders + files, 12)) }).map((_, i) => (
          <div key={i} className="flex h-[56px] items-center gap-3.5 px-2.5">
            <div className="skeleton h-[34px] w-[30px] shrink-0 rounded-[6px]" />
            <div className="skeleton h-[12px] rounded-full" style={{ width: `${34 + ((i * 23) % 37)}%` }} />
          </div>
        ))}
      </div>
    );
  }
  return (
    <div className="browse-skel space-y-6">
      {folders > 0 && (
        <div className="grid gap-2.5" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))' }}>
          {Array.from({ length: folders }).map((_, i) => (
            <div key={i} className="skeleton h-[64px] rounded-[14px]" />
          ))}
        </div>
      )}
      {files > 0 &&
        (view === 'poster' ? (
          <div className="grid gap-x-4 gap-y-6" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(150px, 1fr))' }}>
            {Array.from({ length: files }).map((_, i) => (
              <div key={i} className="skeleton aspect-[2/3] rounded-[var(--radius-card)]" />
            ))}
          </div>
        ) : (
          <div className="grid gap-x-4 gap-y-5" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(250px, 1fr))' }}>
            {Array.from({ length: files }).map((_, i) => (
              <div key={i} className="skeleton aspect-video rounded-[var(--radius-card)]" />
            ))}
          </div>
        ))}
    </div>
  );
};

/* ---------- Folder presentations ---------- */

const FolderTile: React.FC<{ entry: DirEntry; index: number; src: FolderSource | null; onOpen: () => void; onContextMenu: (e: React.MouseEvent) => void }> = ({ entry, index, src, onOpen, onContextMenu }) => {
  const tr = useT();
  const [ref, cover] = useFolderCover<HTMLButtonElement>(entry.kind === 'folder' ? src : null, entry.path);
  const poster = entry.posterUrl || cover?.posterUrl;
  return (
    <button
      ref={ref}
      type="button"
      onClick={onOpen}
      onContextMenu={onContextMenu}
      data-kubai-trigger
      className="folder-tile anim-item group flex h-[64px] items-center gap-3 rounded-[14px] px-3 text-left"
      style={{ '--i': index } as React.CSSProperties}
    >
      {poster ? (
        <img src={poster} alt="" className="h-10 w-10 shrink-0 rounded-[10px] object-cover" draggable={false} />
      ) : (
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-[10px]" style={{ background: 'var(--accent-soft)', color: 'var(--accent-ink)' }}>
          <Icon name={KIND_ICON[entry.kind] ?? 'folder'} level="nav" size={20} />
        </span>
      )}
      <span className="min-w-0 flex-1">
        <span className="t-base block truncate font-medium">{entry.name}</span>
        <span className="t-xs t-num block truncate" style={{ color: 'var(--ink-3)' }}>
          {entry.childCount ? tr('browser.itemsCount', { count: entry.childCount }) : entry.kind === 'share' ? tr('common.share') : entry.kind === 'library' ? tr('common.library') : relativeTime(entry.modTime) || tr('common.folder')}
        </span>
      </span>
      <span className="opacity-0 transition-opacity duration-200 group-hover:opacity-100" style={{ color: 'var(--ink-3)' }}>
        <Glyph name="chevron-right" size={15} />
      </span>
    </button>
  );
};

/** A folder with artwork (a series, a season, a library): a poster. */
const FolderPoster: React.FC<{ entry: DirEntry; index: number; onOpen: () => void; onContextMenu: (e: React.MouseEvent) => void }> = ({ entry, index, onOpen, onContextMenu }) => {
  const tr = useT();
  return (
    <div className="media-card anim-item group" style={{ '--i': index } as React.CSSProperties} onContextMenu={onContextMenu}>
      <div role="button" tabIndex={0} onClick={onOpen} onKeyDown={(e) => e.key === 'Enter' && onOpen()} className="media-frame relative aspect-[2/3] w-full overflow-hidden">
        <img src={entry.posterUrl} alt="" draggable={false} loading="lazy" className="media-art h-full w-full object-cover" />
        <div className="media-scrim pointer-events-none absolute inset-0" />
        {entry.childCount ? (
          <span className="absolute top-2 right-2 inline-flex h-[20px] min-w-[20px] items-center justify-center rounded-full px-1.5 text-[11px] font-bold text-white" style={{ background: 'rgba(12,13,16,0.6)' }}>
            {entry.childCount}
          </span>
        ) : null}
      </div>
      <div className="mt-2.5 px-0.5">
        <div className="t-base truncate font-medium">{entry.name}</div>
        <div className="t-xs t-num mt-0.5 truncate" style={{ color: 'var(--ink-3)' }}>
          {[entry.year || null, entry.kind === 'series' ? tr('common.series') : entry.kind === 'season' ? tr('common.season') : null].filter(Boolean).join(' ') || ' '}
        </div>
      </div>
    </div>
  );
};

/** A library with its banner (Jellyfin/Emby views are 16:9). */
const LibraryCard: React.FC<{ entry: DirEntry; index: number; onOpen: () => void; onContextMenu: (e: React.MouseEvent) => void }> = ({ entry, index, onOpen, onContextMenu }) => (
  <div className="media-card anim-item group" style={{ '--i': index } as React.CSSProperties} onContextMenu={onContextMenu}>
    <div role="button" tabIndex={0} onClick={onOpen} onKeyDown={(e) => e.key === 'Enter' && onOpen()} className="media-frame relative aspect-video w-full overflow-hidden">
      <img src={entry.posterUrl} alt={entry.name} draggable={false} loading="lazy" className="media-art h-full w-full object-cover" />
    </div>
  </div>
);

const FolderRow: React.FC<{ entry: DirEntry; index: number; src: FolderSource | null; onOpen: () => void; onContextMenu: (e: React.MouseEvent) => void }> = ({ entry, index, src, onOpen, onContextMenu }) => {
  const tr = useT();
  const [ref, cover] = useFolderCover<HTMLDivElement>(entry.kind === 'folder' ? src : null, entry.path);
  const poster = entry.posterUrl || cover?.posterUrl;
  return (
    <div
      ref={ref}
      role="button"
      tabIndex={0}
      onClick={onOpen}
      onKeyDown={(e) => e.key === 'Enter' && onOpen()}
      onContextMenu={onContextMenu}
      className="anim-item ease-ui group flex h-[52px] items-center gap-3.5 rounded-[12px] px-2.5 hover:bg-[var(--row-hover)]"
      style={{ '--i': index } as React.CSSProperties}
    >
      <span className="flex h-[34px] w-[30px] shrink-0 items-center justify-center" style={{ color: 'var(--accent-ink)' }}>
        {poster ? <img src={poster} alt="" className="h-[34px] w-[24px] rounded-[4px] object-cover" draggable={false} /> : <Icon name={KIND_ICON[entry.kind] ?? 'folder'} level="nav" size={20} />}
      </span>
      <span className="t-base min-w-0 flex-1 truncate font-medium">{entry.name}</span>
      <span className="t-xs t-num min-w-[110px] shrink-0 whitespace-nowrap text-right" style={{ color: 'var(--ink-3)' }}>
        {entry.childCount ? tr('browser.itemsCount', { count: entry.childCount }) : dateTime(entry.modTime)}
      </span>
      <span className="w-8 shrink-0 text-center opacity-0 transition-opacity group-hover:opacity-100" style={{ color: 'var(--ink-3)' }}>
        <Glyph name="chevron-right" size={15} />
      </span>
    </div>
  );
};

/* ---------- Sort control ---------- */

/** The field (menu) and the direction (a flip) in one pill. */
const SortControl: React.FC<{ value: { key: SortKey; dir: SortDir }; onChange: (v: { key: SortKey; dir: SortDir }) => void }> = ({ value, onChange }) => {
  const tr = useT();
  const menu = useContextMenu();
  return (
    <div className="sort-pill app-no-drag flex h-[30px] items-center rounded-full" style={{ background: 'var(--ctl-base)' }}>
      <button
        type="button"
        data-tip={tr('browser.sortMode')}
        data-tip-side="bottom"
        className="sort-field ease-ui flex h-full items-center gap-1.5 rounded-l-full pr-1.5 pl-3 text-[12px] font-medium"
        onClick={(e) =>
          menu.openAt(
            e.currentTarget,
            (['name', 'date', 'size'] as SortKey[]).map((k) => ({
              label: tr(SORT_KEY[k]),
              checked: value.key === k,
              onSelect: () => onChange({ key: k, dir: k === value.key ? value.dir : DEFAULT_DIR[k] }),
            })),
          )
        }
      >
        <Icon name="sort" size={14} still />
        {tr(SORT_KEY[value.key])}
        <Glyph name="chevron-down" size={11} />
      </button>
      <span className="h-3.5 w-px" style={{ background: 'var(--line-strong)' }} />
      <button
        type="button"
        data-tip={value.dir === 'asc' ? tr('browser.sortAscTip') : tr('browser.sortDescTip')}
        data-tip-side="bottom"
        aria-label={value.dir === 'asc' ? tr('browser.sortAsc') : tr('browser.sortDesc')}
        className="sort-dir ease-ui flex h-full w-8 items-center justify-center rounded-r-full"
        onClick={() => onChange({ key: value.key, dir: value.dir === 'asc' ? 'desc' : 'asc' })}
      >
        <span className="flex transition-transform duration-300" style={{ transform: value.dir === 'asc' ? 'none' : 'rotate(180deg)', transitionTimingFunction: 'var(--ease-spring)' }}>
          <Glyph name="arrow-up" size={14} strokeWidth={1.9} />
        </span>
      </button>
    </div>
  );
};

/* ---------- Breadcrumbs ---------- */

/**
 * The path, always on one line: when it does not fit, the middle folders
 * fold into a "…" button (a menu of them), keeping the root and as many of
 * the nearest folders as fit; the current folder is cut only as a last resort.
 */
const Breadcrumbs: React.FC<{
  crumbs: { name: string; path: string }[];
  rootIcon: React.ReactNode;
  onGo: (p: string) => void;
  busy?: boolean;
}> = ({ crumbs, rootIcon, onGo, busy }) => {
  const tr = useT();
  const menu = useContextMenu();
  const navRef = useRef<HTMLDivElement | null>(null);
  const measureRef = useRef<HTMLDivElement | null>(null);
  const [hidden, setHidden] = useState<{ from: number; to: number; root: boolean }>({ from: 0, to: 0, root: true });

  const layout = useCallback(() => {
    const nav = navRef.current;
    const meas = measureRef.current;
    if (!nav || !meas) return;
    const widths = Array.from(meas.children).map((el) => (el as HTMLElement).offsetWidth);
    const n = crumbs.length;
    const SEP = 19;
    const ELL = 34 + SEP;
    const avail = nav.clientWidth - (busy ? 24 : 0);
    const total = widths.reduce((a, b) => a + b, 0) + SEP * Math.max(0, n - 1);
    if (total <= avail || n <= 2) {
      setHidden({ from: 0, to: 0, root: true });
      return;
    }
    // Root + "…" + the current folder, then nearer folders while they fit.
    let used = widths[0] + ELL + widths[n - 1];
    let first = n - 1;
    for (let i = n - 2; i >= 1; i--) {
      if (used + widths[i] + SEP > avail) break;
      used += widths[i] + SEP;
      first = i;
    }
    if (used > avail) {
      // Not even that: drop the root too.
      setHidden({ from: 0, to: n - 1, root: false });
      return;
    }
    setHidden({ from: 1, to: first, root: true });
  }, [crumbs, busy]);

  useLayoutEffect(layout, [layout]);
  useEffect(() => {
    const nav = navRef.current;
    if (!nav) return;
    const ro = new ResizeObserver(layout);
    ro.observe(nav);
    return () => ro.disconnect();
  }, [layout]);

  const crumbButton = (c: { name: string; path: string }, i: number, measure = false) => {
    const last = i === crumbs.length - 1;
    return (
      <button
        key={c.path}
        type="button"
        disabled={last || measure}
        tabIndex={measure ? -1 : undefined}
        onClick={() => onGo(c.path)}
        className={`ease-ui t-base flex h-8 min-w-0 shrink-0 items-center gap-1.5 rounded-full px-2.5 ${last ? 'font-semibold' : 'hover:bg-[var(--row-hover)]'}`}
        style={{ color: last ? 'var(--ink-1)' : 'var(--ink-2)', maxWidth: last ? 360 : 220, flexShrink: last && !measure ? 1 : 0 }}
      >
        {i === 0 && rootIcon}
        <span className="truncate">{c.name}</span>
      </button>
    );
  };
  const sep = (k: string) => (
    <span key={k} className="flex w-[19px] shrink-0 justify-center" style={{ color: 'var(--ink-4)' }}>
      <Glyph name="chevron-right" size={13} />
    </span>
  );

  const items: React.ReactNode[] = [];
  const folded = hidden.to > hidden.from;
  crumbs.forEach((c, i) => {
    if (folded && i >= hidden.from && i < hidden.to) {
      if (i === hidden.from) {
        if (items.length) items.push(sep(`s-${i}`));
        const list = crumbs.slice(hidden.from, hidden.to);
        items.push(
          <button
            key="ellipsis"
            type="button"
            data-tip={tr('browser.moreParents')}
            data-tip-side="bottom"
            className="ease-ui flex h-8 w-[34px] shrink-0 items-center justify-center rounded-full hover:bg-[var(--row-hover)]"
            style={{ color: 'var(--ink-2)' }}
            onClick={(e) => menu.openAt(e.currentTarget, list.map((x, k) => ({ label: x.name, icon: k === 0 && hidden.from === 0 ? undefined : 'folder', onSelect: () => onGo(x.path) })))}
          >
            <Glyph name="more" size={16} />
          </button>,
        );
      }
      return;
    }
    if (items.length) items.push(sep(`s-${i}`));
    items.push(crumbButton(c, i));
  });

  return (
    <nav ref={navRef} className="relative flex min-w-0 flex-1 items-center overflow-hidden" aria-label={tr('browser.pathAria')}>
      {items}
      {busy && <span className="spinner ml-2 shrink-0" style={{ width: 13, height: 13, color: 'var(--ink-3)' }} />}
      <div ref={measureRef} aria-hidden="true" className="pointer-events-none absolute top-0 left-0 flex opacity-0" style={{ visibility: 'hidden' }}>
        {crumbs.map((c, i) => crumbButton(c, i, true))}
      </div>
    </nav>
  );
};

/* ---------- The browser ---------- */

export const BrowserView: React.FC<{ kind: 'server' | 'shortcut'; targetId: string; initialPath?: string; onEditServer: (s: MountServer) => void }> = ({ kind, targetId, initialPath = '/', onEditServer }) => {
  const tr = useT();
  const { servers, shortcuts, listDirectory, isDesktop, media, removeShortcut, toggleHomeFolder, isHomeFolder, togglePin, isPinned, settings, updateSettings } = useApp();
  const menu = useContextMenu();
  const menus = useItemMenus();
  const server = kind === 'server' ? servers.find((s) => s.id === targetId) : undefined;
  const shortcut = kind === 'shortcut' ? shortcuts.find((s) => s.id === targetId) : undefined;

  const [path, setPath] = useState(initialPath);
  const [listing, setListing] = useState<DirListing | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [dir, setDir] = useState<'forward' | 'back'>('forward');
  const [view, setView] = useState<ViewMode>(loadView);
  // shownPath is the folder whose listing is on screen. Going into a folder
  // keeps the current one up (dimmed) until the new listing arrives, so the
  // page never animates in the old folder's content under the new path.
  const [shownPath, setShownPath] = useState<string | null>(null);
  const sortKey = `${kind}:${targetId}:${shownPath ?? path}`;
  // The folder's own order from its first frame (read in an effect, a
  // folder drew once in the last one's order and then reordered).
  const [sortState, setSortState] = useState(() => ({ at: sortKey, v: loadSort(sortKey) }));
  const sort = sortState.at === sortKey ? sortState.v : loadSort(sortKey);
  const setSort = (s: { key: SortKey; dir: SortDir }) => {
    setSortState({ at: sortKey, v: s });
    saveSort(sortKey, s);
  };
  const [detail, setDetail] = useState<MediaItem | null>(null);
  const [limit, setLimit] = useState(120);
  const sentinel = useRef<HTMLDivElement | null>(null);
  useEffect(() => setLimit(120), [path]);
  useEffect(() => {
    const el = sentinel.current;
    if (!el) return;
    const io = new IntersectionObserver(
      (es) => {
        if (es.some((e) => e.isIntersecting)) setLimit((l) => l + 120);
      },
      { rootMargin: '600px' },
    );
    io.observe(el);
    return () => io.disconnect();
  });
  const reqSeq = useRef(0);
  const mediaRef = useRef(media);
  mediaRef.current = media;
  const shortcutName = shortcut?.name;

  const load = useCallback(
    async (p: string, force = false) => {
      const seq = ++reqSeq.current;
      const ck = `${kind}:${targetId}:${p}`;
      const cached = listingCache.get(ck);
      if (cached && !force) {
        setListing(cached);
        setShownPath(p);
        setLoading(false);
      } else {
        setLoading(true);
      }
      setError(null);
      try {
        let l: DirListing;
        if (kind === 'server') l = await listDirectory(targetId, p);
        else if (isDesktop) l = await desktopBridge.listLocalDirectory(targetId, p);
        else l = await mockListDirectory({ id: targetId, name: shortcutName ?? t('common.folder') } as MountServer, p, mediaRef.current);
        if (seq !== reqSeq.current) return;
        cacheListing(ck, l);
        // The same as what is on screen: nothing redraws.
        if (!(cached && listingSig(cached) === listingSig(l))) setListing(l);
        setShownPath(p);
      } catch (err) {
        if (seq !== reqSeq.current) return;
        if (!cached) setListing(null);
        setShownPath(p);
        setError(errorMessage(err));
      } finally {
        if (seq === reqSeq.current) setLoading(false);
      }
    },
    [kind, targetId, listDirectory, isDesktop, shortcutName],
  );

  useEffect(() => {
    void load(path);
  }, [path, load]);
  // A drive was signed in to: what couldn't be opened is asked for again.
  const waiting = Boolean(server?.needsLogin);
  const waited = useRef(waiting);
  useEffect(() => {
    if (waited.current && !waiting && error) void load(path, true);
    waited.current = waiting;
  }, [waiting, error, path, load]);
  const refresh = () => {
    refreshCovers();
    void load(path, true);
  };
  const [slow, setSlow] = useState(false);
  useEffect(() => {
    if (!(loading && shownPath !== null && shownPath !== path)) {
      setSlow(false);
      return;
    }
    const t = window.setTimeout(() => setSlow(true), SKELETON_DELAY);
    return () => window.clearTimeout(t);
  }, [loading, shownPath, path]);
  // The first listing of the page: its skeleton waits too, so a quick one
  // comes in without a skeleton flashing before it.
  const [firstSlow, setFirstSlow] = useState(false);
  useEffect(() => {
    if (!(loading && !listing)) {
      setFirstSlow(false);
      return;
    }
    const t = window.setTimeout(() => setFirstSlow(true), SKELETON_DELAY);
    return () => window.clearTimeout(t);
  }, [loading, listing]);

  // A series of episodes in this folder, open as its own page (by key, so
  // it follows later matches; it closes when the group is gone).
  const [seriesKey, setSeriesKey] = useState<string | null>(null);
  const seriesScroll = useRef(0);
  const mainScroll = () => document.querySelector<HTMLElement>('[data-main-scroll]');
  const openSeries = (key: string) => {
    seriesScroll.current = mainScroll()?.scrollTop ?? 0;
    setSeriesKey(key);
    mainScroll()?.scrollTo({ top: 0 });
  };
  const closeSeries = useCallback(() => setSeriesKey(null), []);
  // A show's folder open as one page of every season.
  const [folderShow, setFolderShow] = useState<{ path: string; name: string; posterUrl?: string } | null>(null);
  const openFolderShow = (f: DirEntry, posterUrl?: string) => {
    seriesScroll.current = mainScroll()?.scrollTop ?? 0;
    setFolderShow({ path: f.path, name: f.name, posterUrl });
    mainScroll()?.scrollTo({ top: 0 });
  };
  const closeFolderShow = useCallback(() => setFolderShow(null), []);
  useLayoutEffect(() => {
    if (seriesKey === null && folderShow === null && seriesScroll.current) {
      mainScroll()?.scrollTo({ top: seriesScroll.current });
      seriesScroll.current = 0;
    }
  }, [seriesKey, folderShow]);
  const localDetail = useLocalDetail();
  const [barSlot, setBarSlot] = useState<HTMLElement | null>(null);
  useEffect(() => setBarSlot(document.getElementById('chrome-sub')), []);
  const barRef = useRef<HTMLDivElement | null>(null);
  const bodyAnim = useRef<{ key: string; dir: 'forward' | 'back' }>({ key: '', dir: 'forward' });

  const go = useCallback((p: string) => {
    setDetail(null);
    setSeriesKey(null);
    setFolderShow(null);
    setPath((cur) => {
      setDir(p.length >= cur.length && p.startsWith(cur === '/' ? '/' : cur) ? 'forward' : 'back');
      return p;
    });
  }, []);

  const up = useCallback(() => {
    if (detail) {
      setDetail(null);
      return;
    }
    if (seriesKey) {
      setSeriesKey(null);
      return;
    }
    if (folderShow) {
      setFolderShow(null);
      return;
    }
    if (path === '/') return;
    go(path.replace(/\/[^/]+\/?$/, '') || '/');
  }, [path, go, detail, seriesKey, folderShow]);

  // Mouse back button, Backspace and Alt+← go up a level. A file's detail
  // page open over the folder (it handles Backspace itself) closes first.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement;
      if (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA') return;
      if (localDetail) return;
      if (e.key === 'Backspace' || (e.altKey && e.key === 'ArrowLeft')) {
        e.preventDefault();
        up();
      }
    };
    const onMouse = (e: MouseEvent) => {
      if (e.button === 3) {
        e.preventDefault();
        if (localDetail) closeLocalDetail();
        else up();
      }
    };
    window.addEventListener('keydown', onKey);
    window.addEventListener('mouseup', onMouse);
    return () => {
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('mouseup', onMouse);
    };
  }, [up, localDetail]);

  const isMediaServer = server?.protocol === 'Emby' || server?.protocol === 'Jellyfin' || server?.protocol === 'Plex';

  // Folders of films (or shows) with covers of their own make a poster
  // wall; the place remembers it, so next time it comes up as one at once.
  const coverSrc = useMemo<FolderSource | null>(() => (isMediaServer || (kind === 'server' && !server) ? null : { kind, id: targetId }), [isMediaServer, kind, server, targetId]);
  const wallSeen = useCoverWall(coverSrc, listing?.entries);
  const wallBefore = useMemo(() => Boolean(loadShapes()[`${kind}:${targetId}:${shownPath ?? path}`]?.[2]), [kind, targetId, shownPath, path]);
  const wall = wallSeen ?? wallBefore;

  // Remember this folder's shape for its skeleton next time.
  const shapeOf = listing && shownPath !== null && !loading ? `${kind}:${targetId}:${shownPath}` : '';
  const { folders, files } = useMemo(() => {
    const entries = listing?.entries ?? [];
    const sign = sort.dir === 'asc' ? 1 : -1;
    const cmp = (a: DirEntry, b: DirEntry) => {
      let r = 0;
      if (sort.key === 'date') r = (a.modTime || 0) - (b.modTime || 0);
      else if (sort.key === 'size') r = (a.size || 0) - (b.size || 0);
      if (r === 0) r = a.name.localeCompare(b.name, getLocale(), { numeric: true });
      return r * sign;
    };
    const isFolder = (e: DirEntry) => !e.media;
    return { folders: entries.filter(isFolder).sort(cmp), files: entries.filter((e) => !isFolder(e)).sort(cmp) };
  }, [listing, sort]);
  useEffect(() => {
    if (shapeOf) saveShape(shapeOf, wall ? [folders.length, files.length, 1] : [folders.length, files.length]);
  }, [shapeOf, folders.length, files.length, wall]);

  // Episodes of one series here collapse into one card on the poster and
  // icon walls (the list keeps every file). Matches are asked for the files
  // on screen, as their cards would.
  const shownMedia = useMemo(() => files.slice(0, limit).map((f) => f.media!), [files, limit]);
  // The folder's files, in its order: previous / next file of what plays from here.
  // (A show's page registers its own while it is open.)
  useEffect(() => {
    if (!folderShow) registerFolderItems(files.map((f) => f.media!).filter(Boolean));
  }, [files, folderShow]);
  const metaList = useMetaList(shownMedia);
  const metasRef = useRef<(MetaView | null)[]>([]);
  if (metaList.length !== metasRef.current.length || metaList.some((m, i) => m !== metasRef.current[i])) metasRef.current = metaList;
  const metas = metasRef.current;
  const episodes = useMemo(() => groupEpisodes(shownMedia, metas), [shownMedia, metas]);
  const series = seriesKey ? episodes.groups.get(seriesKey) : undefined;
  useEffect(() => {
    if (seriesKey && !episodes.groups.has(seriesKey)) setSeriesKey(null);
  }, [seriesKey, episodes]);

  // The toolbar stays under the top bar while the folder scrolls: it goes
  // into the top chrome's slot (above the blur, which extends under it).
  const barUp = Boolean(barSlot) && !localDetail && !detail && !series && !folderShow;
  useLayoutEffect(() => {
    const main = document.querySelector('main');
    const el = barRef.current;
    if (!barUp || !main || !el) return;
    const set = () => main.style.setProperty('--chrome-extra', `${Math.ceil(el.offsetHeight)}px`);
    set();
    const ro = new ResizeObserver(set);
    ro.observe(el);
    return () => {
      ro.disconnect();
      main.style.removeProperty('--chrome-extra');
    };
  }, [barUp]);

  if (kind === 'server' && !server) {
    return <EmptyState icon="server" title={tr('browser.serverNotFound')} description={tr('browser.maybeRemoved')} />;
  }
  if (kind === 'shortcut' && !shortcut) {
    return <EmptyState icon="folder" title={tr('browser.folderNotFound')} description={tr('browser.maybeRemoved')} />;
  }

  const crumbs = listing?.crumbs ?? [{ name: server?.name ?? shortcut?.name ?? '', path: '/' }];
  const here = crumbs[crumbs.length - 1]?.name || server?.name || shortcut?.name || '';
  const canHome = Boolean(server) && path !== '/';
  const inHome = canHome && isHomeFolder(targetId, path);
  const noHomeYet = Boolean(server) && !(server?.libraryPaths?.length);

  const folderMenu = (e: DirEntry) => (ev: React.MouseEvent) =>
    menu.open(ev, () => menus.folder({ kind, serverId: targetId, path: e.path, name: e.name, open: () => go(e.path) }));
  // Opening a media-server film shows its page; the play button plays.
  const openDetail = (m: MediaItem) => (isMediaServer ? () => setDetail(m) : undefined);

  const blankMenu = (ev: React.MouseEvent) => {
    if ((ev.target as HTMLElement).closest('.media-card, .folder-tile, [role="button"], button')) return;
    const pinned = isPinned(kind, targetId, path);
    const items: MenuEntry[] = [
      { type: 'label', label: tr('browser.viewModeLabel') },
      ...(['poster', 'icon', 'list'] as ViewMode[]).map((v) => ({ label: v === 'poster' ? tr('browser.view.poster') : v === 'icon' ? tr('browser.view.icon') : tr('browser.view.list'), checked: view === v, onSelect: () => changeView(v) })),
      { type: 'sep' },
      { type: 'sub', label: tr('browser.sortSubmenu', { label: tr(SORT_KEY[sort.key]) }), icon: 'sort', items: [
        ...(['name', 'date', 'size'] as SortKey[]).map((k) => ({ label: tr(SORT_KEY[k]), checked: sort.key === k, onSelect: () => setSort({ key: k, dir: k === sort.key ? sort.dir : DEFAULT_DIR[k] }) })),
        { type: 'sep' },
        { label: tr('browser.sortAsc'), checked: sort.dir === 'asc', onSelect: () => setSort({ ...sort, dir: 'asc' }) },
        { label: tr('browser.sortDesc'), checked: sort.dir === 'desc', onSelect: () => setSort({ ...sort, dir: 'desc' }) },
      ] },
      { label: tr('common.refresh'), icon: 'rotate-cw', kbd: 'F5', onSelect: refresh },
      { type: 'sep' },
      { label: pinned ? tr('browser.unpinThisFolder') : tr('browser.pinThisFolder'), icon: pinned ? 'pin-off' : 'pin', onSelect: () => togglePin({ kind, serverId: targetId, path, name: here }) },
      ...(canHome ? [{ label: inHome ? tr('browser.removeThisFromHome') : tr('browser.addThisToHome'), icon: (inHome ? 'circle-check' : 'circle-plus') as IconName, onSelect: () => toggleHomeFolder(targetId, path) }] : []),
    ];
    menu.open(ev, items);
  };

  const changeView = (v: ViewMode) => {
    setView(v);
    localStorage.setItem('mpg.browser.view', v);
  };

  if (detail) {
    return <MediaDetail item={detail} onBack={() => setDetail(null)} />;
  }
  if (series) {
    return <LocalSeriesPage group={series} onBack={closeSeries} />;
  }
  if (folderShow && coverSrc) {
    return <FolderShowPage key={folderShow.path} src={coverSrc} path={folderShow.path} name={folderShow.name} posterUrl={folderShow.posterUrl} onBack={closeFolderShow} />;
  }

  // A file of a series shown as one card: the series' card in the place of
  // its first episode here, nothing (false, not null: the caller falls back
  // to the file's own card on undefined) for the others.
  const seriesShown = new Set<string>();
  const seriesCard = (f: DirEntry, index: number, wide = false): React.ReactNode | undefined => {
    const key = episodes.of.get(f.media!.path);
    if (!key) return undefined;
    if (seriesShown.has(key)) return false;
    seriesShown.add(key);
    const g = episodes.groups.get(key)!;
    return <SeriesCard key={`series:${key}`} group={g} index={index} wide={wide} onOpen={() => openSeries(key)} />;
  };

  // The new folder takes the page at once when its listing is slow (the
  // old one never lingers as if going back a level); a quick listing swaps
  // in without a skeleton. Either way the body animates in only once.
  const switching = slow && loading && shownPath !== null && shownPath !== path;
  const bodyKey = switching ? path : shownPath ?? path;
  // The body's entry animation is fixed when its content comes: changing the
  // class on the folder still showing (going into the next one) replayed
  // the old folder's animation, as if the page had gone back to it.
  if (bodyAnim.current.key !== bodyKey) bodyAnim.current = { key: bodyKey, dir };
  const libraryFolders = view === 'list' ? [] : folders.filter((f) => f.kind === 'library' && f.posterUrl);
  const wallFolders = view === 'poster' && wall ? folders.filter((f) => f.kind === 'folder') : [];
  const posterFolders = view === 'poster' ? folders.filter((f) => f.posterUrl && (f.kind === 'series' || f.kind === 'season')) : [];
  const tileFolders = view === 'list' ? [] : folders.filter((f) => !posterFolders.includes(f) && !libraryFolders.includes(f) && !(wallFolders.length && f.kind === 'folder'));
  // A wall of many folders grows as it is scrolled, before the files after it.
  const wallMore = wallFolders.length > limit;

  const toolbar = (
    <div className="flex flex-wrap items-center gap-2">
      <IconButton glyph="arrow-left" label={tr('browser.upLevel')} kbd="Backspace" tipSide="bottom" size="sm" disabled={path === '/'} onClick={up} />
      <Breadcrumbs
        crumbs={crumbs}
        busy={loading && Boolean(listing)}
        onGo={go}
        rootIcon={
          server ? (
            <ServerLogo protocol={serverType(server)} size={15} still />
          ) : (
            <span style={{ color: 'var(--ink-3)' }}>
              <Icon name="folder" size={15} still />
            </span>
          )
        }
      />        <SortControl value={sort} onChange={setSort} />
      <Segmented<ViewMode>
        size="sm"
        value={view}
        onChange={changeView}
        options={[
          { value: 'poster', label: tr('browser.view.poster'), icon: 'gallery-view' },
          { value: 'icon', label: tr('browser.view.icon'), icon: 'grid' },
          { value: 'list', label: tr('browser.view.list'), icon: 'list' },
        ]}
      />
      <IconButton icon="rotate-cw" label={tr('common.refresh')} tipSide="bottom" size="sm" onClick={refresh} />
      {server && <IconButton icon="pencil" label={tr('browser.editConnection')} tipSide="bottom" size="sm" onClick={() => onEditServer(server)} />}
      {canHome && (
        <button
          type="button"
          data-tip={inHome ? tr('browser.removeThisFromHome') : tr('browser.addToHomeTip')}
          data-tip-side="bottom"
          data-kubai-trigger
          onClick={() => toggleHomeFolder(targetId, path)}
          className="btn app-no-drag"
          data-size="sm"
          style={inHome ? { background: 'var(--accent-soft-strong)', color: 'var(--accent-ink)' } : undefined}
        >
          <Icon name={inHome ? 'circle-check' : 'circle-plus'} size={14} />
          {inHome ? tr('browser.inHome') : tr('browser.addToHome')}
        </button>
      )}
      {shortcut && <IconButton icon="trash" label={tr('browser.removeThisShortcut')} tipSide="bottom" size="sm" tone="danger" onClick={() => removeShortcut(shortcut.id)} />}
    </div>
  );

  return (
    <div className="min-h-full space-y-4 px-6 pt-1 pb-16" style={barUp ? { paddingTop: 'calc(var(--chrome-extra, 0px) + 4px)' } : undefined} onContextMenu={blankMenu}>
      {/* Toolbar */}
      {barUp && barSlot ? createPortal(<div ref={barRef} className="browse-bar mx-auto w-full max-w-[1680px] px-6 pt-1 pb-3">{toolbar}</div>, barSlot) : toolbar}

      {noHomeYet && path === '/' && listing && !settings.hiddenTips?.includes('home-folder') && (
        <div className="anim-fade flex items-center gap-3 rounded-[14px] px-4 py-3" style={{ background: 'var(--accent-soft)', color: 'var(--accent-ink)' }}>
          <Icon name="sparkles" size={18} still />
          <span className="t-base flex-1">
            {isMediaServer ? tr('browser.tipMediaServer') : tr('browser.tipFiles')}
          </span>
          <IconButton glyph="x" label={tr('common.dontShowAgain')} size="xs" onClick={() => updateSettings({ hiddenTips: [...(settings.hiddenTips ?? []), 'home-folder'] })} />
        </div>
      )}

      {/* Body */}
      <div key={bodyKey} className={`${bodyAnim.current.dir === 'forward' ? 'anim-dir-forward' : 'anim-dir-back'} browse-body`}>
        {error && !listing && !switching ? (
          server?.needsLogin && driveKind(server) ? (
          <EmptyState icon="password" title={tr('drives.signInTitle', { name: inSentence(server.name) })} description={tr('drives.signInDesc')}>
            <Button variant="primary" onClick={() => onEditServer(server)}>
              {tr('drives.signIn')}
            </Button>
          </EmptyState>
          ) : (
          <EmptyState icon="circle-alert" title={tr('browser.openError')} description={error}>
            <Button variant="primary" icon="rotate-cw" onClick={() => void load(path, true)}>
              {tr('common.retry')}
            </Button>
            {server && (
              <Button icon="pencil" onClick={() => onEditServer(server)}>
                {tr('browser.checkConnection')}
              </Button>
            )}
          </EmptyState>
          )
        ) : (loading && !listing) || switching ? (
          firstSlow || switching ? <BrowseSkeleton view={view} shape={loadShapes()[`${kind}:${targetId}:${path}`]} /> : <div className="min-h-[240px]" />
        ) : folders.length === 0 && files.length === 0 ? (
          <EmptyState icon="folder-open" title={tr('browser.emptyTitle')} description={tr('browser.emptyDesc')} />
        ) : view === 'list' ? (
          <div className="card p-1.5">
            {folders.map((f, i) => (
              <FolderRow key={f.path} entry={f} index={i} src={coverSrc} onOpen={() => go(f.path)} onContextMenu={folderMenu(f)} />
            ))}
            {files.slice(0, limit).map((f, i) => {
              // Episodes of one series: a single row in the first one's place.
              const key = episodes.of.get(f.media!.path);
              if (key) {
                if (seriesShown.has(key)) return null;
                seriesShown.add(key);
                return <SeriesRow key={`series:${key}`} group={episodes.groups.get(key)!} index={i + folders.length} onOpen={() => openSeries(key)} />;
              }
              return (
                <MediaRow
                  key={f.path}
                  item={f.media!}
                  index={i + folders.length}
                  onOpen={openDetail(f.media!)}
                  meta={[dateTime(f.modTime) || null, f.name !== f.media?.title ? f.name : null].filter(Boolean).join('　')}
                />
              );
            })}
            {files.length > limit && <div ref={sentinel} className="h-10" />}
          </div>
        ) : (
          <div className="space-y-6">
            {libraryFolders.length > 0 && (
              <div className="grid gap-4" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(260px, 1fr))' }}>
                {libraryFolders.map((f, i) => (
                  <LibraryCard key={f.path} entry={f} index={i} onOpen={() => go(f.path)} onContextMenu={folderMenu(f)} />
                ))}
              </div>
            )}
            {tileFolders.length > 0 && (
              <section>
                <div className="t-xs mb-2.5 font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
                  {tileFolders[0].kind === 'share' ? tr('browser.sharesHeading') : tileFolders[0].kind === 'library' ? tr('browser.librariesHeading') : tr('browser.foldersHeading')}
                  <span className="section-count">{tileFolders.length}</span>
                </div>
                <div className="grid gap-2.5" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(220px, 1fr))' }}>
                  {tileFolders.map((f, i) => (
                    <FolderTile key={f.path} entry={f} index={i} src={coverSrc} onOpen={() => go(f.path)} onContextMenu={folderMenu(f)} />
                  ))}
                </div>
              </section>
            )}
            {(posterFolders.length > 0 || wallFolders.length > 0 || files.length > 0) && (
              <section>
                {(tileFolders.length > 0 || posterFolders.length > 0) && files.length > 0 && (
                  <div className="t-xs mb-2.5 font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
                    {tr('browser.videosHeading')}<span className="section-count">{files.length}</span>
                  </div>
                )}
                {view === 'poster' ? (
                  <div className="grid gap-x-4 gap-y-6" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(150px, 1fr))' }}>
                    {posterFolders.map((f, i) => (
                      <FolderPoster key={f.path} entry={f} index={i} onOpen={() => go(f.path)} onContextMenu={folderMenu(f)} />
                    ))}
                    {coverSrc && wallFolders.slice(0, limit).map((f, i) => <WallFolder key={f.path} entry={f} index={i} src={coverSrc} onOpen={() => go(f.path)} onOpenShow={(posterUrl) => openFolderShow(f, posterUrl)} onContextMenu={folderMenu(f)} />)}
                    {(wallMore ? [] : files.slice(0, limit)).map((f, i) =>
                      f.media?.episodeLabel && isMediaServer ? null : seriesCard(f, i + posterFolders.length) ?? (
                      <PosterCard
                        key={f.path}
                        item={f.media!}
                        index={i + posterFolders.length}
                        onOpen={openDetail(f.media!)}
                        subtitle={[f.year || f.media?.year || null, f.size ? formatBytes(f.size) : null].filter(Boolean).join(' ')}
                      />
                    ))}
                  </div>
                ) : (
                  <div className="grid gap-x-4 gap-y-5" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(250px, 1fr))' }}>
                    {files.slice(0, limit).map((f, i) => seriesCard(f, i, true) ?? (
                      <WideCard
                        key={f.path}
                        item={f.media!}
                        index={i}
                        onOpen={openDetail(f.media!)}
                        subtitle={[f.year || f.media?.year || null, f.size ? formatBytes(f.size) : null].filter(Boolean).join(' ')}
                      />
                    ))}
                  </div>
                )}
                {(files.length > limit || wallMore) && <div ref={sentinel} className="h-10" />}
              </section>
            )}
          </div>
        )}
      </div>
    </div>
  );
};