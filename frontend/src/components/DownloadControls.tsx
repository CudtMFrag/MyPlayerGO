import React, { useCallback, useMemo, useSyncExternalStore } from 'react';
import { useApp } from '../context/AppStore';
import { t, useT } from '../i18n';
import { errorMessage, isMacOS } from '../lib/bridge';
import { formatBytes } from '../lib/servers';
import { downloadIn, downloadProgress, downloadsApi, downloadsNow, useDownloadFor, useDownloadSelect, type DownloadEstimate, type DownloadItem, type DownloadKey, type DownloadRequest } from '../lib/downloads';
import { Glyph, Icon } from './icons/Icon';
import { Button, IconButton, type RoundSize } from './ui/Primitives';
import { Sheet } from './ui/Overlay';
import { useContextMenu, type MenuEntry } from './ui/ContextMenu';
import '../styles/downloads.css';

const GB = 1024 ** 3;
/** Downloads this big ask first. */
const ASK_ABOVE = 20 * GB;
/** Room kept free on the disk. */
const KEEP_FREE = GB;

/* ---------- The confirm sheets' state ---------- */

interface Ask {
  title: string;
  body?: string;
  ok: string;
  danger?: boolean;
  onOk: () => void;
}

let pending: { reqs: DownloadRequest[]; est: DownloadEstimate } | null = null;
let ask: Ask | null = null;
const listeners = new Set<() => void>();
const emit = () => listeners.forEach((f) => f());
const subscribe = (f: () => void) => {
  listeners.add(f);
  return () => {
    listeners.delete(f);
  };
};

/* ---------- Actions ---------- */

/** Starting (through the size check), pausing, cancelling and deleting downloads, with toasts. */
export function useDownloadActions() {
  const { showToast } = useApp();
  const fail = useCallback((e: unknown) => showToast(errorMessage(e)), [showToast]);

  const start = useCallback(
    async (reqs: DownloadRequest[]) => {
      if (!reqs.length) return;
      try {
        const est = await downloadsApi.estimate(reqs);
        if (est.count === 0) {
          showToast(t('downloads.toastAlready'));
          return;
        }
        if (est.totalBytes > ASK_ABOVE || est.totalBytes > est.freeBytes - KEEP_FREE) {
          pending = { reqs, est };
          emit();
          return;
        }
        await downloadsApi.start(reqs);
        showToast(est.count > 1 ? t('downloads.toastAddedN', { count: est.count }) : t('downloads.toastAdded'));
      } catch (e) {
        fail(e);
      }
    },
    [showToast, fail],
  );

  const pause = useCallback((d: DownloadItem) => void downloadsApi.pause(d.id).catch(fail), [fail]);
  const resume = useCallback((d: DownloadItem) => void downloadsApi.resume(d.id).catch(fail), [fail]);
  const reveal = useCallback((d: DownloadItem) => void downloadsApi.reveal(d.id).catch(fail), [fail]);
  // A queued task goes at once; one with data on disk asks first.
  const cancel = useCallback(
    (d: DownloadItem) => {
      const go = () => void downloadsApi.cancel(d.id).catch(fail);
      if (d.bytes <= 0) return go();
      ask = { title: t('downloads.cancelTitle'), body: t('downloads.cancelBody', { size: formatBytes(d.bytes) }), ok: t('downloads.cancel'), danger: true, onOk: go };
      emit();
    },
    [fail],
  );
  const remove = useCallback(
    (d: DownloadItem) => {
      ask = {
        title: t('downloads.deleteTitle', { title: d.episodeLabel ? `${d.title} ${d.episodeLabel}` : d.title }),
        body: d.total > 0 ? t(isMacOS() ? 'downloads.deleteBodyMac' : 'downloads.deleteBody', { size: formatBytes(d.total) }) : undefined,
        ok: t('downloads.delete'),
        danger: true,
        onOk: () =>
          void downloadsApi
            .remove(d.id)
            .then(() => showToast(t('downloads.toastDeleted')))
            .catch(fail),
      };
      emit();
    },
    [fail, showToast],
  );

  /** A task's own menu: pause / resume / retry and cancel, or reveal and delete when done. */
  const entries = useCallback(
    (d: DownloadItem, play?: () => void): MenuEntry[] => {
      if (d.state === 'done') {
        return [
          ...(play ? [{ label: t('common.play'), icon: 'play' as const, onSelect: play }, { type: 'sep' } as MenuEntry] : []),
          { label: isMacOS() ? t('menus.revealInFinder') : t('downloads.reveal'), icon: 'folder-open', onSelect: () => reveal(d) },
          { type: 'sep' },
          { label: t('downloads.delete'), icon: 'trash', danger: true, onSelect: () => remove(d) },
        ];
      }
      const first: MenuEntry =
        d.state === 'failed'
          ? { label: t('downloads.retry'), icon: 'rotate-cw', onSelect: () => resume(d) }
          : d.state === 'paused'
            ? { label: t('downloads.resume'), icon: 'download', onSelect: () => resume(d) }
            : { label: t('downloads.pause'), icon: 'pause', onSelect: () => pause(d) };
      return [first, { label: t('downloads.cancel'), icon: 'x', danger: true, onSelect: () => cancel(d) }];
    },
    [pause, resume, cancel, reveal, remove],
  );

  /** The context-menu entries of an item: 下载, or what its download allows. */
  const itemEntries = useCallback(
    (k: DownloadKey, req: () => DownloadRequest | null): MenuEntry[] => {
      const d = downloadIn(downloadsNow(), k);
      if (!d) {
        return [
          {
            label: t('downloads.download'),
            icon: 'download',
            onSelect: () => {
              const r = req();
              if (r) void start([r]);
            },
          },
        ];
      }
      if (d.state === 'done') return [{ label: t('downloads.delete'), icon: 'trash', onSelect: () => remove(d) }];
      if (d.state === 'paused' || d.state === 'failed') return [{ label: t('downloads.resume'), icon: 'download', onSelect: () => resume(d) }];
      return [{ label: t('downloads.pause'), icon: 'pause', onSelect: () => pause(d) }];
    },
    [start, remove, resume, pause],
  );

  return useMemo(() => ({ start, pause, resume, cancel, remove, reveal, entries, itemEntries }), [start, pause, resume, cancel, remove, reveal, entries, itemEntries]);
}

/* ---------- The ring ---------- */

/** A circular progress ring (queued: a short arc turning). */
export const DownloadRing: React.FC<{ size: number; stroke?: number; progress: number; phase: DownloadItem['state']; inset?: number; className?: string }> = ({ size, stroke = 2, progress, phase, inset = 0, className = '' }) => {
  const r = size / 2 - inset - stroke / 2;
  const c = 2 * Math.PI * r;
  const queued = phase === 'queued' && progress <= 0;
  const p = queued ? 0.22 : Math.max(phase === 'downloading' ? 0.03 : 0, Math.min(1, progress));
  return (
    <svg width={size} height={size} viewBox={`0 0 ${size} ${size}`} aria-hidden="true" className={`dl-ring ${queued ? 'dl-ring-spin' : ''} ${className}`} data-phase={phase}>
      <circle cx={size / 2} cy={size / 2} r={r} fill="none" strokeWidth={stroke} className="dl-ring-track" />
      <circle
        cx={size / 2}
        cy={size / 2}
        r={r}
        fill="none"
        strokeWidth={stroke}
        strokeLinecap="round"
        strokeDasharray={c}
        strokeDashoffset={c * (1 - p)}
        transform={`rotate(-90 ${size / 2} ${size / 2})`}
        className="dl-ring-bar"
      />
    </svg>
  );
};

/* ---------- The round button (detail pages, episodes) ---------- */

const SIZE_PX: Record<RoundSize, number> = { xs: 24, sm: 28, md: 34, lg: 40, xl: 52 };

/** What a download's tooltip says. */
export function downloadTip(d: DownloadItem | undefined): string {
  if (!d) return t('downloads.download');
  const pct = `${Math.floor(downloadProgress(d) * 100)}%`;
  if (d.state === 'done') return t('downloads.downloaded');
  if (d.state === 'queued') return t('downloads.queuedTip');
  if (d.state === 'paused') return t('downloads.pausedTip', { pct });
  if (d.state === 'failed') return t('downloads.failedTip');
  return t('downloads.downloadingTip', { pct });
}

/**
 * Download, in a round button: idle shows the arrow; a task shows it inside
 * its progress ring (pause while paused, an alert when it failed) and opens
 * a small menu; a finished one shows the arrow in a full ring.
 */
export const DownloadButton: React.FC<{ k: DownloadKey; request: () => DownloadRequest | null; size?: RoundSize; className?: string; tone?: 'default' | 'ghost'; tipSide?: 'top' | 'bottom' | 'left' | 'right' }> = ({ k, request, size = 'lg', className = '', tone = 'default', tipSide }) => {
  const d = useDownloadFor(k);
  const actions = useDownloadActions();
  const menu = useContextMenu();
  const px = SIZE_PX[size];
  const small = px <= 28;
  if (!d) {
    return (
      <IconButton
        icon="download"
        label={downloadTip(undefined)}
        size={size}
        tone={tone}
        tipSide={tipSide}
        className={className}
        onClick={(e) => {
          e.stopPropagation();
          const r = request();
          if (r) void actions.start([r]);
        }}
      />
    );
  }
  const icon =
    d.state === 'done' ? (
      <Glyph name="arrow-down" size={small ? 11 : 14} strokeWidth={2.4} />
    ) : d.state === 'paused' ? (
      <Icon name="pause" size={small ? 11 : 14} still />
    ) : d.state === 'failed' ? (
      <Icon name="circle-alert" size={small ? 12 : 15} still />
    ) : (
      <Icon name="download" size={small ? 11 : 14} />
    );
  return (
    <IconButton
      label={downloadTip(d)}
      size={size}
      tone={tone}
      tipSide={tipSide}
      className={`dl-btn ${className}`}
      data-phase={d.state}
      onClick={(e) => {
        e.stopPropagation();
        menu.openAt(e.currentTarget, () => actions.entries(d));
      }}
    >
      <DownloadRing size={px} stroke={small ? 1.75 : 2.25} inset={small ? 2 : 3} progress={d.state === 'done' ? 1 : downloadProgress(d)} phase={d.state} className="absolute inset-0" />
      {icon}
    </IconButton>
  );
};

/* ---------- A season's ---------- */

export interface SeasonEpisode {
  k: DownloadKey;
  req: () => DownloadRequest | null;
  watched: boolean;
}

/** Beside a season's header: 下载本季, and 下载未看的 N 集 when some were watched. */
export const SeasonDownloads: React.FC<{ eps: SeasonEpisode[] }> = ({ eps }) => {
  const tr = useT();
  const actions = useDownloadActions();
  const sig = useDownloadSelect((s) => {
    let missing = 0;
    let unwatched = 0;
    let done = 0;
    for (const e of eps) {
      const d = downloadIn(s, e.k);
      if (!d) {
        missing++;
        if (!e.watched) unwatched++;
      } else if (d.state === 'done') done++;
    }
    return `${missing}:${unwatched}:${done}`;
  });
  if (!eps.length) return null;
  const [missing, unwatched, done] = sig.split(':').map(Number);
  const watched = eps.some((e) => e.watched);
  const go = (list: SeasonEpisode[]) => {
    const reqs = list.filter((e) => !downloadIn(downloadsNow(), e.k)).map((e) => e.req()).filter((r): r is DownloadRequest => Boolean(r));
    void actions.start(reqs);
  };
  if (missing === 0) {
    return done === eps.length ? (
      <span className="t-xs flex items-center gap-1" style={{ color: 'var(--ink-3)' }}>
        <Glyph name="arrow-down" size={13} strokeWidth={2.2} />
        {tr('downloads.seasonDownloaded')}
      </span>
    ) : null;
  }
  return (
    <div className="flex items-center gap-1.5">
      {watched && unwatched > 0 && unwatched < missing && (
        <Button size="sm" variant="ghost" onClick={() => go(eps.filter((e) => !e.watched))}>
          {tr('downloads.downloadUnwatched', { count: unwatched })}
        </Button>
      )}
      <Button size="sm" variant="ghost" icon="download" onClick={() => go(eps)}>
        {tr('downloads.downloadSeason')}
      </Button>
    </div>
  );
};

/* ---------- The card mark ---------- */

/** 'done', 'run:<percent>' for an unfinished task, '' for none (a primitive, so cards redraw only when it changes). */
function useDownloadMark(k: DownloadKey | null): string {
  return useDownloadSelect((s) => {
    const d = k ? downloadIn(s, k) : undefined;
    if (!d) return '';
    if (d.state === 'done') return 'done';
    return `${d.state}:${Math.round(downloadProgress(d) * 40)}`;
  });
}

/** A card's corner mark: downloaded (an arrow in a disc), or a small ring while it downloads. */
export const DownloadMark: React.FC<{ k: DownloadKey | null; className?: string }> = ({ k, className = '' }) => {
  const tr = useT();
  const mark = useDownloadMark(k);
  if (!mark) return null;
  if (mark === 'done') {
    return (
      <span className={`dl-mark ${className}`} data-tip={tr('downloads.downloaded')}>
        <Glyph name="arrow-down" size={11} strokeWidth={2.6} />
      </span>
    );
  }
  const [phase, n] = mark.split(':');
  return (
    <span className={`dl-mark dl-mark-run ${className}`} data-tip={tr('downloads.inProgress')}>
      <DownloadRing size={12} stroke={2} progress={Number(n) / 40} phase={phase as DownloadItem['state']} />
    </span>
  );
};

/* ---------- The sheets ---------- */

/** The size check before a big download, and the small confirms (cancel, delete). */
export const DownloadConfirmHost: React.FC = () => {
  const tr = useT();
  const { showToast } = useApp();
  useSyncExternalStore(subscribe, () => `${pending ? 'p' : ''}${ask ? 'a' : ''}`);
  const close = () => {
    pending = null;
    emit();
  };
  const closeAsk = () => {
    ask = null;
    emit();
  };
  const est = pending?.est;
  const room = est ? est.freeBytes - KEEP_FREE : 0;
  const short = est ? est.totalBytes > room : false;
  const share = est && est.freeBytes > 0 ? Math.min(1, est.totalBytes / est.freeBytes) : 1;
  const confirm = () => {
    const p = pending;
    close();
    if (!p) return;
    void downloadsApi
      .start(p.reqs)
      .then(() => showToast(p.est.count > 1 ? t('downloads.toastAddedN', { count: p.est.count }) : t('downloads.toastAdded')))
      .catch((e) => showToast(errorMessage(e)));
  };
  return (
    <>
      <Sheet
        open={Boolean(pending)}
        onClose={close}
        width={440}
        title={tr('downloads.confirmTitle')}
        footer={
          <div className="flex w-full justify-end gap-2">
            <Button onClick={close}>{tr('common.cancel')}</Button>
            <Button variant="primary" icon="download" disabled={short} onClick={confirm} data-autofocus>
              {tr('downloads.confirmStart')}
            </Button>
          </div>
        }
      >
        {est && (
          <div className="pb-1">
            <div className="t-base" style={{ color: 'var(--ink-1)' }}>
              {tr('downloads.confirmBody', { count: est.count, size: est.totalBytes > 0 ? formatBytes(est.totalBytes) : tr('common.unknown') })}
            </div>
            {est.unknown > 0 && (
              <div className="t-xs mt-1" style={{ color: 'var(--ink-3)' }}>
                {tr('downloads.confirmUnknown', { count: est.unknown })}
              </div>
            )}
            <div className="dl-space mt-4" data-short={short || undefined}>
              <span style={{ width: `${Math.max(2, share * 100)}%` }} />
            </div>
            <div className="t-xs t-num mt-2 flex items-baseline justify-between gap-3" style={{ color: 'var(--ink-3)' }}>
              <span className="shrink-0">{tr('downloads.free', { size: formatBytes(est.freeBytes) })}</span>
              <span className="t-mono min-w-0 truncate" title={est.dir}>
                {est.dir}
              </span>
            </div>
            {short && (
              <div className="t-xs mt-3 flex items-center gap-1.5" style={{ color: 'var(--err)' }}>
                <Icon name="circle-alert" size={14} still />
                {tr('downloads.confirmShort', { size: formatBytes(est.totalBytes - room) })}
              </div>
            )}
          </div>
        )}
      </Sheet>
      <Sheet
        open={Boolean(ask)}
        onClose={closeAsk}
        width={400}
        title={ask?.title}
        footer={
          <div className="flex w-full justify-end gap-2">
            <Button onClick={closeAsk}>{tr('downloads.keep')}</Button>
            <Button
              variant={ask?.danger ? 'danger' : 'primary'}
              data-autofocus
              onClick={() => {
                const a = ask;
                closeAsk();
                a?.onOk();
              }}
            >
              {ask?.ok}
            </Button>
          </div>
        }
      >
        {ask?.body ? (
          <div className="t-base pb-1" style={{ color: 'var(--ink-2)' }}>
            {ask.body}
          </div>
        ) : null}
      </Sheet>
    </>
  );
};
