/**
 * Frame rates around interpolation, from mpv's statistics (MpvStats): what
 * the film gives, and what reaches the display. "amd" and "nvidia" make
 * frames in the filter chain, "motion" draws one for every refresh of the
 * display.
 */
export type Stats = Record<string, unknown>;

const num = (v: unknown): number => (typeof v === 'number' && Number.isFinite(v) ? v : 0);

export type Interp = '' | 'motion' | 'amd' | 'nvidia';

/** The interpolation mpv has in place now. */
export function interpOf(s: Stats): Interp {
  const v = s['mpg-interp'];
  return v === 'motion' || v === 'amd' || v === 'nvidia' ? v : '';
}

export function sourceFps(s: Stats): number {
  return num(s['container-fps']) || num(s['estimated-vf-fps']);
}

export function displayFps(s: Stats): number {
  return num(s['display-fps']) || num(s['estimated-display-fps']);
}

/** The rate after interpolation, before late frames; 0: it isn't at work. */
export function interpolatedFps(s: Stats): number {
  const speed = num(s['speed']) || 1;
  switch (interpOf(s)) {
    case 'amd':
      return filtered(s, speed);
    case 'nvidia':
      // Without its worker the filter only repeats the film's frames.
      return s['mpg-interp-runs'] === true ? filtered(s, speed) : 0;
    case 'motion':
      return s['display-sync-active'] === true ? displayFps(s) : 0;
  }
  return 0;
}

/** What the filter chain puts out, when that is more than the film's rate. */
function filtered(s: Stats, speed: number): number {
  const out = num(s['estimated-vf-fps']) * speed;
  return out > sourceFps(s) * speed * 1.2 ? out : 0;
}
