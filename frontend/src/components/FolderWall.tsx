import React, { useMemo, useRef } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { openLocalDetail } from '../lib/detail';
import { useFolderCover, type FolderSource } from '../lib/folderCover';
import { metaOf, withMeta } from '../lib/meta';
import { Icon } from './icons/Icon';
import { ShowFolder, useShowMeta } from './FolderShow';
import { PosterCard } from './MediaCard';
import { useItemMenus } from './menus';
import type { DirEntry, MediaItem } from '../types/app';

/**
 * A folder on the poster wall of a place that keeps each film in its own
 * folder. One film inside: the folder is that film (its page on a click,
 * the round button plays, the menu opens the folder). One show inside, in
 * season folders or not: its poster, and a page with every season. Otherwise
 * (a collection, nothing known) its poster, or a plain folder, and a click
 * goes in.
 */
export const WallFolder: React.FC<{ entry: DirEntry; index: number; src: FolderSource; onOpen: () => void; onOpenShow: (posterUrl?: string) => void; onContextMenu: (e: React.MouseEvent) => void }> = ({ entry, index, src, onOpen, onOpenShow, onContextMenu }) => {
  const [ref, cover] = useFolderCover<HTMLDivElement>(src, entry.path);
  // Its cover came while the card was up: it takes the place without the
  // card coming in a second time.
  const late = useRef(!cover);
  const showMeta = useShowMeta(cover?.show);
  const showPoster = cover?.posterUrl || showMeta?.posterUrl;
  return (
    <div ref={ref} className="wall-folder min-w-0" data-late={(late.current && Boolean(cover)) || undefined}>
      {cover?.film ? (
        <FilmFolder entry={entry} film={cover.film} posterUrl={cover.posterUrl} index={index} src={src} onOpen={onOpen} />
      ) : cover?.show && showPoster ? (
        <ShowFolder entry={entry} show={cover.show} posterUrl={cover.posterUrl} meta={showMeta} index={index} src={src} onOpenShow={() => onOpenShow(showPoster)} onOpen={onOpen} />
      ) : (
        <PlainFolder entry={entry} index={index} posterUrl={cover?.posterUrl} series={cover?.series} onOpen={onOpen} onContextMenu={onContextMenu} />
      )}
    </div>
  );
};

const FilmFolder: React.FC<{ entry: DirEntry; film: MediaItem; posterUrl?: string; index: number; src: FolderSource; onOpen: () => void }> = ({ entry, film, posterUrl, index, src, onOpen }) => {
  const { playItem } = useApp();
  const menus = useItemMenus();
  // Unmatched, the folder's name says more than the file's.
  const item = useMemo(() => ({ ...film, title: entry.name, posterUrl: posterUrl || film.posterUrl }), [film, entry.name, posterUrl]);
  const open = () => {
    const m = metaOf(film);
    // Nothing known of the film (yet), or an episode after all: the folder.
    if (!m || (m.kind === 'tv' && m.episode)) onOpen();
    else openLocalDetail(film);
  };
  return (
    <PosterCard
      item={item}
      index={index}
      onOpen={open}
      onPlay={() => playItem(withMeta(film, metaOf(film)))}
      menuExtra={menus.filmFolder({ kind: src.kind, serverId: src.id, path: entry.path, name: entry.name, open: onOpen })}
    />
  );
};

const PlainFolder: React.FC<{ entry: DirEntry; index: number; posterUrl?: string; series?: boolean; onOpen: () => void; onContextMenu: (e: React.MouseEvent) => void }> = ({ entry, index, posterUrl, series, onOpen, onContextMenu }) => {
  const tr = useT();
  return (
    <div className="media-card anim-item group" data-folder="true" style={{ '--i': index } as React.CSSProperties} onContextMenu={onContextMenu}>
      <div role="button" tabIndex={0} aria-label={entry.name} onClick={onOpen} onKeyDown={(e) => e.key === 'Enter' && onOpen()} className="media-frame relative aspect-[2/3] w-full overflow-hidden">
        {posterUrl ? (
          <img src={posterUrl} alt="" draggable={false} loading="lazy" className="media-art h-full w-full object-cover" />
        ) : (
          <div className="poster-art media-art relative flex h-full w-full flex-col items-center justify-center overflow-hidden" aria-hidden="true">
            <span className="poster-mark">
              <Icon name="folder" size={34} still />
            </span>
          </div>
        )}
        <div className="media-scrim pointer-events-none absolute inset-0" />
      </div>
      <div className="mt-2.5 px-0.5">
        <div className="t-base truncate font-medium" title={entry.name}>
          {entry.name}
        </div>
        <div className="t-xs mt-0.5 truncate" style={{ color: 'var(--ink-3)' }}>
          {series ? tr('common.series') : tr('common.folder')}
        </div>
      </div>
    </div>
  );
};
