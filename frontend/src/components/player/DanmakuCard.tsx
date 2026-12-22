import React, { useEffect, useRef, useState } from 'react';
import { Glyph } from '../icons/Icon';
import { IconButton, Segmented, Switch } from '../ui/Primitives';
import { desktopBridge, errorMessage } from '../../lib/bridge';
import { useT, type MessageKey } from '../../i18n';
import { FlatSlider } from './Scrubber';
import { PanelHead } from './PlayerPanels';
import { DANMAKU_DEFAULTS, useDanmaku, type DanmakuState, type DanmakuStyle } from './danmaku';

type Page = 'main' | 'pick' | 'style' | 'server';

const Plate: React.FC<{ children: React.ReactNode }> = ({ children }) => (
  <div className="space-y-3.5 rounded-[14px] p-3.5" style={{ background: 'rgba(255,255,255,0.05)', boxShadow: 'inset 0 0 0 0.5px rgba(255,255,255,0.06)' }}>
    {children}
  </div>
);

const Pill: React.FC<{ onClick?: () => void; disabled?: boolean; busy?: boolean; type?: 'button' | 'submit'; children: React.ReactNode }> = ({ onClick, disabled, busy, type = 'button', children }) => (
  <button type={type} disabled={disabled || busy} onClick={onClick} className="ease-ui flex shrink-0 items-center gap-1.5 rounded-full px-3.5 py-1.5 text-[12px] font-medium text-white hover:bg-white/20 disabled:opacity-45" style={{ background: 'rgba(255,255,255,0.12)' }}>
    {busy && <span className="spinner" style={{ width: 11, height: 11 }} />}
    {children}
  </button>
);

const Field: React.FC<{ value: string; placeholder: string; label: string; onChange: (v: string) => void; children?: React.ReactNode }> = ({ value, placeholder, label, onChange, children }) => (
  <span className="flex h-9 min-w-0 flex-1 items-center gap-1 rounded-[10px] pr-1 pl-3" style={{ background: 'rgba(255,255,255,0.08)' }}>
    <input value={value} placeholder={placeholder} aria-label={label} spellCheck={false} autoComplete="off" onChange={(e) => onChange(e.target.value)} className="t-xs min-w-0 flex-1 bg-transparent text-white outline-none placeholder:text-white/35" />
    {children}
  </span>
);

const LinkRow: React.FC<{ title: string; meta?: string; onClick: () => void }> = ({ title, meta, onClick }) => (
  <button type="button" className="card-row" onClick={onClick}>
    <span className="t-base min-w-0 flex-1 truncate font-medium text-white">{title}</span>
    {meta && <span className="t-xs max-w-[160px] shrink-0 truncate text-white/45">{meta}</span>}
    <span className="flex h-5 w-5 shrink-0 items-center justify-center text-white/55">
      <Glyph name="chevron-right" size={13} strokeWidth={2} />
    </span>
  </button>
);

/** 弹幕: on or off, what they come from, and how they look. */
export const DanmakuCard: React.FC<{ maxH: number }> = ({ maxH }) => {
  const [page, setPage] = useState<Page>('main');
  const st = useDanmaku();
  if (!st) return null;
  const back = () => setPage('main');
  return (
    <div key={page} className="card-page flex flex-col" data-dir={page === 'main' ? 'back' : 'in'} style={{ maxHeight: maxH }}>
      {page === 'pick' ? <PickPage st={st} onBack={back} /> : page === 'style' ? <StylePage st={st} onBack={back} /> : page === 'server' ? <ServerPage onBack={back} /> : <MainPage st={st} go={setPage} />}
    </div>
  );
};

const MainPage: React.FC<{ st: DanmakuState; go: (p: Page) => void }> = ({ st, go }) => {
  const tr = useT();
  const [err, setErr] = useState('');
  const run = (p: Promise<unknown>) => {
    setErr('');
    p.catch((e) => setErr(errorMessage(e)));
  };
  const busy = st.phase === 'matching' || st.phase === 'loading';
  const line = !st.on
    ? tr('danmaku.off')
    : busy
      ? tr(st.phase === 'matching' ? 'danmaku.matching' : 'danmaku.loading')
      : st.phase === 'ready'
        ? tr('danmaku.count', { count: st.count })
        : st.phase === 'none'
          ? tr('danmaku.none')
          : st.phase === 'error'
            ? st.error || ''
            : '';
  const name = st.file || [st.anime, st.episode].filter(Boolean).join(' ');
  const sec = (st.offsetMs / 1000).toFixed(1);
  return (
    <>
      <div className="flex h-12 shrink-0 items-center justify-between pr-3.5 pl-4">
        <span className="t-base font-semibold text-white">{tr('danmaku.title')}</span>
        <Switch darkSurface checked={st.on} onChange={(on) => run(desktopBridge.danmakuSetOn(on))} ariaLabel={tr('danmaku.title')} />
      </div>
      <div className="scroll-area min-h-0 flex-1 px-3 pb-2" style={{ scrollbarGutter: 'auto' }}>
        {!st.server && !st.file ? (
          <ServerForm />
        ) : (
          <Plate>
            <div className="flex items-center gap-3">
              <div className="min-w-0 flex-1">
                <div className="t-base truncate font-medium text-white" title={name || undefined}>
                  {name || tr('danmaku.noMatch')}
                </div>
                <div className="t-xs flex h-[18px] items-center gap-1.5 truncate" style={{ color: st.phase === 'error' && st.on ? '#ffb86b' : 'rgba(255,255,255,0.5)' }}>
                  {busy && st.on && <span className="spinner" style={{ width: 10, height: 10 }} />}
                  <span className="truncate" title={line}>
                    {line}
                  </span>
                </div>
              </div>
              {st.server && st.on && <IconButton icon="rotate-cw" label={tr('danmaku.reload')} size="sm" onClick={() => run(desktopBridge.danmakuReload())} />}
            </div>
            <div className="flex items-center justify-between">
              <span className="t-xs text-white/55">{tr('player.delay.label')}</span>
              <div className="flex items-center gap-1">
                <IconButton glyph="minus" label={tr('danmaku.earlier')} size="xs" onClick={() => run(desktopBridge.danmakuSetOffset(st.offsetMs - 500))} />
                <button type="button" className="t-xs min-w-[58px] rounded-full px-2 py-1 text-center text-white/85 hover:bg-white/10" style={{ fontVariantNumeric: 'tabular-nums' }} onClick={() => run(desktopBridge.danmakuSetOffset(0))}>
                  {tr('player.delay.seconds', { sec })}
                </button>
                <IconButton glyph="plus" label={tr('danmaku.later')} size="xs" onClick={() => run(desktopBridge.danmakuSetOffset(st.offsetMs + 500))} />
              </div>
            </div>
          </Plate>
        )}
        {err && <div className="t-xs px-1 pt-2" style={{ color: '#ffb86b' }}>{err}</div>}
      </div>
      <div className="shrink-0 px-1.5 pb-1.5">
        {st.server && <LinkRow title={tr('danmaku.change')} onClick={() => go('pick')} />}
        <LinkRow title={tr('danmaku.style')} onClick={() => go('style')} />
        <LinkRow title={tr('danmaku.openFile')} onClick={() => run(desktopBridge.danmakuOpenFile())} />
        {st.server && <LinkRow title={tr('danmaku.server')} onClick={() => go('server')} />}
      </div>
    </>
  );
};

/** The address: checked before it is kept. */
const ServerForm: React.FC<{ onDone?: () => void }> = ({ onDone }) => {
  const tr = useT();
  const [addr, setAddr] = useState('');
  const [busy, setBusy] = useState(false);
  const [err, setErr] = useState('');
  useEffect(() => {
    void desktopBridge
      .getState()
      .then((s) => setAddr((a) => a || s.settings?.danmakuServer || ''))
      .catch(() => {});
  }, []);
  const save = async () => {
    setBusy(true);
    setErr('');
    try {
      await desktopBridge.danmakuSetServer(addr);
      onDone?.();
    } catch (e) {
      setErr(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Plate>
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          void save();
        }}
      >
        <div className="t-base font-medium text-white">{tr('danmaku.server')}</div>
        <div className="flex">
          <Field value={addr} label={tr('danmaku.server')} placeholder="http://192.168.1.10:9321/token" onChange={setAddr} />
        </div>
        <div className="flex items-center justify-between gap-3">
          <span className="t-xs min-w-0 leading-[1.6]" style={{ color: err ? '#ffb86b' : 'rgba(255,255,255,0.5)' }}>
            {err || tr('danmaku.serverHint')}
          </span>
          <Pill type="submit" busy={busy}>
            {tr('danmaku.connect')}
          </Pill>
        </div>
      </form>
    </Plate>
  );
};

const ServerPage: React.FC<{ onBack: () => void }> = ({ onBack }) => {
  const tr = useT();
  return (
    <>
      <PanelHead title={tr('danmaku.server')} onBack={onBack} />
      <div className="px-3 pb-3">
        <ServerForm onDone={onBack} />
      </div>
    </>
  );
};

interface Anime {
  bangumi: string;
  title: string;
  type: string;
  episodes: number;
}
interface Episode {
  id: number;
  title: string;
  number: string;
}

/** 换一个: a title, then its episode. */
const PickPage: React.FC<{ st: DanmakuState; onBack: () => void }> = ({ st, onBack }) => {
  const tr = useT();
  const [q, setQ] = useState(st.query);
  const [list, setList] = useState<Anime[] | null>(null);
  const [open, setOpen] = useState<Anime | null>(null);
  const [eps, setEps] = useState<{ list: Episode[]; current: number } | null>(null);
  const [err, setErr] = useState('');
  const run = useRef(0);
  const curRef = useRef<HTMLButtonElement | null>(null);
  const search = (query: string) => {
    const n = ++run.current;
    setErr('');
    setList(null);
    setOpen(null);
    desktopBridge
      .danmakuSearch(query)
      .then((l) => n === run.current && setList(l))
      .catch((e) => {
        if (n !== run.current) return;
        setList([]);
        setErr(errorMessage(e));
      });
  };
  useEffect(() => {
    if (st.query) search(st.query);
    else setList([]);
    return () => {
      run.current++;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  const show = (a: Anime) => {
    const n = ++run.current;
    setOpen(a);
    setEps(null);
    setErr('');
    desktopBridge
      .danmakuEpisodesOf(a.bangumi)
      .then((r) => n === run.current && setEps(r))
      .catch((e) => {
        if (n !== run.current) return;
        setEps({ list: [], current: 0 });
        setErr(errorMessage(e));
      });
  };
  useEffect(() => curRef.current?.scrollIntoView({ block: 'center' }), [eps]);
  const wait = (
    <div className="flex items-center justify-center py-12">
      <span className="spinner" style={{ width: 18, height: 18 }} />
    </div>
  );
  const empty = (text: string) => <div className="t-xs py-10 text-center text-white/45">{err || text}</div>;
  return (
    <>
      <PanelHead title={open ? open.title : tr('danmaku.change')} onBack={open ? () => setOpen(null) : onBack} />
      {!open && (
        <form
          className="flex shrink-0 items-center gap-2 px-3 pb-2"
          onSubmit={(e) => {
            e.preventDefault();
            search(q);
          }}
        >
          <Field value={q} label={tr('danmaku.search')} placeholder={tr('danmaku.query')} onChange={setQ} />
          <Pill type="submit">{tr('danmaku.search')}</Pill>
        </form>
      )}
      <div className="scroll-area min-h-[160px] flex-1 space-y-0.5 px-1.5 pb-2" style={{ scrollbarGutter: 'auto' }}>
        {open
          ? !eps
            ? wait
            : eps.list.length === 0
              ? empty(tr('danmaku.noEpisodes'))
              : eps.list.map((e) => (
                  <button
                    key={e.id}
                    ref={e.id === eps.current ? curRef : undefined}
                    type="button"
                    className="card-row"
                    data-on={e.id === eps.current}
                    onClick={() => {
                      void desktopBridge.danmakuPick(open.bangumi, e).catch(() => {});
                      onBack();
                    }}
                  >
                    <span className="t-base min-w-0 flex-1 truncate text-white/90">{e.title}</span>
                  </button>
                ))
          : list === null
            ? wait
            : list.length === 0
              ? empty(tr('danmaku.noResults'))
              : list.map((a) => <LinkRow key={a.bangumi} title={a.title} meta={a.type} onClick={() => show(a)} />)}
      </div>
    </>
  );
};

const StylePage: React.FC<{ st: DanmakuState; onBack: () => void }> = ({ st, onBack }) => {
  const tr = useT();
  // Sliders send many: shown at once, saved a moment after the last.
  const [draft, setDraft] = useState<DanmakuStyle>(st.style);
  const timer = useRef(0);
  const last = useRef(draft);
  const set = (p: DanmakuStyle) => {
    const next = { ...last.current, ...p };
    last.current = next;
    setDraft(next);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => {
      timer.current = 0;
      void desktopBridge.danmakuSetStyle(next).catch(() => {});
    }, 160);
  };
  useEffect(
    () => () => {
      if (!timer.current) return;
      window.clearTimeout(timer.current);
      void desktopBridge.danmakuSetStyle(last.current).catch(() => {});
    },
    [],
  );
  const slider = (key: 'size' | 'opacity' | 'speed', label: MessageKey, lo: number, hi: number) => {
    const v = draft[key] || DANMAKU_DEFAULTS[key];
    return (
      <div className="flex items-center gap-3">
        <span className="t-xs w-[64px] shrink-0 text-white/60">{tr(label)}</span>
        <FlatSlider ariaLabel={tr(label)} value={v - lo} max={hi - lo} onChange={(x) => set({ [key]: Math.round((x + lo) / 5) * 5 })} className="flex-1" />
        <span className="t-xs t-num w-[40px] shrink-0 text-right text-white/70">{v}%</span>
      </div>
    );
  };
  const toggle = (key: 'hideScroll' | 'hideTop' | 'hideBottom', label: MessageKey) => (
    <div className="flex items-center justify-between gap-3">
      <span className="t-base text-white">{tr(label)}</span>
      <Switch darkSurface checked={!draft[key]} onChange={(on) => set({ [key]: !on })} ariaLabel={tr(label)} />
    </div>
  );
  const [word, setWord] = useState('');
  const words = draft.words ?? [];
  return (
    <>
      <PanelHead title={tr('danmaku.style')} onBack={onBack} />
      <div className="scroll-area min-h-0 flex-1 space-y-3 px-3 pb-3" style={{ scrollbarGutter: 'auto' }}>
        <Plate>
          {slider('size', 'danmaku.size', 50, 200)}
          {slider('opacity', 'danmaku.opacity', 10, 100)}
          {slider('speed', 'danmaku.speed', 50, 200)}
          <div className="space-y-2">
            <span className="t-xs text-white/60">{tr('danmaku.area')}</span>
            <Segmented<string>
              darkSurface
              stretch
              size="sm"
              value={String(draft.area || DANMAKU_DEFAULTS.area)}
              onChange={(v) => set({ area: Number(v) })}
              options={[
                { value: '25', label: '1/4' },
                { value: '50', label: tr('danmaku.half') },
                { value: '75', label: '3/4' },
                { value: '100', label: tr('danmaku.full') },
              ]}
            />
          </div>
        </Plate>
        <Plate>
          {toggle('hideScroll', 'danmaku.scroll')}
          {toggle('hideTop', 'danmaku.top')}
          {toggle('hideBottom', 'danmaku.bottom')}
        </Plate>
        <Plate>
          <form
            className="flex items-center gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              const w = word.trim();
              if (w && !words.includes(w)) set({ words: [...words, w] });
              setWord('');
            }}
          >
            <Field value={word} label={tr('danmaku.words')} placeholder={tr('danmaku.words')} onChange={setWord} />
            <Pill type="submit">{tr('danmaku.add')}</Pill>
          </form>
          {words.length > 0 && (
            <div className="flex flex-wrap gap-1.5">
              {words.map((w) => (
                <button key={w} type="button" aria-label={tr('danmaku.removeWord', { word: w })} onClick={() => set({ words: words.filter((x) => x !== w) })} className="ease-ui t-xs flex max-w-full items-center gap-1 rounded-full py-1 pr-1.5 pl-2.5 text-white/85 hover:bg-white/20" style={{ background: 'rgba(255,255,255,0.1)' }}>
                  <span className="truncate">{w}</span>
                  <Glyph name="x" size={10} strokeWidth={2} />
                </button>
              ))}
            </div>
          )}
        </Plate>
      </div>
    </>
  );
};
