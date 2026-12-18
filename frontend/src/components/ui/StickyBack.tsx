import React from 'react';
import { useT } from '../../i18n';
import { IconButton } from './Primitives';

/** A detail page's back button: the page's first child, it stays under the
 * top bar while the page scrolls (the hero keeps an empty slot for it). */
export const StickyBack: React.FC<{ onBack: () => void; pad?: number }> = ({ onBack, pad = 0 }) => {
  const t = useT();
  return (
    <div className="detail-back-sticky" style={{ paddingLeft: pad }}>
      <IconButton glyph="arrow-left" label={t('common.back')} kbd="Backspace" tipSide="right" className="detail-glass" onClick={onBack} />
    </div>
  );
};
