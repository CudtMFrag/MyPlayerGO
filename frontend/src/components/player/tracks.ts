import type { MpvTrack } from '../../types/app';
import { t, type MessageKey } from '../../i18n';

const LANG_KEY: Record<string, MessageKey> = {
  chi: 'media.langs.zh', zho: 'media.langs.zh', chs: 'media.langs.zh-Hans', cht: 'media.langs.zh-Hant', zh: 'media.langs.zh', 'zh-hans': 'media.langs.zh-Hans', 'zh-hant': 'media.langs.zh-Hant',
  eng: 'media.langs.en', en: 'media.langs.en', jpn: 'media.langs.ja', ja: 'media.langs.ja', kor: 'media.langs.ko', ko: 'media.langs.ko', fre: 'media.langs.fr', fra: 'media.langs.fr', ger: 'media.langs.de',
  deu: 'media.langs.de', spa: 'media.langs.es', rus: 'media.langs.ru', ita: 'media.langs.it', tha: 'media.langs.th', vie: 'media.langs.vi', por: 'media.langs.pt',
};

export function langName(code?: string): string {
  if (!code) return '';
  const k = LANG_KEY[code.toLowerCase()];
  return k ? t(k) : code.toUpperCase();
}

/** A title that is only a language code ("chs", "eng") reads as the language. */
function titleIsLang(tr: MpvTrack): boolean {
  return Boolean(tr.title && LANG_KEY[tr.title.trim().toLowerCase()]);
}

export function trackName(tr: MpvTrack): string {
  if (titleIsLang(tr)) return t(LANG_KEY[tr.title.trim().toLowerCase()]);
  return tr.title || langName(tr.lang) || t('media.trackN', { id: tr.id });
}

const CODEC: Record<string, string> = {
  ass: 'ASS', ssa: 'SSA', subrip: 'SRT', srt: 'SRT', webvtt: 'VTT', hdmv_pgs_subtitle: 'PGS', dvd_subtitle: 'VobSub', mov_text: 'TX3G',
  truehd: 'TrueHD', eac3: 'DD+', ac3: 'DD', dts: 'DTS', aac: 'AAC', flac: 'FLAC', opus: 'Opus', mp3: 'MP3', pcm_s16le: 'PCM', pcm_s24le: 'PCM',
};

export function codecName(codec?: string): string {
  if (!codec) return '';
  return CODEC[codec.toLowerCase()] ?? codec.toUpperCase().replace(/_/g, ' ');
}

/** 'TrueHD' + 'Dolby TrueHD + Dolby Atmos' reads 'TrueHD Atmos'; DTS uses
 * its profile name (DTS-HD MA, DTS:X). */
function audioCodecLabel(codec: string, profile?: string): string {
  if (!profile) return codec;
  if (/atmos/i.test(profile)) return `${codec} Atmos`;
  if (/^dts/i.test(codec) && /dts/i.test(profile)) return profile.replace(/^DTS-HD High Resolution Audio$/i, 'DTS-HD HRA');
  return codec;
}

function channelLayout(tr: MpvTrack): string {
  const n = tr.channelCount ?? 0;
  if (n >= 8) return '7.1';
  if (n >= 6) return '5.1';
  if (n === 2) return t('media.chStereo');
  if (n === 1) return t('media.chMono');
  return n > 0 ? t('media.chN', { n }) : '';
}

/** The details of a track, as separate parts (shown spaced, no separators). */
export function trackMeta(tr: MpvTrack): string[] {
  const parts: string[] = [];
  const lang = langName(tr.lang);
  if (tr.title && lang && lang !== trackName(tr)) parts.push(lang);
  const codec = codecName(tr.codec);
  if (codec) parts.push(audioCodecLabel(codec, tr.profile));
  if (tr.type === 'audio') {
    const ch = channelLayout(tr);
    if (ch) parts.push(ch);
    if (tr.sampleRate) parts.push(`${Math.round(tr.sampleRate / 100) / 10} kHz`);
  }
  if (tr.external) parts.push(t('media.flagExternal'));
  if (tr.forced) parts.push(t('media.flagForced'));
  if (tr.default) parts.push(t('media.flagDefault'));
  return parts;
}
