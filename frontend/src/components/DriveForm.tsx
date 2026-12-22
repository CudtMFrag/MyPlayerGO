import React, { useEffect, useState } from 'react';
import { useApp } from '../context/AppStore';
import { getLocale, useT } from '../i18n';
import { desktopBridge, errorMessage } from '../lib/bridge';
import { driveMeta, fieldLabel, isSecretField } from '../lib/drives';
import { Button, PasswordField, Switch, TextField } from './ui/Primitives';
import { Select } from './ui/Select';
import { Glyph } from './icons/Icon';
import type { DriveField, DriveFormInfo, MountServer } from '../types/app';

/**
 * Signing in to a drive by filling in what OpenList's driver asks for. The
 * fields come from OpenList itself, so a drive it learns works without a new
 * version of the app; the common ones have names of ours.
 */
export const DriveForm: React.FC<{ kind: string; serverId?: string; onDone: (server: MountServer) => void }> = ({ kind, serverId = '', onDone }) => {
  const t = useT();
  const { isDesktop } = useApp();
  const [info, setInfo] = useState<DriveFormInfo | null>(null);
  const [values, setValues] = useState<Record<string, string>>({});
  const [more, setMore] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [round, setRound] = useState(0);

  useEffect(() => {
    let live = true;
    setError('');
    const mock: DriveFormInfo = { kind, driver: kind, fields: [{ name: 'username', type: 'string', default: '', options: '', required: true, help: '' }, { name: 'password', type: 'string', default: '', options: '', required: true, help: '' }], more: [{ name: 'root_folder_id', type: 'string', default: '0', options: '', required: true, help: '' }] };
    (isDesktop ? desktopBridge.driveFormOf(kind) : Promise.resolve(mock)).then((f) => live && setInfo(f)).catch((e) => live && setError(errorMessage(e)));
    return () => {
      live = false;
    };
  }, [isDesktop, kind, round]);

  const set = (name: string, v: string) => {
    setValues((s) => ({ ...s, [name]: v }));
    setError('');
  };
  const missing = info?.fields.some((f) => f.required && f.type !== 'bool' && f.type !== 'select' && !(values[f.name] ?? f.default).trim());
  const submit = async () => {
    if (busy || !info || missing) return;
    setBusy(true);
    setError('');
    try {
      if (!isDesktop) throw new Error(t('drives.failed'));
      onDone(await desktopBridge.driveSignInForm(kind, serverId, driveMeta(kind, info.driver).label, values));
    } catch (e) {
      setError(errorMessage(e));
      setBusy(false);
    }
  };

  const field = (f: DriveField, i: number) => {
    const label = fieldLabel(f);
    const value = values[f.name] ?? f.default;
    if (f.type === 'bool')
      return (
        <div key={f.name} className="col-span-2 flex items-center justify-between rounded-[10px] px-3 py-2.5" style={{ background: 'var(--ctl-base)' }}>
          <span className="t-base font-medium">{label}</span>
          <Switch size="sm" checked={value === 'true'} onChange={(on) => set(f.name, String(on))} ariaLabel={label} />
        </div>
      );
    if (f.type === 'select')
      return (
        <label key={f.name} className="block">
          <span className="field-label">{label}</span>
          <Select ariaLabel={label} value={value || f.options.split(',')[0]} onChange={(v) => set(f.name, v)} options={f.options.split(',').map((o) => ({ value: o, label: o }))} />
        </label>
      );
    const wide = /cookie|token|authorization|address/i.test(f.name) && f.name !== 'sms_code';
    // OpenList's own help is in English.
    const props = { label, value, placeholder: f.required ? undefined : t('common.optional'), hint: f.help && getLocale() !== 'zh-CN' ? f.help : undefined, onChange: (e: React.ChangeEvent<HTMLInputElement>) => set(f.name, e.target.value) };
    return (
      <div key={f.name} className={wide ? 'col-span-2' : ''}>
        {isSecretField(f) ? <PasswordField {...props} /> : <TextField {...props} {...(i === 0 ? { 'data-autofocus': true } : {})} />}
      </div>
    );
  };

  if (!info)
    return (
      <div className="flex h-[220px] flex-col items-center justify-center gap-3">
        {error ? (
          <>
            <span className="t-base" style={{ color: 'var(--err)' }}>{error}</span>
            <Button icon="rotate-cw" onClick={() => setRound((n) => n + 1)}>{t('common.retry')}</Button>
          </>
        ) : (
          <span className="drive-spin" data-plain />
        )}
      </div>
    );
  return (
    <form
      className="space-y-4 pt-1"
      onSubmit={(e) => {
        e.preventDefault();
        void submit();
      }}
    >
      <div className="grid grid-cols-2 gap-x-2.5 gap-y-3">{info.fields.map(field)}</div>
      {info.tokenUrl && (
        <div className="t-xs flex items-center gap-2" style={{ color: 'var(--ink-3)' }}>
          <span>{t('drives.tokenHint')}</span>
          <button type="button" className="font-medium underline-offset-2 hover:underline" style={{ color: 'var(--accent-ink)' }} onClick={() => void desktopBridge.openExternal(info.tokenUrl!).catch(() => {})}>
            {t('drives.getToken')}
          </button>
        </div>
      )}
      {info.more.length > 0 && (
        <div>
          <button type="button" className="t-xs flex items-center gap-1 font-medium" style={{ color: 'var(--ink-2)' }} aria-expanded={more} onClick={() => setMore((m) => !m)}>
            <span className="inline-flex" style={{ transform: more ? 'rotate(90deg)' : 'none', transition: 'transform var(--dur-2) var(--ease-out)' }}>
              <Glyph name="chevron-right" size={13} />
            </span>
            {t('drives.moreFields')}
          </button>
          <div className="drive-fold" data-open={more || undefined}>
            <div>
              <div className="grid grid-cols-2 gap-x-2.5 gap-y-3 pt-3">{info.more.map((f) => field(f, 1))}</div>
            </div>
          </div>
        </div>
      )}
      <div className="flex min-h-[36px] items-center justify-between gap-3">
        <span className="t-xs min-w-0 flex-1" style={{ color: error ? 'var(--err)' : 'var(--ink-3)' }}>
          {error || t('drives.scanHint')}
        </span>
        <Button type="submit" variant="primary" loading={busy} disabled={missing}>
          {t('drives.signIn')}
        </Button>
      </div>
    </form>
  );
};