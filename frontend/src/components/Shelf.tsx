import React, { useEffect, useRef, useState } from 'react';
import { useT } from '../i18n';
import { IconButton } from './ui/Primitives';
import { Glyph } from './icons/Icon';

export const SectionHead: React.FC<{ title: React.ReactNode; meta?: React.ReactNode; action?: React.ReactNode; onMore?: () => void }> = ({ title, meta, action, onMore }) => (
  <div className="mb-3.5 flex items-end justify-between gap-3">
    {onMore ? (
      <button type="button" onClick={onMore} className="section-link group flex min-w-0 items-baseline gap-2.5 text-left">
        <h2 className="t-lg truncate font-semibold">{title}</h2>
        {meta !== undefined && (
          <span className="t-xs t-num shrink-0" style={{ color: 'var(--ink-3)' }}>
            {meta}
          </span>
        )}
        <span className="self-center opacity-50 transition-[opacity,transform] duration-200 group-hover:translate-x-0.5 group-hover:opacity-100" style={{ color: 'var(--ink-2)' }}>
          <Glyph name="chevron-right" size={15} strokeWidth={2.2} />
        </span>
      </button>
    ) : (
      <div className="flex min-w-0 items-baseline gap-2.5">
        <h2 className="t-lg truncate font-semibold">{title}</h2>
        {meta !== undefined && (
          <span className="t-xs t-num shrink-0" style={{ color: 'var(--ink-3)' }}>
            {meta}
          </span>
        )}
      </div>
    )}
    {action}
  </div>
);

/** A horizontal row that scrolls by pages with round arrows on hover. */
/** bleed: the page's side padding, which the row scrolls into. */
export const Shelf: React.FC<{ children: React.ReactNode; gap?: number; bleed?: number }> = ({ children, gap = 16, bleed = 24 }) => {
  const t = useT();
  const ref = useRef<HTMLDivElement | null>(null);
  const [edges, setEdges] = useState({ start: true, end: false });
  const update = () => {
    const el = ref.current;
    if (!el) return;
    setEdges({ start: el.scrollLeft < 4, end: el.scrollLeft + el.clientWidth >= el.scrollWidth - 4 });
  };
  useEffect(update, [children]);
  useEffect(() => {
    const el = ref.current;
    if (!el) return;
    const ro = new ResizeObserver(update);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  const page = (dir: 1 | -1) => ref.current?.scrollBy({ left: dir * ref.current.clientWidth * 0.86, behavior: 'smooth' });
  return (
    <div className="shelf group relative" style={{ marginLeft: -bleed, marginRight: -bleed }}>
      {/* A scrolling row clips vertically too: the padding (taken back by
          the margin) leaves room for a card lifting on hover and its shadow. */}
      <div
        ref={ref}
        onScroll={update}
        className="shelf-track flex overflow-x-auto"
        style={{ gap, paddingLeft: bleed, paddingRight: bleed, scrollPaddingLeft: bleed, paddingTop: 12, marginTop: -12, paddingBottom: 18, marginBottom: -10 }}
      >
        {children}
      </div>
      {!edges.start && (
        <span className="shelf-arrow left-2">
          <IconButton glyph="chevron-left" label={t('common.prevPage')} size="md" onClick={() => page(-1)} />
        </span>
      )}
      {!edges.end && (
        <span className="shelf-arrow right-2">
          <IconButton glyph="chevron-right" label={t('common.nextPage')} size="md" onClick={() => page(1)} />
        </span>
      )}
    </div>
  );
};
