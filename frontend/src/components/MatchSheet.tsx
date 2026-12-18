import React, { useEffect, useRef, useState } from 'react';
import { Sheet } from './ui/Overlay';
import { Button, IconButton, Segmented, TextField } from './ui/Primitives';
import { Icon } from './icons/Icon';
import { useApp } from '../context/AppStore';
import { t, useT } from '../i18n';
import { desktopBridge, errorMessage } from '../lib/bridge';
import {
  closeMatchPicker,
  fileName,
  matchPickerWantsCustom,
  metaKey,
  resetMatch,
  setMeta,
  setShowScrapedTitle,
  useMatchPicker,
  useMeta,
} from '../lib/meta';
import type { MediaItem, MetaCandidate, MetaCustom, MetaGuess, MetaView } from '../types/app';

type Kind = '' | 'movie' | 'tv';
type Step = 'search' | 'confirm' | 'custom';

/** Short names of the sources, for the result cards and the filter. */
export const SOURCE_NAMES: Record<string, string> = {
  tmdb: 'TMDB',
  bangumi: 'Bangumi',
  tvmaze: 'TVmaze',
  itunes: 'Apple TV',
  get nfo() { return t('match.sourceLocalNfo'); },
  get custom() { return t('common.custom'); },
};

const CARD_H = 132;
const num = (s: string, max: number) => s.replace(/\D/g, '').slice(0, max);
const kindLabel = (k: string) => (k === 'tv' ? t('common.series') : t('common.movie'));

/** The search box's start: the Chinese title when there is one. */
function guessQuery(g: MetaGuess): string {
  return g.altTitle && /[\u4e00-\u9fff]/.test(g.altTitle) ? g.altTitle : g.title || g.altTitle;
}

/**
 * 修正匹配: search the metadata sources for a file, look a result over and
 * confirm it, or write the file's data yourself (自定义信息). The first
 * search is what automatic matching saw (both titles, year, kind).
 */
export const MatchSheet: React.FC = () => {
  const t = useT();
  const item = useMatchPicker();
  const { showToast, settings } = useApp();
  const current = useMeta(item);
  const [step, setStep] = useState<Step>('search');
  const [guess, setGuess] = useState<MetaGuess | null>(null);
  const [query, setQuery] = useState('');
  const [year, setYear] = useState('');
  const [kind, setKind] = useState<Kind>('');
  const [source, setSource] = useState('');
  const [results, setResults] = useState<MetaCandidate[]>([]);
  const [busy, setBusy] = useState(false);
  const [searched, setSearched] = useState(false);
  const [error, setError] = useState('');
  const [picked, setPicked] = useState<MetaCandidate | null>(null);
  const seq = useRef(0);

  const sources = (settings.scrapeProviders ?? []).filter((s) => SOURCE_NAMES[s] && s !== 'nfo' && s !== 'custom');
  const name = item ? fileName(item.path) || item.title : '';

  // The setting 显示刮削后的片名 reaches every card through lib/meta (this sheet is always mounted).
  useEffect(() => setShowScrapedTitle(settings.showScrapedTitle !== false), [settings.showScrapedTitle]);

  const search = (q = query, y = year, k = kind, src = source) => {
    if (!q.trim()) return;
    const my = ++seq.current;
    setBusy(true);
    setError('');
    desktopBridge
      .metaSearch(q, Number(y) || 0, k, src)
      .then((r) => my === seq.current && setResults(r))
      .catch((e) => my === seq.current && setError(errorMessage(e)))
      .finally(() => {
        if (my !== seq.current) return;
        setBusy(false);
        setSearched(true);
      });
  };

  // A new file: start from what its name says, with the candidates automatic matching saw.
  useEffect(() => {
    if (!item) return;
    const my = ++seq.current;
    setStep(matchPickerWantsCustom() ? 'custom' : 'search');
    setPicked(null);
    setResults([]);
    setError('');
    setSearched(false);
    setSource('');
    setBusy(true);
    void desktopBridge
      .metaSuggest(metaKey(item), name)
      .then((s) => {
        if (my !== seq.current) return;
        const g = s.guess;
        setGuess(g);
        setQuery(guessQuery(g) || item.title);
        setYear(g.year ? String(g.year) : '');
        setKind(g.kindSure ? (g.kind === 'tv' ? 'tv' : 'movie') : '');
        setResults(s.candidates);
      })
      .catch((e) => {
        if (my !== seq.current) return;
        setQuery(item.title);
        setError(errorMessage(e));
      })
      .finally(() => {
        if (my !== seq.current) return;
        setBusy(false);
        setSearched(true);
      });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [item]);

  if (!item) return <Sheet open={false} onClose={closeMatchPicker} children={null} />;

  const title = step === 'confirm' ? t('match.titleConfirm') : step === 'custom' ? t('match.titleCustom') : t('match.titleFix');
  const back = step !== 'search' ? <IconButton glyph="arrow-left" label={t('common.back')} size="sm" onClick={() => setStep('search')} /> : undefined;

  return (
    <Sheet open onClose={closeMatchPicker} title={title} subtitle={name} width={step === 'search' ? 760 : 640} leading={back} subtitleBelow footer={null}>
      <div key={step} className="anim-page">
        {step === 'search' && (
          <SearchStep
            current={current}
            item={item}
            query={query}
            year={year}
            kind={kind}
            source={source}
            sources={sources}
            results={results}
            busy={busy}
            searched={searched}
            error={error}
            setQuery={setQuery}
            setYear={setYear}
            onKind={(k) => {
              setKind(k);
              search(query, year, k);
            }}
            onSource={(s) => {
              setSource(s);
              search(query, year, kind, s);
            }}
            onSearch={() => search()}
            onPick={(c) => {
              setPicked(c);
              setStep('confirm');
            }}
            onCustom={() => setStep('custom')}
          />
        )}
        {step === 'confirm' && picked && (
          <ConfirmStep
            item={item}
            cand={picked}
            guess={guess}
            onBack={() => setStep('search')}
            onDone={(m) => {
              setMeta(metaKey(item), m);
              showToast(t('match.matchedToast', { title: m.title }));
              closeMatchPicker();
            }}
          />
        )}
        {step === 'custom' && (
          <CustomStep
            item={item}
            current={current}
            guess={guess}
            onBack={() => setStep('search')}
            onDone={(m) => {
              setMeta(metaKey(item), m);
              showToast(t('match.customSavedToast'));
              closeMatchPicker();
            }}
            onReset={() => {
              void resetMatch(item)
                .then(() => showToast(t('match.restoredAutoToast')))
                .catch((e) => showToast(errorMessage(e)));
              closeMatchPicker();
            }}
          />
        )}
      </div>
    </Sheet>
  );
};

/* ---------- Search ---------- */

const SearchStep: React.FC<{
  current: MetaView | null;
  item: MediaItem;
  query: string;
  year: string;
  kind: Kind;
  source: string;
  sources: string[];
  results: MetaCandidate[];
  busy: boolean;
  searched: boolean;
  error: string;
  setQuery: (s: string) => void;
  setYear: (s: string) => void;
  onKind: (k: Kind) => void;
  onSource: (s: string) => void;
  onSearch: () => void;
  onPick: (c: MetaCandidate) => void;
  onCustom: () => void;
}> = ({ current, item, query, year, kind, source, sources, results, busy, searched, error, setQuery, setYear, onKind, onSource, onSearch, onPick, onCustom }) => {
  const t = useT();
  const { showToast } = useApp();
  return (
    <div className="space-y-4">
      <div className="flex items-center gap-3 rounded-[12px] px-3 py-2.5" style={{ background: 'var(--ctl-base)' }}>
        <span className="t-xs shrink-0" style={{ color: 'var(--ink-3)' }}>
          {t('match.current')}
        </span>
        <span className="t-base min-w-0 flex-1 truncate font-medium">
          {current ? `${current.title}${current.year ? ` (${current.year})` : ''}` : t('match.unmatched')}
        </span>
        {current?.custom ? <span className="lang-tag">{t('common.custom')}</span> : current?.locked ? <span className="lang-tag">{t('common.manual')}</span> : null}
        {current?.local && !current.custom && <span className="lang-tag">{t('common.local')}</span>}
        <Button size="sm" variant="ghost" icon="pencil" onClick={onCustom}>
          {t('match.customInfo')}
        </Button>
        {current && (current.locked || current.custom) && (
          <Button
            size="sm"
            variant="ghost"
            icon="rotate-cw"
            onClick={() => {
              void resetMatch(item)
                .then(() => showToast(t('match.restoredAutoToast')))
                .catch((e) => showToast(errorMessage(e)));
              closeMatchPicker();
            }}
          >
            {t('match.restoreAuto')}
          </Button>
        )}
      </div>
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          onSearch();
        }}
      >
        <div className="field min-w-[220px] flex-1" style={{ height: 38, borderRadius: 9999 }}>
          <Icon name="search" size={15} still />
          <input data-autofocus value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t('match.titlePlaceholder')} />
        </div>
        <div className="field w-[96px]" style={{ height: 38, borderRadius: 9999 }}>
          <input value={year} onChange={(e) => setYear(num(e.target.value, 4))} placeholder={t('match.yearPlaceholder')} inputMode="numeric" />
        </div>
        <Segmented<Kind>
          size="sm"
          value={kind}
          onChange={onKind}
          options={[
            { value: '', label: t('common.all') },
            { value: 'movie', label: t('common.movie') },
            { value: 'tv', label: t('common.series') },
          ]}
        />
        <Button type="submit" variant="primary" size="sm" disabled={busy}>
          {t('common.search')}
        </Button>
      </form>
      {sources.length > 1 && (
        <Segmented<string>
          size="sm"
          value={source}
          onChange={onSource}
          options={[{ value: '', label: t('match.allSources') }, ...sources.map((s) => ({ value: s, label: SOURCE_NAMES[s] }))]}
        />
      )}
      {error && (
        <div className="t-xs rounded-[10px] px-3 py-2" style={{ background: 'var(--err-soft)', color: 'var(--err)' }}>
          {error}
        </div>
      )}
      <div className="grid gap-2" style={{ gridTemplateColumns: 'repeat(2, minmax(0, 1fr))' }}>
        {busy && results.length === 0 && Array.from({ length: 6 }).map((_, i) => <div key={i} className="skeleton rounded-[14px]" style={{ height: CARD_H }} />)}
        {results.map((c) => (
          <ResultCard key={`${c.source}-${c.kind}-${c.id}`} c={c} onClick={() => onPick(c)} />
        ))}
      </div>
      {!busy && searched && !error && results.length === 0 && (
        <div className="t-base py-6 text-center" style={{ color: 'var(--ink-3)' }}>
          {t('match.noResultsPrefix')}
          <button type="button" className="font-medium" style={{ color: 'var(--accent-ink)' }} onClick={onCustom}>
            {t('match.fillManually')}
          </button>
        </div>
      )}
    </div>
  );
};

/** One search result: every card the same size. */
const ResultCard: React.FC<{ c: MetaCandidate; onClick: () => void }> = ({ c, onClick }) => {
  const t = useT();
  return (
    <button type="button" className="match-row text-left" style={{ height: CARD_H, overflow: 'hidden' }} onClick={onClick} data-kubai-trigger>
      <span className="match-poster" style={{ width: 77, height: 116, alignSelf: 'center' }}>
        {c.posterUrl ? <img src={c.posterUrl} alt="" loading="lazy" draggable={false} /> : <Icon name="film" size={18} still />}
      </span>
      <span className="flex min-w-0 flex-1 flex-col py-1">
        <span className="t-base block truncate font-semibold">{c.title}</span>
        <span className="t-xs mt-1 flex min-w-0 items-center gap-2 whitespace-nowrap" style={{ color: 'var(--ink-3)' }}>
          <span className="lang-tag shrink-0">{SOURCE_NAMES[c.source] ?? c.source}</span>
          <span className="shrink-0">{kindLabel(c.kind)}</span>
          {c.year > 0 && <span className="t-num shrink-0">{c.year}</span>}
          {c.originalTitle && c.originalTitle !== c.title && <span className="min-w-0 truncate">{c.originalTitle}</span>}
        </span>
        <span
          className="t-xs mt-1.5 leading-[1.5]"
          style={{ color: 'var(--ink-2)', display: '-webkit-box', WebkitLineClamp: 3, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}
        >
          {c.overview || t('match.noOverview')}
        </span>
      </span>
    </button>
  );
};

/* ---------- Confirm ---------- */

const ConfirmStep: React.FC<{
  item: MediaItem;
  cand: MetaCandidate;
  guess: MetaGuess | null;
  onBack: () => void;
  onDone: (m: MetaView) => void;
}> = ({ item, cand, guess, onBack, onDone }) => {
  const t = useT();
  const [detail, setDetail] = useState<MetaView | null>(null);
  const [loading, setLoading] = useState(true);
  const [season, setSeason] = useState(String(guess?.season || 1));
  const [episode, setEpisode] = useState(String(guess?.episode || 1));
  const [applying, setApplying] = useState(false);
  const [error, setError] = useState('');
  const tv = cand.kind === 'tv';

  useEffect(() => {
    let live = true;
    setLoading(true);
    desktopBridge
      .metaPreview(cand.source, cand.kind, cand.id)
      .then((d) => live && setDetail(d))
      .catch(() => {})
      .finally(() => live && setLoading(false));
    return () => {
      live = false;
    };
  }, [cand]);

  const apply = () => {
    setApplying(true);
    setError('');
    desktopBridge
      .metaApply(metaKey(item), cand.source, cand.kind, cand.id, tv ? Number(season) || 1 : 0, tv ? Number(episode) || 1 : 0)
      .then(onDone)
      .catch((e) => setError(errorMessage(e)))
      .finally(() => setApplying(false));
  };

  const poster = detail?.posterUrl || cand.posterUrl;
  const backdrop = detail?.backdropUrl;
  const overview = detail?.overview || cand.overview;
  const meta = [
    kindLabel(cand.kind),
    cand.year > 0 ? String(cand.year) : '',
    detail?.rating ? t('match.rating', { rating: detail.rating.toFixed(1) }) : '',
    detail?.runtimeMin ? t('match.runtimeMin', { min: detail.runtimeMin }) : '',
  ].filter(Boolean);

  return (
    <div className="space-y-4">
      <div className="relative overflow-hidden rounded-[14px]" style={{ height: 168, background: 'var(--ctl-base)' }}>
        {backdrop ? (
          <img src={backdrop} alt="" className="absolute inset-0 h-full w-full object-cover" draggable={false} />
        ) : poster && !loading ? (
          // No backdrop: the poster's own colours, blurred, so the band isn't a grey slab.
          <img src={poster} alt="" className="absolute inset-0 h-full w-full scale-125 object-cover" style={{ filter: 'blur(36px) saturate(1.3)', opacity: 0.85 }} draggable={false} />
        ) : null}
        <div className="absolute inset-0" style={{ background: 'linear-gradient(to top, rgba(0,0,0,0.72), rgba(0,0,0,0.05) 70%)' }} />
        {loading && !backdrop && <div className="skeleton absolute inset-0" />}
      </div>
      <div className="flex gap-4" style={{ marginTop: -88, position: 'relative', paddingLeft: 16 }}>
        <span className="match-poster" style={{ width: 104, height: 156, borderRadius: 10, boxShadow: 'var(--shadow-float)' }}>
          {poster ? <img src={poster} alt="" draggable={false} /> : <Icon name="film" size={22} still />}
        </span>
        <div className="min-w-0 flex-1 self-end pb-1">
          <div className="t-lg truncate font-semibold">{detail?.title || cand.title}</div>
          {(detail?.originalTitle || cand.originalTitle) && (detail?.originalTitle || cand.originalTitle) !== (detail?.title || cand.title) && (
            <div className="t-xs mt-0.5 truncate" style={{ color: 'var(--ink-3)' }}>
              {detail?.originalTitle || cand.originalTitle}
            </div>
          )}
          <div className="t-xs mt-2 flex flex-wrap items-center gap-2" style={{ color: 'var(--ink-2)' }}>
            <span className="lang-tag">{SOURCE_NAMES[cand.source] ?? cand.source}</span>
            {meta.map((m) => (
              <span key={m} className="t-num">
                {m}
              </span>
            ))}
          </div>
        </div>
      </div>
      {detail?.genres && detail.genres.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {detail.genres.map((g) => (
            <span key={g} className="t-xs rounded-full px-2.5 py-1" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
              {g}
            </span>
          ))}
        </div>
      )}
      <p className="t-base leading-[1.7]" style={{ color: 'var(--ink-2)', whiteSpace: 'pre-line', maxHeight: 168, overflowY: 'auto' }}>
        {overview || (loading ? t('match.loadingOverview') : t('match.noOverview'))}
      </p>
      {detail?.cast && detail.cast.length > 0 && (
        <div className="t-xs truncate" style={{ color: 'var(--ink-3)' }}>
          {t('match.cast', { names: detail.cast.slice(0, 6).map((p) => p.name).join(t('common.listSep')) })}
        </div>
      )}
      {tv && (
        <div className="t-xs flex items-center gap-2 rounded-[12px] px-3 py-2.5" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
          <span>{t('match.fileSeasonPrefix')}</span>
          <input className="match-num" style={{ background: 'var(--bg-raised)' }} value={season} onChange={(e) => setSeason(num(e.target.value, 3))} aria-label={t('match.seasonAria')} />
          <span>{t('match.fileSeasonMid')}</span>
          <input className="match-num" style={{ background: 'var(--bg-raised)' }} value={episode} onChange={(e) => setEpisode(num(e.target.value, 4))} aria-label={t('match.episodeAria')} />
          {t('match.fileSeasonSuffix') && <span>{t('match.fileSeasonSuffix')}</span>}
        </div>
      )}
      {error && (
        <div className="t-xs rounded-[10px] px-3 py-2" style={{ background: 'var(--err-soft)', color: 'var(--err)' }}>
          {error}
        </div>
      )}
      <div className="flex justify-end gap-2 pt-1">
        <Button variant="ghost" onClick={onBack}>
          {t('common.back')}
        </Button>
        <Button variant="primary" loading={applying} onClick={apply}>
          {t('match.useMatch')}
        </Button>
      </div>
    </div>
  );
};

/* ---------- Custom info ---------- */

/** A picture choice: '' keeps the current one, 'none' removes it, else a URL or a file path. */
const ImageField: React.FC<{ label: string; wide?: boolean; currentUrl?: string; value: string; onChange: (v: string) => void }> = ({ label, wide, currentUrl, value, onChange }) => {
  const t = useT();
  const [url, setUrl] = useState(/^https?:/i.test(value) ? value : '');
  const shown = value === '' ? currentUrl : /^https?:/i.test(value) ? value : '';
  const file = value && value !== 'none' && !/^https?:/i.test(value) ? fileName(value) : '';
  const w = wide ? 160 : 60;
  const h = wide ? 90 : 90;
  return (
    <div>
      <span className="field-label">{label}</span>
      <div className="flex items-center gap-3">
        <span className="match-poster shrink-0" style={{ width: w, height: h, borderRadius: 8 }}>
          {shown && value !== 'none' ? <img src={shown} alt="" draggable={false} /> : <Icon name={file ? 'image' : 'film'} size={18} still />}
        </span>
        <div className="min-w-0 flex-1 space-y-2">
          <div className="flex flex-wrap items-center gap-2">
            <Button
              size="sm"
              icon="image"
              onClick={() =>
                void desktopBridge.metaPickImage().then((p) => {
                  if (p) {
                    setUrl('');
                    onChange(p);
                  }
                })
              }
            >
              {t('match.pickImage')}
            </Button>
            {(value !== 'none' && (value || currentUrl)) && (
              <Button size="sm" variant="ghost" onClick={() => onChange('none')}>
                {t('common.remove')}
              </Button>
            )}
            {value !== '' && (
              <Button
                size="sm"
                variant="ghost"
                onClick={() => {
                  setUrl('');
                  onChange('');
                }}
              >
                {t('match.restore')}
              </Button>
            )}
          </div>
          {file ? (
            <div className="t-xs truncate" style={{ color: 'var(--ink-3)' }}>
              {file}
            </div>
          ) : (
            <TextField
              value={url}
              onChange={(e) => {
                setUrl(e.target.value);
                onChange(e.target.value.trim() || '');
              }}
              placeholder={t('match.pasteImageUrl')}
            />
          )}
        </div>
      </div>
    </div>
  );
};

const CustomStep: React.FC<{
  item: MediaItem;
  current: MetaView | null;
  guess: MetaGuess | null;
  onBack: () => void;
  onDone: (m: MetaView) => void;
  onReset: () => void;
}> = ({ item, current, guess, onBack, onDone, onReset }) => {
  const t = useT();
  const [form, setForm] = useState<MetaCustom>(() => ({
    title: current?.title || (guess ? guessQuery(guess) : '') || item.title,
    originalTitle: current?.originalTitle || (guess && guess.altTitle && guess.title !== guessQuery(guess) ? guess.title : ''),
    year: current?.year || guess?.year || 0,
    kind: (current?.kind || guess?.kind) === 'tv' ? 'tv' : 'movie',
    season: current?.season || guess?.season || 0,
    episode: current?.episode || guess?.episode || 0,
    overview: current?.overview || '',
    poster: '',
    backdrop: '',
  }));
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState('');
  const set = <K extends keyof MetaCustom>(k: K, v: MetaCustom[K]) => setForm((f) => ({ ...f, [k]: v }));

  const save = () => {
    if (!form.title.trim()) {
      setError(t('match.emptyTitleErr'));
      return;
    }
    setSaving(true);
    setError('');
    desktopBridge
      .metaSaveCustom(metaKey(item), form)
      .then(onDone)
      .catch((e) => setError(errorMessage(e)))
      .finally(() => setSaving(false));
  };

  return (
    <div className="space-y-4">

      <div className="grid gap-3" style={{ gridTemplateColumns: 'minmax(0, 1fr) minmax(0, 1fr)' }}>
        <TextField label={t('match.fieldTitle')} data-autofocus value={form.title} onChange={(e) => set('title', e.target.value)} />
        <TextField label={t('match.fieldOriginalTitle')} value={form.originalTitle} onChange={(e) => set('originalTitle', e.target.value)} />
      </div>
      <div className="flex flex-wrap items-start gap-3">
        <TextField
          label={t('match.fieldYear')}
          containerClassName="w-[96px]"
          inputMode="numeric"
          value={form.year ? String(form.year) : ''}
          onChange={(e) => set('year', Number(num(e.target.value, 4)) || 0)}
        />
        <div>
          <span className="field-label">{t('match.fieldKind')}</span>
          {/* As tall as the fields beside it, so the labels line up. */}
          <div className="flex h-[38px] items-center">
            <Segmented<'movie' | 'tv'>
              value={form.kind}
              onChange={(k) => set('kind', k)}
              options={[
                { value: 'movie', label: t('common.movie') },
                { value: 'tv', label: t('common.series') },
              ]}
            />
          </div>
        </div>
        {form.kind === 'tv' && (
          <>
            <TextField
              label={t('match.fieldSeason')}
              containerClassName="w-[88px]"
              inputMode="numeric"
              value={form.season ? String(form.season) : ''}
              onChange={(e) => set('season', Number(num(e.target.value, 3)) || 0)}
            />
            <TextField
              label={t('match.fieldEpisode')}
              containerClassName="w-[88px]"
              inputMode="numeric"
              value={form.episode ? String(form.episode) : ''}
              onChange={(e) => set('episode', Number(num(e.target.value, 4)) || 0)}
            />
          </>
        )}
      </div>
      <label className="block">
        <span className="field-label">{t('match.fieldOverview')}</span>
        <span className="field" style={{ height: 'auto', alignItems: 'flex-start', padding: '9px 12px' }}>
          <textarea
            value={form.overview}
            onChange={(e) => set('overview', e.target.value)}
            rows={4}
            spellCheck={false}
            className="t-base w-full resize-none bg-transparent outline-none"
            style={{ border: 'none', color: 'var(--ink-1)', lineHeight: 1.6, userSelect: 'text' }}
          />
        </span>
      </label>
      <div className="space-y-4">
        <ImageField label={t('match.fieldPoster')} currentUrl={current?.posterUrl} value={form.poster} onChange={(v) => set('poster', v)} />
        <ImageField label={t('match.fieldBackdrop')} wide currentUrl={current?.backdropUrl} value={form.backdrop} onChange={(v) => set('backdrop', v)} />
      </div>
      {error && (
        <div className="t-xs rounded-[10px] px-3 py-2" style={{ background: 'var(--err-soft)', color: 'var(--err)' }}>
          {error}
        </div>
      )}
      <div className="flex items-center gap-2 pt-1">
        {current && (current.custom || current.locked) && (
          <Button variant="ghost" icon="rotate-cw" onClick={onReset}>
            {t('match.restoreAuto')}
          </Button>
        )}
        <div className="flex-1" />
        <Button variant="ghost" onClick={onBack}>
          {t('common.back')}
        </Button>
        <Button variant="primary" loading={saving} onClick={save}>
          {t('common.save')}
        </Button>
      </div>
    </div>
  );
};
