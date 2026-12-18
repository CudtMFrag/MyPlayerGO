import React, { useCallback, useEffect, useMemo, useRef } from 'react';
import { getLocale, useT } from '../../i18n';
import { Segmented } from '../ui/Primitives';
import { Glyph, Icon } from '../icons/Icon';
import { Art } from '../MediaCard';
import { useMetaItem } from '../../lib/meta';
import { runQuery, type GroupId, type Hit } from '../../lib/search/engine';
import { isEmptyQuery, parseQuery } from '../../lib/search/match';
import type { Scope } from '../../lib/search/sources';
import { search, useSearchUi } from '../../lib/search/store';
import { GROUP_SCOPE, useOfferedScopes, useRecentPlayed, useRemoteSearch, useSearchCorpus, withRemote } from '../../lib/search/useSearch';
import type { MediaItem } from '../../types/app';
import { useActivate } from './activate';
import { GROUP_LABEL, HitRow } from './Parts';

/** What the text field's keys act on: the panel's rows. */
export interface PanelRows {
  count: number;
  pick: (index: number) => void;
}

const PANEL_CAP: Partial<Record<GroupId, number>> = { films: 5, series: 3, episodes: 4, music: 3, people: 4, channels: 4, servers: 5, folders: 4, files: 5, actions: 4, online: 4 };

export const SCOPE_LABEL: Record<Scope, 'search.scope.all' | 'search.scope.library' | 'search.scope.files' | 'search.scope.servers' | 'search.scope.iptv' | 'search.scope.online'> = {
  all: 'search.scope.all',
  library: 'search.scope.library',
  files: 'search.scope.files',
  servers: 'search.scope.servers',
  iptv: 'search.scope.iptv',
  online: 'search.scope.online',
};

/** The scope switch, shared by the panel and the results page. */
export const ScopeSwitch: React.FC<{ offered: Scope[] }> = ({ offered }) => {
  const t = useT();
  const { scope } = useSearchUi();
  useEffect(() => search.setOffered(offered), [offered]);
  const value = offered.includes(scope) ? scope : 'all';
  return <Segmented<Scope> size="sm" value={value} onChange={(s) => search.setScope(s)} options={offered.map((s) => ({ value: s, label: t(SCOPE_LABEL[s]) }))} />;
};

/** The panel under the top bar's field: recent searches and suggestions
 * while nothing is typed, grouped live results after. */
export const SearchPanel: React.FC<{ query: string; rowsRef: React.MutableRefObject<PanelRows>; onCommit: (q: string) => void }> = ({ query, rowsRef, onCommit }) => {
  const t = useT();
  const ui = useSearchUi();
  const offered = useOfferedScopes();
  const scope = offered.includes(ui.scope) ? ui.scope : 'all';
  const corpus = useSearchCorpus();
  const activate = useActivate();
  const q = useMemo(() => parseQuery(query), [query]);
  const empty = isEmptyQuery(q);
  const local = useMemo(() => runQuery(corpus.docs, q, scope, scope === 'all' ? 8 : 14), [corpus.docs, q, scope]);
  const remote = useRemoteSearch(query, !empty && (scope === 'all' || scope === 'servers'), !empty && (scope === 'online' || (scope === 'all' && local.total < 3)));
  const groups = useMemo(() => withRemote(local, remote, scope, (g) => (scope === 'all' ? PANEL_CAP[g] ?? 4 : 12)), [local, remote, scope]);
  const rows = useMemo(() => groups.flatMap((g) => g.hits), [groups]);
  const scrollRef = useRef<HTMLDivElement | null>(null);

  const pick = useCallback((hit: Hit) => activate(hit, query), [activate, query]);
  const reveal = useCallback((hit: Hit) => activate(hit, query, { reveal: true }), [activate, query]);
  const hover = useCallback((i: number) => search.setSel(i), []);

  const recent = useRecentPlayed(4);
  const emptyRows = useMemo(() => [...ui.recent.slice(0, 6).map((r) => ({ kind: 'recent' as const, text: r })), ...recent.map((r) => ({ kind: 'played' as const, item: r.item, progress: r.progress }))], [ui.recent, recent]);

  rowsRef.current = empty
    ? {
        count: emptyRows.length,
        pick: (i) => {
          const r = emptyRows[i];
          if (!r) return;
          if (r.kind === 'recent') search.setQuery(r.text);
          else activate({ key: r.item.id, group: 'films', title: r.item.title, shape: 'wide', score: 1, item: r.item }, '');
        },
      }
    : { count: rows.length + 1, pick: (i) => (i < rows.length ? pick(rows[i]) : onCommit(query)) };

  // Keep the highlighted row in view.
  useEffect(() => {
    if (ui.sel < 0) return;
    scrollRef.current?.querySelector(`[data-row="${ui.sel}"]`)?.scrollIntoView({ block: 'nearest' });
  }, [ui.sel]);

  let index = 0;
  return (
    <div className="sb-inner">
      <div className="sb-sep" />
      <div className="sb-scopes">
        <ScopeSwitch offered={offered} />
        <span className="flex-1" />
        {corpus.files?.crawling && (
          <span className="t-xs flex items-center gap-1.5" style={{ color: 'var(--ink-3)' }}>
            <span className="spinner" style={{ width: 10, height: 10 }} />
            {t('search.indexing')}
          </span>
        )}
      </div>
      <div ref={scrollRef} className="sb-scroll scroll-area" role="listbox">
        {empty ? (
          <EmptyPanel recentRows={emptyRows} sel={ui.sel} genres={corpus.library.genres} years={corpus.library.years} />
        ) : (
          <>
            {groups.map((g) => (
              <div key={g.id} className="sb-group" role="group" aria-label={t(GROUP_LABEL[g.id])}>
                <div className="sb-group-h">
                  <span>
                    {t(GROUP_LABEL[g.id])}
                    <span className="t-num" style={{ marginLeft: 6, color: 'var(--ink-4)' }}>
                      {g.total}
                    </span>
                  </span>
                  {g.total > g.hits.length && g.id !== 'actions' && (
                    <button
                      type="button"
                      className="sb-more"
                      onMouseDown={(e) => e.preventDefault()}
                      onClick={() => {
                        search.setScope(GROUP_SCOPE[g.id]);
                        onCommit(query);
                      }}
                    >
                      {t('search.showAll')}
                      <Glyph name="chevron-right" size={12} />
                    </button>
                  )}
                </div>
                {g.hits.map((h) => {
                  const i = index++;
                  return <HitRow key={h.key} hit={h} q={q} index={i} active={ui.sel === i} onPick={pick} onReveal={reveal} onHover={hover} />;
                })}
              </div>
            ))}
            {(remote.loadingServers.length > 0 || remote.loadingOnline) && (
              <div className="sb-group-h" style={{ height: 34 }}>
                <span className="flex items-center gap-2">
                  <span className="spinner" style={{ width: 11, height: 11 }} />
                  {t('search.searchingRemote', { names: [...remote.loadingServers, ...(remote.loadingOnline ? ['TMDB'] : [])].join('、') })}
                </span>
              </div>
            )}
            {rows.length === 0 && !remote.loadingServers.length && !remote.loadingOnline && (
              <div className="sb-empty">
                <div className="t-base font-medium">{t('search.noResults', { query: query.trim() })}</div>
                <div className="t-xs mt-1" style={{ color: 'var(--ink-3)' }}>
                  {t('search.noResultsHint')}
                </div>
                {scope !== 'online' && (
                  <div className="mt-3 flex justify-center gap-2">
                    <button type="button" className="sb-chip" onMouseDown={(e) => e.preventDefault()} onClick={() => search.setScope('online')}>
                      <Icon name="globe" size={14} still />
                      {t('search.tryOnline')}
                    </button>
                    {scope !== 'all' && (
                      <button type="button" className="sb-chip" onMouseDown={(e) => e.preventDefault()} onClick={() => search.setScope('all')}>
                        {t('search.tryAll')}
                      </button>
                    )}
                  </div>
                )}
              </div>
            )}
            {rows.length > 0 && (
              <button type="button" className="sb-all" data-row={rows.length} data-active={ui.sel === rows.length} onMouseMove={() => hover(rows.length)} onMouseDown={(e) => e.preventDefault()} onClick={() => onCommit(query)}>
                <Glyph name="search" size={14} />
                <span className="min-w-0 flex-1 truncate">{t('search.seeAllFor', { query: query.trim() })}</span>
                <span className="sb-kbd">↵</span>
              </button>
            )}
          </>
        )}
      </div>
      <div className="sb-foot">
        <span>
          <span className="sb-kbd">↑</span>
          <span className="sb-kbd">↓</span>
          {t('search.hint.select')}
        </span>
        <span>
          <span className="sb-kbd">↵</span>
          {empty ? t('search.hint.open') : t('search.hint.openOrAll')}
        </span>
        <span>
          <span className="sb-kbd">Tab</span>
          {t('search.hint.scope')}
        </span>
        <span>
          <span className="sb-kbd">Esc</span>
          {t('search.hint.close')}
        </span>
        <span className="flex-1" />
        {!empty && (
          <span className="t-num">{t('search.countShort', { count: rows.length ? local.total + remote.servers.length + remote.online.length : 0 })}</span>
        )}
      </div>
    </div>
  );
};

type EmptyRow = { kind: 'recent'; text: string } | { kind: 'played'; item: MediaItem; progress: number };

/** The panel with nothing typed: recent searches, what was played, and the
 * library's genres and years to start from. */
const EmptyPanel: React.FC<{ recentRows: EmptyRow[]; sel: number; genres: [string, number][]; years: number[] }> = ({ recentRows, sel, genres, years }) => {
  const t = useT();
  const recent = recentRows.filter((r): r is { kind: 'recent'; text: string } => r.kind === 'recent');
  const played = recentRows.filter((r): r is { kind: 'played'; item: MediaItem; progress: number } => r.kind === 'played');
  const activate = useActivate();
  return (
    <>
      {recent.length > 0 && (
        <div className="sb-group">
          <div className="sb-section-h">
            <span>{t('search.recent')}</span>
            <button type="button" className="sb-more" onMouseDown={(e) => e.preventDefault()} onClick={() => search.clearRecent()}>
              {t('search.clearRecent')}
            </button>
          </div>
          {recent.map((r, i) => (
            <div
              key={r.text}
              role="option"
              aria-selected={sel === i}
              data-row={i}
              data-active={sel === i}
              className="sb-row"
              style={{ minHeight: 36 }}
              onMouseMove={() => search.setSel(i)}
              onMouseDown={(e) => e.preventDefault()}
              onClick={() => search.setQuery(r.text)}
            >
              <span style={{ color: 'var(--ink-3)', width: 20, display: 'flex', justifyContent: 'center' }}>
                <Icon name="history" size={15} still />
              </span>
              <span className="sb-row-title min-w-0 flex-1 truncate">{r.text}</span>
              <button
                type="button"
                className="sb-row-go"
                aria-label={t('search.removeRecent')}
                data-tip={t('search.removeRecent')}
                onMouseDown={(e) => e.preventDefault()}
                onClick={(e) => {
                  e.stopPropagation();
                  search.removeRecent(r.text);
                }}
              >
                <Glyph name="x" size={12} strokeWidth={2} />
              </button>
            </div>
          ))}
        </div>
      )}
      {played.length > 0 && (
        <div className="sb-group">
          <div className="sb-section-h">
            <span>{t('search.recentPlayed')}</span>
          </div>
          <div className="sb-cont">
            {played.map((r, j) => {
              const i = recent.length + j;
              return <PlayedCard key={r.item.id + j} item={r.item} progress={r.progress} index={i} active={sel === i} onOpen={() => activate({ key: r.item.id, group: 'films', title: r.item.title, shape: 'wide', score: 1, item: r.item }, '')} />;
            })}
          </div>
        </div>
      )}
      {(genres.length > 0 || years.length > 0) && (
        <div className="sb-group">
          <div className="sb-section-h">
            <span>{t('search.browse')}</span>
          </div>
          <div className="sb-chips">
            {genres.slice(0, 10).map(([g]) => (
              <button key={g} type="button" className="sb-chip" onMouseDown={(e) => e.preventDefault()} onClick={() => search.setQuery(g)}>
                {g}
              </button>
            ))}
            {years.slice(0, 5).map((y) => (
              <button key={y} type="button" className="sb-chip t-num" onMouseDown={(e) => e.preventDefault()} onClick={() => search.setQuery(String(y))}>
                {y}
              </button>
            ))}
          </div>
        </div>
      )}
      {recent.length === 0 && (
      <div className="sb-group">
        <div className="sb-section-h">
          <span>{t('search.tips')}</span>
        </div>
        <div className="sb-chips">
          {(getLocale().startsWith('zh') ? ['xjcy', '沙丘 2024', 's01e01', '诺兰'] : ['interstelar', 'dune 2024', 's01e01', 'nolan']).map((ex) => (
            <button key={ex} type="button" className="sb-chip" onMouseDown={(e) => e.preventDefault()} onClick={() => search.setQuery(ex)}>
              <Glyph name="search" size={12} />
              {ex}
            </button>
          ))}
        </div>
      </div>
      )}
    </>
  );
};

const PlayedCard: React.FC<{ item: MediaItem; progress: number; index: number; active: boolean; onOpen: () => void }> = ({ item: raw, progress, index, active, onOpen }) => {
  const item = useMetaItem(raw);
  return (
    <button type="button" className="sb-cont-card" data-row={index} data-active={active} onMouseMove={() => search.setSel(index)} onMouseDown={(e) => e.preventDefault()} onClick={onOpen}>
      <span className="sb-cont-art">
        <Art item={item} aspect="wide" bare />
        {progress > 0.02 && progress < 0.97 && (
          <span className="sb-art-progress" style={{ height: 3 }}>
            <span style={{ width: `${Math.round(progress * 100)}%` }} />
          </span>
        )}
      </span>
      <span className="t-xs truncate" style={{ color: 'var(--ink-2)' }}>
        {item.title}
      </span>
    </button>
  );
};
