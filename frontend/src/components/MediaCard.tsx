import React, { useMemo } from 'react';
import { useApp } from '../context/AppStore';
import { t, useT } from '../i18n';
import { PosterArt } from './PosterArt';
import { Glyph, Icon } from './icons/Icon';
import { formatDuration } from '../data/mockData';
import { formatBytes } from '../lib/servers';
import { useContextMenu, type MenuEntry } from './ui/ContextMenu';
import { isLocalPath, useItemMenus } from './menus';
import { useMeta, withMeta } from '../lib/meta';
import { openLocalDetail } from '../lib/detail';
import { useVerifiedHdr } from '../lib/facts';
import { DownloadMark } from './DownloadControls';
import { useWatchedMarks } from './watched';
import type { MediaItem } from '../types/app';

export function qualityChips(m: MediaItem): string[] {
  const out: string[] = [];
  if (m.resolution === '4K') out.push('4K');
  if (m.hdrFormat && m.hdrFormat !== 'SDR') out.push(m.hdrFormat.startsWith('DV') ? 'DV' : m.hdrFormat);
  if (m.container === 'BDMV' || m.container === 'ISO') out.push(m.container === 'BDMV' ? t('common.disc') : 'ISO');
  return out;
}

/** The chips of a file, with the dynamic range mpv reported when it was
 * played (kept in the history) over what its name suggested. */
function useChips(item: MediaItem): string[] {
  const { history } = useApp();
  const played = React.useMemo(() => history.find((h) => h.path === item.path || (item.id && h.mediaId === item.id)), [history, item]);
  // Not played yet: the container's word over the name's guess.
  const verified = useVerifiedHdr(played ? undefined : item.serverId, item.path, item.hdrFormat, /hdr/i.test(item.path || ''));
  return React.useMemo(() => {
    const hdr = played?.hdrFormat || verified;
    return qualityChips(hdr ? { ...item, hdrFormat: hdr as MediaItem['hdrFormat'] } : item);
  }, [played, verified, item]);
}

const Chip: React.FC<{ children: React.ReactNode }> = ({ children }) => (
  <span
    className="inline-flex h-[18px] items-center rounded-[5px] px-1.5 text-[10px] font-bold tracking-[0.04em] text-white"
    style={{ background: 'rgba(12,13,16,0.58)', backdropFilter: 'blur(10px)', boxShadow: 'inset 0 0 0 0.5px rgba(255,255,255,0.18)' }}
  >
    {children}
  </span>
);

/** The round play button of a card; a real button when the card opens
 * something else on click (a detail page). */
export const PlayOrb: React.FC<{ size?: number; onPlay?: () => void }> = ({ size = 44, onPlay }) => {
  const t = useT();
  const style: React.CSSProperties = {
    width: size,
    height: size,
    background: 'var(--accent)',
    color: 'var(--accent-fg)',
    boxShadow: '0 10px 26px -8px var(--accent-glow), 0 0 0 4px color-mix(in srgb, var(--accent) 22%, transparent)',
  };
  if (onPlay) {
    return (
      <button
        type="button"
        aria-label={t('common.play')}
        data-tip={t('common.play')}
        onClick={(e) => {
          e.stopPropagation();
          onPlay();
        }}
        className="play-orb play-orb-btn pointer-events-auto flex items-center justify-center rounded-full"
        style={style}
      >
        <Icon name="play" size={size * 0.48} still />
      </button>
    );
  }
  return (
    <span className="play-orb flex items-center justify-center rounded-full" style={style}>
      <Icon name="play" size={size * 0.48} still />
    </span>
  );
};

/** A card's picture: the real artwork when there is some, else MyPlayerGO's
 * generated gradient. Wide cards prefer a backdrop; with only a poster they
 * show it over a blurred wash of itself. */
export const Art: React.FC<{ item: MediaItem; aspect: 'poster' | 'wide'; bare?: boolean }> = ({ item, aspect, bare }) => {
  if (aspect === 'wide' && item.backdropUrl) {
    return <img src={item.backdropUrl} alt="" draggable={false} loading="lazy" className="media-art h-full w-full object-cover" />;
  }
  if (aspect === 'wide' && item.posterUrl) {
    return (
      <div className="media-art relative h-full w-full overflow-hidden" style={{ background: '#111' }}>
        <img src={item.posterUrl} alt="" draggable={false} loading="lazy" className="absolute inset-0 h-full w-full scale-125 object-cover opacity-70" style={{ filter: 'blur(22px) saturate(1.2)' }} />
        <img src={item.posterUrl} alt="" draggable={false} loading="lazy" className="absolute top-[10%] left-[6%] h-[80%] rounded-[6px] object-cover shadow-[0_8px_24px_-6px_rgba(0,0,0,0.6)]" />
      </div>
    );
  }
  if (item.posterUrl) return <img src={item.posterUrl} alt="" draggable={false} loading="lazy" className="media-art h-full w-full object-cover" />;
  if (aspect === 'wide') return <FrameArt item={item} bare={bare} />;
  return <PosterArt media={item} aspect={aspect} bare={bare} className="media-art" />;
};

/** A wide card of a file without artwork: the generated gradient, with a
 * still from the film fading in over it once the app has made one (only
 * when the frame-thumbnail setting allows it for this file). */
const FrameArt: React.FC<{ item: MediaItem; bare?: boolean }> = ({ item, bare }) => {
  const { gatewayBase, settings, isDesktop } = useApp();
  const [state, setState] = React.useState<'loading' | 'ok' | 'none'>('loading');
  const allowed = isDesktop && gatewayBase && item.isRealFile && (settings.frameThumbs === 'on' || (settings.frameThumbs !== 'off' && isLocalPath(item.path, item.serverId)));
  const src = allowed ? `${gatewayBase}/thumb/frame?server=${encodeURIComponent(item.serverId)}&path=${encodeURIComponent(item.path)}` : '';
  return (
    <div className="media-art relative h-full w-full">
      {state !== 'ok' && <PosterArt media={item} aspect="wide" bare={bare} />}
      {src && state !== 'none' && (
        <img
          src={src}
          alt=""
          draggable={false}
          loading="lazy"
          onLoad={() => setState('ok')}
          onError={() => setState('none')}
          className="absolute inset-0 h-full w-full object-cover transition-opacity duration-500"
          style={{ opacity: state === 'ok' ? 1 : 0 }}
        />
      )}
    </div>
  );
};

/** The check in the corner of a watched film's card. */
const WatchedMark: React.FC = () => (
  <span className="ms-corner ms-corner-done" aria-label={t('detail.series.watched')}>
    <Glyph name="check" size={11} strokeWidth={3} />
  </span>
);

interface CardProps {
  item: MediaItem;
  index?: number;
  onPlay?: () => void;
  /** When set, a click opens this (a detail page) and the play button plays. */
  onOpen?: () => void;
  subtitle?: React.ReactNode;
  /** Extra context-menu entries (e.g. remove from history). */
  menuExtra?: MenuEntry[];
}

/** A card's item with its match laid over it, and what clicking the card
 * opens: the detail page it was given, else a scraped file's own detail
 * page (the round play button still plays); a file without a match plays. */
function useCardItem(raw: MediaItem, onOpen?: () => void): [MediaItem, (() => void) | undefined] {
  const meta = useMeta(raw);
  const item = useMemo(() => withMeta(raw, meta), [raw, meta]);
  return [item, onOpen ?? (meta ? () => openLocalDetail(raw) : undefined)];
}

function useCardMenu(item: MediaItem, extra?: MenuEntry[]) {
  const menu = useContextMenu();
  const menus = useItemMenus();
  return (e: React.MouseEvent) => menu.open(e, () => menus.media(item, extra));
}

export const PosterCard: React.FC<CardProps> = ({ item: rawItem, index = 0, onPlay, onOpen: openGiven, subtitle, menuExtra }) => {
  const t = useT();
  const [item, onOpen] = useCardItem(rawItem, openGiven);
  const { playItem, favoriteIds, toggleFavorite } = useApp();
  const fav = favoriteIds.has(item.id);
  const watched = useWatchedMarks().isWatched(rawItem);
  const chips = useChips(item);
  const play = onPlay ?? (() => playItem(item));
  const primary = onOpen ?? play;
  const onContextMenu = useCardMenu(item, menuExtra);
  return (
    <div className="media-card anim-item group" style={{ '--i': index } as React.CSSProperties} onContextMenu={onContextMenu}>
      <div
        role="button"
        tabIndex={0}
        aria-label={onOpen ? t('detail.viewDetailAria', { title: item.title }) : t('detail.playAria', { title: item.title })}
        onClick={primary}
        onKeyDown={(e) => e.key === 'Enter' && primary()}
        className="media-frame relative aspect-[2/3] w-full overflow-hidden"
      >
        <Art item={item} aspect="poster" />
        <div className="media-scrim pointer-events-none absolute inset-0" />
        <div className="absolute top-2 left-2 flex gap-1">
          {chips.map((c) => (
            <Chip key={c}>{c}</Chip>
          ))}
          <DownloadMark k={item} />
        </div>
        <button
          type="button"
          aria-label={fav ? t('detail.unfavorite') : t('detail.favorite')}
          data-tip={fav ? t('detail.unfavorite') : t('detail.favorite')}
          data-kubai-trigger
          onClick={(e) => {
            e.stopPropagation();
            toggleFavorite(item.id);
          }}
          className={`fav-btn absolute top-2 ${watched ? 'right-[38px]' : 'right-2'} flex h-8 w-8 items-center justify-center rounded-full ${fav ? 'is-on' : ''}`}
        >
          <Icon name="heart" size={15} color={fav ? '#ff4d6d' : '#fff'} />
        </button>
        {watched && <WatchedMark />}
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
          <PlayOrb onPlay={onOpen ? play : undefined} />
        </div>
        {!watched && item.progress > 0 && item.progress < 0.98 && (
          <div className="absolute inset-x-2.5 bottom-2.5 h-[3px] overflow-hidden rounded-full bg-white/25">
            <div className="h-full rounded-full" style={{ width: `${Math.round(item.progress * 100)}%`, background: 'var(--accent)' }} />
          </div>
        )}
      </div>
      <div className="mt-2.5 px-0.5">
        <div className="t-base truncate font-medium" title={item.title}>
          {item.title}
          {item.episodeLabel ? <span style={{ color: 'var(--ink-3)' }}>{' '}{item.episodeLabel}</span> : null}
        </div>
        <div className="t-xs t-num mt-0.5 truncate" style={{ color: 'var(--ink-3)' }}>
          {subtitle ?? [item.year > 0 ? item.year : null, item.fileSize && item.fileSize !== '-' ? item.fileSize : null].filter(Boolean).join(' ')}
        </div>
      </div>
    </div>
  );
};

/** A 16:9 card: continue watching, and the icon view of folders. */
export const WideCard: React.FC<CardProps & { remaining?: number }> = ({ item: rawItem, index = 0, onPlay, onOpen: openGiven, remaining, subtitle, menuExtra }) => {
  const t = useT();
  const [item, onOpen] = useCardItem(rawItem, openGiven);
  const { playItem } = useApp();
  const watched = useWatchedMarks().isWatched(rawItem) && remaining === undefined;
  const play = onPlay ?? (() => playItem(item));
  const primary = onOpen ?? play;
  const onContextMenu = useCardMenu(item, menuExtra);
  const showProgress = remaining !== undefined || (!watched && item.progress > 0.02 && item.progress < 0.98);
  return (
    <div className="media-card anim-item group" style={{ '--i': index } as React.CSSProperties} onContextMenu={onContextMenu}>
      <div role="button" tabIndex={0} onClick={primary} onKeyDown={(e) => e.key === 'Enter' && primary()} className="media-frame relative aspect-video w-full overflow-hidden">
        <Art item={item} aspect="wide" bare />
        <div className="media-scrim pointer-events-none absolute inset-0" />
        <div className="absolute top-2.5 left-2.5 flex">
          <DownloadMark k={item} />
        </div>
        {watched && <WatchedMark />}
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
          <PlayOrb size={48} onPlay={onOpen ? play : undefined} />
        </div>
        <div className="wide-caption absolute inset-x-3 bottom-3">
          <div className={`flex items-end justify-between gap-2 text-white ${showProgress ? 'mb-2' : ''}`}>
            <span className="min-w-0">
              <span className="t-base block truncate font-semibold drop-shadow">
                {item.title}
                {item.episodeLabel ? <span className="opacity-75">{' '}{item.episodeLabel}</span> : null}
              </span>
              {subtitle && <span className="t-xs t-num block truncate opacity-75">{subtitle}</span>}
            </span>
            {remaining !== undefined && remaining > 0 && <span className="t-xs t-num shrink-0 opacity-85">{t('detail.remaining', { time: formatDuration(remaining) })}</span>}
          </div>
          {showProgress && (
            <div className="h-[3px] overflow-hidden rounded-full bg-white/25">
              <div className="h-full rounded-full" style={{ width: `${Math.max(2, Math.round(item.progress * 100))}%`, background: 'var(--accent)' }} />
            </div>
          )}
        </div>
      </div>
    </div>
  );
};

export const MediaRow: React.FC<CardProps & { size?: number; meta?: React.ReactNode; trailing?: React.ReactNode }> = ({ item: rawItem, index = 0, onPlay, onOpen: openGiven, meta, trailing, menuExtra }) => {
  const t = useT();
  const [item, onOpen] = useCardItem(rawItem, openGiven);
  const { playItem } = useApp();
  const watched = useWatchedMarks().isWatched(rawItem);
  const play = onPlay ?? (() => playItem(item));
  const primary = onOpen ?? play;
  const chips = useChips(item);
  const onContextMenu = useCardMenu(item, menuExtra);
  return (
    <div
      role="button"
      tabIndex={0}
      onClick={primary}
      onKeyDown={(e) => e.key === 'Enter' && primary()}
      onContextMenu={onContextMenu}
      data-kubai-trigger
      className="anim-item ease-ui group flex h-[60px] items-center gap-3.5 rounded-[12px] px-2.5 hover:bg-[var(--row-hover)]"
      style={{ '--i': index } as React.CSSProperties}
    >
      <div className="relative h-[44px] w-[78px] shrink-0 overflow-hidden rounded-[7px]" style={{ boxShadow: 'inset 0 0 0 0.5px var(--line)' }}>
        <Art item={item} aspect="wide" bare />
      </div>
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-2">
          <span className="t-base min-w-0 truncate font-medium">
            {item.title}
            {item.episodeLabel ? <span style={{ color: 'var(--ink-3)' }}>{' '}{item.episodeLabel}</span> : null}
          </span>
          {watched && (
            <span className="shrink-0" style={{ color: 'var(--ok)' }} data-tip={t('detail.series.watched')}>
              <Glyph name="check" size={14} strokeWidth={2.6} />
            </span>
          )}
        </div>
        <div className="t-xs truncate" style={{ color: 'var(--ink-3)' }}>
          {meta ?? item.path}
        </div>
      </div>
      <div className="hidden shrink-0 gap-1 md:flex">
        {chips.map((c) => (
          <span key={c} className="inline-flex h-5 items-center rounded-[5px] px-1.5 text-[10px] font-bold" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
            {c}
          </span>
        ))}
      </div>
      <span className="t-xs t-num w-[72px] shrink-0 text-right" style={{ color: 'var(--ink-3)' }}>
        {item.sizeBytes ? formatBytes(item.sizeBytes) : item.fileSize}
      </span>
      {trailing}
      <button
        type="button"
        aria-label={t('common.play')}
        onClick={(e) => {
          e.stopPropagation();
          play();
        }}
        className="row-play flex h-8 w-8 shrink-0 items-center justify-center rounded-full"
        style={{ background: 'var(--accent)', color: 'var(--accent-fg)' }}
      >
        <Icon name="play" size={15} still />
      </button>
    </div>
  );
};
