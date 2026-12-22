import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { desktopBridge } from '../../lib/bridge';
import { CLOSED_TIP, TooltipView, type TipRect, type TipState } from '../ui/Tooltip';
import { fmtTime } from './Scrubber';
import { PlayerCard } from './PlayerCards';
import { StatsOverlay } from './StatsOverlay';
import { HdrSplash } from './HdrSplash';
import { TicketCue, type HotRect } from '../ticket/TicketCue';
import { SkipButton } from './SkipButton';
import { DanmakuLayer } from './DanmakuLayer';
import { offsetRect, popupChannel, splashFormat, useStatsOpen, useViewport, type BusyState, type CardRequest, type Origin, type PopupMessage, type ScrubPreview } from './popupLayer';
import type { PlayerController } from './usePlayer';
import { FLOAT_SEL, ISLAND_STRIDE, islandAlpha, islandPump, pushIsland, touchesFloat } from './islandBlur';
import { useBlurOff } from '../../lib/blurPref';

/** The time bubble that comes out of the scrubber at the pointer. */
export const ScrubBubble: React.FC<{ preview: ScrubPreview | null; origin?: Origin }> = ({ preview, origin }) => {
  const vp = useViewport();
  // Keep the last position while it fades out.
  const last = useRef<ScrubPreview | null>(null);
  if (preview) last.current = preview;
  const p = preview ?? last.current;
  if (!p) return null;
  const o = origin ?? { x: 0, y: 0 };
  const x = p.x - o.x;
  const frameW = 192;
  const half = p.previews ? frameW / 2 + 8 : p.chapter ? 90 : 34;
  const left = Math.max(half + 6, Math.min(vp.w - half - 6, x));
  const top = Math.min(vp.h - 8, p.railTop - o.y - 10);
  return (
    <div className="scrub-bubble" data-state={preview ? 'open' : 'closed'} data-frame={p.previews || undefined} style={{ left, top }}>
      {p.previews && (
        <span className="scrub-frame" style={{ width: frameW, height: Math.round(frameW / Math.max(0.5, p.aspect ?? 16 / 9)) }}>
          {p.thumb && <img key={p.thumb.length + p.thumb.slice(-24)} src={p.thumb} alt="" />}
        </span>
      )}
      <span className="text-[14px] font-semibold" style={{ fontVariantNumeric: 'tabular-nums' }}>
        {fmtTime(p.time)}
      </span>
      {p.chapter && <span className="max-w-[180px] truncate text-[11px] text-white/60">{p.chapter}</span>}
    </div>
  );
};

/** The spinner in the middle of the picture while it loads or waits for
 * data, with what it waits for (and how fast data comes, when it streams). */
export const BusySpinner: React.FC<{ busy: BusyState }> = ({ busy }) => {
  const last = useRef(busy.label);
  if (busy.on) last.current = busy.label;
  return (
    <div className="busy-spinner" data-state={busy.on ? 'open' : 'closed'} aria-hidden={!busy.on}>
      <span className="busy-ring" />
      {last.current && <span className="busy-label">{last.current}</span>}
    </div>
  );
};

/**
 * The overlay window's content while the player is windowed: it lies over
 * the picture and draws what the player window's bars float there — their
 * tooltips, the scrub bubble and the cards (which drive mpv themselves).
 */
export const PopupLayerView: React.FC<{ ctl: PlayerController }> = ({ ctl }) => {
  const [tip, setTip] = useState<TipState>(CLOSED_TIP);
  const [scrub, setScrub] = useState<ScrubPreview | null>(null);
  const [card, setCard] = useState<CardRequest | null>(null);
  const [busy, setBusy] = useState<BusyState>({ on: false, label: '' });
  const [origin, setOrigin] = useState<Origin>({ x: 0, y: 0 });
  const ch = useRef<BroadcastChannel | null>(null);
  const statsOn = useStatsOpen();

  useEffect(() => {
    const c = popupChannel();
    ch.current = c;
    if (!c) return;
    // A fresh layer (back from full screen) knows of no card: the player
    // page closes the one it had, or the layer stayed interactive with
    // nothing on it and took every click on the picture (double-click to
    // full screen and dragging the window then did nothing).
    c.postMessage({ type: 'card-closed' } satisfies PopupMessage);
    c.onmessage = (e: MessageEvent<PopupMessage>) => {
      const m = e.data;
      if (m.type === 'tip') {
        setOrigin(m.origin);
        setTip(m.tip.rect ? { ...m.tip, rect: offsetRect(m.tip.rect, m.origin) } : m.tip);
      } else if (m.type === 'scrub') {
        setOrigin(m.origin);
        setScrub(m.scrub);
      } else if (m.type === 'card') {
        setOrigin(m.origin);
        setCard(m.card);
      } else if (m.type === 'busy') {
        setBusy(m.busy);
      }
    };
    // Forget the channel as it closes: a child's cleanup (the statistics
    // panel reporting its rect gone) runs after this one, and posting on a
    // closed channel throws, which blanked the full-screen page.
    return () => {
      c.close();
      ch.current = null;
    };
  }, []);

  const closeCard = () => {
    setCard(null);
    ch.current?.postMessage({ type: 'card-closed' } satisfies PopupMessage);
  };
  const cardRef = useRef(card);
  cardRef.current = card;
  // This window takes the keyboard when a card or the statistics panel is
  // clicked; the keys still drive the player (seek, volume, the Blu-ray
  // menu…), handled by the player page.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement;
      if (el.tagName === 'INPUT' || el.tagName === 'SELECT' || el.tagName === 'TEXTAREA') return;
      if (cardRef.current) {
        if (e.key === 'Escape') {
          e.preventDefault();
          setCard(null);
          ch.current?.postMessage({ type: 'card-closed' } satisfies PopupMessage);
        }
        return;
      }
      e.preventDefault();
      ch.current?.postMessage({ type: 'key', key: e.key, code: e.code, shiftKey: e.shiftKey, ctrlKey: e.ctrlKey, altKey: e.altKey, metaKey: e.metaKey } satisfies PopupMessage);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, []);
  // Where the layer takes the mouse while it is otherwise pass-through: the
  // statistics panel (its close button) and the 生成观影票根 prompt while
  // it shows, in this page's DIPs (one list: each reports its own part).
  const hotParts = useRef<{ stats: HotRect[]; cue: HotRect[]; skip: HotRect[] }>({ stats: [], cue: [], skip: [] });
  const sendHot = useCallback(() => {
    void desktopBridge.playerPopupHot([...hotParts.current.stats, ...hotParts.current.cue, ...hotParts.current.skip]).catch(() => {});
  }, []);
  // 跳过片头/片尾: the pill takes the mouse only while it shows.
  const [skipOn, setSkipOn] = useState(false);
  const onSkipRect = useCallback(
    (r: HotRect | null) => {
      hotParts.current.skip = r ? [r] : [];
      setSkipOn(Boolean(r));
      sendHot();
    },
    [sendHot],
  );
  const [cueOn, setCueOn] = useState(false);
  const onCueRect = useCallback(
    (r: HotRect | null) => {
      hotParts.current.cue = r ? [r] : [];
      setCueOn(Boolean(r));
      sendHot();
    },
    [sendHot],
  );
  const onStatsRect = useCallback((r: DOMRect | null) => {
    const hot = r ? [{ x: Math.floor(r.left), y: Math.floor(r.top), width: Math.ceil(r.width), height: Math.ceil(r.height) }] : [];
    hotParts.current.stats = hot;
    sendHot();
    const x = document.querySelector<HTMLElement>('.stats-overlay button[data-stats-close]')?.getBoundingClientRect();
    const plain = (b: DOMRect) => ({ left: b.left, top: b.top, width: b.width, height: b.height, right: b.right, bottom: b.bottom });
    try {
      ch.current?.postMessage({ type: 'stats-rect', panel: r ? plain(r) : null, close: r && x ? plain(x) : null } satisfies PopupMessage);
    } catch {
      /* the channel closed with the page */
    }
  }, [sendHot]);
  const anchor: TipRect | null = useMemo(() => (card ? offsetRect(card.anchor, origin) : null), [card, origin]);

  // What floats over the picture (a card, the statistics panel) has the
  // islands' material: mpv blurs the picture under it (the island shader;
  // this layer covers exactly the picture). A music file has no picture.
  const blurOn = useRef(false);
  const audio = Boolean(ctl.snap.audio);
  const blurOff = useBlurOff();
  useEffect(() => {
    if (!desktopBridge.isDesktop()) return;
    let lastKey = '';
    const send = (final = false) => {
      const W = window.innerWidth;
      const H = window.innerHeight;
      if (W < 2 || H < 2) return;
      if (final) lastKey = '';
      const rects: number[] = [];
      if (!audio && !blurOff)
        document.querySelectorAll<HTMLElement>(FLOAT_SEL).forEach((el) => {
          ro.observe(el);
          pushIsland(rects, el, W, H, islandAlpha(el));
        });
      if (!rects.length) {
        lastKey = '';
        if (blurOn.current) {
          blurOn.current = false;
          void desktopBridge.mpvSetIslandBlur({ mode: 'hide' }).catch(() => {});
        }
        return;
      }
      // Nothing moved since the last frame: no call.
      const key = rects.map((v) => v.toFixed(4)).join(',');
      if (key === lastKey) return;
      lastKey = key;
      blurOn.current = true;
      // All of it floats: HDR 分析's panels don't make room for it.
      void desktopBridge.mpvSetIslandBlur({ mode: 'show', rects, title: [], level: 1, floats: rects.length / ISLAND_STRIDE }).catch(() => {});
    };
    const pump = islandPump(send);
    const ro = new ResizeObserver(() => pump.kick(80));
    // A card mounts (and goes) after this effect ran, out of the player
    // page's messages: watch for it rather than guess with timers.
    const mo = new MutationObserver((recs) => {
      if (touchesFloat(recs)) pump.kick();
    });
    mo.observe(document.body, { subtree: true, childList: true, attributes: true, attributeFilter: ['data-state', 'style'] });
    const onResize = () => pump.kick(80);
    window.addEventListener('resize', onResize);
    pump.kick();
    return () => {
      pump.stop();
      ro.disconnect();
      mo.disconnect();
      window.removeEventListener('resize', onResize);
    };
  }, [card, statsOn, cueOn, skipOn, audio, origin, blurOff]);
  useEffect(
    () => () => {
      if (blurOn.current) void desktopBridge.mpvSetIslandBlur({ mode: 'hide' }).catch(() => {});
    },
    [],
  );

  return (
    <div className="player-root fixed inset-0" data-theme="dark" data-audio={audio || undefined} onContextMenu={(e) => e.preventDefault()}>
      <DanmakuLayer ctl={ctl} />
      {card && <div className="absolute inset-0" onPointerDown={closeCard} />}
      <StatsOverlay open={statsOn} top={12} left={12} onRect={onStatsRect} />
      <HdrSplash format={splashFormat(ctl.snap, ctl.prefs.hdrSplash !== false)} playKey={ctl.snap.path} motion="full" />
      <BusySpinner busy={busy} />
      <TicketCue path={ctl.snap.path} surface="layer" onRect={onCueRect} />
      <SkipButton ctl={ctl} surface="layer" onRect={onSkipRect} />
      <ScrubBubble preview={scrub} origin={origin} />
      <PlayerCard kind={card?.kind ?? null} anchor={anchor} ctl={ctl} onClose={closeCard} />
      <TooltipView tip={tip} />
    </div>
  );
};
