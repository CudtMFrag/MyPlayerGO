import React, { useEffect, useMemo, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { desktopBridge, errorMessage } from '../lib/bridge';
import type { FolderSource } from '../lib/folderCover';
import { metaKey, showsScrapedTitle, useMeta, useMetaList } from '../lib/meta';
import { registerFolderItems } from '../lib/queue';
import type { DirEntry, FolderCover, FolderEpisode, HistoryEntry, MediaItem, MetaView } from '../types/app';
import { Glyph } from './icons/Icon';
import { LocalSeriesPage, type LocalSeriesGroup } from './LocalSeries';
import { PlayOrb } from './MediaCard';
import { useItemMenus } from './menus';
import { PosterArt } from './PosterArt';
import { useContextMenu } from './ui/ContextMenu';
import { Button, EmptyState, IconButton } from './ui/Primitives';
import { useWatchedMarks } from './watched';

/*
 * A show kept in a folder of its own, its episodes there or in season
 * folders: one poster on the wall, and a page with every season. The
 * poster and title come with the match of its first episode.
 */

const load = (src: FolderSource, path: string) => desktopBridge.folderEpisodes(src.kind, src.id, path);

/** The episode to go on with: the one left half way last, else the one after the last watched, else the first. */
function nextEpisode(eps: FolderEpisode[], watched: (m: MediaItem) => boolean, history: HistoryEntry[]): MediaItem {
  const at = new Map(eps.map((e) => [e.item.path, e.item]));
  const partial = history.filter((h) => at.has(h.path) && h.durationSec > 0 && h.positionSec > h.durationSec * 0.02 && h.positionSec < h.durationSec * 0.95).sort((a, b) => b.playedAt - a.playedAt)[0];
  if (partial) return at.get(partial.path)!;
  let last = -1;
  eps.forEach((e, i) => {
    if (watched(e.item)) last = i;
  });
  return eps[last + 1 < eps.length ? last + 1 : 0].item;
}

export const ShowFolder: React.FC<{
  entry: DirEntry;
  show: NonNullable<FolderCover['show']>;
  posterUrl?: string;
  meta: MetaView | null;
  index: number;
  src: FolderSource;
  onOpenShow: () => void;
  onOpen: () => void;
}> = ({ entry, show, posterUrl, meta, index, src, onOpenShow, onOpen }) => {
  const t = useT();
  const { playItem, watchedIds, history, showToast } = useApp();
  const { isWatched, setWatched } = useWatchedMarks();
  const menu = useContextMenu();
  const menus = useItemMenus();
  const n = show.ids.length;
  const done = show.ids.filter((id) => watchedIds.has(id)).length;
  const all = done >= n;
  const title = (!show.season && showsScrapedTitle() && meta?.kind === 'tv' && meta.title) || entry.name;
  const poster = posterUrl || meta?.posterUrl;
  const fail = (e: unknown) => showToast(errorMessage(e));
  const play = () =>
    void load(src, entry.path)
      .then((eps) => {
        registerFolderItems(eps.map((e) => e.item));
        playItem(nextEpisode(eps, isWatched, history));
      })
      .catch(fail);
  const markAll = () =>
    void load(src, entry.path)
      .then((eps) => setWatched(eps.map((e) => e.item), !all))
      .catch(fail);
  const onContextMenu = (e: React.MouseEvent) =>
    menu.open(e, () => [
      { label: t('detail.series.viewAllEpisodes'), icon: 'tv', onSelect: onOpenShow },
      { label: t('common.play'), icon: 'play', onSelect: play },
      { type: 'sep' },
      { label: all ? t('detail.series.markAllUnwatched') : t('detail.series.markAllWatched'), icon: all ? 'eye-off' : 'circle-check', onSelect: markAll },
      { type: 'sep' },
      ...menus.filmFolder({ kind: src.kind, serverId: src.id, path: entry.path, name: entry.name, open: onOpen }),
    ]);
  const hint = all ? t('detail.series.allWatched') : done > 0 ? t('detail.series.watchedCount', { count: done }) : '';
  return (
    <div className="media-card anim-item group" style={{ '--i': index } as React.CSSProperties} onContextMenu={onContextMenu}>
      <div
        role="button"
        tabIndex={0}
        aria-label={t('detail.series.ariaLabel', { title, count: n })}
        onClick={onOpenShow}
        onKeyDown={(e) => e.key === 'Enter' && onOpenShow()}
        className="media-frame relative aspect-[2/3] w-full overflow-hidden"
      >
        {poster ? (
          <img src={poster} alt="" draggable={false} loading="lazy" className="media-art h-full w-full object-cover" />
        ) : (
          <PosterArt media={{ ...show.sample, title, episodeLabel: undefined }} aspect="poster" className="media-art" />
        )}
        <div className="media-scrim pointer-events-none absolute inset-0" />
        <span className={`ms-corner ${all ? 'ms-corner-done' : ''}`} style={all ? undefined : { background: 'rgba(12,13,16,0.6)', color: '#fff' }}>
          {all ? <Glyph name="check" size={11} strokeWidth={3} /> : n - done}
        </span>
        <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
          <PlayOrb onPlay={play} />
        </div>
      </div>
      <div className="mt-2.5 px-0.5">
        <div className="t-base truncate font-medium" title={title}>
          {title}
        </div>
        <div className="t-xs t-num mt-0.5 truncate" style={{ color: 'var(--ink-3)' }}>
          {[t('detail.series.episodesCount', { count: n }), hint].filter(Boolean).join('\u3000')}
        </div>
      </div>
    </div>
  );
};

/** The match of a show folder's sample episode (null: none yet, or a film). */
export function useShowMeta(show: FolderCover['show']): MetaView | null {
  const m = useMeta(show?.sample);
  return m?.kind === 'tv' ? m : null;
}

/** Every season of a show's folder. */
export const FolderShowPage: React.FC<{ src: FolderSource; path: string; name: string; posterUrl?: string; onBack: () => void }> = ({ src, path, name, posterUrl, onBack }) => {
  const t = useT();
  const [eps, setEps] = useState<FolderEpisode[] | null>(null);
  const [error, setError] = useState('');
  const [again, setAgain] = useState(0);
  const { kind, id } = src;
  useEffect(() => {
    let live = true;
    setError('');
    load({ kind, id }, path)
      .then((r) => live && setEps(r))
      .catch((e) => live && setError(errorMessage(e)));
    return () => {
      live = false;
    };
  }, [kind, id, path, again]);
  const items = useMemo(() => (eps ?? []).map((e) => e.item), [eps]);
  // Previous / next episode of what plays from here, across the seasons.
  useEffect(() => {
    if (items.length) registerFolderItems(items);
  }, [items]);
  const metas = useMetaList(items);
  const sig = metas.map((m) => (m ? `${m.source}${m.id}${m.season ?? ''}x${m.episode ?? ''}${m.title}` : '')).join(',');
  const group = useMemo<LocalSeriesGroup | null>(() => {
    if (!eps?.length) return null;
    const found = metas.find((m) => m?.kind === 'tv' && m.posterUrl) ?? metas.find((m) => m?.kind === 'tv');
    const bare: MetaView = { key: '', source: '', id: 0, kind: 'tv', title: name, originalTitle: '', year: 0, overview: '', tagline: '', genres: [], rating: 0, runtimeMin: 0, cast: [], locked: false };
    const show = { ...(found ?? bare), posterUrl: posterUrl || found?.posterUrl };
    return {
      key: `folder|${kind}|${id}|${path}`,
      meta: show,
      // An episode without a match goes by its name's numbers.
      episodes: eps.map((e, i) => {
        const m = metas[i];
        const base = m?.kind === 'tv' ? m : { ...bare, title: show.title, backdropUrl: show.backdropUrl, key: metaKey(e.item) };
        return { item: e.item, meta: { ...base, season: m?.season || e.season, episode: m?.episode || e.episode } };
      }),
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [eps, sig, name, posterUrl, kind, id, path]);
  if (group) return <LocalSeriesPage group={group} onBack={onBack} />;
  return (
    <div className="px-6 pt-2">
      <IconButton glyph="arrow-left" label={t('common.back')} size="sm" onClick={onBack} />
      {error ? (
        <EmptyState icon="circle-alert" title={t('browser.openError')} description={error}>
          <Button variant="primary" icon="rotate-cw" onClick={() => setAgain((x) => x + 1)}>
            {t('common.retry')}
          </Button>
        </EmptyState>
      ) : (
        <div className="flex min-h-[320px] items-center justify-center" style={{ color: 'var(--ink-3)' }}>
          <span className="spinner anim-fade" style={{ width: 22, height: 22 }} />
        </div>
      )}
    </div>
  );
};
