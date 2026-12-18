import { useSyncExternalStore } from 'react';
import type { MetaCandidate, MSItem } from '../../types/app';
import { loadPrefs, savePrefs, SCOPES, type Scope } from './sources';
import type { Hit } from './engine';

/*
 * The search's shared state: whether the top bar's panel is open, what is
 * typed in it, the scope (remembered), the highlighted row, recent
 * searches, and what the results page should open when it appears.
 */

export interface SearchUi {
  open: boolean;
  query: string;
  scope: Scope;
  /** The highlighted row of the panel (-1: the text field). */
  sel: number;
  recent: string[];
  /** Bumped to focus the field (Ctrl K, clicking the bar). */
  focusSeq: number;
}

let ui: SearchUi = { open: false, query: '', scope: 'all', sel: -1, recent: [], focusSeq: 0 };
const subs = new Set<() => void>();
let prefsState: 'idle' | 'loading' | 'ready' = 'idle';
let offered: Scope[] = [];
let scopeTouched = false;

let historyOff = false;

function set(p: Partial<SearchUi>) {
  ui = { ...ui, ...p };
  subs.forEach((f) => f());
}

function ensurePrefs() {
  if (prefsState !== 'idle') return;
  prefsState = 'loading';
  void loadPrefs().then((p) => {
    prefsState = 'ready';
    // A scope picked before they arrived wins.
    set({ recent: p.recent, scope: scopeTouched ? ui.scope : p.scope });
  });
}

function persist() {
  if (prefsState === 'ready') savePrefs({ recent: ui.recent, scope: ui.scope });
}

export function useSearchUi(): SearchUi {
  return useSyncExternalStore(
    (f) => {
      subs.add(f);
      return () => subs.delete(f);
    },
    () => ui,
  );
}

export const search = {
  get: () => ui,
  /** Opens the panel (and focuses the field). */
  open(focus = true) {
    ensurePrefs();
    set({ open: true, sel: -1, focusSeq: focus ? ui.focusSeq + 1 : ui.focusSeq });
  },
  close() {
    if (ui.open) set({ open: false, sel: -1 });
  },
  setQuery(q: string) {
    set({ query: q, sel: -1 });
  },
  setScope(scope: Scope) {
    scopeTouched = true;
    if (scope === ui.scope) return;
    set({ scope, sel: -1 });
    persist();
  },
  /** The scopes the panel or page offers now (Tab cycles through them). */
  setOffered(list: Scope[]) {
    offered = list;
  },
  /** Tab / Shift+Tab through the scopes offered. */
  cycleScope(dir: 1 | -1) {
    const list = offered.length ? offered : SCOPES;
    const i = list.indexOf(ui.scope);
    search.setScope(list[(i + dir + list.length) % list.length]);
  },
  setSel(sel: number) {
    if (sel !== ui.sel) set({ sel });
  },
  /** No recent searches kept (a setting): drops the ones kept. */
  setHistoryOff(off: boolean) {
    historyOff = off;
    if (off && ui.recent.length) {
      set({ recent: [] });
      persist();
    }
  },
  addRecent(q: string) {
    const v = q.trim();
    if (!v || historyOff) return;
    const low = v.toLowerCase();
    set({ recent: [v, ...ui.recent.filter((x) => x.toLowerCase() !== low)].slice(0, 12) });
    persist();
  },
  removeRecent(q: string) {
    set({ recent: ui.recent.filter((x) => x !== q), sel: -1 });
    persist();
  },
  clearRecent() {
    set({ recent: [], sel: -1 });
    persist();
  },
  prime: ensurePrefs,
};

/* ---------- What the results page opens on arrival ---------- */

export type PendingOpen = { kind: 'series'; hit: Hit } | { kind: 'ms'; item: MSItem };

let pending: PendingOpen | null = null;
let pendingSeq = 0;
const pendingSubs = new Set<() => void>();

export function setPendingOpen(p: PendingOpen) {
  pending = p;
  pendingSeq++;
  pendingSubs.forEach((f) => f());
}

export function takePendingOpen(): PendingOpen | null {
  const p = pending;
  pending = null;
  return p;
}

export function usePendingSeq(): number {
  return useSyncExternalStore(
    (f) => {
      pendingSubs.add(f);
      return () => pendingSubs.delete(f);
    },
    () => pendingSeq,
  );
}

/* ---------- The online (TMDB) info sheet ---------- */

let online: MetaCandidate | null = null;
const onlineSubs = new Set<() => void>();

export function openOnline(c: MetaCandidate | null) {
  online = c;
  onlineSubs.forEach((f) => f());
}

export function useOnline(): MetaCandidate | null {
  return useSyncExternalStore(
    (f) => {
      onlineSubs.add(f);
      return () => onlineSubs.delete(f);
    },
    () => online,
  );
}
