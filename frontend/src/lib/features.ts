/**
 * The headline features of a film, for the badges on its page and in the
 * player: resolution, dynamic range, immersive audio, the frame's shape.
 * Read from a media server's streams or from mpv's tracks.
 */
import { t } from '../i18n';
import type { MpvLiveSnapshot, MSStream } from '../types/app';

export type FeatureKind =
  | 'res' // 8K 4K 1080P 720P
  | 'dv' // Dolby Vision
  | 'hdr10plus'
  | 'hdr10'
  | 'hlg'
  | 'atmos'
  | 'dtsx'
  | 'dtshd'
  | 'truehd'
  | 'ddp'
  | 'dd'
  | 'dts'
  | 'imax'
  | 'ratio'
  | 'channels';

export interface Feature {
  kind: FeatureKind;
  /** The text the badge shows: "4K", "2.39:1", "7.1". */
  label: string;
  /** What the badge means, in full (the tooltip). */
  title: string;
}

function resolution(w: number, h: number): Feature | null {
  if (!w && !h) return null;
  if (w >= 7000 || h >= 4000) return { kind: 'res', label: '8K', title: t('media.res8k') };
  if (w >= 3800 || h >= 2000) return { kind: 'res', label: '4K', title: t('media.res4k', { w, h }) };
  if (w >= 1900 || h >= 1000) return { kind: 'res', label: '1080P', title: t('media.res1080p', { w, h }) };
  if (w >= 1200 || h >= 700) return { kind: 'res', label: '720P', title: t('media.res720p', { w, h }) };
  return { kind: 'res', label: 'SD', title: t('media.resSd', { w, h }) };
}

/** The frame's shape, as cinema names it; nothing for an ordinary 16:9. */
export function ratioOf(w: number, h: number, declared?: string): Feature | null {
  let r = 0;
  if (declared && /^\d+(\.\d+)?:\d+(\.\d+)?$/.test(declared)) {
    const [a, b] = declared.split(':').map(Number);
    if (a > 0 && b > 0) r = a / b;
  }
  // The stored frame is what the picture is; a declared 16:9 on a
  // letterboxed scope film says nothing about its shape.
  if (w > 0 && h > 0) r = w / h;
  if (!r) return null;
  const known: [number, string][] = [
    [1.33, '4:3'],
    [1.66, '1.66:1'],
    [1.85, '1.85:1'],
    [2.0, '2.00:1'],
    [2.2, '2.20:1'],
    [2.35, '2.35:1'],
    [2.39, '2.39:1'],
    [2.76, '2.76:1'],
  ];
  if (Math.abs(r - 16 / 9) < 0.03) return null;
  let best = known[0];
  for (const k of known) if (Math.abs(k[0] - r) < Math.abs(best[0] - r)) best = k;
  const label = Math.abs(best[0] - r) < 0.03 ? best[1] : `${r.toFixed(2)}:1`;
  return { kind: 'ratio', label, title: t('media.aspectTitle', { label }) };
}

function audioFeature(codec: string, profile: string, title: string, channels: number): Feature[] {
  const c = codec.toLowerCase();
  const all = `${profile} ${title}`;
  const out: Feature[] = [];
  const atmos = /atmos/i.test(all);
  if (/dts/.test(c) && /dts[:-]?x\b/i.test(all)) out.push({ kind: 'dtsx', label: 'DTS:X', title: t('media.dtsxTitle') });
  else if (atmos) out.push({ kind: 'atmos', label: 'ATMOS', title: c.includes('truehd') ? 'Dolby TrueHD + Dolby Atmos' : c.includes('eac3') ? 'Dolby Digital Plus + Dolby Atmos' : 'Dolby Atmos' });
  if (c.includes('truehd') || c === 'mlp') {
    if (!atmos) out.push({ kind: 'truehd', label: 'TrueHD', title: 'Dolby TrueHD' });
  } else if (c.includes('eac3')) {
    if (!atmos) out.push({ kind: 'ddp', label: 'DD+', title: 'Dolby Digital Plus' });
  } else if (c === 'ac3') out.push({ kind: 'dd', label: 'DD', title: 'Dolby Digital' });
  else if (c.includes('dts') && !out.some((f) => f.kind === 'dtsx')) {
    if (/ma|master/i.test(profile)) out.push({ kind: 'dtshd', label: 'DTS-HD MA', title: 'DTS-HD Master Audio' });
    else out.push({ kind: 'dts', label: 'DTS', title: 'DTS' });
  }
  if (channels >= 6) {
    const ch = channels >= 8 ? '7.1' : channels === 7 ? '6.1' : '5.1';
    out.push({ kind: 'channels', label: ch, title: t('media.channelsTitle', { ch }) });
  }
  return out;
}

function hdrFeature(rangeType: string, dv: number, el = ''): Feature | null {
  const rt = rangeType.toLowerCase();
  if (dv > 0 || rt.includes('dovi') || rt.includes('dolby')) {
    const elText = dv === 7 && el ? t('media.dvElSuffix', { el, desc: el === 'FEL' ? t('media.dvElFull') : t('media.dvElMin') }) : '';
    return { kind: 'dv', label: 'VISION', title: dv > 0 ? `Dolby Vision Profile ${dv}${elText}` : 'Dolby Vision' };
  }
  if (rt.includes('hdr10plus') || rt.includes('hdr10+')) return { kind: 'hdr10plus', label: 'HDR10+', title: t('media.hdr10plusTitle') };
  if (rt.includes('hdr')) return { kind: 'hdr10', label: 'HDR10', title: 'HDR10' };
  if (rt.includes('hlg')) return { kind: 'hlg', label: 'HLG', title: 'HLG' };
  return null;
}

/** From a media server's streams (the first video, the default audio). */
export function featuresFromStreams(streams: MSStream[], name = ''): Feature[] {
  const out: Feature[] = [];
  const v = streams.find((s) => s.type === 'Video');
  const audios = streams.filter((s) => s.type === 'Audio');
  const a = audios.find((s) => s.isDefault) ?? audios[0];
  if (/imax/i.test(name)) out.push({ kind: 'imax', label: 'IMAX', title: t('media.imaxTitle') });
  if (v) {
    const r = resolution(v.width ?? 0, v.height ?? 0);
    if (r) out.push(r);
    const h = hdrFeature(v.videoRangeType || v.videoRange || '', v.dvProfile ?? 0);
    if (h) out.push(h);
    // HDR10 under Dolby Vision (profile 7, 8.1) is a fallback, not a feature.
    if ((v.videoRangeType || '').toLowerCase().includes('hdr10plus') && h?.kind === 'dv') out.push({ kind: 'hdr10plus', label: 'HDR10+', title: t('media.hdr10plusTitle') });
  }
  // The best audio of all the tracks, not only the default one.
  const best = [...audios].sort((x, y) => audioRank(y) - audioRank(x))[0] ?? a;
  if (best) out.push(...audioFeature(best.codec || '', best.profile || '', `${best.title || ''} ${best.displayTitle || ''}`, best.channels ?? 0));
  if (v) {
    const r = ratioOf(v.width ?? 0, v.height ?? 0, v.aspectRatio);
    if (r) out.push(r);
  }
  return out;
}

function audioRank(s: MSStream): number {
  const all = `${s.profile ?? ''} ${s.title ?? ''} ${s.displayTitle ?? ''}`;
  const c = (s.codec || '').toLowerCase();
  if (/atmos/i.test(all) || /dts[:-]?x\b/i.test(all)) return 5;
  if (c.includes('truehd') || /ma|master/i.test(s.profile ?? '')) return 4;
  if (c.includes('dts') || c.includes('eac3')) return 3;
  if (c === 'ac3') return 2;
  return 1;
}

/** From what mpv is playing. */
export function featuresFromSnapshot(s: MpvLiveSnapshot): Feature[] {
  const out: Feature[] = [];
  const r = resolution(s.videoWidth, s.videoHeight);
  if (r) out.push(r);
  const hf = s.hdrFormat || '';
  const h = s.doviProfile > 0 ? hdrFeature('dovi', s.doviProfile, s.doviEl || '') : /hdr10\+/i.test(hf) ? hdrFeature('hdr10plus', 0) : hf === 'HDR10' ? hdrFeature('hdr10', 0) : hf === 'HLG' ? hdrFeature('hlg', 0) : null;
  if (h) out.push(h);
  const a = s.tracks.find((t) => t.type === 'audio' && t.selected);
  if (a) out.push(...audioFeature(a.codec || '', a.profile || '', `${a.title || ''} ${a.codecDesc || ''}`, a.channelCount ?? 0));
  const ratio = ratioOf(s.videoWidth, s.videoHeight);
  if (ratio) out.push(ratio);
  return out;
}
