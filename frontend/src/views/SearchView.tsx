import React, { useCallback, useDeferredValue, useEffect, useMemo, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useWatchedMarks } from '../components/watched';
import { EmptyState } from '../components/ui/Primitives';
import { Select } from '../components/ui/Select';
import { Glyph, Icon } from '../components/icons/Icon';
import { PosterCard, WideCard } from '../components/MediaCard';
import { SectionHead } from '../components/Shelf';
import { groupEpisodes, LocalSeriesPage, type LocalSeriesGroup } from '../components/LocalSeries';
import { MSPosterCard, MSThumbCard } from '../components/ms/MSCards';
import { renderMSRoute } from '../components/ms/MSPages';
import { MSStack, routeFor, useMSNav } from '../components/ms/msCore';
import { useActivate } from '../components/search/activate';
import { GROUP_LABEL, Hl, HitArt, HitRow } from '../components/search/Parts';
import { ScopeSwitch } from '../components/search/SearchPanel';
import { useT } from '../i18n';
import { desktopBridge } from '../lib/bridge';
import { hasFilters, runQuery, type Filters, type Group, type Hit } from '../lib/search/engine';
import { isEmptyQuery, parseQuery, type Query } from '../lib/search/match';
import { openOnline, search, takePendingOpen, usePendingSeq, useSearchUi } from '../lib/search/store';
import { useOfferedScopes, useRemoteSearch, useSearchCorpus, withRemote } from '../lib/search/useSearch';
import type { MetaView } from '../types/app';
import '../styles/search.css';

/**
 * The full results of a search: the same scopes as the top bar's panel,
 * filters (4K, HDR, Dolby Vision, unwatched, in progress, source), every
 * group in full as posters, tiles or rows. Media-server items and local
 * series open over it; back returns to the results.
 */
export const SearchView: React.FC = () => {
  const { searchQuery } = useApp();
  const [series, setSeries] = useState<LocalSeriesGroup | null>(null);
  // A new query goes back to the results.
  useEffect(() => setSeries(null), [searchQuery]);
  const root = series ? <LocalSeriesPage group={series} onBack={() => setSeries(null)} /> : <SearchResults onSeries={setSeries} />;
  // Pages stacked over the results (a media server's) close for a new query or a series.
  return <MSStack root={root} render={renderMSRoute} resetKey={`${searchQuery}\u0000${series?.key ?? ''}`} />;
};

type FilterKey = 'uhd' | 'hdr' | 'dv' | 'unwatched' | 'watching';
const FILTERS: { key: FilterKey; label: 'search.filter.uhd' | 'search.filter.hdr' | 'search.filter.dv' | 'search.filter.unwatched' | 'search.filter.watching' }[] = [
  { key: 'uhd', label: 'search.filter.uhd' },
  { key: 'hdr', label: 'search.filter.hdr' },
  { key: 'dv', label: 'search.filter.dv' },
  { key: 'unwatched', label: 'search.filter.unwatched' },
  { key: 'watching', label: 'search.filter.watching' },
];

const SearchResults: React.FC<{ onSeries: (g: LocalSeriesGroup) => void }> = ({ onSeries }) => {
  const t = useT();
  const { searchQuery, setSearchQuery, servers, shortcuts, history, isDesktop } = useApp();
  const ui = useSearchUi();
  const offered = useOfferedScopes();
  const scope = offered.includes(ui.scope) ? ui.scope : 'all';
  const [filters, setFilters] = useState<Filters>({});
  const corpus = useSearchCorpus();
  const activate = useActivate();
  const msNav = useMSNav();
  const query = useDeferredValue(searchQuery);
  const q = useMemo(() => parseQuery(query), [query]);
  const empty = isEmptyQuery(q);
  const filtering = hasFilters(filters);
  const { isWatched } = useWatchedMarks();
  const watch = useMemo(() => {
    const progress = new Map<string, number>();
    for (const h of history) if (h.durationSec > 0) progress.set(h.path, h.positionSec / h.durationSec);
    return { progress, watched: isWatched };
  }, [history, isWatched]);
  const local = useMemo(() => runQuery(corpus.docs, q, scope, 600, filters, watch), [corpus.docs, q, scope, filters, watch]);
  const remote = useRemoteSearch(query, !empty && !filtering && (scope === 'all' || scope === 'servers'), !empty && !filtering && (scope === 'all' || scope === 'online'));
  const groups = useMemo(() => withRemote(local, filtering ? { ...remote, servers: [], online: [] } : remote, scope, () => 600), [local, remote, scope, filtering]);
  const total = groups.reduce((n, g) => n + g.total, 0);

  // Opening a series: its episodes' full matches make its page.
  const openSeries = useCallback(
    (hit: Hit) => {
      const eps = hit.episodes ?? [];
      if (!eps.length || !isDesktop) return;
      void desktopBridge.metaLookup(eps.map((e) => ({ key: `${e.serverId}|${e.path}`, name: e.path.split(/[\\/]/).pop() || '' }))).then((res) => {
        const metas = eps.map((e) => (res[`${e.serverId}|${e.path}`] as MetaView | undefined) ?? null);
        const g = [...groupEpisodes(eps, metas).groups.values()][0];
        if (g) onSeries(g);
      });
    },
    [isDesktop, onSeries],
  );

  // What the panel asked to open on arrival (a series, a media-server item).
  const pendingSeq = usePendingSeq();
  useEffect(() => {
    const p = takePendingOpen();
    if (!p) return;
    // After the stack's own first effect (which empties it).
    window.setTimeout(() => {
      if (p.kind === 'ms') msNav.push(routeFor(p.item));
      else openSeries(p.hit);
    }, 0);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [pendingSeq]);

  const pick = useCallback(
    (hit: Hit) => {
      if (hit.episodes) openSeries(hit);
      else if (hit.ms) msNav.push(routeFor(hit.ms));
      else activate(hit, searchQuery);
    },
    [openSeries, msNav, activate, searchQuery],
  );
  const reveal = useCallback((hit: Hit) => activate(hit, searchQuery, { reveal: true }), [activate, searchQuery]);

  const sources = useMemo(() => {
    const seen = new Set<string>();
    for (const d of corpus.docs) if (d.facts?.source) seen.add(d.facts.source);
    const out = [{ value: '', label: t('search.filter.allSources') }];
    for (const s of servers) if (seen.has(s.id)) out.push({ value: s.id, label: s.name });
    for (const s of shortcuts) if (seen.has(`sc:${s.id}`)) out.push({ value: `sc:${s.id}`, label: s.name });
    return out;
  }, [corpus.docs, servers, shortcuts, t]);

  const toggle = (k: FilterKey) =>
    setFilters((f) => {
      const next = { ...f, [k]: !f[k] };
      if (k === 'unwatched' && next.unwatched) next.watching = false;
      if (k === 'watching' && next.watching) next.unwatched = false;
      return next;
    });

  return (
    <div className="space-y-8 px-6 pt-2 pb-14">
      <div className="sr-bar">
        <ScopeSwitch offered={offered} />
        <div className="sr-filters">
          {FILTERS.map((f) => (
            <button key={f.key} type="button" className="sb-chip" data-on={Boolean(filters[f.key])} aria-pressed={Boolean(filters[f.key])} onClick={() => toggle(f.key)}>
              {t(f.label)}
            </button>
          ))}
          {sources.length > 2 && <Select<string> value={filters.source ?? ''} options={sources} onChange={(v) => setFilters((f) => ({ ...f, source: v || undefined }))} ariaLabel={t('search.filter.source')} width={240} />}
          {filtering && (
            <button type="button" className="sb-more t-xs" onClick={() => setFilters({})}>
              {t('search.filter.clear')}
            </button>
          )}
        </div>
        <span className="flex-1" />
        {(!empty || filtering) && (
          <span className="t-xs t-num" style={{ color: 'var(--ink-3)' }}>
            {empty ? t('search.filteredCount', { count: total }) : t('search.resultsCount', { query: query.trim(), count: total })}
            {local.ms > 0 && <span style={{ marginLeft: 8, color: 'var(--ink-4)' }}>{t('search.took', { ms: local.ms < 10 ? local.ms.toFixed(1) : Math.round(local.ms) })}</span>}
          </span>
        )}
      </div>

      {empty && !filtering ? (
        <EmptyState icon="search" title={t('search.pageEmptyTitle')} description={t('search.pageEmptyDesc')}>
          {ui.recent.slice(0, 8).map((r) => (
            <button key={r} type="button" className="sb-chip" onClick={() => setSearchQuery(r)}>
              <Icon name="history" size={13} still />
              {r}
            </button>
          ))}
          {corpus.library.genres.slice(0, 6).map(([g]) => (
            <button key={g} type="button" className="sb-chip" onClick={() => setSearchQuery(g)}>
              {g}
            </button>
          ))}
        </EmptyState>
      ) : (
        <>
          {groups.map((g) => (
            <Section key={g.id} group={g} q={q} onPick={pick} onReveal={reveal} />
          ))}
          {(remote.loadingServers.length > 0 || remote.loadingOnline) && (
            <div className="t-xs flex items-center gap-2" style={{ color: 'var(--ink-3)' }}>
              <span className="spinner" style={{ width: 11, height: 11 }} />
              {t('search.searchingRemote', { names: [...remote.loadingServers, ...(remote.loadingOnline ? ['TMDB'] : [])].join('、') })}
            </div>
          )}
          {remote.errors.length > 0 && (
            <div className="t-xs" style={{ color: 'var(--ink-3)' }}>
              {remote.errors.join('  ')}
            </div>
          )}
          {groups.length === 0 && !remote.loadingServers.length && !remote.loadingOnline && (
            <EmptyState icon="search" title={empty ? t('search.noFiltered') : t('search.noResults', { query: query.trim() })} description={t('search.noResultsHint')}>
              {scope !== 'online' && !filtering && (
                <button type="button" className="sb-chip" onClick={() => search.setScope('online')}>
                  <Icon name="globe" size={14} still />
                  {t('search.tryOnline')}
                </button>
              )}
              {filtering && (
                <button type="button" className="sb-chip" onClick={() => setFilters({})}>
                  {t('search.filter.clear')}
                </button>
              )}
            </EmptyState>
          )}
        </>
      )}
    </div>
  );
};

const POSTER_GRID: React.CSSProperties = { gridTemplateColumns: 'repeat(auto-fill, minmax(150px, 1fr))' };
const WIDE_GRID: React.CSSProperties = { gridTemplateColumns: 'repeat(auto-fill, minmax(260px, 1fr))' };
const PEOPLE_GRID: React.CSSProperties = { gridTemplateColumns: 'repeat(auto-fill, minmax(112px, 1fr))' };

/** One group of the results, in the form that suits it. */
const Section: React.FC<{ group: Group; q: Query; onPick: (h: Hit) => void; onReveal: (h: Hit) => void }> = ({ group: g, q, onPick, onReveal }) => {
  const t = useT();
  const rows = g.id === 'folders' || g.id === 'files' || g.id === 'actions';
  const initial = rows ? 12 : g.id === 'people' ? 16 : 24;
  const [all, setAll] = useState(false);
  const hits = all ? g.hits : g.hits.slice(0, initial);
  const more = g.hits.length - hits.length;
  let body: React.ReactNode;
  if (rows) {
    body = (
      <div className="card p-1.5">
        {hits.map((h, i) => (
          <HitRow key={h.key} hit={h} q={q} index={i} active={false} onPick={onPick} onReveal={onReveal} onHover={noop} />
        ))}
      </div>
    );
  } else if (g.id === 'films' || g.id === 'music') {
    body = (
      <div className="grid gap-x-4 gap-y-7" style={POSTER_GRID}>
        {hits.map((h, i) => (h.item ? <PosterCard key={h.key} item={h.item} index={i} /> : null))}
      </div>
    );
  } else if (g.id === 'episodes') {
    body = (
      <div className="grid gap-x-4 gap-y-6" style={WIDE_GRID}>
        {hits.map((h, i) => (h.item ? <WideCard key={h.key} item={h.item} index={i} subtitle={h.sub} /> : null))}
      </div>
    );
  } else if (g.id === 'servers') {
    const wide = hits.filter((h) => h.ms?.type === 'Episode');
    const tall = hits.filter((h) => h.ms?.type !== 'Episode');
    body = (
      <div className="space-y-6">
        {tall.length > 0 && (
          <div className="grid gap-x-4 gap-y-7" style={POSTER_GRID}>
            {tall.map((h, i) => <MSPosterCard key={h.key} item={h.ms!} index={i} subtitle={h.sub} />)}
          </div>
        )}
        {wide.length > 0 && (
          <div className="grid gap-x-4 gap-y-6" style={WIDE_GRID}>
            {wide.map((h, i) => <MSThumbCard key={h.key} item={h.ms!} index={i} episodeTitle />)}
          </div>
        )}
      </div>
    );
  } else if (g.id === 'people') {
    body = (
      <div className="grid gap-x-4 gap-y-6" style={PEOPLE_GRID}>
        {hits.map((h) => (
          <button key={h.key} type="button" className="sr-person" onClick={() => onPick(h)}>
            <span className="sr-tile-art">
              {h.art ? (
                <img src={h.art} alt="" draggable={false} loading="lazy" />
              ) : (
                <span className="sr-tile-icon">
                  <Icon name="user" size={28} still />
                </span>
              )}
            </span>
            <span className="t-base w-full truncate font-medium">
              <Hl text={h.title} q={q} />
            </span>
            <span className="t-xs -mt-1.5 w-full truncate" style={{ color: 'var(--ink-3)' }}>
              {h.sub}
            </span>
          </button>
        ))}
      </div>
    );
  } else {
    // Series, channels, online films: tiles.
    const square = g.id === 'channels';
    body = (
      <div className="grid gap-x-4 gap-y-7" style={square ? { gridTemplateColumns: 'repeat(auto-fill, minmax(132px, 1fr))' } : POSTER_GRID}>
        {hits.map((h) => (
          <button key={h.key} type="button" className="sr-tile" onClick={() => (h.online ? openOnline(h.online) : onPick(h))}>
            <span className="sr-tile-art" style={{ aspectRatio: square ? '1' : '2 / 3' }}>
              {square ? (
                <span className="sr-tile-icon" style={{ padding: 18 }}>
                  <HitArt hit={{ ...h, shape: 'square' }} className="sb-art" size={30} />
                </span>
              ) : h.art ? (
                <img src={h.art} alt="" draggable={false} loading="lazy" />
              ) : (
                <span className="sr-tile-icon">
                  <Icon name={h.icon ?? 'film'} size={30} still />
                </span>
              )}
              {h.online && <span className="sr-online-badge">{t('search.online')}</span>}
            </span>
            <span className="min-w-0">
              <span className="t-base block truncate font-medium">
                <Hl text={h.title} q={q} />
              </span>
              <span className="t-xs block truncate" style={{ color: 'var(--ink-3)' }}>
                {[h.side, h.sub].filter(Boolean).join('  ')}
              </span>
            </span>
          </button>
        ))}
      </div>
    );
  }
  return (
    <section className="sr-section">
      <SectionHead
        title={t(GROUP_LABEL[g.id])}
        meta={g.total}
        action={
          more > 0 || all ? (
            <button type="button" className="sb-more t-xs" onClick={() => setAll((v) => !v)}>
              {all ? t('search.showLess') : t('search.showAllCount', { count: g.hits.length })}
              <Glyph name={all ? 'chevron-up' : 'chevron-down'} size={12} />
            </button>
          ) : undefined
        }
      />
      {body}
    </section>
  );
};

const noop = () => {};
