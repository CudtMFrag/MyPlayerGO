import type { ToneMode } from '../../types/app';

/*
 * The HDR mapping MyPlayerGO asks mpv for, computed the same way so the
 * chart shows what is on screen (internal/mpv/look.go and the tone-adjust
 * shader hold the other half):
 *   1. the film's light is cut at its peak, or at the clip point below it;
 *   2. tone mapping onto the display: none on an HDR display when the clip
 *      point follows the display (clip), else libplacebo's BT.2390 roll-off
 *      in PQ, knee at (1 + o)·maxLum − o (o = 1.0 标准 / 明亮 / 动态, 1.6 层次);
 *   3. 明亮 / 动态: a lift g·x / (1 + (g − 1)·x) of the light over the display
 *      peak (g = 1.35, or up to 1.7 in dark scenes).
 */

const m1 = 0.1593017578125;
const m2 = 78.84375;
const c1 = 0.8359375;
const c2 = 18.8515625;
const c3 = 18.6875;

/** Nits to PQ signal (0..1). */
export function pq(nits: number): number {
  const y = Math.pow(Math.min(1, Math.max(0, nits / 10000)), m1);
  return Math.pow((c1 + c2 * y) / (1 + c3 * y), m2);
}

/** PQ signal (0..1) to nits. */
export function pqInv(e: number): number {
  const p = Math.pow(Math.min(1, Math.max(0, e)), 1 / m2);
  return Math.pow(Math.max(p - c1, 0) / (c2 - c3 * p), 1 / m1) * 10000;
}

export const LIFT_BRIGHT = 1.35;
export const LIFT_DYNAMIC = 1.7;

export interface ToneSetup {
  mode: ToneMode;
  /** 0 follows the display. */
  clipPeak: number;
  /** The display's peak (nits) and whether it is sent HDR. */
  displayPeak: number;
  displayHdr: boolean;
  /** The film's peak in nits (0: unknown, taken as 1000). */
  srcPeak: number;
}

/** The source peak that is mapped: the film's, or the clip point below it. */
export function effectivePeak(t: ToneSetup): number {
  const src = t.srcPeak > 0 ? t.srcPeak : 1000;
  return Math.max(100, t.clipPeak > 0 ? Math.min(src, t.clipPeak) : src);
}

function bt2390(nits: number, src: number, dst: number, offset: number): number {
  if (src <= dst) return nits;
  const e = pq(nits) / pq(src);
  const maxLum = pq(dst) / pq(src);
  const ks = (1 + offset) * maxLum - offset;
  let x = e;
  if (ks < 1 && e > ks) {
    const t = (e - ks) / (1 - ks);
    const t2 = t * t;
    const t3 = t2 * t;
    x = (2 * t3 - 3 * t2 + 1) * ks + (t3 - 2 * t2 + t) * (1 - ks) + (-2 * t3 + 3 * t2) * maxLum;
  }
  return pqInv(x * pq(src));
}

/** Output nits for input nits, with lift g (1 = none). */
export function mapNits(t: ToneSetup, nits: number, lift = 1): number {
  const peak = effectivePeak(t);
  const d = t.displayHdr ? t.displayPeak || 1000 : 203;
  const l1 = Math.min(nits, peak);
  let l2: number;
  if (t.clipPeak <= 0 && t.displayHdr) l2 = Math.min(l1, d);
  else l2 = Math.min(bt2390(l1, peak, d, t.mode === 'detail' ? 1.6 : 1.0), d);
  if (lift > 1) {
    const x = l2 / d;
    if (x > 0 && x < 1) l2 = ((lift * x) / (1 + (lift - 1) * x)) * d;
  }
  return l2;
}

/** The curve as PQ in → PQ out points, 0..1. */
export function curvePoints(t: ToneSetup, lift = 1, n = 120): [number, number][] {
  const out: [number, number][] = [];
  for (let i = 0; i <= n; i++) {
    const x = i / n;
    out.push([x, pq(mapNits(t, pqInv(x), lift))]);
  }
  return out;
}

export function modeLift(mode: ToneMode): number {
  return mode === 'bright' ? LIFT_BRIGHT : 1;
}
