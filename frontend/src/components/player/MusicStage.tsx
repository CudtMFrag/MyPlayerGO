import React, { useEffect, useMemo, useRef, useState } from 'react';
import { desktopBridge, onDesktopEvent, type MusicInfo } from '../../lib/bridge';
import type { MpvLiveSnapshot, MpvTrack } from '../../types/app';
import type { PlayerController } from './usePlayer';
import { Platter, Tonearm, type ArmGeometry, type ArmPose } from './turntableMotion';
import { t, useLocale, useT } from '../../i18n';
import './turntable.css';

/*
 * The music screen: a flat, precisely drawn record player. Solid colours
 * and crisp vector shapes only (no gloss, sheens or glows): a plain deck,
 * a grey platter, a black record with hairline grooves whose label is the
 * cover (or cream paper printed with the title), a straight tonearm that
 * swings in on play and lifts on pause, one knob. Beside it the title, the
 * artist, the album and the format. Shown instead of the picture for music
 * files; the player's own bar stays the transport.
 */

const TEXT = {
  brand: 'MyPlayerGO',
  get side() { return t('player.music.side'); },
  rpm: '33⅓',
  rpmUnit: 'RPM',
  get lossless() { return t('player.music.lossless'); },
  hiRes: 'Hi-Res',
  bit: (n: number) => `${n} bit`,
  khz: (hz: number) => `${+(hz / 1000).toFixed(1)} kHz`,
  channels: (n: number) => (n === 1 ? t('media.chMono') : t('media.chN', { n })),
};

/* ---------- Geometry (deck units: 125 wide, 100 high) ---------- */

const W = 125;
const H = 100;
const PLATTER = { cx: 50, cy: 50, r: 44 };
const RECORD_R = 41.2;
const LABEL_R = 14.2;
const ARM: ArmGeometry = { pivot: [104, 21], centre: [50, 50], tip: [-3.45, 62.5], rOuter: 40.2, rInner: 18.6 };
/** The arm's box around its pivot (arm frame, pointing down at rest). */
const ARM_BOX = { x0: -10, y0: -17, w: 20, h: 82 };
/** The cue lever's post on the arm base, and the start/stop knob. */
const CUE = { x: 110.2, y: 27.4 };
const KNOB = { x: 115.6, y: 89, r: 4.4 };
/** Where the arm rests: a cradle under the tube on the base's rim. */
const REST_Y = 29.4;

const px = (u: number) => `${(u / W) * 100}%`;
const py = (u: number) => `${(u / H) * 100}%`;

const boxStyle = (x: number, y: number, w: number, h: number): React.CSSProperties => ({ left: px(x), top: py(y), width: px(w), height: py(h) });
const armBoxStyle = (dx = 0, dy = 0) => boxStyle(ARM.pivot[0] + ARM_BOX.x0 + dx, ARM.pivot[1] + ARM_BOX.y0 + dy, ARM_BOX.w, ARM_BOX.h);
const ARM_ORIGIN = `${(-ARM_BOX.x0 / ARM_BOX.w) * 100}% ${(-ARM_BOX.y0 / ARM_BOX.h) * 100}%`;

/** Record units (radius 50): grooves between the lead-in and the run-out,
 * each a hairline of its own faint weight; the bands between the tracks. */
const GROOVE_OUT = 48.4;
const GROOVE_IN = 22.6;
const GROOVES: { r: number; o: number }[] = (() => {
  const out: { r: number; o: number }[] = [];
  let seed = 11;
  for (let r = GROOVE_OUT; r > GROOVE_IN; r -= 0.58) {
    seed = (seed * 9301 + 49297) % 233280;
    out.push({ r: +r.toFixed(2), o: +(0.06 + 0.06 * (seed / 233280)).toFixed(3) });
  }
  return out;
})();
const TRACK_GAPS = [43.2, 37.9, 33.1, 27.6];

/* ---------- Theme, motion, tags ---------- */

export type StageTone = 'dark' | 'light';

function useStageTone(ctl: PlayerController): StageTone {
  const [tone, setTone] = useState<StageTone>(() => (ctl.kind === 'sim' && document.documentElement.getAttribute('data-theme') === 'light' ? 'light' : 'dark'));
  useEffect(() => {
    if (ctl.kind === 'sim') {
      const read = () => setTone(document.documentElement.getAttribute('data-theme') === 'light' ? 'light' : 'dark');
      read();
      const mo = new MutationObserver(read);
      mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-theme'] });
      return () => mo.disconnect();
    }
    // Go resolves the theme (系统 from Windows itself: this window's own
    // colour scheme is the player's dark one, so it can't tell) and says so
    // again whenever it changes; it used to be read once, so the stage kept
    // the colours it opened with.
    const take = (p: { theme?: string }) => {
      if (p.theme === 'light' || p.theme === 'dark') setTone(p.theme);
    };
    void desktopBridge.playerPrefs().then(take).catch(() => {});
    return onDesktopEvent<{ theme?: string }>('myplayergo:player-prefs', take);
  }, [ctl.kind]);
  return tone;
}

function prefersReducedMotion(): boolean {
  return document.documentElement.getAttribute('data-motion') === 'reduced' || window.matchMedia('(prefers-reduced-motion: reduce)').matches;
}

function useReducedMotion(): boolean {
  const [reduced, setReduced] = useState(prefersReducedMotion);
  useEffect(() => {
    const mq = window.matchMedia('(prefers-reduced-motion: reduce)');
    const read = () => setReduced(prefersReducedMotion());
    mq.addEventListener('change', read);
    const mo = new MutationObserver(read);
    mo.observe(document.documentElement, { attributes: true, attributeFilter: ['data-motion'] });
    return () => {
      mq.removeEventListener('change', read);
      mo.disconnect();
    };
  }, []);
  return reduced;
}

/** The playing file's tags and cover: read by the backend once per file,
 * asked again when mpv has opened it (its metadata fills the gaps). */
function useMusicInfo(ctl: PlayerController): MusicInfo | null {
  const s = ctl.snap;
  const [info, setInfo] = useState<MusicInfo | null>(null);
  useEffect(() => {
    if (ctl.kind === 'sim') {
      setInfo(ctl.music ?? null);
      return;
    }
    if (!s.audio || !s.path) {
      setInfo(null);
      return;
    }
    let live = true;
    void desktopBridge
      .playerMusicInfo()
      .then((i) => {
        if (live && i?.key === s.path) setInfo(i);
      })
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [ctl.kind, ctl.music, s.audio, s.path, s.loading]);
  return info && (ctl.kind === 'sim' || info.key === s.path) ? info : null;
}

/** An image once it has loaded (the label never shows half an image):
 * the URL, 'loading', or 'none' (no URL, or it failed). */
function useLoadedImage(url?: string): string {
  const [state, setState] = useState<{ url?: string; v: string }>({ v: 'none' });
  useEffect(() => {
    if (!url) {
      setState({ v: 'none' });
      return;
    }
    let live = true;
    setState({ url, v: 'loading' });
    const im = new Image();
    im.decoding = 'async';
    im.onload = () => live && setState({ url, v: url });
    im.onerror = () => live && setState({ url, v: 'none' });
    im.src = url;
    return () => {
      live = false;
    };
  }, [url]);
  return state.url === url ? state.v : url ? 'loading' : 'none';
}

/** The cover's characteristic colour (an average leaning to its saturated
 * pixels), or null when it cannot be read (no CORS, no cover). */
function useCoverTint(url: string | null): string | null {
  const [tint, setTint] = useState<{ url: string; c: string } | null>(null);
  useEffect(() => {
    if (!url) return;
    let live = true;
    const im = new Image();
    im.crossOrigin = 'anonymous';
    im.decoding = 'async';
    im.onload = () => {
      if (!live) return;
      try {
        const cv = document.createElement('canvas');
        cv.width = cv.height = 10;
        const ctx = cv.getContext('2d', { willReadFrequently: true });
        if (!ctx) return;
        ctx.drawImage(im, 0, 0, 10, 10);
        const d = ctx.getImageData(0, 0, 10, 10).data;
        let r = 0, g = 0, b = 0, w = 0;
        for (let i = 0; i < d.length; i += 4) {
          const mx = Math.max(d[i], d[i + 1], d[i + 2]);
          const mn = Math.min(d[i], d[i + 1], d[i + 2]);
          const k = 0.15 + (mx ? (mx - mn) / mx : 0);
          r += d[i] * k;
          g += d[i + 1] * k;
          b += d[i + 2] * k;
          w += k;
        }
        setTint({ url, c: `rgb(${Math.round(r / w)} ${Math.round(g / w)} ${Math.round(b / w)})` });
      } catch {
        /* a cover without CORS: no tint */
      }
    };
    im.src = url;
    return () => {
      live = false;
    };
  }, [url]);
  return url && tint?.url === url ? tint.c : null;
}

/* ---------- Format line ---------- */

const CODECS: Record<string, string> = {
  flac: 'FLAC', mp3: 'MP3', mp2: 'MP2', aac: 'AAC', alac: 'ALAC', opus: 'Opus', vorbis: 'Vorbis', ape: 'APE', wavpack: 'WavPack', tak: 'TAK',
  wmav1: 'WMA', wmav2: 'WMA', wmapro: 'WMA Pro', wmalossless: 'WMA Lossless', ac3: 'Dolby Digital', eac3: 'Dolby Digital Plus', truehd: 'Dolby TrueHD', dts: 'DTS',
};
const LOSSLESS = /^(flac|alac|ape|wavpack|tak|wmalossless|truehd|mlp|pcm_|dsd_)/;

function formatChips(info: MusicInfo | null, track: MpvTrack | undefined, path: string): string[] {
  const codec = (track?.codec || '').toLowerCase();
  const ext = (path.split('?')[0].match(/\.([a-z0-9]+)$/i)?.[1] || '').toLowerCase();
  const dsd = codec.startsWith('dsd_') || ext === 'dsf' || ext === 'dff';
  let name = CODECS[codec] || '';
  if (!name && codec.startsWith('pcm_')) name = ext === 'aif' || ext === 'aiff' ? 'AIFF' : 'WAV';
  if (!name && dsd) name = 'DSD';
  if (!name) name = (ext || codec).toUpperCase();
  const rate = info?.sampleRate || track?.sampleRate || 0;
  const bits = info?.bitDepth || 0;
  const out = [name];
  if (dsd) {
    if (rate >= 2_822_400) out.push(`DSD${Math.round(rate / 44_100)}`);
  } else {
    if (bits) out.push(TEXT.bit(bits));
    if (rate) out.push(TEXT.khz(rate));
  }
  const lossless = dsd || LOSSLESS.test(codec) || ['flac', 'alac', 'ape', 'wv', 'wav', 'aif', 'aiff'].includes(ext);
  if (lossless) out.push(dsd || bits >= 24 || rate > 48_000 ? TEXT.hiRes : TEXT.lossless);
  const ch = track?.channelCount || 0;
  if (ch && ch !== 2) out.push(TEXT.channels(ch));
  return out.filter(Boolean);
}

/* ---------- Label ---------- */

/** Cuts a line to about n wide characters (CJK count double). */
function clip(s: string, n: number): string {
  let w = 0;
  let out = '';
  for (const ch of s) {
    w += /[⺀-￿]/.test(ch) ? 2 : 1;
    if (w > n) return out.trimEnd() + '…';
    out += ch;
  }
  return out;
}

/** The label a record without a cover gets: plain cream paper, printed in
 * one ink (upright when the record stops; see Platter's run-down). */
const PaperLabel: React.FC<{ title: string; artist: string }> = ({ title, artist }) => {
  useT();
  return (
    <svg viewBox="0 0 100 100" className="tt-label-art" aria-hidden="true">
      <circle cx="50" cy="50" r="50" className="tt-paper" />
      <circle cx="50" cy="50" r="46" fill="none" className="tt-ink-line" strokeWidth="0.35" />
      <text x="50" y="35" textAnchor="middle" className="tt-ink tt-label-title" fontSize={title.length > 14 ? 6.2 : 7.8}>
        {clip(title, 24)}
      </text>
      <path d="M 38 41.4 H 62" className="tt-ink-line" strokeWidth="0.35" />
      {artist && (
        <text x="50" y="66.5" textAnchor="middle" className="tt-ink tt-label-small" fontSize="4.2" letterSpacing="0.4" opacity="0.85">
          {clip(artist.toUpperCase(), 30)}
        </text>
      )}
      <text x="50" y="73.4" textAnchor="middle" className="tt-ink tt-label-small" fontSize="3.4" letterSpacing="0.4" opacity="0.6">
        {`${TEXT.rpm} ${TEXT.rpmUnit}`}
      </text>
      <text x="50" y="86" textAnchor="middle" className="tt-ink tt-label-small" fontSize="2.8" letterSpacing="0.6" opacity="0.5">
        {TEXT.side}
      </text>
    </svg>
  );
};

/** The black disc: hairline grooves (each ring looks the same at any angle,
 * so the turning shows only on the label), smooth bands between the tracks,
 * a smooth lead-in and run-out. */
const RecordArt: React.FC = () => (
  <svg viewBox="0 0 100 100" className="tt-record-art" aria-hidden="true">
    <circle cx="50" cy="50" r="50" className="tt-vinyl" />
    <g className="tt-groove" fill="none" strokeWidth="0.13">
      {GROOVES.map((g) => (
        <circle key={g.r} cx="50" cy="50" r={g.r} strokeOpacity={g.o} />
      ))}
    </g>
    <g className="tt-vinyl-band" fill="none" strokeWidth="0.9">
      {TRACK_GAPS.map((r) => (
        <circle key={r} cx="50" cy="50" r={r} />
      ))}
    </g>
    <g className="tt-groove" fill="none" strokeWidth="0.22" strokeOpacity="0.13">
      {TRACK_GAPS.map((r) => (
        <circle key={r} cx="50" cy="50" r={r + 0.45} />
      ))}
    </g>
    <g className="tt-groove" fill="none" strokeWidth="0.2" strokeOpacity="0.16">
      <circle cx="50" cy="50" r={GROOVE_OUT + 0.3} />
      <circle cx="50" cy="50" r={GROOVE_IN - 0.2} />
      <circle cx="50" cy="50" r="49.6" strokeOpacity="0.22" />
    </g>
  </svg>
);

/* ---------- Arm ---------- */

/** The arm, drawn around its pivot (0, 0), pointing down at rest: a
 * straight tube, a plain counterweight, a gimbal, a simple headshell.
 * shadow: the same outline in black (blurred by CSS). */
const ArmArt: React.FC<{ shadow?: boolean }> = ({ shadow }) => {
  const c = (cls: string) => (shadow ? 'tt-arm-sil' : cls);
  return (
    <svg viewBox={`${ARM_BOX.x0} ${ARM_BOX.y0} ${ARM_BOX.w} ${ARM_BOX.h}`} className="tt-arm-art" aria-hidden="true">
      {/* Counterweight behind the pivot: stub, weight, one scale line. */}
      <rect x="-0.7" y="-8" width="1.4" height="8" className={c('tt-m2')} />
      <rect x="-3" y="-15.4" width="6" height="8.2" rx="0.9" className={c('tt-weight')} />
      {!shadow && <rect x="-3" y="-10.2" width="6" height="0.4" className="tt-m3-line" />}
      {/* Tube down to the headshell's collar (its right half a shade darker). */}
      <rect x="-0.95" y="3" width="1.9" height="49.4" rx="0.95" className={c('tt-m1')} />
      {!shadow && <rect x="0.15" y="3" width="0.8" height="49.4" className="tt-m-shade" />}
      <rect x="-1.3" y="51.4" width="2.6" height="2.9" rx="0.35" className={c('tt-m2')} />
      {/* Gimbal: a disc with a bearing ring and a screw. */}
      <circle r="4.2" className={c('tt-m1')} />
      {!shadow && (
        <>
          <circle r="4.2" fill="none" className="tt-hair" strokeWidth="0.16" />
          <circle r="2.25" className="tt-m2" />
          <circle r="0.7" className="tt-m3" />
        </>
      )}
      {/* Headshell (offset angle), finger lift, cartridge, stylus. */}
      <g transform="translate(0 54) rotate(22)">
        <path d="M 2.1 2.5 L 5.6 3.7" className={shadow ? 'tt-arm-sil-line' : 'tt-m2-line'} strokeWidth="0.8" strokeLinecap="round" fill="none" />
        <path d="M -1.6 0 H 1.6 L 2.3 9.6 H -2.3 Z" className={c('tt-m1')} strokeLinejoin="round" />
        {!shadow && (
          <>
            <path d="M -1.6 0 H 1.6 L 2.3 9.6 H -2.3 Z" fill="none" className="tt-hair" strokeWidth="0.14" strokeLinejoin="round" />
            <rect x="-1.7" y="4.3" width="3.4" height="5" rx="0.35" className="tt-cart" />
            <circle cx="-0.95" cy="2.2" r="0.32" className="tt-m3" />
            <circle cx="0.95" cy="2.2" r="0.32" className="tt-m3" />
            <rect x="-0.3" y="9.3" width="0.6" height="0.7" className="tt-stylus" />
          </>
        )}
      </g>
    </svg>
  );
};

/** The cue lever beside the arm: down while the stylus plays, up when it
 * is lifted (a transition on its own data-lifted). */
const CueLever = React.forwardRef<HTMLDivElement>((_, ref) => (
  <div ref={ref} className="tt-cue" style={boxStyle(CUE.x - 2, CUE.y - 2, 4, 10)}>
    <svg viewBox="-2 -2 4 10" className="tt-cue-art" aria-hidden="true">
      <rect x="-0.42" y="0" width="0.84" height="5.6" rx="0.42" className="tt-m2" />
      <rect x="-0.72" y="4.9" width="1.44" height="2.7" rx="0.72" className="tt-m3" />
      <circle r="1.3" className="tt-m1" />
      <circle r="1.3" fill="none" className="tt-hair" strokeWidth="0.14" />
      <circle r="0.42" className="tt-m3" />
    </svg>
  </div>
));

/* ---------- The turntable ---------- */

const Turntable: React.FC<{ ctl: PlayerController; cover: string | null; pending: boolean; title: string; artist: string }> = ({ ctl, cover, pending, title, artist }) => {
  useT();
  const s = ctl.snap;
  const reduced = useReducedMotion();
  const outerRef = useRef<HTMLDivElement | null>(null);
  const innerRef = useRef<HTMLDivElement | null>(null);
  const armRot = useRef<HTMLDivElement | null>(null);
  const armLift = useRef<HTMLDivElement | null>(null);
  const shRot = useRef<HTMLDivElement | null>(null);
  const shLift = useRef<HTMLDivElement | null>(null);
  const cueRef = useRef<HTMLDivElement | null>(null);
  const motion = useRef<{ platter: Platter; arm: Tonearm } | null>(null);

  useEffect(() => {
    if (!outerRef.current || !innerRef.current || !armRot.current || !armLift.current || !shRot.current || !shLift.current || !cueRef.current) return;
    const m = { platter: new Platter(outerRef.current, innerRef.current), arm: new Tonearm([armRot.current, shRot.current], [armLift.current, shLift.current, cueRef.current], ARM) };
    motion.current = m;
    return () => {
      m.platter.dispose();
      m.arm.dispose();
      motion.current = null;
    };
  }, []);

  // The motion follows the playback state; user seeks (the clock's jumps)
  // move the arm too.
  const [jump, setJump] = useState(ctl.clock.jumpSeq);
  useEffect(() => ctl.clock.subscribe(() => setJump(ctl.clock.jumpSeq)), [ctl.clock]);

  const ended = !s.running || s.eof;
  const spinning = s.running && s.playing && !s.loading && !s.eof;
  useEffect(() => {
    const m = motion.current;
    if (!m) return;
    m.platter.set(spinning && !reduced, reduced);
    const dur = s.duration || 0;
    const now = ctl.clock.now();
    const pose: ArmPose = ended ? 'rest' : spinning ? 'play' : 'cued';
    const progress = dur > 0 ? now / dur : 0;
    const remainingMs = dur > 0 && spinning ? ((dur - now) * 1000) / (s.speed || 1) : 0;
    m.arm.apply({ pose, progress, remainingMs }, reduced);
  }, [spinning, ended, reduced, s.duration, s.speed, s.path, s.seeking, jump, ctl.clock]);

  const recordInset = `${((PLATTER.r - RECORD_R) / (PLATTER.r * 2)) * 100}%`;
  const [ax, ay] = ARM.pivot;
  return (
    <div className="tt-plinth" data-playing={spinning || undefined}>
      <svg className="tt-plinth-art" viewBox={`0 0 ${W} ${H}`} aria-hidden="true">
        {/* The arm's base: one flat plate; the rest cradle on its rim. */}
        <circle cx={ax} cy={ay} r="9.7" className="tt-base" strokeWidth="0.12" />
        <rect x={ax - 2.7} y={REST_Y - 1.15} width="5.4" height="2.3" rx="1.15" className="tt-rest" />
        <rect x={ax - 0.95} y={REST_Y - 1.15} width="1.9" height="2.3" className="tt-rest-slot" />
        <text x="7" y="94.4" className="tt-wordmark" fontSize="2.3">
          {TEXT.brand}
        </text>
      </svg>
      <CueLever ref={cueRef} />
      <div className="tt-knob" style={boxStyle(KNOB.x - KNOB.r, KNOB.y - KNOB.r, KNOB.r * 2, KNOB.r * 2)} aria-hidden="true">
        <div className="tt-knob-cap">
          <div className="tt-knob-mark" />
        </div>
      </div>
      <div className="tt-platter-pos" style={boxStyle(PLATTER.cx - PLATTER.r, PLATTER.cy - PLATTER.r, PLATTER.r * 2, PLATTER.r * 2)}>
        <div className="tt-platter-shadow" />
        <svg viewBox="0 0 100 100" className="tt-platter" aria-hidden="true">
          <circle cx="50" cy="50" r="50" className="tt-platter-rim" />
          <circle cx="50" cy="50" r="48.4" className="tt-platter-top" />
        </svg>
        <div ref={outerRef} className="tt-spin">
          <div ref={innerRef} className="tt-spin">
            <div className="tt-record" style={{ inset: recordInset }}>
              <RecordArt />
              <div className="tt-label" style={{ inset: `${((RECORD_R - LABEL_R) / (RECORD_R * 2)) * 100}%` }}>
                {!pending && !cover && <PaperLabel title={title} artist={artist} />}
                {cover && <img src={cover} alt="" draggable={false} className="tt-label-cover" />}
              </div>
            </div>
          </div>
        </div>
        <div className="tt-spindle" />
      </div>
      <div className="tt-arm tt-arm-shadow" style={armBoxStyle(1.1, 1.7)}>
        <div ref={shRot} className="tt-arm-rot" style={{ transformOrigin: ARM_ORIGIN }}>
          <div ref={shLift} className="tt-arm-lift" style={{ transformOrigin: ARM_ORIGIN }}>
            <ArmArt shadow />
          </div>
        </div>
      </div>
      <div className="tt-arm" style={armBoxStyle()}>
        <div ref={armRot} className="tt-arm-rot" style={{ transformOrigin: ARM_ORIGIN }}>
          <div ref={armLift} className="tt-arm-lift" style={{ transformOrigin: ARM_ORIGIN }}>
            <ArmArt />
          </div>
        </div>
      </div>
    </div>
  );
};

/* ---------- The stage ---------- */

function selectedAudio(s: MpvLiveSnapshot): MpvTrack | undefined {
  return s.tracks.find((t) => t.type === 'audio' && t.selected) ?? s.tracks.find((t) => t.type === 'audio');
}

/**
 * layer 'backdrop': the plain ground behind the whole window, faintly
 * tinted with the cover's colour (its bars float on it); 'deck': the
 * turntable and the tags in the picture's place; 'full': both, full screen
 * (room left for the floating islands).
 */
export const MusicStage: React.FC<{ ctl: PlayerController; layer: 'backdrop' | 'deck' | 'full' }> = ({ ctl, layer }) => {
  const locale = useLocale();
  const s = ctl.snap;
  const tone = useStageTone(ctl);
  const info = useMusicInfo(ctl);
  const coverState = useLoadedImage(info?.coverUrl);
  const cover = coverState === 'loading' || coverState === 'none' ? null : coverState;
  const tint = useCoverTint(layer === 'deck' ? null : cover);
  const title = info?.title || s.title;
  const artist = info?.artist || info?.albumArtist || '';
  const chips = useMemo(() => formatChips(info, selectedAudio(s), s.path), [info, s, locale]);

  // The windowed player's caption buttons follow the stage's tone.
  useEffect(() => {
    if (ctl.kind !== 'mpv' || layer !== 'backdrop') return;
    void desktopBridge.playerCaptionTheme(tone).catch(() => {});
    return () => void desktopBridge.playerCaptionTheme('dark').catch(() => {});
  }, [ctl.kind, layer, tone]);

  const backdrop = (
    <div className="tt-backdrop" data-tone={tone} aria-hidden="true">
      {tint && <div key={tint} className="tt-backdrop-tint" style={{ '--tt-tint': tint } as React.CSSProperties} />}
    </div>
  );
  if (layer === 'backdrop') return backdrop;

  const album = info?.album || '';
  const year = info?.year ? String(info.year) : '';
  const deck = (
    <div className="tt-stage" data-tone={tone} data-layer={layer}>
      <div className="tt-layout">
        <div className="tt-unit">
          <Turntable ctl={ctl} cover={cover} pending={!info || coverState === 'loading'} title={title} artist={artist} />
        </div>
        <div className="tt-info">
          <h1 className="tt-title" title={title}>
            {title}
          </h1>
          {artist && (
            <div className="tt-artist truncate" title={artist}>
              {artist}
            </div>
          )}
          {(album || year) && (
            <div className="tt-album">
              {album && (
                <span className="truncate" title={album}>
                  {album}
                </span>
              )}
              {year && <span className="tt-year">{year}</span>}
            </div>
          )}
          <div className="tt-chips">
            {chips.map((c) => (
              <span key={c} className="tt-chip" data-hi={c === TEXT.hiRes || c === TEXT.lossless || undefined}>
                {c}
              </span>
            ))}
          </div>
        </div>
      </div>
    </div>
  );
  if (layer === 'deck') return deck;
  return (
    <div className="absolute inset-0">
      {backdrop}
      {deck}
    </div>
  );
};

/** Whether a path names a music file (for the browser preview's player). */
export function isAudioPath(p: string): boolean {
  return /\.(mp3|flac|m4a|aac|alac|wav|aiff?|ape|ogg|oga|opus|wma|dsf|dff|wv)$/i.test(p.split('?')[0]);
}
