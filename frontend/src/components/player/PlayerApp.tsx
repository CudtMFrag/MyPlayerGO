import React, { useCallback, useEffect } from 'react';
import { desktopBridge } from '../../lib/bridge';
import { applyAccent } from '../../lib/accent';
import { normalizeLocale, setLocale } from '../../i18n';
import { PlayerChrome } from './PlayerChrome';
import { PopupLayerView } from './PopupLayerView';
import { useMpvPlayer } from './usePlayer';

/**
 * The desktop player: "/?mode=player" is MyPlayerGO's player window (bars
 * around the native picture), "/?mode=overlay" the transparent window that
 * draws the controls over the picture in full screen.
 */
export const PlayerApp: React.FC<{ overlay: boolean; unified?: boolean }> = ({ overlay, unified = false }) => {
  const ctl = useMpvPlayer();

  useEffect(() => {
    const root = document.documentElement;
    root.setAttribute('data-mygo', 'true');
    root.setAttribute('data-theme', 'dark');
    if (overlay || unified) root.setAttribute('data-surface', 'transparent');
    const langParam = new URLSearchParams(window.location.search).get('lang');
    if (langParam) setLocale(normalizeLocale(langParam));
    applyAccent('graphite', 'dark');
    void desktopBridge
      .getState()
      .then((st) => {
        applyAccent(st.settings?.accent || 'graphite', 'dark');
        root.setAttribute('data-motion', st.settings?.motion === 'reduced' ? 'reduced' : 'full');
        if (!langParam && st.settings?.language) setLocale(normalizeLocale(st.settings.language));
      })
      .catch(() => {});
  }, [overlay, unified]);

  useEffect(() => {
    if (!overlay) document.title = ctl.snap.title ? `${ctl.snap.title} — MyPlayerGO` : 'MyPlayerGO';
  }, [ctl.snap.title, overlay]);

  const onInsets = useCallback((t: number, r: number, b: number, l: number) => {
    void desktopBridge.playerSetInsets(t, r, b, l).catch(() => {});
  }, []);

  // Nothing on the player's pages opens the web view's own context menu.
  useEffect(() => {
    const block = (e: MouseEvent) => e.preventDefault();
    window.addEventListener('contextmenu', block);
    return () => window.removeEventListener('contextmenu', block);
  }, []);

  // The overlay window draws the full-screen controls, and while the player
  // is windowed serves as its popup layer over the picture.
  if (overlay && !ctl.win.fullscreen) return <PopupLayerView ctl={ctl} />;
  return <PlayerChrome ctl={ctl} surface={overlay ? 'overlay' : unified ? 'unified' : 'window'} onInsets={overlay ? undefined : onInsets} />;
};
