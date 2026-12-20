import React, { useLayoutEffect, useRef, useState } from 'react';

/**
 * Eases its height to its content's: a sheet whose content changes (a step,
 * a list that loads) grows and shrinks instead of jumping. The content keeps
 * its own layout; only the outer box animates (and clips while it does).
 */
export const SmoothHeight: React.FC<{ children: React.ReactNode; className?: string }> = ({ children, className = '' }) => {
  const inner = useRef<HTMLDivElement | null>(null);
  const [h, setH] = useState<number | null>(null);
  const [moving, setMoving] = useState(false);
  useLayoutEffect(() => {
    const el = inner.current;
    if (!el) return;
    setH(el.offsetHeight);
    const ro = new ResizeObserver(() => {
      setH((prev) => {
        const next = el.offsetHeight;
        if (prev !== null && prev !== next) setMoving(true);
        return next;
      });
    });
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return (
    <div
      className={className}
      style={{ height: h ?? 'auto', overflow: moving ? 'hidden' : 'visible', transition: 'height var(--dur-3) var(--ease-out)' }}
      onTransitionEnd={(e) => e.target === e.currentTarget && setMoving(false)}
    >
      <div ref={inner}>{children}</div>
    </div>
  );
};
