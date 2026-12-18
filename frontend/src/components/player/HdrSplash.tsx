import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import dvLogo from '../../assets/hdr/dv.webp';
import hdr10Logo from '../../assets/hdr/hdr10.webp';
import hdr10plusLogo from '../../assets/hdr/hdr10plus.webp';
import hlgLogo from '../../assets/hdr/hlg.webp';
import { useT, type MessageKey } from '../../i18n';

/**
 * HDR splash: when an HDR film starts, its format logo glides into the
 * picture's top-right corner on a dark glass pill (Dolby Vision, HDR10+,
 * HDR10 or HLG) with a small detail line under it, holds for a moment and
 * leaves. It shows once per playback (playKey); a late upgrade of the format
 * swaps the logo in place while the pill is up, or brings it back once for
 * Dolby Vision / HDR10+.
 *
 * Once per playback holds across windows: the windowed overlay and the full
 * screen page each mount their own splash, so what was shown, and when, is
 * kept in page storage. A splash mounted while another window's show is
 * still running picks it up mid-way (same timeline), so switching between
 * windowed and full screen looks continuous; after that it stays away.
 *
 * The whole show is one CSS timeline on the pill (about 3.2 s); the pill's
 * animationend unmounts it, so nothing animates once it has left. Only
 * transform / opacity / filter / background-position move.
 *
 * Pitfall kept in mind: an ancestor with opacity or filter becomes the
 * backdrop root and blanks a child's backdrop-filter. So the pill itself
 * carries the glass and its own fade; the blur-in runs on its contents.
 */

export type HdrKind = 'dv' | 'hdr10plus' | 'hdr10' | 'hlg';

/** Maps the player's hdrFormat ("DV P7 FEL", "HDR10+", "HDR10", "HLG", "SDR", "") to a mark. */
export function hdrKind(format: string): HdrKind | null {
  const f = (format || '').trim().toUpperCase();
  if (!f || f === 'SDR') return null;
  if (/^DV\b/.test(f) || f.includes('DOLBY') || f.includes('DOVI')) return 'dv';
  if (f.includes('HDR10+') || f.includes('HDR10PLUS') || f.includes('HDR10 PLUS')) return 'hdr10plus';
  if (f.includes('HDR10') || f === 'PQ' || f === 'HDR') return 'hdr10';
  if (f.includes('HLG')) return 'hlg';
  return null;
}

const RANK: Record<HdrKind, number> = { hlg: 1, hdr10: 1, hdr10plus: 2, dv: 3 };
const LIFE_MS = 3200; // first show: enter, hold, leave
const UP_MS = 2800; // after an in-place upgrade: hold, leave

type Mode = 'in' | 'up';
type Show = { key: string; kind: HdrKind; format: string; gen: number; mode: Mode; skip: number };

/* ---- once per playback, across the player windows ---------------------- */

const STORE = 'myplayergo.hdr-splash';
const SPLASH_AT = 'myplayergo.splash-at'; // popupLayer's splashFormat: when this playback's first frame came

/** What a playback has shown: its best rank, and the show last started (kind, format, mode, start time). */
type Rec = { epoch: number; rank: number; kind: HdrKind; format: string; mode: Mode; at: number };
type Recs = Record<string, Rec>;

let memRecs: Recs = {}; // fallback when page storage is unavailable

function readRecs(): Recs {
  try {
    const v = JSON.parse(localStorage.getItem(STORE) || 'null') as Recs | null;
    return v && typeof v === 'object' ? v : {};
  } catch {
    return memRecs;
  }
}

/** The playback a record belongs to: a file opened again gets a new splash-at stamp. */
function epochOf(playKey: string): number {
  try {
    const r = JSON.parse(localStorage.getItem(SPLASH_AT) || 'null') as { path?: string; t?: number } | null;
    return r && r.path === playKey && typeof r.t === 'number' ? r.t : 0;
  } catch {
    return 0;
  }
}

function readRec(playKey: string): Rec | null {
  const r = readRecs()[playKey];
  return r && r.epoch === epochOf(playKey) ? r : null;
}

function writeRec(playKey: string, rec: Omit<Rec, 'epoch'>) {
  const now = Date.now();
  const all = readRecs();
  const next: Recs = { [playKey]: { ...rec, epoch: epochOf(playKey) } };
  // Keep a few recent playbacks only.
  Object.keys(all)
    .filter((k) => k !== playKey && now - (all[k]?.at ?? 0) < 3600_000)
    .sort((a, b) => all[b].at - all[a].at)
    .slice(0, 7)
    .forEach((k) => (next[k] = all[k]));
  memRecs = next;
  try {
    localStorage.setItem(STORE, JSON.stringify(next));
  } catch {
    /* storage unavailable: this window still dedupes through memRecs */
  }
}

const lifeOf = (mode: Mode) => (mode === 'up' ? UP_MS : LIFE_MS);

/* ---- the mark ----------------------------------------------------------- */

/** "DV P7 FEL" -> ["PROFILE 7", "FEL"]; "DV P8.1" -> ["PROFILE 8.1"]. */
function dvDetail(format: string): string[] {
  const f = format.toUpperCase();
  const out: string[] = [];
  const p = /\bP(\d+(?:\.\d+)?)\b/.exec(f);
  if (p) out.push(`PROFILE ${p[1]}`);
  const layer = /\b(FEL|MEL)\b/.exec(f);
  if (layer) out.push(layer[1]);
  return out.length ? out : ['DYNAMIC HDR'];
}

const LABEL_KEY: Record<HdrKind, MessageKey> = { dv: 'player.hdrSplash.dv', hdr10plus: 'player.hdrSplash.hdr10plus', hdr10: 'player.hdrSplash.hdr10', hlg: 'player.hdrSplash.hlg' };

/** Trimmed logos (assets/hdr, 108 px tall) and their width / height. */
const LOGO: Record<HdrKind, { src: string; ar: number }> = {
  dv: { src: dvLogo, ar: 712 / 108 },
  hdr10plus: { src: hdr10plusLogo, ar: 504 / 108 },
  hdr10: { src: hdr10Logo, ar: 521 / 108 },
  hlg: { src: hlgLogo, ar: 295 / 108 },
};

const Sub: React.FC<{ parts: string[] }> = ({ parts }) => (
  <div className="hdrs-sub">
    {parts.map((p, i) => (
      <React.Fragment key={p}>
        {i > 0 && <i aria-hidden="true" />}
        <span className="hdrs-tr">{p}</span>
      </React.Fragment>
    ))}
  </div>
);

const Mark: React.FC<{ kind: HdrKind; format: string }> = ({ kind, format }) => {
  const logo = LOGO[kind];
  const sub = kind === 'dv' ? dvDetail(format) : kind === 'hdr10plus' ? ['DYNAMIC METADATA'] : kind === 'hdr10' ? ['STATIC METADATA'] : ['HYBRID LOG-GAMMA'];
  return (
    <>
      <span className="hdrs-logo" aria-hidden="true" style={{ '--ar': logo.ar, '--logo': `url("${logo.src}")` } as React.CSSProperties}>
        <img src={logo.src} alt="" draggable={false} decoding="async" />
        <span className="hdrs-glint" />
      </span>
      <Sub parts={sub} />
    </>
  );
};

/* ---- the splash --------------------------------------------------------- */

export const HdrSplash: React.FC<{
  format: string;
  playKey: string;
  /** Smaller plate for a small window (it also shrinks by itself under 760x440). */
  compact?: boolean;
  /** 'system' (default) honours prefers-reduced-motion with a plain fade; 'full' always plays the motion. */
  motion?: 'system' | 'full';
}> = ({ format, playKey, compact, motion = 'system' }) => {
  const tr = useT();
  const [show, setShow] = useState<Show | null>(null);
  const showRef = useRef<Show | null>(null);
  const lastKey = useRef('');
  const gen = useRef(0);
  const plateRef = useRef<HTMLDivElement>(null);
  const commit = (s: Show | null) => {
    showRef.current = s;
    setShow(s);
  };

  useEffect(() => {
    if (lastKey.current !== playKey) {
      lastKey.current = playKey;
      if (showRef.current) commit(null);
    }
    const kind = hdrKind(format);
    if (!kind || !playKey) return;
    const now = Date.now();
    const rec = readRec(playKey);
    const rank = rec?.rank ?? 0;
    const cur = showRef.current;
    if (cur) {
      // Still up: swap the mark in place (and give it a fresh hold), or
      // just refresh the detail line ("DV P7" -> "DV P7 FEL").
      if (cur.kind !== kind) {
        commit({ ...cur, kind, format, gen: ++gen.current, mode: 'up', skip: 0 });
        writeRec(playKey, { rank: Math.max(rank, RANK[kind]), kind, format, mode: 'up', at: now });
      } else if (cur.format !== format) {
        commit({ ...cur, format });
        if (rec) writeRec(playKey, { ...rec, format });
      }
      return;
    }
    // Another window started this show a moment ago: join it where it is.
    if (rec && RANK[kind] <= rank) {
      const skip = now - rec.at;
      if (skip >= 0 && skip < lifeOf(rec.mode) - 120) {
        const same = rec.kind === kind;
        commit({ key: playKey, kind: rec.kind, format: same ? format : rec.format, gen: ++gen.current, mode: rec.mode, skip });
      }
      return;
    }
    const upgrade = (kind === 'dv' || kind === 'hdr10plus') && RANK[kind] > rank;
    if (rank === 0 || upgrade) {
      commit({ key: playKey, kind, format, gen: ++gen.current, mode: 'in', skip: 0 });
      writeRec(playKey, { rank: Math.max(rank, RANK[kind]), kind, format, mode: 'in', at: now });
    }
  }, [format, playKey]);

  // A joined show: move every animation of the pill (its pseudo-elements
  // and contents too) to the shared moment, before the first paint.
  const showGen = show?.gen;
  const showSkip = show?.skip ?? 0;
  useLayoutEffect(() => {
    const el = plateRef.current;
    if (!el || showSkip <= 0 || typeof el.getAnimations !== 'function') return;
    for (const a of el.getAnimations({ subtree: true })) a.currentTime = showSkip;
  }, [showGen, showSkip]);

  // Safety net: should animationend never arrive (a hidden window may
  // throttle animations), leave anyway.
  const showMode = show?.mode;
  useEffect(() => {
    if (showGen === undefined || !showMode) return;
    const t = window.setTimeout(() => commit(null), Math.max(0, lifeOf(showMode) - showSkip) + 800);
    return () => window.clearTimeout(t);
  }, [showGen, showMode, showSkip]);

  if (!show) return null;
  return (
    <div className="hdrs-root" data-compact={compact ? 'true' : undefined} data-motion={motion} role="status" aria-label={tr(LABEL_KEY[show.kind])}>
      <style>{CSS}</style>
      <div
        key={show.gen}
        ref={plateRef}
        className="hdrs-plate"
        data-kind={show.kind}
        data-mode={show.mode}
        onAnimationEnd={(e) => {
          if (e.target === e.currentTarget && e.animationName.startsWith('hdrs-life')) commit(null);
        }}
      >
        <span className="hdrs-bloom" />
        <div className="hdrs-content">
          <Mark kind={show.kind} format={show.format} />
        </div>
      </div>
    </div>
  );
};

export default HdrSplash;

const CSS = `
.hdrs-root {
  --s: 1;
  position: absolute;
  top: var(--hdrs-top, calc(var(--s) * 24px));
  right: var(--hdrs-right, calc(var(--s) * 24px));
  z-index: var(--hdrs-z, 870);
  pointer-events: none;
  user-select: none;
  color: #fff;
  font-family: var(--font-sans, "Segoe UI", system-ui, sans-serif);
  line-height: 1;
}
.hdrs-root[data-compact="true"] { --s: 0.72; }
@media (max-width: 760px), (max-height: 440px) { .hdrs-root { --s: 0.72; } }
.hdrs-root .hdrs-sub { --ls: max(0.16em, calc(var(--s) * 0.24em)); }

/* The pill: semicircular ends (radius = half the height), smoked glass. */
.hdrs-plate {
  --h: calc(var(--s) * 64px);
  --out: 2690ms;
  position: relative;
  display: flex;
  align-items: center;
  justify-content: center;
  height: var(--h);
  min-width: calc(var(--h) * 2.6);
  padding: 0 calc(var(--s) * 30px);
  box-sizing: border-box;
  border-radius: calc(var(--h) / 2);
  overflow: hidden;
  background: linear-gradient(180deg, rgba(30, 31, 38, 0.6) 0%, rgba(10, 11, 14, 0.74) 100%);
  -webkit-backdrop-filter: blur(28px) saturate(1.6) brightness(0.66);
  backdrop-filter: blur(28px) saturate(1.6) brightness(0.66);
  box-shadow:
    0 22px 50px -20px rgba(0, 0, 0, 0.72),
    0 6px 16px -6px rgba(0, 0, 0, 0.38),
    inset 0 1px 0 rgba(255, 255, 255, 0.13),
    inset 0 -1px 0 rgba(255, 255, 255, 0.03);
  transform-origin: 100% 0;
  animation: hdrs-life ${LIFE_MS}ms linear both;
}
.hdrs-plate[data-mode="up"] { --out: 2290ms; animation: hdrs-life-up ${UP_MS}ms linear both; }

.hdrs-plate[data-kind="dv"] { --glow: rgba(150, 130, 255, 0.3); --tint: rgba(200, 190, 255, 0.55); }
.hdrs-plate[data-kind="hdr10plus"] { --glow: rgba(255, 150, 60, 0.26); --tint: rgba(255, 214, 160, 0.55); }
.hdrs-plate[data-kind="hdr10"] { --glow: rgba(90, 165, 255, 0.26); --tint: rgba(190, 224, 255, 0.55); }
.hdrs-plate[data-kind="hlg"] { --glow: rgba(255, 110, 90, 0.22); --tint: rgba(255, 210, 200, 0.55); }

/* A light hairline round the pill, brightest along the top, with a touch of the format's colour. */
.hdrs-plate::before {
  content: "";
  position: absolute;
  inset: 0;
  border-radius: inherit;
  padding: 1px;
  background: linear-gradient(176deg, rgba(255, 255, 255, 0.42) 0%, rgba(255, 255, 255, 0.14) 38%, rgba(255, 255, 255, 0.06) 62%, var(--tint) 130%);
  -webkit-mask: linear-gradient(#000 0 0) content-box, linear-gradient(#000 0 0);
  -webkit-mask-composite: xor;
  mask-composite: exclude;
  opacity: 0.8;
  pointer-events: none;
  animation: hdrs-edge 1500ms cubic-bezier(0.22, 1, 0.36, 1) 180ms both;
}
/* A soft glow of the same colour behind the logo. */
.hdrs-bloom {
  position: absolute;
  top: -70%;
  bottom: -70%;
  left: 8%;
  right: 8%;
  background: radial-gradient(closest-side, var(--glow), transparent);
  opacity: 0.5;
  pointer-events: none;
  animation: hdrs-bloom 1700ms cubic-bezier(0.22, 1, 0.36, 1) 220ms both;
}

.hdrs-content {
  position: relative;
  display: flex;
  flex-direction: column;
  align-items: center;
  animation:
    hdrs-content-in 760ms cubic-bezier(0.22, 1, 0.36, 1) 90ms both,
    hdrs-content-out 480ms cubic-bezier(0.55, 0, 1, 0.45) var(--out) forwards;
}
.hdrs-plate[data-mode="up"] .hdrs-content { animation-delay: 0ms, var(--out); animation-duration: 520ms, 480ms; }

/* The logo, with one pass of light through it. */
.hdrs-logo {
  --lh: calc(var(--s) * 22px);
  position: relative;
  display: block;
  flex: none;
  height: var(--lh);
  width: calc(var(--lh) * var(--ar));
}
.hdrs-plate[data-kind="hdr10"] .hdrs-logo { --lh: calc(var(--s) * 19px); }
.hdrs-plate[data-kind="hdr10plus"] .hdrs-logo { --lh: calc(var(--s) * 28px); }
.hdrs-plate[data-kind="hlg"] .hdrs-logo { --lh: calc(var(--s) * 20px); }
.hdrs-logo img { display: block; width: 100%; height: 100%; opacity: var(--lo, 0.84); -webkit-user-drag: none; }
.hdrs-plate[data-kind="hdr10plus"] .hdrs-logo { --lo: 0.96; }
.hdrs-glint {
  position: absolute;
  inset: 0;
  -webkit-mask: var(--logo) center / 100% 100% no-repeat;
  mask: var(--logo) center / 100% 100% no-repeat;
  background-image: linear-gradient(100deg, transparent 0%, transparent 38%, rgba(255, 255, 255, 0.45) 45%, #fff 50%, rgba(255, 255, 255, 0.45) 55%, transparent 62%, transparent 100%);
  background-size: 320% 100%;
  background-position: 100% 0;
  mix-blend-mode: plus-lighter;
  animation: hdrs-sheen 1150ms cubic-bezier(0.65, 0, 0.35, 1) 640ms both;
}
.hdrs-tr { margin-right: calc(-1 * var(--ls, 0em)); }

.hdrs-sub {
  display: flex;
  align-items: center;
  gap: calc(var(--s) * 8px);
  margin-top: calc(var(--s) * 8px);
  font-size: max(7.5px, calc(var(--s) * 9.5px));
  font-weight: 600;
  letter-spacing: var(--ls);
  color: rgba(255, 255, 255, 0.58);
  white-space: nowrap;
  animation: hdrs-rise 640ms cubic-bezier(0.22, 1, 0.36, 1) 420ms both;
}
.hdrs-sub i { width: 1px; height: 1.1em; background: currentColor; opacity: 0.5; }

@keyframes hdrs-life {
  0% { opacity: 0; transform: translate3d(calc(var(--s) * 44px), 0, 0) scale(0.9); animation-timing-function: cubic-bezier(0.22, 1, 0.36, 1); }
  20% { opacity: 1; transform: none; }
  84% { opacity: 1; transform: none; animation-timing-function: cubic-bezier(0.5, 0, 0.75, 0); }
  100% { opacity: 0; transform: translate3d(0, calc(var(--s) * -16px), 0) scale(0.97); }
}
@keyframes hdrs-life-up {
  0%, 81.7% { opacity: 1; transform: none; animation-timing-function: cubic-bezier(0.5, 0, 0.75, 0); }
  100% { opacity: 0; transform: translate3d(0, calc(var(--s) * -16px), 0) scale(0.97); }
}
@keyframes hdrs-life-rm { 0% { opacity: 0; } 12%, 86% { opacity: 1; } 100% { opacity: 0; } }
@keyframes hdrs-life-rm-up { 0%, 84% { opacity: 1; } 100% { opacity: 0; } }
@keyframes hdrs-content-in {
  from { opacity: 0; filter: blur(calc(var(--s) * 9px)); transform: translate3d(calc(var(--s) * 16px), 0, 0) scale(0.95); }
  to { opacity: 1; filter: blur(0); transform: none; }
}
@keyframes hdrs-content-out { from { opacity: 1; filter: blur(0); } to { opacity: 0; filter: blur(calc(var(--s) * 5px)); } }
@keyframes hdrs-edge { 0% { opacity: 0; } 35% { opacity: 1; } 100% { opacity: 0.8; } }
@keyframes hdrs-bloom {
  0% { opacity: 0; transform: scale(0.7); }
  35% { opacity: 1; }
  100% { opacity: 0.5; transform: none; }
}
@keyframes hdrs-sheen { from { background-position: 100% 0; } to { background-position: 0 0; } }
@keyframes hdrs-rise { from { opacity: 0; transform: translate3d(0, calc(var(--s) * 4px), 0); } to { opacity: 1; transform: none; } }

@media (prefers-reduced-motion: reduce) {
  .hdrs-root[data-motion="system"] .hdrs-plate { animation-name: hdrs-life-rm; }
  .hdrs-root[data-motion="system"] .hdrs-plate[data-mode="up"] { animation-name: hdrs-life-rm-up; }
  .hdrs-root[data-motion="system"] .hdrs-plate::before,
  .hdrs-root[data-motion="system"] .hdrs-plate * { animation: none !important; }
}
`;
