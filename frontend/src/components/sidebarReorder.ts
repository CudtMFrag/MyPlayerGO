import { useEffect, useRef } from 'react';
import type React from 'react';
import { flushSync } from 'react-dom';

/**
 * Dragging the sidebar's pinned servers and folders into another order
 * (as Finder's and Music's sidebars do). Each item is wrapped in an element
 * with data-reorder-group / data-reorder-key (reorderProps); an item moves
 * only within its group.
 *
 *  - A press becomes a drag after the pointer moves 4 px: a click still
 *    opens the item.
 *  - The dragged item follows the pointer, lifted; the others slide aside
 *    with the sidebar's spring to open the gap.
 *  - Dropped, it settles into the gap and the new order is committed in
 *    the same frame its styles are cleared (no jump). Esc, a cancelled
 *    pointer or a drop outside the group puts it back.
 *  - Near the list's top or bottom edge the list scrolls.
 *
 * Positions are written to the elements directly while dragging (a React
 * render per pointer move would stall the list).
 */

const START_PX = 4;
/** How far past its group the pointer may go before the drop is off. */
const OUTSIDE_PX = 28;
const EDGE_PX = 32;
const SETTLE_MS = 180;
const SPRING = 'var(--ease-spring)';

interface Drag {
  group: string;
  key: string;
  pointerId: number;
  startY: number;
  lastY: number;
  active: boolean;
  els: HTMLElement[];
  keys: string[];
  tops: number[];
  heights: number[];
  from: number;
  over: number;
  step: number;
  outside: boolean;
  scroller: HTMLElement | null;
  startScroll: number;
  raf: number;
  timer?: number;
  blockHover?: (ev: PointerEvent) => void;
}

const reduced = () => document.documentElement.dataset.motion === 'reduced';

export function useSidebarReorder(rootRef: React.RefObject<HTMLElement | null>, onCommit: (group: string, keys: string[]) => void) {
  const drag = useRef<Drag | null>(null);
  const suppressClick = useRef(false);
  const commitRef = useRef(onCommit);
  commitRef.current = onCommit;
  const cleanupRef = useRef<() => void>(() => {});

  useEffect(() => () => cleanupRef.current(), []);

  const contentY = (d: Drag, clientY: number) => {
    const top = d.scroller ? d.scroller.getBoundingClientRect().top : 0;
    return clientY - top + (d.scroller?.scrollTop ?? 0);
  };

  const begin = (d: Drag) => {
    const root = rootRef.current;
    if (!root) return false;
    d.els = [...root.querySelectorAll<HTMLElement>(`[data-reorder-group="${CSS.escape(d.group)}"]`)];
    d.keys = d.els.map((el) => el.dataset.reorderKey ?? '');
    d.from = d.keys.indexOf(d.key);
    if (d.from < 0 || d.els.length < 2) return false;
    d.scroller = root.closest<HTMLElement>('.scroll-area');
    d.startScroll = d.scroller?.scrollTop ?? 0;
    const sTop = d.scroller ? d.scroller.getBoundingClientRect().top : 0;
    d.tops = d.els.map((el) => el.getBoundingClientRect().top - sTop + d.startScroll);
    d.heights = d.els.map((el) => el.getBoundingClientRect().height);
    const next = d.from + 1 < d.els.length ? d.from + 1 : d.from - 1;
    d.step = Math.abs(d.tops[next] - d.tops[d.from]) || d.heights[d.from];
    d.over = d.from;
    d.active = true;
    const slide = reduced() ? 'none' : `transform 220ms ${SPRING}`;
    d.els.forEach((el, i) => {
      el.style.position = 'relative';
      el.style.transition = i === d.from ? 'none' : slide;
      el.style.willChange = 'transform';
    });
    const me = d.els[d.from];
    me.style.zIndex = '20';
    me.dataset.dragging = 'true';
    const blockHover = (ev: PointerEvent) => ev.stopPropagation();
    d.blockHover = blockHover;
    root.addEventListener('pointerover', blockHover, true);
    root.dispatchEvent(new PointerEvent('pointerleave', { bubbles: false }));
    root.dataset.reordering = 'true';
    document.body.style.cursor = 'grabbing';
    return true;
  };

  const place = (d: Drag) => {
    const scrollDelta = (d.scroller?.scrollTop ?? 0) - d.startScroll;
    const first = d.tops[0];
    const last = d.tops[d.tops.length - 1] + d.heights[d.heights.length - 1];
    const y = contentY(d, d.lastY);
    d.outside = y < first - OUTSIDE_PX || y > last + OUTSIDE_PX;
    // The item stays near its group, however far the pointer goes.
    let dy = d.lastY - d.startY + scrollDelta;
    dy = Math.max(first - 6 - d.tops[d.from], Math.min(last + 6 - d.heights[d.from] - d.tops[d.from], dy));
    const lift = reduced() ? '' : ' scale(1.02)';
    d.els[d.from].style.transform = `translate3d(0, ${dy}px, 0)${lift}`;
    let over = d.from;
    if (!d.outside) {
      const center = d.tops[d.from] + d.heights[d.from] / 2 + dy;
      for (let i = 0; i < d.els.length; i++) {
        const mid = d.tops[i] + d.heights[i] / 2;
        if (i < d.from && center < mid) over = Math.min(over, i);
        if (i > d.from && center > mid) over = Math.max(over, i);
      }
    }
    d.over = over;
    d.els.forEach((el, i) => {
      if (i === d.from) return;
      const shift = d.from < i && i <= over ? -d.step : over <= i && i < d.from ? d.step : 0;
      el.style.transform = shift ? `translate3d(0, ${shift}px, 0)` : '';
    });
  };

  // Scrolls the list while the pointer rests near its top or bottom edge.
  const autoScroll = (d: Drag) => {
    cancelAnimationFrame(d.raf);
    const s = d.scroller;
    if (!s) return;
    const r = s.getBoundingClientRect();
    const speed = d.lastY < r.top + EDGE_PX ? -(r.top + EDGE_PX - d.lastY) / 3 : d.lastY > r.bottom - EDGE_PX ? (d.lastY - (r.bottom - EDGE_PX)) / 3 : 0;
    if (!speed) return;
    const tick = () => {
      if (drag.current !== d || !d.active) return;
      const before = s.scrollTop;
      s.scrollTop += speed;
      if (s.scrollTop !== before) place(d);
      d.raf = requestAnimationFrame(tick);
    };
    d.raf = requestAnimationFrame(tick);
  };

  const clearStyles = (d: Drag) => {
    d.active = false;
    d.els.forEach((el) => {
      el.style.transition = 'none';
      el.style.transform = '';
      el.style.zIndex = '';
      el.style.willChange = '';
      el.style.position = '';
      delete el.dataset.dragging;
    });
    const root = rootRef.current;
    if (root) {
      // Flush the cleared transforms under transition: none, then drop the
      // inline transition so no styles are left behind on the wrappers.
      void root.offsetHeight;
      if (d.blockHover) {
        root.removeEventListener('pointerover', d.blockHover, true);
        d.blockHover = undefined;
      }
      delete root.dataset.reordering;
    }
    d.els.forEach((el) => {
      el.style.transition = '';
    });
    document.body.style.cursor = '';
  };

  const finish = (d: Drag, drop: boolean) => {
    cancelAnimationFrame(d.raf);
    drag.current = null;
    const me = d.els[d.from];
    const moved = drop && !d.outside && d.over !== d.from;
    const ms = reduced() ? 0 : SETTLE_MS;
    let target = 0;
    if (moved) {
      // Both in the list's content space, which scrolling doesn't move.
      target = d.over > d.from ? d.tops[d.over] + d.heights[d.over] - (d.tops[d.from] + d.heights[d.from]) : d.tops[d.over] - d.tops[d.from];
    } else {
      d.els.forEach((el, i) => {
        if (i !== d.from) el.style.transform = '';
      });
    }
    me.style.transition = ms ? `transform ${ms}ms ${moved ? 'var(--ease-out)' : SPRING}` : 'none';
    me.style.transform = target ? `translate3d(0, ${target}px, 0)` : '';
    d.timer = window.setTimeout(() => {
      d.timer = undefined;
      const keys = d.keys.slice();
      if (moved) {
        const [k] = keys.splice(d.from, 1);
        keys.splice(d.over, 0, k);
      }
      // Styles cleared and the new order rendered in one frame: the items
      // already stand where the new order puts them.
      clearStyles(d);
      if (moved) flushSync(() => commitRef.current(d.group, keys));
    }, ms);
  };

  const start = (e: React.PointerEvent<HTMLElement>, group: string, key: string) => {
    if (e.button !== 0 || e.ctrlKey || e.metaKey || e.shiftKey || drag.current || rootRef.current?.dataset.reordering) return;
    const d: Drag = {
      group, key, pointerId: e.pointerId, startY: e.clientY, lastY: e.clientY, active: false,
      els: [], keys: [], tops: [], heights: [], from: -1, over: -1, step: 0, outside: false, scroller: null, startScroll: 0, raf: 0,
    };
    drag.current = d;
    const onMove = (ev: PointerEvent) => {
      if (ev.pointerId !== d.pointerId || drag.current !== d) return;
      d.lastY = ev.clientY;
      if (!d.active) {
        if (Math.abs(ev.clientY - d.startY) < START_PX) return;
        if (!begin(d)) {
          stop();
          drag.current = null;
          return;
        }
      }
      ev.preventDefault();
      place(d);
      autoScroll(d);
    };
    const onUp = (ev: PointerEvent) => {
      if (ev.pointerId !== d.pointerId) return;
      stop();
      if (drag.current !== d) return;
      if (!d.active) {
        drag.current = null;
        return; // a click
      }
      suppressClick.current = true;
      window.setTimeout(() => (suppressClick.current = false), 0);
      finish(d, ev.type === 'pointerup');
    };
    const onKey = (ev: KeyboardEvent) => {
      if (ev.key !== 'Escape' || drag.current !== d || !d.active) return;
      ev.preventDefault();
      ev.stopPropagation();
      stop();
      finish(d, false);
    };
    const stop = () => {
      window.removeEventListener('pointermove', onMove);
      window.removeEventListener('pointerup', onUp);
      window.removeEventListener('pointercancel', onUp);
      window.removeEventListener('keydown', onKey, true);
    };
    cleanupRef.current = () => {
      stop();
      cancelAnimationFrame(d.raf);
      if (d.timer !== undefined) {
        window.clearTimeout(d.timer);
        d.timer = undefined;
      }
      if (d.active) clearStyles(d);
      if (drag.current === d) drag.current = null;
    };
    window.addEventListener('pointermove', onMove);
    window.addEventListener('pointerup', onUp);
    window.addEventListener('pointercancel', onUp);
    window.addEventListener('keydown', onKey, true);
  };

  /** Props for an item's wrapper. */
  const reorderProps = (group: string, key: string) => ({
    'data-reorder-group': group,
    'data-reorder-key': key,
    onPointerDown: (e: React.PointerEvent<HTMLElement>) => start(e, group, key),
    // The click that ends a drag doesn't open the item.
    onClickCapture: (e: React.MouseEvent) => {
      if (!suppressClick.current) return;
      suppressClick.current = false;
      e.preventDefault();
      e.stopPropagation();
    },
  });

  return reorderProps;
}
