import React, { useEffect, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { desktopBridge, errorMessage } from '../lib/bridge';
import { DRIVES, byDrive, driveMeta, type DriveMeta } from '../lib/drives';
import { Button } from './ui/Primitives';
import { Glyph, Icon } from './icons/Icon';
import type { DriveFormInfo } from '../types/app';

/** A drive's logo in a round, or a word of its name in its colour. */
export const DriveMark: React.FC<{ drive: DriveMeta; size: number }> = ({ drive, size }) => drive.logo ? (
  <span aria-hidden className="relative inline-flex shrink-0 overflow-hidden rounded-full" style={{ width: size, height: size }}>
    <img src={drive.logo} alt="" width={size} height={size} draggable={false} />
    <span className="absolute inset-0 rounded-full" style={{ boxShadow: 'inset 0 0 0 0.5px rgba(127,127,127,0.35)' }} />
  </span>
) : (
  <span
    aria-hidden
    className="flex shrink-0 items-center justify-center rounded-full font-semibold"
    style={{ width: size, height: size, background: `${drive.hue}1c`, color: drive.hue, fontSize: Math.round(size * (drive.mark.length > 2 ? 0.3 : drive.mark.length > 1 ? 0.36 : 0.44)), letterSpacing: drive.mark.length > 1 ? '-0.02em' : undefined }}
  >
    {drive.mark}
  </span>
);

const Tile: React.FC<{ drive: DriveMeta; hint: string; index: number; onClick: () => void }> = ({ drive, hint, index, onClick }) => (
  <button type="button" onClick={onClick} className="pick-card anim-item flex min-w-0 items-center gap-3 rounded-[14px] p-3 text-left" style={{ '--i': index } as React.CSSProperties}>
    <DriveMark drive={drive} size={40} />
    <span className="min-w-0">
      <span className="t-base block truncate font-semibold">{drive.label}</span>
      <span className="t-xs mt-0.5 block truncate" style={{ color: 'var(--ink-3)' }}>
        {hint}
      </span>
    </span>
  </button>
);

/** Which cloud drive to add: the ones with a sign-in of their own, then 更多网盘. */
export const DrivePicker: React.FC<{ onPick: (kind: string) => void; onMore: () => void }> = ({ onPick, onMore }) => {
  const t = useT();
  return (
    <div className="grid grid-cols-2 gap-2.5 pt-1">
      {DRIVES.map((d, i) => (
        <Tile key={d.id} drive={d} hint={t(d.how === 'qr' ? 'drives.howQr' : d.how === 'page' ? 'drives.howPage' : 'drives.howForm')} index={i} onClick={() => onPick(d.id)} />
      ))}
      <button type="button" onClick={onMore} className="pick-card pick-add anim-item flex min-w-0 items-center gap-3 rounded-[14px] p-3 text-left" style={{ '--i': DRIVES.length } as React.CSSProperties}>
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
          <Icon name="grid" size={18} still />
        </span>
        <span className="min-w-0 flex-1">
          <span className="t-base block font-semibold">{t('drives.more')}</span>
          <span className="t-xs mt-0.5 block truncate" style={{ color: 'var(--ink-3)' }}>
            {t('drives.moreHint')}
          </span>
        </span>
        <Glyph name="chevron-right" size={16} />
      </button>
    </div>
  );
};

/** 更多网盘: every other drive OpenList knows. */
export const MoreDrives: React.FC<{ onPick: (kind: string, name: string) => void }> = ({ onPick }) => {
  const t = useT();
  const { isDesktop } = useApp();
  const [list, setList] = useState<DriveFormInfo[] | null>(null);
  const [error, setError] = useState('');
  const [query, setQuery] = useState('');
  const [round, setRound] = useState(0);
  useEffect(() => {
    let live = true;
    setError('');
    const ask = isDesktop ? desktopBridge.driveForms() : Promise.resolve(['onedrive', 'googledrive', '139yun', 'wopan', 'thunder', 'pikpak', 'weiyun', 'meganz'].map((kind) => ({ kind, driver: kind, fields: [], more: [] })));
    ask.then((l) => live && setList([...(l ?? [])].sort(byDrive))).catch((e) => live && setError(errorMessage(e)));
    return () => {
      live = false;
    };
  }, [isDesktop, round]);
  const q = query.trim().toLowerCase();
  const shown = (list ?? []).map((f) => ({ f, d: driveMeta(f.kind, f.driver) })).filter(({ f, d }) => !q || d.label.toLowerCase().includes(q) || f.driver.toLowerCase().includes(q));
  return (
    <div className="space-y-3 pt-1">
      <span className="field h-9">
        <span style={{ color: 'var(--ink-3)' }}>
          <Icon name="search" size={15} still />
        </span>
        <input value={query} placeholder={t('drives.search')} aria-label={t('drives.search')} onChange={(e) => setQuery(e.target.value)} data-autofocus />
      </span>
      <div className="scroll-area -mx-1 h-[340px] px-1">
        {error ? (
          <div className="flex h-full flex-col items-center justify-center gap-3">
            <span className="t-base" style={{ color: 'var(--err)' }}>{error}</span>
            <Button icon="rotate-cw" onClick={() => setRound((n) => n + 1)}>{t('common.retry')}</Button>
          </div>
        ) : !list ? (
          <div className="flex h-full items-center justify-center"><span className="drive-spin" data-plain /></div>
        ) : shown.length === 0 ? (
          <div className="t-base flex h-full items-center justify-center" style={{ color: 'var(--ink-3)' }}>{t('drives.noMatch')}</div>
        ) : (
          <div className="grid grid-cols-2 gap-2">
            {shown.map(({ f, d }) => (
              <button key={f.driver} type="button" onClick={() => onPick(f.kind, d.label)} className="pick-card anim-fade flex min-w-0 items-center gap-2.5 rounded-[12px] px-2.5 py-2 text-left">
                <DriveMark drive={d} size={30} />
                <span className="t-base truncate font-medium">{d.label}</span>
              </button>
            ))}
          </div>
        )}
      </div>
    </div>
  );
};