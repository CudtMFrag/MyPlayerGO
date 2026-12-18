import React, { useEffect, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { desktopBridge, errorMessage, onDesktopEvent } from '../lib/bridge';
import { readablePath } from '../lib/servers';
import { Sheet } from './ui/Overlay';
import { Button, IconButton } from './ui/Primitives';
import { Glyph, Icon, type IconName } from './icons/Icon';
import { copyText } from './ui/ContextMenu';
import { DoubleD, FeatureBadge } from './FeatureBadges';
import type { FeatureKind } from '../lib/features';
import type { MediaInfoChip, MediaInfoReport, MediaInfoRow, MediaInfoSection, SpeedTestProgress } from '../types/app';

/* ---------- A long line: cut to one line, whole on hover, copyable ---------- */

export const FullText: React.FC<{ text: string; className?: string; style?: React.CSSProperties; mono?: boolean }> = ({ text, className = '', style, mono }) => {
  const t = useT();
  const { showToast } = useApp();
  const [open, setOpen] = useState(false);
  const timer = useRef(0);
  const ref = useRef<HTMLSpanElement | null>(null);
  const show = () => {
    window.clearTimeout(timer.current);
    const el = ref.current;
    // Only when something is cut off.
    if (el && el.scrollWidth <= el.clientWidth + 1) return;
    timer.current = window.setTimeout(() => setOpen(true), 320);
  };
  const hide = () => {
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => setOpen(false), 160);
  };
  const copy = () => void copyText(text).then(() => showToast(t('common.copied')));
  return (
    <span className="relative block min-w-0" onPointerEnter={show} onPointerLeave={hide}>
      <span ref={ref} className={`block truncate ${mono ? 't-mono' : ''} ${className}`} style={{ cursor: 'default', ...style }} onDoubleClick={copy}>
        {text}
      </span>
      {open && (
        <span
          className="full-text-pop"
          onPointerEnter={() => window.clearTimeout(timer.current)}
          onPointerLeave={hide}
        >
          <span className={`min-w-0 flex-1 ${mono ? 't-mono' : ''}`} style={{ userSelect: 'text', overflowWrap: 'anywhere' }}>
            {text}
          </span>
          <IconButton icon="copy" label={t('common.copy')} size="xs" onClick={copy} />
        </span>
      )}
    </span>
  );
};

/* ---------- Media information ---------- */

const SECTION_ICON: Record<MediaInfoSection['kind'], IconName> = {
  general: 'file-video',
  video: 'film',
  audio: 'audio-lines',
  text: 'subtitles',
  image: 'image',
  menu: 'list',
  other: 'layers',
};

/** Columns a label takes in plain text: CJK characters count double. */
function textWidth(s: string): number {
  let n = 0;
  for (const ch of s) n += (ch.codePointAt(0) ?? 0) >= 0x2e80 ? 2 : 1;
  return n;
}

/** The report as MediaInfo-style plain text, for 复制全部. */
function reportText(title: string, location: string, r: MediaInfoReport): string {
  // Values line up after the labels; a rare very long label doesn't push them all.
  const width = Math.min(20, Math.max(0, ...r.sections.flatMap((s) => s.rows.map((x) => textWidth(x.label)))));
  const lines: string[] = [title];
  const hasName = r.sections.some((s) => s.rows.some((x) => x.key === 'CompleteName'));
  if (location && location !== title && !hasName) lines.push(location);
  for (const s of r.sections) {
    lines.push('', s.title);
    for (const x of s.rows) lines.push(`${x.label}${' '.repeat(Math.max(1, width - textWidth(x.label) + 2))}: ${x.value}`);
  }
  if (r.engine) lines.push('', r.engine);
  // Thin spaces read as ordinary spaces wherever the text is pasted.
  return lines.join('\n').replace(/\u202f/g, ' ');
}

/** Sections open at first: the file, the pictures, the first two audio
 * and subtitle streams, a short chapter list. */
function initiallyOpen(sections: MediaInfoSection[]): Set<number> {
  const seen: Record<string, number> = {};
  const open = new Set<number>();
  sections.forEach((s, i) => {
    seen[s.kind] = (seen[s.kind] ?? 0) + 1;
    const n = seen[s.kind];
    if (s.kind === 'general' || s.kind === 'video' || s.kind === 'image' || ((s.kind === 'audio' || s.kind === 'text') && n <= 2) || (s.kind === 'menu' && s.rows.length <= 12)) open.add(i);
  });
  return open;
}

/** A header badge: the premium marks for resolution, HDR and immersive
 * audio; quiet tags for the rest. */
const InfoChip: React.FC<{ c: MediaInfoChip }> = ({ c }) => {
  const t = useT();
  if (c.kind === 'res') return <FeatureBadge f={{ kind: 'res', label: c.text, title: t('tools.resTip', { res: c.text }) }} />;
  if (c.kind === 'hdr' && c.text.startsWith('DV')) {
    const rest = c.text.replace(/^DV\s*/, '');
    return (
      <span className="feature-badge" data-kind="dv" data-tip={`Dolby Vision ${rest.replace(/^P/, 'Profile ')}`}>
        <DoubleD h={11} />
        <span className="fb-word fb-wide">VISION</span>
        {rest && <span className="fb-num">{rest}</span>}
      </span>
    );
  }
  const kinds: Record<string, FeatureKind> = { 'HDR10+': 'hdr10plus', HDR10: 'hdr10', HLG: 'hlg', Atmos: 'atmos', 'DTS:X': 'dtsx' };
  const fk = kinds[c.text];
  if ((c.kind === 'hdr' || c.kind === 'feature') && fk) {
    const title = fk === 'atmos' ? 'Dolby Atmos' : fk === 'dtsx' ? 'DTS:X' : c.text;
    return <FeatureBadge f={{ kind: fk, label: c.text, title }} />;
  }
  return (
    <span className="t-xs t-num inline-flex h-6 items-center rounded-[6px] px-2 font-medium whitespace-nowrap" style={{ background: 'var(--ctl-base)', color: c.kind === 'size' || c.kind === 'duration' ? 'var(--ink-2)' : 'var(--ink-1)' }}>
      {c.text}
    </span>
  );
};

/** One label/value line; a click copies the value (unless text is being
 * selected). */
const InfoRow: React.FC<{ row: MediaInfoRow; onCopy: (row: MediaInfoRow) => void }> = ({ row, onCopy }) => {
  const t = useT();
  // Encoder settings run to thousands of characters: three lines until asked.
  const long = row.value.length > 300;
  const [full, setFull] = useState(false);
  return (
    <div
      role="button"
      tabIndex={-1}
      className="group grid cursor-default grid-cols-[152px_minmax(0,1fr)_14px] items-start gap-x-3 rounded-[8px] px-2.5 py-[3px] hover:bg-[var(--ctl-base)]"
      onClick={() => {
        if (window.getSelection()?.toString()) return;
        onCopy(row);
      }}
    >
      <span className="t-xs t-num pt-[2px]" style={{ color: 'var(--ink-3)', overflowWrap: 'anywhere' }}>
        {row.label}
      </span>
      <span className="min-w-0">
        <span className={`t-base t-num block ${long && !full ? 'line-clamp-3' : ''}`} style={{ color: 'var(--ink-1)', userSelect: 'text', overflowWrap: 'anywhere' }}>
          {row.value}
        </span>
        {long && (
          <button
            type="button"
            className="t-xs mt-0.5 rounded-[5px] font-medium hover:underline"
            style={{ color: 'var(--ink-2)' }}
            onClick={(e) => {
              e.stopPropagation();
              setFull((v) => !v);
            }}
          >
            {full ? t('common.collapse') : t('common.expandFull')}
          </button>
        )}
      </span>
      <span className="pt-[4px] opacity-0 transition-opacity group-hover:opacity-100" style={{ color: 'var(--ink-3)' }}>
        <Glyph name="copy" size={13} />
      </span>
    </div>
  );
};

const InfoSection: React.FC<{ s: MediaInfoSection; open: boolean; onToggle: () => void; onCopy: (row: MediaInfoRow) => void }> = ({ s, open, onToggle, onCopy }) => (
  <section className="overflow-hidden rounded-[14px]" style={{ background: 'var(--bg-canvas)', boxShadow: 'inset 0 0 0 0.5px var(--line)' }}>
    <button type="button" aria-expanded={open} onClick={onToggle} className="flex w-full items-center gap-2.5 px-3.5 py-2.5 text-left hover:bg-[var(--ctl-base)]">
      <span className="transition-transform duration-200" style={{ color: 'var(--ink-3)', transform: open ? 'rotate(90deg)' : 'none' }}>
        <Glyph name="chevron-right" size={13} />
      </span>
      <span style={{ color: 'var(--ink-2)' }}>
        <Icon name={SECTION_ICON[s.kind] ?? 'layers'} size={15} still />
      </span>
      <span className="t-base shrink-0 font-semibold">{s.title}</span>
      <span className="t-xs t-num flex min-w-0 flex-1 items-center gap-2.5 overflow-hidden whitespace-nowrap" style={{ color: 'var(--ink-3)' }}>
        {(s.summary ?? []).map((p, i) => (
          <span key={i} className={i === (s.summary?.length ?? 0) - 1 ? 'truncate' : 'shrink-0'}>
            {p}
          </span>
        ))}
      </span>
    </button>
    <div className="grid transition-[grid-template-rows] duration-200" style={{ gridTemplateRows: open ? '1fr' : '0fr' }}>
      <div className="min-h-0 overflow-hidden">
        <div className="px-1 pb-2">
          {s.rows.map((row, i) => (
            <InfoRow key={`${row.key}-${i}`} row={row} onCopy={onCopy} />
          ))}
        </div>
      </div>
    </div>
  </section>
);

/** A location to show: gateway URLs read as share paths, and a media
 * server URL loses its query (which carries the access token). */
export function safeLocation(p: string): string {
  const r = readablePath(p);
  if (/^https?:\/\//i.test(r)) {
    try {
      const u = new URL(r);
      return `${u.host}${u.pathname}`;
    } catch {
      return r.replace(/\?.*$/, '');
    }
  }
  return r;
}

export const MediaInfoSheet: React.FC = () => {
  const tr = useT();
  const { infoTarget, openMediaInfo, isDesktop, showToast } = useApp();
  const [report, setReport] = useState<MediaInfoReport | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [open, setOpen] = useState<Set<number>>(new Set());
  const shown = useRef(infoTarget);
  if (infoTarget) shown.current = infoTarget;
  const t = shown.current;

  useEffect(() => {
    if (!infoTarget) return;
    let cancelled = false;
    const show = (r: MediaInfoReport | undefined) => {
      if (cancelled) return;
      if (!r) {
        setError(tr('tools.probeError'));
        return;
      }
      setReport(r);
      setOpen(initiallyOpen(r.sections));
    };
    setReport(null);
    setError(null);
    if (!isDesktop) {
      // Browser preview: a real report of a UHD disc clip.
      const id = window.setTimeout(() => void import('../data/mediaInfoMock').then((m) => show(m.getMockMediaReport())), 500);
      return () => {
        cancelled = true;
        window.clearTimeout(id);
      };
    }
    desktopBridge
      .probeMedia(infoTarget.serverId, infoTarget.path)
      .then((r) => show(r.report))
      .catch((e) => !cancelled && setError(errorMessage(e)));
    return () => {
      cancelled = true;
    };
  }, [infoTarget, isDesktop, tr]);

  const location = t ? safeLocation(t.display || t.path) : '';
  const sections = report?.sections ?? [];
  const allOpen = sections.length > 0 && open.size === sections.length;
  const copyRow = (row: MediaInfoRow) => void copyText(row.value.replace(/\u202f/g, ' ')).then(() => showToast(tr('tools.copiedField', { label: row.label })));
  const toggle = (i: number) =>
    setOpen((prev) => {
      const next = new Set(prev);
      if (next.has(i)) next.delete(i);
      else next.add(i);
      return next;
    });

  return (
    <Sheet
      open={Boolean(infoTarget)}
      onClose={() => openMediaInfo(null)}
      width={660}
      title={t ? <FullText text={t.title} /> : tr('tools.mediaInfoTitle')}
      subtitle={location ? <FullText text={location} mono /> : undefined}
      leading={
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--accent-soft)', color: 'var(--accent-ink)' }}>
          <Icon name="info" level="nav" size={20} />
        </span>
      }
      footer={
        <>
          <span className="t-xs min-w-0 flex-1 truncate" style={{ color: 'var(--ink-3)' }}>
            {report?.engine ?? ''}
          </span>
          {sections.length > 1 && (
            <button
              type="button"
              data-expand-all
              className="t-xs shrink-0 rounded-[8px] px-2.5 py-1.5 hover:bg-[var(--ctl-base)]"
              style={{ color: 'var(--ink-2)' }}
              onClick={() => setOpen(allOpen ? new Set() : new Set(sections.map((_, i) => i)))}
            >
              {allOpen ? tr('tools.collapseAll') : tr('tools.expandAll')}
            </button>
          )}
          <Button
            icon="copy"
            disabled={!report}
            onClick={() => {
              if (report && t) void copyText(reportText(t.title, location, report)).then(() => showToast(tr('tools.copiedAll')));
            }}
          >
            {tr('tools.copyAll')}
          </Button>
          <Button variant="primary" onClick={() => openMediaInfo(null)}>
            {tr('common.done')}
          </Button>
        </>
      }
    >
      {error ? (
        <div className="flex flex-col items-center gap-3 py-10 text-center">
          <span style={{ color: 'var(--err)' }}>
            <Icon name="circle-alert" level="hero" size={30} still />
          </span>
          <div className="t-base">{error}</div>
        </div>
      ) : !report ? (
        <div className="space-y-2.5 py-1">
          <div className="t-xs flex items-center gap-2" style={{ color: 'var(--ink-3)' }}>
            <span className="spinner" style={{ width: 13, height: 13 }} />
            {tr('tools.loadingInfo')}
          </div>
          <div className="skeleton h-[24px] w-2/3 rounded-[6px]" />
          {Array.from({ length: 4 }).map((_, i) => (
            <div key={i} className="skeleton h-[44px] rounded-[14px]" />
          ))}
        </div>
      ) : (
        <div className="anim-fade">
          <div className="mb-3 flex flex-wrap items-center gap-1.5">
            {report.chips.map((c, i) => (
              <InfoChip key={`${c.kind}-${c.text}-${i}`} c={c} />
            ))}
          </div>
          <div className="space-y-2">
            {sections.map((s, i) => (
              <InfoSection key={`${s.title}-${i}`} s={s} open={open.has(i)} onToggle={() => toggle(i)} onCopy={copyRow} />
            ))}
          </div>
        </div>
      )}
    </Sheet>
  );
};

/* ---------- Speed test ---------- */

/** The test file's name as people know it: no URL, no query (tokens). */
function testFileName(file: string): string {
  if (!file) return '';
  if (/^https?:\/\//i.test(file) || file.includes('?')) {
    const clean = file.replace(/\?.*$/, '');
    const last = clean.split('/').filter(Boolean).pop() ?? '';
    return /^(stream|download|original)(\.\w+)?$/i.test(last) ? '' : decodeURIComponent(last);
  }
  return file.split(/[\\/]/).pop() ?? file;
}

const Stat: React.FC<{ label: string; value: string; unit: string; foot?: React.ReactNode }> = ({ label, value, unit, foot }) => (
  <div className="min-w-0 rounded-[16px] px-4 py-3.5" style={{ background: 'var(--bg-canvas)', boxShadow: 'inset 0 0 0 0.5px var(--line)' }}>
    <div className="t-xs" style={{ color: 'var(--ink-3)' }}>
      {label}
    </div>
    <div className="mt-1 flex items-baseline gap-1.5">
      <span className="text-[34px] leading-[40px] font-semibold tracking-[-0.02em]" style={{ fontVariantNumeric: 'tabular-nums' }}>
        {value}
      </span>
      <span className="t-base" style={{ color: 'var(--ink-3)' }}>
        {unit}
      </span>
    </div>
    <div className="t-xs t-num mt-0.5 flex min-h-[18px] flex-wrap gap-x-3" style={{ color: 'var(--ink-3)' }}>
      {foot}
    </div>
  </div>
);

export const SpeedTestSheet: React.FC = () => {
  const tr = useT();
  const { speedTarget, openSpeedTest, isDesktop } = useApp();
  const [p, setP] = useState<SpeedTestProgress | null>(null);
  const [samples, setSamples] = useState<number[]>([]);
  const [run, setRun] = useState(0);
  const testId = useRef(0);
  const shown = useRef(speedTarget);
  if (speedTarget) shown.current = speedTarget;
  const t = shown.current;

  useEffect(() => {
    if (!speedTarget) return;
    setP(null);
    setSamples([]);
    if (!isDesktop) {
      // Browser preview: a plausible run.
      let ms = 0;
      setP({ id: 0, phase: 'latency', file: 'Blade.Runner.2049.2160p.mkv', latencyMs: 0, bytes: 0, elapsedMs: 0, mbps: 0, peakMbps: 0 });
      const id = window.setInterval(() => {
        ms += 250;
        const mbps = 78 + Math.sin(ms / 400) * 9;
        const done = ms >= 6000;
        setP({ id: 0, phase: done ? 'done' : 'reading', file: 'Blade.Runner.2049.2160p.mkv', latencyMs: 3.4, bytes: ms * 80_000, elapsedMs: ms, mbps, peakMbps: 92 });
        setSamples((s) => [...s, mbps]);
        if (done) window.clearInterval(id);
      }, 250);
      return () => window.clearInterval(id);
    }
    const off = onDesktopEvent<SpeedTestProgress>('myplayergo:speedtest', (e) => {
      if (e.id !== testId.current) return;
      setP(e);
      if (e.phase === 'reading' && e.elapsedMs > 0) setSamples((s) => [...s.slice(-47), e.mbps]);
    });
    void desktopBridge.speedTestStart(speedTarget.serverId, speedTarget.path, speedTarget.isFile).then((id) => (testId.current = id));
    return () => {
      off();
      void desktopBridge.speedTestCancel().catch(() => {});
    };
  }, [speedTarget, isDesktop, run]);

  const phaseText: Record<SpeedTestProgress['phase'], string> = {
    finding: tr('tools.phases.finding'),
    latency: tr('tools.phases.latency'),
    reading: tr('tools.phases.reading'),
    done: tr('tools.phases.done'),
    error: tr('tools.phases.error'),
  };
  const running = !p || p.phase === 'finding' || p.phase === 'latency' || p.phase === 'reading';
  const mbps = p?.mbps ?? 0;
  const max = Math.max(1, ...samples) * 1.15;
  const pts = samples.map((v, i) => `${((i / Math.max(1, samples.length - 1)) * 300).toFixed(1)},${(64 - (v / max) * 58).toFixed(1)}`).join(' ');
  const progress = p?.phase === 'reading' ? Math.min(1, p.elapsedMs / 6000) : p?.phase === 'done' ? 1 : 0;
  const fileName = testFileName(p?.file ?? '');

  return (
    <Sheet
      open={Boolean(speedTarget)}
      onClose={() => openSpeedTest(null)}
      width={480}
      title={<FullText text={tr('tools.speedTitle', { label: t?.label ?? '' })} />}
      subtitle={fileName ? <FullText text={fileName} /> : undefined}
      leading={
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--accent-soft)', color: 'var(--accent-ink)' }}>
          <Icon name="gauge" level="nav" size={20} />
        </span>
      }
      footer={
        <>
          <span className="t-xs flex min-w-0 flex-1 items-center gap-2 truncate" style={{ color: p?.phase === 'error' ? 'var(--err)' : 'var(--ink-3)' }}>
            {running && <span className="spinner shrink-0" style={{ width: 12, height: 12 }} />}
            <span className="truncate">{p?.phase === 'error' ? p.error : phaseText[p?.phase ?? 'finding']}</span>
          </span>
          <Button icon="rotate-cw" disabled={running} onClick={() => setRun((n) => n + 1)}>
            {tr('tools.retest')}
          </Button>
          <Button variant="primary" onClick={() => openSpeedTest(null)}>
            {tr('common.done')}
          </Button>
        </>
      }
    >
      <div className="grid grid-cols-2 gap-3 pt-1">
        <Stat
          label={tr('tools.readSpeed')}
          value={mbps > 0 ? (mbps >= 100 ? mbps.toFixed(0) : mbps.toFixed(1)) : '—'}
          unit="MB/s"
          foot={
            mbps > 0 ? (
              <>
                <span>{tr('tools.approxMbps', { mbps: Math.round(mbps * 8.39) })}</span>
                {p?.peakMbps ? <span>{tr('tools.peakMbps', { peak: p.peakMbps.toFixed(1) })}</span> : null}
              </>
            ) : null
          }
        />
        <Stat label={tr('tools.latency')} value={p && p.latencyMs > 0 ? (p.latencyMs >= 100 ? p.latencyMs.toFixed(0) : p.latencyMs.toFixed(1)) : '—'} unit="ms" />
      </div>
      <div className="mt-3 overflow-hidden rounded-[16px] px-3 pt-3 pb-2" style={{ background: 'var(--bg-canvas)', boxShadow: 'inset 0 0 0 0.5px var(--line)' }}>
        <svg viewBox="0 0 300 64" className="h-[64px] w-full" preserveAspectRatio="none">
          <defs>
            <linearGradient id="spdfill" x1="0" x2="0" y1="0" y2="1">
              <stop offset="0" stopColor="var(--accent)" stopOpacity="0.35" />
              <stop offset="1" stopColor="var(--accent)" stopOpacity="0" />
            </linearGradient>
          </defs>
          {samples.length > 1 && (
            <>
              <polygon points={`0,64 ${pts} 300,64`} fill="url(#spdfill)" />
              <polyline points={pts} fill="none" stroke="var(--accent)" strokeWidth="1.6" vectorEffect="non-scaling-stroke" />
            </>
          )}
        </svg>
        <div className="mt-2 h-[3px] overflow-hidden rounded-full" style={{ background: 'var(--line)' }}>
          <div className="h-full origin-left" style={{ background: 'var(--accent)', transform: `scaleX(${progress})`, transition: 'transform 250ms linear' }} />
        </div>
      </div>
    </Sheet>
  );
};
