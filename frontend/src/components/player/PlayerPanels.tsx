import React, { useEffect, useRef, useState } from 'react';
import { Badge, IconButton, Segmented, Slider, Switch } from '../ui/Primitives';
import { Glyph, Icon, type IconName } from '../icons/Icon';
import { fmtNetSpeed, fmtTime } from './Scrubber';
import { useTicker, type PlayerController } from './usePlayer';
import { trackMeta, trackName } from './tracks';
import { setStatsOpen, useStatsOpen } from './popupLayer';
import { ANALYSIS_RATES, analysisOn, anyOverlay, NO_OVERLAYS, saveRate, savedRate, setHdrAnalysis } from './hdrAnalysis';
import { ExtDownload, extState, HDR_ID, presetName, useExtensions, useHdrPresets } from './playerExt';
import { desktopBridge, isMacOS, type FileRates } from '../../lib/bridge';
import { fmtBits } from './StatsOverlay';
import { interpolatedFps, sourceFps } from './frameRates';
import { Select } from '../ui/Select';
import { dynamicRangeFull, primariesFull, trackFullParts, transferFull, videoCodecFull } from '../../lib/mediaNames';
import type { AnalysisMode, AnalysisOverlays, AssOverrideScope, GamutMappingMode, HdrPreset, ToneMode } from '../../types/app';
import { LIFT_DYNAMIC, curvePoints, modeLift, pq, type ToneSetup } from './toneCurve';
import { t, useLocale, useT, type MessageKey } from '../../i18n';

/*
 * The player's menus, each its own popup out of its own button: picture,
 * aspect, chapters, media information, and the second level of the
 * subtitle and audio cards (style, output).
 */

export const PanelHead: React.FC<{ title: string; onBack?: () => void; children?: React.ReactNode }> = ({ title, onBack, children }) => {
  const tr = useT();
  return (
    <div className="flex h-12 shrink-0 items-center gap-1 pr-2" style={{ paddingLeft: onBack ? 6 : 16 }}>
      {onBack && <IconButton glyph="chevron-left" label={tr('common.back')} size="xs" onClick={onBack} />}
      <span className="t-base min-w-0 flex-1 truncate font-semibold text-white">{title}</span>
      {children}
    </div>
  );
};

const Group: React.FC<{ title?: string; action?: React.ReactNode; children: React.ReactNode }> = ({ title, action, children }) => (
  <section className="space-y-2">
    {(title || action) && (
      <div className="flex h-6 items-center justify-between px-0.5">
        <span className="t-xs font-semibold tracking-[0.03em] text-white/45">{title}</span>
        {action}
      </div>
    )}
    {children}
  </section>
);

const Plate: React.FC<{ children: React.ReactNode; className?: string }> = ({ children, className = '' }) => (
  <div className={`space-y-3.5 rounded-[14px] p-3.5 ${className}`} style={{ background: 'rgba(255,255,255,0.05)', boxShadow: 'inset 0 0 0 0.5px rgba(255,255,255,0.06)' }}>
    {children}
  </div>
);

const Field: React.FC<{ label: string; value: string; children: React.ReactNode }> = ({ label, value, children }) => (
  <div className="space-y-1">
    <div className="flex items-center justify-between">
      <span className="t-xs text-white/65">{label}</span>
      <span className="t-xs t-num text-white/85">{value}</span>
    </div>
    {children}
  </div>
);

export const ToggleRow: React.FC<{ label: string; hint?: string; checked: boolean; onChange: (v: boolean) => void }> = ({ label, hint, checked, onChange }) => (
  <div className="flex items-center justify-between gap-3">
    <div className="min-w-0">
      <div className="t-base text-white">{label}</div>
      {hint && <div className="t-xs text-white/45">{hint}</div>}
    </div>
    <Switch darkSurface checked={checked} onChange={onChange} ariaLabel={label} />
  </div>
);

/** A choice row: a radio dot, a title and its details. */
export const ChoiceRow: React.FC<{ on: boolean; title: string; meta?: string[]; onClick: () => void }> = ({ on, title, meta, onClick }) => (
  <button type="button" className="card-row" data-on={on} onClick={onClick}>
    <span className="min-w-0 flex-1">
      <span className="t-base block truncate font-medium text-white">{title}</span>
      {meta && meta.length > 0 && (
        <span className="meta-parts t-xs mt-px text-white/45">
          {meta.map((m) => (
            <span key={m}>{m}</span>
          ))}
        </span>
      )}
    </span>
    <span className="flex h-5 w-5 shrink-0 items-center justify-center" style={{ color: 'var(--accent-ink, #fff)' }}>
      {on && <Glyph name="check" size={14} strokeWidth={2.4} />}
    </span>
  </button>
);

const TEXT_COLORS = ['#FFFFFF', '#BEBEBE', '#F2E6C9', '#FFE27A', '#BFE6FF'];
const OUTLINE_COLORS = ['#000000', '#2A2A2E', '#3B2A14', '#0E2236'];

/** A row of colour dots plus a custom colour. */
const Swatches: React.FC<{ value: string; colors: string[]; onChange: (c: string) => void; label: string }> = ({ value, colors, onChange, label }) => {
  const tr = useT();
  const v = (value || '').toUpperCase();
  const custom = !colors.includes(v);
  return (
    <div className="flex items-center gap-2.5 px-1" role="radiogroup" aria-label={label}>
      {colors.map((c) => (
        <button
          key={c}
          type="button"
          role="radio"
          aria-checked={v === c}
          aria-label={c}
          onClick={() => onChange(c)}
          className="ease-ui h-6 w-6 rounded-full"
          style={{ background: c, boxShadow: v === c ? '0 0 0 2px #18191d, 0 0 0 3.5px var(--accent)' : 'inset 0 0 0 1px rgba(255,255,255,0.18)' }}
        />
      ))}
      <label
        className="ease-ui relative flex h-6 w-6 cursor-pointer items-center justify-center overflow-hidden rounded-full"
        data-tip={tr('accent.customColor')}
        style={{
          background: custom ? v : 'conic-gradient(#ff6b6b, #ffd93d, #6bff95, #6bc8ff, #c56bff, #ff6b6b)',
          boxShadow: custom ? '0 0 0 2px #18191d, 0 0 0 3.5px var(--accent)' : 'inset 0 0 0 1px rgba(255,255,255,0.18)',
        }}
      >
        <input
          type="color"
          value={/^#[0-9a-f]{6}$/i.test(v) ? v.toLowerCase() : '#ffffff'}
          onChange={(e) => onChange(e.target.value.toUpperCase())}
          className="absolute inset-0 cursor-pointer opacity-0"
          aria-label={tr('player.subStyle.customAria', { label })}
        />
      </label>
    </div>
  );
};

/* ---------- Subtitles: style and the second subtitle ---------- */

/** The text subtitles' font, in the app's own dropdown (each name drawn
 * in its own font): the fonts of this PC and of the user's font folders. */
const FontPicker: React.FC<{ value: string; onChange: (family: string) => void }> = ({ value, onChange }) => {
  const tr = useT();
  const locale = useLocale();
  const [fonts, setFonts] = useState<{ family: string; label: string }[]>([]);
  useEffect(() => {
    if (desktopBridge.isDesktop()) void desktopBridge.subtitleFonts().then(setFonts).catch(() => setFonts([]));
    else
      setFonts([
        { family: 'Microsoft YaHei', label: tr('player.subStyle.simFonts.yahei') },
        { family: 'SimHei', label: tr('player.subStyle.simFonts.simhei') },
        { family: 'KaiTi', label: tr('player.subStyle.simFonts.kaiti') },
        { family: 'Segoe UI', label: 'Segoe UI' },
      ]);
  }, [locale, tr]);
  const options = [{ value: '__default', label: tr('common.default') }, ...fonts.map((f) => ({ value: f.family, label: f.label, font: f.family }))];
  if (value && !fonts.some((f) => f.family === value)) options.push({ value, label: value, font: value });
  return (
    <div className="flex items-center justify-between gap-3">
      <span className="t-xs text-white/65">{tr('player.subStyle.font')}</span>
      <Select ariaLabel={tr('player.subStyle.fontAria')} width={240} value={value || '__default'} onChange={(v) => onChange(v === '__default' ? '' : v)} options={options} />
    </div>
  );
};

export const SubtitleStylePanel: React.FC<{ ctl: PlayerController; onBack: () => void; maxH: number }> = ({ ctl, onBack, maxH }) => {
  const tr = useT();
  const subs = ctl.snap.tracks.filter((t) => t.type === 'sub');
  const s = ctl.subStyle;
  const second = subs.filter((t) => t.id !== ctl.snap.subId);
  // Stretch reaches ASS and subtitle files; text tracks inside the film are
  // drawn by mpv's own style, which has no stretch.
  const cur = subs.find((t) => t.id === ctl.snap.subId);
  const stretchNote =
    cur && !ctl.snap.subStretchable && (s.scaleX !== 100 || s.scaleY !== 100)
      ? cur.image
        ? tr('player.subStyle.stretchPgs')
        : cur.codec === 'ass' || cur.codec === 'ssa'
          ? tr('player.subStyle.stretchAss')
          : s.background
            ? tr('player.subStyle.stretchBg')
            : ''
      : '';
  return (
    <div className="flex flex-col" style={{ maxHeight: maxH }}>
      <PanelHead title={tr('player.subStyle.title')} onBack={onBack}>
        <button type="button" onClick={ctl.resetSub} className="ease-ui rounded-full px-2.5 py-1 text-[12px] font-medium text-white/75 hover:bg-white/10 hover:text-white">
          {tr('common.restoreDefault')}
        </button>
      </PanelHead>
      <div className="scroll-area min-h-0 flex-1 space-y-4 px-3 pb-3" style={{ scrollbarGutter: 'auto' }}>
        <Group title={tr('player.subStyle.groupText')}>
          <Plate>
            <FontPicker value={s.fontFamily ?? ''} onChange={(fontFamily) => ctl.patchSub({ fontFamily })} />
            <Field label={tr('player.subStyle.fontSize')} value={String(s.fontSize)}>
              <Slider ariaLabel={tr('player.subStyle.fontSize')} min={24} max={72} value={s.fontSize} onChange={(fontSize) => ctl.patchSub({ fontSize })} className="w-full" />
            </Field>
            <div className="space-y-3 pt-1">
              <span className="t-xs block text-white/65">{tr('player.subStyle.color')}</span>
              <Swatches label={tr('player.subStyle.textColor')} value={s.textColor} colors={TEXT_COLORS} onChange={(textColor) => ctl.patchSub({ textColor })} />
            </div>
            <div className="grid grid-cols-2 gap-x-4">
              <ToggleRow label={tr('player.subStyle.bold')} checked={s.bold} onChange={(bold) => ctl.patchSub({ bold })} />
              <ToggleRow label={tr('player.subStyle.italic')} checked={s.italic} onChange={(italic) => ctl.patchSub({ italic })} />
            </div>
          </Plate>
          <Plate>
            <ToggleRow label={tr('player.subStyle.background')} checked={Boolean(s.background)} onChange={(background) => ctl.patchSub({ background })} />
            {s.background && (
              <Field label={tr('player.subStyle.opacity')} value={`${s.backgroundOpacity || 60}%`}>
                <Slider ariaLabel={tr('player.subStyle.bgOpacityAria')} min={20} max={100} step={5} value={s.backgroundOpacity || 60} onChange={(backgroundOpacity) => ctl.patchSub({ backgroundOpacity })} className="w-full" />
              </Field>
            )}
          </Plate>
          {!s.background && <Plate>
            <ToggleRow label={tr('player.subStyle.outline')} checked={s.outline} onChange={(outline) => ctl.patchSub({ outline })} />
            {s.outline && (
              <>
                <Field label={tr('player.subStyle.thickness')} value={s.outlineWidth.toFixed(1)}>
                  <Slider ariaLabel={tr('player.subStyle.outlineWidthAria')} min={0.5} max={5} step={0.1} value={s.outlineWidth} onChange={(outlineWidth) => ctl.patchSub({ outlineWidth })} className="w-full" />
                </Field>
                <div className="space-y-3 pt-1">
                  <span className="t-xs block text-white/65">{tr('player.subStyle.outlineColor')}</span>
                  <Swatches label={tr('player.subStyle.outlineColor')} value={s.outlineColor} colors={OUTLINE_COLORS} onChange={(outlineColor) => ctl.patchSub({ outlineColor })} />
                </div>
              </>
            )}
            <ToggleRow label={tr('player.subStyle.shadow')} checked={s.shadow} onChange={(shadow) => ctl.patchSub({ shadow })} />
            {s.shadow && (
              <Field label={tr('player.subStyle.distance')} value={s.shadowOffset.toFixed(1)}>
                <Slider ariaLabel={tr('player.subStyle.shadowOffsetAria')} min={0.5} max={4} step={0.1} value={s.shadowOffset} onChange={(shadowOffset) => ctl.patchSub({ shadowOffset })} className="w-full" />
              </Field>
            )}
          </Plate>}
          <Plate>
            <Field label={tr('player.subStyle.scaleX')} value={`${s.scaleX}%`}>
              <Slider ariaLabel={tr('player.subStyle.scaleX')} min={70} max={130} value={s.scaleX} onChange={(scaleX) => ctl.patchSub({ scaleX })} className="w-full" />
            </Field>
            <Field label={tr('player.subStyle.scaleY')} value={`${s.scaleY}%`}>
              <Slider ariaLabel={tr('player.subStyle.scaleY')} min={70} max={130} value={s.scaleY} onChange={(scaleY) => ctl.patchSub({ scaleY })} className="w-full" />
            </Field>
            {stretchNote && <div className="t-xs -mt-1 text-white/45">{stretchNote}</div>}
            <Field label={tr('player.subStyle.position')} value={`${s.verticalPos}%`}>
              <Slider ariaLabel={tr('player.subStyle.positionAria')} min={60} max={100} value={s.verticalPos} onChange={(verticalPos) => ctl.patchSub({ verticalPos })} className="w-full" />
            </Field>
            <ToggleRow label={tr('player.subStyle.dialogueOnly')} hint={tr('player.subStyle.dialogueOnlyHint')} checked={s.posDialogueOnly !== false} onChange={(posDialogueOnly) => ctl.patchSub({ posDialogueOnly })} />
          </Plate>
        </Group>
        <Group title={tr('player.subStyle.groupAll')}>
          <Plate>
            <Field label={tr('player.subStyle.globalScale')} value={`${s.globalScale}%`}>
              <Slider ariaLabel={tr('player.subStyle.globalScale')} min={50} max={200} step={5} value={s.globalScale} onChange={(globalScale) => ctl.patchSub({ globalScale })} className="w-full" />
            </Field>
            <ToggleRow label={tr('player.subStyle.hdrPeakLimit')} hint={tr('player.subStyle.hdrPeakLimitHint')} checked={s.sdrPeak !== false} onChange={(sdrPeak) => ctl.patchSub({ sdrPeak })} />
            {s.sdrPeak !== false && (
              <Field label={tr('player.subStyle.subBrightness')} value={`${s.sdrPeakLevel || 100}%`}>
                <Slider ariaLabel={tr('player.subStyle.hdrSubBrightnessAria')} min={1} max={100} step={1} value={s.sdrPeakLevel || 100} onChange={(sdrPeakLevel) => ctl.patchSub({ sdrPeakLevel })} className="w-full" />
              </Field>
            )}
            <div className="space-y-1.5">
              <span className="t-xs text-white/65">{tr('player.subStyle.assLabel')}</span>
              <Segmented<AssOverrideScope>
                darkSurface
                stretch
                size="sm"
                value={s.assOverrideScope === 'text-only' ? 'text-only' : 'force-all'}
                onChange={(assOverrideScope) => ctl.patchSub({ assOverrideScope })}
                options={[
                  { value: 'text-only', label: tr('player.subStyle.assTextOnly') },
                  { value: 'force-all', label: tr('player.subStyle.assForceAll') },
                ]}
              />
            </div>
          </Plate>
        </Group>        {subs.length > 1 && (
          <Group title={tr('player.subStyle.groupSecondary')}>
            <div className="space-y-0.5">
              <ChoiceRow on={ctl.snap.secondarySubId <= 0} title={tr('player.subStyle.secondaryOff')} onClick={() => ctl.setTrack('sub2', 0)} />
              {second.map((t) => (
                <ChoiceRow key={t.id} on={ctl.snap.secondarySubId === t.id} title={trackName(t)} meta={trackMeta(t)} onClick={() => ctl.setTrack('sub2', t.id)} />
              ))}
            </div>
            {ctl.snap.secondarySubId > 0 && (
              <div className="flex items-center justify-between gap-3 px-1 pt-1">
                <span className="t-xs text-white/65">{tr('player.subStyle.position')}</span>
                <Segmented<'top' | 'bottom'>
                  darkSurface
                  size="sm"
                  value={s.secondaryPos}
                  onChange={(secondaryPos) => ctl.patchSub({ secondaryPos })}
                  options={[
                    { value: 'top', label: tr('player.subStyle.secondaryTop') },
                    { value: 'bottom', label: tr('player.subStyle.secondaryBottom') },
                  ]}
                />
              </div>
            )}
          </Group>
        )}
        {ctl.snap.matchedFonts.length > 0 && (
          <Group title={tr('player.subStyle.groupFonts')}>
            <Plate className="!space-y-2">
              {ctl.snap.matchedFonts.map((f) => (
                <div key={f.name} className="flex items-center justify-between gap-2">
                  <span className="t-xs truncate text-white/80">{f.name}</span>
                  <Badge tone={f.matched ? 'ok' : 'warn'}>{f.matched ? tr('player.subStyle.fontLoaded') : tr('player.subStyle.fontMissing')}</Badge>
                </div>
              ))}
            </Plate>
          </Group>
        )}
      </div>
    </div>
  );
};

/* ---------- Audio: output ---------- */

export const AudioOutputPanel: React.FC<{ ctl: PlayerController; onBack: () => void; maxH: number }> = ({ ctl, onBack, maxH }) => {
  const tr = useT();
  const devices = ctl.snap.audioDevices.length ? ctl.snap.audioDevices : [{ name: 'auto', description: tr('player.audioOut.systemDefault') }];
  const s = ctl.snap;
  const set = (device: string, pass: boolean, delay: number) => ctl.setAudioOptions(device || 'auto', pass, delay);
  return (
    <div className="flex flex-col" style={{ maxHeight: maxH }}>
      <PanelHead title={tr('player.audioOut.title')} onBack={onBack} />
      <div className="scroll-area min-h-0 flex-1 space-y-4 px-3 pb-3" style={{ scrollbarGutter: 'auto' }}>
        <Group title={tr('player.audioOut.deviceGroup')}>
          <div className="space-y-0.5">
            {devices.map((d) => (
              <ChoiceRow key={d.name} on={(s.audioDevice || 'auto') === d.name} title={d.description || d.name} onClick={() => set(d.name, s.audioPassthrough, s.audioDelayMs)} />
            ))}
          </div>
        </Group>
        <Plate>
          <ToggleRow label={tr('player.audioOut.passthrough')} hint={tr(isMacOS() ? 'player.audioOut.passthroughHintMac' : 'player.audioOut.passthroughHint')} checked={s.audioPassthrough} onChange={(p) => set(s.audioDevice, p, s.audioDelayMs)} />
          <Field label={tr('player.audioOut.avSync')} value={tr('player.audioOut.avSyncVal', { sign: s.audioDelayMs > 0 ? '+' : '', sec: (s.audioDelayMs / 1000).toFixed(2) })}>
            <div className="flex items-center gap-2">
              <IconButton glyph="minus" label={tr('player.audioOut.earlier')} size="xs" onClick={() => set(s.audioDevice, s.audioPassthrough, s.audioDelayMs - 50)} />
              <Slider ariaLabel={tr('player.audioOut.avSync')} min={-2000} max={2000} step={10} value={s.audioDelayMs} onChange={(v) => set(s.audioDevice, s.audioPassthrough, v)} className="flex-1" />
              <IconButton glyph="plus" label={tr('player.audioOut.later')} size="xs" onClick={() => set(s.audioDevice, s.audioPassthrough, s.audioDelayMs + 50)} />
            </div>
          </Field>
        </Plate>
      </div>
    </div>
  );
};

/* ---------- Picture: HDR and analysis ---------- */

const TONE_MODES: { value: ToneMode; labelKey: MessageKey; hintKey: MessageKey }[] = [
  { value: 'standard', labelKey: 'player.hdr.modeStandard', hintKey: 'player.hdr.modeStandardHint' },
  { value: 'detail', labelKey: 'player.hdr.modeDetail', hintKey: 'player.hdr.modeDetailHint' },
  { value: 'bright', labelKey: 'player.hdr.modeBright', hintKey: 'player.hdr.modeBrightHint' },
  { value: 'dynamic', labelKey: 'player.hdr.modeDynamic', hintKey: 'player.hdr.modeDynamicHint' },
];
const CLIP_POINTS = [0, 1000, 2000, 4000, 10000];

/** The live mapping: input signal → what reaches the display, in PQ. */
const EotfChart: React.FC<{ setup: ToneSetup; hdrFilm: boolean }> = ({ setup, hdrFilm }) => {
  const tr = useT();
  const W = 300;
  const H = 210;
  const pad = { l: 28, r: 8, t: 8, b: 22 };
  const iw = W - pad.l - pad.r;
  const ih = H - pad.t - pad.b;
  const X = (v: number) => pad.l + v * iw;
  const Y = (v: number) => pad.t + (1 - v) * ih;
  const path = (pts: [number, number][]) => pts.map(([x, y], i) => `${i ? 'L' : 'M'}${X(x).toFixed(1)},${Y(y).toFixed(1)}`).join(' ');
  const dyn = setup.mode === 'dynamic';
  // The film holds no signal above its peak (or the clip point): the curve
  // and the 1:1 line stop there and the rest of the axis is dimmed.
  const srcTop = pq(Math.min(setup.srcPeak > 0 ? setup.srcPeak : 1000, setup.clipPeak > 0 ? setup.clipPeak : 10000));
  const upTo = (pts: [number, number][]) => pts.filter(([x]) => x <= srcTop + 1e-6);
  const main = upTo(curvePoints(setup, modeLift(setup.mode)));
  const lifted = dyn ? upTo(curvePoints(setup, LIFT_DYNAMIC)) : null;
  const d = setup.displayHdr ? setup.displayPeak || 1000 : 203;
  const marks: { v: number; label: string; color: string }[] = [{ v: pq(d), label: tr('player.hdr.markDisplay', { nits: Math.round(d) }), color: 'rgba(255,255,255,0.55)' }];
  if (setup.srcPeak > 0) marks.push({ v: pq(setup.srcPeak), label: tr('player.hdr.markSource', { nits: Math.round(setup.srcPeak) }), color: '#ffcf66' });
  if (setup.clipPeak > 0 && (setup.srcPeak <= 0 || setup.clipPeak < setup.srcPeak)) marks.push({ v: pq(setup.clipPeak), label: tr('player.hdr.markClip', { nits: setup.clipPeak }), color: '#ff8a7a' });
  return (
    <div className="space-y-2">
      <svg viewBox={`0 0 ${W} ${H}`} className="block w-full" role="img" aria-label={tr('player.hdr.chartAria')}>
        {[0, 0.2, 0.4, 0.6, 0.8, 1].map((g) => (
          <g key={g}>
            <line x1={X(g)} x2={X(g)} y1={Y(0)} y2={Y(1)} stroke="rgba(255,255,255,0.07)" />
            <line x1={X(0)} x2={X(1)} y1={Y(g)} y2={Y(g)} stroke="rgba(255,255,255,0.07)" />
            <text x={X(g)} y={H - 7} fill="rgba(255,255,255,0.4)" fontSize="9" textAnchor="middle">
              {Math.round(g * 100)}
            </text>
            <text x={pad.l - 5} y={Y(g) + 3} fill="rgba(255,255,255,0.4)" fontSize="9" textAnchor="end">
              {Math.round(g * 100)}
            </text>
          </g>
        ))}
        {marks.map((m, i) => (
          <g key={m.label}>
            <line x1={X(m.v)} x2={X(m.v)} y1={Y(0)} y2={Y(1)} stroke={m.color} strokeDasharray="2 3" strokeWidth="1" />
            <text x={X(m.v) - 3} y={Y(1) + 10 + i * 11} fill={m.color} fontSize="9" textAnchor="end">
              {m.label}
            </text>
          </g>
        ))}
        {srcTop < 0.999 && <rect x={X(srcTop)} y={Y(1)} width={X(1) - X(srcTop)} height={ih} fill="rgba(255,255,255,0.035)" />}
        <path d={path([[0, 0], [srcTop, srcTop]])} stroke="rgba(255,255,255,0.28)" strokeDasharray="4 3" fill="none" />
        {lifted && <path d={`${path(main)} ${path([...lifted].reverse()).replace(/^M/, 'L')} Z`} fill="var(--accent)" fillOpacity="0.16" stroke="none" />}
        {lifted && <path d={path(lifted)} stroke="var(--accent)" strokeOpacity="0.55" strokeDasharray="3 2" strokeWidth="1.4" fill="none" />}
        <path d={path(main)} stroke="var(--accent)" strokeWidth="2" fill="none" strokeLinejoin="round" />
      </svg>
      <div className="t-xs flex flex-wrap items-center gap-x-3 gap-y-1 text-white/50">
        <span className="flex items-center gap-1.5">
          <span className="inline-block h-[2px] w-3.5 rounded" style={{ background: 'var(--accent)' }} />
          {tr('player.hdr.legendCurrent')}
        </span>
        <span className="flex items-center gap-1.5">
          <span className="inline-block h-0 w-3.5 border-t border-dashed border-white/40" />
          {tr('player.hdr.legendOriginal')}
        </span>
        <span className="flex items-center gap-1.5" style={{ visibility: dyn ? 'visible' : 'hidden' }}>
          <span className="inline-block h-2 w-3.5 rounded-sm" style={{ background: 'color-mix(in srgb, var(--accent) 30%, transparent)' }} />
          {tr('player.hdr.legendDynamicBoost')}
        </span>
      </div>
      <div className="t-xs min-h-[77px] leading-[1.6] text-white/45">
        {tr('player.hdr.chartAxisPrefix', { nits: Math.round(d) })}{setup.displayHdr ? tr('player.hdr.outputHdr') : tr('player.hdr.outputSdr')}
        {setup.srcPeak > 0 ? tr('player.hdr.srcPeakKnown', { nits: Math.round(setup.srcPeak) }) : tr('player.hdr.srcPeakUnknown')}
        {hdrFilm ? '' : tr('player.hdr.notHdrPreview')}
      </div>
    </div>
  );
};

export const PicturePanel: React.FC<{ ctl: PlayerController; maxH: number }> = ({ ctl, maxH }) => {
  const tr = useT();
  const h = ctl.hdrMap;
  const s = ctl.snap;
  const [chart, setChart] = useState(true);
  const mode: ToneMode = h.toneMode || 'standard';
  const hdrFilm = /pq|hlg/i.test(s.transfer || '') || (s.doviProfile ?? 0) > 0;
  const setup: ToneSetup = { mode, clipPeak: h.clipPeak || 0, displayPeak: s.targetPeak || 1000, displayHdr: Boolean(s.targetHdr), srcPeak: s.srcPeak || 0 };
  // A mapping preset in force (installed): its curve replaces the look's.
  const presets = useHdrPresets();
  const preset = presets.find((p) => p.id === h.preset);
  const clipHint =
    (h.clipPeak || 0) === 0
      ? preset
        ? tr('player.hdr.clipPresetHint')
        : setup.displayHdr
          ? tr('player.hdr.clipAutoHdr')
          : tr('player.hdr.clipAutoSdr')
      : tr('player.hdr.clipFixed', { nits: h.clipPeak });
  const modeInfo = TONE_MODES.find((m) => m.value === mode);
  return (
    <div className="flex flex-col" style={{ maxHeight: maxH }}>
      <PanelHead title={tr('player.cards.picture')}>
        <button type="button" onClick={ctl.saveHdrDefault} className="ease-ui rounded-full px-2.5 py-1 text-[12px] font-medium text-white/75 hover:bg-white/10 hover:text-white">
          {tr('common.setAsDefault')}
        </button>
      </PanelHead>
      <div className="scroll-area min-h-0 flex-1 space-y-4 px-3 pb-3" style={{ scrollbarGutter: 'auto' }}>
        <Group title={tr('player.hdr.groupToneMap')} action={hdrFilm ? undefined : <span className="t-xs text-white/45">{tr('player.hdr.notHdrInactive')}</span>}>
          <Plate className={hdrFilm ? undefined : 'pointer-events-none opacity-40'}>
            <Segmented<ToneMode> darkSurface stretch size="sm" value={preset ? ('' as ToneMode) : mode} onChange={(toneMode) => ctl.patchHdr({ toneMode, ...NO_PRESET })} options={TONE_MODES.map((m) => ({ value: m.value, label: tr(m.labelKey) }))} />
            {/* Fixed heights for the hints: the card grows up from its button, so a hint one line longer moved the whole card. */}
            <div className="t-xs -mt-1 min-h-[58px] leading-[1.6] text-white/50">
              {preset ? tr('player.hdr.presetActive', { name: presetName(preset) }) : modeInfo ? tr(modeInfo.hintKey) : ''}
              {!preset && (mode === 'standard' || mode === 'detail') && !(h.clipPeak > 0) && setup.displayHdr ? tr('player.hdr.clipAutoNote') : ''}
            </div>
            <div className="space-y-1.5">
              <div className="flex items-center justify-between">
                <span className="t-xs text-white/65">{tr('player.hdr.clipPeakLabel')}</span>
                <span className="t-xs text-white/40">nits</span>
              </div>
              <Segmented<string>
                darkSurface
                stretch
                size="sm"
                value={String(h.clipPeak || 0)}
                onChange={(v) => ctl.patchHdr({ clipPeak: Number(v), ...NO_PRESET })}
                options={CLIP_POINTS.map((p) => ({ value: String(p), label: p === 0 ? tr('player.hdr.clipAuto') : String(p) }))}
              />
              <div className="t-xs min-h-[39px] leading-[1.6] text-white/50">{clipHint}</div>
            </div>
          </Plate>
        </Group>
        <HdrPresetGroup ctl={ctl} hdrFilm={hdrFilm} presets={presets} />
        <Group
          title={tr('player.hdr.toneCurve')}
          action={
            <button type="button" onClick={() => setChart((v) => !v)} className="ease-ui flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] text-white/60 hover:bg-white/10 hover:text-white">
              {chart ? tr('common.collapse') : tr('common.expand')}
              <span style={{ transform: chart ? 'rotate(180deg)' : undefined, transition: 'transform var(--dur-2) var(--ease-out)', display: 'inline-flex' }}>
                <Glyph name="chevron-down" size={11} strokeWidth={2} />
              </span>
            </button>
          }
        >
          {chart && (
            <Plate>
              <EotfChart setup={setup} hdrFilm={hdrFilm} />
            </Plate>
          )}
        </Group>
        <Plate>
          <ToggleRow label={tr('player.hdr.computePeak')} hint={tr('player.hdr.computePeakHint')} checked={h.computePeak} onChange={(computePeak) => ctl.patchHdr({ computePeak })} />
          <div className="space-y-1.5">
            <span className="t-xs text-white/65">{tr('player.hdr.gamutLabel')}</span>
            <Segmented<GamutMappingMode>
              darkSurface
              stretch
              size="sm"
              value={h.gamutMode}
              onChange={(gamutMode) => ctl.patchHdr({ gamutMode })}
              options={[
                { value: 'perceptual', label: tr('player.hdr.gamutPerceptual') },
                { value: 'relative', label: tr('player.hdr.gamutRelative') },
                { value: 'clip', label: tr('player.hdr.gamutClip') },
              ]}
            />
          </div>
          {s.doviProfile === 7 && (
            <ToggleRow
              label={tr('player.hdr.doviElLabel', { el: s.doviEl ? ` (${s.doviEl})` : '' })}
              hint={
                s.doviEl === 'FEL'
                  ? tr('player.hdr.doviElFelHint')
                  : s.doviEl === 'MEL'
                    ? tr('player.hdr.doviElMelHint')
                    : tr('player.hdr.doviElDefaultHint')
              }
              checked={!s.doviElDisabled}
              onChange={(on) => ctl.setDoviEL(on)}
            />
          )}
        </Plate>
        <HdrAnalysisGroup ctl={ctl} />
      </div>
    </div>
  );
};
/* ---------- 映射预设 ---------- */

/** Leaving a preset: its display peak goes too (the UI sets no other). */
const NO_PRESET = { preset: '', targetPeak: 0 };

/** The mapping presets the extensions bring: shown only when one is installed (none is published now). */
const HdrPresetGroup: React.FC<{ ctl: PlayerController; hdrFilm: boolean; presets: HdrPreset[] }> = ({ ctl, hdrFilm, presets }) => {
  const tr = useT();
  if (presets.length === 0) return null;
  const h = ctl.hdrMap;
  const cur = presets.find((p) => p.id === h.preset);
  return (
    <Group title={tr('player.hdr.presetTitle')}>
      <Plate className={hdrFilm ? undefined : 'pointer-events-none opacity-40'}>
        <Segmented<string>
          darkSurface
          stretch
          size="sm"
          value={cur?.id ?? ''}
          onChange={(id) => {
            const p = presets.find((x) => x.id === id);
            ctl.patchHdr(p ? { ...p.hdr, preset: p.id, splitCompare: h.splitCompare, splitPosition: h.splitPosition } : NO_PRESET);
          }}
          options={[{ value: '', label: tr('player.hdr.presetNone') }, ...presets.map((p) => ({ value: p.id, label: presetName(p) }))]}
        />
        <div className="t-xs -mt-1 leading-[1.6] text-white/50">
          {cur ? tr('player.hdr.presetHint', { curve: cur.hdr.algorithm.toUpperCase(), peak: cur.hdr.targetPeak || tr('player.hdr.clipAuto') }) : tr('player.hdr.presetNoneHint')}
        </div>
      </Plate>
    </Group>
  );
};

/* ---------- HDR 分析 ---------- */

const OVERLAY_CHOICES: { key: Exclude<keyof AnalysisOverlays, 'rate'>; labelKey: MessageKey }[] = [
  { key: 'markers', labelKey: 'player.hdr.overlayMarkers' },
  { key: 'card', labelKey: 'player.hdr.overlayCard' },
  { key: 'cie', labelKey: 'player.hdr.overlayCie' },
  { key: 'scope', labelKey: 'player.hdr.overlayScope' },
];

/** HDR 分析: one switch, then the picture view (one of) and the overlays (any of). */
const HdrAnalysisGroup: React.FC<{ ctl: PlayerController }> = ({ ctl }) => {
  const tr = useT();
  const ext = useExtensions();
  const st = extState(ext.list, HDR_ID);
  if (st === 'missing' || st === 'outdated')
    return (
      <Group title={tr('player.hdr.analysisTitle')}>
        <Plate>
          <ExtDownload id={HDR_ID} update={st === 'outdated'} text={st === 'outdated' ? tr('player.hdr.analysisNeedUpdate') : tr('player.hdr.analysisNeedDownload')} />
        </Plate>
      </Group>
    );
  if (ext.list?.find((x) => x.id === HDR_ID)?.enabled === false)
    return (
      <Group title={tr('player.hdr.analysisTitle')}>
        <Plate>
          <div className="t-xs text-white/55">{tr('player.hdr.analysisOff')}</div>
        </Plate>
      </Group>
    );
  return <HdrAnalysisControls ctl={ctl} />;
};

const HdrAnalysisControls: React.FC<{ ctl: PlayerController }> = ({ ctl }) => {
  const tr = useT();
  const s = ctl.snap;
  const on = analysisOn(s);
  const ov = s.analysisOverlays ?? NO_OVERLAYS;
  // While no overlay is on, mpv's copy has no rate: the remembered one.
  const [idleRate, setIdleRate] = useState(savedRate);
  const rate = anyOverlay(ov) ? (ov.rate ?? idleRate) : idleRate;
  const setRate = (r: number) => {
    saveRate(r);
    setIdleRate(r);
    if (anyOverlay(ov)) ctl.setAnalysisOverlays({ ...ov, rate: r });
  };
  return (
    <Group title={tr('player.hdr.analysisTitle')} action={<Switch darkSurface size="sm" checked={on} onChange={(v) => setHdrAnalysis(ctl, v)} ariaLabel={tr('player.hdr.analysisTitle')} />}>
      {on && (
        <Plate>
          <div className="space-y-1.5">
            <span className="t-xs text-white/65">{tr('player.hdr.analysisView')}</span>
            <Segmented<AnalysisMode>
              darkSurface
              stretch
              size="sm"
              value={s.analysisMode}
              onChange={ctl.setAnalysis}
              options={[
                { value: 'off', label: tr('player.hdr.viewOriginal') },
                { value: 'false-color', label: tr('player.hdr.viewFalseColor') },
                { value: 'gamut-warning', label: tr('player.hdr.viewGamutWarn') },
              ]}
            />
          </div>
          <div className="space-y-1.5">
            <span className="t-xs text-white/65">{tr('player.hdr.analysisOverlays')}</span>
            <div className="grid grid-cols-2 gap-1.5">
              {OVERLAY_CHOICES.map((c) => {
                const sel = ov[c.key];
                return (
                  <button
                    key={c.key}
                    type="button"
                    aria-pressed={sel}
                    onClick={() => ctl.setAnalysisOverlays({ ...ov, rate, [c.key]: !sel })}
                    className="ease-ui h-8 rounded-[9px] text-[12px] font-semibold"
                    style={{ background: sel ? 'var(--accent)' : 'rgba(255,255,255,0.07)', color: sel ? 'var(--accent-fg)' : 'rgba(255,255,255,0.85)' }}
                  >
                    {tr(c.labelKey)}
                  </button>
                );
              })}
            </div>
          </div>
          <div className="space-y-1.5">
            <div className="flex items-center justify-between">
              <span className="t-xs text-white/65">{tr('player.hdr.sampleRate')}</span>
              <span className="t-xs text-white/40">{tr('player.hdr.sampleRateUnit')}</span>
            </div>
            <Segmented<string>
              darkSurface
              stretch
              size="sm"
              value={String(rate)}
              onChange={(v) => setRate(Number(v))}
              options={ANALYSIS_RATES.map((r) => ({ value: String(r.value), label: r.label }))}
            />
            <div className="t-xs min-h-[39px] leading-[1.6] text-white/50">
              {rate === 0 ? tr('player.hdr.rateEveryFrameHint') : tr('player.hdr.rateFixedHint', { rate })}
            </div>
          </div>
        </Plate>
      )}
    </Group>
  );
};

/* ---------- Aspect ---------- */

export const ASPECT_MODES: { id: string; readonly label: string; readonly hint?: string; icon?: IconName }[] = [
  { id: 'fit', get label() { return t('player.aspect.fit'); }, get hint() { return t('player.aspect.fitHint'); } },
  { id: 'fill', get label() { return t('player.aspect.fill'); }, get hint() { return t('player.aspect.fillHint'); } },
  { id: 'stretch', get label() { return t('player.aspect.stretch'); }, get hint() { return t('player.aspect.stretchHint'); } },
  { id: 'original', get label() { return t('player.aspect.original'); }, get hint() { return t('player.aspect.originalHint'); } },
];
const RATIOS = ['16:9', '4:3', '21:9', '2.39:1', '1.85:1'];

export const AspectPanel: React.FC<{ ctl: PlayerController; maxH: number }> = ({ ctl, maxH }) => {
  const tr = useT();
  const mode = ctl.snap.aspectMode || 'fit';
  return (
    <div className="flex flex-col" style={{ maxHeight: maxH }}>
      <PanelHead title={tr('player.cards.aspect')} />
      <div className="scroll-area min-h-0 flex-1 space-y-3 px-1.5 pb-3" style={{ scrollbarGutter: 'auto' }}>
        <div className="space-y-0.5">
          {ASPECT_MODES.map((m) => (
            <ChoiceRow key={m.id} on={mode === m.id} title={m.label} meta={m.hint ? [m.hint] : undefined} onClick={() => ctl.setAspect(m.id)} />
          ))}
        </div>
        <div className="px-2">
          <div className="t-xs mb-2 font-semibold tracking-[0.03em] text-white/45">{tr('player.aspect.forceRatio')}</div>
          <div className="grid grid-cols-5 gap-1">
            {RATIOS.map((r) => {
              const on = mode === r;
              return (
                <button
                  key={r}
                  type="button"
                  onClick={() => ctl.setAspect(on ? 'fit' : r)}
                  className="ease-ui h-8 rounded-[9px] text-[12px] font-semibold"
                  style={{ background: on ? 'var(--accent)' : 'rgba(255,255,255,0.07)', color: on ? 'var(--accent-fg)' : 'rgba(255,255,255,0.85)', fontVariantNumeric: 'tabular-nums' }}
                >
                  {r}
                </button>
              );
            })}
          </div>
        </div>
      </div>
    </div>
  );
};

/* ---------- Chapters ---------- */

export const ChaptersPanel: React.FC<{ ctl: PlayerController; maxH: number }> = ({ ctl, maxH }) => {
  const tr = useT();
  const s = ctl.snap;
  const chs = s.chapters;
  const titles = s.discTitles ?? [];
  const activeRef = useRef<HTMLButtonElement | null>(null);
  useEffect(() => {
    activeRef.current?.scrollIntoView({ block: 'nearest' });
  }, []);
  const isDisc = s.hasBlurayMenu || s.discMenuMode || titles.length > 0;
  return (
    <div className="flex flex-col" style={{ maxHeight: maxH }}>
      <PanelHead title={isDisc ? tr('player.chapters.discTitle') : chs.length ? tr('player.chapters.chaptersCount', { count: chs.length }) : tr('player.cards.chapters')}>
        {s.discMenuMode ? (
          <div className="flex items-center gap-1">
            <button
              type="button"
              onClick={() => ctl.discNav('popup')}
              className="ease-ui flex items-center gap-1 rounded-full px-2.5 py-1 text-[12px] font-medium text-white/80 hover:bg-white/10 hover:text-white"
            >
              {tr('player.popupMenu')}
            </button>
            <button
              type="button"
              onClick={() => ctl.discNav('menu')}
              className="ease-ui flex items-center gap-1 rounded-full px-2.5 py-1 text-[12px] font-medium text-white/80 hover:bg-white/10 hover:text-white"
            >
              {tr('player.discMainMenu')}
            </button>
            {titles.length > 0 && (
              <button
                type="button"
                onClick={() => ctl.switchDiscMode(false, '')}
                className="ease-ui flex items-center gap-1 rounded-full px-2.5 py-1 text-[12px] font-medium text-white/80 hover:bg-white/10 hover:text-white"
              >
                {tr('player.chapters.directPlay')}
              </button>
            )}
          </div>
        ) : (
          s.hasBlurayMenu && (
            <button
              type="button"
              onClick={ctl.openBlurayMenu}
              className="ease-ui flex items-center gap-1 rounded-full px-2.5 py-1 text-[12px] font-medium text-white/80 hover:bg-white/10 hover:text-white"
            >
              <Icon name="disc" size={14} still />
              {tr('player.chapters.blurayMenu')}
            </button>
          )
        )}
      </PanelHead>
      <div className="scroll-area min-h-0 flex-1 space-y-3 px-1.5 pb-2" style={{ scrollbarGutter: 'auto' }}>
        {titles.length > 1 && (
          <div className="space-y-0.5">
            <div className="t-xs px-2.5 pt-0.5 pb-1 font-semibold tracking-[0.03em] text-white/45">{tr('player.chapters.titlesAndExtras', { count: titles.length })}</div>
            {titles.map((t) => {
              const on = !s.discMenuMode && s.discPlaylist === t.playlist;
              return (
                <button
                  key={t.playlist}
                  type="button"
                  onClick={() => ctl.switchDiscMode(false, t.playlist)}
                  className="card-row"
                  data-on={on}
                >
                  <span className="t-xs t-num w-11 shrink-0 text-white/40">{t.playlist}</span>
                  <span className="min-w-0 flex-1 truncate text-left">
                    <span className={`t-base ${on ? 'font-semibold text-white' : 'text-white/85'}`}>{t.label}</span>
                    {t.clips > 1 && <span className="t-xs ml-2 text-white/45">{tr('player.chapters.clipsCount', { count: t.clips })}</span>}
                  </span>
                  <span className="t-xs t-num shrink-0 text-white/45">{fmtTime(t.duration)}</span>
                </button>
              );
            })}
          </div>
        )}
        {chs.length === 0 ? (
          <div className="flex flex-col items-center gap-2 py-8 text-white/45">
            <Icon name="list" size={22} still />
            <span className="t-xs">{s.discMenuActive ? tr('player.chapters.discMenuWaiting') : tr('player.chapters.noChapters')}</span>
          </div>
        ) : (
          <div className="space-y-0.5">
            {titles.length > 1 && <div className="t-xs px-2.5 pt-0.5 pb-1 font-semibold tracking-[0.03em] text-white/45">{tr('player.chapters.chaptersCount', { count: chs.length })}</div>}
            {chs.map((c, i) => {
              const on = s.chapter === i;
              return (
                <button
                  key={`${i}-${c.time}`}
                  ref={on ? activeRef : undefined}
                  type="button"
                  onClick={() => ctl.setChapter(i)}
                  className="card-row"
                  data-on={on}
                >
                  <span className="t-xs t-num w-5 shrink-0 text-right text-white/40">{i + 1}</span>
                  <span className={`t-base min-w-0 flex-1 truncate ${on ? 'font-semibold text-white' : 'text-white/85'}`}>{c.title || tr('player.chapterN', { n: i + 1 })}</span>
                  <span className="t-xs t-num shrink-0 text-white/45">{fmtTime(c.time)}</span>
                </button>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
};

/* ---------- Media information ---------- */

export const InfoPanel: React.FC<{ ctl: PlayerController; maxH: number }> = ({ ctl, maxH }) => {
  const tr = useT();
  const s = ctl.snap;
  const statsOn = useStatsOpen();
  const [samples, setSamples] = useState<number[]>([]);
  const [net, setNet] = useState<number[]>([]);
  const [live, setLive] = useState(() => ctl.live());
  // null: being read; undefined: couldn't be.
  const [rates, setRates] = useState<FileRates | null | undefined>(null);
  useEffect(() => {
    let on = true;
    setRates(null);
    if (!s.path || s.live) return;
    desktopBridge
      .playerFileRates()
      .then((r) => on && setRates(r))
      .catch(() => on && setRates(undefined));
    return () => {
      on = false;
    };
  }, [s.path, s.live]);
  const [fps, setFps] = useState({ film: 0, made: 0 });
  useEffect(() => {
    let on = true;
    const read = () =>
      void desktopBridge
        .mpvStats()
        .then((r) => on && setFps({ film: sourceFps(r), made: interpolatedFps(r) }))
        .catch(() => {});
    read();
    const t = window.setInterval(read, 1500);
    return () => {
      on = false;
      window.clearInterval(t);
    };
  }, [s.path]);
  const lastAt = useRef(0);
  useTicker(() => {
    const now = performance.now();
    if (now - lastAt.current < 950) return;
    lastAt.current = now;
    const l = ctl.live();
    setLive(l);
    if (l.playing && l.bitrateMbps > 0) setSamples((p) => [...p.slice(-59), l.bitrateMbps]);
    setNet((p) => [...p.slice(-59), l.netSpeed || 0]);
  });
  const netMax = Math.max(1, ...net) * 1.15;
  const netPts = net.map((v, i) => `${((i / Math.max(1, net.length - 1)) * 300).toFixed(1)},${(40 - (v / netMax) * 36).toFixed(1)}`).join(' ');
  const max = Math.max(1, ...samples) * 1.15;
  const pts = samples.map((v, i) => `${((i / Math.max(1, samples.length - 1)) * 300).toFixed(1)},${(52 - (v / max) * 46).toFixed(1)}`).join(' ');
  const avg = samples.length ? samples.reduce((a, b) => a + b, 0) / samples.length : 0;
  const video = s.tracks.find((t) => t.type === 'video' && t.selected);
  const audio = s.tracks.find((t) => t.type === 'audio' && t.selected);
  const audioAt = s.tracks.filter((t) => t.type === 'audio' && !t.external).findIndex((t) => t.id === audio?.id);
  const filmFps = fps.film || live.fps;
  const rate = (v?: number, about?: boolean) =>
    rates === null ? tr('player.info.reading') : !rates ? '—' : v ? (about ? tr('player.info.about', { val: fmtBits(v) }) : fmtBits(v)) : tr('player.info.untagged');
  const rows: [string, string][] = [
    [tr('player.info.resolution'), s.videoWidth ? `${s.videoWidth} × ${s.videoHeight}` : tr('common.unknown')],
    [tr('player.info.fps'), filmFps ? `${filmFps.toFixed(3)} fps` : tr('common.unknown')],
    ...(fps.made > 0 ? [[tr('player.info.fpsAfter'), `${fps.made.toFixed(3)} fps`] as [string, string]] : []),
    [tr('player.info.videoCodec'), videoCodecFull(video?.codec || s.videoCodec, video?.profile)],
    ...(s.live ? [] : [[tr('player.info.videoBitrate'), rate(rates?.video, rates?.videoAbout)] as [string, string]]),
    [tr('player.info.dynamicRange'), dynamicRangeFull(s.hdrFormat, s.doviProfile, s.transfer)],
    [tr('player.info.gamut'), s.primaries ? primariesFull(s.primaries) : tr('common.unknown')],
    [tr('player.info.transfer'), s.transfer ? transferFull(s.transfer) : tr('common.unknown')],
    [tr('player.info.maxCllFall'), s.maxCll ? `${Math.round(s.maxCll)} / ${Math.round(s.maxFall)} nit` : tr('player.info.untagged')],
    [tr('player.info.audio'), audio ? trackFullParts(audio).join(tr('common.commaSep')) : tr('common.none')],
    ...(audio && !audio.external && !s.live ? [[tr('player.info.audioBitrate'), rate(rates?.audio?.[audioAt])] as [string, string]] : []),
    [tr('player.info.hwdec'), s.hwdecCurrent || tr('common.off')],
  ];
  return (
    <div className="flex flex-col" style={{ maxHeight: maxH }}>
      <PanelHead title={tr('player.cards.info')}>
        <button
          type="button"
          onClick={() => setStatsOpen(!statsOn)}
          aria-pressed={statsOn}
          data-tip-kbd="Shift I"
          className="ease-ui rounded-full px-2.5 py-1 text-[12px] font-medium hover:bg-white/10"
          style={{ background: statsOn ? 'var(--accent)' : 'rgba(255,255,255,0.08)', color: statsOn ? 'var(--accent-fg)' : 'rgba(255,255,255,0.8)' }}
        >
          {tr('player.info.videoStats')}
        </button>
      </PanelHead>
      <div className="scroll-area min-h-0 flex-1 space-y-4 px-3 pb-3" style={{ scrollbarGutter: 'auto' }}>
        <Group title={tr('player.info.liveBitrate')} action={<span className="t-xs t-num text-white/70">{live.bitrateMbps ? `${live.bitrateMbps.toFixed(1)} Mbps` : tr('player.info.waitingData')}</span>}>
          <Plate className="!space-y-2">
            {samples.length > 1 ? (
              <svg viewBox="0 0 300 54" className="h-[54px] w-full" preserveAspectRatio="none">
                <defs>
                  <linearGradient id="ratefill" x1="0" x2="0" y1="0" y2="1">
                    <stop offset="0" stopColor="var(--accent)" stopOpacity="0.45" />
                    <stop offset="1" stopColor="var(--accent)" stopOpacity="0" />
                  </linearGradient>
                </defs>
                <polygon points={`0,54 ${pts} 300,54`} fill="url(#ratefill)" />
                <polyline points={pts} fill="none" stroke="var(--accent)" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
              </svg>
            ) : (
              <div className="t-xs flex h-[54px] items-center justify-center text-white/40">{tr('player.info.bitrateHint')}</div>
            )}
            {/* Always there (dashes until data comes), so the card keeps its height. */}
            <div className="t-xs t-num flex h-[16px] justify-between text-white/45">
              <span>{tr('player.info.avg', { val: samples.length > 1 ? `${avg.toFixed(1)} Mbps` : '—' })}</span>
              <span>{tr('player.info.peak', { val: samples.length > 1 ? `${Math.max(...samples).toFixed(1)} Mbps` : '—' })}</span>
            </div>
          </Plate>
        </Group>
        <Group title={tr('player.netSpeed')} action={<span className="t-xs t-num text-white/70">{fmtNetSpeed(live.netSpeed)}</span>}>
          <Plate className="!space-y-2.5">
            {net.length > 1 ? (
              <svg viewBox="0 0 300 42" className="h-[42px] w-full" preserveAspectRatio="none">
                <polyline points={netPts} fill="none" stroke="rgba(255,255,255,0.75)" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
              </svg>
            ) : (
              <div className="t-xs flex h-[42px] items-center justify-center text-white/40">{tr('player.info.netSpeedHint')}</div>
            )}
            <ToggleRow label={tr('player.info.pinNetSpeed')} checked={ctl.netSpeedPinned} onChange={ctl.setNetSpeedPinned} />
          </Plate>
        </Group>
        <div className="overflow-hidden rounded-[14px]" style={{ background: 'rgba(255,255,255,0.05)', boxShadow: 'inset 0 0 0 0.5px rgba(255,255,255,0.06)' }}>
          {rows.map(([k, v], i) => (
            <div key={k} className={`flex items-center justify-between gap-3 px-3.5 py-2.5 ${i < rows.length - 1 ? 'border-b border-white/[0.06]' : ''}`}>
              <span className="t-xs shrink-0 text-white/50">{k}</span>
              <span className="t-xs t-num min-w-0 text-right text-white/90">{v}</span>
            </div>
          ))}
        </div>
      </div>
    </div>
  );
};
