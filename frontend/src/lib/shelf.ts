import type { MediaItem } from '../types/app';
import type { FolderSource } from './folderCover';

/** A show's folder on a home shelf, with the episodes the scan found. */
export interface ShelfShow {
  key: string;
  src: FolderSource;
  path: string;
  name: string;
  season: boolean;
  /** In name order. */
  episodes: MediaItem[];
}

export type ShelfUnit = { item: MediaItem; show?: undefined } | { item?: undefined; show: ShelfShow };

/** A library's files as the home shows them: a show's episodes are one
 * poster, where the first of them stands. */
export function shelfUnits(items: MediaItem[]): ShelfUnit[] {
  const shows = new Map<string, ShelfShow>();
  const out: ShelfUnit[] = [];
  for (const item of items) {
    if (!item.showPath) {
      out.push({ item });
      continue;
    }
    const src: FolderSource = item.shortcutId ? { kind: 'shortcut', id: item.shortcutId } : { kind: 'server', id: item.serverId };
    const key = `${src.kind}|${src.id}|${item.showPath}`;
    let show = shows.get(key);
    if (!show) {
      show = { key, src, path: item.showPath, name: item.showPath.split('/').filter(Boolean).pop() ?? '', season: Boolean(item.showSeason), episodes: [] };
      shows.set(key, show);
      out.push({ show });
    }
    show.episodes.push(item);
  }
  for (const s of shows.values()) s.episodes.sort((a, b) => a.path.localeCompare(b.path, 'zh-CN', { numeric: true }));
  return out;
}
