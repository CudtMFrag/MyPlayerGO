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
  const lastPct = useRef(-1);
  const lastJump = useRef(ctl.clock.jumpSeq);
  const clock = ctl.clock;
  const duration = ctl.snap.duration;

  // The fill moves a few pixels a second at most; four updates a second with
  // a matching linear transition look continuous and cost next to nothing.
  const paint = () => {
    const fill = fillRef.current;
    if (!fill) return;
    const d = clock.duration;
    const t = dragTime.current ?? clock.now();
    const p = d > 0 ? Math.max(0, Math.min(1, t / d)) : 0;
    const jumped = clock.jumpSeq !== lastJump.current;
    lastJump.current = clock.jumpSeq;
    // Repaint only when the fill's edge moves a whole device pixel: a long
    // film creeps under a pixel a second, and an idle bar costs nothing.
    // (The width is kept by a ResizeObserver: reading offsetWidth here,
    // after the clock's text changed, forced a layout four times a second.)
    const w = railW.current * (window.devicePixelRatio || 1);
    if (!jumped && dragTime.current === null && Math.abs(p - lastPct.current) * w < 1) return;
    const continuous = dragTime.current === null && !jumped && clock.running && p > lastPct.current && (p - lastPct.current) * w < 12;
    fill.style.transition = continuous ? 'transform 250ms linear' : 'transform 120ms var(--ease-out)';
    fill.style.transform = `scaleX(${p})`;
    lastPct.current = p;
    if (bufRef.current) bufRef.current.style.transform = `scaleX(${d > 0 ? Math.min(1, clock.cacheEnd / d) : 0})`;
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
    lastPct.current = -1;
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
        onKeyDown={(e) => {
          if (e.key === 'ArrowRight') ctl.seekBy(5);
          if (e.key === 'ArrowLeft') ctl.seekBy(-5);
        }}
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
