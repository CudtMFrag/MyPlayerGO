import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useT } from '../i18n';
import { useTicker } from '../lib/ticker';
import { desktopBridge, isMyGoDesktop, onDesktopEvent, type InstancePlayer } from '../lib/bridge';
import { IconButton } from './ui/Primitives';

/** An extra player with the time its state arrived (the progress runs on
 * from there between the once-a-second updates). */
export interface ExtraPlayer extends InstancePlayer {
  at: number;
}

/** The extra player processes (multiple players allowed), as Go reports
 * them. */
export function useExtraPlayers(): ExtraPlayer[] {
  const [list, setList] = useState<ExtraPlayer[]>([]);
  useEffect(() => {
    if (!isMyGoDesktop()) return;
    const apply = (l: InstancePlayer[] | null) => {
      const at = performance.now();
      setList((l ?? []).filter((p) => p.running).map((p) => ({ ...p, at })));
    };
    void desktopBridge.getPlayers().then(apply).catch(() => {});
    return onDesktopEvent<InstancePlayer[]>('myplayergo:players', apply);
  }, []);
  return list;
}

/** The thin progress line under a mini player; a few writes a second with a
 * linear transition, never a per-frame loop. */
const Progress: React.FC<{ timePos: number; duration: number; playing: boolean; at: number }> = ({ timePos, duration, playing, at }) => {
  const barRef = useRef<HTMLDivElement | null>(null);
  const lastP = useRef(-1);
  useTicker(() => {
    const el = barRef.current;
    if (!el) return;
    const t = playing ? timePos + (performance.now() - at) / 1000 : timePos;
    const p = duration > 0 ? Math.min(1, t / duration) : 0;
    const w = (el.parentElement?.offsetWidth ?? 200) * (window.devicePixelRatio || 1);
    if (Math.abs(p - lastP.current) * w < 1) return;
    lastP.current = p;
    el.style.transform = `scaleX(${p})`;
  });
  return (
    <div className="mt-2 h-[3px] overflow-hidden rounded-full" style={{ background: 'var(--line)' }}>
      <div ref={barRef} className="h-full origin-left" style={{ background: 'var(--accent)', transform: 'scaleX(0)', transition: 'transform 250ms linear' }} />
    </div>
  );
};

/** An extra player's card content: like the main one, with a dot where the
 * main player has its level bars (measured for the main process only). */
export const ExtraPlayerCard: React.FC<{ p: ExtraPlayer }> = ({ p }) => {
  const t = useT();
  return (
    <>
      <div className="flex items-center gap-2.5">
        <button
          type="button"
          onClick={() => void desktopBridge.playerCommand(p.id, 'show').catch(() => {})}
          data-tip={t('nowPlaying.backToPlayer')}
          data-tip-side="right"
          className="app-no-drag min-w-0 flex-1 text-left"
        >
          <div className="flex items-center gap-1.5 overflow-hidden">
            <span className="flex h-3 w-[18px] items-center justify-center" aria-hidden="true">
              <span
                className="size-[6px] rounded-full"
                style={{ background: p.playing ? 'var(--accent)' : 'var(--ink-3)', transition: 'background-color var(--dur-2) var(--ease-out)' }}
              />
            </span>
            <span className="t-xs shrink-0 font-semibold tracking-[0.02em] whitespace-nowrap" style={{ color: 'var(--accent-ink)' }}>
              {p.playing ? t('nowPlaying.playing') : t('nowPlaying.paused')}
            </span>
          </div>
          <div className="t-base mt-0.5 truncate font-medium">{p.title || 'MyPlayerGO'}</div>
        </button>
        <IconButton
          icon={p.playing ? 'pause' : 'play'}
          label={p.playing ? t('common.pause') : t('common.play')}
          size="sm"
          tone="accent"
          onClick={() => void desktopBridge.playerCommand(p.id, 'toggle').catch(() => {})}
        />
        <IconButton glyph="x" label={t('nowPlaying.stopPlayback')} size="xs" tone="ghost" onClick={() => void desktopBridge.playerCommand(p.id, 'stop').catch(() => {})} />
      </div>
      <Progress timePos={p.timePos} duration={p.duration} playing={p.playing} at={p.at} />
    </>
  );
};

const PEEK = 7; // px of each card showing behind the front one
const GAP = 6; // px between cards when the stack is open
const LEAVE_MS = 240;

/** The mini players, stacked: the front card with the others peeking out
 * above it; hovering (or focusing) opens the stack upwards over the
 * sidebar into a list. One card is just the card. */
export const PlayerStack: React.FC<{ cards: { key: string; node: React.ReactNode }[]; closing: boolean }> = ({ cards, closing }) => {
  const n = cards.length;
  const [hover, setHover] = useState(false);
  const leave = useRef(0);
  const frontRef = useRef<HTMLDivElement | null>(null);
  const [h, setH] = useState(74);

  useLayoutEffect(() => {
    const el = frontRef.current;
    if (!el) return;
    setH(el.offsetHeight);
    const ro = new ResizeObserver(() => setH(el.offsetHeight));
    ro.observe(el);
    return () => ro.disconnect();
  }, [n > 0]);
  useEffect(() => () => window.clearTimeout(leave.current), []);
  // One left: nothing to open.
  useEffect(() => {
    if (n < 2) setHover(false);
  }, [n]);

  const open = hover && n > 1 && !closing;
  const peeks = Math.max(0, Math.min(n, 3) - 1);
  const enter = () => {
    window.clearTimeout(leave.current);
    if (n > 1) setHover(true);
  };
  const exit = () => {
    window.clearTimeout(leave.current);
    leave.current = window.setTimeout(() => setHover(false), LEAVE_MS);
  };

  return (
    <div
      className="relative mb-2"
      style={{
        paddingTop: peeks * PEEK,
        zIndex: open ? 30 : undefined,
        transition: 'padding-top var(--dur-3) var(--ease-out)',
        animation: closing ? 'sheet-out var(--dur-2) var(--ease-in) both' : undefined,
      }}
      onPointerEnter={enter}
      onPointerLeave={exit}
      onFocus={enter}
      onBlur={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) exit();
      }}
    >
      {/* The open stack's hover area, so the gaps between cards don't close it. */}
      {open && <div aria-hidden="true" className="absolute inset-x-0 bottom-0" style={{ height: n * h + (n - 1) * GAP }} />}
      {cards.map((c, i) => {
        const behind = i > 0 && !open;
        const slot: React.CSSProperties =
          i === 0
            ? { position: 'relative', zIndex: n }
            : {
                position: 'absolute',
                left: 0,
                right: 0,
                bottom: 0,
                zIndex: n - i,
                transformOrigin: '50% 0%',
                transform: open ? `translateY(${-i * (h + GAP)}px)` : `translateY(${-Math.min(i, 2) * PEEK}px) scale(${1 - Math.min(i, 2) * 0.05})`,
                opacity: !open && i > 2 ? 0 : 1,
                pointerEvents: behind ? 'none' : undefined,
                transition: 'transform var(--dur-3) var(--ease-spring), opacity var(--dur-2) var(--ease-out)',
              };
        return (
          <div key={c.key} ref={i === 0 ? frontRef : undefined} style={slot} aria-hidden={behind || undefined} inert={behind || undefined}>
            <div
              className="overflow-hidden rounded-[14px] p-2.5"
              style={{
                background: 'var(--bg-raised)',
                boxShadow: 'var(--shadow-nav)',
                // The cards behind fade a little with depth.
                opacity: behind ? (i === 1 ? 0.78 : 0.55) : 1,
                transition: 'opacity var(--dur-2) var(--ease-out)',
                animation: closing ? undefined : 'sheet-in var(--dur-4) var(--ease-spring) backwards',
              }}
            >
              <div style={{ opacity: behind ? 0 : 1, transition: 'opacity var(--dur-2) var(--ease-out)' }}>{c.node}</div>
            </div>
          </div>
        );
      })}
    </div>
  );
};
