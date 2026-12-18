import React, { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react';

/**
 * Sliding indicators. Items inside a container carry data-glide="<key>";
 *
 *  - useGlideActive puts a pill under the active item and moves it at once
 *    to the next one when the selection changes (no sliding);
 *  - useGlideHover puts a softer pill under the item the pointer is over and
 *    slides it from item to item, fading only when the pointer leaves the
 *    group (so it never blinks between neighbours).
 */

interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

function boxOf(container: HTMLElement, el: HTMLElement): Box {
  const c = container.getBoundingClientRect();
  const r = el.getBoundingClientRect();
  return {
    x: r.left - c.left + container.scrollLeft,
    y: r.top - c.top + container.scrollTop,
    w: r.width,
    h: r.height,
  };
}

export function glideStyle(box: Box | null, extra?: React.CSSProperties): React.CSSProperties {
  return {
    '--gx': `${box?.x ?? 0}px`,
    '--gy': `${box?.y ?? 0}px`,
    '--gw': `${box?.w ?? 0}px`,
    '--gh': `${box?.h ?? 0}px`,
    ...extra,
  } as React.CSSProperties;
}

export function useGlideActive(
  containerRef: React.RefObject<HTMLElement | null>,
  activeKey: string | null | undefined,
  deps: unknown[] = [],
) {
  const [box, setBox] = useState<Box | null>(null);
  const [instant, setInstant] = useState(true);
  const first = useRef(true);

  const measure = useCallback(() => {
    const c = containerRef.current;
    if (!c || activeKey == null) {
      setBox(null);
      return;
    }
    const el = c.querySelector<HTMLElement>(`[data-glide="${CSS.escape(activeKey)}"]`);
    setBox(el ? boxOf(c, el) : null);
  }, [containerRef, activeKey]);

  // When the selection last changed: a resize right after it (the page that
  // opens reflows the list: 首页 → a media server) belongs to the glide and
  // must not snap the pill there (it jumped instead of sliding).
  const lastKey = useRef(activeKey);
  const keyAt = useRef(0);
  if (lastKey.current !== activeKey) {
    lastKey.current = activeKey;
    keyAt.current = performance.now();
  }

  useLayoutEffect(() => {
    measure();
    if (first.current) {
      first.current = false;
      requestAnimationFrame(() => setInstant(false));
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [measure, ...deps]);

  useEffect(() => {
    const c = containerRef.current;
    if (!c) return;
    const ro = new ResizeObserver(() => {
      if (performance.now() - keyAt.current < 600) {
        measure();
        return;
      }
      setInstant(true);
      measure();
      requestAnimationFrame(() => setInstant(false));
    });
    ro.observe(c);
    return () => ro.disconnect();
  }, [containerRef, measure]);

  // The selection indicator jumps straight to the chosen item everywhere
  // (no flight between items): sidebar, settings rail, IPTV groups,
  // segmented controls. Only the hover pill still glides.
  void instant;
  return { box, instant: true, visible: box !== null };
}

export function useGlideHover(containerRef: React.RefObject<HTMLElement | null>) {
  const [box, setBox] = useState<Box | null>(null);
  const [visible, setVisible] = useState(false);
  const [instant, setInstant] = useState(true);
  const visibleRef = useRef(false);

  useEffect(() => {
    const c = containerRef.current;
    if (!c) return;
    const onOver = (e: PointerEvent) => {
      const el = (e.target as Element | null)?.closest<HTMLElement>('[data-glide]');
      if (!el || !c.contains(el) || el.dataset.glideHover === 'false') return;
      const b = boxOf(c, el);
      if (!visibleRef.current) {
        // Appear in place; slide only between items.
        setInstant(true);
        setBox(b);
        visibleRef.current = true;
        setVisible(true);
        requestAnimationFrame(() => requestAnimationFrame(() => setInstant(false)));
      } else {
        setBox(b);
      }
    };
    const onLeave = () => {
      visibleRef.current = false;
      setVisible(false);
    };
    c.addEventListener('pointerover', onOver);
    c.addEventListener('pointerleave', onLeave);
    return () => {
      c.removeEventListener('pointerover', onOver);
      c.removeEventListener('pointerleave', onLeave);
    };
  }, [containerRef]);

  return { box, visible, instant };
}

/** A pill element positioned by a glide box. */
export const GlidePill: React.FC<{
  box: Box | null;
  visible: boolean;
  instant: boolean;
  className?: string;
  style?: React.CSSProperties;
}> = ({ box, visible, instant, className = '', style }) => (
  <span
    aria-hidden="true"
    className={`glide ${className}`}
    data-instant={instant}
    style={glideStyle(box, { opacity: visible && box ? 1 : 0, ...style })}
  />
);
