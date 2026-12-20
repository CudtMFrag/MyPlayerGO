import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useT } from '../../i18n';
import { IconButton } from './Primitives';

/** Keeps something mounted while it animates out. */
/** The blur behind a dialog: light at the window's edges, deepening toward
 * its middle (shared by dialogs and the drop guide). */
export const ScrimBlur: React.FC<{ closing?: boolean; onClick?: () => void }> = ({ closing = false, onClick }) => (
  <div className="scrim-blur" data-state={closing ? 'closed' : 'open'} onClick={onClick}>
    <span />
    <span />
    <span />
    <span />
  </div>
);

export function usePresence(open: boolean, exitMs = 220) {
  const [mounted, setMounted] = useState(open);
  const [state, setState] = useState<'open' | 'closed'>(open ? 'open' : 'closed');
  useEffect(() => {
    if (open) {
      setMounted(true);
      setState('open');
      return;
    }
    setState('closed');
    const t = window.setTimeout(() => setMounted(false), exitMs);
    return () => window.clearTimeout(t);
  }, [open, exitMs]);
  return { mounted, state };
}

/* ---------- Sheet: a centred dialog ---------- */

interface SheetProps {
  open: boolean;
  onClose: () => void;
  title?: React.ReactNode;
  subtitle?: React.ReactNode;
  width?: number;
  children: React.ReactNode;
  footer?: React.ReactNode;
  leading?: React.ReactNode;
  /** Close on Escape and backdrop click (default true). */
  dismissible?: boolean;
  /** The subtitle on its own line under the title row (with a small back
   * button as leading), rather than beside the leading icon. */
  subtitleBelow?: boolean;
}

export const Sheet: React.FC<SheetProps> = (props) => {
  const t = useT();
  const { open, onClose, dismissible = true } = props;
  const { mounted, state } = usePresence(open, 240);
  const panelRef = useRef<HTMLDivElement | null>(null);
  // Closing shows what the sheet last showed open, at its width: its owner
  // usually resets the state behind it on close (a mode, a selection),
  // which would redraw another sheet (or resize this one) while it
  // animates out.
  const shown = useRef(props);
  if (open) shown.current = props;
  const { title, subtitle, children, footer, leading, width = 520, subtitleBelow = false } = open ? props : shown.current;

  useEffect(() => {
    if (!open || !dismissible) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.stopPropagation();
        onClose();
      }
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, [open, dismissible, onClose]);

  useEffect(() => {
    if (open) {
      const t = window.setTimeout(() => {
        panelRef.current?.querySelector<HTMLElement>('[data-autofocus]')?.focus();
      }, 60);
      return () => window.clearTimeout(t);
    }
  }, [open]);

  if (!mounted) return null;
  const closing = state === 'closed';
  return createPortal(
    <div className="fixed inset-0 z-[200] flex items-center justify-center p-6">
      <ScrimBlur closing={closing} onClick={dismissible ? onClose : undefined} />
      <div
        ref={panelRef}
        role="dialog"
        aria-modal="true"
        className="relative flex max-h-full w-full flex-col overflow-hidden"
        style={{
          maxWidth: width,
          borderRadius: 18,
          background: 'var(--bg-raised)',
          boxShadow: 'var(--shadow-float)',
          animation: `${closing ? 'sheet-out var(--dur-2) var(--ease-in)' : 'sheet-in var(--dur-4) var(--ease-spring)'} both`,
        }}
      >
        {(title || leading) && !subtitleBelow && (
          <div className="flex shrink-0 items-start gap-3 px-5 pt-5 pb-3">
            {leading}
            <div className="min-w-0 flex-1 pt-0.5">
              {title && <div className="t-lg font-semibold">{title}</div>}
              {subtitle && (
                <div className="t-xs mt-1" style={{ color: 'var(--ink-3)' }}>
                  {subtitle}
                </div>
              )}
            </div>
            {dismissible && <IconButton glyph="x" label={t('common.close')} kbd="Esc" size="sm" onClick={onClose} />}
          </div>
        )}
        {(title || leading) && subtitleBelow && (
          // The title row (with a back button) and the subtitle on a line of
          // its own, aligned with the content below.
          <div className="shrink-0 px-5 pt-5 pb-3">
            <div className="flex items-center gap-2.5">
              {leading}
              <div className="t-lg min-w-0 flex-1 truncate font-semibold">{title}</div>
              {dismissible && <IconButton glyph="x" label={t('common.close')} kbd="Esc" size="sm" onClick={onClose} />}
            </div>
            {subtitle && (
              <div className="t-xs mt-1.5 break-all" style={{ color: 'var(--ink-3)' }}>
                {subtitle}
              </div>
            )}
          </div>
        )}
        <div className="scroll-area min-h-0 flex-1 px-5 pb-5">{children}</div>
        {footer && (
          <div className="hairline-t flex shrink-0 items-center gap-2 px-5 py-3.5" style={{ background: 'var(--bg-canvas)' }}>
            {footer}
          </div>
        )}
      </div>
    </div>,
    document.body,
  );
};

/* ---------- Popover anchored to an element ---------- */

interface PopoverProps {
  open: boolean;
  onClose: () => void;
  anchor: HTMLElement | null;
  side?: 'bottom' | 'top' | 'right';
  align?: 'start' | 'center' | 'end';
  width?: number;
  children: React.ReactNode;
}

export const Popover: React.FC<PopoverProps> = ({ open, onClose, anchor, side = 'bottom', align = 'end', width = 260, children }) => {
  const { mounted, state } = usePresence(open, 160);
  const ref = useRef<HTMLDivElement | null>(null);
  const [pos, setPos] = useState<{ x: number; y: number; origin: string; maxH?: number } | null>(null);

  useLayoutEffect(() => {
    if (!mounted || !anchor) return;
    const r = anchor.getBoundingClientRect();
    const h = ref.current?.scrollHeight ?? 200;
    const gap = 8;
    const edge = 8;
    const vh = window.innerHeight;
    let x = 0;
    let y = 0;
    let maxH: number | undefined;
    let origin = 'top right';
    if (side === 'right') {
      x = r.right + gap;
      y = Math.min(vh - h - edge, Math.max(edge, r.top + r.height / 2 - h / 2));
      origin = 'left center';
    } else {
      // Open on the side that has room: a menu near the window's bottom
      // edge opens upwards instead of running off it (and the reverse).
      const below = vh - r.bottom - gap - edge;
      const above = r.top - gap - edge;
      let s = side;
      if (s === 'bottom' && h > below && above > below) s = 'top';
      else if (s === 'top' && h > above && below > above) s = 'bottom';
      const room = s === 'bottom' ? below : above;
      if (h > room) maxH = Math.max(120, room);
      const ph = Math.min(h, maxH ?? h);
      y = s === 'bottom' ? r.bottom + gap : r.top - gap - ph;
      if (align === 'end') x = r.right - width;
      else if (align === 'start') x = r.left;
      else x = r.left + r.width / 2 - width / 2;
      origin = `${s === 'bottom' ? 'top' : 'bottom'} ${align === 'end' ? 'right' : align === 'start' ? 'left' : 'center'}`;
    }
    x = Math.max(edge, Math.min(window.innerWidth - width - edge, x));
    y = Math.max(edge, y);
    setPos({ x, y, origin, maxH });
  }, [mounted, anchor, side, align, width]);

  useEffect(() => {
    if (!open) return;
    const onDown = (e: PointerEvent) => {
      const t = e.target as Node;
      if (ref.current?.contains(t) || anchor?.contains(t)) return;
      onClose();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose();
    };
    document.addEventListener('pointerdown', onDown, true);
    window.addEventListener('keydown', onKey);
    return () => {
      document.removeEventListener('pointerdown', onDown, true);
      window.removeEventListener('keydown', onKey);
    };
  }, [open, anchor, onClose]);

  if (!mounted) return null;
  return createPortal(
    <div
      ref={ref}
      className="scroll-area fixed z-[990] p-1.5"
      style={{
        left: pos?.x ?? -9999,
        top: pos?.y ?? -9999,
        width,
        maxHeight: pos?.maxH,
        overflowY: pos?.maxH ? 'auto' : 'visible',
        scrollbarGutter: 'auto',
        borderRadius: 14,
        background: 'var(--bg-raised)',
        boxShadow: 'var(--shadow-float)',
        transformOrigin: pos?.origin,
        animation: `${state === 'closed' ? 'pop-out var(--dur-1) var(--ease-in)' : 'pop-in var(--dur-3) var(--ease-spring)'} both`,
      }}
    >
      {children}
    </div>,
    document.body,
  );
};

export const MenuItem: React.FC<{
  children: React.ReactNode;
  onClick?: () => void;
  leading?: React.ReactNode;
  trailing?: React.ReactNode;
  danger?: boolean;
  active?: boolean;
}> = ({ children, onClick, leading, trailing, danger, active }) => (
  <button
    type="button"
    onClick={onClick}
    data-kubai-trigger
    className="ease-ui flex h-9 w-full items-center gap-2.5 rounded-[10px] px-2.5 text-left hover:bg-[var(--row-hover)]"
    style={{ color: danger ? 'var(--err)' : 'var(--ink-1)', background: active ? 'var(--row-active)' : undefined }}
  >
    {leading}
    <span className="t-base min-w-0 flex-1 truncate">{children}</span>
    {trailing}
  </button>
);

/* ---------- Toast ---------- */

export const Toast: React.FC<{ message: string | null }> = ({ message }) => {
  const [shown, setShown] = useState<string | null>(message);
  const { mounted, state } = usePresence(Boolean(message), 200);
  useEffect(() => {
    if (message) setShown(message);
  }, [message]);
  if (!mounted || !shown) return null;
  return createPortal(
    <div
      role="status"
      className="fixed bottom-6 left-1/2 z-[400] flex h-10 items-center gap-2 rounded-full px-4"
      style={{
        background: 'var(--tip-bg)',
        color: 'var(--tip-fg)',
        boxShadow: 'var(--shadow-float)',
        fontSize: 13,
        fontWeight: 500,
        animation: state === 'closed' ? 'fade-out 200ms var(--ease-out) both' : 'toast-in var(--dur-3) var(--ease-spring) both',
        transform: 'translateX(-50%)',
      }}
    >
      <span key={shown} className="tip-text">
        {shown}
      </span>
    </div>,
    document.body,
  );
};
