import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';

/**
 * One tooltip for the whole page, driven by attributes:
 *
 *   <button data-tip="打开本地文件" data-tip-kbd="Ctrl O" data-tip-side="bottom">
 *
 * It waits a moment before the first tip, then — while the pointer travels
 * from one trigger to the next — glides to the new trigger and morphs its
 * width with the text cross-fading, instead of disappearing and fading in
 * again.
 */

export type TipSide = 'top' | 'bottom' | 'left' | 'right';

export interface TipRect {
  left: number;
  top: number;
  width: number;
  height: number;
  right: number;
  bottom: number;
}

export interface TipState {
  open: boolean;
  text: string;
  kbd: string;
  side: TipSide;
  rect: TipRect | null;
  gliding: boolean;
  /** Increments with every trigger change, to key swap animations. */
  seq: number;
}

export const CLOSED_TIP: TipState = { open: false, text: '', kbd: '', side: 'top', rect: null, gliding: false, seq: 0 };

const OPEN_DELAY = 480;
const GRACE = 420;
const CLOSE_DELAY = 70;

/** 'remote' tips belong to areas marked data-tip-mode="remote": the windowed
 * player's bars, whose tips float over the native picture, which only the
 * player's popup layer (another window) can draw on. */
export type TipScope = 'float' | 'remote';

/** A cut-off name (a .truncate element whose text doesn't fit) shows its
 * full text as a tip, unless it is inside an element with its own tip. */
function clippedText(el: Element): HTMLElement | null {
  const t = el.closest<HTMLElement>('.truncate');
  if (!t || t.closest('[data-tip],[data-tip-mode="remote"],[data-no-autotip]')) return null;
  if (t.scrollWidth <= t.clientWidth + 1) return null;
  return (t.textContent ?? '').trim() ? t : null;
}

const tipText = (el: HTMLElement) => el.dataset.tip || (el.classList.contains('truncate') ? (el.textContent ?? '').trim() : '');

/**
 * A native `title` would open the system's own tooltip next to ours (two
 * names at once): the first time the pointer comes near one, its text moves
 * to data-tip (unless the element already has its own tip, or a cut-off
 * name shows its text), and the attribute goes.
 */
function absorbTitles(el: Element) {
  for (let p: Element | null = el; p && p !== document.body; p = p.parentElement) {
    const title = p.getAttribute('title');
    if (title === null) continue;
    p.removeAttribute('title');
    // A title React sets again later (new text) replaces the tip it gave.
    if (p instanceof HTMLElement && (!p.dataset.tip || p.dataset.tipFromTitle) && title.trim() && !p.classList.contains('truncate')) {
      p.dataset.tip = title;
      p.dataset.tipFromTitle = '1';
    }
  }
}

function tipTarget(el: EventTarget | null, scope: TipScope = 'float'): HTMLElement | null {
  if (!(el instanceof Element)) return null;
  absorbTitles(el);
  const t = el.closest<HTMLElement>('[data-tip]');
  if (!t || !t.dataset.tip) return scope === 'float' ? clippedText(el) : null;
  if (t.matches(':disabled')) return null;
  const remote = Boolean(t.closest('[data-tip-mode="remote"]'));
  if ((scope === 'float') === remote) return null;
  return t;
}

function plainRect(r: DOMRect): TipRect {
  return { left: r.left, top: r.top, width: r.width, height: r.height, right: r.right, bottom: r.bottom };
}

/** Tracks which [data-tip] element the pointer (or keyboard focus) is on. */
export function useTipTracking(enabled = true, scope: TipScope = 'float'): TipState {
  const [state, setState] = useState<TipState>({
    open: false,
    text: '',
    kbd: '',
    side: 'top',
    rect: null,
    gliding: false,
    seq: 0,
  });
  const current = useRef<HTMLElement | null>(null);
  const openTimer = useRef<number>(0);
  const closeTimer = useRef<number>(0);
  const closedAt = useRef(0);
  const isOpen = useRef(false);
  const suppressed = useRef<HTMLElement | null>(null);

  useEffect(() => {
    if (!enabled) return;
    const show = (el: HTMLElement, glide: boolean) => {
      isOpen.current = true;
      setState((s) => ({
        open: true,
        text: tipText(el),
        kbd: el.dataset.tipKbd ?? '',
        side: (el.dataset.tipSide as TipSide) || (el.dataset.tip ? 'top' : 'bottom'),
        rect: plainRect(el.getBoundingClientRect()),
        gliding: glide,
        seq: s.seq + 1,
      }));
    };
    const hide = () => {
      if (isOpen.current) closedAt.current = performance.now();
      isOpen.current = false;
      current.current = null;
      setState((s) => (s.open ? { ...s, open: false } : s));
    };

    const enter = (el: HTMLElement) => {
      window.clearTimeout(closeTimer.current);
      if (current.current === el) return;
      if (suppressed.current === el) return;
      suppressed.current = null;
      current.current = el;
      window.clearTimeout(openTimer.current);
      const warm = isOpen.current || performance.now() - closedAt.current < GRACE;
      if (warm) {
        show(el, isOpen.current);
      } else {
        openTimer.current = window.setTimeout(() => {
          if (current.current === el && el.isConnected) show(el, false);
        }, Number(el.dataset.tipDelay ?? OPEN_DELAY));
      }
    };

    const leave = () => {
      window.clearTimeout(openTimer.current);
      window.clearTimeout(closeTimer.current);
      closeTimer.current = window.setTimeout(hide, CLOSE_DELAY);
    };

    const onOver = (e: PointerEvent) => {
      if (e.pointerType && e.pointerType !== 'mouse') return;
      const t = tipTarget(e.target, scope);
      if (t) enter(t);
      else if (current.current) leave();
    };
    const onOut = (e: PointerEvent) => {
      const to = tipTarget(e.relatedTarget, scope);
      if (!to) {
        if (suppressed.current && !(e.relatedTarget instanceof Node && suppressed.current.contains(e.relatedTarget))) {
          suppressed.current = null;
        }
        if (current.current) leave();
      }
    };
    const onDown = (e: PointerEvent) => {
      const t = tipTarget(e.target, scope);
      window.clearTimeout(openTimer.current);
      suppressed.current = t;
      closedAt.current = 0;
      isOpen.current = false;
      current.current = null;
      setState((s) => (s.open ? { ...s, open: false } : s));
    };
    const onFocus = (e: FocusEvent) => {
      const t = tipTarget(e.target, scope);
      if (t && t.matches(':focus-visible')) {
        current.current = t;
        show(t, isOpen.current);
      }
    };
    const onBlur = () => {
      if (current.current && !current.current.matches(':hover')) hide();
    };
    const onScroll = () => {
      window.clearTimeout(openTimer.current);
      if (isOpen.current) hide();
    };

    document.addEventListener('pointerover', onOver, true);
    document.addEventListener('pointerout', onOut, true);
    document.addEventListener('pointerdown', onDown, true);
    document.addEventListener('focusin', onFocus, true);
    document.addEventListener('focusout', onBlur, true);
    document.addEventListener('wheel', onScroll, { capture: true, passive: true });
    window.addEventListener('blur', hide);
    return () => {
      document.removeEventListener('pointerover', onOver, true);
      document.removeEventListener('pointerout', onOut, true);
      document.removeEventListener('pointerdown', onDown, true);
      document.removeEventListener('focusin', onFocus, true);
      document.removeEventListener('focusout', onBlur, true);
      document.removeEventListener('wheel', onScroll, true);
      window.removeEventListener('blur', hide);
      window.clearTimeout(openTimer.current);
      window.clearTimeout(closeTimer.current);
    };
  }, [enabled, scope]);

  return state;
}

/** The floating tooltip of a page. */
export const TooltipLayer: React.FC = () => <TooltipView tip={useTipTracking(true)} />;

/** Draws a tooltip state; also used by the player's popup layer, which
 * gets the state from the player window. */
export const TooltipView: React.FC<{ tip: TipState }> = ({ tip }) => {
  const layerRef = useRef<HTMLDivElement | null>(null);
  const measureRef = useRef<HTMLDivElement | null>(null);
  const [box, setBox] = useState<{ x: number; y: number; w: number } | null>(null);
  const [instant, setInstant] = useState(true);
  // The player's popup layer is resized after it gets a tip: place again.
  const [vpSeq, setVpSeq] = useState(0);
  useEffect(() => {
    const on = () => setVpSeq((n) => n + 1);
    window.addEventListener('resize', on);
    // The CJK font loads on first use: a tip measured before it came in was
    // too narrow for its text ("回到 Jellyfin 首…").
    document.fonts?.addEventListener?.('loadingdone', on);
    return () => {
      window.removeEventListener('resize', on);
      document.fonts?.removeEventListener?.('loadingdone', on);
    };
  }, []);

  useLayoutEffect(() => {
    if (!tip.rect || !measureRef.current) return;
    const m = measureRef.current;
    const w = Math.ceil(m.getBoundingClientRect().width) + 1;
    const h = 28;
    const r = tip.rect;
    const gap = 8;
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    let side = tip.side;
    if (side === 'top' && r.top - h - gap < 4) side = 'bottom';
    else if (side === 'bottom' && r.bottom + h + gap > vh - 4) side = 'top';
    else if (side === 'right' && r.right + w + gap > vw - 4) side = 'left';
    else if (side === 'left' && r.left - w - gap < 4) side = 'right';
    let x = 0;
    let y = 0;
    if (side === 'top' || side === 'bottom') {
      x = r.left + r.width / 2 - w / 2;
      y = side === 'top' ? r.top - h - gap : r.bottom + gap;
    } else {
      y = r.top + r.height / 2 - h / 2;
      x = side === 'right' ? r.right + gap : r.left - w - gap;
    }
    x = Math.max(6, Math.min(vw - w - 6, x));
    y = Math.max(6, Math.min(vh - h - 6, y));
    setInstant(!tip.gliding);
    setBox({ x: Math.round(x), y: Math.round(y), w });
  }, [tip.rect, tip.text, tip.kbd, tip.side, tip.gliding, tip.seq, vpSeq]);

  const content = (
    <>
      <span>{tip.text}</span>
      {tip.kbd && <span className="tip-kbd t-mono">{tip.kbd}</span>}
    </>
  );

  return (
    <>
      <div
        ref={measureRef}
        aria-hidden="true"
        className="tip-box"
        style={{ position: 'fixed', left: -9999, top: -9999, visibility: 'hidden', width: 'auto' }}
      >
        {content}
      </div>
      <div
        ref={layerRef}
        role="tooltip"
        className="tip-layer"
        data-state={tip.open && box ? 'open' : 'closed'}
        data-gliding={!instant}
        style={
          {
            '--x': `${box?.x ?? 0}px`,
            '--y': `${box?.y ?? 0}px`,
          } as React.CSSProperties
        }
      >
        <div className="tip-box" style={{ width: box?.w }}>
          <span key={tip.seq} className="tip-text">
            {content}
          </span>
        </div>
      </div>
    </>
  );
};
