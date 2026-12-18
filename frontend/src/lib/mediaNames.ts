/**
 * Full, standard names for media formats, for media information panels.
 * The short forms (DV P5, DD+, 4K) stay on chips and badges; anything
 * presented as information uses these.
 */
import { t } from '../i18n';
import type { MpvTrack } from '../types/app';
import { langName, trackName } from '../components/player/tracks';

const CONTAINERS: Record<string, string> = {
  mkv: 'Matroska (MKV)',
  matroska: 'Matroska (MKV)',
  'matroska,webm': 'Matroska (MKV)',
  webm: 'WebM',
  mp4: 'MPEG-4 Part 14 (MP4)',
  'mov,mp4,m4a,3gp,3g2,mj2': 'MPEG-4 Part 14 (MP4)',
  mov: 'QuickTime (MOV)',
  mpegts: 'MPEG-2 Transport Stream (TS)',
  m2ts: 'BDAV MPEG-2 Transport Stream (M2TS)',
  mpeg: 'MPEG-2 Program Stream',
  avi: 'Audio Video Interleave (AVI)',
  flv: 'Flash Video (FLV)',
  asf: 'Advanced Systems Format (WMV)',
};

export function containerFull(format: string): string {
  if (!format) return t('common.unknown');
  if (format.toLowerCase() === 'iso') return t('media.isoContainer');
  return CONTAINERS[format.toLowerCase()] ?? format;
}

const VIDEO_CODECS: Record<string, string> = {
  hevc: 'HEVC (H.265)',
  h265: 'HEVC (H.265)',
  h264: 'AVC (H.264)',
  avc: 'AVC (H.264)',
  av1: 'AV1',
  vp9: 'VP9',
  vp8: 'VP8',
  mpeg2video: 'MPEG-2 Video',
  mpeg4: 'MPEG-4 Part 2',
  vc1: 'VC-1',
  vvc: 'VVC (H.266)',
  prores: 'Apple ProRes',
};

export function videoCodecFull(codec: string, profile?: string): string {
  const base = VIDEO_CODECS[(codec || '').toLowerCase().replace(/\s*\(.*\)$/, '')] ?? (codec || t('common.unknown')).toUpperCase();
  return profile ? `${base}  ${profile}` : base;
}

/** Dolby Vision profiles, with what the base layer is compatible with. */
function doviFull(profile: number, level: number | undefined, transfer: string, hdrFormat = ''): string {
  const lv = level ? t('media.doviLevel', { level }) : '';
  switch (profile) {
    case 4:
      return t('media.dvP4', { lv });
    case 5:
      return t('media.dvP5', { lv });
    case 7:
      if (/\bFEL\b/i.test(hdrFormat)) return t('media.dvP7Fel', { lv });
      if (/\bMEL\b/i.test(hdrFormat)) return t('media.dvP7Mel', { lv });
      return t('media.dvP7', { lv });
    case 8: {
      const tr = transfer.toLowerCase();
      if (tr.includes('hlg')) return t('media.dvP84', { lv });
      if (tr.includes('pq') || tr === '') return t('media.dvP81', { lv });
      return t('media.dvP82', { lv });
    }
    case 9:
      return t('media.dvP9', { lv });
    case 10:
      return t('media.dvP10', { lv });
    default:
      return `Dolby Vision Profile ${profile}${lv}`;
  }
}

/** The dynamic range in full: "HDR10（SMPTE ST 2084 PQ）", Dolby Vision with its profile. */
export function dynamicRangeFull(hdrFormat: string, doviProfile: number, transfer: string, doviLevel?: number): string {
  if (doviProfile > 0) return doviFull(doviProfile, doviLevel, transfer, hdrFormat);
  const tr = transfer.toLowerCase();
  if (/hdr10\+/i.test(hdrFormat)) return t('media.hdr10plusFull');
  if (tr.includes('pq') || hdrFormat === 'HDR10') return t('media.hdr10Full');
  if (tr.includes('hlg') || hdrFormat === 'HLG') return t('media.hlgFull');
  if (!hdrFormat && !transfer) return t('common.unknown');
  return t('media.sdrFull');
}

const PRIMARIES: Record<string, string> = {
  'BT.2020': 'BT.2020',
  BT2020: 'BT.2020',
  'BT.709': 'BT.709',
  BT709: 'BT.709',
  'DCI-P3': 'DCI-P3',
  'DISPLAY-P3': 'Display P3',
  'BT.601-525': 'BT.601 (NTSC)',
  'BT.601-625': 'BT.601 (PAL)',
  BT601: 'BT.601',
};

const TRANSFERS: Record<string, string> = {
  'BT.1886': 'BT.1886',
  SRGB: 'sRGB',
  'GAMMA2.2': 'Gamma 2.2',
  'GAMMA2.4': 'Gamma 2.4',
};

const MATRICES: Record<string, string> = {
  'BT.709': 'BT.709',
  'BT.601': 'BT.601',
  'DOLBYVISION': 'Dolby Vision (ICtCp)',
  ICTCP: 'ICtCp',
  RGB: 'RGB',
};

export function primariesFull(p: string): string {
  return PRIMARIES[p.toUpperCase()] ?? p;
}
export function transferFull(tr: string): string {
  const u = tr.toUpperCase();
  if (u === 'PQ') return t('media.transferPq');
  if (u === 'HLG') return t('media.transferHlg');
  if (u === 'LINEAR') return t('media.transferLinear');
  return TRANSFERS[u] ?? tr;
}
export function matrixFull(m: string): string {
  const u = m.toUpperCase();
  if (u === 'BT.2020-NCL') return t('media.matrixBt2020Ncl');
  if (u === 'BT.2020-CL') return t('media.matrixBt2020Cl');
  return MATRICES[u] ?? m;
}
export function rangeFull(r: string): string {
  if (/limited|tv/i.test(r)) return t('media.rangeLimited');
  if (/full|pc/i.test(r)) return t('media.rangeFull');
  return r;
}

export function bitDepthOf(pix: string): string {
  if (/p010|10le|10be|p10\b|yuv420p10|yuv422p10|yuv444p10/i.test(pix)) return '10 bit';
  if (/12le|12be|p12/i.test(pix)) return '12 bit';
  if (pix) return '8 bit';
  return '';
}

const AUDIO_CODECS: Record<string, string> = {
  truehd: 'Dolby TrueHD',
  mlp: 'Dolby TrueHD',
  eac3: 'Dolby Digital Plus (E-AC-3)',
  ac3: 'Dolby Digital (AC-3)',
  dts: 'DTS',
  aac: 'AAC',
  flac: 'FLAC',
  opus: 'Opus',
  vorbis: 'Vorbis',
  mp3: 'MPEG-1 Layer III (MP3)',
  mp2: 'MPEG-1 Layer II (MP2)',
  alac: 'Apple Lossless (ALAC)',
  pcm_s16le: 'LPCM 16 bit',
  pcm_s24le: 'LPCM 24 bit',
};

/** "Dolby Digital Plus (E-AC-3) + Dolby Atmos"; DTS by its profile (DTS-HD Master Audio, DTS:X). */
export function audioCodecFull(codec: string, profile?: string): string {
  const c = (codec || '').toLowerCase();
  if (c === 'dts' && profile) {
    if (/x/i.test(profile) && /dts:?x/i.test(profile)) return 'DTS:X';
    if (/ma|master/i.test(profile)) return 'DTS-HD Master Audio';
    if (/hra|high resolution/i.test(profile)) return 'DTS-HD High Resolution Audio';
    if (/express/i.test(profile)) return 'DTS Express';
    if (/es/i.test(profile)) return 'DTS-ES';
    return profile;
  }
  if (c === 'aac' && profile) {
    if (/he-aacv2/i.test(profile)) return 'HE-AAC v2';
    if (/he/i.test(profile)) return 'HE-AAC';
    if (/lc/i.test(profile)) return 'AAC-LC';
  }
  const base = c === 'pcm_bluray' ? t('media.audioPcmBluray') : c === 'pcm_dvd' ? t('media.audioPcmDvd') : (AUDIO_CODECS[c] ?? (codec || t('common.unknown')).toUpperCase());
  if (profile && /atmos/i.test(profile)) return `${base} + Dolby Atmos`;
  return base;
}

export function channelsFull(tr: MpvTrack): string {
  const n = tr.channelCount ?? 0;
  if (n >= 8) return t('media.ch71');
  if (n === 7) return t('media.ch61');
  if (n === 6) return t('media.ch51');
  if (n === 2) return t('media.chStereo');
  if (n === 1) return t('media.chMono');
  return n > 0 ? t('media.chN', { n }) : '';
}

const SUB_CODECS: Record<string, string> = {
  ass: 'Advanced SubStation Alpha (ASS)',
  ssa: 'SubStation Alpha (SSA)',
  subrip: 'SubRip (SRT)',
  srt: 'SubRip (SRT)',
  webvtt: 'WebVTT',
  mov_text: 'MPEG-4 Timed Text (TX3G)',
};

export function subCodecFull(codec: string): string {
  const c = (codec || '').toLowerCase();
  if (c === 'hdmv_pgs_subtitle') return t('media.subPgs');
  if (c === 'dvd_subtitle') return t('media.subVobsub');
  if (c === 'dvb_subtitle') return t('media.subDvb');
  if (c === 'hdmv_text_subtitle') return t('media.subBlurayText');
  return SUB_CODECS[c] ?? (codec || t('common.unknown')).toUpperCase();
}

/** A track's information, every part in full. */
export function trackFullParts(tr: MpvTrack): string[] {
  const parts: string[] = [];
  const lang = langName(tr.lang);
  if (lang && lang !== trackName(tr)) parts.push(lang);
  if (tr.type === 'audio') {
    parts.push(audioCodecFull(tr.codec, tr.profile));
    const ch = channelsFull(tr);
    if (ch) parts.push(ch);
    if (tr.sampleRate) parts.push(`${Math.round(tr.sampleRate / 100) / 10} kHz`);
  } else if (tr.type === 'sub') {
    parts.push(subCodecFull(tr.codec));
  }
  if (tr.external) parts.push(t('media.flagExternal'));
  if (tr.forced) parts.push(t('media.flagForced'));
  if (tr.default) parts.push(t('media.flagDefault'));
  return parts;
}
