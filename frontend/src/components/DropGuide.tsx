import React, { useEffect, useRef, useState } from 'react';
import { useT } from '../i18n';
import { onDesktopEvent } from '../lib/bridge';
import { ScrimBlur } from './ui/Overlay';


/**
 * Files dragged in from Explorer: the window blurs progressively toward a
 * drop target in its middle. The drop itself is the window's (MyGo hands the
 * paths to Go, which plays the file), so this only shows the way: it never
 * takes the drag (no preventDefault), or the page would swallow the drop.
 * The page sees dragover every ~50 ms while files are over it; silence means
 * they left or were dropped.
 */
export const DropGuide: React.FC = () => {
  const t = useT();
  // ?dropguide in the browser preview shows it (for screenshots).
  const [on, setOn] = useState(() => !window.mygo && new URLSearchParams(window.location.search).has('dropguide'));
  const [leaving, setLeaving] = useState(false);
  const timer = useRef(0);
  const targetRef = useRef<HTMLDivElement | null>(null);
  // Over the target, it grows a little: "here".
  const [hot, setHot] = useState(false);

  useEffect(() => {
    const hasFiles = (e: DragEvent) => Array.from(e.dataTransfer?.types ?? []).includes('Files');
    const hide = () => {
      window.clearTimeout(timer.current);
      setOn((was) => {
        if (was) {
          setLeaving(true);
          window.setTimeout(() => setLeaving(false), 260);
        }
        return false;
      });
    };
    const over = (e: DragEvent) => {
      if (!hasFiles(e)) return;
      setOn(true);
      const r = targetRef.current?.getBoundingClientRect();
      setHot(Boolean(r && e.clientX >= r.left && e.clientX <= r.right && e.clientY >= r.top && e.clientY <= r.bottom));
      window.clearTimeout(timer.current);
      timer.current = window.setTimeout(hide, 320);
    };
    window.addEventListener('dragenter', over, true);
    window.addEventListener('dragover', over, true);
    window.addEventListener('drop', hide, true);
    window.addEventListener('blur', hide);
    const off = onDesktopEvent('myplayergo:file-dropped', hide);
    return () => {
      window.removeEventListener('dragenter', over, true);
      window.removeEventListener('dragover', over, true);
      window.removeEventListener('drop', hide, true);
      window.removeEventListener('blur', hide);
      off();
      window.clearTimeout(timer.current);
    };
  }, []);

  if (!on && !leaving) return null;
  return (
    <div className="drop-guide" aria-hidden="true">
      <ScrimBlur closing={!on} />
      <div ref={targetRef} className="drop-guide-target" data-state={on ? 'open' : 'closed'} data-hot={hot || undefined}>
        <span className="drop-guide-icon">
          <svg width="26" height="26" viewBox="0 0 24 24" aria-hidden="true">
            <path d="M8 5.6v12.8c0 .8.9 1.3 1.6.9l10-6.4c.6-.4.6-1.4 0-1.8l-10-6.4C8.9 4.3 8 4.8 8 5.6z" fill="currentColor" />
          </svg>
        </span>
        <div className="drop-guide-title">{t('drop.title')}</div>
      </div>
    </div>
  );
};
