import { useWindowFocused } from '../lib/ticker';
import React, { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { desktopBridge, modKbd } from '../lib/bridge';
import { Glyph, Icon, type IconName } from '../components/icons/Icon';
import { PosterCard, WideCard } from '../components/MediaCard';
import { MediaDetail } from '../components/MediaDetail';
import { PosterArt } from '../components/PosterArt';
import { Button, IconButton } from '../components/ui/Primitives';
import { useContextMenu } from '../components/ui/ContextMenu';
import { SectionHead, Shelf } from '../components/Shelf';
import { AccountAvatar } from '../components/Avatar';
import { ServerLogo } from '../components/ServerLogo';
import { MSStack } from '../components/ms/msCore';
import { MSHero, MSRow, renderMSRoute } from '../components/ms/MSPages';
import { MSLibraryCard, MSPosterCard, MSThumbCard } from '../components/ms/MSCards';
import { homeCache } from './MediaServerView';
import { formatDuration } from '../data/mockData';
import { prettyTitle, serverType } from '../lib/servers';
import { metaKey, metaToDetail, useMetaList, withMeta } from '../lib/meta';
import { openLocalDetail } from '../lib/detail';
import { workKey } from '../lib/workKey';
import { profileNameLabel, t, useT, type MessageKey } from '../i18n';
import { nameLibraries } from '../lib/libraryNames';
import { useFullBackdrop } from '../lib/backdrop';
import { useFolderCover } from '../lib/folderCover';
import { resumeSec, watchProgress } from '../lib/resume';
import { shelfUnits, type ShelfShow, type ShelfUnit } from '../lib/shelf';
import { FolderShowPage, ShowFolder, useShowMeta } from '../components/FolderShow';
import type { DirEntry, HistoryEntry, HomeStyle, ItemDetail, MainNavId, MediaItem, MetaView, MSHome, MSItem } from '../types/app';

const THEMES: MediaItem['posterTheme'][] = [
  { base: '#121820', mid: '#2c465d', accent: '#7ea8be', highlight: '#e6eff4', motif: 'wave' },
  { base: '#171514', mid: '#4d2b18', accent: '#d97736', highlight: '#f7c58a', motif: 'beam' },
  { base: '#121826', mid: '#2d3b66', accent: '#d66d75', highlight: '#f7d8b5', motif: 'prism' },
  { base: '#0d1514', mid: '#1b3835', accent: '#4ea38e', highlight: '#c8ebe0', motif: 'grid' },
];

/** A library item for a history entry whose file is not in the scanned library. */
export function mediaFromHistory(h: HistoryEntry): MediaItem {
  let hash = 0;
  for (const ch of h.path) hash = (hash * 31 + ch.charCodeAt(0)) | 0;
  const clean = prettyTitle(h.title);
  return {
    id: h.mediaId,
    title: clean,
    originalTitle: clean,
    year: 0,
    kind: 'movie',
    durationSec: h.durationSec,
    progress: h.durationSec > 0 ? h.positionSec / h.durationSec : 0,
    resolution: /2160|4k|uhd/i.test(h.path) ? '4K' : '1080P',
    hdrFormat: h.hdrFormat,
    container: h.container,
    videoCodec: '',
    audioCodec: '',
    fileSize: '',
    bitrateMbps: 0,
    maxCll: 0,
    maxFall: 0,
    gamut: 'Rec.709',
    hasBlurayMenu: h.container === 'BDMV' || h.container === 'ISO',
    serverId: h.serverId,
    path: h.path,
    streamUrl: h.path,
    isRealFile: h.isRealFile,
    posterTheme: THEMES[Math.abs(hash) % THEMES.length],
    audioTracks: [],
    subtitleTracks: [],
    chapters: [],
    sampleDialogue: { main: '', secondary: '', assSign: '' },
  };
}

export const HOME_STYLES: { id: HomeStyle; readonly label: string; icon: IconName }[] = [
  { id: 'welcome', get label() { return t('home.styles.welcome'); }, icon: 'sparkles' },
  { id: 'library', get label() { return t('home.styles.library'); }, icon: 'library' },
  { id: 'media', get label() { return t('home.styles.media'); }, icon: 'tv' },
];

const ActionCard: React.FC<{ icon: IconName; hue: string; title: string; text: string; onClick: () => void; index: number; kbd?: string }> = ({ icon, hue, title, text, onClick, index, kbd }) => (
  <button
    type="button"
    onClick={onClick}
    data-kubai-trigger
    className="action-card anim-item group flex flex-col items-start gap-4 rounded-[18px] p-5 text-left"
    style={{ '--i': index, '--hue': hue } as React.CSSProperties}
  >
    <span className="flex h-14 w-14 items-center justify-center rounded-full" style={{ background: `${hue}1c`, color: hue }}>
      <Icon name={icon} level="hero" size={30} />
    </span>
    <span>
      <span className="t-base flex items-center gap-2 font-semibold">
        {title}
        {kbd && (
          <span className="tip-kbd" style={{ background: 'var(--ctl-base)', color: 'var(--ink-3)' }}>
            {kbd}
          </span>
        )}
      </span>
      <span className="t-xs mt-1 block" style={{ color: 'var(--ink-3)' }}>
        {text}
      </span>
    </span>
  </button>
);

/* ---------- Shared: what the user's own folders hold ---------- */

interface Library {
  key: string;
  name: string;
  serverId: string;
  shortcutId?: string;
  path: string;
  items: MediaItem[];
  /** The same as the shelf shows them: a show is one. */
  units: ShelfUnit[];
}

function useLibraries(): Library[] {
  const { media, servers, shortcuts } = useApp();
  return useMemo(() => {
    const seen = new Map<string, Library>();
    for (const m of media) {
      const srv = servers.find((s) => s.id === m.serverId);
      // Media-server libraries are shown by the media pages.
      if (srv?.protocol === 'Jellyfin' || srv?.protocol === 'Emby' || srv?.protocol === 'Plex') continue;
      const key = `${m.serverId}|${m.libraryPath ?? m.shortcutId ?? ''}`;
      let l = seen.get(key);
      if (!l) {
        // A folder shortcut's items without a library of their own are its library.
        const sc = m.shortcutId ? shortcuts.find((x) => x.id === m.shortcutId) : undefined;
        l = { key, name: m.library || sc?.name || srv?.name || t('common.library'), serverId: m.serverId, shortcutId: m.shortcutId, path: m.libraryPath ?? sc?.path ?? '/', items: [], units: [] };
        seen.set(key, l);
      }
      l.items.push(m);
    }
    for (const l of seen.values()) {
      l.items.sort((a, b) => (b.modTime ?? 0) - (a.modTime ?? 0));
      l.units = shelfUnits(l.items);
    }
    return nameLibraries(
      [...seen.values()],
      (id) => servers.find((x) => x.id === id)?.name ?? '',
      (name, where) => t('home.libraryWhere', { name, where }),
    );
  }, [media, servers, shortcuts]);
}

/** Unfinished films from this PC's history (not media-server items, whose
 * resume points come from the server). */
function useContinue(skipMediaServers: boolean) {
  const { media, history, servers } = useApp();
  return useMemo(() => {
    const byPath = new Map(media.map((m) => [m.path, m]));
    const out: { item: MediaItem; remaining: number; fromHistory: HistoryEntry | null }[] = [];
    for (const h of history) {
      if (h.durationSec <= 0 || h.positionSec / h.durationSec < 0.02 || h.positionSec / h.durationSec > 0.95) continue;
      if (skipMediaServers) {
        const p = servers.find((s) => s.id === h.serverId)?.protocol;
        if (p === 'Jellyfin' || p === 'Emby' || p === 'Plex') continue;
      }
      const m = byPath.get(h.path) ?? media.find((x) => x.id === h.mediaId);
      const item = m ? { ...m, progress: h.positionSec / h.durationSec } : mediaFromHistory(h);
      out.push({ item, remaining: Math.round(h.durationSec - h.positionSec), fromHistory: m ? null : h });
      if (out.length >= 12) break;
    }
    return out;
  }, [media, history, servers, skipMediaServers]);
}

function browseTarget(l: { serverId: string; shortcutId?: string; path: string }): MainNavId {
  return (l.shortcutId ? `shortcut:${l.shortcutId}` : `browse:${l.serverId}:${encodeURIComponent(l.path)}`) as MainNavId;
}

/** A few picks that stay the same through the day. */
function dailyPicks<T>(items: T[], n: number): T[] {
  const day = Math.floor(Date.now() / 86_400_000);
  const scored = items.map((x, i) => ({ x, s: Math.sin((i + 1) * 12.9898 + day * 78.233) }));
  return scored.sort((a, b) => a.s - b.s).slice(0, n).map((v) => v.x);
}

/* ---------- 片库: the user's own shelves ---------- */

const HERO_MS = 8000;

/** A slide's picture, at full size once it is on (or next). */
const HeroArt: React.FC<{ item: MediaItem; near: boolean; scraped: boolean }> = ({ item, near, scraped }) => {
  const src = useFullBackdrop(item.backdropUrl, near && scraped ? metaKey(item) : undefined);
  return src ? <img src={src} alt="" draggable={false} className="h-full w-full object-cover" /> : <PosterArt media={item} aspect="wide" bare className="h-full w-full" />;
};

/** The newest films with real backdrops, crossfading, with a library switcher. */
const LibraryHero: React.FC<{ items: MediaItem[]; metas?: Record<string, MetaView>; libraries: { key: string; name: string }[]; library: string; onLibrary: (k: string) => void; onOpen: (m: MediaItem) => void }> = ({ items, metas = {}, libraries, library, onLibrary, onOpen }) => {
  const tr = useT();
  const { playItem, isDesktop, history } = useApp();
  const [index, setIndex] = useState(0);
  const [hovered, setPaused] = useState(false);
  // Behind another window (the player) it holds still: turning costs the
  // GPU a frame at every refresh, for nobody.
  const paused = !useWindowFocused() || hovered;
  const [details, setDetails] = useState<Record<string, ItemDetail>>({});
  const item = items[index % Math.max(1, items.length)];
  useEffect(() => setIndex(0), [library, items.length]);
  useEffect(() => {
    if (paused || items.length < 2) return;
    const t = window.setTimeout(() => setIndex((i) => (i + 1) % items.length), HERO_MS);
    return () => window.clearTimeout(t);
  }, [index, paused, items.length]);
  useEffect(() => {
    if (!isDesktop) return;
    for (const m of [item, items[(index + 1) % items.length]]) {
      if (!m?.remoteId || details[m.id]) continue;
      void desktopBridge
        .mediaServerDetail(m.serverId, m.remoteId)
        .then((d) => setDetails((cur) => ({ ...cur, [m.id]: d })))
        .catch(() => {});
    }
  }, [item, index, items, isDesktop, details]);
  if (!item) return null;
  const scraped = metas[item.id];
  const d: ItemDetail | undefined = details[item.id] ?? (scraped ? metaToDetail(scraped, items[index % Math.max(1, items.length)]?.title) : undefined);
  const at = watchProgress(item, history);
  const progress = at > 0.02 && at < 0.95 ? at : 0;
  const resumeAt = progress > 0 ? resumeSec(item, history) : 0;
  const step = (n: number) => setIndex((i) => (i + n + items.length) % items.length);
  // What a click on the picture opens: the film's page (a media server's
  // or a scraped one); without either it plays.
  const open = item.remoteId ? () => onOpen(item) : scraped ? () => openLocalDetail(item) : () => playItem(item);
  return (
    <section
      className="home-hero relative mx-5 overflow-hidden rounded-[22px]"
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
      onClick={(e) => {
        if ((e.target as HTMLElement).closest('button, a, input')) return;
        open();
      }}
    >
      {items.map((m, i) => (
        <div key={m.id} className="hero-slide absolute inset-0" data-on={i === index || undefined}>
          <HeroArt item={m} near={i === index || i === (index + 1) % items.length} scraped={Boolean(metas[m.id])} />
        </div>
      ))}
      <div className="detail-scrim absolute inset-0" />
      {items.length > 1 && (
        <>
          <span className="hero-arrow left-4">
            <IconButton glyph="chevron-left" label={tr('common.previous')} size="lg" className="detail-glass" onClick={() => step(-1)} />
          </span>
          <span className="hero-arrow right-4">
            <IconButton glyph="chevron-right" label={tr('common.next')} size="lg" className="detail-glass" onClick={() => step(1)} />
          </span>
        </>
      )}
      {libraries.length > 1 && (
        <div className="hero-libs absolute top-4 right-4 z-10 flex items-center gap-0.5 rounded-full p-1">
          {[{ key: '', name: tr('common.all') }, ...libraries].map((l) => (
            <button key={l.key} type="button" data-on={library === l.key || undefined} onClick={() => onLibrary(l.key)} className="hero-lib">
              {l.name}
            </button>
          ))}
        </div>
      )}
      <div className="relative flex flex-col justify-end px-8 pt-24 pb-7" style={{ height: 'min(56vh, 540px)', minHeight: 380 }}>
        <div key={item.id} className="hero-copy max-w-[600px]">
          {d?.logoUrl || item.logoUrl ? (
            <img src={d?.logoUrl || item.logoUrl} alt={item.title} draggable={false} className="mb-3 max-h-[104px] max-w-[min(400px,80%)] object-contain object-left" style={{ filter: 'drop-shadow(0 4px 18px rgba(0,0,0,0.45))' }} />
          ) : (
            <h2 className="mb-2 text-[34px] leading-[1.12] font-semibold tracking-[-0.02em] text-white" style={{ textShadow: '0 4px 24px rgba(0,0,0,0.4)' }}>
              {item.originalTitle && item.kind === 'series' ? item.originalTitle : item.title}
            </h2>
          )}
          <div className="t-base flex flex-wrap gap-x-3 text-white/75">
            {item.episodeLabel && <span className="font-semibold text-white">{item.episodeLabel}</span>}
            {(d?.year || item.year) > 0 && <span>{d?.year || item.year}</span>}
            {d?.genres?.length ? <span>{d.genres.slice(0, 3).join(tr('common.listSep'))}</span> : null}
            {item.library && <span>{item.library}</span>}
          </div>
          {d?.overview && <p className="t-base mt-2 line-clamp-2 max-w-[560px] text-white/70">{d.overview}</p>}
          <div className="mt-5 flex items-center gap-2.5">
            <button type="button" className="resume-pill" onClick={() => playItem(item)}>
              {progress > 0 && <span className="resume-fill" style={{ transform: `scaleX(${progress})` }} />}
              <span className="relative flex items-center gap-2">
                <Icon name="play" size={17} still />
                {progress > 0 ? (resumeAt > 0 ? tr('detail.resumeAt', { time: formatDuration(resumeAt) }) : tr('menus.continuePlay')) : tr('common.play')}
              </span>
            </button>
            {item.remoteId ? (
              <IconButton icon="info" label={tr('home.detail')} size="lg" className="detail-glass" onClick={() => onOpen(item)} />
            ) : scraped ? (
              <IconButton icon="info" label={tr('home.detail')} size="lg" className="detail-glass" onClick={() => openLocalDetail(item)} />
            ) : null}
          </div>
        </div>
        {items.length > 1 && (
          <div className="mt-6 flex items-center gap-1.5">
            {items.map((m, i) => (
              <button key={m.id} type="button" aria-label={tr('home.heroSlide', { index: i + 1 })} onClick={() => setIndex(i)} className="hero-dot" data-on={i === index || undefined}>
                {i === index && !paused && <span className="hero-dot-fill" style={{ animationDuration: `${HERO_MS}ms` }} />}
              </button>
            ))}
          </div>
        )}
      </div>
    </section>
  );
};

const ContinueRow: React.FC<{ rows: ReturnType<typeof useContinue>; extra?: MSItem[] }> = ({ rows, extra = [] }) => {
  const tr = useT();
  const { playItem, playRawPath, removeHistory, setNav } = useApp();
  if (rows.length === 0 && extra.length === 0) return null;
  return (
    <section>
      <SectionHead
        title={tr('home.continueWatching')}
        action={
          <Button variant="ghost" size="sm" onClick={() => setNav('history')}>
            {tr('home.allHistory')}
            <Glyph name="chevron-right" size={13} />
          </Button>
        }
      />
      <Shelf>
        {extra.map((it, i) => (
          <div key={`ms-${it.serverId}-${it.id}`} className="w-[310px] shrink-0">
            <MSThumbCard item={it} index={i} />
          </div>
        ))}
        {rows.map(({ item, remaining, fromHistory }, i) => (
          <div key={item.id + i} className="w-[310px] shrink-0">
            <WideCard
              item={item}
              index={i + extra.length}
              remaining={remaining}
              onPlay={fromHistory ? () => void playRawPath(fromHistory.path, fromHistory.title) : () => playItem(item)}
              menuExtra={[{ label: tr('home.removeFromContinue'), icon: 'trash', onSelect: () => removeHistory(item.id) }]}
            />
          </div>
        ))}
      </Shelf>
    </section>
  );
};

/** A show's folder on a shelf. */
const ShelfShowCard: React.FC<{ show: ShelfShow; index: number; onOpenShow: (s: OpenShow) => void }> = ({ show, index, onOpenShow }) => {
  const { setNav } = useApp();
  const [ref, cover] = useFolderCover<HTMLDivElement>(show.src, show.path);
  const info = useMemo(() => ({ sample: show.episodes[0], ids: show.episodes.map((e) => e.id), season: show.season }), [show]);
  const meta = useShowMeta(info);
  const posterUrl = cover?.posterUrl;
  const entry = useMemo(() => ({ name: show.name, path: show.path, kind: 'folder' }) as DirEntry, [show]);
  const target = (show.src.kind === 'shortcut' ? `browse:sc~${show.src.id}:` : `browse:${show.src.id}:`) + encodeURIComponent(show.path);
  return (
    <div ref={ref}>
      <ShowFolder entry={entry} show={info} posterUrl={posterUrl} meta={meta} index={index} src={show.src} onOpenShow={() => onOpenShow({ show, posterUrl: posterUrl || meta?.posterUrl })} onOpen={() => setNav(target as MainNavId)} />
    </div>
  );
};

interface OpenShow {
  show: ShelfShow;
  posterUrl?: string;
}

/**
 * The home with a page of its own over it (a film of a media server, a
 * show): the page starts at the top, and closing it brings the home back
 * where it was scrolled to.
 */
const HomeStage: React.FC<{ page: React.ReactNode; children: React.ReactNode }> = ({ page, children }) => {
  const open = Boolean(page);
  const was = useRef(false);
  const at = useRef(0);
  const el = () => document.querySelector<HTMLElement>('[data-main-scroll]');
  // Read while the home is still the page: hiding it clamps the scroller.
  if (open && !was.current) at.current = el()?.scrollTop ?? 0;
  useLayoutEffect(() => {
    if (open === was.current) return;
    was.current = open;
    el()?.scrollTo({ top: open ? 0 : at.current });
  }, [open]);
  return (
    <>
      <div className={open ? 'hidden' : 'contents'}>{children}</div>
      {page}
    </>
  );
};

/** The page open over the home, if any. */
function useHomePage() {
  const [detail, setDetail] = useState<MediaItem | null>(null);
  const [show, setShow] = useState<OpenShow | null>(null);
  const page = detail ? (
    <MediaDetail item={detail} onBack={() => setDetail(null)} />
  ) : show ? (
    <FolderShowPage key={show.show.key} src={show.show.src} path={show.show.path} name={show.show.name} posterUrl={show.posterUrl} onBack={() => setShow(null)} />
  ) : null;
  return { page, setDetail, setShow };
}

/** Poster rows of the user's own folders: 最近添加, 收藏, each library, 随便看看. A show is one poster. */
const LibraryRows: React.FC<{ libraries: Library[]; library?: string; onOpen: (m: MediaItem) => void; onOpenShow: (s: OpenShow) => void; showRecent?: boolean }> = ({ libraries, library = '', onOpen, onOpenShow, showRecent = true }) => {
  const tr = useT();
  const { setNav, favoriteIds, media } = useApp();
  const shown = library ? libraries.filter((l) => l.key === library) : libraries;
  const all = useMemo(() => shown.flatMap((l) => l.items), [shown]);
  const recent = useMemo(() => shelfUnits([...all].sort((a, b) => (b.modTime ?? 0) - (a.modTime ?? 0))).slice(0, 30), [all]);
  const favs = useMemo<ShelfUnit[]>(() => media.filter((m) => favoriteIds.has(m.id)).slice(0, 30).map((item) => ({ item })), [media, favoriteIds]);
  const units = useMemo(() => shown.flatMap((l) => l.units), [shown]);
  const picks = useMemo(() => dailyPicks(units, 18), [units]);
  // key: a library's own key, not its name (two libraries may share one).
  const row = (key: string, title: string, items: ShelfUnit[], meta?: React.ReactNode, onMore?: () => void) =>
    items.length ? (
      <section key={key}>
        <SectionHead title={title} meta={meta} onMore={onMore} />
        <Shelf>
          {items.map(({ item, show }, i) => (
            <div key={show ? show.key : item.id} className="w-[150px] shrink-0">
              {show ? <ShelfShowCard show={show} index={Math.min(i, 10)} onOpenShow={onOpenShow} /> : <PosterCard item={item} index={Math.min(i, 10)} onOpen={item.remoteId ? () => onOpen(item) : undefined} />}
            </div>
          ))}
        </Shelf>
      </section>
    ) : null;
  return (
    <>
      {showRecent && !library && libraries.length > 1 && row('recent', tr('home.recentlyAdded'), recent)}
      {!library && row('favorites', tr('nav.favorites'), favs, favs.length, () => setNav('favorites'))}
      {shown.map((l) => row(`lib:${l.key}`, l.name, l.units.slice(0, 30), tr('home.itemCount', { count: l.units.length }), () => setNav(browseTarget(l))))}
      {!library && units.length > 12 && row('discover', tr('home.discover'), picks)}
    </>
  );
};

const LibraryHome: React.FC<{ onOpenAddServer: () => void }> = ({ onOpenAddServer }) => {
  const tr = useT();
  const { media, history, scanning, settings, updateSettings, setNav } = useApp();
  const libraries = useLibraries();
  const cont = useContinue(false);
  const [library, setLibrary] = useState('');
  const { page, setDetail, setShow } = useHomePage();
  const shown = library ? libraries.filter((l) => l.key === library) : libraries;
  // The hero: the newest films with a backdrop, their own (a media server's)
  // or a scraped one, one per series, so a scraped library gets the same
  // poster-wall front as Jellyfin's.
  const candidates = useMemo(() => shown.flatMap((l) => l.items).sort((a, b) => (b.modTime ?? 0) - (a.modTime ?? 0)).slice(0, 48), [shown]);
  const candMetas = useMetaList(candidates);
  const metaSig = candMetas.map((m) => (m ? `${m.source}${m.id}${m.title}` : '')).join(',');
  const { heroItems, heroMetas } = useMemo(() => {
    const out: MediaItem[] = [];
    const metas: Record<string, MetaView> = {};
    const seen = new Set<string>();
    candidates.forEach((raw, i) => {
      const m = candMetas[i];
      // The show's backdrop rather than the episode's still: it fills the window.
      const it = withMeta(m?.backdropUrl && !raw.backdropUrl ? { ...raw, backdropUrl: m.backdropUrl } : raw, m);
      if (!it.backdropUrl || out.length >= 6) return;
      const show = (m && workKey(m)) || raw.id;
      if (seen.has(show)) return;
      seen.add(show);
      out.push(it);
      if (m) metas[it.id] = m;
    });
    return { heroItems: out, heroMetas: metas };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [candidates, metaSig, settings.showScrapedTitle]);
  if (libraries.length === 0 && cont.length === 0 && !scanning) return <WelcomeHome onOpenAddServer={onOpenAddServer} empty={media.length === 0 && history.length === 0} />;
  return (
    <HomeStage page={page}>
    <div className="space-y-9 pt-1 pb-20">
      {heroItems.length > 0 && <LibraryHero items={heroItems} metas={heroMetas} libraries={libraries.map((l) => ({ key: l.key, name: l.name }))} library={library} onLibrary={setLibrary} onOpen={setDetail} />}
      <div className="space-y-9 px-6">
        {heroItems.length === 0 && libraries.length > 1 && (
          <div className="flex flex-wrap gap-1.5">
            {[{ key: '', name: tr('common.all') }, ...libraries].map((l) => (
              <button key={l.key} type="button" onClick={() => setLibrary(l.key)} className="btn" data-size="sm" style={library === l.key ? { background: 'var(--accent)', color: 'var(--accent-fg)' } : undefined}>
                {l.name}
              </button>
            ))}
          </div>
        )}
        {!library && <ContinueRow rows={cont} />}
        {libraries.length === 0 && !settings.hiddenTips?.includes('library-empty') && (
          <div className="anim-fade flex items-center gap-3 rounded-[14px] px-4 py-3" style={{ background: 'var(--accent-soft)', color: 'var(--accent-ink)' }}>
            <Icon name="library-plus" size={18} still />
            <span className="t-base flex-1">{tr('home.emptyLibraryTip')}</span>
            <Button size="sm" variant="primary" onClick={() => setNav('servers')}>
              {tr('home.pickFolders')}
            </Button>
            <IconButton glyph="x" label={tr('common.dontShowAgain')} size="xs" onClick={() => updateSettings({ hiddenTips: [...(settings.hiddenTips ?? []), 'library-empty'] })} />
          </div>
        )}
        <LibraryRows libraries={libraries} library={library} onOpen={setDetail} onOpenShow={setShow} />
        {scanning && media.length === 0 && (
          <div className="flex gap-4">
            {Array.from({ length: 6 }).map((_, i) => (
              <div key={i} className="skeleton aspect-[2/3] w-[150px] rounded-[var(--radius-card)]" />
            ))}
          </div>
        )}
      </div>
    </div>
    </HomeStage>
  );
};

/* ---------- 媒体中心: Jellyfin / Emby first, with the user's folders ---------- */

function useAllHomes(): { homes: MSHome[]; loading: boolean; servers: number } {
  const { servers, history, isDesktop } = useApp();
  const ms = useMemo(() => servers.filter((s) => s.protocol === 'Jellyfin' || s.protocol === 'Emby' || s.protocol === 'Plex'), [servers]);
  const [homes, setHomes] = useState<MSHome[]>(() => ms.map((s) => homeCache.get(s.id)).filter(Boolean) as MSHome[]);
  const [loading, setLoading] = useState(false);
  const after = history[0]?.playedAt ?? 0;
  const ids = ms.map((s) => s.id).join(',');
  useEffect(() => {
    if (!isDesktop || !ms.length) return;
    let alive = true;
    setLoading(true);
    void Promise.all(
      ms.map((s) =>
        desktopBridge
          .msHome(s.id)
          .then((h) => {
            homeCache.set(s.id, h);
            return h;
          })
          .catch(() => homeCache.get(s.id) ?? null),
      ),
    ).then((list) => {
      if (!alive) return;
      setHomes(list.filter(Boolean) as MSHome[]);
      setLoading(false);
    });
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ids, after, isDesktop]);
  return { homes, loading, servers: ms.length };
}

/** Takes turns from each list (featured from several servers). */
function interleave<T>(lists: T[][], max: number): T[] {
  const out: T[] = [];
  for (let i = 0; out.length < max && lists.some((l) => i < l.length); i++) for (const l of lists) if (i < l.length && out.length < max) out.push(l[i]);
  return out;
}

const MediaHome: React.FC<{ onOpenAddServer: () => void }> = ({ onOpenAddServer }) => {
  const tr = useT();
  const { setNav } = useApp();
  const { homes, loading, servers } = useAllHomes();
  const libraries = useLibraries();
  const cont = useContinue(true);
  const { page, setDetail, setShow } = useHomePage();
  const featured = useMemo(() => interleave(homes.map((h) => h.featured), 10), [homes]);
  const resume = useMemo(() => interleave(homes.map((h) => h.resume), 24), [homes]);
  const nextUp = useMemo(() => interleave(homes.map((h) => h.nextUp), 24), [homes]);
  const favs = useMemo(() => homes.flatMap((h) => h.favorites).slice(0, 30), [homes]);
  const multi = homes.length > 1;

  if (servers === 0) {
    return (
      <HomeStage page={page}>
      <div className="space-y-9 px-6 pt-1 pb-12">
        <div className="anim-fade flex items-center gap-4 rounded-[18px] px-5 py-4" style={{ background: 'var(--bg-raised)', boxShadow: 'var(--shadow-raised)' }}>
          <span className="flex gap-1.5">
            <ServerLogo protocol="Jellyfin" size={30} />
            <ServerLogo protocol="Emby" size={30} />
            <ServerLogo protocol="Plex" size={30} />
          </span>
          <div className="min-w-0 flex-1">
            <div className="t-base font-semibold">{tr('home.mediaCenter.emptyTitle')}</div>
            <div className="t-xs mt-0.5" style={{ color: 'var(--ink-3)' }}>
              {tr('home.mediaCenter.emptyDesc')}
            </div>
          </div>
          <Button variant="primary" glyph="plus" onClick={onOpenAddServer}>
            {tr('home.mediaCenter.connectBtn')}
          </Button>
        </div>
        <ContinueRow rows={cont} />
        <LibraryRows libraries={libraries} onOpen={setDetail} onOpenShow={setShow} />
      </div>
      </HomeStage>
    );
  }

  return (
    <HomeStage page={page}>
    <div className="space-y-9 pt-1 pb-20">
      {featured.length > 0 ? <MSHero items={featured} /> : loading ? <div className="skeleton mx-5 h-[420px] rounded-[22px]" /> : null}
      <div className="space-y-9 px-6">
        {(homes.some((h) => h.views.length) || libraries.length > 0) && (
          <section>
            <SectionHead title={tr('home.mediaCenter.myMedia')} meta={homes.reduce((n, h) => n + h.views.length, 0) + libraries.length} />
            <Shelf>
              {homes.flatMap((h) =>
                h.views.map((v, i) => (
                  <div key={`${h.serverId}-${v.id}`} className="w-[290px] shrink-0">
                    <MSLibraryCard item={v} index={i} caption={multi ? h.serverName : undefined} />
                  </div>
                )),
              )}
              {libraries.map((l, i) => (
                <div key={l.key} className="w-[290px] shrink-0">
                  <LocalLibraryCard library={l} index={i} onOpen={() => setNav(browseTarget(l))} />
                </div>
              ))}
            </Shelf>
          </section>
        )}
        <ContinueRow rows={cont} extra={resume} />
        <MSRow title={tr('home.mediaCenter.nextUp')} kind="thumb" items={nextUp} showTime={false} />
        {homes.flatMap((h) =>
          h.latest.map((sh) => <MSRow key={`${h.serverId}-${sh.view.id}`} title={tr('home.mediaCenter.recentlyAddedIn', { name: sh.view.name })} meta={multi ? h.serverName : undefined} kind="poster" items={sh.items} onMore={() => setNav(`browse:${h.serverId}:${encodeURIComponent('/' + sh.view.id)}` as MainNavId)} />),
        )}
        {favs.length > 0 && (
          <section>
            <SectionHead title={tr('nav.favorites')} meta={favs.length} />
            <Shelf>
              {favs.map((it, i) => (
                <div key={`${it.serverId}-${it.id}`} className="w-[150px] shrink-0">
                  <MSPosterCard item={it} index={i} />
                </div>
              ))}
            </Shelf>
          </section>
        )}
        <LibraryRows libraries={libraries} onOpen={setDetail} onOpenShow={setShow} showRecent={false} />
      </div>
    </div>
    </HomeStage>
  );
};

/** A folder added to the home, as a library card. */
const LocalLibraryCard: React.FC<{ library: Library; index: number; onOpen: () => void }> = ({ library, index, onOpen }) => {
  const tr = useT();
  const cover = library.items.find((m) => m.backdropUrl);
  return (
    <div className="media-card anim-item group" style={{ '--i': index } as React.CSSProperties}>
      <div role="button" tabIndex={0} onClick={onOpen} onKeyDown={(e) => e.key === 'Enter' && onOpen()} className="media-frame relative aspect-video w-full overflow-hidden">
        {cover ? <img src={cover.backdropUrl} alt="" draggable={false} loading="lazy" className="media-art h-full w-full object-cover" /> : <PosterArt media={{ ...(library.items[0] ?? ({} as MediaItem)), id: library.key, title: library.name, kind: 'movie' } as MediaItem} aspect="wide" className="media-art" />}
      </div>
      <div className="mt-2.5 flex items-baseline gap-2 px-0.5">
        <span className="t-base truncate font-medium">{library.name}</span>
        <span className="t-xs shrink-0" style={{ color: 'var(--ink-3)' }}>
          {tr('home.itemCount', { count: library.units.length })}
        </span>
      </div>
    </div>
  );
};

/* ---------- 欢迎页 ---------- */

function greetingKey(d = new Date()): MessageKey {
  const h = d.getHours();
  if (h < 5) return 'home.greetings.lateNight';
  if (h < 11) return 'home.greetings.morning';
  if (h < 13) return 'home.greetings.noon';
  if (h < 18) return 'home.greetings.afternoon';
  return 'home.greetings.evening';
}

const WEEK_KEYS: MessageKey[] = ['home.weekdays.sun', 'home.weekdays.mon', 'home.weekdays.tue', 'home.weekdays.wed', 'home.weekdays.thu', 'home.weekdays.fri', 'home.weekdays.sat'];

const WelcomeHome: React.FC<{ onOpenAddServer: () => void; empty?: boolean }> = ({ onOpenAddServer, empty }) => {
  const tr = useT();
  const { openLocalFilePicker, pickAndAddShortcut, setNav, isDesktop, history, playRawPath, servers, settings, activeProfile } = useApp();
  const [now, setNow] = useState(() => new Date());
  useEffect(() => {
    const timer = window.setInterval(() => setNow(new Date()), 30_000);
    return () => window.clearInterval(timer);
  }, []);
  const name = settings.accountEnabled ? profileNameLabel(activeProfile.name) : '';
  return (
    <div className="mx-auto flex min-h-full max-w-[960px] flex-col justify-center px-8 py-10">
      <div className="anim-page mb-8 flex items-center gap-4">
        {settings.accountEnabled && <AccountAvatar profile={activeProfile} size={56} />}
        <div>
          <div className="text-[30px] leading-[1.2] font-semibold tracking-[-0.02em]">
            {tr(greetingKey(now))}
            {name ? `${tr('common.commaSep')}${name}` : ''}
          </div>
          <div className="t-base t-num mt-1" style={{ color: 'var(--ink-3)' }}>
            {tr('home.dateFmt', { month: now.getMonth() + 1, day: now.getDate(), weekday: tr(WEEK_KEYS[now.getDay()]) })}
          </div>
        </div>
      </div>

      <div className="grid grid-cols-1 gap-3.5 sm:grid-cols-3">
        <ActionCard index={1} icon="film" hue="#3b7bf6" title={tr('home.welcome.openLocalTitle')} text={tr('home.welcome.openLocalText')} kbd={modKbd('O')} onClick={() => void openLocalFilePicker()} />
        <ActionCard index={2} icon="folder-plus" hue="#f2711c" title={tr('home.welcome.addFolderTitle')} text={tr('home.welcome.addFolderText')} onClick={() => (isDesktop ? void pickAndAddShortcut() : setNav('servers'))} />
        <ActionCard index={3} icon="server-rack" hue="#8b5cf6" title={tr('home.welcome.connectServerTitle')} text={tr('home.welcome.connectServerText')} onClick={onOpenAddServer} />
      </div>

      {servers.length > 0 && (
        <div className="anim-item mt-6 flex flex-wrap gap-2" style={{ '--i': 4 } as React.CSSProperties}>
          {servers.map((s) => (
            <button key={s.id} type="button" onClick={() => setNav(`server:${s.id}`)} className="btn" data-kubai-trigger>
              <ServerLogo protocol={serverType(s)} size={15} still />
              {s.name}
              <span className="h-[7px] w-[7px] rounded-full" style={{ background: s.status === 'online' ? 'var(--ok)' : s.status === 'error' ? 'var(--err)' : 'var(--ink-4)' }} />
            </button>
          ))}
        </div>
      )}

      {empty && servers.length === 0 && (
        <div className="t-base anim-item mt-8" style={{ '--i': 5, color: 'var(--ink-3)' } as React.CSSProperties}>
          {tr('home.welcome.tip')}
        </div>
      )}

      {history.length > 0 && (
        <div className="anim-item mt-10" style={{ '--i': 5 } as React.CSSProperties}>
          <SectionHead title={tr('home.welcome.recentlyPlayed')} />
          <div className="card p-1.5">
            {history.slice(0, 6).map((h) => (
              <button
                key={h.path}
                type="button"
                onClick={() => void playRawPath(h.path, h.title)}
                data-kubai-trigger
                className="ease-ui group flex h-14 w-full items-center gap-3 rounded-[12px] px-3 text-left hover:bg-[var(--row-hover)]"
              >
                <span className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
                  <Icon name="play" size={15} />
                </span>
                <span className="t-base min-w-0 flex-1 truncate font-medium">{prettyTitle(h.title)}</span>
                {h.durationSec > 0 && h.positionSec < h.durationSec - 20 && (
                  <span className="t-xs t-num shrink-0" style={{ color: 'var(--ink-3)' }}>
                    {Math.round((h.positionSec / h.durationSec) * 100)}%
                  </span>
                )}
              </button>
            ))}
          </div>
        </div>
      )}
    </div>
  );
};

/* ---------- Home ---------- */

/** The home page in the style the user picked (欢迎页, 片库, 媒体中心). */
export const HomeView: React.FC<{ onOpenAddServer: () => void }> = ({ onOpenAddServer }) => {
  const tr = useT();
  const { settings, updateSettings } = useApp();
  const menu = useContextMenu();
  const style = settings.homeStyle || 'library';
  const onContextMenu = (e: React.MouseEvent) => {
    if ((e.target as HTMLElement).closest('.media-card, button, [role="button"], a, input')) return;
    menu.open(e, [{ type: 'label', label: tr('header.homeStyle') }, ...HOME_STYLES.map((s) => ({ label: s.label, icon: s.icon, checked: style === s.id, onSelect: () => updateSettings({ homeStyle: s.id }) }))]);
  };
  let body: React.ReactNode;
  if (style === 'welcome') body = <WelcomeHome onOpenAddServer={onOpenAddServer} />;
  else if (style === 'media') body = <MSStack root={<MediaHome onOpenAddServer={onOpenAddServer} />} render={renderMSRoute} />;
  else body = <LibraryHome onOpenAddServer={onOpenAddServer} />;
  return (
    <div key={style} className="anim-fade min-h-full" onContextMenu={onContextMenu}>
      {body}
    </div>
  );
};
