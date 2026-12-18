import React from 'react';
import { Glyph, Icon } from '../icons/Icon';
import { PosterArt } from '../PosterArt';
import { PlayOrb } from '../MediaCard';
import { useContextMenu } from '../ui/ContextMenu';
import { fmtClock, msArt, msSubtitle, msTitle, routeFor, useMSActions, useMSItem, useMSNav } from './msCore';
import { t, useT } from '../../i18n';
import { DownloadMark } from '../DownloadControls';
import { msKey } from '../../lib/downloads';
import type { MSItem } from '../../types/app';

const Badge: React.FC<{ children: React.ReactNode }> = ({ children }) => (
  <span className="ms-badge">{children}</span>
);

/** A watched mark, or how many episodes are left. */
const Corner: React.FC<{ item: MSItem }> = ({ item }) => {
  if (item.type === 'Series' || item.type === 'Season' || item.type === 'BoxSet') {
    if (item.played) return <span className="ms-corner ms-corner-done"><Glyph name="check" size={11} strokeWidth={3} /></span>;
    if ((item.unplayedCount ?? 0) > 0) return <span className="ms-corner">{item.unplayedCount! > 99 ? '99+' : item.unplayedCount}</span>;
    return null;
  }
  if (item.played) return <span className="ms-corner ms-corner-done"><Glyph name="check" size={11} strokeWidth={3} /></span>;
  return null;
};

function useCard(raw: MSItem) {
  const item = useMSItem(raw);
  const nav = useMSNav();
  const actions = useMSActions();
  const menu = useContextMenu();
  const open = () => nav.push(routeFor(item));
  const canPlay = Boolean(item.media) || item.type === 'Series' || item.type === 'Season';
  return {
    item,
    open,
    play: canPlay ? () => void actions.play(item) : undefined,
    onContextMenu: (e: React.MouseEvent) => menu.open(e, () => actions.menu(item, open)),
    toggleFav: () => actions.setFavorite(item, !item.favorite),
  };
}

const Progress: React.FC<{ item: MSItem; inset?: string }> = ({ item, inset = 'inset-x-2.5 bottom-2.5' }) => {
  const dur = item.runtimeSec ?? 0;
  const pos = item.positionSec ?? 0;
  if (item.played || !dur || pos < 15) return null;
  return (
    <div className={`absolute ${inset} h-[3px] overflow-hidden rounded-full bg-white/30`}>
      <div className="h-full rounded-full bg-white" style={{ width: `${Math.max(2, Math.min(100, (pos / dur) * 100))}%` }} />
    </div>
  );
};

/** A 2:3 poster: click for its page, the play button plays. */
export const MSPosterCard: React.FC<{ item: MSItem; index?: number; subtitle?: string }> = ({ item: raw, index = 0, subtitle }) => {
  const { item, open, play, onContextMenu, toggleFav } = useCard(raw);
  const tr = useT();
  return (
    <div className="media-card anim-item group" style={{ '--i': Math.min(index, 12) } as React.CSSProperties} onContextMenu={onContextMenu}>
      <div role="button" tabIndex={0} aria-label={tr('detail.viewDetailAria', { title: item.name })} onClick={open} onKeyDown={(e) => e.key === 'Enter' && open()} className="media-frame relative aspect-[2/3] w-full overflow-hidden">
        {item.posterUrl ? (
          <img src={item.posterUrl} alt="" draggable={false} loading="lazy" className="media-art h-full w-full object-cover" />
        ) : (
          <PosterArt media={msArt(item)} className="media-art" />
        )}
        <div className="media-scrim pointer-events-none absolute inset-0" />
        {item.media ? (
          <div className="dl-corners">
            <DownloadMark k={msKey(item)} />
            <Corner item={item} />
          </div>
        ) : (
          <Corner item={item} />
        )}
        <button
          type="button"
          aria-label={item.favorite ? tr('detail.unfavorite') : tr('detail.favorite')}
          data-tip={item.favorite ? tr('detail.unfavorite') : tr('detail.favorite')}
          data-kubai-trigger
          onClick={(e) => {
            e.stopPropagation();
            toggleFav();
          }}
          className={`fav-btn absolute top-2 left-2 flex h-8 w-8 items-center justify-center rounded-full ${item.favorite ? 'is-on' : ''}`}
        >
          <Icon name="heart" size={15} color={item.favorite ? '#ff4d6d' : '#fff'} />
        </button>
        {play && (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
            <PlayOrb onPlay={play} />
          </div>
        )}
        <Progress item={item} />
      </div>
      <div className="mt-2.5 px-0.5">
        <div className="t-base truncate font-medium" title={item.name}>
          {msTitle(item)}
        </div>
        <div className="t-xs t-num mt-0.5 truncate" style={{ color: 'var(--ink-3)' }}>
          {subtitle ?? (msSubtitle(item) || ' ')}
        </div>
      </div>
    </div>
  );
};

/** A 16:9 still with how far you got: 继续观看, 接下来, episodes. */
export const MSThumbCard: React.FC<{ item: MSItem; index?: number; showTime?: boolean; episodeTitle?: boolean }> = ({ item: raw, index = 0, showTime = true, episodeTitle }) => {
  const { item, open, play, onContextMenu } = useCard(raw);
  const img = item.thumbUrl || item.backdropUrl;
  const dur = item.runtimeSec ?? 0;
  const pos = item.positionSec ?? 0;
  const resuming = showTime && !item.played && dur > 0 && pos > 15;
  return (
    <div className="media-card anim-item group" style={{ '--i': Math.min(index, 12) } as React.CSSProperties} onContextMenu={onContextMenu}>
      <div role="button" tabIndex={0} onClick={open} onKeyDown={(e) => e.key === 'Enter' && open()} className="media-frame relative aspect-video w-full overflow-hidden">
        {img ? (
          <img src={img} alt="" draggable={false} loading="lazy" className="media-art h-full w-full object-cover" />
        ) : item.posterUrl ? (
          <div className="media-art relative h-full w-full overflow-hidden" style={{ background: '#111' }}>
            <img src={item.posterUrl} alt="" draggable={false} loading="lazy" className="absolute inset-0 h-full w-full scale-125 object-cover opacity-70" style={{ filter: 'blur(22px) saturate(1.2)' }} />
          </div>
        ) : (
          <PosterArt media={msArt(item)} aspect="wide" className="media-art" />
        )}
        <div className="ms-thumb-scrim pointer-events-none absolute inset-0" />
        {item.media ? (
          <div className="dl-corners">
            <DownloadMark k={msKey(item)} />
            <Corner item={item} />
          </div>
        ) : (
          <Corner item={item} />
        )}
        {play && (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
            <PlayOrb size={48} onPlay={play} />
          </div>
        )}
        {resuming && (
          <span className="t-xs t-num absolute right-3 bottom-4 flex items-center gap-1.5 font-semibold text-white drop-shadow">
            <Icon name="play" size={11} still />
            {fmtClock(pos)} / {fmtClock(dur)}
          </span>
        )}
        <Progress item={item} inset="inset-x-3 bottom-2" />
      </div>
      <div className="mt-2.5 px-0.5">
        <div className="t-base truncate font-medium">{episodeTitle ? `${item.index ? `${item.index}. ` : ''}${item.name}` : msTitle(item)}</div>
        <div className="t-xs t-num mt-0.5 truncate" style={{ color: 'var(--ink-3)' }}>
          {(episodeTitle ? item.episodeLabel : msSubtitle(item)) || ' '}
        </div>
      </div>
    </div>
  );
};

/** A library: its banner with the name set over it. */
/** What a library holds: 128 部电影, 24 部剧集 612 集. */
export function libraryCount(item: MSItem): string {
  const n = item.itemCount ?? 0;
  if (!n) return '';
  if (item.collectionType === 'tvshows') return item.episodeCount ? t('ms.libSeriesEpisodes', { series: n, episodes: item.episodeCount }) : t('ms.libSeries', { count: n });
  if (item.collectionType === 'movies') return t('ms.libMovies', { count: n });
  return t('ms.libItems', { count: n });
}

export const MSLibraryCard: React.FC<{ item: MSItem; index?: number; onOpen?: () => void; caption?: string }> = ({ item, index = 0, onOpen, caption: given }) => {
  useT();
  const nav = useMSNav();
  const caption = libraryCount(item) || given;
  const open = onOpen ?? (() => nav.push(routeFor(item)));
  return (
    <div className="media-card anim-item group" style={{ '--i': Math.min(index, 12) } as React.CSSProperties}>
      <div role="button" tabIndex={0} onClick={open} onKeyDown={(e) => e.key === 'Enter' && open()} className="media-frame relative aspect-video w-full overflow-hidden">
        {item.posterUrl ? (
          <img src={item.posterUrl} alt="" draggable={false} loading="lazy" className="media-art h-full w-full object-cover" />
        ) : (
          <PosterArt media={msArt(item)} aspect="wide" bare className="media-art" />
        )}
      </div>
      <div className="mt-2.5 flex items-baseline gap-2 px-0.5">
        <span className="t-base truncate font-medium">{item.name}</span>
        {caption && (
          <span className="t-xs shrink-0" style={{ color: 'var(--ink-3)' }}>
            {caption}
          </span>
        )}
      </div>
    </div>
  );
};

export { Badge as MSBadge };
