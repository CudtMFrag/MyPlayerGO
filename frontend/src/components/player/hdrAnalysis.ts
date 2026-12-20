import type { AnalysisOverlays, MpvLiveSnapshot } from '../../types/app';
import { t } from '../../i18n';

/*
 * HDR 分析: the picture views (亮度伪色图 / 色域伪色图, the analysis mode) and the
 * measuring overlays mpv draws over the picture (brightest / darkest
 * markers, the brightness card, the CIE u′v′ chart, the waveform). Which
 * overlays the user likes is remembered; analysis itself starts off with
 * every film, as the picture views always have.
 */

export const NO_OVERLAYS: AnalysisOverlays = { markers: false, card: false, cie: false, scope: false };
/** What turning HDR 分析 on shows the first time. */
export const DEFAULT_OVERLAYS: AnalysisOverlays = { markers: true, card: true, cie: false, scope: false };

const KEY = 'myplayergo.hdr-analysis';
const RATE_KEY = 'myplayergo.hdr-analysis-rate';

/** 采样频率: how many times a second the overlays measure the picture (0: every frame). */
export const ANALYSIS_RATES: { value: number; readonly label: string }[] = [
  { value: 0, get label() { return t('player.hdr.everyFrame'); } },
  { value: 30, label: '30' },
  { value: 10, label: '10' },
  { value: 5, label: '5' },
  { value: 2, label: '2' },
];
export const DEFAULT_RATE = 10;

export const anyOverlay = (o?: AnalysisOverlays | null): boolean => Boolean(o && (o.markers || o.card || o.cie || o.scope));

/** The sampling rate last chosen. */
export function savedRate(): number {
  try {
    const r = Number(localStorage.getItem(RATE_KEY) ?? NaN);
    if (ANALYSIS_RATES.some((x) => x.value === r)) return r;
  } catch {
    /* no storage */
  }
  return DEFAULT_RATE;
}

export function saveRate(r: number): void {
  try {
    localStorage.setItem(RATE_KEY, String(r));
  } catch {
    /* no storage */
  }
}

/** The overlays turning HDR 分析 on brings back, at the remembered rate. */
export function savedOverlays(): AnalysisOverlays {
  const rate = savedRate();
  try {
    const o = JSON.parse(localStorage.getItem(KEY) || 'null') as Partial<AnalysisOverlays> | null;
    if (o) {
      const v = { markers: Boolean(o.markers), card: Boolean(o.card), cie: Boolean(o.cie), scope: Boolean(o.scope), rate };
      if (anyOverlay(v)) return v;
    }
  } catch {
    /* no storage */
  }
  return { ...DEFAULT_OVERLAYS, rate };
}

export function saveOverlays(o: AnalysisOverlays): void {
  if (!anyOverlay(o)) return;
  try {
    localStorage.setItem(KEY, JSON.stringify({ markers: o.markers, card: o.card, cie: o.cie, scope: o.scope }));
  } catch {
    /* no storage */
  }
  if (o.rate !== undefined) saveRate(o.rate);
}

/** HDR 分析 is on: a picture view or any overlay. */
export const analysisOn = (s: Pick<MpvLiveSnapshot, 'analysisMode' | 'analysisOverlays'>): boolean =>
  s.analysisMode !== 'off' || anyOverlay(s.analysisOverlays);

type AnalysisControls = {
  snap: Pick<MpvLiveSnapshot, 'analysisMode' | 'analysisOverlays'>;
  setAnalysis: (m: 'off') => void;
  setAnalysisOverlays: (o: AnalysisOverlays) => void;
};

/** Turns HDR 分析 on (the remembered overlays) or off (everything). */
export function setHdrAnalysis(ctl: AnalysisControls, on: boolean): void {
  if (on) {
    ctl.setAnalysisOverlays(savedOverlays());
    return;
  }
  if (ctl.snap.analysisMode !== 'off') ctl.setAnalysis('off');
  ctl.setAnalysisOverlays(NO_OVERLAYS);
}
