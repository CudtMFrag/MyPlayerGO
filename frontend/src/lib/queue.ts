import type { MediaItem } from '../types/app';

/**
 * Previous / next file: the folder a file was played from, in the order the
 * folder showed it, files of the same kind only (songs with songs, videos
 * with videos). The folder page registers what it shows; playing one of its
 * files takes that list as the queue.
 */

const AUDIO = /\.(mp3|flac|m4a|aac|alac|wav|aiff?|ape|ogg|opus|wma|dsf|dff|wv)$/i;
const isAudio = (m: MediaItem) => AUDIO.test(m.path || '');
const same = (a: MediaItem, b: MediaItem) => (a.id && a.id === b.id) || (a.path && a.path === b.path);

let folder: MediaItem[] = [];
let queue: MediaItem[] = [];
let index = -1;

export function registerFolderItems(items: MediaItem[]) {
  folder = items;
}

/** Sets the queue for an item about to play (no queue when it isn't in the
 * folder on screen, e.g. played from the home page or the history). */
export function queueFor(item: MediaItem) {
  const audio = isAudio(item);
  const list = folder.filter((m) => m.isRealFile !== false && isAudio(m) === audio && !/\.iso$/i.test(m.path || ''));
  const i = list.findIndex((m) => same(m, item));
  if (i >= 0 && list.length > 1) {
    queue = list;
    index = i;
  } else {
    queue = [];
    index = -1;
  }
}

export function queueStep(dir: 1 | -1): MediaItem | null {
  const j = index + dir;
  if (index < 0 || j < 0 || j >= queue.length) return null;
  index = j;
  return queue[j];
}

export function queueState(): { hasPrev: boolean; hasNext: boolean } {
  return { hasPrev: index > 0, hasNext: index >= 0 && index < queue.length - 1 };
}
