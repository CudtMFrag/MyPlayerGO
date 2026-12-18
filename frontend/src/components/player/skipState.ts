import { useEffect, useReducer } from 'react';
import { isMyGoDesktop, onDesktopEvent } from '../../lib/bridge';
import { currentTime, type PlayerController } from './usePlayer';

/*
 * 跳过片头 / 跳过片尾 for episodes. Go works out the playing episode's
 * intro, recap, outro and preview (the media server's marks and the
 * file's chapters) and sends them as SkipInfo; films never have any.
 *
 * The player page (always open while something plays) follows the
 * playhead: entering a segment shows the 跳过 button for a few seconds
 * (moving the pointer brings it back while still inside). With 自动跳过 on,
 * the button first announces it (即将跳过片头, a short countdown that a
 * click cancels or hurries), then skips and offers 撤销. The button is drawn
 * over the picture by the popup layer while windowed and by the full-screen
 * controls otherwise; the windows share its state through page storage (as
 * the 观影票根 prompt does), so it shows once whichever window draws it.
 */

export type SkipKind = 'intro' | 'recap' | 'outro' | 'preview';

export interface SkipSegment {
  kind: SkipKind;
  start: number;
  end: number;
  source: 'server' | 'chapters';
}

export interface SkipInfo {
  path: string;
  episode: boolean;
  segments: SkipSegment[];
  hasNext: boolean;
  prefs: { autoIntro: boolean; autoOutro: boolean; next: boolean };
}

const EMPTY: SkipInfo = {
  path: '',
  episode: false,
  segments: [],
  hasNext: false,
  prefs: { autoIntro: false, autoOutro: false, next: false },
};

/** How long 自动跳过 announces itself before it skips. */
export const AUTO_NOTICE_MS = 4000;

async function call<T>(method: string, ...args: unknown[]): Promise<T> {
  return (await window.mygo!.call!(`AppAPI.${method}`, ...args)) as T;
}

/* ---------- The info, shared by the components of a page ---------- */

let info: SkipInfo = EMPTY;
const subs = new Set<() => void>();
let wired = false;

function setInfo(next: SkipInfo) {
  info = { ...EMPTY, ...next, segments: next.segments ?? [] };
  subs.forEach((f) => f());
}

/** The browser preview: ?skip=intro|outro shows a demo segment around the
 * simulator's playhead. */
function previewInfo(path: string, kind: string, t: number): SkipInfo {
  const seg: SkipSegment = kind === 'outro' ? { kind: 'outro', start: t - 5, end: t + 85, source: 'chapters' } : { kind: 'intro', start: t - 5, end: t + 85, source: 'chapters' };
  const auto = new URLSearchParams(window.location.search).has('skipAuto');
  return { ...EMPTY, path, episode: true, segments: [seg], hasNext: true, prefs: { autoIntro: auto, autoOutro: auto, next: true } };
}

export function refreshSkipInfo(): Promise<void> {
  if (!isMyGoDesktop()) return Promise.resolve();
  return call<SkipInfo>('SkipInfo')
    .then(setInfo)
    .catch(() => {});
}

function wire() {
  if (wired) return;
  wired = true;
  if (!isMyGoDesktop()) return;
  onDesktopEvent<SkipInfo>('myplayergo:skip-info', setInfo);
  // The settings changed (自动跳过…): read them again.
  onDesktopEvent<unknown>('myplayergo:player-prefs', () => refreshSkipInfo());
  refreshSkipInfo();
}

/** The playing file's skip info (EMPTY until Go has it, or for another
 * file than path). */
export function useSkipInfo(path: string, ctl?: PlayerController): SkipInfo {
  const [, force] = useReducer((x: number) => x + 1, 0);
  useEffect(() => {
    wire();
    subs.add(force);
    return () => {
      subs.delete(force);
    };
  }, []);
  useEffect(() => {
    if (!path || isMyGoDesktop()) return;
    const kind = new URLSearchParams(window.location.search).get('skip');
    if (kind && ctl) setInfo(previewInfo(path, kind, currentTime(ctl)));
  }, [path]);
  useEffect(() => {
    if (path && info.path !== path) refreshSkipInfo();
  }, [path]);
  return info.path === path ? info : EMPTY;
}

export function skipInfoNow(): SkipInfo {
  return info;
}

/* ---------- The button's shared state ---------- */

export interface PillRec {
  path: string;
  kind: SkipKind;
  start: number;
  end: number;
  /** The button plays the next episode instead of seeking. */
  next: boolean;
  /** Shown until (ms); hover keeps it. */
  until: number;
  hover?: boolean;
  /** Skipped by itself (自动跳过): the button says so and offers 撤销. */
  done?: boolean;
  /** 自动跳过 announcing itself: ms left of the countdown when it last
   * paused or started, and since when it runs (0 while the film is paused). */
  autoLeft?: number;
  autoFrom?: number;
}

/** What is left of the 自动跳过 countdown (ms), or -1 when there is none. */
export function autoRemaining(rec: PillRec | null, now = Date.now()): number {
  if (!rec || rec.autoLeft === undefined) return -1;
  return Math.max(0, rec.autoLeft - (rec.autoFrom ? now - rec.autoFrom : 0));
}

const KEY = 'myplayergo.skip-pill';
const LOCAL_EVENT = 'myplayergo-skip-pill';
const SHOW_MS = 8000;
const POKE_MS = 4000;
const DONE_MS = 5000;

export function readPill(): PillRec | null {
  try {
    return JSON.parse(localStorage.getItem(KEY) || 'null') as PillRec | null;
  } catch {
    return null;
  }
}

function writePill(rec: PillRec | null) {
  const cur = localStorage.getItem(KEY);
  const next = rec ? JSON.stringify(rec) : null;
  if (cur === next) return;
  try {
    if (next) localStorage.setItem(KEY, next);
    else localStorage.removeItem(KEY);
  } catch {
    /* storage unavailable */
  }
  window.dispatchEvent(new Event(LOCAL_EVENT));
}

/** Whether the button shows now for path, and until when (0: for good). */
export function pillVisible(rec: PillRec | null, path: string, now = Date.now()): { on: boolean; until: number } {
  if (!rec || !path || rec.path !== path) return { on: false, until: 0 };
  if (rec.hover || rec.autoLeft !== undefined) return { on: true, until: 0 };
  return { on: now < rec.until, until: rec.until };
}

/** The button's state, re-rendering when it changes here, in another
 * window, or when its time is up. */
export function usePill(path: string): { rec: PillRec | null; on: boolean } {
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
  const rec = readPill();
  const vis = pillVisible(rec, path);
  useEffect(() => {
    if (!vis.on || !vis.until) return;
    const t = window.setTimeout(force, Math.max(0, vis.until - Date.now()) + 30);
    return () => window.clearTimeout(t);
  }, [vis.on, vis.until]);
  return { rec, on: vis.on };
}

/* ---------- Which segment, and what the button does ---------- */

/** The segment the playhead is in (its last second counts as out: the
 * button would only flash). */
export function segmentAt(i: SkipInfo, t: number): SkipSegment | null {
  if (!i.episode) return null;
  for (const s of i.segments) if (t >= s.start && t < s.end - 1) return s;
  return null;
}

/** Whether skipping seg plays the next episode: an outro or preview with
 * only a little left after it (no C part to see), a next episode queued,
 * and 播放下一集 on. */
export function playsNext(i: SkipInfo, seg: SkipSegment, dur: number): boolean {
  if (!i.prefs.next || !i.hasNext || (seg.kind !== 'outro' && seg.kind !== 'preview')) return false;
  let rest = dur - seg.end;
  // A preview right after the outro is skipped with it.
  for (const p of i.segments) if (p.kind === 'preview' && p.start >= seg.end - 1) rest -= p.end - p.start;
  return rest <= 20;
}

/** Skips the segment the button stands for: seeks past it, or plays the
 * next episode. */
export function doSkip(ctl: PlayerController, rec: Pick<PillRec, 'end' | 'next' | 'kind'>) {
  if (rec.next && isMyGoDesktop()) {
    void call<boolean>('SkipPlayNext')
      .then((ok) => {
        if (!ok) seekPast(ctl, rec.end);
      })
      .catch(() => seekPast(ctl, rec.end));
    return;
  }
  seekPast(ctl, rec.end);
}

function seekPast(ctl: PlayerController, end: number) {
  const d = ctl.snap.duration;
  ctl.seek(d > 0 ? Math.min(end, d - 0.4) : end);
}

/** The button was clicked (or S pressed while it shows). */
export function pillSkip(ctl: PlayerController, path: string): boolean {
  const rec = readPill();
  if (!pillVisible(rec, path).on || !rec) return false;
  if (rec.done) {
    // 撤销: back to where the skipped part began, and stay there.
    autoSkipped.add(`${path}|${Math.round(rec.start)}`);
    ctl.seek(rec.start);
    writePill(null);
    return true;
  }
  if (rec.autoLeft !== undefined) {
    // Clicked during the 即将跳过 countdown: skip now, as it would have.
    autoSkipped.add(`${path}|${Math.round(rec.start)}`);
    doSkip(ctl, rec);
    writePill(rec.next ? null : { path, kind: rec.kind, start: rec.start, end: rec.end, next: false, until: Date.now() + DONE_MS, done: true });
    return true;
  }
  doSkip(ctl, rec);
  writePill({ ...rec, until: 0, hover: false });
  return true;
}

/** 取消 during the 即将跳过 countdown: no skipping this time; the button
 * stays a while as the ordinary 跳过 button. */
export function pillCancelAuto(path: string) {
  const rec = readPill();
  if (!rec || rec.path !== path || rec.autoLeft === undefined) return;
  autoSkipped.add(`${path}|${Math.round(rec.start)}`);
  writePill({ path, kind: rec.kind, start: rec.start, end: rec.end, next: rec.next, until: Date.now() + SHOW_MS, hover: rec.hover });
}

export function pillHover(path: string, on: boolean) {
  const rec = readPill();
  if (!rec || rec.path !== path || Boolean(rec.hover) === on) return;
  writePill({ ...rec, hover: on, until: on ? rec.until : Math.max(rec.until, Date.now() + 2500) });
}

export function pillDismiss(path: string) {
  const rec = readPill();
  if (rec && rec.path === path) writePill({ ...rec, until: 0, hover: false });
}

/** The pointer moved over the picture: inside a segment, the button
 * comes back for a few seconds. */
let lastPoke = 0;
export function pillPoke(ctl: PlayerController) {
  const now = performance.now();
  if (now - lastPoke < 300) return;
  lastPoke = now;
  const path = ctl.snap.path;
  const rec = readPill();
  if (!rec || rec.path !== path || rec.done || rec.autoLeft !== undefined) return;
  const seg = segmentAt(info, currentTime(ctl));
  if (!seg || Math.abs(seg.start - rec.start) > 0.5) return;
  const until = Date.now() + POKE_MS;
  if (rec.until < until - 1000) writePill({ ...rec, until });
}

/* ---------- The player page's part ---------- */

/** Segments skipped by themselves in this page (not again after 撤销 or
 * a seek back into them). */
const autoSkipped = new Set<string>();
let lastT = -1;
let lastPath = '';

/**
 * Runs with the shared ticker on the player page: shows the button as the
 * playhead enters a segment, or skips it when 自动跳过 is on and the
 * playhead got there by playing (a seek into it only shows the button).
 */
export function driveSkip(ctl: PlayerController) {
  const s = ctl.snap;
  const path = s.path;
  if (!path || !s.running || s.loading || s.live || s.audio || s.discMenuActive) {
    lastT = -1;
    return;
  }
  if (path !== lastPath) {
    lastPath = path;
    lastT = -1;
  }
  const t = currentTime(ctl);
  const prevT = lastT;
  lastT = t;
  const i = info.path === path ? info : null;
  const rec = readPill();
  const mine = rec && rec.path === path ? rec : null;
  const seg = i ? segmentAt(i, t) : null;
  if (!seg) {
    if (mine && !(mine.done && Date.now() < mine.until)) writePill(null);
    else if (rec && rec.path !== path) writePill(null);
    return;
  }
  if (mine && Math.abs(mine.start - seg.start) < 0.5 && mine.kind === seg.kind) {
    // 即将跳过: the countdown runs while the film plays, and then skips.
    if (mine.autoLeft !== undefined) {
      const playing = ctl.snap.playing && !ctl.snap.seeking;
      if (!playing && mine.autoFrom) writePill({ ...mine, autoLeft: autoRemaining(mine), autoFrom: 0 });
      else if (playing && !mine.autoFrom) writePill({ ...mine, autoFrom: Date.now() });
      else if (playing && autoRemaining(mine) <= 0) {
        autoSkipped.add(key(path, seg));
        doSkip(ctl, mine);
        writePill(mine.next ? null : { path, kind: mine.kind, start: mine.start, end: mine.end, next: false, until: Date.now() + DONE_MS, done: true });
      }
    }
    return;
  }
  // 已跳过片尾 · 撤销 keeps its few seconds even when the skip landed in the
  // next segment (a preview right after the credits): it used to be
  // replaced by 跳过预告 at once, so 撤销 flashed by.
  if (mine && mine.done && Date.now() < mine.until) return;
  if (pending === key(path, seg)) return;
  // Entered a segment.
  const byPlaying = prevT < 0 || (t >= prevT && t - prevT < 2.5);
  const enter = () => {
    const cur = info.path === path ? info : i!;
    const next = playsNext(cur, seg, s.duration);
    const auto = seg.kind === 'intro' || seg.kind === 'recap' ? cur.prefs.autoIntro : cur.prefs.autoOutro;
    const k = key(path, seg);
    if (auto && byPlaying && ctl.snap.playing && !autoSkipped.has(k)) {
      // Announce first (即将跳过片头, a countdown); driveSkip skips when it
      // runs out, a click skips at once, 取消 keeps watching.
      writePill({ path, kind: seg.kind, start: seg.start, end: seg.end, next, until: 0, autoLeft: AUTO_NOTICE_MS, autoFrom: Date.now() });
      return;
    }
    writePill({ path, kind: seg.kind, start: seg.start, end: seg.end, next, until: Date.now() + SHOW_MS });
  };
  if (seg.kind === 'outro' || seg.kind === 'preview') {
    // Whether a next episode is queued may have changed since the info
    // came (the queue is set as the file starts): ask again first.
    pending = key(path, seg);
    void refreshSkipInfo().finally(() => {
      pending = '';
      if (ctl.snap.path === path) enter();
    });
    return;
  }
  enter();
}

let pending = '';
const key = (path: string, seg: SkipSegment) => `${path}|${Math.round(seg.start)}`;

/* ---------- The popup layer's button, as the player page sees it ---------- */

interface RectLike {
  left: number;
  top: number;
  right: number;
  bottom: number;
}

const CHANNEL = 'myplayergo-skip-pill';
let channel: BroadcastChannel | null = null;
let layerRect: RectLike | null = null;

function skipChannel(): BroadcastChannel | null {
  if (typeof BroadcastChannel === 'undefined') return null;
  if (!channel) channel = new BroadcastChannel(CHANNEL);
  return channel;
}

/** The popup layer tells where its button is (its own coordinates). */
export function postPillRect(r: RectLike | null) {
  try {
    skipChannel()?.postMessage({ type: 'rect', rect: r });
  } catch {
    /* the channel closed with the page */
  }
}

/** The player page keeps the popup layer's button rect. */
export function usePillRect(enabled: boolean) {
  useEffect(() => {
    if (!enabled) return;
    const ch = skipChannel();
    if (!ch) return;
    const on = (e: MessageEvent<{ type: string; rect?: RectLike | null }>) => {
      if (e.data?.type === 'rect') layerRect = e.data.rect ?? null;
    };
    ch.addEventListener('message', on);
    return () => {
      ch.removeEventListener('message', on);
      layerRect = null;
    };
  }, [enabled]);
}

/**
 * A click the popup layer let through to the player page at (x, y) in the
 * layer's coordinates: over the button it is the button's (acts when
 * `act`); returns whether it was hit.
 */
export function pillHitAt(ctl: PlayerController, x: number, y: number, act: boolean): boolean {
  const r = layerRect;
  const path = ctl.snap.path;
  if (!r || !pillVisible(readPill(), path).on) return false;
  if (x < r.left || x > r.right || y < r.top || y > r.bottom) return false;
  if (act) pillSkip(ctl, path);
  return true;
}
