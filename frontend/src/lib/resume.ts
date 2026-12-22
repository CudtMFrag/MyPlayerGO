import type { HistoryEntry, MediaItem } from '../types/app';

/** What the history has of a file on the user's own folders. */
function played(item: MediaItem, history: HistoryEntry[]): HistoryEntry | undefined {
  if (item.remoteId) return undefined;
  return history.find((x) => x.path === item.path) ?? history.find((x) => x.mediaId === item.id);
}

/**
 * How far a file was watched, 0..1. A library scan knows nothing of it for
 * a file on the user's own folders: the history does. A media server's item
 * brings its own.
 */
export function watchProgress(item: MediaItem, history: HistoryEntry[]): number {
  const h = played(item, history);
  if (h && h.durationSec > 0) return Math.min(1, h.positionSec / h.durationSec);
  return item.progress || 0;
}

/**
 * Where playing a file goes on, in seconds (0: not known). A file on the
 * user's own folders has no length until it is opened, so its place comes
 * from the history, which has it exactly.
 */
export function resumeSec(item: MediaItem, history: HistoryEntry[]): number {
  const h = played(item, history);
  if (h && h.positionSec > 0) return Math.round(h.positionSec);
  return Math.round((item.durationSec || 0) * (item.progress || 0));
}
