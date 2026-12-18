/*
 * Overlay-style scrollbars: a scroll area shows its thumb while it scrolls
 * (and for a moment after), the way macOS does; index.css fades it in and
 * out through the data-scrolling attribute.
 */

const timers = new WeakMap<Element, number>();

function mark(el: Element) {
  if (!(el instanceof HTMLElement)) return;
  if (!el.classList.contains('scroll-area') && el.scrollHeight <= el.clientHeight) return;
  el.setAttribute('data-scrolling', '');
  const t = timers.get(el);
  if (t) window.clearTimeout(t);
  timers.set(
    el,
    window.setTimeout(() => {
      el.removeAttribute('data-scrolling');
      timers.delete(el);
    }, 900),
  );
}

let installed = false;

export function installAutoHideScrollbars() {
  if (installed || typeof document === 'undefined') return;
  installed = true;
  // Scroll events don't bubble, but they reach a capturing listener.
  document.addEventListener('scroll', (e) => mark(e.target as Element), { capture: true, passive: true });
}
