import React, { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { loadImage, loadLogo, paintBody, paintStub, passFontsReady, passHeight, PASS_W, STUB_H, type PassImages, type PassView } from './ticketPaint';

/** The images of a pass, loaded (null until they are, or when missing):
 * the poster, the app's mark, the film's title logo. */
export function usePassImages(poster: string, title = ''): PassImages & { ready: boolean } {
  const key = `${poster}
${title}`;
  const [state, setState] = useState<PassImages & { ready: boolean; src: string }>({ poster: null, logo: null, title: null, ready: false, src: '' });
  useEffect(() => {
    let alive = true;
    void Promise.all([loadImage(poster), loadLogo(), loadImage(title), passFontsReady()]).then(([p, l, t]) => {
      if (alive) setState({ poster: p, logo: l, title: t, ready: true, src: key });
    });
    return () => {
      alive = false;
    };
  }, [poster, title, key]);
  return state.src === key ? state : { poster: null, logo: state.logo, title: null, ready: false };
}

function useCanvas(paint: (ctx: CanvasRenderingContext2D, scale: number) => void, w: number, h: number, deps: unknown[]) {
  const ref = useRef<HTMLCanvasElement | null>(null);
  useLayoutEffect(() => {
    const c = ref.current;
    if (!c) return;
    const s = Math.max(2, Math.min(3, window.devicePixelRatio || 1));
    const W = Math.round(w * s);
    const H = Math.round(h * s);
    if (c.width !== W) c.width = W;
    if (c.height !== H) c.height = H;
    const ctx = c.getContext('2d');
    if (!ctx) return;
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.clearRect(0, 0, W, H);
    paint(ctx, s);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [w, h, ...deps]);
  return ref;
}

interface TicketPassProps {
  view: PassView;
  images: PassImages & { ready: boolean };
  /** Draw the 入场券 stub under the perforation. */
  stub?: boolean;
  /** Only the top of the pass (the wallet's stacked strips). */
  clip?: number;
  /** data-state for the tear animation: 'attached' | 'tearing' | 'torn'. */
  tear?: 'attached' | 'tearing' | 'torn';
  className?: string;
  style?: React.CSSProperties;
}

/** A pass on screen: the pass and (optionally) its stub, painted by the
 * same code that renders the exported PNG. */
export const TicketPass: React.FC<TicketPassProps> = ({ view, images, stub = false, clip, tear, className = '', style }) => {
  const h = useMemo(() => passHeight(view), [view]);
  const paintH = clip ? Math.min(clip, h) : h;
  const body = useCanvas((ctx, s) => images.ready && paintBody(ctx, view, images, s), PASS_W, paintH, [view, images.ready, images.poster, images.logo, images.title]);
  // stub: the canvas mounts when it is asked for (a wallet pass opening).
  const stubRef = useCanvas((ctx, s) => images.ready && paintStub(ctx, view, s), PASS_W, STUB_H, [view, images.ready, stub]);
  return (
    <div className={`tk-pass ${className}`} data-tear={tear} data-ready={images.ready ? 'true' : undefined} style={{ width: PASS_W, ...style }}>
      <canvas ref={body} className="tk-body" style={{ width: PASS_W, height: paintH }} />
      {stub && <canvas ref={stubRef} className="tk-stub" style={{ width: PASS_W, height: STUB_H }} />}
    </div>
  );
};
