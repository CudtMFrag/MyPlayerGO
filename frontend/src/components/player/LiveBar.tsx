import React, { useEffect, useRef, useState } from 'react';
import { t, useT } from '../../i18n';
import { errorMessage } from '../../lib/bridge';
import { clockTime, iptvApi, iptvLiveRetry, KEEP_CONTEXT, minutesLeft, progOf, useIptvLive, useMockLive, type IptvChannel } from '../../lib/iptv';
import { ChannelLogo } from '../iptv/ChannelLogo';
import type { IconName } from '../icons/Icon';
import { Glyph, Icon } from '../icons/Icon';
import type { PlayerController } from './usePlayer';
import '../../styles/iptv.css';

/**
 * 电视直播 in the player: a live channel has no timeline, so the scrubber's
 * place shows the 直播 mark and the programme on now with its progress;
 * channels switch with PgUp / PgDn, the bar's buttons, typed numbers, or
 * the channel card.
 */

type Flash = (text: string, icon?: IconName, big?: boolean) => void;

/** The playing channel with what is on: asked again when the programme ends. */
function useChannel(ctl: PlayerController): IptvChannel | null {
  const id = ctl.snap.channelId ?? '';
  const mock = useMockLive();
  const [ch, setCh] = useState<IptvChannel | null>(null);
  const [tick, setTick] = useState(0);
  useEffect(() => {
    if (!id) {
      setCh(null);
      return;
    }
    if (ctl.kind === 'sim') {
      setCh(mock.channels.find((c) => c.id === id) ?? null);
      return;
    }
    let alive = true;
    void iptvApi
      .channelInfo(id)
      .then((c) => alive && setCh(c))
      .catch(() => alive && setCh(null));
    return () => {
      alive = false;
    };
  }, [id, ctl.kind, mock, tick]);
  // Ask again just after the programme on now ends (else every 5 min).
  useEffect(() => {
    const end = ch?.now?.stop ?? 0;
    const wait = end > Date.now() ? Math.min(end - Date.now() + 2000, 30 * 60e3) : 5 * 60e3;
    const tm = window.setTimeout(() => setTick((n) => n + 1), wait);
    return () => window.clearTimeout(tm);
  }, [ch]);
  return ch;
}

/** Re-renders every 30 s (the programme bar), never per frame. */
function useMinute(): number {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = window.setInterval(() => setNow(Date.now()), 30000);
    return () => window.clearInterval(id);
  }, []);
  return now;
}

export const LiveBar: React.FC<{ ctl: PlayerController }> = ({ ctl }) => {
  const tr = useT();
  const ch = useChannel(ctl);
  const now = useMinute();
  const p = ch?.now;
  // A dropped stream is reopened by the backend (internal/service/iptv.go).
  const lv = useIptvLive(ctl.snap.channelId ?? '', ctl.kind === 'sim');
  const [retrying, setRetrying] = useState(false);
  useEffect(() => {
    if (lv?.state !== 'failed') setRetrying(false);
  }, [lv?.state]);
  const off = lv?.state === 'reconnecting' || lv?.state === 'failed';
  return (
    <div className="absolute inset-0 flex min-w-0 items-center gap-3 pr-4 pl-4">
      <span className="flex shrink-0 items-center gap-2">
        <span className="iptv-live-dot" data-off={off || undefined} />
        <span className="text-[11px] font-bold tracking-[0.08em] text-white">{tr('iptv.player.live')}</span>
      </span>
      {ch && <span className="t-num shrink-0 text-[12px] font-semibold text-white/50">{ch.number}</span>}
      {lv?.state === 'reconnecting' ? (
        <span className="anim-fade flex min-w-0 flex-1 items-center gap-2.5" role="status">
          <span className="spinner shrink-0 text-white/80" style={{ width: 13, height: 13, borderWidth: 1.75 }} />
          <span className="t-xs shrink-0 font-semibold text-white/90">{tr('iptv.player.reconnecting')}</span>
          {lv.attempt > 1 && <span className="t-xs t-num min-w-0 truncate text-white/45">{tr('iptv.player.attempt', { n: lv.attempt, max: lv.max })}</span>}
        </span>
      ) : lv?.state === 'failed' ? (
        <span className="anim-fade flex min-w-0 flex-1 items-center gap-2.5" role="alert">
          <span className="flex shrink-0" style={{ color: '#ff6b70' }}>
            <Icon name="circle-alert" size={14} still />
          </span>
          <span className="t-xs min-w-0 truncate font-semibold text-white/90">{tr('iptv.player.signalLost')}</span>
          <button
            type="button"
            disabled={retrying}
            onClick={() => {
              if (ctl.kind === 'sim') return;
              setRetrying(true);
              void iptvLiveRetry().catch(() => setRetrying(false));
            }}
            className="ease-ui t-xs flex h-7 shrink-0 items-center gap-1.5 rounded-full px-3 font-semibold text-white hover:bg-white/20 disabled:opacity-50"
            style={{ background: 'rgba(255,255,255,0.12)' }}
          >
            <Icon name="rotate-cw" size={12} still />
            {tr('iptv.player.retry')}
          </button>
          <span className="flex-1" />
        </span>
      ) : p ? (
        <>
          <span className="t-xs min-w-0 max-w-[38%] shrink truncate font-semibold text-white/90" title={p.desc ? `${p.title}\n${p.desc}` : p.title}>
            {p.title}
          </span>
          <span className="t-num shrink-0 text-[12px] text-white/55">{clockTime(p.start)}</span>
          <div className="iptv-bar min-w-[60px] flex-1">
            <span style={{ width: `${progOf(p, now) * 100}%` }} />
          </div>
          <span className="t-num shrink-0 text-[12px] text-white/55">{clockTime(p.stop)}</span>
          <span className="t-num hidden shrink-0 text-[12px] text-white/40 md:inline">{tr('iptv.minutesLeft', { min: minutesLeft(p, now) })}</span>
          {ch?.next && (
            <span className="t-xs hidden min-w-0 max-w-[26%] items-center gap-1.5 text-white/45 lg:flex" title={ch.next.title}>
              <span className="shrink-0 font-medium text-white/65">{tr('iptv.player.upNext')}</span>
              <span className="t-num shrink-0">{clockTime(ch.next.start)}</span>
              <span className="truncate">{ch.next.title}</span>
            </span>
          )}
        </>
      ) : (
        <>
          <span className="t-xs min-w-0 truncate text-white/45">{ch ? tr('iptv.noGuide') : ''}</span>
          <span className="flex-1" />
        </>
      )}
    </div>
  );
};

/* ---------- Switching ---------- */

let switching = false;

/** The next (1) or previous (-1) channel of the list it was picked in. */
export function switchChannel(ctl: PlayerController, dir: 1 | -1, flash: Flash) {
  const icon: IconName = dir > 0 ? 'skip-forward' : 'skip-back';
  if (ctl.kind === 'sim') {
    flash(dir > 0 ? t('iptv.player.nextChannel') : t('iptv.player.prevChannel'), icon);
    return;
  }
  if (switching) return;
  switching = true;
  void iptvApi
    .playAdjacent(dir)
    .then((c) => flash(`${c.number}  ${c.name}`, icon))
    .catch((e) => flash(errorMessage(e), 'circle-alert'))
    .finally(() => {
      switching = false;
    });
}

const typed = { buf: '', timer: 0 };

/**
 * The keys of a live channel; true when handled. PgUp / PgDn (and the
 * remote's channel keys) switch, digits type a channel number, and the
 * seek keys do nothing (no timeline).
 */
export function handleLiveKey(e: KeyboardEvent, ctl: PlayerController, flash: Flash): boolean {
  const k = e.key;
  if (e.ctrlKey || e.altKey || e.metaKey) return false;
  if (k === 'PageUp' || k === 'ChannelDown') {
    switchChannel(ctl, -1, flash);
    return true;
  }
  if (k === 'PageDown' || k === 'ChannelUp') {
    switchChannel(ctl, 1, flash);
    return true;
  }
  if (/^[0-9]$/.test(k)) {
    typed.buf = (typed.buf + k).slice(-4);
    flash(t('iptv.player.channelNumber', { n: typed.buf }), 'tv');
    window.clearTimeout(typed.timer);
    typed.timer = window.setTimeout(() => {
      const n = Number(typed.buf);
      typed.buf = '';
      if (!n || ctl.kind === 'sim') return;
      void iptvApi
        .playNumber(n)
        .then((c) => flash(`${c.number}  ${c.name}`, 'tv'))
        .catch((err) => flash(errorMessage(err), 'circle-alert'));
    }, 1300);
    return true;
  }
  return ['ArrowLeft', 'ArrowRight', 'j', 'J', 'l', 'L', 'Home', 'End'].includes(k);
}

/* ---------- The channel card ---------- */

/** The channels of the list being watched; a click switches. */
export const ChannelsCard: React.FC<{ ctl: PlayerController; maxH: number }> = ({ ctl, maxH }) => {
  const tr = useT();
  const mock = useMockLive();
  const [list, setList] = useState<IptvChannel[] | null>(null);
  const [q, setQ] = useState('');
  const now = useMinute();
  const cur = ctl.snap.channelId ?? '';
  const listRef = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    if (ctl.kind === 'sim') {
      setList(mock.channels);
      return;
    }
    let alive = true;
    void iptvApi
      .contextChannels()
      .then((l) => alive && setList(l))
      .catch(() => alive && setList([]));
    return () => {
      alive = false;
    };
  }, [ctl.kind, mock]);
  // Open at the playing channel.
  useEffect(() => {
    if (!list) return;
    listRef.current?.querySelector<HTMLElement>('[data-on="true"]')?.scrollIntoView({ block: 'center' });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [list]);

  const query = q.trim().toLowerCase();
  const shown = (list ?? []).filter((c) => !query || c.name.toLowerCase().includes(query) || String(c.number) === query || (c.now?.title ?? '').toLowerCase().includes(query));
  const play = (c: IptvChannel) => {
    if (ctl.kind === 'sim' || c.id === cur) return;
    void iptvApi.play(c.id, KEEP_CONTEXT).catch(() => {});
  };

  return (
    <div className="flex flex-col" style={{ maxHeight: maxH }}>
      <div className="flex h-12 shrink-0 items-center gap-3 pr-3 pl-4">
        <span className="t-base shrink-0 font-semibold text-white">{tr('iptv.player.channels')}</span>
        <label className="flex h-8 min-w-0 flex-1 items-center gap-2 rounded-full px-3" style={{ background: 'rgba(255,255,255,0.07)' }}>
          <span className="text-white/45">
            <Glyph name="search" size={13} />
          </span>
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={tr('iptv.searchPlaceholder')} className="t-xs min-w-0 flex-1 bg-transparent text-white outline-none placeholder:text-white/35" />
        </label>
      </div>
      <div ref={listRef} className="scroll-area min-h-0 flex-1 space-y-0.5 px-1.5 pb-1.5" style={{ scrollbarGutter: 'auto' }}>
        {list === null && (
          <div className="flex justify-center py-6">
            <span className="busy-ring" />
          </div>
        )}
        {shown.slice(0, 400).map((c) => {
          const on = c.id === cur;
          return (
            <button key={c.id} type="button" className="card-row !gap-3 !py-[7px]" data-on={on} onClick={() => play(c)}>
              <span className="t-num w-7 shrink-0 text-right text-[11px] font-semibold text-white/45">{c.number}</span>
              <span className="relative h-[30px] w-[48px] shrink-0 overflow-hidden rounded-[7px]">
                <ChannelLogo channel={c} dark className="absolute inset-0" pad="4px 7px" textSize={10} />
              </span>
              <span className="min-w-0 flex-1">
                <span className="t-xs block truncate font-semibold text-white">{c.name}</span>
                {c.now ? (
                  <span className="mt-1 flex items-center gap-2">
                    <span className="t-xs min-w-0 flex-1 truncate text-white/50">{c.now.title}</span>
                    <span className="iptv-bar w-[44px] shrink-0">
                      <span style={{ width: `${progOf(c.now, now) * 100}%` }} />
                    </span>
                  </span>
                ) : (
                  <span className="t-xs mt-0.5 block truncate text-white/30">{tr('iptv.noGuide')}</span>
                )}
              </span>
            </button>
          );
        })}
        {list !== null && shown.length === 0 && query && <div className="t-xs px-3 py-4 text-white/45">{tr('iptv.noResults', { q: q.trim() })}</div>}
      </div>
    </div>
  );
};
