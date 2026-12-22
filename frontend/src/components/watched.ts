import { useCallback, useMemo } from 'react';
import { useApp } from '../context/AppStore';
import { desktopBridge, errorMessage } from '../lib/bridge';
import type { MediaItem } from '../types/app';
import { msOverride, setMSOverride, useMSOverridesVersion } from './ms/msCore';

/** How much of a file counts as having watched it (Go: store.WatchedShare). */
export const WATCHED_SHARE = 0.95;

/** Films and episodes can be marked; music can't. */
export function markable(item: MediaItem): boolean {
  return item.kind !== 'music' && Boolean(item.path);
}

/**
 * 已看: whether a file was watched (played to its end, or marked), and
 * marking it. A media server's item goes by the server's own mark.
 */
export function useWatchedMarks() {
  const { watchedIds, history, markWatched, showToast } = useApp();
  const overrides = useMSOverridesVersion();
  const finished = useMemo(() => new Set(history.filter((h) => h.durationSec > 0 && h.positionSec >= h.durationSec * WATCHED_SHARE).map((h) => h.path)), [history]);
  const isWatched = useCallback(
    (item: MediaItem) => {
      if (item.remoteId) return msOverride(item.serverId, item.remoteId)?.played ?? Boolean(item.watched);
      return watchedIds.has(item.id) || finished.has(item.path);
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [watchedIds, finished, overrides],
  );
  const setWatched = (items: MediaItem[], on: boolean) => {
    for (const it of items) {
      if (!it.remoteId) continue;
      const { serverId, remoteId } = it;
      setMSOverride(serverId, remoteId, { played: on, ...(on ? { positionSec: 0 } : {}) });
      desktopBridge.msSetPlayed(serverId, remoteId, on).catch((e) => {
        setMSOverride(serverId, remoteId, { played: !on });
        showToast(errorMessage(e));
      });
    }
    markWatched(items.map((it) => ({ id: it.id, path: it.path, remote: Boolean(it.remoteId) })), on);
  };
  return { isWatched, setWatched };
}
