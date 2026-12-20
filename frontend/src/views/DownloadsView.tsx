import React, { useEffect, useMemo, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { errorMessage, isMacOS } from '../lib/bridge';
import { formatBytes } from '../lib/servers';
import { downloadProgress, downloadsApi, isFolderList, isRunning, itemFromDownload, seriesTitle, statusLine, useDownloads, type DownloadFile, type DownloadItem } from '../lib/downloads';
import { useDownloadActions } from '../components/DownloadControls';
import { Art, PlayOrb } from '../components/MediaCard';
import { SectionHead } from '../components/Shelf';
import { Glyph, Icon } from '../components/icons/Icon';
import { Button, EmptyState, IconButton } from '../components/ui/Primitives';
import { useContextMenu } from '../components/ui/ContextMenu';
import type { MediaItem } from '../types/app';
import '../styles/downloads.css';

/** Finished downloads as cards: films alone, a series' episodes together (two or more). */
type Shelved = { kind: 'one'; d: DownloadItem; at: number } | { kind: 'series'; title: string; eps: DownloadItem[]; at: number };

function shelve(done: DownloadItem[]): Shelved[] {
  const bySeries = new Map<string, DownloadItem[]>();
  for (const d of done) {
    const s = seriesTitle(d);
    if (!s) continue;
    const list = bySeries.get(s);
    if (list) list.push(d);
    else bySeries.set(s, [d]);
  }
  const out: Shelved[] = [];
  const placed = new Set<string>();
  for (const d of done) {
    const s = seriesTitle(d);
    const eps = s ? bySeries.get(s)! : null;
    if (eps && eps.length > 1) {
      if (placed.has(s)) continue;
      placed.add(s);
      const sorted = [...eps].sort((a, b) => (a.episodeLabel || a.path).localeCompare(b.episodeLabel || b.path, 'zh-CN', { numeric: true }));
      out.push({ kind: 'series', title: s, eps: sorted, at: Math.max(...eps.map((e) => e.doneAt || e.addedAt)) });
    } else out.push({ kind: 'one', d, at: d.doneAt || d.addedAt });
  }
  return out.sort((a, b) => b.at - a.at);
}

const totalOf = (list: DownloadItem[]) => list.reduce((n, d) => n + (d.total || d.bytes), 0);

export const DownloadsView: React.FC = () => {
  const tr = useT();
  const s = useDownloads();
  const { showToast } = useApp();
  const [series, setSeries] = useState<string | null>(null);
  const [folderId, setFolderId] = useState<string | null>(null);
  const active = s.items.filter((d) => d.state !== 'done');
  const done = useMemo(() => s.items.filter((d) => d.state === 'done'), [s.items]);
  const shelved = useMemo(() => shelve(done), [done]);
  const open = series ? shelved.find((x): x is Extract<Shelved, { kind: 'series' }> => x.kind === 'series' && x.title === series) : undefined;
  const folder = folderId ? done.find((d) => d.id === folderId) : undefined;
  useEffect(() => {
    if (series && !open) setSeries(null);
    if (folderId && !folder) setFolderId(null);
  }, [series, open, folderId, folder]);

  if (open) return <SeriesEpisodes title={open.title} eps={open.eps} onBack={() => setSeries(null)} />;
  if (folder) return <FolderFiles d={folder} onBack={() => setFolderId(null)} />;

  if (s.items.length === 0) {
    return <EmptyState icon="download" title={tr('downloads.emptyTitle')} description={tr('downloads.emptyDesc')} />;
  }

  const running = active.some(isRunning);
  const paused = active.some((d) => d.state === 'paused');
  const fail = (e: unknown) => showToast(errorMessage(e));
  return (
    <div className="space-y-9 px-6 pt-2 pb-12">
      <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-3">
        <div className="min-w-0">
          <div className="t-base t-num font-medium">{done.length > 0 ? tr('downloads.summary', { count: done.length, size: formatBytes(totalOf(done)) }) : tr('downloads.summaryActive', { count: active.length })}</div>
          <div className="t-xs t-num mt-1 flex flex-wrap items-center gap-x-4 gap-y-1" style={{ color: 'var(--ink-3)' }}>
            {s.freeBytes > 0 && (
              <span data-tip={s.dir || undefined} data-tip-side="bottom">
                {tr('downloads.free', { size: formatBytes(s.freeBytes) })}
              </span>
            )}
            {s.pausedForPlayback && (
              <span className="flex items-center gap-1">
                <Icon name="pause" size={12} still />
                {tr('downloads.pausedForPlayback')}
              </span>
            )}
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-2">
          {running ? (
            <Button size="sm" icon="pause" onClick={() => void downloadsApi.pauseAll().catch(fail)}>
              {tr('downloads.pauseAll')}
            </Button>
          ) : paused ? (
            <Button size="sm" icon="download" onClick={() => void downloadsApi.resumeAll().catch(fail)}>
              {tr('downloads.resumeAll')}
            </Button>
          ) : null}
          <Button size="sm" icon="folder-open" onClick={() => void downloadsApi.openDir().catch(fail)}>
            {tr('downloads.openDir')}
          </Button>
        </div>
      </div>

      {active.length > 0 && (
        <section>
          <SectionHead title={tr('downloads.sectionActive')} meta={active.length} />
          <div className="card p-1.5">
            {active.map((d, i) => (
              <TaskRow key={d.id} d={d} index={i} />
            ))}
          </div>
        </section>
      )}

      {shelved.length > 0 && (
        <section>
          <SectionHead title={tr('downloads.sectionDone')} meta={done.length} />
          <div className="grid gap-x-4 gap-y-7" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(150px, 1fr))' }}>
            {shelved.map((x, i) => (x.kind === 'one' ? <DoneCard key={x.d.id} d={x.d} index={i} onOpenFolder={() => setFolderId(x.d.id)} /> : <SeriesCard key={`s:${x.title}`} title={x.title} eps={x.eps} index={i} onOpen={() => setSeries(x.title)} />))}
          </div>
        </section>
      )}
    </div>
  );
};

/** The library's item of a download (its scraped look, how far it was watched). */
function useItemOf(d: DownloadItem): MediaItem {
  const { media } = useApp();
  return useMemo(() => itemFromDownload(d, d.mediaId ? media.find((m) => m.id === d.mediaId) : undefined), [d, media]);
}

/* ---------- An unfinished task ---------- */

const TaskRow: React.FC<{ d: DownloadItem; index: number }> = ({ d, index }) => {
  const tr = useT();
  const actions = useDownloadActions();
  const item = useItemOf(d);
  const p = downloadProgress(d);
  const failed = d.state === 'failed';
  return (
    <div className="dl-row anim-item flex items-center gap-3.5 rounded-[12px] px-2.5 py-2.5" style={{ '--i': Math.min(index, 12) } as React.CSSProperties}>
      <div className="dl-thumb relative h-[54px] w-[36px] shrink-0 overflow-hidden rounded-[6px]" style={{ boxShadow: 'inset 0 0 0 0.5px var(--line)' }}>
        <Art item={item} aspect="poster" bare />
      </div>
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-baseline gap-2">
          <span className="t-base truncate font-medium" title={d.title}>
            {d.title}
          </span>
          {d.episodeLabel && (
            <span className="t-xs t-num shrink-0" style={{ color: 'var(--ink-3)' }}>
              {d.episodeLabel}
            </span>
          )}
        </div>
        <div className="dl-bar mt-2" data-phase={d.state === 'downloading' && d.speed <= 0 ? 'stalled' : d.state}>
          <span style={{ width: `${Math.max(d.state === 'downloading' ? 1 : 0, p * 100)}%` }} />
        </div>
        <div className="t-xs t-num mt-1.5 flex min-w-0 gap-3" style={{ color: failed ? 'var(--err)' : 'var(--ink-3)' }}>
          <span className="min-w-0 truncate" title={failed ? d.error : undefined}>
            {statusLine(d)}
          </span>
          {d.folder && d.files ? <span className="shrink-0">{tr('downloads.fileOf', { done: Math.min(d.files, (d.filesDone ?? 0) + (d.state === 'downloading' ? 1 : 0)) || 1, total: d.files })}</span> : null}
        </div>
      </div>
      <div className="flex shrink-0 items-center gap-1.5">
        {failed ? (
          <IconButton icon="rotate-cw" label={tr('downloads.retry')} size="sm" onClick={() => actions.resume(d)} />
        ) : d.state === 'paused' ? (
          <IconButton icon="download" label={tr('downloads.resume')} size="sm" onClick={() => actions.resume(d)} />
        ) : (
          <IconButton icon="pause" label={tr('downloads.pause')} size="sm" onClick={() => actions.pause(d)} />
        )}
        <IconButton glyph="x" label={tr('downloads.cancel')} size="sm" tone="danger" onClick={() => actions.cancel(d)} />
      </div>
    </div>
  );
};

/* ---------- Finished ones ---------- */

const MoreButton: React.FC<{ onOpen: (el: HTMLElement) => void }> = ({ onOpen }) => {
  const tr = useT();
  return (
    <button
      type="button"
      aria-label={tr('common.more')}
      data-tip={tr('common.more')}
      onClick={(e) => {
        e.stopPropagation();
        onOpen(e.currentTarget);
      }}
      className="fav-btn absolute top-2 right-2 flex h-8 w-8 items-center justify-center rounded-full text-white"
    >
      <Glyph name="more" size={15} />
    </button>
  );
};

const DoneCard: React.FC<{ d: DownloadItem; index: number; onOpenFolder: () => void }> = ({ d, index, onOpenFolder }) => {
  const tr = useT();
  const { playItem } = useApp();
  const actions = useDownloadActions();
  const menu = useContextMenu();
  const item = useItemOf(d);
  // A plain folder opens its list of videos; a disc folder plays as a disc.
  const list = isFolderList(d);
  const play = () => (list ? onOpenFolder() : playItem(item));
  const entries = () => actions.entries(d, play);
  return (
    <div className="media-card anim-item group" style={{ '--i': Math.min(index, 14) } as React.CSSProperties} onContextMenu={(e) => menu.open(e, entries)}>
      <div role="button" tabIndex={0} aria-label={list ? d.title : tr('detail.playAria', { title: d.title })} onClick={play} onKeyDown={(e) => e.key === 'Enter' && play()} className="media-frame relative aspect-[2/3] w-full overflow-hidden">
        <Art item={item} aspect="poster" />
        <div className="media-scrim pointer-events-none absolute inset-0" />
        <MoreButton onOpen={(el) => menu.openAt(el, entries, 'end')} />
        {!list && (
          <div className="pointer-events-none absolute inset-0 flex items-center justify-center">
            <PlayOrb />
          </div>
        )}
        {item.progress > 0.02 && item.progress < 0.98 && (
          <div className="absolute inset-x-2.5 bottom-2.5 h-[3px] overflow-hidden rounded-full bg-white/25">
            <div className="h-full rounded-full" style={{ width: `${Math.round(item.progress * 100)}%`, background: 'var(--accent)' }} />
          </div>
        )}
      </div>
      <div className="mt-2.5 px-0.5">
        <div className="t-base truncate font-medium" title={d.title}>
          {d.title}
          {d.episodeLabel ? <span style={{ color: 'var(--ink-3)' }}>{' '}{d.episodeLabel}</span> : null}
        </div>
        <div className="t-xs t-num mt-0.5 truncate" style={{ color: 'var(--ink-3)' }}>
          {[list && d.files ? tr('downloads.filesCount', { count: d.files }) : d.year ? String(d.year) : '', d.total > 0 ? formatBytes(d.total) : ''].filter(Boolean).join(' ')}
        </div>
      </div>
    </div>
  );
};

/** A finished folder download's videos, as rows (playing one uses its local file). */
const FolderFiles: React.FC<{ d: DownloadItem; onBack: () => void }> = ({ d, onBack }) => {
  const tr = useT();
  const { playItem, showToast } = useApp();
  const [files, setFiles] = useState<DownloadFile[] | null>(null);
  useEffect(() => {
    let alive = true;
    void downloadsApi
      .files(d.id)
      .then((f) => alive && setFiles(f))
      .catch((e) => {
        if (alive) setFiles([]);
        showToast(errorMessage(e));
      });
    return () => {
      alive = false;
    };
  }, [d.id]);
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      if (e.key === 'Backspace' && !(t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable))) {
        e.preventDefault();
        onBack();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onBack]);
  const play = (f: DownloadFile) => {
    const name = f.name.split('/').pop() || f.name;
    const title = name.replace(/\.[^.]+$/, '');
    playItem(itemFromDownload({ ...d, id: `${d.id}/${f.name}`, mediaId: undefined, remoteId: undefined, folder: false, path: f.path, title, originalTitle: '', episodeLabel: undefined, kind: 'movie', year: undefined, total: f.size, posterUrl: undefined, backdropUrl: undefined }));
  };
  return (
    <div className="anim-fade space-y-5 px-6 pt-2 pb-12">
      <div className="flex min-w-0 items-center gap-3">
        <IconButton glyph="arrow-left" label={tr('common.back')} kbd="Backspace" size="sm" onClick={onBack} />
        <h2 className="t-lg min-w-0 truncate font-semibold">{d.title}</h2>
        <span className="t-xs t-num shrink-0" style={{ color: 'var(--ink-3)' }}>
          {[files ? tr('downloads.filesCount', { count: files.length }) : '', d.total > 0 ? formatBytes(d.total) : ''].filter(Boolean).join(' ')}
        </span>
        <span className="flex-1" />
        <Button size="sm" icon="folder-open" onClick={() => void downloadsApi.reveal(d.id).catch((e) => showToast(errorMessage(e)))}>
          {isMacOS() ? tr('menus.revealInFinder') : tr('downloads.reveal')}
        </Button>
      </div>
      {files && files.length === 0 ? (
        <div className="t-sm" style={{ color: 'var(--ink-3)' }}>
          {tr('downloads.noVideos')}
        </div>
      ) : (
        <div className="card p-1.5">
          {(files || []).map((f, i) => (
            <div
              key={f.path}
              role="button"
              tabIndex={0}
              onClick={() => play(f)}
              onKeyDown={(e) => e.key === 'Enter' && play(f)}
              className="anim-item ease-ui group flex h-[52px] items-center gap-3.5 rounded-[12px] px-3 hover:bg-[var(--row-hover)]"
              style={{ '--i': Math.min(i, 12) } as React.CSSProperties}
            >
              <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
                <Icon name="film" size={15} still />
              </span>
              <div className="t-base min-w-0 flex-1 truncate" title={f.name}>
                {f.name}
              </div>
              <span className="t-xs t-num w-[72px] shrink-0 text-right" style={{ color: 'var(--ink-3)' }}>
                {f.size > 0 ? formatBytes(f.size) : ''}
              </span>
              <button
                type="button"
                aria-label={tr('common.play')}
                onClick={(e) => {
                  e.stopPropagation();
                  play(f);
                }}
                className="row-play flex h-8 w-8 shrink-0 items-center justify-center rounded-full"
                style={{ background: 'var(--accent)', color: 'var(--accent-fg)' }}
              >
                <Icon name="play" size={15} still />
              </button>
            </div>
          ))}
        </div>
      )}
    </div>
  );
};

const SeriesCard: React.FC<{ title: string; eps: DownloadItem[]; index: number; onOpen: () => void }> = ({ title, eps, index, onOpen }) => {
  const tr = useT();
  const cover = useItemOf(eps[0]);
  return (
    <div className="media-card anim-item group" style={{ '--i': Math.min(index, 14) } as React.CSSProperties}>
      <div role="button" tabIndex={0} aria-label={title} onClick={onOpen} onKeyDown={(e) => e.key === 'Enter' && onOpen()} className="media-frame relative aspect-[2/3] w-full overflow-hidden">
        <Art item={{ ...cover, title, episodeLabel: undefined }} aspect="poster" />
        <div className="media-scrim pointer-events-none absolute inset-0" />
        <span className="absolute top-2 right-2 inline-flex h-[20px] min-w-[20px] items-center justify-center rounded-full px-1.5 text-[11px] font-bold text-white" style={{ background: 'rgba(12,13,16,0.6)' }}>
          {eps.length}
        </span>
      </div>
      <div className="mt-2.5 px-0.5">
        <div className="t-base truncate font-medium" title={title}>
          {title}
        </div>
        <div className="t-xs t-num mt-0.5 truncate" style={{ color: 'var(--ink-3)' }}>
          {[tr('downloads.episodes', { count: eps.length }), formatBytes(totalOf(eps))].join(' ')}
        </div>
      </div>
    </div>
  );
};

/** A downloaded series' episodes, as rows. */
const SeriesEpisodes: React.FC<{ title: string; eps: DownloadItem[]; onBack: () => void }> = ({ title, eps, onBack }) => {
  const tr = useT();
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      if (e.key === 'Backspace' && !(t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable))) {
        e.preventDefault();
        onBack();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onBack]);
  return (
    <div className="anim-fade space-y-5 px-6 pt-2 pb-12">
      <div className="flex min-w-0 items-center gap-3">
        <IconButton glyph="arrow-left" label={tr('common.back')} kbd="Backspace" size="sm" onClick={onBack} />
        <h2 className="t-lg min-w-0 truncate font-semibold">{title}</h2>
        <span className="t-xs t-num shrink-0" style={{ color: 'var(--ink-3)' }}>
          {[tr('downloads.episodes', { count: eps.length }), formatBytes(totalOf(eps))].join(' ')}
        </span>
      </div>
      <div className="card p-1.5">
        {eps.map((d, i) => (
          <EpisodeRow key={d.id} d={d} index={i} />
        ))}
      </div>
    </div>
  );
};

const EpisodeRow: React.FC<{ d: DownloadItem; index: number }> = ({ d, index }) => {
  const tr = useT();
  const { playItem } = useApp();
  const actions = useDownloadActions();
  const menu = useContextMenu();
  const item = useItemOf(d);
  const play = () => playItem(item);
  const entries = () => actions.entries(d, play);
  return (
    <div
      role="button"
      tabIndex={0}
      onClick={play}
      onKeyDown={(e) => e.key === 'Enter' && play()}
      onContextMenu={(e) => menu.open(e, entries)}
      className="anim-item ease-ui group flex h-[60px] items-center gap-3.5 rounded-[12px] px-2.5 hover:bg-[var(--row-hover)]"
      style={{ '--i': Math.min(index, 12) } as React.CSSProperties}
    >
      <div className="relative h-[44px] w-[78px] shrink-0 overflow-hidden rounded-[7px]" style={{ boxShadow: 'inset 0 0 0 0.5px var(--line)' }}>
        <Art item={item} aspect="wide" bare />
      </div>
      <div className="min-w-0 flex-1">
        <div className="t-base truncate font-medium">{d.episodeLabel || d.title}</div>
        <div className="t-xs t-num truncate" style={{ color: 'var(--ink-3)' }}>
          {d.episodeLabel && d.title !== seriesTitle(d) ? d.title : d.localPath}
        </div>
      </div>
      <span className="t-xs t-num w-[72px] shrink-0 text-right" style={{ color: 'var(--ink-3)' }}>
        {d.total > 0 ? formatBytes(d.total) : ''}
      </span>
      <IconButton
        glyph="more"
        label={tr('common.more')}
        size="sm"
        tone="ghost"
        onClick={(e) => {
          e.stopPropagation();
          menu.openAt(e.currentTarget, entries, 'end');
        }}
      />
      <button
        type="button"
        aria-label={tr('common.play')}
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
