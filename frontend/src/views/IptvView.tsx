import React, { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { errorMessage } from '../lib/bridge';
import { relativeTime } from '../lib/servers';
import {
  channelsOf,
  clockTime,
  groupKey,
  groupLabel,
  groupsOf,
  splitGroups,
  iptvApi,
  minutesLeft,
  patchIptv,
  progOf,
  reloadIptv,
  setIptvFavorite,
  useIptv,
  type IptvChannel,
  type IptvData,
  type IptvListKey,
  type IptvSource,
} from '../lib/iptv';
import { ChannelLogo } from '../components/iptv/ChannelLogo';
import { SourceSheet } from '../components/iptv/SourceSheet';
import { Button, EmptyState, IconButton, Segmented } from '../components/ui/Primitives';
import { MenuItem, Popover, Sheet } from '../components/ui/Overlay';
import { GlidePill, useGlideActive, useGlideHover } from '../components/ui/Glide';
import { copyText, useContextMenu, type MenuEntry } from '../components/ui/ContextMenu';
import { Glyph, Icon, type IconName } from '../components/icons/Icon';
import '../styles/iptv.css';

type ViewMode = 'grid' | 'list';
const LIST_KEY = 'mpg.iptv.list';
const VIEW_KEY = 'mpg.iptv.view';
/** Grid geometry (the virtual list lays cards out itself): min card width, gap, the text part's height under the 2:1 logo. */
const CARD_MIN = 190;
const GAP = 16;
const CARD_BODY = 118;
/** List rows are 72 px. */
const ROW_H = 72;
/** Rows drawn beyond the visible ones, above and below. */
const OVERSCAN = 3;
/** The page's bar under the top bar (in the top chrome's slot). */
const BAR_H = 60;
/** The browser preview's URL params: iptvView=grid|list, iptvList=<key>, iptvSheet=new|<sourceId>, iptvEmpty=1. */
const previewQ = typeof window !== 'undefined' && !window.mygo?.call ? new URLSearchParams(window.location.search) : null;

/** Re-renders every 30 s so the programme bars move. */
function useClock(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 30000);
    return () => window.clearInterval(id);
  }, []);
  return now;
}

/* ---------- Group rail ---------- */

interface RailItem {
  key: IptvListKey;
  label: string;
  icon?: IconName;
  count: number;
}

const Rail: React.FC<{
  data: IptvData;
  value: IptvListKey;
  onChange: (k: IptvListKey) => void;
  onAdd: () => void;
  onEditSource: (s: IptvSource) => void;
  onRemoveSource: (s: IptvSource) => void;
}> = ({ data, value, onChange, onAdd, onEditSource, onRemoveSource }) => {
  const t = useT();
  const { showToast } = useApp();
  const menu = useContextMenu();
  const ref = useRef<HTMLDivElement | null>(null);
  // The ⋯ button's dropdown: the app's Popover, like every other dropdown.
  const [more, setMore] = useState<{ source: IptvSource; el: HTMLElement } | null>(null);
  const [moreOpen, setMoreOpen] = useState(false);
  const top: RailItem[] = [
    { key: 'fav:', label: t('iptv.favorites'), icon: 'heart', count: data.favorites.length },
    { key: 'recent:', label: t('iptv.recent'), icon: 'history', count: 0 },
    { key: '', label: t('iptv.allChannels'), icon: 'tv', count: data.channels.length },
  ];
  const sections = data.sources.map((s) => ({ source: s, groups: groupsOf(data, s.id).map((g) => ({ key: groupKey(s.id, g.name), label: groupLabel(g.name), count: g.count })) }));
  // Glide keys must be plain attribute values: the item's index.
  const order = new Map<IptvListKey, number>();
  [...top.map((i) => i.key), ...sections.flatMap((s) => s.groups.map((g) => g.key))].forEach((k, i) => order.set(k, i));
  const glideId = (k: IptvListKey) => `r${order.get(k) ?? -1}`;
  const active = useGlideActive(ref, order.has(value) ? glideId(value) : null, [order.size, data.sources.length]);
  const hover = useGlideHover(ref);

  const row = (it: RailItem) => {
    const on = it.key === value;
    return (
      <button
        key={glideId(it.key)}
        type="button"
        data-glide={glideId(it.key)}
        aria-current={on ? 'true' : undefined}
        onClick={() => onChange(it.key)}
        className="relative z-[1] flex h-[34px] w-full items-center gap-2.5 rounded-[10px] px-2.5 text-left"
        style={{ color: on ? 'var(--ink-1)' : 'var(--ink-2)', transition: 'color var(--dur-2) var(--ease-out)' }}
      >
        {it.icon && (
          <span className="flex w-[18px] shrink-0 justify-center" style={{ color: on ? 'var(--accent-ink)' : 'var(--ink-3)' }}>
            <Icon name={it.icon} size={16} />
          </span>
        )}
        <span className={`t-base min-w-0 flex-1 truncate ${on ? 'font-semibold' : 'font-medium'}`} title={it.label}>
          {it.label}
        </span>
        {it.count > 0 && (
          <span className="t-xs t-num shrink-0" style={{ color: 'var(--ink-3)' }}>
            {it.count}
          </span>
        )}
      </button>
    );
  };

  const refreshSource = (s: IptvSource) => {
    void iptvApi
      .refresh(s.id)
      .then(() => showToast(t('iptv.toast.refreshed')))
      .catch((e) => showToast(errorMessage(e)));
  };
  // Right-clicking the playlist's name keeps the context menu.
  const sourceMenu = (s: IptvSource): MenuEntry[] => [
    { label: t('iptv.menu.editSource'), icon: 'pencil', onSelect: () => onEditSource(s) },
    { label: t('iptv.menu.refreshSource'), icon: 'rotate-cw', onSelect: () => refreshSource(s) },
    { type: 'sep' },
    { label: t('iptv.menu.removeSource'), icon: 'trash', danger: true, onSelect: () => onRemoveSource(s) },
  ];
  const pick = (fn: (s: IptvSource) => void) => () => {
    setMoreOpen(false);
    if (more) fn(more.source);
  };

  return (
    <nav className="iptv-rail scroll-area ml-6 w-[238px] shrink-0 pr-1" aria-label={t('iptv.nav')} onScroll={() => moreOpen && setMoreOpen(false)}>
      <div ref={ref} className="relative pb-6">
        <GlidePill {...hover} style={{ background: 'var(--row-hover)', borderRadius: 10 }} />
        <GlidePill {...active} style={{ background: 'var(--bg-raised)', boxShadow: 'var(--shadow-nav)', borderRadius: 10 }} />
        <div className="space-y-[2px]">{top.map(row)}</div>
        {sections.map(({ source: s, groups }) => {
          const busy = data.busy.includes(s.id);
          return (
            <div key={s.id} className="mt-5">
              <div className="group/src mb-1 flex h-7 items-center gap-1.5 pr-0.5 pl-2.5" onContextMenu={(e) => menu.open(e, () => sourceMenu(s))}>
                <span className="t-xs min-w-0 flex-1 truncate font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }} title={s.url}>
                  {s.name}
                </span>
                {busy ? (
                  <span className="spinner shrink-0" style={{ width: 11, height: 11 }} data-tip={t('iptv.refreshing')} />
                ) : s.lastError ? (
                  <span className="h-[7px] w-[7px] shrink-0 rounded-full" style={{ background: 'var(--err)' }} data-tip={`${t('iptv.loadError')}: ${s.lastError}`} />
                ) : null}
                <button
                  type="button"
                  aria-label={t('iptv.sourceMenu')}
                  data-tip={t('iptv.sourceMenu')}
                  onClick={(e) => {
                    const el = e.currentTarget;
                    const again = moreOpen && more?.el === el;
                    setMore({ source: s, el });
                    setMoreOpen(!again);
                  }}
                  className="ease-ui flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-[var(--ink-3)] hover:bg-[var(--ctl-hover)] hover:text-[var(--ink-1)] group-hover/src:text-[var(--ink-2)]"
                  style={moreOpen && more?.source.id === s.id ? { background: 'var(--ctl-hover)', color: 'var(--ink-1)' } : undefined}
                >
                  <Glyph name="more" size={14} />
                </button>
              </div>
              <div className="space-y-[2px]">{groups.map(row)}</div>
            </div>
          );
        })}
        <button
          type="button"
          onClick={onAdd}
          data-glide-hover="false"
          className="ease-ui mt-5 flex h-[34px] w-full items-center gap-2.5 rounded-[10px] px-2.5 text-left hover:bg-[var(--row-hover)]"
          style={{ color: 'var(--ink-3)' }}
        >
          <span className="flex w-[18px] justify-center">
            <Glyph name="plus" size={15} strokeWidth={1.9} />
          </span>
          <span className="t-base font-medium">{t('iptv.addPlaylist')}</span>
        </button>
      </div>
      <Popover open={moreOpen} onClose={() => setMoreOpen(false)} anchor={more?.el ?? null} width={208}>
        <div className="p-1">
          <MenuItem leading={<Icon name="pencil" size={15} />} onClick={pick(onEditSource)}>
            {t('iptv.menu.editSource')}
          </MenuItem>
          <MenuItem leading={<Icon name="rotate-cw" size={15} />} onClick={pick(refreshSource)}>
            {t('iptv.menu.refreshSource')}
          </MenuItem>
          <div className="my-1.5 h-px" style={{ background: 'var(--line)' }} />
          <MenuItem leading={<Icon name="trash" size={15} />} danger onClick={pick(onRemoveSource)}>
            {t('iptv.menu.removeSource')}
          </MenuItem>
        </div>
      </Popover>
    </nav>
  );
};

/* ---------- Channels ---------- */

const NowLine: React.FC<{ c: IptvChannel; now: number; dense?: boolean }> = ({ c, now, dense }) => {
  const t = useT();
  if (!c.now) return <div className={`t-xs ${dense ? '' : 'mt-1'} truncate`} style={{ color: 'var(--ink-3)' }}>{t('iptv.noGuide')}</div>;
  return (
    <>
      <div className={`t-xs ${dense ? '' : 'mt-1'} truncate`} style={{ color: 'var(--ink-2)' }} title={c.now.desc ? `${c.now.title}\n${c.now.desc}` : c.now.title}>
        {c.now.title}
      </div>
      <div className="iptv-bar mt-2">
        <span style={{ width: `${progOf(c.now, now) * 100}%` }} />
      </div>
      <div className="t-xs t-num mt-1.5 flex items-center justify-between gap-2" style={{ color: 'var(--ink-3)' }}>
        <span>
          {clockTime(c.now.start)}
          {'–'}
          {clockTime(c.now.stop)}
        </span>
        <span className="truncate">{t('iptv.minutesLeft', { min: minutesLeft(c.now, now) })}</span>
      </div>
    </>
  );
};

const NextLine: React.FC<{ c: IptvChannel }> = ({ c }) => {
  const t = useT();
  if (!c.next) return null;
  return (
    <div className="t-xs flex min-w-0 items-center gap-1.5" style={{ color: 'var(--ink-3)' }} title={c.next.title}>
      <span className="shrink-0 font-medium" style={{ color: 'var(--ink-2)' }}>
        {t('iptv.next')}
      </span>
      <span className="t-num shrink-0">{clockTime(c.next.start)}</span>
      <span className="truncate">{c.next.title}</span>
    </div>
  );
};

interface ChannelProps {
  c: IptvChannel;
  fav: boolean;
  now: number;
  onPlay: (c: IptvChannel) => void;
  onMenu: (e: React.MouseEvent, c: IptvChannel) => void;
}

const ChannelCard: React.FC<ChannelProps> = ({ c, fav, now, onPlay, onMenu }) => {
  const t = useT();
  return (
    <button type="button" onClick={() => onPlay(c)} onContextMenu={(e) => onMenu(e, c)} className="iptv-card min-w-0" data-kubai-trigger>
      <div className="relative aspect-[2/1] overflow-hidden rounded-t-[14px]">
        <ChannelLogo channel={c} className="absolute inset-0" pad="16% 24%" textSize={19} />
        <span className="t-num absolute top-2.5 left-2.5 flex h-[20px] min-w-[26px] items-center justify-center rounded-full px-1.5 text-[11px] font-semibold text-white/90" style={{ background: 'rgba(0,0,0,0.38)' }}>
          {c.number}
        </span>
        {fav && (
          <span className="absolute top-2.5 right-2.5 flex h-[20px] w-[20px] items-center justify-center rounded-full text-white" style={{ background: 'rgba(0,0,0,0.38)' }} aria-label={t('iptv.favorites')}>
            <Icon name="heart" size={11} still color="currentColor" />
          </span>
        )}
        <span className="iptv-play absolute inset-0 m-auto flex h-11 w-11 items-center justify-center rounded-full" style={{ background: 'rgba(255,255,255,0.94)', color: '#111', boxShadow: '0 6px 20px -6px rgba(0,0,0,0.5)' }}>
          <span className="ml-0.5 flex">
            <Glyph name="play" size={16} />
          </span>
        </span>
      </div>
      <div className="flex min-h-0 flex-1 flex-col overflow-hidden px-3.5 pt-2.5 pb-3">
        <div className="t-base truncate font-semibold" title={c.name}>
          {c.name}
        </div>
        <NowLine c={c} now={now} />
        <div className="mt-auto pt-2">
          <NextLine c={c} />
        </div>
      </div>
    </button>
  );
};

const ChannelRow: React.FC<ChannelProps & { showGroup: boolean }> = ({ c, fav, now, onPlay, onMenu, showGroup }) => {
  const t = useT();
  return (
    <div
      role="button"
      tabIndex={0}
      onClick={() => onPlay(c)}
      onKeyDown={(e) => e.key === 'Enter' && onPlay(c)}
      onContextMenu={(e) => onMenu(e, c)}
      data-kubai-trigger
      className="iptv-row group flex h-[72px] items-center gap-4 rounded-[12px] px-3 hover:bg-[var(--row-hover)]"
    >
      <span className="t-xs t-num w-8 shrink-0 text-right font-medium" style={{ color: 'var(--ink-3)' }}>
        {c.number}
      </span>
      <span className="relative h-[46px] w-[76px] shrink-0 overflow-hidden rounded-[9px]">
        <ChannelLogo channel={c} className="absolute inset-0" pad="7px 13px" textSize={13} />
        <span className="iptv-play absolute inset-0 flex items-center justify-center" style={{ background: 'rgba(0,0,0,0.42)', color: '#fff' }}>
          <Glyph name="play" size={15} />
        </span>
      </span>
      <div className="w-[24%] min-w-[150px] shrink-0">
        <div className="t-base flex min-w-0 items-center gap-1.5 font-semibold">
          <span className="truncate" title={c.name}>
            {c.name}
          </span>
          {fav && (
            <span className="shrink-0" style={{ color: 'var(--ink-3)' }} aria-label={t('iptv.favorites')}>
              <Icon name="heart" size={12} still color="currentColor" />
            </span>
          )}
        </div>
        {showGroup && (
          <div className="t-xs mt-0.5 truncate" style={{ color: 'var(--ink-3)' }}>
            {splitGroups(c.group).map(groupLabel).join(', ')}
          </div>
        )}
      </div>
      <div className="min-w-0 flex-1">
        <NowLine c={c} now={now} dense />
      </div>
      <div className="hidden w-[26%] min-w-0 shrink-0 xl:block">
        <NextLine c={c} />
      </div>
    </div>
  );
};

/* ---------- Virtual list ---------- */

/**
 * Only the rows near the visible part of the channel pane (`scroller`) are
 * drawn (playlists hold thousands of channels); the box keeps the full
 * height, so the pane's scroll range is right. Rows sit at fixed offsets:
 * grid rows are the 2:1 logo plus CARD_BODY, list rows ROW_H.
 */
const VirtualChannels: React.FC<{ items: IptvChannel[]; view: ViewMode; listKey: string; scroller: HTMLElement | null; render: (c: IptvChannel) => React.ReactNode }> = ({ items, view, listKey, scroller, render }) => {
  const ref = useRef<HTMLDivElement | null>(null);
  const [width, setWidth] = useState(0);
  const [range, setRange] = useState<[number, number]>([0, 0]);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    setWidth(el.clientWidth);
    const ro = new ResizeObserver(() => setWidth(el.clientWidth));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const grid = view === 'grid';
  const cols = grid ? Math.max(1, Math.floor((width + GAP) / (CARD_MIN + GAP))) : 1;
  const cardW = grid ? (width - GAP * (cols - 1)) / cols : width;
  const rowH = grid ? Math.round(cardW / 2 + CARD_BODY) : ROW_H;
  const stride = grid ? rowH + GAP : ROW_H;
  const rows = Math.ceil(items.length / cols);
  const total = rows ? rows * stride - (grid ? GAP : 0) : 0;

  useLayoutEffect(() => {
    const el = ref.current;
    const sc = scroller;
    if (!el || !sc || !width) return;
    let raf = 0;
    const update = () => {
      raf = 0;
      // The box's top inside the pane's visible part (the pane runs up under the bars).
      const top = el.getBoundingClientRect().top - sc.getBoundingClientRect().top;
      const vh = sc.clientHeight;
      const first = Math.max(0, Math.floor(-top / stride) - OVERSCAN);
      const last = Math.max(first, Math.min(rows, Math.ceil((vh - top) / stride) + OVERSCAN));
      setRange((r) => (r[0] === first && r[1] === last ? r : [first, last]));
    };
    const later = () => {
      if (!raf) raf = requestAnimationFrame(update);
    };
    update();
    sc.addEventListener('scroll', later, { passive: true });
    const ro = new ResizeObserver(later);
    ro.observe(sc);
    return () => {
      sc.removeEventListener('scroll', later);
      ro.disconnect();
      cancelAnimationFrame(raf);
    };
  }, [stride, rows, width, listKey, scroller]);

  // A new list fades in where the old one was (opacity only: nothing moves).
  const firstKey = useRef(listKey);
  useLayoutEffect(() => {
    if (firstKey.current === listKey) return;
    firstKey.current = listKey;
    ref.current?.animate([{ opacity: 0.35 }, { opacity: 1 }], { duration: 180, easing: 'ease-out' });
  }, [listKey]);

  const out: React.ReactNode[] = [];
  for (let r = range[0]; r < Math.min(range[1], rows); r++) {
    out.push(
      <div
        key={r}
        className="absolute inset-x-0"
        style={{ top: r * stride, height: rowH, display: 'grid', gridTemplateColumns: `repeat(${cols}, minmax(0, 1fr))`, columnGap: GAP }}
      >
        {items.slice(r * cols, r * cols + cols).map(render)}
      </div>,
    );
  }
  return (
    <div ref={ref} className="relative" style={{ height: total }}>
      {width > 0 && out}
    </div>
  );
};

/* ---------- Delete ---------- */

/** Asks before a playlist goes (its channels, favourites and recent ones go with it). */
const DeleteSheet: React.FC<{ source: IptvSource | null; onClose: () => void; onDeleted: (s: IptvSource) => void }> = ({ source, onClose, onDeleted }) => {
  const t = useT();
  const { showToast } = useApp();
  const { data } = useIptv();
  const [busy, setBusy] = useState(false);
  // Kept while the sheet animates out.
  const last = useRef<IptvSource | null>(null);
  if (source) last.current = source;
  const s = source ?? last.current;
  useEffect(() => {
    if (source) setBusy(false);
  }, [source]);
  const remove = async () => {
    if (!s || busy) return;
    setBusy(true);
    try {
      if (window.mygo?.call) await iptvApi.removeSource(s.id);
      else if (data) patchIptv({ sources: data.sources.filter((x) => x.id !== s.id), channels: data.channels.filter((c) => c.sourceId !== s.id) });
      reloadIptv();
      showToast(t('iptv.toast.removed', { name: s.name }));
      onDeleted(s);
      onClose();
    } catch (e) {
      showToast(errorMessage(e));
      setBusy(false);
    }
  };
  return (
    <Sheet
      open={Boolean(source)}
      onClose={busy ? () => {} : onClose}
      width={420}
      title={t('iptv.source.deleteTitle')}
      leading={
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--err-soft)', color: 'var(--err)' }}>
          <Icon name="trash" size={19} still />
        </span>
      }
      footer={
        <>
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose} disabled={busy} data-autofocus>
            {t('common.cancel')}
          </Button>
          <Button variant="danger" icon="trash" loading={busy} disabled={busy} onClick={() => void remove()}>
            {t('iptv.source.deleteConfirm')}
          </Button>
        </>
      }
    >
      <p className="t-base" style={{ color: 'var(--ink-2)' }}>
        {s ? t('iptv.source.deleteBody', { name: s.name, count: s.channelCount }) : ''}
      </p>
    </Sheet>
  );
};

/* ---------- Page ---------- */

export const IptvView: React.FC = () => {
  const t = useT();
  const { showToast, isDesktop } = useApp();
  const menu = useContextMenu();
  const { data, loading } = useIptv();
  const now = useClock();
  const [sheet, setSheet] = useState<{ open: boolean; source: IptvSource | null }>(() => {
    const p = previewQ?.get('iptvSheet');
    return { open: Boolean(p), source: p && p !== 'new' ? (data?.sources.find((s) => s.id === p) ?? null) : null };
  });
  const [stored, setListState] = useState<IptvListKey>(() => previewQ?.get('iptvList')?.replace('|', '\u0000') ?? localStorage.getItem(LIST_KEY) ?? '');
  // A list of a playlist that is gone falls back to all channels.
  const list = stored.startsWith('grp:') && data && !data.sources.some((s) => stored.startsWith(`grp:${s.id}\u0000`)) ? '' : stored;
  const [view, setViewState] = useState<ViewMode>(() => ((previewQ?.get('iptvView') ?? localStorage.getItem(VIEW_KEY)) === 'list' ? 'list' : 'grid'));
  const [q, setQ] = useState('');
  const [removing, setRemoving] = useState<IptvSource | null>(null);
  const setList = (k: IptvListKey) => {
    setListState(k);
    setQ('');
    localStorage.setItem(LIST_KEY, k);
  };
  const setView = (v: ViewMode) => {
    setViewState(v);
    localStorage.setItem(VIEW_KEY, v);
  };

  const favs = useMemo(() => new Set(data?.favorites ?? []), [data?.favorites]);
  const query = q.trim().toLowerCase();
  const shown = useMemo(() => {
    if (!data) return [];
    if (query) return data.channels.filter((c) => c.name.toLowerCase().includes(query) || (c.group ?? '').toLowerCase().includes(query) || (c.now?.title ?? '').toLowerCase().includes(query) || String(c.number) === query);
    return channelsOf(data, list);
  }, [data, list, query]);

  // Browser preview: ?iptvSheet=<sourceId> edits it, ?iptvDelete=<sourceId> asks to delete it.
  const previewed = useRef(false);
  useEffect(() => {
    if (!previewQ || !data || previewed.current) return;
    previewed.current = true;
    const ed = data.sources.find((s) => s.id === previewQ.get('iptvSheet'));
    if (ed) setSheet({ open: true, source: ed });
    const del = data.sources.find((s) => s.id === previewQ.get('iptvDelete'));
    if (del) setRemoving(del);
  }, [data]);

  // The page fills the main area and never scrolls itself: the rail and the
  // channel pane scroll on their own, both running up under the floating
  // bars. Its bar goes into the top chrome's slot (as a folder's toolbar
  // does), lined up with the page.
  const [root, setRoot] = useState<HTMLDivElement | null>(null);
  const [pane, setPane] = useState<HTMLElement | null>(null);
  const [barSlot, setBarSlot] = useState<HTMLElement | null>(null);
  // Before the first paint: the panes' top padding follows the bar's height.
  useLayoutEffect(() => setBarSlot(document.getElementById('chrome-sub')), []);
  const [frame, setFrame] = useState<{ left: number; width: number; height: number } | null>(null);
  useLayoutEffect(() => {
    const main = document.querySelector('main');
    const sc = document.querySelector<HTMLElement>('[data-main-scroll]');
    if (!root || !main || !sc) return;
    const measure = () => {
      const m = main.getBoundingClientRect();
      const r = root.getBoundingClientRect();
      const n = { left: r.left - m.left, width: r.width, height: sc.clientHeight };
      setFrame((f) => (f && Math.abs(f.left - n.left) < 0.5 && Math.abs(f.width - n.width) < 0.5 && f.height === n.height ? f : n));
    };
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(sc);
    ro.observe(root);
    return () => ro.disconnect();
  }, [root]);
  const barOn = Boolean(root && barSlot);
  useLayoutEffect(() => {
    const main = document.querySelector<HTMLElement>('main');
    if (!barOn || !main) return;
    main.style.setProperty('--chrome-extra', `${BAR_H}px`);
    return () => {
      main.style.removeProperty('--chrome-extra');
    };
  }, [barOn]);

  // A new list starts at its top (the rail stays put).
  const firstList = useRef(true);
  useLayoutEffect(() => {
    if (firstList.current) {
      firstList.current = false;
      return;
    }
    if (pane && pane.scrollTop > 0) pane.scrollTop = 0;
  }, [list, query, view]);

  if (!data) {
    return loading ? (
      <div className="flex min-h-[50vh] items-center justify-center">
        <span className="spinner" style={{ width: 20, height: 20 }} />
      </div>
    ) : null;
  }

  const openAdd = () => setSheet({ open: true, source: null });
  // The sheets sit at the same place of the tree whatever the page shows:
  // adding the first playlist turns the empty page into the channel page
  // while the sheet is still open (it must not be remounted and reopen).
  const sheets = (
    <>
      <SourceSheet
        open={sheet.open}
        source={sheet.source}
        onClose={() => setSheet((s) => ({ ...s, open: false }))}
        onDelete={(s) => {
          setSheet((x) => ({ ...x, open: false }));
          setRemoving(s);
        }}
      />
      <DeleteSheet
        source={removing}
        onClose={() => setRemoving(null)}
        onDeleted={(s) => {
          if (list.startsWith(groupKey(s.id, ''))) setList('');
        }}
      />
    </>
  );

  if (data.sources.length === 0 || previewQ?.get('iptvEmpty')) {
    return (
      <>
        <EmptyState icon="tv" title={t('iptv.emptyTitle')} description={t('iptv.emptyDesc')}>
          <Button variant="primary" glyph="plus" onClick={openAdd}>
            {t('iptv.addPlaylist')}
          </Button>
        </EmptyState>
        {sheets}
      </>
    );
  }

  const play = (c: IptvChannel) => {
    // Channel up/down in the player steps through the list it was picked in.
    const ctx = query ? '' : list;
    if (!isDesktop) {
      showToast(`${c.number}  ${c.name}`);
      return;
    }
    void iptvApi.play(c.id, ctx).catch((e) => showToast(errorMessage(e)));
  };
  const channelMenu = (e: React.MouseEvent, c: IptvChannel) =>
    menu.open(e, () => {
      const fav = favs.has(c.id);
      const src = data.sources.find((s) => s.id === c.sourceId);
      return [
        { label: t('iptv.menu.play'), icon: 'play', onSelect: () => play(c) },
        {
          label: fav ? t('iptv.menu.unfavorite') : t('iptv.menu.favorite'),
          icon: fav ? 'heart-minus' : 'heart-plus',
          onSelect: () => {
            void setIptvFavorite(c.id, !fav)
              .then(() => showToast(fav ? t('iptv.toast.favRemoved', { name: c.name }) : t('iptv.toast.favAdded', { name: c.name })))
              .catch((err) => showToast(errorMessage(err)));
          },
        },
        { label: t('iptv.menu.copyUrl'), icon: 'link', onSelect: () => void copyText(c.url).then(() => showToast(t('iptv.toast.urlCopied'))) },
        { type: 'sep' },
        ...(src ? [{ label: t('iptv.menu.editSource'), icon: 'pencil' as IconName, onSelect: () => setSheet({ open: true, source: src }) }] : []),
      ];
    });

  const anyBusy = data.busy.length > 0;
  const refreshAll = () => {
    if (!isDesktop) return;
    void iptvApi
      .refresh('')
      .then(() => showToast(t('iptv.toast.refreshed')))
      .catch((e) => showToast(errorMessage(e)));
  };

  const title = query ? t('iptv.searchResults') : listTitle(list, t);
  const showGroup = !list.startsWith('grp:') || Boolean(query);
  const latest = Math.max(0, ...data.sources.map((s) => s.updatedAt ?? 0));
  const listKey = `${list}|${query}`;

  let body: React.ReactNode;
  if (shown.length === 0) {
    body = (
      <div className="anim-fade flex h-full items-center justify-center pb-12">
        {query ? (
          <div className="t-base text-center" style={{ color: 'var(--ink-3)' }}>
            {t('iptv.noResults', { q: q.trim() })}
          </div>
        ) : list === 'fav:' ? (
          <EmptyState icon="heart" title={t('iptv.noFavorites')} description={t('iptv.noFavoritesDesc')} />
        ) : (
          <div className="t-base text-center" style={{ color: 'var(--ink-3)' }}>
            {list === 'recent:' ? t('iptv.noRecent') : t('iptv.channelsCount', { count: 0 })}
          </div>
        )}
      </div>
    );
  } else if (view === 'grid') {
    body = (
      <div className="pb-12">
        <VirtualChannels items={shown} view="grid" listKey={listKey} scroller={pane} render={(c) => <ChannelCard key={c.id} c={c} fav={favs.has(c.id)} now={now} onPlay={play} onMenu={channelMenu} />} />
      </div>
    );
  } else {
    body = (
      <div className="pb-12">
        <div className="card p-1.5">
          <VirtualChannels items={shown} view="list" listKey={listKey} scroller={pane} render={(c) => <ChannelRow key={c.id} c={c} fav={favs.has(c.id)} now={now} onPlay={play} onMenu={channelMenu} showGroup={showGroup} />} />
        </div>
      </div>
    );
  }

  // One fixed-height line whatever the list's name and size: switching lists never moves anything.
  const bar = (
    <div className="anim-fade flex items-center gap-3 px-6 pt-1 pb-3" style={{ height: BAR_H, marginLeft: frame?.left, width: frame?.width }}>
      <div className="mr-auto min-w-0 flex-1">
        <h2 className="t-lg truncate font-semibold" title={title}>
          {title}
        </h2>
        <div className="t-xs t-num mt-0.5 flex items-center gap-3 overflow-hidden whitespace-nowrap" style={{ color: 'var(--ink-3)' }}>
          <span>{t('iptv.channelsCount', { count: shown.length })}</span>
          {latest > 0 && !anyBusy && <span>{t('iptv.updatedAt', { time: relativeTime(latest) })}</span>}
          {anyBusy && (
            <span className="flex items-center gap-1.5">
              <span className="spinner" style={{ width: 10, height: 10 }} />
              {t('iptv.refreshing')}
            </span>
          )}
        </div>
      </div>
      <label className="field h-9 w-[min(260px,30vw)] shrink-0 !rounded-full">
        <span style={{ color: 'var(--ink-3)' }}>
          <Glyph name="search" size={14} />
        </span>
        <input value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={(e) => e.key === 'Escape' && setQ('')} placeholder={t('iptv.searchPlaceholder')} />
        {q && (
          <button type="button" aria-label={t('common.clear')} onClick={() => setQ('')} className="flex h-5 w-5 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
            <Glyph name="x" size={10} strokeWidth={2} />
          </button>
        )}
      </label>
      <Segmented<ViewMode>
        value={view}
        onChange={setView}
        options={[
          { value: 'grid', label: t('iptv.viewGrid'), icon: 'grid' },
          { value: 'list', label: t('iptv.viewList'), icon: 'list-view' },
        ]}
      />
      <IconButton icon="rotate-cw" label={t('iptv.refreshAll')} tipSide="bottom" onClick={refreshAll} disabled={anyBusy} />
      <IconButton icon="circle-plus" label={t('iptv.addPlaylist')} tipSide="bottom" onClick={openAdd} />
    </div>
  );

  return (
    <>
      {/* From the main area's top edge (under the bars) to its bottom: exactly its height, so it never scrolls. */}
      <div ref={setRoot} className="iptv-page flex" style={{ height: frame?.height ?? 'calc(100vh - 16px)', marginTop: -58 }}>
        <Rail data={data} value={list} onChange={setList} onAdd={openAdd} onEditSource={(s) => setSheet({ open: true, source: s })} onRemoveSource={setRemoving} />
        {/* Side padding gives the cards' shadows and hover lift room inside the pane's clip. */}
        <section ref={setPane} className="iptv-pane scroll-area ml-1 min-w-0 flex-1 pl-3.5">
          {body}
        </section>
      </div>
      {barSlot && frame && createPortal(bar, barSlot)}
      {sheets}
    </>
  );
};

function listTitle(key: IptvListKey, t: ReturnType<typeof useT>): string {
  if (key === 'fav:') return t('iptv.favorites');
  if (key === 'recent:') return t('iptv.recent');
  if (key.startsWith('grp:')) {
    const [, grp] = key.slice(4).split('\u0000');
    return groupLabel(grp ?? '');
  }
  return t('iptv.allChannels');
}
