import React, { useEffect, useRef } from 'react';
import { desktopBridge } from '../../lib/bridge';
import { useTicker, type PlayerController } from './usePlayer';
import './danmaku.css';
import { clockState, danmakuShows, DanmakuEngine, useDanmaku } from './danmaku';

/**
 * 弹幕 over the picture. Drawn by whichever page lies over it: the popup
 * layer while the player is windowed, the full-screen controls, or the
 * player's one page on macOS. Takes no mouse, lies under everything else.
 */
export const DanmakuLayer: React.FC<{ ctl: PlayerController; top?: number; bottom?: number }> = ({ ctl, top = 0, bottom = 0 }) => {
  const st = useDanmaku();
  const box = useRef<HTMLDivElement | null>(null);
  const engine = useRef<DanmakuEngine | null>(null);
  const show = danmakuShows(st, ctl.snap.path) && !ctl.snap.reverse && !ctl.snap.audio;
  const rev = st?.rev ?? 0;
  const offset = useRef(0);
  offset.current = (st?.offsetMs ?? 0) / 1000;
  const style = st?.style;
  const styleKey = JSON.stringify(style ?? {});

  useEffect(() => {
    if (!show || !box.current) return;
    const e = new DanmakuEngine(box.current);
    engine.current = e;
    e.setStyle(style ?? {});
    let live = true;
    void desktopBridge
      .danmakuComments()
      .then((l) => live && e.setList(l))
      .catch(() => {});
    const ro = new ResizeObserver(() => e.resize());
    ro.observe(box.current);
    return () => {
      live = false;
      ro.disconnect();
      e.dispose();
      engine.current = null;
    };
    // The style is applied on its own below.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [show, rev]);
  useEffect(() => {
    engine.current?.setStyle(style ?? {});
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [styleKey]);
  // The bars and cards over the comments turn solid: text on text can't be
  // read, and mpv's blur under them is of the picture only.
  useEffect(() => {
    if (!show) return;
    document.documentElement.setAttribute('data-dm', '');
    return () => document.documentElement.removeAttribute('data-dm');
  }, [show]);
  useTicker(() => {
    const c = clockState(ctl.clock);
    engine.current?.tick(c.now - offset.current, c.running, c.rate);
  }, show);

  if (!show) return null;
  return <div ref={box} className="dm-layer" style={{ top, bottom }} aria-hidden="true" />;
};
