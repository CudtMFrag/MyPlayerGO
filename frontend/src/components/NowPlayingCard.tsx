import React, { useEffect, useRef, useState } from 'react';
import { useT } from '../i18n';
import { useTicker, useWindowFocused } from '../lib/ticker';
import { desktopBridge, isMyGoDesktop, onDesktopEvent, type NowPlaying } from '../lib/bridge';
import { IconButton } from './ui/Primitives';
import { usePresence } from './ui/Overlay';
import { ExtraPlayerCard, PlayerStack, useExtraPlayers, type ExtraPlayer } from './PlayerStack';

const EMPTY: NowPlaying = { running: false, title: '', playing: false, timePos: 0, duration: 0, mediaId: '' };

/** The library window's mini player while the player window is open. */
export const NowPlayingCard: React.FC<{ collapsed: boolean }> = ({ collapsed }) => {
  const t = useT();
  const [np, setNp] = useState<NowPlaying>(EMPTY);
  const [at, setAt] = useState(() => performance.now());
  const barRef = useRef<HTMLDivElement | null>(null);
  const { mounted, state } = usePresence(np.running, 260);
  // Extra player processes (multiple players allowed) stack with this one;
  // the last ones stay drawn while the stack fades out.
  const extras = useExtraPlayers();
  const lastExtras = useRef<ExtraPlayer[]>([]);
  if (extras.length) lastExtras.current = extras;
  const stack = usePresence(np.running || extras.length > 0, 260);

  useEffect(() => {
    if (!isMyGoDesktop()) return;
    const apply = (p: NowPlaying) => {
      setNp(p);
      setAt(performance.now());
    };
    void desktopBridge.getNowPlaying().then(apply).catch(() => {});
    return onDesktopEvent<NowPlaying>('myplayergo:now-playing', apply);
  }, []);

  // Progress glides from left to right in one linear animation to the end
  // of the file (the compositor runs it), restarted only when Go reports a
  // position that drifted, a pause or a seek. It used to step a pixel at a
  // time a few times a second, which read as a stutter. The glide runs only
  // while this window has the focus: a running animation makes the
  // compositor draw every frame (measured while a 4K film played: WebView2's
  // GPU process 17.8% → 4.1% of a core, the renderer 4.2% → idle). In the
  // back the bar steps whole device pixels on the shared ticker instead.
  const focused = useWindowFocused();
  const runFrom = useRef<{ p: number; at: number; rate: number; el: HTMLElement; glide: boolean } | null>(null);
  const lastStep = useRef(-1);
  useEffect(() => {
    const el = barRef.current;
    if (!el) return;
    const dur = np.duration;
    const p = dur > 0 ? Math.min(1, np.timePos / dur) : 0;
    const rate = np.playing && dur > 0 ? 1 / dur : 0;
    const prev = runFrom.current;
    if (prev && prev.el === el && prev.rate === rate && prev.glide === focused) {
      const expect = prev.p + ((at - prev.at) / 1000) * prev.rate;
      if (Math.abs(expect - p) * dur < 0.6) return;
    }
    runFrom.current = { p, at, rate, el, glide: focused };
    el.getAnimations().forEach((a) => a.cancel());
    el.style.transform = `scaleX(${p})`;
    lastStep.current = p;
    if (focused && rate > 0 && p < 1) el.animate([{ transform: `scaleX(${p})` }, { transform: 'scaleX(1)' }], { duration: (dur - np.timePos) * 1000, easing: 'linear', fill: 'forwards' });
  }, [np, at, mounted, focused]);
  useTicker(() => {
    const run = runFrom.current;
    const el = barRef.current;
    if (!run || run.glide || !run.rate || !el || el !== run.el) return;
    const p = Math.min(1, run.p + ((performance.now() - run.at) / 1000) * run.rate);
    const w = (el.parentElement?.offsetWidth ?? 200) * (window.devicePixelRatio || 1);
    if (Math.abs(p - lastStep.current) * w < 1) return;
    lastStep.current = p;
    el.style.transform = `scaleX(${p})`;
  }, np.running && np.playing && !focused);

  // The bars: the last five readings of the output's level (Go measures it
  // eight times a second), newest in the middle, older ones outward, so they
  // move with the music. No readings (bitstream passthrough): the old loop.
  const bars = useRef<(HTMLSpanElement | null)[]>([]);
  const levels = useRef<number[]>([0, 0, 0, 0, 0]);
  const peak = useRef(-30);
  const [live, setLive] = useState(false);
  const lastLevelAt = useRef(0);
  useEffect(() => {
    if (!isMyGoDesktop()) return;
    return onDesktopEvent<number>('myplayergo:audio-level', (db) => {
      lastLevelAt.current = performance.now();
      setLive(true);
      // Against the recent loudness (a mastered song sits near -8 dBFS, a
      // film's dialogue near -30): the loudest moment of the last seconds
      // tops out the bars, 20 dB under it is the floor.
      peak.current = Math.max(db, peak.current - 0.12);
      const v = Math.max(0, Math.min(1, (db - (peak.current - 20)) / 20)) ** 1.6;
      levels.current = [v, ...levels.current.slice(0, 4)];
      const order = [3, 1, 0, 2, 4];
      order.forEach((age, i) => {
        const el = bars.current[i];
        if (el) el.style.transform = `scaleY(${(0.2 + 0.8 * levels.current[age] * (i === 2 ? 1 : i === 1 || i === 3 ? 0.9 : 0.78)).toFixed(3)})`;
      });
    });
  }, []);
  // Not playing, or no readings (the library window in the back, bitstream
  // passthrough): the flat line of silence.
  useEffect(() => {
    if (np.playing) return;
    levels.current = [0, 0, 0, 0, 0];
    bars.current.forEach((el) => el && (el.style.transform = 'scaleY(0.2)'));
  }, [np.playing]);
  useTicker(() => {
    if (live && performance.now() - lastLevelAt.current > 900) {
      setLive(false);
      levels.current = [0, 0, 0, 0, 0];
      bars.current.forEach((el) => el && (el.style.transform = 'scaleY(0.2)'));
    }
  }, live);

  if (!stack.mounted) return null;
  const closing = stack.state === 'closed';
  // This process's player, unless it stopped while others play on.
  const showMain = mounted && (np.running || (closing && state === 'closed'));
  const others = extras.length ? extras : closing ? lastExtras.current : [];

  if (collapsed) {
    return (
      <div className="flex flex-col items-center gap-1 pb-1" style={{ animation: `${closing ? 'pop-out' : 'pop-in'} var(--dur-3) var(--ease-spring) both` }}>
        {showMain && (
          <IconButton
            icon={np.playing ? 'pause' : 'play'}
            label={`${np.playing ? t('common.pause') : t('common.play')}  ${np.title}`}
            tipSide="right"
            tone="accent"
            size="lg"
            onClick={() => void desktopBridge.mpvTogglePause()}
          />
        )}
        {others.map((p) => (
          <IconButton
            key={p.id}
            icon={p.playing ? 'pause' : 'play'}
            label={`${p.playing ? t('common.pause') : t('common.play')}  ${p.title}`}
            tipSide="right"
            tone="accent"
            size={showMain ? 'md' : 'lg'}
            onClick={() => void desktopBridge.playerCommand(p.id, 'toggle').catch(() => {})}
          />
        ))}
      </div>
    );
  }

  const mainCard = showMain ? (
    <>
      <div className="flex items-center gap-2.5">
        <button
          type="button"
          onClick={() => void desktopBridge.showPlayer()}
          data-tip={t('nowPlaying.backToPlayer')}
          data-tip-side="right"
          className="app-no-drag min-w-0 flex-1 text-left"
        >
          <div className="flex items-center gap-1.5 overflow-hidden">
            <span className="flex h-3 items-center gap-[2px]" aria-hidden="true">
              {[0, 1, 2, 3, 4].map((i) => (
                <span
                  key={i}
                  ref={(el) => {
                    bars.current[i] = el;
                  }}
                  className="h-3 w-[2px] rounded-full"
                  style={{ background: 'var(--accent)', transform: 'scaleY(0.2)', transition: 'transform 150ms var(--ease-out)', willChange: 'transform' }}
                />
              ))}
            </span>
            {/* nowrap: as the sidebar folds the card narrows, and the label
                broke one character per line for a moment. */}
            <span className="t-xs shrink-0 font-semibold tracking-[0.02em] whitespace-nowrap" style={{ color: 'var(--accent-ink)' }}>
              {np.playing ? t('nowPlaying.playing') : t('nowPlaying.paused')}
            </span>
          </div>
          <div className="t-base mt-0.5 truncate font-medium">{np.title || 'MyPlayerGO'}</div>
        </button>
        <IconButton icon={np.playing ? 'pause' : 'play'} label={np.playing ? t('common.pause') : t('common.play')} size="sm" tone="accent" onClick={() => void desktopBridge.mpvTogglePause()} />
        <IconButton glyph="x" label={t('nowPlaying.stopPlayback')} size="xs" tone="ghost" onClick={() => void desktopBridge.stopMpv()} />
      </div>
      <div className="mt-2 h-[3px] overflow-hidden rounded-full" style={{ background: 'var(--line)' }}>
        <div ref={barRef} className="h-full origin-left" style={{ background: 'var(--accent)', transform: 'scaleX(0)' }} />
      </div>
    </>
  ) : null;

  const cards = [...(mainCard ? [{ key: 'main', node: mainCard }] : []), ...others.map((p) => ({ key: p.id, node: <ExtraPlayerCard p={p} /> }))];
  return <PlayerStack cards={cards} closing={closing} />;
};
