import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useApp } from '../../context/AppStore';
import { desktopBridge, errorMessage } from '../../lib/bridge';
import { Glyph, Icon } from '../icons/Icon';
import { FeatureBadges } from '../FeatureBadges';
import { featuresFromStreams, ratioOf, type Feature } from '../../lib/features';
import { audioCodecFull, containerFull, dynamicRangeFull, primariesFull, subCodecFull, videoCodecFull } from '../../lib/mediaNames';
import { langName } from '../player/tracks';
import { Button, EmptyState, IconButton, Segmented } from '../ui/Primitives';
import { StickyBack } from '../ui/StickyBack';
import { TomatoMark } from '../icons/TomatoMark';
import { MSTicketButton } from '../ticket/MSTicketButton';
import { DownloadButton, SeasonDownloads } from '../DownloadControls';
import { OnlineSubsButton, OnlineSubsLine, OnlineSubsSheet, useOnlineSubs } from '../OnlineSubs';
import { canDownload, msKey, requestFromMS } from '../../lib/downloads';
import { useContextMenu } from '../ui/ContextMenu';
import { PosterArt } from '../PosterArt';
import { SectionHead, Shelf } from '../Shelf';
import { MSLibraryCard, MSPosterCard, MSThumbCard } from './MSCards';
import { fmtClock, fmtRuntime, linkRoute, msArt, routeFor, useImmersive, useMSActions, useMSItem, useMSNav, useMSOverridesVersion, type MSRoute } from './msCore';
import { useWindowFocused } from '../../lib/ticker';
import { t, useT, type MessageKey } from '../../i18n';
import type { ItemDetail, ItemPerson, MSFilter, MSLink, MSHome, MSItem, MSPerson, MSQuery, MSSort, MSSource, MSStream } from '../../types/app';

/* ---------- Hero ---------- */

const HERO_MS = 8000;

/** The top of a media server's home: featured films and series, one at a
 * time, crossfading, with their logos. */
export const MSHero: React.FC<{ items: MSItem[] }> = ({ items }) => {
  const tr = useT();
  const nav = useMSNav();
  const actions = useMSActions();
  const [index, setIndex] = useState(0);
  const [hovered, setPaused] = useState(false);
  // Behind another window (the player) it holds still: turning costs the
  // GPU a frame at every refresh, for nobody.
  const paused = !useWindowFocused() || hovered;
  const raw = items[index % Math.max(1, items.length)];
  const item = useMSItem(raw);
  useEffect(() => setIndex(0), [items.length]);
  useEffect(() => {
    if (paused || items.length < 2) return;
    const t = window.setTimeout(() => setIndex((i) => (i + 1) % items.length), HERO_MS);
    return () => window.clearTimeout(t);
  }, [index, paused, items.length]);
  if (!item) return null;
  const dur = item.runtimeSec ?? 0;
  const pos = item.played ? 0 : item.positionSec ?? 0;
  const progress = dur > 0 && pos > 30 ? pos / dur : 0;
  const step = (d: number) => setIndex((i) => (i + d + items.length) % items.length);

  return (
    <section
      className="home-hero relative mx-5 overflow-hidden rounded-[22px]"
      onMouseEnter={() => setPaused(true)}
      onMouseLeave={() => setPaused(false)}
      // A click anywhere on the picture opens the film, as on Jellyfin; the
      // buttons keep their own actions.
      onClick={(e) => {
        if ((e.target as HTMLElement).closest('button, a, input')) return;
        nav.push(routeFor(item));
      }}
    >
      {items.map((m, i) => (
        <div key={`${m.serverId}-${m.id}`} className="hero-slide absolute inset-0" data-on={i === index || undefined}>
          {m.backdropUrl ? <img src={m.backdropUrl} alt="" draggable={false} className="h-full w-full object-cover" /> : <PosterArt media={msArt(m)} aspect="wide" bare className="h-full w-full" />}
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
      <div className="relative flex flex-col justify-end px-10 pt-24 pb-7" style={{ height: 'min(58vh, 560px)', minHeight: 400 }}>
        <div key={item.id} className="hero-copy max-w-[620px]">
          {item.logoUrl ? (
            <img src={item.logoUrl} alt={item.name} draggable={false} className="mb-4 max-h-[110px] max-w-[min(420px,80%)] object-contain object-left" style={{ filter: 'drop-shadow(0 4px 18px rgba(0,0,0,0.45))' }} />
          ) : (
            <h2 className="mb-2 text-[36px] leading-[1.12] font-semibold tracking-[-0.02em] text-white" style={{ textShadow: '0 4px 24px rgba(0,0,0,0.4)' }}>
              {item.name}
            </h2>
          )}
          <HeroMeta item={item} />
          {item.overview && <p className="t-base mt-2.5 line-clamp-2 max-w-[580px] leading-[1.65] text-white/72">{item.overview}</p>}
          <div className="mt-5 flex items-center gap-2.5">
            <button type="button" className="resume-pill" onClick={() => void actions.play(item)} data-kubai-trigger>
              {progress > 0 && <span className="resume-fill" style={{ transform: `scaleX(${progress})` }} />}
              <span className="relative flex items-center gap-2">
                <Icon name="play" size={17} still />
                {progress > 0 ? tr('detail.resumeAt', { time: fmtClock(pos) }) : item.type === 'Series' ? tr('ms.playNextEp') : tr('common.play')}
              </span>
            </button>
            <IconButton icon="info" label={tr('home.detail')} size="lg" className="detail-glass" onClick={() => nav.push(routeFor(item))} />
            <IconButton icon="heart" label={item.favorite ? tr('detail.unfavorite') : tr('detail.favorite')} size="lg" className="detail-glass" on={item.favorite} onClick={() => actions.setFavorite(item, !item.favorite)} />
          </div>
        </div>
        {items.length > 1 && (
          <div className="mt-6 flex items-center gap-1.5">
            {items.map((m, i) => (
              <button key={`${m.serverId}-${m.id}`} type="button" aria-label={tr('home.heroSlide', { index: i + 1 })} onClick={() => setIndex(i)} className="hero-dot" data-on={i === index || undefined}>
                {i === index && !paused && <span className="hero-dot-fill" style={{ animationDuration: `${HERO_MS}ms` }} />}
              </button>
            ))}
          </div>
        )}
      </div>
    </section>
  );
};

/** Rating, year, the age rating in a frame, genres: no separators. */
const HeroMeta: React.FC<{ item: MSItem; dark?: boolean }> = ({ item, dark = true }) => {
  const tr = useT();
  return (
    <div className={`t-base flex flex-wrap items-center gap-x-3 gap-y-1 ${dark ? 'text-white/78' : ''}`} style={dark ? undefined : { color: 'var(--ink-2)' }}>
      {item.rating ? (
        <span className={`flex items-center gap-1 font-semibold ${dark ? 'text-white' : ''}`}>
          <Icon name="star" size={14} still color="#f5c518" />
          {item.rating.toFixed(1)}
        </span>
      ) : null}
      {item.type === 'Episode' && item.episodeLabel && <span className={`font-semibold ${dark ? 'text-white' : ''}`}>{item.episodeLabel}</span>}
      {item.year ? <span>{item.type === 'Series' && item.status === 'Continuing' ? tr('ms.yearContinuing', { year: item.year }) : item.year}</span> : null}
      {item.officialRating && <span className="ms-rating-frame">{item.officialRating}</span>}
      {item.runtimeSec && item.type !== 'Series' ? <span>{fmtRuntime(item.runtimeSec)}</span> : null}
      {item.type === 'Series' && item.childCount ? <span>{tr('detail.series.seasonsCount', { count: item.childCount })}</span> : null}
      {(item.genres?.length ?? 0) > 0 && <span>{item.genres.slice(0, 3).join(tr('common.listSep'))}</span>}
    </div>
  );
};

/* ---------- Home rows ---------- */

export const MSRow: React.FC<{ title: string; meta?: React.ReactNode; onMore?: () => void; kind: 'poster' | 'thumb' | 'library'; items: MSItem[]; showTime?: boolean; episodeTitles?: boolean; bleed?: number }> = ({ title, meta, onMore, kind, items, showTime, episodeTitles, bleed }) => {
  if (items.length === 0) return null;
  const w = kind === 'poster' ? 150 : kind === 'library' ? 290 : 310;
  return (
    <section>
      <SectionHead title={title} meta={meta} onMore={onMore} />
      <Shelf bleed={bleed}>
        {items.map((it, i) => (
          <div key={`${it.serverId}-${it.id}`} className="shrink-0" style={{ width: w }}>
            {kind === 'poster' ? <MSPosterCard item={it} index={i} /> : kind === 'library' ? <MSLibraryCard item={it} index={i} /> : <MSThumbCard item={it} index={i} showTime={showTime} episodeTitle={episodeTitles} />}
          </div>
        ))}
      </Shelf>
    </section>
  );
};

const TYPES_FOR: Record<string, string[]> = {
  movies: ['Movie'],
  tvshows: ['Series'],
  boxsets: ['BoxSet'],
  homevideos: ['Video'],
  musicvideos: ['MusicVideo'],
};

export function libraryTypes(view: MSItem): string[] {
  return TYPES_FOR[view.collectionType ?? ''] ?? ['Movie', 'Series'];
}

/** The rows of one media server's home (below its hero). */
export const MSHomeRows: React.FC<{ home: MSHome; showLibraries?: boolean }> = ({ home, showLibraries = true }) => {
  const tr = useT();
  const nav = useMSNav();
  const sid = home.serverId;
  return (
    <>
      {showLibraries && <MSRow title={tr('home.mediaCenter.myMedia')} meta={home.views.length} kind="library" items={home.views} />}
      <MSRow
        title={tr('home.continueWatching')}
        kind="thumb"
        items={home.resume}
        onMore={() => nav.push({ kind: 'list', serverId: sid, title: tr('home.continueWatching'), wide: true, query: { filters: ['resumable'], recursive: true, types: ['Movie', 'Episode', 'Video'], sortBy: 'played', sortOrder: 'desc' } })}
      />
      <MSRow title={tr('home.mediaCenter.nextUp')} kind="thumb" items={home.nextUp} showTime={false} onMore={() => nav.push({ kind: 'list', serverId: sid, title: tr('home.mediaCenter.nextUp'), wide: true, items: home.nextUp, query: {} })} />
      {home.latest.map((sh) => (
        <MSRow key={sh.view.id} title={tr('home.mediaCenter.recentlyAddedIn', { name: sh.view.name })} kind="poster" items={sh.items} onMore={() => nav.push({ kind: 'library', serverId: sid, view: sh.view })} />
      ))}
      <MSRow
        title={tr('nav.favorites')}
        kind="poster"
        items={home.favorites}
        onMore={() => nav.push({ kind: 'list', serverId: sid, title: tr('nav.favorites'), query: { filters: ['favorite'], recursive: true, types: ['Movie', 'Series', 'Episode'], sortBy: 'name' } })}
      />
    </>
  );
};

/* ---------- Detail pieces ---------- */

/** The detail pages' side padding. */
const PAD = 40;

const BackButton: React.FC<{ pad?: number }> = ({ pad = PAD }) => {
  const nav = useMSNav();
  if (nav.depth === 0) return null;
  return <StickyBack onBack={nav.back} pad={pad} />;
};

/** The film's backdrop, edge to edge from the top of the window, fading
 * into the page; the top bar floats over it. */
const Backdrop: React.FC<{ item: MSItem }> = ({ item }) => {
  const [loaded, setLoaded] = useState(false);
  return (
    <div className="ms-backdrop" aria-hidden="true">
      {item.backdropUrl ? (
        <img src={item.backdropUrl} alt="" draggable={false} onLoad={() => setLoaded(true)} className="detail-backdrop" data-loaded={loaded || undefined} />
      ) : item.posterUrl ? (
        <img src={item.posterUrl} alt="" draggable={false} className="ms-backdrop-poster" />
      ) : null}
      <div className="ms-backdrop-scrim" />
    </div>
  );
};

/** Opens a page elsewhere (IMDb, TMDB) in the browser. */
function openLink(url?: string) {
  if (url) void desktopBridge.openExternal(url).catch(() => {});
}

/** Rating, critics, year (a link to that year), the age rating, runtime and
 * when it would end, counts: no separators. */
const MetaLine: React.FC<{ item: MSItem; d: ItemDetail | null; counts?: string }> = ({ item, d, counts }) => {
  const tr = useT();
  const nav = useMSNav();
  const end = item.runtimeSec && item.type !== 'Series' ? new Date(Date.now() + Math.max(0, item.runtimeSec - (item.played ? 0 : item.positionSec ?? 0)) * 1000) : null;
  const critic = d?.criticRating ?? 0;
  return (
    <div className="t-base flex flex-wrap items-center gap-x-3.5 gap-y-1.5 text-white/80">
      {item.rating ? (
        <span className="flex items-center gap-1 font-semibold text-white" data-tip={tr('ms.communityRating')}>
          <Icon name="star" size={14} still color="#f5c518" />
          {item.rating.toFixed(1)}
        </span>
      ) : null}
      {critic > 0 && (
        <span className="flex items-center gap-1 font-semibold text-white" data-tip={tr('ms.criticRating')}>
          <TomatoMark fresh={critic >= 60} size={16} />
          {Math.round(critic)}%
        </span>
      )}
      {item.type === 'Episode' && item.episodeLabel && <span className="font-semibold text-white">{item.episodeLabel}</span>}
      {item.year ? (
        <button type="button" className="ms-meta-link" onClick={() => nav.push(linkRoute(item.serverId, 'year', String(item.year)))}>
          {item.type === 'Series' && item.status === 'Continuing' ? tr('ms.yearContinuing', { year: item.year }) : item.year}
        </button>
      ) : null}
      {item.officialRating && <span className="ms-rating-frame">{item.officialRating}</span>}
      {item.runtimeSec && item.type !== 'Series' ? <span>{fmtRuntime(item.runtimeSec)}</span> : null}
      {counts && <span>{counts}</span>}
      {end && <span className="text-white/55">{tr('ms.endsAt', { time: `${String(end.getHours()).padStart(2, '0')}:${String(end.getMinutes()).padStart(2, '0')}` })}</span>}
    </div>
  );
};

/** The playable source's features (4K, Dolby Vision, Atmos, 2.39:1). */
function useFeatures(d: ItemDetail | null, ver = 0): Feature[] {
  return useMemo(() => {
    const src = d?.sources?.[Math.min(ver, Math.max(0, (d?.sources?.length ?? 1) - 1))];
    return src ? featuresFromStreams(src.streams, `${src.name} ${src.path ?? ''}`) : [];
  }, [d, ver]);
}

/** Which version of a film plays: the one picked on its page (remembered
 * for that film), else the server's first. */
function useVersion(serverId: string, id: string, sources: MSSource[]): [number, (i: number) => void] {
  const key = `mpg.msVersion.${serverId}.${id}`;
  const [picks, setPicks] = useState<Record<string, string>>({});
  let pickId = picks[key];
  if (pickId === undefined) {
    try {
      pickId = localStorage.getItem(key) || '';
    } catch {
      pickId = '';
    }
  }
  const idx = Math.max(0, sources.findIndex((s) => s.id === pickId));
  const set = (i: number) => {
    const s = sources[i];
    if (!s) return;
    setPicks((p) => ({ ...p, [key]: s.id }));
    try {
      if (i === 0) localStorage.removeItem(key);
      else localStorage.setItem(key, s.id);
    } catch {
      /* private storage */
    }
  };
  return [idx, set];
}

/** A version's name as the server gives it ("2160p", the file's title). */
function versionName(s: MSSource, i: number): string {
  return s.name || t('ms.versionN', { n: i + 1 });
}

const ActionButtons: React.FC<{ item: MSItem; playLabel?: string; progress?: number; resumeAt?: number; sources?: MSSource[]; ver?: number; onVer?: (i: number) => void }> = ({
  item,
  playLabel,
  progress = 0,
  resumeAt = 0,
  sources = [],
  ver = 0,
  onVer,
}) => {
  const tr = useT();
  const actions = useMSActions();
  const menu = useContextMenu();
  const { servers } = useApp();
  // The picked version plays (another file of the same film); the first is the server's default.
  const source = sources.length > 1 ? sources[ver] : undefined;
  const play = (opts?: { fromStart?: boolean; blurayMenu?: boolean }) => void actions.play(item, { ...opts, source });
  const file = sources[ver] ?? sources[0];
  const isEp = item.type === 'Episode';
  const subs = useOnlineSubs(
    (item.type === 'Movie' || isEp) && item.media && !file?.disc
      ? {
          serverId: item.serverId,
          path: item.media.path,
          itemId: item.id,
          file: (file?.path || '').split(/[\\/]/).pop() ?? '',
          title: (isEp ? item.seriesName : item.name) || item.name,
          originalTitle: isEp ? '' : item.originalTitle ?? '',
          year: isEp ? 0 : item.year ?? 0,
          season: isEp ? item.parentIndex ?? 0 : 0,
          episode: isEp ? item.index ?? 0 : 0,
          durationSec: item.runtimeSec ?? 0,
        }
      : null,
  );
  return (
    <>
    <div className="mt-6 flex items-center gap-2.5">
      <button type="button" className="resume-pill" onClick={() => play()} data-kubai-trigger>
        {progress > 0 && <span className="resume-fill" style={{ transform: `scaleX(${progress})` }} />}
        <span className="relative flex items-center gap-2">
          <Icon name="play" size={17} still />
          {playLabel ?? (progress > 0 ? tr('detail.resumeAt', { time: fmtClock(resumeAt) }) : tr('common.play'))}
        </span>
      </button>
      {sources.length > 1 && onVer && (
        <button
          type="button"
          className="version-pill"
          data-tip={tr('ms.chooseVersion')}
          onClick={(e) =>
            menu.openAt(e.currentTarget, () =>
              sources.map((s, i) => ({ label: versionName(s, i), icon: (i === ver ? 'circle-check' : s.disc ? 'disc' : 'film') as 'film', kbd: fmtBytes(s.size) || undefined, onSelect: () => onVer(i) })),
            )
          }
        >
          <span className="truncate">{versionName(sources[ver], ver)}</span>
          <Icon name="chevron-down" size={15} still />
        </button>
      )}
      {sources[ver]?.disc && <IconButton icon="disc" label={tr('detail.openBlurayMenu')} size="lg" className="detail-glass" onClick={() => play({ blurayMenu: true })} />}
      {progress > 0 && <IconButton icon="rewind" label={tr('detail.fromStart')} size="lg" className="detail-glass" onClick={() => play({ fromStart: true })} />}
      <IconButton icon="circle-check" label={item.played ? tr('ms.markUnplayed') : tr('ms.markPlayed')} size="lg" className="detail-glass" on={item.played} onClick={() => actions.setPlayed(item, !item.played)} />
      <IconButton icon="heart" label={item.favorite ? tr('detail.unfavorite') : tr('detail.favorite')} size="lg" className="detail-glass" on={item.favorite} onClick={() => actions.setFavorite(item, !item.favorite)} />
      {(item.type === 'Movie' || item.type === 'Episode') && <MSTicketButton item={item} />}
      <OnlineSubsButton subs={subs} />
      {item.media && canDownload(msKey(item), servers) && <DownloadButton k={msKey(item)} request={() => requestFromMS(item)} className="detail-glass" />}
      <IconButton glyph="more" label={tr('common.more')} size="lg" className="detail-glass" onClick={(e) => menu.openAt(e.currentTarget, () => actions.menu(item))} />
    </div>
    <OnlineSubsLine subs={subs} inside={file?.streams.filter((s) => s.type === 'Subtitle').length} />
    <OnlineSubsSheet subs={subs} onPlay={() => play()} />
    </>
  );
};

/** The top of a detail page: the title (or its logo) over the backdrop.
 * Under a logo the name is still there as plain text, with the original
 * title when it differs, both selectable and copyable. */
const DetailHero: React.FC<{ item: MSItem; title: string; original?: string | null; above?: React.ReactNode; children: React.ReactNode }> = ({ item, title, original, above, children }) => {
  const tr = useT();
  const orig = original && original !== title ? original : '';
  return (
    <div className="relative z-[1] flex flex-col" style={{ minHeight: 'min(66vh, 680px)', padding: `8px ${PAD}px 30px` }}>
      <div className="h-10" />
      <div className="flex-1" />
      <div className="max-w-[720px]">
        {above}
        {item.logoUrl ? (
          <>
            <img src={item.logoUrl} alt={title} draggable={false} className="detail-logo mb-3 max-h-[130px] max-w-[min(460px,80%)] object-contain object-left" />
            <div className="ms-names t-base mb-3.5 font-medium text-white/80">
              <CopyName text={title} />
              {orig && <CopyName text={orig} label={tr('detail.copyOriginal')} className="text-white/55" />}
            </div>
          </>
        ) : (
          <>
            <h1 className="detail-title mb-2 text-[44px] leading-[1.08] font-semibold tracking-[-0.02em] text-white">
              <CopyName text={title} />
            </h1>
            {orig && (
              <div className="ms-names t-base mb-3.5 font-medium text-white/60">
                <CopyName text={orig} label={tr('detail.copyOriginal')} />
              </div>
            )}
            {!orig && <div className="mb-1.5" />}
          </>
        )}
        {children}
      </div>
    </div>
  );
};

/** The overview, with the tagline over it. Text that doesn't fit in five
 * lines opens on demand: whether it fits is measured at the column's real
 * width (and again when the window resizes), so a text that already shows
 * whole never gets a 展开全文 that changes nothing. */
export const Overview: React.FC<{ tagline?: string; text?: string | null }> = ({ tagline, text }) => {
  const tr = useT();
  const [open, setOpen] = useState(false);
  const [clamped, setClamped] = useState(false);
  const ref = useRef<HTMLParagraphElement | null>(null);
  useEffect(() => {
    const el = ref.current;
    if (!el || open) return;
    const measure = () => setClamped(el.scrollHeight > el.clientHeight + 2);
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [text, open]);
  if (!tagline && !text) return null;
  return (
    <section className="ms-overview">
      {tagline && <div className="t-lg mb-2.5 font-semibold">{tagline}</div>}
      {text && (
        <p ref={ref} className={`t-base leading-[1.8] ${open ? '' : 'line-clamp-5'}`} style={{ color: 'var(--ink-2)' }}>
          {text}
        </p>
      )}
      {(clamped || open) && (
        <button type="button" className="ms-meta-link t-xs mt-1.5 font-semibold" onClick={() => setOpen((v) => !v)}>
          {open ? tr('common.collapse') : tr('common.expandFull')}
        </button>
      )}
    </section>
  );
};

/** A name you can select or copy in one click (Jellyfin's titles are often
 * stylised; the plain text is what you'd search for). */
export const CopyName: React.FC<{ text: string; className?: string; label?: string }> = ({ text, className = '', label }) => {
  const tr = useT();
  const { showToast } = useApp();
  const tip = label ?? tr('detail.copyName');
  return (
    <span className={`copy-name ${className}`}>
      <span className="copy-name-text">{text}</span>
      <button
        type="button"
        className="copy-name-btn"
        aria-label={tip}
        data-tip={tip}
        onClick={() => {
          void navigator.clipboard
            .writeText(text)
            .then(() => showToast(tr('detail.copiedValue', { text })))
            .catch(() => showToast(tr('common.copyFailed')));
        }}
      >
        <Icon name="copy" size={14} still />
      </button>
    </span>
  );
};

/** The column beside the overview: crew, genres, studios, tags, dates,
 * pages elsewhere — every name leads to its list. */
/** The short facts that sit beside the overview (two columns of names and
 * dates); the long ones (studios, tags, links) run full width under it. */
const SIDE_FACTS = new Set(['director', 'writer', 'genre', 'premiere', 'status']);

/** Whether the item has any of the short facts (decides the two-column
 * layout before rendering). */
function hasSideFacts(item: MSItem, d: ItemDetail | null): boolean {
  return Boolean(
    (d?.people ?? []).some((p) => p.type === 'Director' || p.type === 'Writer') ||
      item.genres.length ||
      d?.genreLinks?.length ||
      d?.studioLinks?.length ||
      d?.premiereDate ||
      item.premiereDate ||
      (item.type === 'Series' && item.status) ||
      d?.dateAdded ||
      d?.tags?.length ||
      d?.externalLinks?.length,
  );
}

const Facts: React.FC<{ item: MSItem; d: ItemDetail | null; part?: 'side' | 'rest' | 'all' }> = ({ item, d, part = 'all' }) => {
  const tr = useT();
  const nav = useMSNav();
  const [allTags, setAllTags] = useState(false);
  const sid = item.serverId;
  const crew = (type: string) => (d?.people ?? []).filter((p) => p.type === type).slice(0, 4);
  const personLink = (p: { id?: string; name: string; imageUrl?: string }) =>
    p.id ? (
      <button key={p.id + p.name} type="button" className="ms-meta-link" onClick={() => nav.push({ kind: 'person', serverId: sid, id: p.id!, name: p.name, imageUrl: p.imageUrl })}>
        {p.name}
      </button>
    ) : (
      <span key={p.name}>{p.name}</span>
    );
  const rows: [string, string, React.ReactNode][] = [];
  const directors = crew('Director');
  const writers = crew('Writer');
  if (directors.length) rows.push(['director', tr('ms.factDirector'), <span className="flex flex-wrap gap-x-2.5">{directors.map(personLink)}</span>]);
  if (writers.length) rows.push(['writer', tr('ms.factWriter'), <span className="flex flex-wrap gap-x-2.5">{writers.map(personLink)}</span>]);
  const genres: MSLink[] = d?.genreLinks?.length ? d.genreLinks : item.genres.map((g) => ({ name: g }));
  if (genres.length)
    rows.push([
      'genre',
      tr('ms.factGenre'),
      <span className="flex flex-wrap gap-1.5">
        {genres.map((g) => (
          <button key={g.name} type="button" className="ms-chip" onClick={() => nav.push(linkRoute(sid, 'genre', g.name, g.id))}>
            {g.name}
          </button>
        ))}
      </span>,
    ]);
  if (d?.studioLinks?.length)
    rows.push([
      'studio',
      tr('ms.factStudio'),
      <span className="flex flex-wrap gap-x-2.5">
        {d.studioLinks.slice(0, 3).map((s) => (
          <button key={s.name} type="button" className="ms-meta-link" onClick={() => nav.push(linkRoute(sid, 'studio', s.name, s.id))}>
            {s.name}
          </button>
        ))}
      </span>,
    ]);
  const premiere = d?.premiereDate || item.premiereDate;
  if (premiere) rows.push(['premiere', item.type === 'Series' ? tr('ms.factPremiere') : item.type === 'Episode' ? tr('ms.factAired') : tr('ms.factRelease'), d?.endDate && item.type === 'Series' ? tr('ms.dateRange', { start: premiere, end: d.endDate }) : premiere]);
  if (item.type === 'Series' && item.status) rows.push(['status', tr('ms.factStatus'), item.status === 'Continuing' ? tr('ms.statusContinuing') : item.status === 'Ended' ? tr('ms.statusEnded') : item.status]);
  if (d?.dateAdded) rows.push(['dateAdded', tr('ms.factDateAdded'), d.dateAdded]);
  if (d?.tags?.length)
    rows.push([
      'tags',
      tr('ms.factTags'),
      <span className="flex flex-wrap gap-1.5">
        {(allTags ? d.tags : d.tags.slice(0, 6)).map((tag) => (
          <button key={tag} type="button" className="ms-chip ms-chip-tag" onClick={() => nav.push(linkRoute(sid, 'tag', tag))}>
            {tag}
          </button>
        ))}
        {!allTags && d.tags.length > 6 && (
          <button type="button" className="ms-chip ms-chip-tag" onClick={() => setAllTags(true)}>
            +{d.tags.length - 6}
          </button>
        )}
      </span>,
    ]);
  const shown = part === 'all' ? rows : rows.filter(([id]) => SIDE_FACTS.has(id) === (part === 'side'));
  const links = part === 'side' ? [] : d?.externalLinks ?? [];
  if (!shown.length && !links.length) return null;
  return (
    <section className={part === 'side' ? 'ms-facts ms-facts-side' : 'ms-facts'}>
      {shown.map(([id, k, v]) => (
        <div key={id} className={id === 'tags' ? 'ms-fact ms-fact-wide' : 'ms-fact'}>
          <div className="t-xs mb-1.5" style={{ color: 'var(--ink-3)' }}>
            {k}
          </div>
          <div className="t-base min-w-0">{v}</div>
        </div>
      ))}
      {links.length > 0 && (
        <div className="ms-fact-wide flex flex-wrap gap-1.5">
          {links.map((l) => (
            <button key={l.name} type="button" className="ms-link-btn" onClick={() => openLink(l.url)} data-tip={l.url}>
              {l.name}
              <Glyph name="arrow-up-right" size={11} strokeWidth={2} />
            </button>
          ))}
        </div>
      )}
    </section>
  );
};

/** The cast and crew, a row of faces; each opens their page. */
const People: React.FC<{ serverId: string; d: ItemDetail | null }> = ({ serverId, d }) => {
  const tr = useT();
  const nav = useMSNav();
  if (!d || d.people.length === 0) return null;
  const roleOf = (p: ItemPerson) => p.role || (p.type === 'Director' ? tr('detail.roleDirector') : p.type === 'Writer' ? tr('detail.roleWriter') : p.type === 'Producer' ? tr('detail.roleProducer') : p.type === 'Composer' ? tr('detail.roleComposer') : '');
  return (
    <section>
      <SectionHead title={tr('detail.castAndCrew')} meta={d.people.length} />
      <Shelf gap={18} bleed={PAD}>
        {d.people.map((p, i) => (
          <button
            key={`${p.id ?? p.name}-${i}`}
            type="button"
            disabled={!p.id}
            onClick={() => p.id && nav.push({ kind: 'person', serverId, id: p.id, name: p.name, imageUrl: p.imageUrl })}
            className="ms-person anim-item w-[104px] shrink-0 text-center"
            style={{ '--i': Math.min(i, 12) } as React.CSSProperties}
          >
            <span className="ms-person-face mx-auto block h-[96px] w-[96px] overflow-hidden rounded-full">
              {p.imageUrl ? (
                <img src={p.imageUrl} alt="" loading="lazy" draggable={false} className="h-full w-full object-cover" />
              ) : (
                <span className="flex h-full w-full items-center justify-center text-[24px] font-semibold" style={{ color: 'var(--ink-3)' }}>
                  {p.name.slice(0, 1)}
                </span>
              )}
            </span>
            <span className="t-xs mt-2.5 block truncate font-semibold">{p.name}</span>
            <span className="t-xs block truncate" style={{ color: 'var(--ink-3)' }}>
              {roleOf(p)}
            </span>
          </button>
        ))}
      </Shelf>
    </section>
  );
};

/* ---------- Media information (the server's own) ---------- */

function fmtBytes(n?: number): string {
  if (!n) return '';
  if (n >= 1024 ** 3) return `${(n / 1024 ** 3).toFixed(2)} GB`;
  return `${(n / 1024 ** 2).toFixed(0)} MB`;
}
function fmtRate(bps?: number): string {
  if (!bps) return '';
  return bps >= 1_000_000 ? `${(bps / 1_000_000).toFixed(1)} Mbps` : `${Math.round(bps / 1000)} kbps`;
}
function rangeOf(s: MSStream): string {
  const t = (s.videoRangeType || s.videoRange || '').toLowerCase();
  const transfer = (s.colorTransfer || '').toLowerCase().includes('2084') ? 'pq' : (s.colorTransfer || '').toLowerCase().includes('b67') ? 'hlg' : s.colorTransfer || '';
  const dv = s.dvProfile || (t.includes('dovi') ? 8 : 0);
  return dynamicRangeFull(t.includes('hdr10plus') ? 'HDR10+' : t.includes('hdr') ? 'HDR10' : t.includes('hlg') ? 'HLG' : t ? 'SDR' : '', dv, transfer || (t.includes('hdr') ? 'pq' : ''));
}
function channelsText(s: MSStream): string {
  const n = s.channels ?? 0;
  if (n >= 8) return t('media.ch71');
  if (n === 7) return t('media.ch61');
  if (n === 6) return t('media.ch51');
  if (n === 2) return t('media.chStereo');
  if (n === 1) return t('media.chMono');
  return s.channelLayout || (n ? t('media.chN', { n }) : '');
}

const StreamCard: React.FC<{ s: MSStream }> = ({ s }) => {
  const tr = useT();
  const rows: [string, string][] = [];
  if (s.type === 'Video') {
    rows.push([tr('ms.streamCodec'), videoCodecFull(s.codec, s.profile)]);
    if (s.width && s.height) rows.push([tr('ms.streamRes'), `${s.width} × ${s.height}`]);
    const r = ratioOf(s.width ?? 0, s.height ?? 0, s.aspectRatio);
    rows.push([tr('ms.streamAspect'), r?.label ?? (s.aspectRatio || '16:9')]);
    rows.push([tr('ms.streamRange'), rangeOf(s)]);
    if (s.bitDepth) rows.push([tr('ms.streamBitDepth'), `${s.bitDepth} bit`]);
    if (s.colorPrimaries) rows.push([tr('ms.streamGamut'), primariesFull(s.colorPrimaries.replace(/^bt/i, 'BT.'))]);
    if (s.frameRate) rows.push([tr('ms.streamFps'), `${s.frameRate} fps`]);
    if (s.bitRate) rows.push([tr('ms.streamBitrate'), fmtRate(s.bitRate)]);
  } else if (s.type === 'Audio') {
    rows.push([tr('ms.streamCodec'), audioCodecFull(s.codec, s.profile || s.title)]);
    const ch = channelsText(s);
    if (ch) rows.push([tr('ms.streamChannels'), s.channelLayout && ch !== s.channelLayout ? tr('ms.streamChannelsWithLayout', { ch, layout: s.channelLayout }) : ch]);
    if (s.sampleRate) rows.push([tr('ms.streamSampleRate'), `${Math.round(s.sampleRate / 100) / 10} kHz`]);
    if (s.bitRate) rows.push([tr('ms.streamBitrate'), fmtRate(s.bitRate)]);
  } else {
    rows.push([tr('ms.streamFormat'), subCodecFull(s.codec)]);
  }
  const flags = [s.isDefault && tr('media.flagDefault'), s.isForced && tr('media.flagForced'), s.isExternal && tr('media.flagExternal')].filter(Boolean) as string[];
  const lang = s.language ? langName(s.language) : '';
  const head = s.title || (s.type === 'Video' ? tr('ms.streamVideo') : lang || (s.type === 'Audio' ? tr('ms.streamAudio') : tr('ms.streamSub')));
  return (
    <div className="ms-stream">
      <div className="mb-2 flex items-center gap-2">
        <span className="t-base min-w-0 flex-1 truncate font-semibold" title={s.displayTitle || head}>
          {head}
        </span>
        {lang && head !== lang && <span className="ms-stream-flag">{lang}</span>}
        {flags.map((f) => (
          <span key={f} className="ms-stream-flag">
            {f}
          </span>
        ))}
      </div>
      <div className="space-y-1">
        {rows.map(([k, v]) => (
          <div key={k} className="grid grid-cols-[100px_minmax(0,1fr)] gap-2">
            <span className="t-xs" style={{ color: 'var(--ink-3)' }}>
              {k}
            </span>
            <span className="t-xs t-num min-w-0 break-words">{v}</span>
          </div>
        ))}
      </div>
    </div>
  );
};

/** The versions' streams. With pick/onPick the page's version choice is shown
 * (and changed) here; without, the section keeps its own. */
export const MediaInfo: React.FC<{ d: Pick<ItemDetail, 'sources'> | null; pick?: number; onPick?: (i: number) => void }> = ({ d, pick: pickProp, onPick }) => {
  const tr = useT();
  const [ownPick, setOwnPick] = useState(0);
  const pick = pickProp ?? ownPick;
  const setPick = onPick ?? setOwnPick;
  const sources = d?.sources ?? [];
  if (!sources.length) return null;
  const src = sources[Math.min(pick, sources.length - 1)];
  const video = src.streams.filter((s) => s.type === 'Video');
  const audio = src.streams.filter((s) => s.type === 'Audio');
  const subs = src.streams.filter((s) => s.type === 'Subtitle');
  const file = (src.path || '').split(/[\\/]/).pop() || src.name;
  const facts = [containerFull(src.container), fmtBytes(src.size), fmtRate(src.bitrate)].filter(Boolean);
  return (
    <section>
      <SectionHead title={tr('detail.mediaInfo')} meta={sources.length > 1 ? tr('ms.versionsCount', { count: sources.length }) : undefined} />
      {sources.length > 1 && (
        <div className="mb-3 flex flex-wrap gap-1.5">
          {sources.map((s, i) => (
            <button key={s.id || i} type="button" className="season-pill" data-on={i === pick || undefined} onClick={() => setPick(i)}>
              {s.name || tr('ms.versionN', { n: i + 1 })}
            </button>
          ))}
        </div>
      )}
      <div className="ms-source">
        <div className="mb-4 flex flex-wrap items-center gap-x-4 gap-y-1">
          <span className="t-base min-w-0 max-w-full truncate font-semibold" title={file}>
            {file}
          </span>
          <span className="t-xs t-num flex flex-wrap gap-x-3" style={{ color: 'var(--ink-3)' }}>
            {facts.map((f) => (
              <span key={f}>{f}</span>
            ))}
          </span>
        </div>
        <div className="grid gap-3" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(260px, 1fr))' }}>
          {video.map((s) => (
            <StreamCard key={`v${s.index}`} s={s} />
          ))}
          {audio.map((s) => (
            <StreamCard key={`a${s.index}`} s={s} />
          ))}
        </div>
        {subs.length > 0 && (
          <div className="mt-4">
            <div className="t-xs mb-2 font-semibold" style={{ color: 'var(--ink-3)' }}>
              {tr('ms.subtitlesCount', { count: subs.length })}
            </div>
            <div className="flex flex-wrap gap-1.5">
              {subs.map((s) => (
                <span key={`s${s.index}`} className="ms-sub-chip" data-tip={[subCodecFull(s.codec), s.isForced ? tr('media.flagForced') : '', s.isExternal ? tr('media.flagExternal') : '', s.isDefault ? tr('media.flagDefault') : ''].filter(Boolean).join(tr('common.commaSep'))}>
                  {s.title || (s.language ? langName(s.language) : tr('ms.unknownLang'))}
                  <span className="ms-sub-codec">{(s.codec || '').toUpperCase().replace('SUBRIP', 'SRT').replace('HDMV_PGS_SUBTITLE', 'PGS')}</span>
                </span>
              ))}
            </div>
          </div>
        )}
      </div>
    </section>
  );
};

function useDetail(serverId: string, id: string, after = 0) {
  const { isDesktop } = useApp();
  const [d, setD] = useState<ItemDetail | null>(null);
  useEffect(() => {
    if (!isDesktop) return;
    let alive = true;
    desktopBridge
      .mediaServerDetail(serverId, id)
      .then((r) => alive && setD(r))
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [serverId, id, isDesktop, after]);
  return d;
}

function useMSFetch<T>(fn: () => Promise<T>, deps: React.DependencyList, initial: T): [T, boolean, string | null, () => void] {
  const [v, setV] = useState<T>(initial);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [tick, setTick] = useState(0);
  useEffect(() => {
    let alive = true;
    setLoading(true);
    setError(null);
    fn()
      .then((r) => alive && setV(r))
      .catch((e) => alive && setError(errorMessage(e)))
      .finally(() => alive && setLoading(false));
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [...deps, tick]);
  return [v, loading, error, () => setTick((t) => t + 1)];
}

/** Refetches when playback ended (the history moved), so resume points and
 * watched marks follow what was just played. */
function useAfterPlayback(): number {
  const { history } = useApp();
  return history[0]?.playedAt ?? 0;
}

const DetailSkeleton: React.FC = () => (
  <div className="relative" style={{ padding: `0 ${PAD}px` }}>
    <div className="flex flex-col justify-end gap-3" style={{ minHeight: 'min(66vh, 680px)', paddingBottom: 30 }}>
      <div className="skeleton h-12 w-[360px] rounded-xl" />
      <div className="skeleton h-5 w-[280px] rounded-lg" />
      <div className="skeleton mt-4 h-[46px] w-[180px] rounded-full" />
    </div>
  </div>
);

/** Under the hero: the story, then its facts in a grid across the page
 * (a column beside a short story left a hole under it). */
/**
 * The overview with the short facts (director, genres, dates) beside it, so
 * a short overview doesn't leave an empty band on its right and a long one
 * keeps a readable line length; the long facts (studios, tags, links) run
 * full width below. Narrow windows stack everything.
 */
const DetailColumns: React.FC<{ left: React.ReactNode; item: MSItem; d: ItemDetail | null; hasLeft: boolean }> = ({ left, item, d, hasLeft }) => {
  if (!hasLeft || !hasSideFacts(item, d)) {
    return (
      <div className="space-y-8">
        {hasLeft && <div className="min-w-0 max-w-[880px] space-y-5">{left}</div>}
        <Facts item={item} d={d} />
      </div>
    );
  }
  return (
    <div className="space-y-8">
      <div className="ms-detail-cols">
        <div className="min-w-0 max-w-[880px] space-y-5">{left}</div>
        <Facts item={item} d={d} part="side" />
      </div>
    </div>
  );
};

/** The long facts (studios, date added, tags, links pages elsewhere), below
 * the cast when the short ones sit beside the overview. */
const LaterFacts: React.FC<{ item: MSItem; d: ItemDetail | null; hasLeft: boolean }> = ({ item, d, hasLeft }) =>
  hasLeft && hasSideFacts(item, d) ? <Facts item={item} d={d} part="rest" /> : null;

/* ---------- A film or an episode ---------- */

export const MSItemPage: React.FC<{ serverId: string; id: string; seed?: MSItem }> = ({ serverId, id, seed }) => {
  const tr = useT();
  useImmersive();
  const nav = useMSNav();
  const after = useAfterPlayback();
  const [fetched] = useMSFetch(() => desktopBridge.msItem(serverId, id), [serverId, id, after], seed ?? null);
  const item = useMSItem(fetched ?? seed ?? null);
  const d = useDetail(serverId, id, after);
  const [ver, setVer] = useVersion(serverId, id, d?.sources ?? []);
  const features = useFeatures(d, ver);
  const [similar] = useMSFetch(() => (item?.type === 'Episode' ? Promise.resolve([] as MSItem[]) : desktopBridge.msSimilar(serverId, id)), [serverId, id, item?.type], [] as MSItem[]);
  const [siblings] = useMSFetch(
    () => (item?.type === 'Episode' && item.seriesId ? desktopBridge.msEpisodes(serverId, item.seriesId, item.seasonId || '') : Promise.resolve([] as MSItem[])),
    [serverId, item?.seriesId, item?.seasonId, after],
    [] as MSItem[],
  );
  if (!item) return <DetailSkeleton />;
  const dur = item.runtimeSec ?? 0;
  const pos = item.played ? 0 : item.positionSec ?? 0;
  const progress = dur > 0 && pos > 30 && pos < dur - 20 ? pos / dur : 0;
  const isEp = item.type === 'Episode';
  const openSeries = () => item.seriesId && nav.push({ kind: 'series', serverId, id: item.seriesId, seasonId: item.seasonId || undefined });

  return (
    <div className="ms-detail relative min-h-full">
      <BackButton />
      <Backdrop item={item} />
      <DetailHero
        item={item}
        title={isEp ? item.seriesName || item.name : item.name}
        original={isEp ? undefined : item.originalTitle}
        above={
          isEp && item.logoUrl ? null : isEp && item.seriesName ? (
            <button type="button" className="ms-meta-link t-base mb-2 font-semibold text-white/80" onClick={openSeries}>
              {item.seasonName || ''}
            </button>
          ) : null
        }
      >
        {isEp && <div className="t-xl mb-2 font-semibold text-white">{item.name}</div>}
        <MetaLine item={item} d={d} />
        <FeatureBadges features={features} className="mt-3.5 text-white" />
        <ActionButtons item={item} progress={progress} resumeAt={pos} sources={d?.sources} ver={ver} onVer={setVer} />
      </DetailHero>
      <div className="relative z-[1] space-y-11" style={{ padding: `0 ${PAD}px 80px` }}>
        <DetailColumns
          item={item}
          d={d}
          hasLeft={Boolean(d?.tagline || item.overview || (isEp && item.seriesId))}
          left={
            <>
              <Overview tagline={d?.tagline} text={item.overview} />
              {isEp && item.seriesId && (
                <Button icon="tv" onClick={openSeries}>
                  {tr('ms.viewWholeSeries')}
                </Button>
              )}
            </>
          }
        />
        {isEp && siblings.length > 1 && <MSRow title={item.seasonName || tr('ms.thisSeason')} meta={tr('detail.series.episodesCount', { count: siblings.length })} kind="thumb" items={siblings} episodeTitles bleed={PAD} />}
        <People serverId={serverId} d={d} />
        <LaterFacts item={item} d={d} hasLeft={Boolean(d?.tagline || item.overview || (isEp && item.seriesId))} />
        <MediaInfo d={d} pick={ver} onPick={setVer} />
        <MSRow title={tr('ms.similar')} kind="poster" items={similar} bleed={PAD} />
      </div>
    </div>
  );
};

/* ---------- A series ---------- */

export const MSSeriesPage: React.FC<{ serverId: string; id: string; seed?: MSItem; seasonId?: string }> = ({ serverId, id, seed, seasonId }) => {
  const tr = useT();
  useImmersive();
  const after = useAfterPlayback();
  const [fetched] = useMSFetch(() => desktopBridge.msItem(serverId, id), [serverId, id, after], seed ?? null);
  const item = useMSItem(fetched ?? seed ?? null);
  const d = useDetail(serverId, id, after);
  const [seasons, seasonsLoading] = useMSFetch(() => desktopBridge.msSeasons(serverId, id), [serverId, id, after], [] as MSItem[]);
  const [nextUp] = useMSFetch(() => desktopBridge.msNextUp(serverId, id), [serverId, id, after], null as MSItem | null);
  const [similar] = useMSFetch(() => desktopBridge.msSimilar(serverId, id), [serverId, id], [] as MSItem[]);
  const [season, setSeason] = useState<string>(seasonId ?? '');
  useEffect(() => {
    if (season || seasons.length === 0) return;
    // Open on the season of the next episode, else the first real season.
    const pick = seasons.find((s) => s.id === nextUp?.seasonId) ?? seasons.find((s) => (s.index ?? 0) > 0) ?? seasons[0];
    setSeason(pick.id);
  }, [seasons, nextUp, season]);
  const [episodes, epLoading] = useMSFetch(() => (season ? desktopBridge.msEpisodes(serverId, id, season) : Promise.resolve([] as MSItem[])), [serverId, id, season, after], [] as MSItem[]);
  // The next episode's own streams make the series' badges.
  const nuDetail = useDetail(serverId, nextUp?.id || episodes[0]?.id || id, after);
  const features = useFeatures(nextUp || episodes[0] ? nuDetail : null);
  const { servers } = useApp();
  const downloadable = canDownload({ serverId, path: '' }, servers);

  if (!item) return <DetailSkeleton />;
  const nu = nextUp;
  const nuDur = nu?.runtimeSec ?? 0;
  const nuPos = nu && !nu.played ? nu.positionSec ?? 0 : 0;
  const progress = nuDur > 0 && nuPos > 30 ? nuPos / nuDur : 0;
  const playLabel = nu ? (progress > 0 ? tr('detail.series.continueEp', { code: nu.episodeLabel ?? '' }) : tr('detail.series.playEp', { code: nu.episodeLabel ?? '' })).trim() : tr('common.play');
  const realSeasons = seasons.filter((s) => (s.index ?? 0) > 0).length || d?.seasonCount || item.childCount || 0;
  const epCount = d?.episodeCount || item.episodeCount || 0;
  const counts = [realSeasons ? tr('detail.series.seasonsCount', { count: realSeasons }) : '', epCount ? tr('detail.series.episodesCount', { count: epCount }) : ''].filter(Boolean).join(' ');
  const current = seasons.find((s) => s.id === season);

  return (
    <div className="ms-detail relative min-h-full">
      <BackButton />
      <Backdrop item={item} />
      <DetailHero item={item} title={item.name} original={item.originalTitle}>
        <MetaLine item={item} d={d} counts={counts} />
        <FeatureBadges features={features} className="mt-3.5 text-white" />
        <ActionButtons item={nu ? { ...item, media: undefined } : item} playLabel={playLabel} progress={progress} />
      </DetailHero>

      <div className="relative z-[1] space-y-11" style={{ padding: `0 ${PAD}px 80px` }}>
        <DetailColumns item={item} d={d} hasLeft={Boolean(d?.tagline || item.overview)} left={<Overview tagline={d?.tagline} text={item.overview} />} />
        <section>
          <div className="mb-4 flex flex-wrap items-center gap-2">
            {seasonsLoading && seasons.length === 0 ? (
              <div className="skeleton h-8 w-[260px] rounded-full" />
            ) : (
              seasons.map((s) => (
                <button key={s.id} type="button" className="season-pill" data-on={season === s.id || undefined} onClick={() => setSeason(s.id)}>
                  {s.name}
                  {(s.unplayedCount ?? 0) > 0 && <span className="season-count">{s.unplayedCount}</span>}
                </button>
              ))
            )}
            {current && (current.childCount ?? 0) > 0 && (
              <span className="t-xs t-num ml-1" style={{ color: 'var(--ink-3)' }}>
                {tr('detail.series.watchedOf', { done: episodes.filter((e) => e.played).length, total: current.childCount ?? 0 })}
              </span>
            )}
            {downloadable && (
              <div className="ml-auto">
                <SeasonDownloads eps={episodes.filter((e) => e.media).map((e) => ({ k: msKey(e), req: () => requestFromMS(e), watched: e.played }))} />
              </div>
            )}
          </div>
          <div className="space-y-1.5">
            {epLoading && episodes.length === 0
              ? Array.from({ length: 4 }).map((_, i) => <div key={i} className="skeleton h-[118px] rounded-[16px]" />)
              : episodes.map((ep, i) => <EpisodeRow key={ep.id} item={ep} index={i} downloadable={downloadable} />)}
          </div>
        </section>
        <People serverId={serverId} d={d} />
        <LaterFacts item={item} d={d} hasLeft={Boolean(d?.tagline || item.overview)} />
        <MSRow title={tr('ms.similar')} kind="poster" items={similar} bleed={PAD} />
      </div>
    </div>
  );
};

const EpisodeRow: React.FC<{ item: MSItem; index: number; downloadable?: boolean }> = ({ item: raw, index, downloadable }) => {
  const tr = useT();
  const item = useMSItem(raw);
  const nav = useMSNav();
  const actions = useMSActions();
  const menu = useContextMenu();
  const open = () => nav.push(routeFor(item));
  const dur = item.runtimeSec ?? 0;
  const pos = item.played ? 0 : item.positionSec ?? 0;
  const img = item.thumbUrl || item.backdropUrl;
  return (
    <div
      role="button"
      tabIndex={0}
      onClick={open}
      onKeyDown={(e) => e.key === 'Enter' && open()}
      onContextMenu={(e) => menu.open(e, () => actions.menu(item, open))}
      className="episode-row anim-item group flex gap-4 rounded-[16px] p-2.5"
      style={{ '--i': Math.min(index, 12) } as React.CSSProperties}
    >
      <div className="relative aspect-video w-[200px] shrink-0 overflow-hidden rounded-[12px]" style={{ background: 'var(--bg-sunken)' }}>
        {img ? <img src={img} alt="" draggable={false} loading="lazy" className="h-full w-full object-cover" /> : <PosterArt media={msArt(item)} aspect="wide" bare />}
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center opacity-0 transition-opacity group-hover:opacity-100" style={{ background: 'rgba(0,0,0,0.25)' }}>
          <button
            type="button"
            aria-label={tr('common.play')}
            className="pointer-events-auto flex h-10 w-10 items-center justify-center rounded-full"
            style={{ background: 'var(--accent)', color: 'var(--accent-fg)' }}
            onClick={(e) => {
              e.stopPropagation();
              void actions.play(item);
            }}
          >
            <Icon name="play" size={18} still />
          </button>
        </div>
        {dur > 0 && pos > 15 && (
          <div className="absolute inset-x-2 bottom-2 h-[3px] overflow-hidden rounded-full bg-white/30">
            <div className="h-full rounded-full bg-white" style={{ width: `${Math.min(100, (pos / dur) * 100)}%` }} />
          </div>
        )}
      </div>
      <div className="min-w-0 flex-1 py-1">
        <div className="flex items-center gap-2">
          <span className="t-base truncate font-semibold">
            {item.index ? `${item.index}. ` : ''}
            {item.name}
          </span>
          {item.played && (
            <span className="shrink-0" style={{ color: 'var(--ok)' }} data-tip={tr('detail.series.watched')}>
              <Glyph name="check" size={14} strokeWidth={2.6} />
            </span>
          )}
        </div>
        <div className="t-xs t-num mt-0.5 flex gap-3" style={{ color: 'var(--ink-3)' }}>
          {item.episodeLabel && <span>{item.episodeLabel}</span>}
          {dur > 0 && <span>{fmtRuntime(dur)}</span>}
          {item.premiereDate && <span>{item.premiereDate}</span>}
          {dur > 0 && pos > 15 && <span>{tr('detail.remaining', { time: fmtRuntime(dur - pos) })}</span>}
        </div>
        {item.overview && (
          <p className="t-xs mt-1.5 line-clamp-2 leading-[1.6]" style={{ color: 'var(--ink-2)' }}>
            {item.overview}
          </p>
        )}
      </div>
      {downloadable && item.media && (
        <div className="flex shrink-0 items-center pr-1">
          <DownloadButton k={msKey(item)} request={() => requestFromMS(item)} size="sm" tone="ghost" tipSide="left" />
        </div>
      )}
    </div>
  );
};

/* ---------- A person ---------- */

function ageOf(born?: string, died?: string): number {
  if (!born) return 0;
  const b = new Date(born);
  const e = died ? new Date(died) : new Date();
  let y = e.getFullYear() - b.getFullYear();
  if (e.getMonth() < b.getMonth() || (e.getMonth() === b.getMonth() && e.getDate() < b.getDate())) y -= 1;
  return y > 0 && y < 130 ? y : 0;
}

export const MSPersonPage: React.FC<{ serverId: string; id: string; name: string; imageUrl?: string }> = ({ serverId, id, name, imageUrl }) => {
  const tr = useT();
  useImmersive();
  const [p] = useMSFetch(() => desktopBridge.msPerson(serverId, id), [serverId, id], null as MSPerson | null);
  const [res, loading] = useMSFetch(
    () => desktopBridge.msItems(serverId, { personIds: [id], recursive: true, types: ['Movie', 'Series'], sortBy: 'premiere', sortOrder: 'desc', limit: 300 }),
    [serverId, id],
    { items: [] as MSItem[], total: 0 },
  );
  const photo = p?.imageUrl || imageUrl;
  const age = ageOf(p?.born, p?.died);
  const facts = [
    p?.born ? (age && !p.died ? tr('ms.bornAge', { date: p.born, age }) : tr('ms.born', { date: p.born })) : '',
    p?.died ? (age ? tr('ms.diedAge', { date: p.died, age }) : tr('ms.died', { date: p.died })) : '',
    p?.birthplace ?? '',
  ].filter(Boolean);
  return (
    <div className="ms-detail relative min-h-full pb-14" style={{ padding: `8px ${PAD}px 56px` }}>
      <BackButton pad={0} />
      <div className="h-10" />
      <div className="mt-2 flex gap-8">
        <div className="ms-person-photo h-[240px] w-[180px] shrink-0 overflow-hidden rounded-[20px]">
          {photo ? (
            <img src={photo} alt="" draggable={false} className="h-full w-full object-cover" />
          ) : (
            <span className="flex h-full w-full items-center justify-center text-[56px] font-semibold" style={{ color: 'var(--ink-3)' }}>
              {name.slice(0, 1)}
            </span>
          )}
        </div>
        <div className="min-w-0 flex-1 pt-2">
          <h1 className="text-[36px] leading-[1.1] font-semibold tracking-[-0.02em]">{p?.name || name}</h1>
          {facts.length > 0 && (
            <div className="t-base mt-2.5 flex flex-wrap gap-x-4 gap-y-1" style={{ color: 'var(--ink-2)' }}>
              {facts.map((f) => (
                <span key={f}>{f}</span>
              ))}
            </div>
          )}
          {p?.overview && (
            <div className="mt-4 max-w-[860px]">
              <Overview text={p.overview} />
            </div>
          )}
          {(p?.links.length ?? 0) > 0 && (
            <div className="mt-4 flex flex-wrap gap-1.5">
              {p!.links.map((l) => (
                <button key={l.name} type="button" className="ms-link-btn" onClick={() => openLink(l.url)} data-tip={l.url}>
                  {l.name}
                  <Glyph name="arrow-up-right" size={11} strokeWidth={2} />
                </button>
              ))}
            </div>
          )}
        </div>
      </div>
      <div className="mt-10">
        {loading && res.items.length === 0 ? (
          <Grid items={[]} loading />
        ) : res.items.length === 0 ? (
          <EmptyState icon="film" title={tr('ms.personEmpty')} />
        ) : (
          <Grouped items={res.items} />
        )}
      </div>
    </div>
  );
};

/* ---------- A library, a list ---------- */

const SORTS: { key: MSSort; labelKey: MessageKey; dir: 'asc' | 'desc' }[] = [
  { key: 'name', labelKey: 'ms.sorts.name', dir: 'asc' },
  { key: 'added', labelKey: 'ms.sorts.added', dir: 'desc' },
  { key: 'premiere', labelKey: 'ms.sorts.premiere', dir: 'desc' },
  { key: 'rating', labelKey: 'ms.sorts.rating', dir: 'desc' },
  { key: 'runtime', labelKey: 'ms.sorts.runtime', dir: 'desc' },
  { key: 'played', labelKey: 'ms.sorts.played', dir: 'desc' },
  { key: 'random', labelKey: 'ms.sorts.random', dir: 'asc' },
];

const PAGE = 120;

function useGrid(serverId: string, base: MSQuery, deps: React.DependencyList) {
  const [items, setItems] = useState<MSItem[]>([]);
  const [total, setTotal] = useState(0);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const seq = useRef(0);
  const load = useCallback(
    (start: number) => {
      const my = ++seq.current;
      setLoading(true);
      desktopBridge
        .msItems(serverId, { ...base, start, limit: PAGE })
        .then((p) => {
          if (my !== seq.current) return;
          setItems((cur) => (start === 0 ? p.items : [...cur, ...p.items]));
          setTotal(p.total);
          setError(null);
        })
        .catch((e) => my === seq.current && setError(errorMessage(e)))
        .finally(() => my === seq.current && setLoading(false));
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [serverId, ...deps],
  );
  useEffect(() => {
    setItems([]);
    load(0);
  }, [load]);
  return { items, total, loading, error, more: () => !loading && items.length < total && load(items.length), reload: () => load(0) };
}

const Sentinel: React.FC<{ onHit: () => void }> = ({ onHit }) => {
  const ref = useRef<HTMLDivElement | null>(null);
  const cb = useRef(onHit);
  cb.current = onHit;
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const io = new IntersectionObserver((es) => es.some((e) => e.isIntersecting) && cb.current(), { rootMargin: '800px' });
    io.observe(el);
    return () => io.disconnect();
  }, []);
  return <div ref={ref} className="h-8" />;
};

const Grid: React.FC<{ items: MSItem[]; wide?: boolean; loading: boolean }> = ({ items, wide, loading }) => (
  <div className="grid gap-x-4 gap-y-6" style={{ gridTemplateColumns: `repeat(auto-fill, minmax(${wide ? 260 : 150}px, 1fr))` }}>
    {items.map((it, i) => (wide ? <MSThumbCard key={it.id} item={it} index={i % PAGE} /> : <MSPosterCard key={it.id} item={it} index={i % PAGE} />))}
    {loading && items.length === 0 && Array.from({ length: 12 }).map((_, i) => <div key={i} className={`skeleton ${wide ? 'aspect-video' : 'aspect-[2/3]'} rounded-[var(--radius-card)]`} />)}
  </div>
);

const PageHead: React.FC<{ title: string; meta?: React.ReactNode; children?: React.ReactNode }> = ({ title, meta, children }) => {
  const tr = useT();
  const nav = useMSNav();
  return (
    <div className="mb-5 flex flex-wrap items-center gap-3">
      {nav.depth > 0 && <IconButton glyph="arrow-left" label={tr('common.back')} kbd="Backspace" tipSide="bottom" size="sm" onClick={nav.back} />}
      <h1 className="t-xl min-w-0 truncate font-semibold">{title}</h1>
      {meta !== undefined && (
        <span className="t-base t-num" style={{ color: 'var(--ink-3)' }}>
          {meta}
        </span>
      )}
      <span className="flex-1" />
      {children}
    </div>
  );
};

export const MSLibraryPage: React.FC<{ serverId: string; view: MSItem }> = ({ serverId, view }) => {
  const tr = useT();
  const menu = useContextMenu();
  const storeKey = `mpg.ms.lib.${serverId}.${view.id}`;
  const saved = useMemo(() => {
    try {
      return JSON.parse(localStorage.getItem(storeKey) || '{}') as { sort?: MSSort; dir?: 'asc' | 'desc'; filter?: MSFilter | 'all' };
    } catch {
      return {};
    }
  }, [storeKey]);
  const [sort, setSort] = useState<MSSort>(saved.sort ?? 'added');
  const [dir, setDir] = useState<'asc' | 'desc'>(saved.dir ?? 'desc');
  const [filter, setFilter] = useState<MSFilter | 'all'>(saved.filter ?? 'all');
  const [genre, setGenre] = useState('');
  useEffect(() => localStorage.setItem(storeKey, JSON.stringify({ sort, dir, filter })), [storeKey, sort, dir, filter]);
  const [genres] = useMSFetch(() => desktopBridge.msGenres(serverId, view.id), [serverId, view.id], [] as string[]);
  const types = libraryTypes(view);
  const isFolderLike = view.type === 'BoxSet' || view.type === 'Folder';
  const grid = useGrid(
    serverId,
    { parentId: view.id, types: isFolderLike ? [] : types, recursive: !isFolderLike, sortBy: sort, sortOrder: dir, filters: filter === 'all' ? [] : [filter], genres: genre ? [genre] : [] },
    [view.id, sort, dir, filter, genre],
  );
  const after = useAfterPlayback();
  const first = useRef(true);
  useEffect(() => {
    if (first.current) {
      first.current = false;
      return;
    }
    grid.reload();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [after]);
  const sortLabel = tr(SORTS.find((s) => s.key === sort)?.labelKey ?? 'ms.sorts.name');

  return (
    <div className="px-6 pt-1 pb-12">
      <PageHead title={view.name} meta={grid.total ? tr('home.itemCount', { count: grid.total }) : undefined}>
        <Segmented<MSFilter | 'all'>
          size="sm"
          value={filter}
          onChange={setFilter}
          options={[
            { value: 'all', label: tr('ms.filters.all') },
            { value: 'unplayed', label: tr('ms.filters.unplayed') },
            { value: 'played', label: tr('ms.filters.played') },
            { value: 'favorite', label: tr('ms.filters.favorite') },
          ]}
        />
        {genres.length > 0 && (
          <button
            type="button"
            className="btn"
            data-size="sm"
            style={genre ? { background: 'var(--accent-soft-strong)', color: 'var(--accent-ink)' } : undefined}
            onClick={(e) =>
              menu.openAt(e.currentTarget, [
                { label: tr('ms.allGenres'), checked: !genre, onSelect: () => setGenre('') },
                { type: 'sep' },
                ...genres.map((g) => ({ label: g, checked: genre === g, onSelect: () => setGenre(g) })),
              ])
            }
          >
            <Icon name="tag" size={14} still />
            {genre || tr('ms.genre')}
            <Glyph name="chevron-down" size={11} />
          </button>
        )}
        <div className="sort-pill app-no-drag flex h-[30px] items-center rounded-full" style={{ background: 'var(--ctl-base)' }}>
          <button
            type="button"
            data-tip={tr('browser.sortMode')}
            data-tip-side="bottom"
            className="sort-field ease-ui flex h-full items-center gap-1.5 rounded-l-full pr-1.5 pl-3 text-[12px] font-medium"
            onClick={(e) => menu.openAt(e.currentTarget, SORTS.map((s) => ({ label: tr(s.labelKey), checked: s.key === sort, onSelect: () => { setSort(s.key); setDir(s.dir); } })))}
          >
            <Icon name="sort" size={14} still />
            {sortLabel}
            <Glyph name="chevron-down" size={11} />
          </button>
          <span className="h-3.5 w-px" style={{ background: 'var(--line-strong)' }} />
          <button
            type="button"
            data-tip={dir === 'asc' ? tr('browser.sortAscTip') : tr('browser.sortDescTip')}
            data-tip-side="bottom"
            aria-label={dir === 'asc' ? tr('browser.sortAsc') : tr('browser.sortDesc')}
            className="sort-dir ease-ui flex h-full w-8 items-center justify-center rounded-r-full"
            onClick={() => setDir(dir === 'asc' ? 'desc' : 'asc')}
          >
            <span className="flex transition-transform duration-300" style={{ transform: dir === 'asc' ? 'none' : 'rotate(180deg)', transitionTimingFunction: 'var(--ease-spring)' }}>
              <Glyph name="arrow-up" size={14} strokeWidth={1.9} />
            </span>
          </button>
        </div>
      </PageHead>
      {grid.error && grid.items.length === 0 ? (
        <EmptyState icon="circle-alert" title={tr('ms.libLoadError')} description={grid.error}>
          <Button variant="primary" icon="rotate-cw" onClick={grid.reload}>
            {tr('common.retry')}
          </Button>
        </EmptyState>
      ) : !grid.loading && grid.items.length === 0 ? (
        <EmptyState icon="film" title={filter === 'all' && !genre ? tr('ms.libEmpty') : tr('ms.libNoMatch')} />
      ) : (
        <>
          <Grid items={grid.items} loading={grid.loading} />
          {grid.items.length < grid.total && <Sentinel onHit={grid.more} />}
        </>
      )}
    </div>
  );
};

export const MSListPage: React.FC<{ serverId: string; title: string; query: MSQuery; items?: MSItem[]; wide?: boolean }> = ({ serverId, title, query, items, wide }) => {
  const tr = useT();
  const fixed = Boolean(items);
  const grid = useGrid(serverId, query, [JSON.stringify(query), fixed]);
  const shown = items ?? grid.items;
  return (
    <div className="px-6 pt-1 pb-12">
      <PageHead title={title} meta={shown.length ? (fixed ? shown.length : grid.total) : undefined} />
      {!fixed && !grid.loading && shown.length === 0 ? <EmptyState icon="film" title={tr('ms.listEmpty')} /> : <Grid items={shown} wide={wide} loading={!fixed && grid.loading} />}
      {!fixed && grid.items.length < grid.total && <Sentinel onHit={grid.more} />}
    </div>
  );
};

/** Items grouped by what they are: 电影, 剧集, 单集. */
const Grouped: React.FC<{ items: MSItem[] }> = ({ items }) => {
  const tr = useT();
  useMSOverridesVersion();
  const groups: [string, MSItem[], boolean][] = [
    [tr('common.movie'), items.filter((i) => i.type === 'Movie' || i.type === 'Video'), false],
    [tr('common.series'), items.filter((i) => i.type === 'Series'), false],
    [tr('common.episode'), items.filter((i) => i.type === 'Episode'), true],
    [tr('common.boxset'), items.filter((i) => i.type === 'BoxSet'), false],
  ];
  return (
    <div className="space-y-9">
      {groups.map(([title, list, wide]) =>
        list.length ? (
          <section key={title}>
            <SectionHead title={title} meta={list.length} />
            <Grid items={list} wide={wide} loading={false} />
          </section>
        ) : null,
      )}
    </div>
  );
};

export const MSSearchPage: React.FC<{ serverId: string }> = ({ serverId }) => {
  const tr = useT();
  const [q, setQ] = useState('');
  const [term, setTerm] = useState('');
  useEffect(() => {
    const timer = window.setTimeout(() => setTerm(q.trim()), 280);
    return () => window.clearTimeout(timer);
  }, [q]);
  const [res, loading] = useMSFetch(
    () => (term ? desktopBridge.msItems(serverId, { search: term, recursive: true, types: ['Movie', 'Series', 'Episode', 'BoxSet'], limit: 80 }) : Promise.resolve({ items: [], total: 0 })),
    [serverId, term],
    { items: [] as MSItem[], total: 0 },
  );
  return (
    <div className="px-6 pt-3 pb-16">
      <div className="field mx-auto mb-7 w-full max-w-[560px]" style={{ height: 44, borderRadius: 9999, padding: '0 16px' }}>
        <span className="flex shrink-0 items-center" style={{ color: 'var(--ink-3)' }}>
          <Icon name="search" size={16} still />
        </span>
        <input autoFocus value={q} onChange={(e) => setQ(e.target.value)} placeholder={tr('ms.searchPlaceholder')} />
        {loading && term ? (
          <span className="spinner shrink-0" style={{ width: 14, height: 14 }} />
        ) : q ? (
          <button
            type="button"
            aria-label={tr('common.clear')}
            onClick={() => setQ('')}
            className="flex h-5 w-5 shrink-0 items-center justify-center rounded-full"
            style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}
          >
            <Glyph name="x" size={11} strokeWidth={2} />
          </button>
        ) : null}
      </div>
      {!term ? (
        <EmptyState icon="search" title={tr('ms.searchPrompt')} />
      ) : !loading && res.items.length === 0 ? (
        <EmptyState icon="search" title={tr('ms.searchNoMatch', { term })} />
      ) : (
        <Grouped items={res.items} />
      )}
    </div>
  );
};

export const MSFavoritesPage: React.FC<{ serverId: string }> = ({ serverId }) => {
  const tr = useT();
  const after = useAfterPlayback();
  const [res, loading, error, reload] = useMSFetch(() => desktopBridge.msItems(serverId, { filters: ['favorite'], recursive: true, types: ['Movie', 'Series', 'Episode', 'BoxSet'], sortBy: 'name', limit: 300 }), [serverId, after], { items: [] as MSItem[], total: 0 });
  useMSOverridesVersion();
  if (error && res.items.length === 0)
    return (
      <EmptyState icon="circle-alert" title={tr('ms.favLoadError')} description={error}>
        <Button variant="primary" icon="rotate-cw" onClick={reload}>
          {tr('common.retry')}
        </Button>
      </EmptyState>
    );
  return (
    <div className="px-6 pt-1 pb-12">
      {loading && res.items.length === 0 ? (
        <Grid items={[]} loading />
      ) : res.items.length === 0 ? (
        <EmptyState icon="heart" title={tr('ms.favEmptyTitle')} description={tr('ms.favEmptyDesc')} />
      ) : (
        <Grouped items={res.items} />
      )}
    </div>
  );
};

/** Draws a pushed media-server page. */
export function renderMSRoute(r: MSRoute): React.ReactNode {
  switch (r.kind) {
    case 'item':
      return <MSItemPage serverId={r.serverId} id={r.id} seed={r.seed} />;
    case 'series':
      return <MSSeriesPage serverId={r.serverId} id={r.id} seed={r.seed} seasonId={r.seasonId} />;
    case 'library':
      return <MSLibraryPage serverId={r.serverId} view={r.view} />;
    case 'list':
      return <MSListPage serverId={r.serverId} title={r.title} query={r.query} items={r.items} wide={r.wide} />;
    case 'person':
      return <MSPersonPage serverId={r.serverId} id={r.id} name={r.name} imageUrl={r.imageUrl} />;
  }
}
