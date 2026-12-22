import { useCallback, useEffect, useRef, useState } from 'react';
import { desktopBridge } from '../../lib/bridge';
import type { TipRect, TipState } from '../ui/Tooltip';

/**
 * The windowed player's popup layer.
 *
 * The picture is a native surface no page content can draw over, so what
 * floats over it (tooltips of the bars, the scrub preview, the speed /
 * subtitle / audio cards) is drawn by the overlay window, laid over the
 * picture on demand. The two pages talk over a BroadcastChannel; positions
 * travel in the player page's coordinates with `origin`, the picture's
 * top-left corner, which the overlay subtracts.
 */

/* ---------- The video statistics panel: one switch for both windows ---------- */

const STATS_KEY = 'myplayergo.stats-open';
const STATS_EVENT = 'myplayergo-stats';

export function statsOpen(): boolean {
  try {
    return localStorage.getItem(STATS_KEY) === '1';
  } catch {
    return false;
  }
}

/** Opens or closes the statistics panel in every player window (they share
 * the page storage: other windows hear it through the storage event). */
export function setStatsOpen(on: boolean) {
  try {
    localStorage.setItem(STATS_KEY, on ? '1' : '0');
  } catch {
    /* storage unavailable */
  }
  window.dispatchEvent(new Event(STATS_EVENT));
}

export function useStatsOpen(): boolean {
  const [on, setOn] = useState(statsOpen);
  useEffect(() => {
    const sync = () => setOn(statsOpen());
    const onStorage = (e: StorageEvent) => {
      if (e.key === STATS_KEY) sync();
    };
    window.addEventListener(STATS_EVENT, sync);
    window.addEventListener('storage', onStorage);
    return () => {
      window.removeEventListener(STATS_EVENT, sync);
      window.removeEventListener('storage', onStorage);
    };
  }, []);
  return on;
}

export type CardKind = 'speed' | 'subtitle' | 'audio' | 'picture' | 'aspect' | 'chapters' | 'info' | 'enhance' | 'channels' | 'danmaku';

/** The spinner over the picture while it loads or waits for data. */
export interface BusyState {
  on: boolean;
  label: string;
}

export interface ScrubPreview {
  /** Pointer x and the rail's top edge, in the sender's coordinates. */
  x: number;
  railTop: number;
  time: number;
  chapter: string;
  duration: number;
  /** With previews on, the bubble keeps room for a frame (aspect w/h). */
  previews?: boolean;
  aspect?: number;
  /** The frame (data URL); the last one stays until the next arrives. */
  thumb?: string;
}

export interface CardRequest {
  kind: CardKind;
  anchor: TipRect;
}

export interface Origin {
  x: number;
  y: number;
}

export type PopupMessage =
  | { type: 'tip'; tip: TipState; origin: Origin }
  | { type: 'scrub'; scrub: ScrubPreview | null; origin: Origin }
  | { type: 'card'; card: CardRequest | null; origin: Origin }
  | { type: 'busy'; busy: BusyState }
  | { type: 'stats'; on: boolean }
  /** The HDR format mark is showing: keep the layer up while it plays. */
  | { type: 'splash'; on: boolean }
  /** 生成观影票根 shows near the film's end: keep the layer up (passive;
   * the prompt itself takes the mouse through a hot rect). */
  | { type: 'ticket'; on: boolean }
  /** 跳过片头/片尾 shows: keep the layer up (passive; the pill takes the
   * mouse through a hot rect). */
  | { type: 'skip'; on: boolean }
  /** 弹幕 show: keep the layer up (passive). */
  | { type: 'danmaku'; on: boolean }
  | { type: 'card-closed' }
  /** Where the statistics panel and its close button are, in the layer's
   * coordinates: a click the layer let through reaches the player page,
   * which then closes the panel itself. */
  | { type: 'stats-rect'; panel: TipRect | null; close: TipRect | null }
  /** A key pressed while the popup layer had the keyboard: the player page handles it. */
  | { type: 'key'; key: string; code: string; shiftKey: boolean; ctrlKey: boolean; altKey: boolean; metaKey: boolean };

const CHANNEL = 'myplayergo-popup';

export function popupChannel(): BroadcastChannel | null {
  return typeof BroadcastChannel === 'undefined' ? null : new BroadcastChannel(CHANNEL);
}

/** The page's size, re-rendering on resize: the popup layer is resized to
 * the picture after it has already drawn what it was sent. */
export function useViewport(): { w: number; h: number } {
  const [v, setV] = useState(() => ({ w: window.innerWidth, h: window.innerHeight }));
  useEffect(() => {
    const on = () => setV({ w: window.innerWidth, h: window.innerHeight });
    window.addEventListener('resize', on);
    return () => window.removeEventListener('resize', on);
  }, []);
  return v;
}

export function offsetRect(r: TipRect, o: Origin): TipRect {
  return { left: r.left - o.x, right: r.right - o.x, top: r.top - o.y, bottom: r.bottom - o.y, width: r.width, height: r.height };
}

/**
 * The player page's side: send what should float, and show or hide the
 * overlay window to match (interactive while a card is open, mouse
 * pass-through otherwise). Hiding waits a moment so exit animations play
 * and quick hops between tooltips don't flash the window.
 */
export function usePopupSender(enabled: boolean, origin: () => Origin, onMessage: (m: PopupMessage) => void) {
  const ch = useRef<BroadcastChannel | null>(null);
  const need = useRef({ tip: false, scrub: false, card: false, busy: false, stats: false, splash: false, ticket: false, skip: false, danmaku: false });
  const mode = useRef<'off' | 'passive' | 'interactive'>('off');
  const offTimer = useRef(0);
  const onMsg = useRef(onMessage);
  onMsg.current = onMessage;

  useEffect(() => {
    if (!enabled) return;
    const c = popupChannel();
    ch.current = c;
    if (c) c.onmessage = (e: MessageEvent<PopupMessage>) => onMsg.current(e.data);
    return () => {
      c?.close();
      ch.current = null;
      window.clearTimeout(offTimer.current);
      if (mode.current !== 'off') void desktopBridge.playerPopupLayer('off').catch(() => {});
      mode.current = 'off';
    };
  }, [enabled]);

  const sync = useCallback(() => {
    const n = need.current;
    const want = n.card ? 'interactive' : n.tip || n.scrub || n.busy || n.stats || n.splash || n.ticket || n.skip || n.danmaku ? 'passive' : 'off';
    window.clearTimeout(offTimer.current);
    if (want === 'off') {
      if (mode.current === 'off') return;
      offTimer.current = window.setTimeout(() => {
        mode.current = 'off';
        void desktopBridge.playerPopupLayer('off').catch(() => {});
      }, 320);
      return;
    }
    if (want !== mode.current) {
      mode.current = want;
      void desktopBridge.playerPopupLayer(want).catch(() => {});
    }
  }, []);

  const post = useCallback(
    (m: PopupMessage) => {
      if (!enabled || !ch.current) return;
      ch.current.postMessage(m);
      if (m.type === 'tip') need.current.tip = m.tip.open;
      else if (m.type === 'scrub') need.current.scrub = Boolean(m.scrub);
      else if (m.type === 'card') need.current.card = Boolean(m.card);
      else if (m.type === 'busy') need.current.busy = m.busy.on;
      else if (m.type === 'stats') need.current.stats = m.on;
      else if (m.type === 'splash') need.current.splash = m.on;
      else if (m.type === 'ticket') need.current.ticket = m.on;
      else if (m.type === 'skip') need.current.skip = m.on;
      else if (m.type === 'danmaku') need.current.danmaku = m.on;
      sync();
    },
    [enabled, sync],
  );

  return {
    tip: useCallback((tip: TipState) => post({ type: 'tip', tip, origin: origin() }), [post, origin]),
    scrub: useCallback((scrub: ScrubPreview | null) => post({ type: 'scrub', scrub, origin: origin() }), [post, origin]),
    card: useCallback((card: CardRequest | null) => post({ type: 'card', card, origin: origin() }), [post, origin]),
    busy: useCallback((busy: BusyState) => post({ type: 'busy', busy }), [post]),
    stats: useCallback((on: boolean) => post({ type: 'stats', on }), [post]),
    splash: useCallback((on: boolean) => post({ type: 'splash', on }), [post]),
    ticket: useCallback((on: boolean) => post({ type: 'ticket', on }), [post]),
    skip: useCallback((on: boolean) => post({ type: 'skip', on }), [post]),
    danmaku: useCallback((on: boolean) => post({ type: 'danmaku', on }), [post]),
  };
}

/** What the HDR format mark shows: the film's format once its first frame
 * is up, for the first seconds of it; nothing while it loads or while a disc
 * sits in its menu. When a film started is shared by the player windows
 * (page storage), so one that opens later, such as the full screen page,
 * doesn't show the mark again. */
export function splashFormat(s: { loading: boolean; running: boolean; discMenuMode?: boolean; hdrFormat: string; path: string; targetHdr?: boolean }, enabled = true): string {
  const KEY = 'myplayergo.splash-at';
  // Off in the settings, or an HDR film shown on an SDR output: no mark.
  if (!enabled || (!s.loading && s.running && s.targetHdr === false)) return '';
  if (s.loading || !s.running || s.discMenuMode || !s.path) {
    // Opening (again): the film's next first frame starts the clock anew.
    if (s.loading) {
      try {
        if ((JSON.parse(localStorage.getItem(KEY) || 'null') as { path: string } | null)?.path === s.path) localStorage.removeItem(KEY);
      } catch {
        /* storage unavailable */
      }
    }
    return '';
  }
  let at = 0;
  try {
    const rec = JSON.parse(localStorage.getItem(KEY) || 'null') as { path: string; t: number } | null;
    if (rec && rec.path === s.path) at = rec.t;
    else localStorage.setItem(KEY, JSON.stringify({ path: s.path, t: (at = Date.now()) }));
  } catch {
    return '';
  }
  return Date.now() - at > 12000 ? '' : s.hdrFormat;
}
