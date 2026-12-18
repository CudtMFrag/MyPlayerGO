/*
 * The turntable's motion, all on the compositor (Web Animations on
 * transforms; no per-frame script, no reliance on animation events):
 *
 * - Platter: an inner element plays the run-ups and run-downs; an outer one
 *   turns forever (calmer than a real 33⅓ rpm), scheduled (startTime) to begin the moment a
 *   run-up ends. A ramp starts at the speed the platter has (also mid-ramp)
 *   and ends at the target speed, so the record never jerks: its easing is
 *   a cubic whose slopes at both ends are those speeds (x(t) = t because
 *   the control points' x are 1/3 and 2/3).
 * - Tonearm: one animation per move: swing over, hold while the stylus
 *   drops, then track inward linearly to the run-out; lifted on pause,
 *   home at the end.
 */

/** One revolution: 20 rpm, slower than a real 33⅓ (1.8 s) so the label
 * reads as a calm drift rather than a whirl. */
export const REV_MS = 3000;
const DEG_PER_MS = 360 / REV_MS;
const SPIN_UP_MS = 1400;
const SPIN_DOWN_MS = 2600;

export function angleOf(el: Element): number {
  const t = getComputedStyle(el).transform;
  if (!t || t === 'none') return 0;
  const m = t.match(/matrix\(([^)]+)\)/);
  if (!m) return 0;
  const [a, b] = m[1].split(',').map(Number);
  return (Math.atan2(b, a) * 180) / Math.PI;
}

function timelineNow(): number {
  return Number(document.timeline.currentTime ?? performance.now());
}

/**
 * A run-down that leaves the label upright (or as near as the coast
 * allows), so a stopped record's printing and cover read the right way up.
 * With the end speed 0 the ramp's start slope s0 (speed over the average
 * speed) may lie between 1.5 (never speeds up) and 3 (never turns back),
 * so for a given turn delta the coast can last 1.5…3 times delta / speed.
 * Search the turns that end within 25 deg of upright for the best trade of
 * tilt against coast length (half to 1.8 times the natural coast; longer
 * coasts cost more than shorter ones, since a record that keeps turning
 * after a pause feels slow). At full speed some turn always fits; from a
 * slower platter (mid run-up) the nearest fit wins.
 */
const UPRIGHT_TOL = 25;

export function uprightStop(from: number, f0: number, Tnat: number): { delta: number; T: number; s0: number } {
  const v = DEG_PER_MS * f0;
  const tMin = Tnat * 0.5;
  const tMax = Tnat * 1.8;
  const dMin = (v * tMin) / 3;
  const dMax = (v * tMax) / 1.5;
  const r = (((-from % 360) + 360) % 360);
  let best = { delta: (v * Tnat) / 2, T: Tnat, cost: Infinity };
  for (let k = -1; k < 3; k++) {
    for (let e = -UPRIGHT_TOL; e <= UPRIGHT_TOL; e++) {
      const delta = r + 360 * k + e;
      if (delta < dMin || delta > dMax) continue;
      const T = Math.min(Math.max(Tnat, (1.5 * delta) / v, tMin), (3 * delta) / v, tMax);
      const dt = (T - Tnat) / Tnat;
      const cost = (dt > 0 ? dt : -0.6 * dt) + (0.4 * Math.abs(e)) / UPRIGHT_TOL;
      if (cost < best.cost) best = { delta, T, cost };
    }
  }
  if (best.cost === Infinity) {
    // Nothing near upright fits: the natural coast, nudged towards 0 deg.
    const d0 = best.delta;
    const end = ((((from + d0) % 360) + 540) % 360) - 180;
    best.delta = Math.min(Math.max(d0 - end, dMin), dMax);
    best.T = Math.min(Math.max(Tnat, (1.5 * best.delta) / v), (3 * best.delta) / v);
  }
  return { delta: best.delta, T: best.T, s0: (v * best.T) / best.delta };
}

interface Ramp {
  anim: Animation;
  delta: number;
  T: number;
  y1: number;
  y2: number;
  f1: number;
}

export class Platter {
  private spin: Animation | null = null;
  private ramp: Ramp | null = null;
  private running = false;

  constructor(
    private outer: HTMLElement,
    private inner: HTMLElement,
  ) {
    inner.style.transform = 'rotate(0deg)';
  }

  /** The platter's speed now, as a fraction of full speed. */
  private speed(): number {
    const r = this.ramp;
    if (r) {
      const u = Number(r.anim.currentTime ?? 0) / r.T;
      if (u >= 1) return r.f1;
      const v = Math.max(0, u);
      const dy = 3 * (1 - v) * (1 - v) * r.y1 + 6 * v * (1 - v) * (r.y2 - r.y1) + 3 * v * v * (1 - r.y2);
      return ((r.delta / r.T) * dy) / DEG_PER_MS;
    }
    return this.spin && Number(this.spin.startTime ?? Infinity) <= timelineNow() ? 1 : 0;
  }

  /** Runs up to speed (on) or coasts to a stop; instant: no ramp. */
  set(on: boolean, instant = false) {
    if (on === this.running && !instant) return;
    this.running = on;
    const f0 = Math.max(0, Math.min(1, this.speed()));
    const f1 = on ? 1 : 0;
    // Fold everything turned so far into the inner element, then start over.
    const from = (angleOf(this.outer) + angleOf(this.inner) + 360) % 360;
    this.ramp?.anim.cancel();
    this.ramp = null;
    this.spin?.cancel();
    this.spin = null;
    this.inner.style.transform = `rotate(${from}deg)`;
    let T = instant ? 0 : on ? SPIN_UP_MS * (1 - f0) : SPIN_DOWN_MS * f0;
    if (T >= 40 && f0 + f1 > 0) {
      let delta = DEG_PER_MS * T * ((f0 + f1) / 2);
      let s0 = (2 * f0) / (f0 + f1);
      const s1 = (2 * f1) / (f0 + f1);
      if (!on) ({ delta, T, s0 } = uprightStop(from, f0, T));
      const y1 = s0 / 3;
      const y2 = 1 - s1 / 3;
      const anim = this.inner.animate([{ transform: `rotate(${from}deg)` }, { transform: `rotate(${from + delta}deg)` }], {
        duration: T,
        easing: `cubic-bezier(${(1 / 3).toFixed(4)}, ${y1.toFixed(4)}, ${(2 / 3).toFixed(4)}, ${y2.toFixed(4)})`,
        fill: 'forwards',
      });
      anim.startTime = timelineNow();
      this.ramp = { anim, delta, T, y1, y2, f1 };
    }
    if (on) {
      const spin = this.outer.animate([{ transform: 'rotate(0deg)' }, { transform: 'rotate(360deg)' }], { duration: REV_MS, iterations: Infinity, easing: 'linear' });
      spin.startTime = timelineNow() + (T >= 40 ? T : 0);
      this.spin = spin;
      if (this.ramp) this.ramp.f1 = 1;
    }
  }

  dispose() {
    this.ramp?.anim.cancel();
    this.spin?.cancel();
  }
}

/* ---------- Tonearm ---------- */

export interface ArmGeometry {
  /** Pivot and record centre, in plinth units. */
  pivot: [number, number];
  centre: [number, number];
  /** The stylus seen from the pivot with the arm at rest (pointing down). */
  tip: [number, number];
  /** Radii of the first and the last groove. */
  rOuter: number;
  rInner: number;
}

/** The arm angle (degrees, clockwise from rest) that puts the stylus at radius r. */
export function armAngleFor(g: ArmGeometry, r: number): number {
  const dist = (deg: number) => {
    const a = (deg * Math.PI) / 180;
    const x = g.pivot[0] + g.tip[0] * Math.cos(a) - g.tip[1] * Math.sin(a);
    const y = g.pivot[1] + g.tip[0] * Math.sin(a) + g.tip[1] * Math.cos(a);
    return Math.hypot(x - g.centre[0], y - g.centre[1]);
  };
  let lo = 0;
  let hi = 80;
  for (let i = 0; i < 40; i++) {
    const mid = (lo + hi) / 2;
    if (dist(mid) > r) lo = mid;
    else hi = mid;
  }
  return (lo + hi) / 2;
}

export type ArmPose = 'rest' | 'cued' | 'play';

export interface ArmPlan {
  pose: ArmPose;
  /** Where on the side the stylus is (0 lead-in, 1 run-out). */
  progress: number;
  /** Real milliseconds until the run-out at this speed (tracking), or 0. */
  remainingMs: number;
}

const SWING = 'cubic-bezier(0.45, 0, 0.25, 1)';

/**
 * Moves the arm (rotors: the arm and its shadow) and lifts it (lifters get
 * data-lifted, which a CSS transition shows).
 */
export class Tonearm {
  private anims: Animation[] = [];
  private pose: ArmPose = 'rest';
  private liftTimer = 0;
  private readonly start: number;
  private readonly end: number;

  constructor(
    private rotors: HTMLElement[],
    private lifters: HTMLElement[],
    g: ArmGeometry,
  ) {
    this.start = armAngleFor(g, g.rOuter);
    this.end = armAngleFor(g, g.rInner);
    for (const r of rotors) r.style.transform = 'rotate(0deg)';
    this.setLift(true);
  }

  private setLift(up: boolean) {
    for (const l of this.lifters) l.toggleAttribute('data-lifted', up);
  }

  private angleAt(p: number) {
    return this.start + (this.end - this.start) * Math.max(0, Math.min(1, p));
  }

  /** Stops where the arm is now. */
  private hold(): number {
    const now = angleOf(this.rotors[0]);
    for (const a of this.anims) a.cancel();
    this.anims = [];
    for (const r of this.rotors) r.style.transform = `rotate(${now}deg)`;
    return now;
  }

  private run(frames: Keyframe[], opts: KeyframeAnimationOptions) {
    const t = timelineNow();
    this.anims = this.rotors.map((r) => {
      const a = r.animate(frames, { fill: 'both', ...opts });
      a.startTime = t;
      return a;
    });
  }

  /** Goes to a plan; reduced motion jumps there. */
  apply(plan: ArmPlan, reduced: boolean) {
    window.clearTimeout(this.liftTimer);
    const was = this.pose;
    this.pose = plan.pose;
    const from = this.hold();
    const rot = (deg: number) => `rotate(${deg}deg)`;
    if (reduced) {
      const to = plan.pose === 'rest' ? 0 : this.angleAt(plan.progress);
      for (const r of this.rotors) r.style.transform = rot(to);
      this.setLift(plan.pose !== 'play');
      return;
    }
    if (plan.pose === 'rest') {
      this.setLift(true);
      if (Math.abs(from) > 0.05) this.run([{ transform: rot(from) }, { transform: rot(0) }], { duration: 1100, delay: 260, easing: SWING });
      return;
    }
    const target = this.angleAt(plan.progress);
    const far = Math.abs(target - from) > 1.2;
    const swing = far ? (was === 'rest' ? 1000 : 420) : 0;
    if (plan.pose === 'cued') {
      this.setLift(true);
      if (Math.abs(target - from) > 0.05) this.run([{ transform: rot(from) }, { transform: rot(target) }], { duration: Math.max(swing, 240), easing: SWING });
      return;
    }
    // Playing: swing over lifted, let the stylus down, then track inward
    // until the run-out (one animation; the drop is a held stretch).
    const drop = far ? 380 : 0;
    const track = plan.remainingMs > 0 ? Math.max(1, plan.remainingMs - swing - drop) : 0;
    if (far) {
      this.setLift(true);
      this.liftTimer = window.setTimeout(() => this.setLift(false), swing + 60);
    } else {
      this.setLift(false);
    }
    const total = swing + drop + track;
    if (total <= 0) {
      for (const r of this.rotors) r.style.transform = rot(target);
      return;
    }
    const frames: Keyframe[] = [];
    if (swing > 0) frames.push({ transform: rot(from), offset: 0, easing: SWING }, { transform: rot(target), offset: swing / total, easing: 'linear' });
    else frames.push({ transform: rot(target), offset: 0, easing: 'linear' });
    if (drop > 0) frames.push({ transform: rot(target), offset: (swing + drop) / total, easing: 'linear' });
    frames.push({ transform: rot(track > 0 ? this.end : target), offset: 1 });
    this.run(frames, { duration: total });
  }

  dispose() {
    window.clearTimeout(this.liftTimer);
    for (const a of this.anims) a.cancel();
  }
}
