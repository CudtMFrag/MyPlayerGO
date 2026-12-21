import React, { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { getLocale, useT } from '../../i18n';
import { Button, EmptyState } from '../ui/Primitives';
import { TicketPass, usePassImages } from './TicketPass';
import { passHeight, passView, PASS_PEEK, PASS_PRIMARY, STUB_H, type PassView } from './ticketPaint';
import { logoOf, openSavedTicket, posterOf, useTickets, type Ticket } from './ticketModel';
import './ticket.css';

/*
 * 票夹, stacked like Apple Wallet: in each month the passes overlap so each
 * shows its header strip (the edge of the next one lands in the empty paper
 * under it, never through text) and the newest, at the front, shows down
 * to its 开场 → 散场 row. A click opens a pass where it lies: the passes in
 * front of it slide down out of the way on a calm spring and it shows whole,
 * with its stub and 详情 (the sheet: rating, review, export); a second click
 * or Esc puts it back. Every pass is placed by a transform, so hovering,
 * opening and closing move nothing but composited layers.
 */

/** How much of a stacked pass shows: its header and empty paper under it. */
const PEEK = PASS_PEEK;
/** The front pass of a stack shows down to its 开场 → 散场 row. */
const FRONT = PASS_PRIMARY;
/** Each collapsed pass is painted this far under the next, so its colour
 * shows behind the next one's rounded corners (also while the stack makes
 * way for a hovered pass). */
const UNDER = 30;
/** Room under an open pass for its 详情 button. */
const ACTIONS = 58;
/** Between an open pass (and its button) and the passes in front of it. */
const GAP = 14;
/** The stack's spring (ticket.css --tk-spring, 560 ms). */
const SPRING_MS = 560;
const SPRING = 'linear(0, 0.0456, 0.1538, 0.2912, 0.435, 0.5704, 0.6894, 0.7883, 0.8666, 0.9257, 0.9681, 0.9967, 1.0145, 1.0241, 1.028, 1.028, 1.0256, 1.022, 1.018, 1.014, 1.0104, 1.0073, 1.0048, 1.0028, 1.0014, 1.0004, 0.9998, 0.9994, 1)';

function reducedMotion(): boolean {
  // The app's own setting, never Windows' animation switch.
  return document.documentElement.getAttribute('data-motion') === 'reduced';
}

function animate(el: HTMLElement, from: string, to: string, fill: FillMode): Animation | null {
  const frames = [{ transform: from }, { transform: to }];
  try {
    return el.animate(frames, { duration: SPRING_MS, easing: SPRING, fill });
  } catch {
    // An engine without linear() easing.
    return el.animate(frames, { duration: SPRING_MS, easing: 'cubic-bezier(0.3, 1.18, 0.4, 1)', fill });
  }
}

interface CardProps {
  tk: Ticket;
  view: PassView;
  /** The whole pass with its stub. */
  full: number;
  y: number;
  index: number;
  front: boolean;
  open: boolean;
  onToggle: (id: string) => void;
}

const Card: React.FC<CardProps> = ({ tk, view, full, y, index, front, open, onToggle }) => {
  const tr = useT();
  const images = usePassImages(posterOf(tk), logoOf(tk));
  // Opening paints the whole pass at once; closing keeps it whole until the
  // passes in front have slid back over it.
  const [whole, setWhole] = useState(open);
  if (open && !whole) setWhole(true);
  useEffect(() => {
    if (open || !whole) return;
    const t = window.setTimeout(() => setWhole(false), reducedMotion() ? 0 : SPRING_MS + 40);
    return () => window.clearTimeout(t);
  }, [open, whole]);

  // The front pass has nothing in front of it to slide away: its lower part
  // is unveiled by moving the clip down while the pass stays put (the
  // wrapper and the pass move in opposite directions, both composited).
  const reveal = useRef<HTMLDivElement | null>(null);
  const revealIn = useRef<HTMLDivElement | null>(null);
  const anims = useRef<Animation[]>([]);
  const wasOpen = useRef(open);
  useLayoutEffect(() => {
    const opening = open && !wasOpen.current;
    const closing = !open && wasOpen.current;
    wasOpen.current = open;
    const a = reveal.current;
    const b = revealIn.current;
    if (!front || !a || !b || (!opening && !closing) || reducedMotion()) return;
    anims.current.forEach((x) => x.cancel());
    const d = Math.max(0, full - FRONT);
    anims.current = opening
      ? [animate(a, `translateY(${-d}px)`, 'translateY(0)', 'none'), animate(b, `translateY(${d}px)`, 'translateY(0)', 'none')].filter((x): x is Animation => Boolean(x))
      : [animate(a, 'translateY(0)', `translateY(${-d}px)`, 'forwards'), animate(b, 'translateY(0)', `translateY(${d}px)`, 'forwards')].filter((x): x is Animation => Boolean(x));
  }, [open, front, full]);
  // Closed and cut back to its strip: the held clip is let go in the same frame.
  useLayoutEffect(() => {
    if (whole || open) return;
    anims.current.forEach((x) => x.cancel());
    anims.current = [];
  }, [whole, open]);

  const clip = whole ? undefined : front ? FRONT : PEEK + UNDER;
  return (
    <div className="tk-card" data-front={front ? 'true' : undefined} data-open={open ? 'true' : undefined} data-whole={whole ? 'true' : undefined} style={{ '--y': `${y}px`, '--i': index, zIndex: index + 1 } as React.CSSProperties}>
      <button type="button" className="tk-card-hit" data-ready={images.ready ? 'true' : undefined} aria-expanded={open} aria-label={tr(open ? 'ticket.wallet.collapse' : 'ticket.wallet.open', { title: tk.title })} onClick={() => onToggle(tk.id)}>
        <div ref={reveal} className="tk-reveal">
          <div ref={revealIn}>
            <TicketPass view={view} images={images} clip={clip} stub={whole} />
          </div>
        </div>
      </button>
      {open && (
        <div className="tk-card-actions" style={{ top: full }}>
          <Button size="sm" onClick={() => openSavedTicket(tk)}>
            {tr('ticket.wallet.details')}
          </Button>
        </div>
      )}
    </div>
  );
};

/** The nearest scrolling ancestor. */
function scrollerOf(el: HTMLElement): HTMLElement | null {
  for (let p = el.parentElement; p; p = p.parentElement) {
    const o = getComputedStyle(p).overflowY;
    if ((o === 'auto' || o === 'scroll') && p.scrollHeight > p.clientHeight) return p;
  }
  return null;
}

/** A month's passes; items oldest first (at the back, on top). */
const Stack: React.FC<{ items: Ticket[]; all: Ticket[]; openId: string; onToggle: (id: string) => void }> = ({ items, all, openId, onToggle }) => {
  const views = useMemo(() => items.map((tk) => passView(tk, all, tk.no)), [items, all]);
  const fulls = useMemo(() => views.map((v) => passHeight(v) + STUB_H), [views]);
  const k = items.findIndex((x) => x.id === openId);
  const last = items.length - 1;
  const ys = items.map((_, i) => (k < 0 || i <= k ? i * PEEK : k * PEEK + fulls[k] + ACTIONS + GAP + (i - k - 1) * PEEK));
  const height = k === last ? ys[last] + fulls[last] + ACTIONS : ys[last] + FRONT;

  // The box grows at once, and shrinks once the passes have slid back (so
  // what is below never jumps under a moving pass).
  const [held, setHeld] = useState(0);
  const prevH = useRef(height);
  useLayoutEffect(() => {
    const prev = prevH.current;
    prevH.current = height;
    if (height >= prev || reducedMotion()) {
      setHeld(0);
      return;
    }
    setHeld(prev);
    const t = window.setTimeout(() => setHeld(0), SPRING_MS);
    return () => window.clearTimeout(t);
  }, [height]);

  // An opened pass is scrolled into view (its top stays below the top bar).
  const ref = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    const el = ref.current;
    if (k < 0 || !el) return;
    const sc = scrollerOf(el);
    if (!sc) return;
    const r = el.getBoundingClientRect();
    const sr = sc.getBoundingClientRect();
    const top = r.top + ys[k];
    const bottom = top + fulls[k] + ACTIONS;
    const under = top - (sr.top + 88);
    const over = bottom - (sr.bottom - 24);
    const delta = over > 0 ? Math.min(over, under) : under < 0 ? under : 0;
    if (Math.abs(delta) > 1) sc.scrollBy({ top: delta, behavior: reducedMotion() ? 'auto' : 'smooth' });
    // Only when another pass opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [k, openId]);

  return (
    <div ref={ref} className="tk-stack" data-open={k >= 0 ? 'true' : undefined} style={{ height: Math.max(height, held) }}>
      {items.map((tk, i) => (
        <Card key={tk.id} tk={tk} view={views[i]} full={fulls[i]} y={ys[i]} index={i} front={i === last} open={i === k} onToggle={onToggle} />
      ))}
    </div>
  );
};

function monthLabel(ms: number): string {
  const d = new Date(ms);
  return getLocale() === 'zh-CN' ? `${d.getMonth() + 1} 月` : new Intl.DateTimeFormat('en-US', { month: 'long' }).format(d);
}

/** 票夹: the passes by year, each month a stack (newest at the front). */
export const TicketWallet: React.FC = () => {
  const tr = useT();
  const { tickets, loaded } = useTickets();
  const [openId, setOpenId] = useState('');

  const years = useMemo(() => {
    const out: { year: number; hours: number; count: number; months: { key: string; label: string; items: Ticket[] }[] }[] = [];
    for (const tk of tickets) {
      const d = new Date(tk.endedAt);
      const y = d.getFullYear();
      let g = out.find((x) => x.year === y);
      if (!g) {
        g = { year: y, hours: 0, count: 0, months: [] };
        out.push(g);
      }
      g.count++;
      g.hours += tk.durationSec / 3600;
      const key = `${y}-${d.getMonth()}`;
      let m = g.months.find((x) => x.key === key);
      if (!m) {
        m = { key, label: monthLabel(tk.endedAt), items: [] };
        g.months.push(m);
      }
      m.items.push(tk);
    }
    // Oldest at the back (top), the newest pass at the front.
    for (const g of out) for (const m of g.months) m.items.reverse();
    return out;
    // tr: month labels follow the language.
  }, [tickets, tr]);

  // A deleted pass can't stay open.
  useEffect(() => {
    if (openId && !tickets.some((x) => x.id === openId)) setOpenId('');
  }, [tickets, openId]);

  // Esc puts the open pass back (the sheet, when open, takes Esc first).
  useEffect(() => {
    if (!openId) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || e.defaultPrevented) return;
      e.preventDefault();
      setOpenId('');
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [openId]);

  if (!loaded) return null;
  if (tickets.length === 0) return <EmptyState icon="ticket" title={tr('ticket.wallet.emptyTitle')} description={tr('ticket.wallet.emptyDesc')} />;

  // A click opens the pass's sheet straight away (there is no in-place
  // unfolding); openId stays '' so the stack never opens.
  const toggle = (id: string) => {
    const tk = tickets.find((x) => x.id === id);
    if (tk) openSavedTicket(tk);
  };
  return (
    <div className="space-y-12 pt-1">
      {years.map((y) => (
        <section key={y.year} className="tk-year">
          <div className="mb-5 flex items-baseline gap-3 px-1">
            <h2 className="tk-year-num t-num">{y.year}</h2>
            <span className="t-sm t-num" style={{ color: 'var(--ink-3)' }}>
              {y.hours >= 1 ? tr('ticket.wallet.yearSummary', { count: y.count, hours: Math.round(y.hours) }) : tr('ticket.wallet.yearSummaryMin', { count: y.count, min: Math.max(1, Math.round(y.hours * 60)) })}
            </span>
          </div>
          <div className="tk-months">
            {y.months.map((m) => (
              <div key={m.key} className="tk-month">
                <div className="t-xs mb-2.5 px-1 font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
                  {m.label}
                </div>
                <Stack items={m.items} all={tickets} openId={openId} onToggle={toggle} />
              </div>
            ))}
          </div>
        </section>
      ))}
    </div>
  );
};
