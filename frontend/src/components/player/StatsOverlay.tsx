import React, { useEffect, useRef, useState } from 'react';
import { desktopBridge } from '../../lib/bridge';
import { Glyph } from '../icons/Icon';
import { fmtNetSpeed } from './Scrubber';
import { setStatsOpen } from './popupLayer';
import { displayFps, interpOf, interpolatedFps, sourceFps, type Stats } from './frameRates';
import { useLocale, useT } from '../../i18n';

/**
 * Video statistics, like YouTube's "stats for nerds": a panel that stays on
 * the picture's left and reads mpv every second — the film, the window,
 * frame rates and drops, colour, audio, bitrate, network and buffer.
 * Full screen it lives in the overlay page; windowed in the popup layer
 * (mouse pass-through, so the close button only shows where it can be
 * clicked; Shift+I closes it anywhere).
 */

const num = (v: unknown): number => (typeof v === 'number' && Number.isFinite(v) ? v : 0);
const str = (v: unknown): string => (typeof v === 'string' ? v : '');
const obj = (v: unknown): Record<string, unknown> => (v && typeof v === 'object' ? (v as Record<string, unknown>) : {});

export function fmtBits(bps: number): string {
  if (bps <= 0) return '—';
  if (bps >= 1e6) return `${(bps / 1e6).toFixed(1)} Mbps`;
  return `${Math.round(bps / 1e3)} kbps`;
}

function fmtBytes(b: number): string {
  if (b <= 0) return '—';
  if (b >= 1024 ** 3) return `${(b / 1024 ** 3).toFixed(2)} GB`;
  if (b >= 1024 ** 2) return `${(b / 1024 ** 2).toFixed(1)} MB`;
  return `${Math.round(b / 1024)} KB`;
}

function fps(v: number): string {
  return v > 0 ? `${v.toFixed(3).replace(/\.?0+$/, '')}` : '—';
}

const COLOR_NAMES: Record<string, string> = {
  'bt.2020': 'BT.2020',
  'bt.709': 'BT.709',
  'bt.601-525': 'BT.601',
  'bt.601-625': 'BT.601',
  'dci-p3': 'DCI-P3',
  'display-p3': 'Display P3',
  pq: 'PQ (ST 2084)',
  hlg: 'HLG',
  'bt.1886': 'BT.1886',
  srgb: 'sRGB',
  'gamma2.2': 'Gamma 2.2',
  'bt.2020-ncl': 'BT.2020 NCL',
  dolbyvision: 'Dolby Vision',
};
const colorName = (s: string) => COLOR_NAMES[s] ?? (s ? s.toUpperCase() : '—');

const Row: React.FC<{ k: string; v: React.ReactNode; warn?: boolean }> = ({ k, v, warn }) => (
  <div className="flex items-baseline justify-between gap-4 py-[1.5px]">
    <span className="shrink-0 text-white/50">{k}</span>
    <span className="min-w-0 truncate text-right" style={{ color: warn ? '#ffb86b' : 'rgba(255,255,255,0.92)' }}>
      {v}
    </span>
  </div>
);

const Section: React.FC<{ title: string; children: React.ReactNode }> = ({ title, children }) => (
  <div className="pt-2 first:pt-0">
    <div className="mb-1 text-[10.5px] font-semibold tracking-[0.06em] text-white/38">{title}</div>
    {children}
  </div>
);

export const StatsOverlay: React.FC<{ open: boolean; top: number; left: number; onRect?: (r: DOMRect | null) => void }> = ({ open, top, left, onRect }) => {
  const tr = useT();
  const locale = useLocale();
  const [s, setS] = useState<Stats>({});
  // The frame rate actually shown, measured: frames played since the last
  // reading minus the ones dropped, over the time elapsed.
  const [live, setLive] = useState(-1);
  /** The rate after interpolation. */
  const [made, setMade] = useState(0);
  const last = useRef<{ t: number; pos: number; drops: number; late: number; interp: string } | null>(null);
  const alive = useRef(true);
  const box = useRef<HTMLDivElement | null>(null);
  const rectCb = useRef(onRect);
  rectCb.current = onRect;

  // The popup layer takes the mouse only over the panel (so its close
  // button works while the picture under the rest stays clickable).
  useEffect(() => {
    const el = box.current;
    if (!open || !el) {
      rectCb.current?.(null);
      return;
    }
    const send = () => rectCb.current?.(el.getBoundingClientRect());
    send();
    const ro = new ResizeObserver(send);
    ro.observe(el);
    window.addEventListener('resize', send);
    return () => {
      ro.disconnect();
      window.removeEventListener('resize', send);
      rectCb.current?.(null);
    };
  }, [open, top, left]);

  useEffect(() => {
    if (!open) return;
    alive.current = true;
    const tick = () =>
      void desktopBridge
        .mpvStats()
        .then((r) => {
          if (!alive.current) return;
          setS(r);
          const now = performance.now();
          const pos = num(r['time-pos']);
          // Interpolated, the output's drops are of the frames it made.
          const interp = interpOf(r);
          const late = num(r['frame-drop-count']) + (interp === 'motion' ? num(r['vo-delayed-frame-count']) : 0);
          const drops = num(r['decoder-frame-drop-count']) + (interp ? 0 : num(r['frame-drop-count']));
          const rate = sourceFps(r);
          const prev = last.current?.interp === interp ? last.current : null;
          last.current = { t: now, pos, drops, late, interp };
          if (prev && now > prev.t) {
            const dt = (now - prev.t) / 1000;
            const dp = pos - prev.pos;
            // A seek or a pause reads as 0 played frames; skip jumps.
            const v = r['pause'] === true || r['paused-for-cache'] === true ? 0 : dp < 0 || dp > dt * 8 ? NaN : Math.max(0, (dp * rate - (drops - prev.drops)) / dt);
            if (!Number.isNaN(v)) {
              setLive(v);
              setMade(v > 0 ? Math.max(0, interpolatedFps(r) - Math.max(0, late - prev.late) / dt) : 0);
            }
          }
        })
        .catch(() => {});
    tick();
    const t = window.setInterval(tick, 1000);
    return () => {
      alive.current = false;
      window.clearInterval(t);
    };
  }, [open]);

  if (!open) return null;
  const vp = obj(s['video-params']);
  const vt = obj(s['video-target-params']);
  const osd = obj(s['osd-dimensions']);
  const ap = obj(s['audio-params']);
  const cache = obj(s['demuxer-cache-state']);
  const drops = num(s['frame-drop-count']);
  const decDrops = num(s['decoder-frame-drop-count']);
  const delayed = num(s['vo-delayed-frame-count']);
  const avsync = num(s['avsync']);
  const srcPeak = num(vp['max-cll']) || num(vp['max-luma']);
  const outPeak = num(vt['max-luma']);
  const hw = str(s['hwdec-current']);
  const pix = str(vp['hw-pixelformat'])
    ? locale === 'zh-CN'
      ? `${str(vp['pixelformat'])}（${str(vp['hw-pixelformat'])}）`
      : `${str(vp['pixelformat'])} (${str(vp['hw-pixelformat'])})`
    : str(vp['pixelformat']);
  const ch = num(ap['channel-count']);
  // What it should be: the film's rate at this speed, at most the display's.
  const want = Math.min(sourceFps(s) * (num(s['speed']) || 1), num(s['display-fps']) || Infinity);
  const interp = interpOf(s);
  const wantMade = interpolatedFps(s);
  const rateText = (v: number) => (live < 0 ? tr('player.stats.measuring') : s['pause'] === true ? tr('player.paused') : `${v.toFixed(1)} fps`);
  const gamma = str(vp.gamma);
  const range =
    num(s['mpg-dovi-profile']) > 0
      ? 'Dolby Vision'
      : gamma === 'hlg'
        ? locale === 'zh-CN'
          ? 'HDR（HLG）'
          : 'HDR (HLG)'
        : gamma === 'pq'
          ? locale === 'zh-CN'
            ? 'HDR（PQ）'
            : 'HDR (PQ)'
          : gamma
            ? 'SDR'
            : '—';
  const outGamma = str(vt.gamma);
  const outRange = outGamma === 'pq' || outGamma === 'hlg' ? 'HDR' : outGamma ? 'SDR' : '';
  // mpv's codec descriptions list every alias (H.264 / AVC / MPEG-4 AVC…): the first is enough.
  const codec = (str(s['current-tracks/video/codec-desc']) || str(s['video-codec']) || '—').split(' / ')[0];
  const audioCodec = (str(s['current-tracks/audio/codec-desc']) || str(s['audio-codec-name']) || '—').split(' / ')[0];
  const sep = tr('common.commaSep');

  return (
    <div ref={box} className="stats-overlay pointer-events-auto fixed z-[60] w-[356px] select-text" style={{ top, left }} role="status" aria-label={tr('player.stats.title')}>
      <div className="flex items-center justify-between pb-2">
        <span className="text-[12px] font-semibold text-white">{tr('player.stats.title')}</span>
        <button type="button" data-stats-close="" aria-label={tr('common.close')} data-tip={tr('common.close')} data-tip-kbd="Shift I" onClick={() => setStatsOpen(false)} className="ease-ui -mr-1 flex h-6 w-6 items-center justify-center rounded-full text-white/60 hover:bg-white/10 hover:text-white">
          <Glyph name="x" size={12} strokeWidth={2} />
        </button>
      </div>
      <Section title={tr('player.stats.secPicture')}>
        <Row k={tr('player.stats.resolution')} v={num(vp.w) ? `${num(vp.w)} × ${num(vp.h)}${num(osd.w) ? tr('player.stats.windowSize', { w: num(osd.w), h: num(osd.h) }) : ''}` : '—'} />
        <Row k={tr('player.stats.codec')} v={codec} />
        <Row k={tr('player.stats.decode')} v={`${hw && hw !== 'no' ? tr('player.stats.hwDecode', { hw }) : tr('player.stats.swDecode')}${pix ? `${sep}${pix}` : ''}`} />
      </Section>
      <Section title={tr('player.stats.secFps')}>
        <Row
          k={tr(interp ? 'player.stats.fpsBefore' : 'player.stats.liveFps')}
          v={rateText(live)}
          warn={live >= 0 && s['pause'] !== true && want > 0 && live < want * 0.95}
        />
        {interp && (
          <Row
            k={tr('player.stats.fpsAfter')}
            v={wantMade > 0 ? rateText(made) : tr('player.stats.interpIdle')}
            warn={live >= 0 && s['pause'] !== true && (wantMade === 0 || made < wantMade * 0.95)}
          />
        )}
        <Row k={tr('player.stats.sourceFps')} v={`${fps(sourceFps(s))} fps`} />
        <Row k={tr('player.stats.displayHz')} v={`${fps(displayFps(s))} Hz`} />
        <Row k={tr('player.stats.drops')} v={tr('player.stats.dropsVal', { dec: decDrops, out: drops, del: delayed })} warn={drops + decDrops + delayed > 0} />
        <Row k={tr('player.stats.avSync')} v={`${avsync > 0 ? '+' : ''}${Math.round(avsync * 1000)} ms`} warn={Math.abs(avsync) > 0.1} />
      </Section>
      <Section title={tr('player.stats.secColor')}>
        <Row k={tr('player.stats.dynamicRange')} v={`${range}${outRange ? tr('player.stats.rangeOut', { out: outRange }) : ''}`} />
        <Row k={tr('player.stats.source')} v={`${colorName(str(vp.primaries))}${sep}${colorName(str(vp.gamma))}${srcPeak > 0 ? `${sep}${Math.round(srcPeak)} nits` : ''}`} />
        {num(s['mpg-dovi-profile']) > 0 && (
          <Row
            k={tr('player.stats.dovi')}
            v={(() => {
              const p = num(s['mpg-dovi-profile']);
              const el = str(s['mpg-dovi-el']);
              const on = s['mpg-dovi-el-enabled'] !== false;
              if (p === 7) {
                const kind = el === 'FEL' ? tr('player.stats.doviFel') : el === 'MEL' ? tr('player.stats.doviMel') : 'BL+EL';
                return tr('player.stats.doviP7Val', { kind, state: on ? tr('player.stats.doviComposited') : tr('player.stats.doviBaseOnly') });
              }
              return `Profile ${p}`;
            })()}
          />
        )}
        <Row k={tr('player.stats.display')} v={`${colorName(str(vt.primaries))}${sep}${colorName(str(vt.gamma))}${outPeak > 0 && str(vt.gamma) === 'pq' ? `${sep}${Math.round(outPeak)} nits` : ''}`} />
        <Row k={tr('player.stats.toneMapping')} v={str(s['tone-mapping']) || '—'} />
      </Section>
      <Section title={tr('player.stats.secAudio')}>
        <Row k={tr('player.stats.codec')} v={`${audioCodec}${ch ? tr('player.stats.audioChRate', { ch, khz: (num(ap.samplerate) / 1000).toFixed(1).replace(/\.0$/, '') }) : ''}`} />
        <Row k={tr('player.stats.audioApi')} v={str(s['current-ao']) || '—'} />
      </Section>
      <Section title={tr('player.stats.secBitrateNet')}>
        <Row k={tr('player.stats.videoBitrate')} v={fmtBits(num(s['video-bitrate']))} />
        <Row k={tr('player.stats.audioBitrate')} v={fmtBits(num(s['audio-bitrate']))} />
        <Row k={tr('player.stats.readSpeed')} v={fmtNetSpeed(num(s['cache-speed']))} />
        <Row k={tr('player.stats.cache')} v={tr('player.stats.cacheVal', { sec: num(s['demuxer-cache-duration']).toFixed(1), bytes: fmtBytes(num(cache['fw-bytes'])) })} />
        <Row k={tr('player.stats.file')} v={`${str(s['file-format']) || '—'}${sep}${fmtBytes(num(s['file-size']))}`} />
      </Section>    </div>
  );
};
