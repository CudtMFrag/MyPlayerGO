import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { desktopBridge, errorMessage, type OnlineSub, type OnlineSubFilm, type OnlineSubSourceId } from '../lib/bridge';

/** Looking a film's subtitles up in every source at once (在线字幕). */

export interface SubSource {
  id: OnlineSubSourceId;
  /** Needs no key, or has one. */
  ready: boolean;
  on: boolean;
  phase: 'idle' | 'busy' | 'done' | 'error';
  count: number;
  error: string;
}

export interface SubSearch {
  query: string;
  setQuery: (q: string) => void;
  sources: SubSource[];
  /** null: nothing has come yet. */
  rows: OnlineSub[] | null;
  /** A source is still being asked. */
  busy: boolean;
  /** The rows are the last search's, the new one's are on their way. */
  stale: boolean;
  search: (q: string) => void;
  toggle: (id: OnlineSubSourceId) => void;
}

export function useSubSearch(film: OnlineSubFilm | null | undefined, open: boolean): SubSearch {
  const [query, setQuery] = useState('');
  const [sources, setSources] = useState<SubSource[]>([]);
  const [rows, setRows] = useState<OnlineSub[] | null>(null);
  const [stale, setStale] = useState(false);
  const run = useRef(0);
  const filmRef = useRef(film);
  filmRef.current = film;
  const srcRef = useRef(sources);
  srcRef.current = sources;
  const put = useCallback((fn: (l: SubSource[]) => SubSource[]) => {
    const next = fn(srcRef.current);
    srcRef.current = next;
    setSources(next);
  }, []);

  const ask = useCallback(
    (n: number, id: OnlineSubSourceId, q: string) => {
      const f = filmRef.current;
      if (!f) return;
      put((l) => l.map((s) => (s.id === id ? { ...s, phase: 'busy', count: 0, error: '' } : s)));
      desktopBridge
        .onlineSubSearch(f, q, id)
        .then((r) => {
          if (n !== run.current) return;
          put((l) => l.map((s) => (s.id === id ? { ...s, phase: 'done', count: r.list.length } : s)));
          setQuery((cur) => cur || r.query);
          fresh.current.set(id, r.list);
          show();
        })
        .catch((e) => {
          if (n !== run.current) return;
          put((l) => l.map((s) => (s.id === id ? { ...s, phase: 'error', error: errorMessage(e) } : s)));
          show();
        });
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [put],
  );
  const fresh = useRef(new Map<OnlineSubSourceId, OnlineSub[]>());
  const show = () => {
    const all = [...fresh.current.values()].flat().sort((a, b) => b.score - a.score);
    // The last search's rows stay until this one has some, or is over.
    if (all.length || !srcRef.current.some((s) => s.phase === 'busy')) {
      setRows(all);
      setStale(false);
    }
  };

  const search = useCallback(
    (q: string) => {
      const n = ++run.current;
      fresh.current = new Map();
      setStale(true);
      const use = srcRef.current.filter((s) => s.on && s.ready);
      put((l) => l.map((s) => ({ ...s, phase: 'idle', count: 0, error: '' })));
      if (!use.length) {
        setRows([]);
        setStale(false);
        return;
      }
      for (const s of use) ask(n, s.id, q);
    },
    [ask, put],
  );

  useEffect(() => {
    if (!open) {
      run.current++;
      return;
    }
    let live = true;
    setQuery('');
    setRows(null);
    void desktopBridge
      .onlineSubSources()
      .then((l) => {
        if (!live) return;
        put(() => l.map((s) => ({ ...s, phase: 'idle', count: 0, error: '' })));
        search('');
      })
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [open, put, search]);

  const queryRef = useRef(query);
  queryRef.current = query;
  const toggle = useCallback(
    (id: OnlineSubSourceId) => {
      const s = srcRef.current.find((x) => x.id === id);
      if (!s?.ready) return;
      const on = !s.on;
      void desktopBridge.onlineSubSetSource(id, on).catch(() => {});
      put((l) => l.map((x) => (x.id === id ? { ...x, on, phase: 'idle', count: 0, error: '' } : x)));
      fresh.current.delete(id);
      if (on) ask(run.current, id, queryRef.current);
      else show();
    },
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [ask, put],
  );
  return { query, setQuery, sources, rows, busy: sources.some((s) => s.phase === 'busy'), stale, search, toggle };
}

/** Rows glide to their new places when others come in between. */
export function useGlide(box: React.RefObject<HTMLElement | null>, key: unknown) {
  const at = useRef(new Map<string, number>());
  useLayoutEffect(() => {
    const now = new Map<string, number>();
    const still = document.documentElement.getAttribute('data-motion') === 'reduced';
    box.current?.querySelectorAll<HTMLElement>('[data-glide]').forEach((el) => {
      const id = el.dataset.glide!;
      const y = el.offsetTop;
      now.set(id, y);
      const was = at.current.get(id);
      if (still || was === undefined || Math.abs(was - y) < 1) return;
      el.animate([{ transform: `translateY(${Math.max(-400, Math.min(400, was - y))}px)` }, { transform: 'none' }], { duration: 320, easing: 'cubic-bezier(0.22, 1, 0.36, 1)' });
    });
    at.current = now;
  }, [box, key]);
}
