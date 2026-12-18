import { useEffect, useRef, useState } from 'react';

/* One shared, slow ticker for every live readout of a page. */

const tickers = new Set<() => void>();
let tickTimer = 0;

/** Runs fn about four times a second while mounted and the page is shown:
 * enough for a clock that changes once a second and a bar that moves a few
 * pixels a second, at a sliver of a requestAnimationFrame loop's cost. */
export function useTicker(fn: () => void, active = true) {
  const ref = useRef(fn);
  ref.current = fn;
  useEffect(() => {
    if (!active) return;
    const f = () => ref.current();
    tickers.add(f);
    if (!tickTimer) {
      tickTimer = window.setInterval(() => {
        if (document.hidden) return;
        tickers.forEach((t) => t());
      }, 250);
    }
    f();
    return () => {
      tickers.delete(f);
      if (tickers.size === 0) {
        window.clearInterval(tickTimer);
        tickTimer = 0;
      }
    };
  }, [active]);
}

/** Whether this window has the focus: decorative motion runs only then. */
export function useWindowFocused(): boolean {
  const [focused, setFocused] = useState(() => (typeof document === 'undefined' ? true : document.hasFocus()));
  useEffect(() => {
    const on = () => setFocused(true);
    const off = () => setFocused(false);
    window.addEventListener('focus', on);
    window.addEventListener('blur', off);
    return () => {
      window.removeEventListener('focus', on);
      window.removeEventListener('blur', off);
    };
  }, []);
  return focused;
}
