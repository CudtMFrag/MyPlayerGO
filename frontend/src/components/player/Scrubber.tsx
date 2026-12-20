import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useTicker, type PlaybackClock, type PlayerController } from './usePlayer';
import type { ScrubPreview } from './popupLayer';
import { useT } from '../../i18n';

export function fmtTime(sec: number): string {
  if (!Number.isFinite(sec) || sec < 0) sec = 0;
  const s = Math.floor(sec % 60);
  const m = Math.floor((sec / 60) % 60);
  const h = Math.floor(sec / 3600);
  const mm = String(m).padStart(h > 0 ? 2 : 1, '0');
  return h > 0 ? `${h}:${mm}:${String(s).padStart(2, '0')}` : `${mm}:${String(s).padStart(2, '0')}`;
}

/** Bytes a second, as people read network speed. */
export function fmtNetSpeed(bps: number): string {
  if (!bps || bps < 1) return '0 KB/s';
  if (bps >= 1024 * 1024) return `${(bps / 1024 / 1024).toFixed(bps >= 100 * 1024 * 1024 ? 0 : 1)} MB/s`;
  return `${Math.max(1, Math.round(bps / 1024))} KB/s`;
}

export function chapterAt(chapters: { title: string; time: number }[], t: number): number {
  let idx = -1;
  for (let i = 0; i < chapters.length; i++) if (chapters[i].time <= t + 0.01) idx = i;
  return idx;
}

/* ---------- Rolling digits ---------- */

const ROLL_MS = 360;
const ROLL_EASE = 'cubic-bezier(0.22, 1, 0.36, 1)';

/**
 * Text whose changed characters roll with a blur when `animate` says so
 * (a seek the user made: up when going forward, down when going back), and
 * simply change otherwise. Writes the DOM directly; no re-render per tick.
 */
function writeRolling(root: HTMLElement, text: string, dir: 0 | 1 | -1) {
  const cells = Array.from(root.children) as HTMLElement[];
  const same = cells.length === text.length && cells.every((c, i) => (/\d/.test(c.dataset.ch ?? '') ? /\d/.test(text[i]) : c.dataset.ch === text[i]));
  if (!same) {
    root.replaceChildren(
      ...Array.from(text).map((ch) => {
        const s = document.createElement('span');
        s.className = 'roll-cell';
        s.dataset.ch = ch;
        s.textContent = ch;
        return s;
      }),
    );
    if (dir !== 0) root.animate([{ opacity: 0.4, filter: 'blur(3px)' }, { opacity: 1, filter: 'blur(0)' }], { duration: ROLL_MS, easing: ROLL_EASE });
    return;
  }
  let k = 0;
  for (let i = 0; i < text.length; i++) {
    const cell = cells[i];
    const ch = text[i];
    if (cell.dataset.ch === ch) continue;
    const old = cell.dataset.ch ?? '';
    cell.dataset.ch = ch;
    if (dir === 0) {
      cell.textContent = ch;
      continue;
    }
    // The old character leaves while the new one arrives, both blurred.
    const incoming = document.createElement('span');
    incoming.className = 'roll-in';
    incoming.textContent = ch;
    const ghost = document.createElement('span');
    ghost.className = 'roll-ghost';
    ghost.textContent = old;
    cell.replaceChildren(incoming, ghost);
    const delay = k * 22;
    k += 1;
    const away = dir > 0 ? '-0.62em' : '0.62em';
    const from = dir > 0 ? '0.62em' : '-0.62em';
    incoming.animate(
      [
        { transform: `translateY(${from})`, opacity: 0, filter: 'blur(4px)' },
        { transform: 'translateY(0)', opacity: 1, filter: 'blur(0)' },
      ],
      { duration: ROLL_MS, delay, easing: ROLL_EASE, fill: 'backwards' },
    );
    ghost
      .animate(
        [
          { transform: 'translateY(0)', opacity: 1, filter: 'blur(0)' },
          { transform: `translateY(${away})`, opacity: 0, filter: 'blur(4px)' },
        ],
        { duration: ROLL_MS, delay, easing: ROLL_EASE, fill: 'both' },
      )
      .finished.then(
        () => ghost.remove(),
        () => ghost.remove(),
      );
  }
}

/** A clock readout: the playhead (or what's left), rolling on manual seeks. */
export const ClockText: React.FC<{
  clock: PlaybackClock;
  remaining?: boolean;
  /** While set (dragging the bar), shows this time instead, without rolling. */
  override?: React.MutableRefObject<number | null>;
  className?: string;
  onClick?: () => void;
  title?: string;
}> = ({ clock, remaining, override, className = '', onClick, title }) => {
  const ref = useRef<HTMLSpanElement | null>(null);
  const seenJump = useRef(clock.jumpSeq);
  const render = () => {
    const el = ref.current;
    if (!el) return;
    const ov = override?.current ?? null;
    const t = ov ?? clock.now();
    const text = remaining ? `-${fmtTime(Math.max(0, clock.duration - t))}` : fmtTime(t);
    let dir: 0 | 1 | -1 = 0;
    if (ov === null && clock.jumpSeq !== seenJump.current) {
      seenJump.current = clock.jumpSeq;
      dir = (remaining ? -clock.jumpDir : clock.jumpDir) as 1 | -1;
    } else if (ov !== null) {
      seenJump.current = clock.jumpSeq;
    }
    writeRolling(el, text, dir);
  };
  useTicker(render);
  useEffect(() => clock.subscribe(render));
  return <span ref={ref} onClick={onClick} title={title} className={`clock-text ${className}`} />;
};

/* ---------- Scrubber ---------- */

const FILL_EASE = 'cubic-bezier(0.22, 1, 0.36, 1)';

/** The scale a transform: scaleX(...) element is drawn at right now. */
function drawnScale(el: HTMLElement): number | null {
  const m = getComputedStyle(el).transform;
  if (m === 'none') return 1;
  if (!m.startsWith('matrix(')) return null;
  const v = parseFloat(m.slice(7));
  return Number.isFinite(v) ? v : null;
}

/**
 * How the fill moves: one compositor animation along a path of
 * (milliseconds, scale) points, replaced only when the playhead leaves it
 * (a seek, pause, a speed change, a correction from mpv). While playing the
 * path runs to the end of the file, so the edge glides with no work from
 * the page between corrections.
 */
class FillMotion {
  private anim: Animation | null = null;
  private start = 0;
  private pts: [number, number][] = [[0, 0]];

  /** Where the path puts the edge at time now (performance.now()). */
  at(now: number): number {
    const e = now - this.start;
    const p = this.pts;
    if (e <= p[0][0]) return p[0][1];
    for (let i = 1; i < p.length; i++) {
      if (e <= p[i][0]) {
        const [x0, y0] = p[i - 1];
        const [x1, y1] = p[i];
        return y0 + (y1 - y0) * ((e - x0) / (x1 - x0 || 1));
      }
    }
    return p[p.length - 1][1];
  }

  /** Follows pts from now; the first stretch eases out when ease is set.
   * The last stretch of a longer path moves in whole device pixels (px =
   * the rail's width in them): between steps nothing changes, so the
   * compositor has nothing to redraw (a film creeps a pixel every few
   * seconds; a smooth animation redrew every frame for nothing). */
  run(el: HTMLElement, now: number, pts: [number, number][], ease: boolean, px = 0) {
    this.anim?.cancel();
    this.anim = null;
    this.start = now;
    this.pts = pts;
    const total = pts[pts.length - 1][0];
    el.style.transform = `scaleX(${pts[pts.length - 1][1]})`;
    if (total <= 0) return;
    const last = pts.length - 2;
    const frames = pts.map(([x, y], i) => {
      let easing = i === 0 && ease ? FILL_EASE : 'linear';
      if (i === last && i > 0 && px > 0) {
        const n = Math.round(Math.abs(pts[i + 1][1] - y) * px);
        if (n >= 1) easing = `steps(${n}, jump-end)`;
      }
      return { offset: x / total, transform: `scaleX(${y})`, easing };
    });
    this.anim = el.animate(frames, { duration: total, fill: 'forwards' });
  }

  stop() {
    this.anim?.cancel();
    this.anim = null;
  }
}

interface ScrubberProps {
  ctl: PlayerController;
  /** The hover preview (time bubble over the bar); null when it goes. */
  onPreview: (p: ScrubPreview | null) => void;
}

/**
 * A flat line, no knob (Apple Music's): it thickens under the pointer, which
 * also lights the stretch up to where it points; the time bubble comes out
 * of the bar at that spot. Manual seeks roll the digits.
 */
export const Scrubber: React.FC<ScrubberProps> = ({ ctl, onPreview }) => {
  const tr = useT();
  const trackRef = useRef<HTMLDivElement | null>(null);
  const railRef = useRef<HTMLDivElement | null>(null);
  const fillRef = useRef<HTMLDivElement | null>(null);
  const bufRef = useRef<HTMLDivElement | null>(null);
  const hoverRef = useRef<HTMLDivElement | null>(null);
  const ctlRef = useRef(ctl);
  ctlRef.current = ctl;
  const dragTime = useRef<number | null>(null);
  const [hovering, setHovering] = useState(false);
  const [dragging, setDragging] = useState(false);
  const [showRemaining, setShowRemaining] = useState(true);
  const lastJump = useRef(ctl.clock.jumpSeq);
  const lastMode = useRef('');
  const lastBuf = useRef(-1);
  const motion = useRef<FillMotion | null>(null);
  if (!motion.current) motion.current = new FillMotion();
  const clock = ctl.clock;
  const duration = ctl.snap.duration;
  useEffect(() => () => motion.current?.stop(), []);

  // Called by the ticker and on every clock change, but it only replaces the
  // fill's animation when the drawn edge is off the playhead by a device
  // pixel or more, or the motion changes (playing, paused, dragged, a seek).
  // Stepping the fill a quarter second at a time made it move in jerks.
  const paint = () => {
    const fill = fillRef.current;
    const m = motion.current;
    if (!fill || !m) return;
    const now = performance.now();
    const d = clock.duration;
    const drag = dragTime.current;
    const t = drag ?? clock.now(now);
    const p = d > 0 ? Math.max(0, Math.min(1, t / d)) : 0;
    const jumped = clock.jumpSeq !== lastJump.current;
    lastJump.current = clock.jumpSeq;
    const running = drag === null && clock.running && d > 0 && p < 1;
    const mode = drag !== null ? 'drag' : running ? `run ${clock.rate} ${d}` : 'still';
    // (The width is kept by a ResizeObserver: reading offsetWidth here,
    // after the clock's text changed, forced a layout four times a second.)
    const w = railW.current * (window.devicePixelRatio || 1);
    const buf = d > 0 ? Math.min(1, clock.cacheEnd / d) : 0;
    if (bufRef.current && Math.abs(buf - lastBuf.current) * w >= 1) {
      bufRef.current.style.transform = `scaleX(${buf})`;
      lastBuf.current = buf;
    }
    if (!jumped && mode === lastMode.current && Math.abs(m.at(now) - p) * w < 1.5) return;
    lastMode.current = mode;
    const cur = drawnScale(fill) ?? m.at(now);
    // A seek, a drag or a big correction glides over; a small one is taken
    // up while moving on.
    const glide = jumped || drag !== null || Math.abs(cur - p) * w > 24;
    if (!running) {
      m.run(fill, now, glide ? [[0, cur], [120, p]] : [[0, p]], glide);
      return;
    }
    const v = clock.rate / 1000 / d; // scale per millisecond
    const lead = glide ? 120 : 400;
    const end = Math.max(lead + 1, (1 - p) / v);
    m.run(fill, now, [[0, cur], [lead, p + v * lead], [end, 1]], glide, w);
  };
  const railW = useRef(1000);
  useEffect(() => {
    const el = railRef.current;
    if (!el) return;
    railW.current = el.offsetWidth || 1000;
    const ro = new ResizeObserver(() => (railW.current = el.offsetWidth || 1000));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  useTicker(paint);
  useEffect(() => clock.subscribe(paint));

  const timeAt = (clientX: number) => {
    const r = trackRef.current!.getBoundingClientRect();
    const f = Math.max(0, Math.min(1, (clientX - r.left) / r.width));
    return { t: f * (clock.duration || duration), f, x: r.left + f * r.width };
  };

  const preview = (clientX: number) => {
    const { t, f, x } = timeAt(clientX);
    if (hoverRef.current) hoverRef.current.style.transform = `scaleX(${f})`;
    const rail = railRef.current!.getBoundingClientRect();
    const chs = ctlRef.current.snap.chapters;
    const ci = chapterAt(chs, t);
    onPreview({ x, railTop: rail.top, time: t, chapter: ci >= 0 ? chs[ci]?.title ?? '' : '', duration: clock.duration });
    return t;
  };

  const onMove = (e: React.PointerEvent) => {
    if (!duration) return;
    const t = preview(e.clientX);
    if (dragging) {
      dragTime.current = t;
      paint();
      ctl.seek(t, true);
    }
  };

  const onDown = (e: React.PointerEvent) => {
    if (!duration || e.button !== 0) return;
    (e.currentTarget as Element).setPointerCapture(e.pointerId);
    const { t } = timeAt(e.clientX);
    dragTime.current = t;
    setDragging(true);
    paint();
  };

  const onUp = (e: React.PointerEvent) => {
    if (!dragging) return;
    const { t } = timeAt(e.clientX);
    dragTime.current = null;
    setDragging(false);
    ctl.seek(t, false);
    const r = trackRef.current?.getBoundingClientRect();
    if (r && (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top - 8 || e.clientY > r.bottom + 8)) {
      setHovering(false);
      onPreview(null);
    }
  };

  useLayoutEffect(() => {
    paint();
  });

  const chapters = ctl.snap.chapters.filter((c) => c.time > 0.5 && (!duration || c.time < duration - 0.5));
  const active = hovering || dragging;

  return (
    <div className="scrub flex items-center gap-3" data-active={active}>
      <ClockText clock={clock} override={dragTime} className="w-[58px] shrink-0 pl-1 text-[12px] text-white/85" />
      <div
        ref={trackRef}
        role="slider"
        aria-label={tr('player.scrubber.progressAria')}
        aria-valuemin={0}
        aria-valuemax={Math.round(duration)}
        tabIndex={0}
        className="scrub-track app-no-drag relative h-[22px] flex-1"
        onPointerEnter={(e) => {
          setHovering(true);
          if (duration) preview(e.clientX);
        }}
        onPointerMove={onMove}
        onPointerLeave={() => {
          if (!dragging) {
            setHovering(false);
            onPreview(null);
          }
        }}
        onPointerDown={onDown}
        onPointerUp={onUp}
      >
        <div ref={railRef} className="scrub-rail">
          <div ref={bufRef} className="scrub-buf" />
          <div ref={hoverRef} className="scrub-hover" />
          <div ref={fillRef} className="scrub-fill" />
          {duration > 0 &&
            chapters.map((c) => <span key={c.time} className="scrub-gap" style={{ left: `${(c.time / duration) * 100}%` }} />)}
        </div>
      </div>
      <ClockText
        clock={clock}
        remaining={showRemaining}
        override={dragTime}
        onClick={() => setShowRemaining((v) => !v)}
        title={showRemaining ? tr('player.scrubber.showTotal') : tr('player.scrubber.showRemaining')}
        className="w-[58px] shrink-0 pr-1 text-right text-[12px] text-white/55 hover:text-white/85"
      />
    </div>
  );
};

/* ---------- Flat slider (volume) ---------- */

/** The scrubber's look for a value: flat, no knob, thickens under the pointer. */
export const FlatSlider: React.FC<{
  value: number;
  max: number;
  onChange: (v: number) => void;
  ariaLabel: string;
  tip?: string;
  className?: string;
}> = ({ value, max, onChange, ariaLabel, tip, className = '' }) => {
  const ref = useRef<HTMLDivElement | null>(null);
  const [drag, setDrag] = useState(false);
  const valueAt = (x: number) => {
    const r = ref.current!.getBoundingClientRect();
    return Math.round(Math.max(0, Math.min(1, (x - r.left) / r.width)) * max);
  };
  return (
    <div
      ref={ref}
      role="slider"
      aria-label={ariaLabel}
      aria-valuemin={0}
      aria-valuemax={max}
      aria-valuenow={value}
      tabIndex={0}
      data-tip={tip}
      data-active={drag || undefined}
      className={`flat-slider app-no-drag relative h-[22px] ${className}`}
      onPointerDown={(e) => {
        if (e.button !== 0) return;
        e.currentTarget.setPointerCapture(e.pointerId);
        setDrag(true);
        onChange(valueAt(e.clientX));
      }}
      onPointerMove={(e) => drag && onChange(valueAt(e.clientX))}
      onPointerUp={() => setDrag(false)}
      onKeyDown={(e) => {
        if (e.key === 'ArrowRight' || e.key === 'ArrowUp') onChange(Math.min(max, value + 5));
        if (e.key === 'ArrowLeft' || e.key === 'ArrowDown') onChange(Math.max(0, value - 5));
      }}
    >
      <div className="scrub-rail">
        <div className="scrub-fill" style={{ transform: `scaleX(${max > 0 ? value / max : 0})`, transition: drag ? 'none' : undefined }} />
      </div>
    </div>
  );
};
