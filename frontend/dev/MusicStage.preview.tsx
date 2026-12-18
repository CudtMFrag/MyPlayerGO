import React, { useEffect, useMemo, useState } from 'react';
import ReactDOM from 'react-dom/client';
import '../src/styles/fonts.css';
import '../src/index.css';
import { MusicStage } from '../src/components/player/MusicStage';
import { EMPTY_SNAPSHOT, PlaybackClock, type PlayerController } from '../src/components/player/usePlayer';
import { MOCK_MUSIC } from '../src/data/mockData';
import { REV_MS } from '../src/components/player/turntableMotion';

/**
 * Dev-only preview of the music screen (open
 * /dev/MusicStage.preview.html on the Vite dev server).
 * URL params:
 *   theme=light|dark   the stage's tone (default dark)
 *   song=m-song|m-song-bare   with a cover / the printed default label
 *   state=play|pause|rest     playing, paused (arm lifted over the record), stopped (arm home)
 *   pos=<s>            playhead (default 70)
 *   layer=deck|full    windowed picture area / full screen (default full)
 *   pauseAt=<ms>       after that long, pause (watch the run-down)
 *   resumeAt=<ms>      after that long, play again (with pauseAt: a run-up from mid run-down)
 *   t=<ms>             freeze every animation that long after start (-1 live)
 *   debug=<ms>         sample the platter's speed every 40 ms and list it after <ms>
 */

const q = new URLSearchParams(location.search);
const THEME = q.get('theme') === 'light' ? 'light' : 'dark';
const SONG = q.get('song') || 'm-song';
const STATE = q.get('state') || 'play';
const POS = Number(q.get('pos') ?? 70);
const LAYER = (q.get('layer') as 'deck' | 'full') || 'full';
const PAUSE_AT = q.has('pauseAt') ? Number(q.get('pauseAt')) : -1;
const T = Number(q.get('t') ?? -1);
const RESUME_AT = q.has('resumeAt') ? Number(q.get('resumeAt')) : -1;
const DEBUG = q.has('debug') ? Number(q.get('debug')) : -1;

function rot(el: Element | null): number {
  const t = el ? getComputedStyle(el).transform : 'none';
  const m = t.match(/matrix\(([^)]+)\)/);
  if (!m) return 0;
  const [a, b] = m[1].split(',').map(Number);
  return (Math.atan2(b, a) * 180) / Math.PI;
}

/** Platter speed samples (fraction of full speed) every 40 ms. */
const SpeedLog: React.FC = () => {
  const [text, setText] = useState('');
  useEffect(() => {
    const rows: string[] = [];
    let last = NaN;
    let total = 0;
    const t0 = performance.now();
    const id = window.setInterval(() => {
      const spins = document.querySelectorAll('.tt-spin');
      const a = rot(spins[0]) + rot(spins[1]);
      if (!Number.isNaN(last)) {
        let d = a - last;
        while (d > 180) d -= 360;
        while (d < -180) d += 360;
        total += d;
        rows.push(`${Math.round(performance.now() - t0)}ms ${(d / 40 / (360 / REV_MS)).toFixed(2)}`);
      }
      last = a;
    }, 40);
    const done = window.setTimeout(() => {
      window.clearInterval(id);
      const anims = document.getAnimations().map((a) => `${(a.effect as KeyframeEffect | null)?.target?.className ?? '?'}:${a.playState}:${Math.round(Number(a.currentTime ?? -1))}`);
      const arm = document.getAnimations().find((a) => (a.effect as KeyframeEffect | null)?.target?.classList.contains('tt-arm-rot'));
      const kf = arm ? JSON.stringify((arm.effect as KeyframeEffect).getKeyframes().map((k) => [k.offset, k.computedOffset, k.transform, k.easing])) : '';
      const spins = document.querySelectorAll('.tt-spin');
      const rest = (((rot(spins[0]) + rot(spins[1])) % 360) + 540) % 360 - 180;
      setText([rows.join('  ') + `  total ${total.toFixed(0)}deg  platter ${rest.toFixed(1)}deg`, anims.join('  '), kf, `armAngle ${rot(document.querySelector('.tt-arm-rot')).toFixed(1)} dur ${arm?.effect?.getComputedTiming().duration}`].join('\n'));
    }, DEBUG);
    return () => {
      window.clearInterval(id);
      window.clearTimeout(done);
    };
  }, []);
  return <pre style={{ position: 'fixed', left: 8, top: 8, right: 8, zIndex: 99, whiteSpace: 'pre-wrap', font: '11px/1.4 monospace', color: '#7fffb0', background: 'rgba(0,0,0,0.7)', margin: 0 }}>{text}</pre>;
};

document.documentElement.setAttribute('data-theme', THEME);

const Preview: React.FC = () => {
  const [playing, setPlaying] = useState(STATE === 'play');
  useEffect(() => {
    if (PAUSE_AT < 0) return;
    const id = window.setTimeout(() => setPlaying(false), PAUSE_AT);
    return () => window.clearTimeout(id);
  }, []);
  useEffect(() => {
    if (RESUME_AT < 0) return;
    const id = window.setTimeout(() => setPlaying(true), RESUME_AT);
    return () => window.clearTimeout(id);
  }, []);
  useEffect(() => {
    if (T < 0) return;
    const id = window.setTimeout(() => {
      // Fades (CSS animations) end; the platter and the arm stop where they are.
      for (const a of document.getAnimations()) {
        if (typeof CSSAnimation !== 'undefined' && a instanceof CSSAnimation) a.finish();
        else a.pause();
      }
    }, T);
    return () => window.clearTimeout(id);
  }, []);
  const clock = useMemo(() => new PlaybackClock(), []);
  const info = MOCK_MUSIC[SONG];
  const duration = SONG === 'm-song' ? 268 : 337;
  const path = SONG === 'm-song' ? '/Music/夜航/03 夜航.flac' : '/Music/Kind of Blue/03 Blue in Green.mp3';
  const snap = {
    ...EMPTY_SNAPSHOT,
    running: STATE !== 'rest',
    loading: false,
    title: info.title,
    path,
    playing,
    timePos: POS,
    duration,
    speed: 1,
    audio: true,
    tracks: [{ id: 1, type: 'audio' as const, title: '', lang: '', codec: SONG === 'm-song' ? 'flac' : 'mp3', selected: true, external: false, sampleRate: info.sampleRate, channelCount: 2 }],
  };
  clock.sync({ ...snap, cacheEnd: 0, seeking: false, buffering: false });
  const ctl = { kind: 'sim', snap, clock, music: info, win: { fullscreen: LAYER === 'full', maximized: false, onTop: false, focused: true } } as unknown as PlayerController;
  return (
    <div className="player-root relative h-screen w-screen overflow-hidden" data-theme="dark">
      {DEBUG > 0 && <SpeedLog />}
      {LAYER === 'full' ? (
        <MusicStage ctl={ctl} layer="full" />
      ) : (
        <>
          <MusicStage ctl={ctl} layer="backdrop" />
          <div className="absolute inset-x-0" style={{ top: 50, bottom: 112 }}>
            <MusicStage ctl={ctl} layer="deck" />
          </div>
        </>
      )}
    </div>
  );
};

// Decode the cover first, so a screenshot under virtual time has it.
const cover = MOCK_MUSIC[SONG]?.coverUrl;
const ready = cover ? Object.assign(new Image(), { src: cover }).decode().catch(() => {}) : Promise.resolve();
void ready.then(() => ReactDOM.createRoot(document.getElementById('root')!).render(<Preview />));
