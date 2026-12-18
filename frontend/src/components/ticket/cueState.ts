import { useEffect, useReducer } from 'react';
import { desktopBridge, isMyGoDesktop } from '../../lib/bridge';
import { buildDraft, call, ensureTicketsLoaded, existingFor, saveTicket, type Draft, type TicketPrompt } from './ticketModel';
import { dominantColor, fallbackColor, loadImage } from './ticketPaint';
import type { MpvLiveSnapshot } from '../../types/app';

/*
 * The pass offered in the player as a film reaches its end (its last 5 %,
 * or its end credits), so it can be made without closing the player.
 *
 * The player page (always open while a film plays) decides when, asks Go
 * whether this sitting deserves a pass, builds the draft and saves it. What
 * shows over the picture is drawn by the overlay window: the popup layer
 * while windowed, the full-screen controls otherwise. The pages share the
 * state through page storage (as the HDR mark does), so the prompt comes
 * once per viewing whichever window draws it; a click on the overlay asks
 * the player page to make the pass over a BroadcastChannel.
 */

/** 'wait': not yet (too little of it played so far); asked again later. */
export type CuePhase = 'asking' | 'wait' | 'offer' | 'making' | 'made' | 'failed' | 'gone';

export interface CueRec {
  /** mpv's path of the viewing. */
  path: string;
  /** Which viewing of it (the player page's own mark: a new page, file or
   * opening is a new viewing). */
  view?: number;
  phase: CuePhase;
  /** When the phase began (ms). */
  at: number;
  /** The pointer is over the prompt: it stays. */
  hover?: boolean;
  title?: string;
  /** A small poster (data URL). */
  thumb?: string;
  /** A library window exists to show the pass in. */
  canReveal?: boolean;
  /** The pass made. */
  id?: string;
}

const KEY = 'myplayergo.ticket-cue';
const LOCAL_EVENT = 'myplayergo-ticket-cue';
const CHANNEL = 'myplayergo-ticket-cue';

/** How long each phase shows (the pointer over it keeps it). */
const SHOW_MS: Partial<Record<CuePhase, number>> = { offer: 10000, made: 6000, failed: 4000, making: 20000 };
/** A viewing that hasn't played enough yet (seeked into the end early) is
 * asked about again this often while near the end: watching on counts. */
const RETRY_MS = 15000;

export function readCue(): CueRec | null {
  try {
    return JSON.parse(localStorage.getItem(KEY) || 'null') as CueRec | null;
  } catch {
    return null;
  }
}

function writeCue(rec: CueRec | null) {
  try {
    if (rec) localStorage.setItem(KEY, JSON.stringify(rec));
    else localStorage.removeItem(KEY);
  } catch {
    /* storage unavailable */
  }
  window.dispatchEvent(new Event(LOCAL_EVENT));
}

function patchCue(path: string, patch: Partial<CueRec>) {
  const rec = readCue();
  if (!rec || rec.path !== path) return;
  writeCue({ ...rec, ...patch });
}

/** Whether the prompt shows now, and until when (ms, 0: for good). */
export function cueVisible(rec: CueRec | null, path: string, now = Date.now()): { on: boolean; until: number } {
  if (!rec || rec.path !== path || !path) return { on: false, until: 0 };
  const ms = SHOW_MS[rec.phase];
  if (!ms) return { on: false, until: 0 };
  if (rec.hover && rec.phase !== 'making') return { on: true, until: 0 };
  const until = rec.at + ms;
  return { on: now < until, until };
}

/** The shared state, re-rendering when it changes here, in another
 * window, or when the prompt's time is up. */
export function useCue(path: string): { rec: CueRec | null; on: boolean } {
  const [, force] = useReducer((x: number) => x + 1, 0);
  useEffect(() => {
    const onStorage = (e: StorageEvent) => {
      if (e.key === KEY) force();
    };
    window.addEventListener(LOCAL_EVENT, force);
    window.addEventListener('storage', onStorage);
    return () => {
      window.removeEventListener(LOCAL_EVENT, force);
      window.removeEventListener('storage', onStorage);
    };
  }, []);
  const rec = readCue();
  const vis = cueVisible(rec, path);
  useEffect(() => {
    if (!vis.on || !vis.until) return;
    const t = window.setTimeout(force, Math.max(0, vis.until - Date.now()) + 30);
    return () => window.clearTimeout(t);
  }, [vis.on, vis.until]);
  return { rec, on: vis.on };
}

/* ---------- When: the end is near ---------- */

const CREDITS = /片尾|演职员|职员表|credits?|end ?roll|staff ?roll|ending|^ed$|^ed\b|エンディング|スタッフ/i;

/** The last 5 % of a film or an episode, or its end credits chapter; t is
 * the playhead (the pages keep it outside the state, which isn't sent
 * again while only the clock moves). */
export function nearEnd(s: MpvLiveSnapshot, t = s.timePos): boolean {
  if (!s.running || s.loading || s.audio || s.live || s.discMenuActive || !s.path) return false;
  const d = s.duration;
  if (!(d >= 600) || !(t > 0)) return false;
  if (t >= d * 0.95) return true;
  for (const ch of s.chapters ?? []) if (ch.time >= d * 0.7 && t >= ch.time && CREDITS.test((ch.title || '').trim())) return true;
  return false;
}

/* ---------- The player page: asks, holds the draft, makes the pass ---------- */

let held: { path: string; view: number; draft: Draft } | null = null;
/** The viewing this page plays. */
let seen = { path: '', view: 0 };
const loadedAt = Date.now();
let channel: BroadcastChannel | null = null;
let asking = '';

function cueChannel(): BroadcastChannel | null {
  if (typeof BroadcastChannel === 'undefined') return null;
  if (!channel) channel = new BroadcastChannel(CHANNEL);
  return channel;
}

/** A small JPEG of the poster for the prompt (page storage stays light). */
async function thumbOf(src: string): Promise<string> {
  const img = await loadImage(src);
  if (!img) return '';
  try {
    const c = document.createElement('canvas');
    c.width = 96;
    c.height = 144;
    const g = c.getContext('2d');
    if (!g) return '';
    const r = img.naturalWidth / img.naturalHeight;
    let sw = img.naturalWidth;
    let sh = img.naturalHeight;
    if (r > 96 / 144) sw = sh * (96 / 144);
    else sh = sw / (96 / 144);
    g.drawImage(img, (img.naturalWidth - sw) / 2, (img.naturalHeight - sh) * 0.3, sw, sh, 0, 0, 96, 144);
    return c.toDataURL('image/jpeg', 0.82);
  } catch {
    return '';
  }
}

/** The player page's part, a few times a second with the state and the
 * playhead: a new viewing clears the last one's prompt; near the end, Go
 * is asked once whether to offer. */
export function driveCue(s: MpvLiveSnapshot, t: number) {
  if (!s.path) return;
  if (s.path !== seen.path || s.loading) {
    // Another file, or this one opening (again): a new viewing. (The
    // prompt of the last one, even another window's or run's, no longer
    // counts; a quick opening between two ticks is caught by the path.)
    if (s.path !== seen.path || seen.view < Date.now() - 1000) seen = { path: s.path, view: Date.now() };
    if (held && held.path === s.path && held.view !== seen.view) held = null;
    if (s.loading) return;
  }
  // The browser preview: ?cue=1 (or ?cue=made) shows it at once.
  const preview = !isMyGoDesktop() && new URLSearchParams(window.location.search).get('cue');
  if (!nearEnd(s, t) && !(preview && s.path)) return;
  const rec = readCue();
  const retry = rec?.phase === 'wait' && Date.now() - rec.at > RETRY_MS;
  if (rec && rec.path === s.path && rec.view === seen.view && !retry && !(preview && rec.at < loadedAt)) return;
  if (asking === s.path) return;
  asking = s.path;
  const path = s.path;
  const view = seen.view;
  writeCue({ path, view, phase: 'asking', at: Date.now() });
  void ask(path, view)
    .catch(() => writeCue({ path, view, phase: 'gone', at: Date.now() }))
    .finally(() => {
      if (asking === path) asking = '';
    });
}

async function ask(path: string, view: number) {
  let prompt: TicketPrompt | undefined;
  let canReveal = false;
  if (isMyGoDesktop()) {
    const r = await call<{ ok: boolean; prompt?: TicketPrompt; canReveal: boolean; retry?: boolean }>('TicketCue');
    if (!r?.ok || !r.prompt) {
      writeCue({ path, view, phase: r?.retry ? 'wait' : 'gone', at: Date.now() });
      return;
    }
    prompt = r.prompt;
    canReveal = r.canReveal;
  } else {
    // The browser preview: the demo film.
    const { mockPrompt } = await import('./ticketMock');
    const m = mockPrompt();
    held = { path, view, draft: { ticket: m.ticket, poster: m.poster, posterSrc: m.poster, logo: m.logo ?? '', logoSrc: m.logo ?? '' } };
    const made = new URLSearchParams(window.location.search).get('cue') === 'made';
    writeCue({ path, view, phase: made ? 'made' : 'offer', at: Date.now(), title: m.ticket.title, thumb: await thumbOf(m.poster), canReveal: true, id: made ? 'mock-7' : undefined });
    return;
  }
  const st = await desktopBridge.getState();
  const media = await desktopBridge.getCachedLibrary().catch(() => []);
  const draft = await buildDraft(prompt, { servers: st.servers ?? [], media: media ?? [], gatewayBase: st.gatewayBase ?? '' });
  // This sitting already has a pass (made from the history, say): no offer.
  await ensureTicketsLoaded();
  if (existingFor(draft.ticket)) {
    writeCue({ path, view, phase: 'gone', at: Date.now() });
    return;
  }
  held = { path, view, draft };
  const cur = readCue();
  if (!cur || cur.path !== path || cur.view !== view || cur.phase !== 'asking') return;
  writeCue({ path, view, phase: 'offer', at: Date.now(), title: draft.ticket.title, thumb: await thumbOf(draft.poster), canReveal });
}

async function make(path: string) {
  const h = held;
  if (!h || h.path !== path) {
    patchCue(path, { phase: 'failed', at: Date.now(), hover: false });
    return;
  }
  try {
    const d = h.draft;
    const img = await loadImage(d.poster);
    const color = (img && dominantColor(img)) || fallbackColor(d.ticket.title);
    const saved = await saveTicket({ ...d.ticket, color, logo: d.logoSrc || d.logo || undefined }, d.posterSrc || d.poster);
    held = null;
    patchCue(path, { phase: 'made', at: Date.now(), id: saved.id, hover: false });
  } catch {
    patchCue(path, { phase: 'failed', at: Date.now(), hover: false });
  }
}

/** The player page listens for a click on the overlay's prompt (only its
 * own viewing's: extra players share the channel and may play the file too). */
export function useCueMaker(enabled: boolean) {
  useEffect(() => {
    if (!enabled) return;
    const ch = cueChannel();
    if (!ch) return;
    const on = (e: MessageEvent<{ type: string; path: string; view?: number }>) => {
      if (e.data?.type !== 'make' || !e.data.path || (e.data.view !== undefined && e.data.view !== seen.view)) return;
      void make(e.data.path);
    };
    ch.addEventListener('message', on);
    return () => ch.removeEventListener('message', on);
  }, [enabled]);
}

/* ---------- Any page: what the prompt's buttons do ---------- */

export function cueMake(path: string) {
  const rec = readCue();
  if (!rec || rec.path !== path || rec.phase !== 'offer') return;
  writeCue({ ...rec, phase: 'making', at: Date.now() });
  if (held && held.path === path && held.view === rec.view) void make(path);
  else cueChannel()?.postMessage({ type: 'make', path, view: rec.view });
}

export function cueDismiss(path: string) {
  patchCue(path, { phase: 'gone', at: Date.now(), hover: false });
}

export function cueHover(path: string, on: boolean) {
  const rec = readCue();
  if (!rec || rec.path !== path || Boolean(rec.hover) === on) return;
  // Leaving gives it a few more seconds.
  const ms = SHOW_MS[rec.phase] ?? 0;
  writeCue({ ...rec, hover: on, at: on ? rec.at : Math.max(rec.at, Date.now() - ms + 4000) });
}

/** 查看: the library window comes forward with the pass (the film plays on). */
export function cueReveal(path: string) {
  const rec = readCue();
  if (!rec?.id) return;
  if (isMyGoDesktop()) void call('TicketReveal', rec.id).catch(() => {});
  cueDismiss(path);
}

/* ---------- The popup layer's prompt, as the player page sees it ---------- */

/** Where the prompt and its buttons are in the popup layer (its own
 * coordinates), for a click the layer lets through to the player page. */
export interface CueRects {
  card: DOMRectLike | null;
  buttons: { act: 'make' | 'view' | 'dismiss'; r: DOMRectLike }[];
}
interface DOMRectLike {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

let rects: CueRects = { card: null, buttons: [] };

export function postCueRects(r: CueRects) {
  try {
    cueChannel()?.postMessage({ type: 'rects', rects: r });
  } catch {
    /* the channel closed with the page */
  }
}

/** The player page keeps the popup layer's prompt rects. */
export function useCueRects(enabled: boolean) {
  useEffect(() => {
    if (!enabled) return;
    const ch = cueChannel();
    if (!ch) return;
    const on = (e: MessageEvent<{ type: string; rects?: CueRects }>) => {
      if (e.data?.type === 'rects' && e.data.rects) rects = e.data.rects;
    };
    ch.addEventListener('message', on);
    return () => {
      ch.removeEventListener('message', on);
      rects = { card: null, buttons: [] };
    };
  }, [enabled]);
}

/**
 * A click the popup layer let through, at (x, y) in the layer's
 * coordinates: over the prompt it is the prompt's (the picture under it
 * must not take it as its own click or drag). Acts when `act`; returns
 * whether the prompt was hit.
 */
export function cueHitAt(path: string, x: number, y: number, act: boolean): boolean {
  const { card, buttons } = rects;
  if (!card || !cueVisible(readCue(), path).on) return false;
  const inR = (r: DOMRectLike, pad = 0) => x >= r.left - pad && x <= r.right + pad && y >= r.top - pad && y <= r.bottom + pad;
  if (!inR(card)) return false;
  if (act) {
    const b = buttons.find((x) => inR(x.r, 2));
    if (b?.act === 'dismiss') cueDismiss(path);
    else if (b?.act === 'view') cueReveal(path);
    else if (b?.act === 'make') cueMake(path);
  }
  return true;
}
