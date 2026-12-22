import { useEffect, useState } from 'react';
import { desktopBridge, isMyGoDesktop } from './bridge';

/*
 * A scraped backdrop is kept 1280 wide, enough for cards. A page that fills
 * the window with one asks for the original: the small one shows at once,
 * and the original takes its place when it is there and decoded.
 */

const full = new Map<string, Promise<string>>();

function askFull(key: string, small: string): Promise<string> {
  const k = `${key}\n${small}`;
  let p = full.get(k);
  if (!p) {
    p = desktopBridge
      .metaBackdrop(key)
      .then(async (url) => {
        if (!url) return '';
        const img = new Image();
        img.src = url;
        await img.decode();
        return url;
      })
      .catch(() => {
        // Offline, say: asked again the next time.
        full.delete(k);
        return '';
      });
    full.set(k, p);
  }
  return p;
}

/** The backdrop to show large: small, then the original of the match (key). */
export function useFullBackdrop(small: string | undefined, key: string | undefined): string | undefined {
  const [got, setGot] = useState<{ small: string; url: string } | null>(null);
  useEffect(() => {
    if (!small || !key || !isMyGoDesktop() || !small.includes('_w1280.')) return;
    let live = true;
    void askFull(key, small).then((url) => live && url && setGot({ small, url }));
    return () => {
      live = false;
    };
  }, [small, key]);
  return got && got.small === small ? got.url : small;
}
