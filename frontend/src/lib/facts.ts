import { useEffect, useState } from 'react';
import { desktopBridge } from './bridge';

/**
 * What a file's container says about its dynamic range, asked of Go for the
 * cards whose name only suggests Dolby Vision or HDR (a demo clip's title
 * often says "Dolby Vision" while the file is plain HDR10 or SDR). Requests
 * are batched per server; answers are kept for the session.
 */

export interface VideoFacts {
  known: boolean;
  dv: boolean;
  dvProfile?: number;
  transfer?: 'pq' | 'hlg' | 'sdr' | '';
}

const cache = new Map<string, VideoFacts | null>(); // null: asked, no answer
const pending = new Map<string, Set<string>>(); // serverId → paths
const subs = new Set<() => void>();
let timer = 0;

const key = (serverId: string, path: string) => `${serverId}\u0000${path}`;

function flush() {
  timer = 0;
  const batch = [...pending.entries()];
  pending.clear();
  for (const [serverId, set] of batch) {
    const paths = [...set];
    void desktopBridge
      .mediaFacts(serverId, paths)
      .then((res) => {
        // No answer: unreadable now (or put off while a film plays): asked
        // again the next time the card shows.
        for (const p of paths) {
          if (res?.[p]) cache.set(key(serverId, p), res[p]);
          else cache.delete(key(serverId, p));
        }
        subs.forEach((f) => f());
      })
      .catch(() => {
        for (const p of paths) cache.delete(key(serverId, p));
      });
  }
}

function ask(serverId: string, path: string) {
  const k = key(serverId, path);
  if (cache.has(k)) return;
  cache.set(k, null);
  let set = pending.get(serverId);
  if (!set) pending.set(serverId, (set = new Set()));
  set.add(path);
  if (!timer) timer = window.setTimeout(flush, 150);
}

/** The card label the container settles ("DV P8", "HDR10", "HLG", "SDR"),
 * or '' while unknown. Only asks when the guess is a high dynamic range. */
export function useVerifiedHdr(serverId: string | undefined, path: string | undefined, guess: string | undefined, hdrInName = false): string {
  const want = Boolean(desktopBridge.isDesktop() && serverId !== undefined && path && guess && guess !== 'SDR');
  const [, bump] = useState(0);
  useEffect(() => {
    if (!want) return;
    const on = () => bump((n) => n + 1);
    subs.add(on);
    ask(serverId!, path!);
    return () => {
      subs.delete(on);
    };
  }, [want, serverId, path]);
  if (!want) return '';
  const f = cache.get(key(serverId!, path!));
  if (!f || !f.known) return '';
  if (f.dv) return f.dvProfile ? `DV P${f.dvProfile}` : 'DV';
  if (f.transfer === 'pq') return /hdr10\+/i.test(guess || '') ? 'HDR10+' : 'HDR10';
  if (f.transfer === 'hlg') return 'HLG';
  if (f.transfer === 'sdr') return 'SDR';
  // The container doesn't state a transfer: only the DV guess is disproved
  // (still HDR if the name says so; otherwise no badge).
  if (guess?.startsWith('DV')) return hdrInName ? 'HDR10' : 'SDR';
  return '';
}
