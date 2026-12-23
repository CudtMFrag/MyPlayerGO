import React, { useEffect, useState, useSyncExternalStore } from 'react';
import { desktopBridge, errorMessage, isMyGoDesktop, onDesktopEvent } from '../../lib/bridge';
import { getLocale, t, useT } from '../../i18n';
import type { EnhanceCaps, ExtensionItem, ExtensionProgress, HdrPreset } from '../../types/app';

/*
 * The extensions as the player windows see them: the list Go last sent
 * (null: not known yet, or the browser preview, where every feature
 * shows), the downloads in flight and their errors. Go sends the list and
 * the progress as events, so a switch flipped in Settings or a download
 * started elsewhere shows here too. 画面增强 and HDR 分析 offer their
 * download (or update) in their panels with ExtDownload.
 */

export const ENHANCE_ID = 'ext-enhance';
export const HDR_ID = 'ext-hdr-falsecolor';
export const SUBTRANS_ID = 'ext-subtitle-translate';
export const SUBSYNC_ID = 'ext-subtitle-sync';

/** obj without key. */
function without<T>(obj: Record<string, T>, key: string): Record<string, T> {
  const next = { ...obj };
  delete next[key];
  return next;
}

let list: ExtensionItem[] | null = null;
let prog: Record<string, ExtensionProgress> = {};
let errors: Record<string, string> = {};
const subs = new Set<() => void>();
let snap: { list: ExtensionItem[] | null; prog: Record<string, ExtensionProgress>; errors: Record<string, string> } = { list, prog, errors };
const notify = () => {
  snap = { list, prog, errors };
  subs.forEach((f) => f());
};

export function setExtList(l: ExtensionItem[] | null | undefined) {
  if (!l) return;
  list = l;
  notify();
}

/** The list as last known (null: not yet). */
export const extList = () => list;

let capsPromise: Promise<EnhanceCaps> | null = null;

/** The GPU's capabilities and the extension list, asked once per window and again when an extension changes. */
export function enhanceCapsOnce(fallback: () => EnhanceCaps): Promise<EnhanceCaps> {
  capsPromise ??= desktopBridge.enhanceCaps().catch(() => {
    capsPromise = null;
    return fallback();
  });
  void capsPromise.then((c) => {
    if (list === null) setExtList(c.extensions);
  });
  return capsPromise;
}

if (typeof window !== 'undefined' && isMyGoDesktop()) {
  onDesktopEvent<ExtensionItem[]>('myplayergo:extensions', (l) => {
    capsPromise = null; // NVIDIA AI 插帧 may have come or gone
    setExtList(l);
  });
  onDesktopEvent<ExtensionProgress>('myplayergo:extension-progress', (p) => {
    prog = p.phase === 'done' || p.phase === 'error' ? without(prog, p.id) : { ...prog, [p.id]: p };
    if (p.phase === 'error') errors = { ...errors, [p.id]: p.error || t('player.enhance.downloadFailed') };
    notify();
  });
}

/** The list, the downloads and their errors, live. Asks Go for the list once when nobody has yet. */
export function useExtensions() {
  useEffect(() => {
    if (list === null && isMyGoDesktop()) void enhanceCapsOnce(() => ({ gpuName: '', gpuVendor: '', adapters: [], anime4k: false, nvidiaVsr: false, nvidiaHdr: false, intelVsr: false, hwNote: '', current: {} as EnhanceCaps['current'], extensions: null })).catch(() => {});
  }, []);
  return useSyncExternalStore(
    (f) => {
      subs.add(f);
      return () => subs.delete(f);
    },
    () => snap,
  );
}

/** What the player can do with an extension: 'ok', 'missing', 'outdated', or 'unknown' (list not known: show the feature). */
export function extState(l: ExtensionItem[] | null, id: string): 'ok' | 'missing' | 'outdated' | 'unknown' {
  if (!l) return 'unknown';
  const x = l.find((i) => i.id === id);
  if (!x?.installed) return 'missing';
  return x.outdated ? 'outdated' : 'ok';
}

/** Downloads (or updates) an extension; progress arrives as events. */
export function installExt(id: string) {
  if (prog[id]) return;
  prog = { ...prog, [id]: { id, phase: 'download', bytes: 0, total: 0 } };
  errors = without(errors, id);
  notify();
  desktopBridge
    .extensionInstall(id)
    .then((l) => setExtList(l))
    .catch((err) => {
      errors = { ...errors, [id]: errorMessage(err) };
    })
    .finally(() => {
      prog = without(prog, id);
      notify();
    });
}

/** An extension isn't installed (or needs its update): one line, a button, then its progress. */
export const ExtDownload: React.FC<{ id: string; text: string; update?: boolean }> = ({ id, text, update }) => {
  const tr = useT();
  const { list: l, prog: all, errors: errs } = useExtensions();
  const p = all[id] ?? null;
  const error = errs[id] ?? '';
  // A page opened mid-download picks up its progress.
  useEffect(() => {
    if (!isMyGoDesktop()) return;
    void desktopBridge
      .extensionStatus(id)
      .then((s) => {
        if (s.phase && s.phase !== 'done' && s.phase !== 'error' && !prog[id]) {
          prog = { ...prog, [id]: s };
          notify();
        }
      })
      .catch(() => {});
  }, [id]);
  const size = l?.find((x) => x.id === id)?.size ?? '';
  const pct = p && p.total > 0 ? Math.min(100, Math.round((p.bytes / p.total) * 100)) : 0;
  const label = !p ? '' : p.phase === 'verify' ? tr('player.enhance.phaseVerify') : p.phase === 'extract' ? tr('player.enhance.phaseExtract') : tr('player.enhance.phaseDownloadPct', { pct });
  return (
    <div className="space-y-2.5">
      <div className="flex items-center justify-between gap-3">
        <div className="t-xs min-w-0 text-white/55">{text}</div>
        {p ? (
          <span className="t-xs t-num shrink-0 text-white/75">{label}</span>
        ) : (
          <button
            type="button"
            onClick={() => installExt(id)}
            className="ease-ui shrink-0 rounded-full px-3 py-1 text-[12px] font-medium text-white hover:bg-white/20"
            style={{ background: 'rgba(255,255,255,0.12)' }}
          >
            {update ? tr('player.enhance.updateExt') : size ? tr('player.enhance.downloadExt', { size }) : tr('common.download')}
          </button>
        )}
      </div>
      {p && (
        <div className="h-1 overflow-hidden rounded-full" style={{ background: 'rgba(255,255,255,0.1)' }}>
          <div className="h-full rounded-full bg-white/70" style={{ width: `${p.phase === 'download' ? pct : 100}%`, transition: 'width 160ms linear' }} />
        </div>
      )}
      {error && !p && (
        <div className="t-xs leading-[1.6]" style={{ color: 'rgba(255,200,120,0.85)' }}>
          {error}
        </div>
      )}
    </div>
  );
};

/* ---------- HDR mapping presets ---------- */

/** The installed mapping presets (read again when an extension comes or
 * goes; none is published at the moment). */
export function useHdrPresets(): HdrPreset[] {
  const { list: l } = useExtensions();
  const key = (l ?? []).map((e) => `${e.id}:${extState(l, e.id)}`).join('|');
  const [presets, setPresets] = useState<HdrPreset[]>([]);
  useEffect(() => {
    if (!isMyGoDesktop()) return;
    let live = true;
    void desktopBridge
      .hdrPresets()
      .then((ps) => live && setPresets(ps ?? []))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [key]);
  return presets;
}

/** A preset's name in the UI's language. */
export const presetName = (p: HdrPreset) => (getLocale() === 'en-US' && p.nameEn ? p.nameEn : p.name);
