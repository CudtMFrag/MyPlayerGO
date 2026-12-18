import React, { useEffect, useLayoutEffect, useRef } from 'react';
import { useT } from '../../i18n';
import { Glyph, Icon } from '../icons/Icon';
import { usePresence } from '../ui/Overlay';
import { cueDismiss, cueHover, cueMake, cueReveal, postCueRects, useCue, type CueRec, type CueRects } from './cueState';
import './ticket.css';

export interface HotRect {
  x: number;
  y: number;
  width: number;
  height: number;
}

/**
 * 生成观影票根, in the player's bottom-right corner as a film reaches its
 * end: one click makes the pass and the film plays on; then 已收入票夹 with
 * 查看 (the library window shows it). It goes by itself after a few
 * seconds and can be dismissed; it has the islands' material.
 *
 * surface 'layer' is the windowed player's popup layer: the prompt reports
 * where it is (onRect) so the layer takes the mouse there, and only while
 * it shows. 'overlay' is the full-screen controls, where lift raises it
 * above the bars while they show.
 */
export const TicketCue: React.FC<{ path: string; surface: 'layer' | 'overlay' | 'local'; lift?: number; onRect?: (r: HotRect | null) => void }> = ({ path, surface, lift = 0, onRect }) => {
  const tr = useT();
  const { rec, on } = useCue(path);
  const { mounted, state } = usePresence(on, 240);
  const last = useRef<CueRec | null>(null);
  if (on && rec) last.current = rec;
  const r = on ? rec : last.current;
  const ref = useRef<HTMLDivElement | null>(null);
  const onRectRef = useRef(onRect);
  onRectRef.current = onRect;
  const phase = r?.phase;

  // Where the layer must take the mouse: the prompt's laid-out box (not its
  // sliding entrance), reported while it shows and cleared as it goes.
  useLayoutEffect(() => {
    if (surface !== 'layer') return;
    const el = ref.current;
    const report = () => {
      const e = ref.current;
      if (!on || !e) {
        onRectRef.current?.(null);
        postCueRects({ card: null, buttons: [] });
        return;
      }
      const box = (n: HTMLElement) => {
        let x = 0;
        let y = 0;
        for (let p: HTMLElement | null = n; p; p = p.offsetParent as HTMLElement | null) {
          x += p.offsetLeft;
          y += p.offsetTop;
        }
        return { left: x, top: y, right: x + n.offsetWidth, bottom: y + n.offsetHeight };
      };
      const card = box(e);
      onRectRef.current?.({ x: Math.floor(card.left), y: Math.floor(card.top), width: Math.ceil(card.right - card.left), height: Math.ceil(card.bottom - card.top) });
      const buttons: CueRects['buttons'] = [];
      e.querySelectorAll<HTMLElement>('[data-cue-act]').forEach((b) => buttons.push({ act: b.dataset.cueAct as 'make' | 'view' | 'dismiss', r: box(b) }));
      postCueRects({ card, buttons });
    };
    report();
    if (!on || !el) return;
    const ro = new ResizeObserver(report);
    ro.observe(el);
    window.addEventListener('resize', report);
    return () => {
      ro.disconnect();
      window.removeEventListener('resize', report);
    };
  }, [surface, on, phase, mounted]);
  useEffect(
    () => () => {
      if (surface !== 'layer') return;
      onRectRef.current?.(null);
      postCueRects({ card: null, buttons: [] });
    },
    [surface],
  );

  if (!mounted || !r) return null;
  const made = phase === 'made';
  const label = made ? tr('ticket.cue.made') : phase === 'making' ? tr('ticket.cue.making') : phase === 'failed' ? tr('ticket.cue.failed') : tr('ticket.cue.make');
  return (
    <div
      ref={ref}
      className="tk-cue"
      data-state={state}
      data-phase={phase}
      data-surface={surface}
      style={{ '--cue-lift': `${-Math.round(lift)}px` } as React.CSSProperties}
      role="status"
      onPointerEnter={() => cueHover(path, true)}
      onPointerLeave={() => cueHover(path, false)}
      onPointerDown={(e) => e.stopPropagation()}
      onDoubleClick={(e) => e.stopPropagation()}
      onContextMenu={(e) => {
        e.preventDefault();
        e.stopPropagation();
      }}
    >
      <button type="button" className="tk-cue-main" data-cue-act={phase === 'offer' ? 'make' : undefined} disabled={phase !== 'offer'} onClick={() => cueMake(path)}>
        <span className="tk-cue-text">
          <span className="tk-cue-label">
            {made ? <Glyph name="check" size={14} strokeWidth={2.2} /> : phase === 'making' ? <span className="tk-cue-spin" aria-hidden /> : <Icon name="ticket" size={14} still color="currentColor" />}
            {label}
          </span>
          {r.title && <span className="tk-cue-title">{r.title}</span>}
        </span>
      </button>
      {made && r.canReveal && r.id && (
        <button type="button" className="tk-cue-view" data-cue-act="view" onClick={() => cueReveal(path)}>
          {tr('ticket.cue.view')}
        </button>
      )}
      <button type="button" className="tk-cue-x" data-cue-act="dismiss" aria-label={tr('ticket.cue.dismiss')} onClick={() => cueDismiss(path)}>
        <Glyph name="x" size={12} strokeWidth={2} />
      </button>
    </div>
  );
};
