import { useEffect, useState } from 'react';

/**
 * 关闭模糊 (Settings → 外观): every blur in the app turned off for slower
 * PCs. The page's root carries `data-blur="off"`; CSS swaps each frosted
 * material for a solid one, and the player stops asking mpv to blur the
 * picture under its islands.
 */
export function applyBlurOff(off: boolean): void {
  const root = document.documentElement;
  if (off) root.setAttribute('data-blur', 'off');
  else root.removeAttribute('data-blur');
}

export function blurIsOff(): boolean {
  return document.documentElement.getAttribute('data-blur') === 'off';
}

/** Follows the setting as it changes. */
export function useBlurOff(): boolean {
  const [off, setOff] = useState(blurIsOff);
  useEffect(() => {
    const mo = new MutationObserver(() => setOff(blurIsOff()));
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-blur'] });
    setOff(blurIsOff());
    return () => mo.disconnect();
  }, []);
  return off;
}
