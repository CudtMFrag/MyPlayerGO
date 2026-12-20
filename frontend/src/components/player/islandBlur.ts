/**
 * The island blur's rectangles, shared by the full-screen chrome and the
 * windowed popup layer. The picture is another window: mpv blurs the spots
 * under what floats over it (a shader), told where they are. A card pops in
 * and out with an animation, so while one runs the page keeps telling mpv
 * where the card is and how far it has faded in: the blur comes and goes with
 * the card instead of appearing late, the wrong size, and jumping.
 */

/** What floats over the picture with the islands' material, each fading with its own animation. */
export const FLOAT_SEL = '.player-card, .stats-overlay, .tk-cue, .skip-pill';
/** Rectangles mpv takes (internal/shaders IslandRects) and the numbers per rectangle. */
export const ISLAND_MAX = 16;
export const ISLAND_STRIDE = 6;

/** How strongly an element is shown: its own opacity (a card mid-fade). */
export function islandAlpha(el: HTMLElement): number {
  const o = parseFloat(getComputedStyle(el).opacity);
  return Number.isFinite(o) ? Math.max(0, Math.min(1, o)) : 1;
}

/** Adds an element's rectangle (fractions of the video surface, its corner radius, its strength). */
export function pushIsland(out: number[], el: HTMLElement, W: number, H: number, alpha: number, originX = 0, originY = 0): void {
  if (out.length >= ISLAND_MAX * ISLAND_STRIDE || alpha <= 0.01) return;
  const r = el.getBoundingClientRect();
  if (r.width < 2 || r.height < 2) return;
  const rad = Math.min(parseFloat(getComputedStyle(el).borderTopLeftRadius) || 0, r.height / 2);
  out.push((r.left - originX) / W, (r.top - originY) / H, r.width / W, r.height / H, rad / H, alpha);
}

/** Whether DOM changes touched a floating element (one appeared, went, or changed state). */
export function touchesFloat(recs: MutationRecord[]): boolean {
  for (const m of recs) {
    if (m.type === 'attributes') {
      if (m.target instanceof Element && m.target.matches(FLOAT_SEL)) return true;
      continue;
    }
    for (const list of [m.addedNodes, m.removedNodes])
      for (const n of Array.from(list)) if (n instanceof Element && (n.matches(FLOAT_SEL) || n.querySelector(FLOAT_SEL))) return true;
  }
  return false;
}

/**
 * Calls `send` every other frame for a while after each kick (a card popping
 * in or out, a panel opening), then once more when it settles with `final`
 * set: that call goes out even if nothing moved (going full screen resets
 * mpv's blur, and an early call may have landed before the reset).
 */
export function islandPump(send: (final: boolean) => void): { kick: (ms?: number) => void; stop: () => void } {
  let until = 0;
  let raf = 0;
  let last = 0;
  const tick = (now: number) => {
    if (now - last >= 30) {
      last = now;
      send(false);
    }
    if (now < until) raf = requestAnimationFrame(tick);
    else {
      raf = 0;
      send(true);
    }
  };
  return {
    kick(ms = 420) {
      until = Math.max(until, performance.now() + ms);
      if (!raf) {
        last = 0;
        raf = requestAnimationFrame(tick);
      }
    },
    stop() {
      cancelAnimationFrame(raf);
      raf = 0;
    },
  };
}
