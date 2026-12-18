import React, { useEffect, useLayoutEffect, useReducer, useRef } from 'react';
import { useT, type MessageKey } from '../../i18n';
import { Glyph, Icon } from '../icons/Icon';
import { usePresence } from '../ui/Overlay';
import { useCue } from '../ticket/cueState';
import type { PlayerController } from './usePlayer';
import { AUTO_NOTICE_MS, autoRemaining, pillCancelAuto, pillDismiss, pillHover, pillSkip, postPillRect, usePill, type PillRec, type SkipKind } from './skipState';
import './skip.css';

export interface SkipHotRect {
  x: number;
  y: number;
  width: number;
  height: number;
}

const LABEL: Record<SkipKind, MessageKey> = { intro: 'skip.intro', recap: 'skip.recap', outro: 'skip.outro', preview: 'skip.preview' };
const DONE: Record<SkipKind, MessageKey> = { intro: 'skip.skippedIntro', recap: 'skip.skippedRecap', outro: 'skip.skippedOutro', preview: 'skip.skippedPreview' };
const SOON: Record<SkipKind, MessageKey> = { intro: 'skip.soonIntro', recap: 'skip.soonRecap', outro: 'skip.soonOutro', preview: 'skip.soonPreview' };
const RING = 2 * Math.PI * 9;

/**
 * 跳过片头 / 跳过片尾 / 下一集: a pill in the player's bottom-right corner
 * while the playhead is in an episode's intro or outro, in the islands'
 * material. S does the same while it shows.
 *
 * surface 'layer' is the windowed player's popup layer: the pill reports
 * where it is (onRect) so the layer takes the mouse there, only while it
 * shows. 'overlay' is the full-screen controls (lift raises it above the
 * bars while they show); 'local' the browser preview.
 */
export const SkipButton: React.FC<{ ctl: PlayerController; surface: 'layer' | 'overlay' | 'local'; lift?: number; onRect?: (r: SkipHotRect | null) => void }> = ({ ctl, surface, lift = 0, onRect }) => {
  const tr = useT();
  const path = ctl.snap.path;
  const { rec, on } = usePill(path);
  const { mounted, state } = usePresence(on, 200);
  const last = useRef<PillRec | null>(null);
  if (on && rec) last.current = rec;
  const r = on ? rec : last.current;
  const ref = useRef<HTMLDivElement | null>(null);
  const onRectRef = useRef(onRect);
  onRectRef.current = onRect;
  // 生成观影票根 in the same corner: the pill sits above it.
  const cueOn = useCue(path).on;
  const cueH = cueOn ? (document.querySelector<HTMLElement>('.tk-cue')?.offsetHeight ?? 63) + 10 : 0;
  // 即将跳过: the countdown redraws a few times a second while it runs.
  const counting = Boolean(r && r.autoLeft !== undefined);
  const [, tick] = useReducer((x: number) => x + 1, 0);
  useEffect(() => {
    if (!counting) return;
    const t = window.setInterval(tick, 200);
    return () => window.clearInterval(t);
  }, [counting]);
  const left = counting ? autoRemaining(r) : -1;
  const label = r ? (r.done ? tr(DONE[r.kind]) : counting ? tr(r.next ? 'skip.soonNext' : SOON[r.kind]) : r.next ? tr('skip.next') : tr(LABEL[r.kind])) : '';

  // Where the layer must take the mouse: the pill's laid-out box (not its
  // entrance animation), while it shows; cleared as it goes.
  useLayoutEffect(() => {
    if (surface !== 'layer') return;
    const report = () => {
      const e = ref.current;
      if (!on || !e) {
        onRectRef.current?.(null);
        postPillRect(null);
        return;
      }
      let x = 0;
      let y = 0;
      for (let p: HTMLElement | null = e; p; p = p.offsetParent as HTMLElement | null) {
        x += p.offsetLeft;
        y += p.offsetTop;
      }
      // The lift is a translate (not in offsetTop).
      y -= cueH;
      onRectRef.current?.({ x: Math.floor(x), y: Math.floor(y), width: Math.ceil(e.offsetWidth), height: Math.ceil(e.offsetHeight) });
      postPillRect({ left: x, top: y, right: x + e.offsetWidth, bottom: y + e.offsetHeight });
    };
    report();
    if (!on || !ref.current) return;
    const ro = new ResizeObserver(report);
    ro.observe(ref.current);
    window.addEventListener('resize', report);
    return () => {
      ro.disconnect();
      window.removeEventListener('resize', report);
    };
  }, [surface, on, mounted, label, cueH, counting]);
  useEffect(
    () => () => {
      if (surface !== 'layer') return;
      onRectRef.current?.(null);
      postPillRect(null);
    },
    [surface],
  );

  if (!mounted || !r) return null;
  return (
    <div
      ref={ref}
      className="skip-pill"
      data-state={state}
      data-surface={surface}
      data-done={r.done || undefined}
      data-auto={counting || undefined}
      style={{ '--skip-lift': `${-Math.round(lift + cueH)}px` } as React.CSSProperties}
      onPointerEnter={() => pillHover(path, true)}
      onPointerLeave={() => pillHover(path, false)}
      onPointerDown={(e) => e.stopPropagation()}
      onDoubleClick={(e) => e.stopPropagation()}
      onContextMenu={(e) => {
        e.preventDefault();
        e.stopPropagation();
        pillDismiss(path);
      }}
    >
      <button type="button" className="skip-pill-btn" onClick={() => pillSkip(ctl, path)} data-tip={counting ? tr('skip.soonTip') : undefined}>
        {counting ? (
          // The seconds left, in a ring that empties as they run out.
          <span className="skip-pill-ring" aria-hidden>
            <svg width="22" height="22" viewBox="0 0 22 22">
              <circle cx="11" cy="11" r="9" className="skip-pill-ring-track" />
              <circle cx="11" cy="11" r="9" className="skip-pill-ring-bar" style={{ strokeDasharray: RING, strokeDashoffset: RING * (1 - left / AUTO_NOTICE_MS) }} />
            </svg>
            <span>{Math.max(1, Math.ceil(left / 1000))}</span>
          </span>
        ) : r.done ? (
          <Glyph name="check" size={14} strokeWidth={2.2} />
        ) : (
          <Icon name="skip-forward" size={15} still color="currentColor" />
        )}
        <span className="skip-pill-label">{label}</span>
        {r.done ? <span className="skip-pill-undo">{tr('skip.undo')}</span> : counting ? null : <kbd className="skip-pill-kbd">S</kbd>}
      </button>
      {counting && (
        <button type="button" className="skip-pill-cancel" onClick={() => pillCancelAuto(path)}>
          {tr('common.cancel')}
        </button>
      )}
    </div>
  );
};
