import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useApp } from '../../context/AppStore';
import { useT } from '../../i18n';
import { modKbd } from '../../lib/bridge';
import { Glyph } from '../icons/Icon';
import { usePresence } from '../ui/Overlay';
import { loadCjk } from '../../lib/search/cjk';
import { primeFileIndex } from '../../lib/search/sources';
import { search, useSearchUi } from '../../lib/search/store';
import { useSearchWarmup } from '../../lib/search/useSearch';
import { OnlineSheet } from './OnlineSheet';
import { SearchPanel, type PanelRows } from './SearchPanel';
import '../../styles/search.css';

/**
 * The top bar's search field. Clicking it (or Ctrl K) widens it into a
 * panel dropping from the bar: scopes, recent searches and suggestions,
 * then grouped live results with keyboard navigation. Enter (or 查看全部结果)
 * opens the results page, where the field edits the page's query.
 */
export const SearchBar: React.FC = () => {
  const t = useT();
  const { nav, setNav, searchQuery, setSearchQuery, isDesktop } = useApp();
  const ui = useSearchUi();
  const onPage = nav === 'search';
  const value = onPage ? searchQuery : ui.query;
  const shellRef = useRef<HTMLDivElement | null>(null);
  const inputRef = useRef<HTMLInputElement | null>(null);
  const innerRef = useRef<HTMLDivElement | null>(null);
  const rowsRef = useRef<PanelRows>({ count: 0, pick: () => {} });
  const [height, setHeight] = useState(0);
  // The open width stops short of the bar's buttons on either side.
  const [maxW, setMaxW] = useState(760);
  // On the results page the field edits the page; the panel only offers
  // recent searches while it is empty.
  const showBody = ui.open && (!onPage || !value.trim());
  // Kept while it folds away.
  const { mounted } = usePresence(showBody, 320);

  // Warm up after start: the Chinese tables, preferences, the file index
  // (whose first call starts the background crawl), then the documents.
  const [warm, setWarm] = useState(false);
  useEffect(() => {
    const id = window.setTimeout(() => {
      search.prime();
      void loadCjk();
      primeFileIndex();
      setWarm(true);
    }, isDesktop ? 8000 : 300);
    return () => window.clearTimeout(id);
  }, [isDesktop]);

  // Preview: ?search=<query> opens the panel with it.
  useEffect(() => {
    if (isDesktop) return;
    // ?q=<query>: the results page's query (with ?nav=search).
    const p = new URLSearchParams(window.location.search);
    const scope = p.get('scope');
    if (scope) search.setScope(scope as Parameters<typeof search.setScope>[0]);
    const pq = p.get('q');
    if (pq !== null) setSearchQuery(pq);
    const q = p.get('search');
    if (q === null) return;
    search.setQuery(q);
    search.open();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    if (!ui.focusSeq) return;
    inputRef.current?.focus();
    inputRef.current?.select();
  }, [ui.focusSeq]);

  // The panel's height follows its content, so it grows and shrinks smoothly.
  useLayoutEffect(() => {
    const el = innerRef.current;
    if (!showBody) {
      setHeight(0);
      return;
    }
    if (!el) return;
    setHeight(el.offsetHeight);
    const ro = new ResizeObserver(() => setHeight(el.offsetHeight));
    ro.observe(el);
    return () => ro.disconnect();
  }, [showBody, mounted]);
  // And after every render (results arriving), without waiting for the observer.
  useLayoutEffect(() => {
    const el = innerRef.current;
    if (showBody && el && el.offsetHeight !== height) setHeight(el.offsetHeight);
  });

  useLayoutEffect(() => {
    if (!ui.open) return;
    const measure = () => {
      const shell = shellRef.current;
      const header = shell?.closest('header');
      if (!shell || !header) return;
      const hr = header.getBoundingClientRect();
      const center = hr.left + hr.width / 2;
      let room = hr.width / 2 - 20;
      for (const el of Array.from(header.children)) {
        if (el === shell || !(el instanceof HTMLElement) || el.classList.contains('progressive-blur')) continue;
        const r = el.getBoundingClientRect();
        if (!r.width) continue;
        // Buttons to the right (the title on the left may be covered).
        if (r.left > center) room = Math.min(room, r.left - center - 12);
      }
      setMaxW(Math.max(380, Math.min(760, Math.floor(room * 2))));
    };
    measure();
    window.addEventListener('resize', measure);
    return () => window.removeEventListener('resize', measure);
  }, [ui.open]);

  // A click outside closes it.
  useEffect(() => {
    if (!ui.open) return;
    const onDown = (e: PointerEvent) => {
      const target = e.target as HTMLElement;
      if (shellRef.current?.contains(target) || target.closest?.('[data-search-keep]')) return;
      search.close();
    };
    document.addEventListener('pointerdown', onDown, true);
    return () => document.removeEventListener('pointerdown', onDown, true);
  }, [ui.open]);

  // Above the page's own bar (a media server's tabs) while open.
  useEffect(() => {
    const header = shellRef.current?.closest('header') as HTMLElement | null;
    if (header) header.style.zIndex = ui.open ? '35' : '';
  }, [ui.open]);

  useEffect(() => {
    search.close();
  }, [nav]);

  // A result chosen (the panel closed by itself): the page gets the keys back.
  useEffect(() => {
    if (!ui.open && !onPage && document.activeElement === inputRef.current) inputRef.current?.blur();
  }, [ui.open, onPage]);

  const commit = (q: string) => {
    const v = q.trim();
    if (!v) return;
    search.addRecent(v);
    search.close();
    setSearchQuery(v);
    setNav('search');
    inputRef.current?.blur();
  };

  const onKey = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) return;
    const rows = rowsRef.current;
    if (e.key === 'ArrowDown') {
      e.preventDefault();
      if (!ui.open) search.open(false);
      else if (showBody && rows.count) search.setSel(Math.min(ui.sel + 1, rows.count - 1));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      if (showBody) search.setSel(Math.max(ui.sel - 1, -1));
    } else if (e.key === 'Enter') {
      e.preventDefault();
      if (showBody && ui.sel >= 0 && ui.sel < rows.count) rows.pick(ui.sel);
      else if (onPage) {
        search.addRecent(value);
        search.close();
      } else commit(value);
    } else if (e.key === 'Tab' && ui.open) {
      e.preventDefault();
      search.cycleScope(e.shiftKey ? -1 : 1);
    } else if (e.key === 'Escape') {
      e.preventDefault();
      if (ui.open) search.close();
      inputRef.current?.blur();
    }
  };

  const setValue = (v: string) => {
    if (onPage) setSearchQuery(v);
    else search.setQuery(v);
    if (!ui.open) search.open(false);
  };

  return (
    <div ref={shellRef} className="sb-shell app-no-drag" data-open={ui.open} data-still={STILL || undefined} style={ui.open ? { width: `min(${maxW}px, calc(100% - 40px))` } : undefined}>
      <label className="sb-field">
        <span style={{ color: 'var(--ink-3)' }}>
          <Glyph name="search" size={15} />
        </span>
        <input
          ref={inputRef}
          value={value}
          onChange={(e) => setValue(e.target.value)}
          onFocus={() => {
            if (!ui.open) search.open(false);
          }}
          onClick={() => {
            if (!ui.open) search.open(false);
          }}
          onKeyDown={onKey}
          placeholder={t('search.placeholder')}
          aria-label={t('search.placeholder')}
          aria-expanded={showBody}
          role="combobox"
          aria-autocomplete="list"
          spellCheck={false}
          className="t-base min-w-0 flex-1 bg-transparent outline-none"
        />
        {value ? (
          <button
            type="button"
            className="sb-clear"
            aria-label={t('common.clear')}
            onMouseDown={(e) => e.preventDefault()}
            onClick={() => {
              setValue('');
              inputRef.current?.focus();
            }}
          >
            <Glyph name="x" size={11} strokeWidth={2} />
          </button>
        ) : (
          !ui.open && <span className="sb-kbd t-mono">{modKbd('K')}</span>
        )}
      </label>
      <div className="sb-body" style={{ height: STILL && showBody ? 'auto' : height }} aria-hidden={!showBody}>
        {mounted && (
          <div ref={innerRef} style={{ opacity: showBody ? 1 : 0, transition: 'opacity var(--dur-2) var(--ease-out)' }}>
            <SearchPanel query={value} rowsRef={rowsRef} onCommit={commit} />
          </div>
        )}
      </div>
      <OnlineSheet />
      {warm && <Warmup />}
    </div>
  );
};

/** Builds the search's documents in the background, so the first keystroke is fast. */
const Warmup: React.FC = () => {
  useSearchWarmup();
  return null;
};

/* Preview screenshots (?still=1): no motion, so headless captures settle. */
const STILL = typeof window !== 'undefined' && !window.mygo?.call && new URLSearchParams(window.location.search).has('still');

/** Opens the search (Ctrl K / Ctrl F). */
export function focusSearch() {
  search.open(true);
}
