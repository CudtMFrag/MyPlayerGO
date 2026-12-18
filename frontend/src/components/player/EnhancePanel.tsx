import React, { useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { Segmented, Switch } from '../ui/Primitives';
import { PanelHead } from './PlayerPanels';
import type { PlayerController } from './usePlayer';
import { desktopBridge, errorMessage, isMyGoDesktop, onDesktopEvent } from '../../lib/bridge';
import { t, useT, type MessageKey } from '../../i18n';
import type { Anime4KMode, EnhanceCaps, EnhanceFeatureKey, EnhanceSettings, ExtensionItem, ExtensionProgress } from '../../types/app';

/*
 * 画质增强: Anime4K upscaling, SDR 转 HDR, HDR 转 SDR fine-tuning and the
 * GPU's own video processing (NVIDIA RTX). The setup is kept in
 * localStorage (every player window of this app sees it, and the storage
 * event keeps them in step) and pushed to mpv, which keeps it through new
 * files and restarts by itself (internal/mpv/enhance.go).
 */

const KEY = 'mpg-enhance';

export const DEFAULT_ENHANCE: EnhanceSettings = {
  anime4k: '',
  anime4kHq: false,
  sdrToHdr: false,
  sdrToHdrPeak: 0,
  hdrCurve: '',
  hdrContrast: 0,
  hdrHighlights: '',
  hdrSaturation: 0,
  nvidiaVsr: false,
  nvidiaHdr: false,
  intelVsr: false,
};

function load(): EnhanceSettings {
  try {
    const raw = localStorage.getItem(KEY);
    // Only NVIDIA's processing is offered: an Intel setting kept from before is dropped.
    if (raw) return { ...DEFAULT_ENHANCE, ...(JSON.parse(raw) as Partial<EnhanceSettings>), intelVsr: false };
  } catch {
    /* a broken entry: start over */
  }
  return { ...DEFAULT_ENHANCE };
}

let current: EnhanceSettings = load();
const subs = new Set<() => void>();
const notify = () => subs.forEach((f) => f());

if (typeof window !== 'undefined') {
  window.addEventListener('storage', (e) => {
    if (e.key === KEY) {
      current = load();
      notify();
    }
  });
}

function push(e: EnhanceSettings) {
  if (isMyGoDesktop()) void desktopBridge.mpvApplyEnhance(e).catch(() => {});
}

/** Changes the setup, keeps it and sends it to mpv. */
export function patchEnhance(p: Partial<EnhanceSettings>) {
  current = { ...current, ...p };
  try {
    localStorage.setItem(KEY, JSON.stringify(current));
  } catch {
    /* storage full or off: still applies for this run */
  }
  notify();
  push(current);
}

/** The setup, live. */
export function useEnhance(): EnhanceSettings {
  return useSyncExternalStore(
    (f) => {
      subs.add(f);
      return () => subs.delete(f);
    },
    () => current,
  );
}

/** Whether anything is switched on (for lighting the island button). */
export function enhanceActive(e: EnhanceSettings): boolean {
  // What a switched-off part holds doesn't count (Go drops it).
  const on = (key: EnhanceFeatureKey) => partOn(extList, key);
  return Boolean(
    (on('anime4k') && extList?.find((x) => x.id === ENHANCE_ID)?.enhance?.anime4kInstalled !== false && e.anime4k) ||
    (on('sdrToHdr') && e.sdrToHdr) ||
    (on('hdrToSdr') && (e.hdrCurve || e.hdrContrast || e.hdrHighlights || e.hdrSaturation)) ||
    (on('rtx') && (e.nvidiaVsr || e.nvidiaHdr)),
  );
}

/**
 * Hands the kept setup to mpv each time a player starts. Mount once, in the
 * player window (not the popup layer). mpv keeps it after that by itself;
 * sending it again is harmless.
 */
export function useEnhanceSync(ctl: Pick<PlayerController, 'kind' | 'snap'>) {
  const running = ctl.kind === 'mpv' && ctl.snap.running;
  const was = useRef(false);
  useEffect(() => {
    if (running && !was.current) push(current);
    was.current = running;
  }, [running]);
}

const SIM_CAPS: EnhanceCaps = {
  get gpuName() { return t('player.enhance.simGpu'); },
  gpuVendor: '',
  adapters: [],
  anime4k: true,
  nvidiaVsr: false,
  nvidiaHdr: false,
  intelVsr: false,
  get hwNote() { return t('player.enhance.needRtx'); },
  current: DEFAULT_ENHANCE,
  extensions: null,
};

let capsPromise: Promise<EnhanceCaps> | null = null;

/* ---------- 画面增强 (Settings › 扩展插件) ---------- */

/** The extension, and the download of its Anime4K part. */
const ENHANCE_ID = 'ext-enhance';
const A4K_ID = 'ext-anime4k';

/**
 * Whether a part of 画面增强 is on: the extension and the part's own switch
 * (as Go gates them). An unknown list (browser preview) shows everything.
 */
function partOn(list: ExtensionItem[] | null, key: EnhanceFeatureKey): boolean {
  if (!list) return true;
  const x = list.find((i) => i.id === ENHANCE_ID);
  return Boolean(x?.enabled && x.installed && x.enhance?.[key]);
}

/**
 * The extension list as Go last told this window (null: not known yet, or
 * the browser preview, where every section shows) and the Anime4K
 * download in flight. Go sends both as events, so a switch flipped in
 * Settings or a download started elsewhere shows here too.
 */
let extList: ExtensionItem[] | null = null;
let a4kProg: ExtensionProgress | null = null;
let a4kError = '';
const extSubs = new Set<() => void>();
let extSnap: { list: ExtensionItem[] | null; prog: ExtensionProgress | null; error: string } = { list: extList, prog: a4kProg, error: a4kError };
const extNotify = () => {
  extSnap = { list: extList, prog: a4kProg, error: a4kError };
  extSubs.forEach((f) => f());
};

function setExtList(list: ExtensionItem[] | null | undefined) {
  if (!list) return;
  extList = list;
  extNotify();
}

if (typeof window !== 'undefined' && isMyGoDesktop()) {
  onDesktopEvent<ExtensionItem[]>('myplayergo:extensions', setExtList);
  onDesktopEvent<ExtensionProgress>('myplayergo:extension-progress', (p) => {
    if (p.id !== A4K_ID) return;
    a4kProg = p.phase === 'done' || p.phase === 'error' ? null : p;
    if (p.phase === 'error') a4kError = p.error || t('player.enhance.downloadFailed');
    extNotify();
  });
}

function useExtensions() {
  return useSyncExternalStore(
    (f) => {
      extSubs.add(f);
      return () => extSubs.delete(f);
    },
    () => extSnap,
  );
}

/** Downloads Anime4K from the panel; progress arrives as events. */
function installAnime4K() {
  if (a4kProg) return;
  a4kProg = { id: A4K_ID, phase: 'download', bytes: 0, total: 0 };
  a4kError = '';
  extNotify();
  desktopBridge
    .extensionInstall(A4K_ID)
    .then((list) => setExtList(list))
    .catch((err) => {
      a4kError = errorMessage(err);
    })
    .finally(() => {
      a4kProg = null;
      extNotify();
    });
}

/** The GPU and what it can do (asked once per window). */
export function useEnhanceCaps(): EnhanceCaps | null {
  const [caps, setCaps] = useState<EnhanceCaps | null>(null);
  useEffect(() => {
    let live = true;
    if (!isMyGoDesktop()) {
      setCaps(SIM_CAPS);
      return;
    }
    capsPromise ??= desktopBridge.enhanceCaps().catch(() => {
      capsPromise = null;
      return { ...SIM_CAPS, gpuName: '', hwNote: t('player.enhance.gpuUnknown'), anime4k: false };
    });
    void capsPromise.then((c) => {
      if (extList === null) setExtList(c.extensions);
      if (live) setCaps(c);
    });
    // A page opened mid-download picks up its progress.
    void desktopBridge
      .extensionStatus(A4K_ID)
      .then((p) => {
        if (p.phase && p.phase !== 'done' && p.phase !== 'error' && !a4kProg) {
          a4kProg = p;
          extNotify();
        }
      })
      .catch(() => {});
    return () => {
      live = false;
    };
  }, []);
  return caps;
}

/* ---------- Pieces in the player cards' style ---------- */

const Group: React.FC<{ title: string; children: React.ReactNode }> = ({ title, children }) => (
  <section className="space-y-2">
    <div className="flex h-6 items-center px-0.5">
      <span className="t-xs font-semibold tracking-[0.03em] text-white/45">{title}</span>
    </div>
    {children}
  </section>
);

const Plate: React.FC<{ children: React.ReactNode }> = ({ children }) => (
  <div className="space-y-3.5 rounded-[14px] p-3.5" style={{ background: 'rgba(255,255,255,0.05)', boxShadow: 'inset 0 0 0 0.5px rgba(255,255,255,0.06)' }}>
    {children}
  </div>
);

const Hint: React.FC<{ children: React.ReactNode; tone?: 'dim' | 'warn' }> = ({ children, tone = 'dim' }) => (
  <div className="t-xs leading-[1.6]" style={{ color: tone === 'warn' ? 'rgba(255,200,120,0.85)' : 'rgba(255,255,255,0.5)' }}>
    {children}
  </div>
);

const ToggleRow: React.FC<{ label: string; hint?: string; checked: boolean; disabled?: boolean; onChange: (v: boolean) => void }> = ({ label, hint, checked, disabled, onChange }) => (
  <div className="flex items-center justify-between gap-3" style={disabled ? { opacity: 0.45, pointerEvents: 'none' } : undefined} aria-disabled={disabled || undefined}>
    <div className="min-w-0">
      <div className="t-base text-white">{label}</div>
      {hint && <div className="t-xs text-white/45">{hint}</div>}
    </div>
    <Switch darkSurface checked={checked && !disabled} onChange={onChange} ariaLabel={label} />
  </div>
);

const Choice: React.FC<{ label: string; children: React.ReactNode }> = ({ label, children }) => (
  <div className="space-y-1.5">
    <span className="t-xs text-white/65">{label}</span>
    {children}
  </div>
);

/* ---------- Choices ---------- */

type BaseMode = '' | 'a' | 'b' | 'c';

const A4K_BASE: { value: BaseMode; labelKey: MessageKey; hintKey: MessageKey }[] = [
  { value: '', labelKey: 'player.enhance.modeOff', hintKey: 'player.enhance.modeOffHint' },
  { value: 'a', labelKey: 'player.enhance.modeA', hintKey: 'player.enhance.modeAHint' },
  { value: 'b', labelKey: 'player.enhance.modeB', hintKey: 'player.enhance.modeBHint' },
  { value: 'c', labelKey: 'player.enhance.modeC', hintKey: 'player.enhance.modeCHint' },
];

/** The doubled preset of each base mode: A+A, B+B, C+A. */
const DOUBLED: Record<'a' | 'b' | 'c', Anime4KMode> = { a: 'aa', b: 'bb', c: 'ca' };

function splitMode(m: Anime4KMode): { base: BaseMode; twice: boolean } {
  switch (m) {
    case 'aa':
      return { base: 'a', twice: true };
    case 'bb':
      return { base: 'b', twice: true };
    case 'ca':
      return { base: 'c', twice: true };
    default:
      return { base: m, twice: false };
  }
}

function joinMode(base: BaseMode, twice: boolean): Anime4KMode {
  if (!base) return '';
  return twice ? DOUBLED[base] : base;
}

const PEAKS = [0, 400, 600, 1000];

const CURVES: { value: EnhanceSettings['hdrCurve']; labelKey?: MessageKey; label?: string; hintKey: MessageKey }[] = [
  { value: '', labelKey: 'player.enhance.curveFollow', hintKey: 'player.enhance.curveFollowHint' },
  { value: 'bt.2446a', label: 'BT.2446a', hintKey: 'player.enhance.curveBt2446aHint' },
  { value: 'spline', label: 'Spline', hintKey: 'player.enhance.curveSplineHint' },
  { value: 'st2094-40', labelKey: 'player.enhance.curveDynamic', hintKey: 'player.enhance.curveDynamicHint' },
];

const CONTRASTS: { value: string; labelKey: MessageKey }[] = [
  { value: '0', labelKey: 'player.enhance.contrastFollow' },
  { value: '0.3', labelKey: 'player.enhance.contrastWeak' },
  { value: '0.6', labelKey: 'player.enhance.contrastMed' },
  { value: '1', labelKey: 'player.enhance.contrastStrong' },
];

const HIGHLIGHTS: { value: EnhanceSettings['hdrHighlights']; labelKey: MessageKey; hintKey: MessageKey }[] = [
  { value: '', labelKey: 'player.enhance.hlDefault', hintKey: 'player.enhance.hlDefaultHint' },
  { value: 'keep', labelKey: 'player.enhance.hlKeep', hintKey: 'player.enhance.hlKeepHint' },
  { value: 'film', labelKey: 'player.enhance.hlFilm', hintKey: 'player.enhance.hlFilmHint' },
];

const SATURATIONS = [0, 5, 10, 20];

/** Anime4K isn't downloaded yet: one button, then its progress. */
const Anime4KDownload: React.FC<{ size: string; prog: ExtensionProgress | null; error: string }> = ({ size, prog, error }) => {
  const tr = useT();
  const pct = prog && prog.total > 0 ? Math.min(100, Math.round((prog.bytes / prog.total) * 100)) : 0;
  const label = !prog ? '' : prog.phase === 'verify' ? tr('player.enhance.phaseVerify') : prog.phase === 'extract' ? tr('player.enhance.phaseExtract') : tr('player.enhance.phaseDownloadPct', { pct });
  return (
    <div className="space-y-2.5">
      <div className="flex items-center justify-between gap-3">
        <div className="t-xs min-w-0 text-white/55">{tr('player.enhance.needShaderFirst')}</div>
        {prog ? (
          <span className="t-xs t-num shrink-0 text-white/75">{label}</span>
        ) : (
          <button
            type="button"
            onClick={installAnime4K}
            className="ease-ui shrink-0 rounded-full px-3 py-1 text-[12px] font-medium text-white hover:bg-white/20"
            style={{ background: 'rgba(255,255,255,0.12)' }}
          >
            {tr('player.enhance.downloadA4k', { size })}
          </button>
        )}
      </div>
      {prog && (
        <div className="h-1 overflow-hidden rounded-full" style={{ background: 'rgba(255,255,255,0.1)' }}>
          <div className="h-full rounded-full bg-white/70" style={{ width: `${prog.phase === 'download' ? pct : 100}%`, transition: 'width 160ms linear' }} />
        </div>
      )}
      {error && !prog && <Hint tone="warn">{error}</Hint>}
    </div>
  );
};

/* ---------- The panel ---------- */

/** 画质增强: a player card (same frame as 画面与 HDR). */
export const EnhancePanel: React.FC<{ ctl: Pick<PlayerController, 'snap'>; maxH: number }> = ({ ctl, maxH }) => {
  const tr = useT();
  const e = useEnhance();
  const caps = useEnhanceCaps();
  const s = ctl.snap;
  const hdrOut = Boolean(s.targetHdr);
  const hdrFilm = /pq|hlg/i.test(s.transfer || '') || (s.doviProfile ?? 0) > 0;
  const known = Boolean(s.running && s.transfer);
  const { base, twice } = splitMode(e.anime4k);
  const hwNote = caps?.hwNote || tr('player.enhance.needRtx');
  // The parts switched off in Settings (or all of 画面增强) hide their
  // section (Go drops their fields too); unknown list (browser preview)
  // shows everything.
  const ext = useExtensions();
  const shown = (key: EnhanceFeatureKey) => partOn(ext.list, key);
  const enh = ext.list?.find((x) => x.id === ENHANCE_ID);
  const a4kInstalled = ext.list ? Boolean(enh?.enhance?.anime4kInstalled) : caps ? caps.anime4k : true;

  const setA4k = (b: BaseMode, t: boolean) => patchEnhance({ anime4k: joinMode(b, t), anime4kHq: b ? e.anime4kHq : false });
  const a4kCur = A4K_BASE.find((m) => m.value === base);
  const curveCur = CURVES.find((c) => c.value === e.hdrCurve);
  const hlCur = HIGHLIGHTS.find((h) => h.value === e.hdrHighlights);

  return (
    <div className="flex flex-col" style={{ maxHeight: maxH }}>
      <PanelHead title={tr('player.cards.enhance')} />
      <div className="scroll-area min-h-0 flex-1 space-y-4 px-3 pb-3" style={{ scrollbarGutter: 'auto' }}>
        {!(['anime4k', 'sdrToHdr', 'hdrToSdr', 'rtx'] as EnhanceFeatureKey[]).some(shown) && (
          <Plate>
            <Hint>{enh && !enh.enabled ? tr('player.enhance.disabledHint') : tr('player.enhance.allPartsOffHint')}</Hint>
          </Plate>
        )}
        {shown('anime4k') && (
          <Group title={tr('player.enhance.groupA4k')}>
            <Plate>
              {!a4kInstalled ? (
                <Anime4KDownload size="0.8 MB" prog={ext.prog} error={ext.error} />
              ) : (
                <>
                  <Segmented<BaseMode> darkSurface stretch size="sm" value={base} onChange={(b) => setA4k(b, twice)} options={A4K_BASE.map((m) => ({ value: m.value, label: tr(m.labelKey) }))} />
                  <Hint>{a4kCur ? tr(a4kCur.hintKey) : ''}</Hint>
                  {base && (
                    <>
                      <ToggleRow label={tr('player.enhance.twiceRestore')} hint={base === 'c' ? tr('player.enhance.twiceRestoreCHint') : tr('player.enhance.twiceRestoreHint')} checked={twice} onChange={(tw) => setA4k(base, tw)} />
                      <Choice label={tr('player.enhance.qualityTier')}>
                        <Segmented<'fast' | 'hq'>
                          darkSurface
                          stretch
                          size="sm"
                          value={e.anime4kHq ? 'hq' : 'fast'}
                          onChange={(v) => patchEnhance({ anime4kHq: v === 'hq' })}
                          options={[
                            { value: 'fast', label: tr('player.enhance.tierFast') },
                            { value: 'hq', label: tr('player.enhance.tierHq') },
                          ]}
                        />
                      </Choice>
                      <Hint>{e.anime4kHq ? tr('player.enhance.tierHqHint') : tr('player.enhance.tierFastHint')}</Hint>
                    </>
                  )}
                </>
              )}
            </Plate>
          </Group>
        )}

        {shown('sdrToHdr') && (
          <Group title={tr('player.enhance.groupSdr2Hdr')}>
            <Plate>
              <ToggleRow
                label={tr('player.enhance.sdrExpand')}
                hint={tr('player.enhance.sdrExpandHint')}
                checked={e.sdrToHdr}
                onChange={(on) => patchEnhance({ sdrToHdr: on, ...(on ? { nvidiaHdr: false } : {}) })}
              />
              {e.sdrToHdr && (
                <Choice label={tr('player.enhance.peakCap')}>
                  <Segmented<string>
                    darkSurface
                    stretch
                    size="sm"
                    value={String(e.sdrToHdrPeak)}
                    onChange={(v) => patchEnhance({ sdrToHdrPeak: Number(v) })}
                    options={PEAKS.map((p) => ({ value: String(p), label: p === 0 ? tr('player.enhance.followDisplay') : `${p} nits` }))}
                  />
                </Choice>
              )}
              {known && !hdrOut && <Hint tone="warn">{tr('player.enhance.sdrOutWarn')}</Hint>}
              {known && hdrOut && hdrFilm && <Hint>{tr('player.enhance.alreadyHdrHint')}</Hint>}
            </Plate>
          </Group>
        )}

        {shown('hdrToSdr') && (
          <Group title={tr('player.enhance.groupHdr2Sdr')}>
            <Plate>
              {known && hdrOut ? (
                <Hint>{tr('player.enhance.hdrOutNote')}</Hint>
              ) : (
                <>
                  <Choice label={tr('player.enhance.curveLabel')}>
                    <Segmented<EnhanceSettings['hdrCurve']> darkSurface stretch size="sm" value={e.hdrCurve} onChange={(hdrCurve) => patchEnhance({ hdrCurve })} options={CURVES.map((c) => ({ value: c.value, label: c.labelKey ? tr(c.labelKey) : c.label! }))} />
                    <Hint>{curveCur ? tr(curveCur.hintKey) : ''}</Hint>
                  </Choice>
                  <Choice label={tr('player.enhance.hlDetailLabel')}>
                    <Segmented<string> darkSurface stretch size="sm" value={String(e.hdrContrast)} onChange={(v) => patchEnhance({ hdrContrast: Number(v) })} options={CONTRASTS.map((c) => ({ value: c.value, label: tr(c.labelKey) }))} />
                    <Hint>{e.hdrContrast > 0 ? tr('player.enhance.hlDetailActiveHint') : tr('player.enhance.hlDetailFollowHint')}</Hint>
                  </Choice>
                  <Choice label={tr('player.enhance.hlColorLabel')}>
                    <Segmented<EnhanceSettings['hdrHighlights']> darkSurface stretch size="sm" value={e.hdrHighlights} onChange={(hdrHighlights) => patchEnhance({ hdrHighlights })} options={HIGHLIGHTS.map((h) => ({ value: h.value, label: tr(h.labelKey) }))} />
                    <Hint>{hlCur ? tr(hlCur.hintKey) : ''}</Hint>
                  </Choice>
                  <Choice label={tr('player.enhance.saturationLabel')}>
                    <Segmented<string>
                      darkSurface
                      stretch
                      size="sm"
                      value={String(e.hdrSaturation)}
                      onChange={(v) => patchEnhance({ hdrSaturation: Number(v) })}
                      options={SATURATIONS.map((v) => ({ value: String(v), label: v === 0 ? tr('player.enhance.satOriginal') : `+${v}` }))}
                    />
                  </Choice>
                  {known && !hdrFilm && <Hint>{tr('player.enhance.notHdrHint')}</Hint>}
                </>
              )}
            </Plate>
          </Group>
        )}

        {shown('rtx') && (
          <Group title={tr('player.enhance.groupRtx')}>
            <Plate>
              <ToggleRow
                label={tr('player.enhance.rtxVsr')}
                hint={caps?.nvidiaVsr ? tr('player.enhance.rtxVsrHint') : hwNote}
                checked={e.nvidiaVsr}
                disabled={!caps?.nvidiaVsr}
                onChange={(nvidiaVsr) => patchEnhance({ nvidiaVsr })}
              />
              <ToggleRow
                label="RTX HDR"
                hint={caps?.nvidiaHdr ? (known && !hdrOut ? tr('player.enhance.rtxHdrNeedOut') : tr('player.enhance.rtxHdrHint')) : hwNote}
                checked={e.nvidiaHdr}
                disabled={!caps?.nvidiaHdr}
                onChange={(on) => patchEnhance({ nvidiaHdr: on, ...(on ? { sdrToHdr: false } : {}) })}
              />
              {caps?.gpuName && <Hint>{tr('player.enhance.gpuLabel', { name: caps.gpuName })}</Hint>}
            </Plate>
          </Group>
        )}
      </div>
    </div>
  );
};
