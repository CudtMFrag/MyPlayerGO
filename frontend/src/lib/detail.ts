import { useEffect, useReducer } from 'react';
import type { MediaItem } from '../types/app';

/*
 * The detail page of a file on the user's own folders (a scraped film or
 * episode): any card can open it, and the page stage shows it over the page
 * that was open, which comes back as it was (scroll position too).
 */

let current: MediaItem | null = null;
const listeners = new Set<() => void>();

function emit() {
  listeners.forEach((f) => f());
}

export function openLocalDetail(item: MediaItem) {
  current = item;
  emit();
}

export function closeLocalDetail() {
  if (!current) return;
  current = null;
  emit();
}

export function useLocalDetail(): MediaItem | null {
  const [, force] = useReducer((x: number) => x + 1, 0);
  useEffect(() => {
    listeners.add(force);
    return () => {
      listeners.delete(force);
    };
  }, []);
  return current;
}
