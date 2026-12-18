import React, { useEffect, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { Sheet } from './ui/Overlay';
import { Badge, Button, PasswordField, Segmented, Switch, TextField } from './ui/Primitives';
import { Icon } from './icons/Icon';
import { AccountAvatar } from './Avatar';
import { ServerLogo } from './ServerLogo';
import type { RemoteAccount } from '../lib/bridge';
import type { HttpScheme, LocalProfile, ServerTestResult } from '../types/app';

/** The sync folder in one line: https://host:port/path. */
export function syncTargetOf(p: Partial<LocalProfile>): string {
  if (!p.syncHost) return '';
  const scheme = p.syncScheme || 'https';
  const port = p.syncPort ? `:${p.syncPort}` : '';
  const path = p.syncPath ? `/${p.syncPath.replace(/^\/+/, '')}` : '';
  return `${scheme}://${p.syncHost}${port}${path}`;
}

/** A 用户名 as Go keeps it: letters, digits, - and _ (a run of anything else as one _). */
export function cleanUsername(s: string): string {
  return s
    .trim()
    .replace(/[^\p{L}\p{N}_-]+/gu, '_')
    .slice(0, 40)
    .replace(/^[_-]+|[_-]+$/g, '');
}

/** Usernames compared as the WebDAV folder does (ignoring case). */
export const sameUsername = (a = '', b = '') => cleanUsername(a).toLowerCase() === cleanUsername(b).toLowerCase();

/** Only the WebDAV folder of an account. */
export function locationOf(p: Partial<LocalProfile>): LocalProfile {
  return {
    id: '',
    name: '',
    initials: '',
    syncEnabled: false,
    syncTarget: '',
    lastSynced: '',
    syncScheme: p.syncScheme ?? 'https',
    syncHost: p.syncHost ?? '',
    syncPort: p.syncPort,
    syncPath: p.syncPath ?? '',
    syncUser: p.syncUser ?? '',
    syncPassword: p.syncPassword ?? '',
    syncSkipTls: p.syncSkipTls,
  };
}

/** A WebDAV folder being filled in, tested and listed. */
export function useCloudFinder(open: boolean, initial: Partial<LocalProfile>) {
  const { accountTestSync, accountListRemote } = useApp();
  const [loc, setLoc] = useState<LocalProfile>(() => locationOf(initial));
  const [testing, setTesting] = useState(false);
  const [result, setResult] = useState<ServerTestResult | null>(null);
  const [remote, setRemote] = useState<RemoteAccount[]>([]);

  useEffect(() => {
    if (!open) return;
    setLoc(locationOf(initial));
    setResult(null);
    setRemote([]);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  const patch = (p: Partial<LocalProfile>) => {
    setLoc((d) => ({ ...d, ...p }));
    setResult(null);
    setRemote([]);
  };
  const test = async () => {
    setTesting(true);
    setResult(null);
    const r = await accountTestSync(loc);
    setResult(r);
    setRemote(r.ok ? await accountListRemote(loc) : []);
    setTesting(false);
  };
  return { loc, patch, testing, result, remote, test };
}

export type CloudFinder = ReturnType<typeof useCloudFinder>;

/** The WebDAV folder's fields (laid out like adding a WebDAV server) and the test's outcome. */
export const SyncLocationFields: React.FC<{ finder: CloudFinder }> = ({ finder }) => {
  const t = useT();
  const { loc, patch, result } = finder;
  return (
    <section className="space-y-3">
      <div className="flex items-center justify-between">
        <span className="t-xs font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
          {t('account.sectionSync')}
        </span>
        <Segmented<HttpScheme>
          size="sm"
          value={loc.syncScheme ?? 'https'}
          onChange={(syncScheme) => patch({ syncScheme })}
          options={[
            { value: 'http', label: 'HTTP' },
            { value: 'https', label: 'HTTPS' },
          ]}
        />
      </div>
      <div className="grid grid-cols-[1fr_112px] gap-2.5">
        <TextField
          label={t('account.host')}
          mono
          value={loc.syncHost ?? ''}
          placeholder={t('account.hostPlaceholder')}
          onChange={(e) => {
            const v = e.target.value.trim();
            const m = v.match(/^(https?):\/\/([^/:]+)(?::(\d+))?(\/.*)?$/i);
            if (m) patch({ syncScheme: m[1].toLowerCase() as HttpScheme, syncHost: m[2], syncPort: m[3] ? Number(m[3]) : undefined, syncPath: m[4] ? m[4].replace(/^\/+/, '') : loc.syncPath });
            else patch({ syncHost: e.target.value });
          }}
          hint={t('account.hostHint')}
        />
        <TextField
          label={t('account.port')}
          mono
          inputMode="numeric"
          value={loc.syncPort ? String(loc.syncPort) : ''}
          placeholder={loc.syncScheme === 'http' ? '80' : '443'}
          onChange={(e) => {
            const n = parseInt(e.target.value.replace(/\D/g, ''), 10);
            patch({ syncPort: Number.isFinite(n) && n > 0 ? Math.min(65535, n) : undefined });
          }}
          hint={t('account.portHint')}
        />
      </div>
      <TextField
        label={t('account.folder')}
        mono
        value={loc.syncPath ?? ''}
        placeholder="dav/myplayergo"
        onChange={(e) => patch({ syncPath: e.target.value })}
        leading={
          <span style={{ color: 'var(--ink-3)' }}>
            <Icon name="folder" size={15} still />
          </span>
        }
      />
      <div className="grid grid-cols-2 gap-2.5">
        <TextField label={t('account.username')} value={loc.syncUser ?? ''} placeholder={t('account.usernamePlaceholder')} onChange={(e) => patch({ syncUser: e.target.value })} />
        <PasswordField label={t('account.password')} value={loc.syncPassword ?? ''} placeholder={t('account.passwordPlaceholder')} onChange={(e) => patch({ syncPassword: e.target.value })} />
      </div>
      {loc.syncScheme === 'https' && (
        <div className="flex items-center justify-between rounded-[10px] px-3 py-2" style={{ background: 'var(--ctl-base)' }}>
          <div className="t-xs font-medium">{t('account.skipTls')}</div>
          <Switch size="sm" checked={Boolean(loc.syncSkipTls)} onChange={(syncSkipTls) => patch({ syncSkipTls })} ariaLabel={t('account.skipTls')} />
        </div>
      )}
      {loc.syncHost && (
        <div className="flex h-10 items-center gap-2.5 rounded-[12px] px-3" style={{ background: 'var(--bg-sunken)', boxShadow: 'inset 0 0 0 0.5px var(--line)' }}>
          <ServerLogo protocol="WebDAV" size={16} still />
          <span className="t-xs t-mono min-w-0 flex-1 truncate" style={{ color: 'var(--ink-1)', userSelect: 'text' }}>
            {syncTargetOf(loc)}
          </span>
        </div>
      )}
      {result && !result.ok && (
        <div className="anim-pop rounded-[12px] px-3.5 py-3" style={{ background: 'var(--err-soft)', color: 'var(--err)' }}>
          <div className="flex items-start gap-2.5">
            <Icon name="circle-alert" size={17} still />
            <div className="min-w-0 flex-1">
              <div className="t-base font-semibold">{result.message}</div>
              {result.detail && (
                <div className="t-xs t-mono mt-1" style={{ color: 'var(--ink-2)', userSelect: 'text' }}>
                  {result.detail}
                </div>
              )}
            </div>
          </div>
        </div>
      )}
    </section>
  );
};

/** 测试连接 and its badge, for a sheet's footer. */
export const FinderTestButton: React.FC<{ finder: CloudFinder; label?: string }> = ({ finder, label }) => {
  const t = useT();
  return (
    <>
      <Button icon="activity" loading={finder.testing} disabled={!finder.loc.syncHost} onClick={() => void finder.test()}>
        {finder.testing ? t('account.testing') : (label ?? t('account.testSync'))}
      </Button>
      {finder.result && <Badge tone={finder.result.ok ? 'ok' : 'err'}>{finder.result.ok ? t('account.okMs', { ms: finder.result.latencyMs }) : t('account.connectFailed')}</Badge>}
    </>
  );
};

/** An account of the folder as a row (avatar, display name, username). */
export const RemoteAccountRow: React.FC<{ r: RemoteAccount; selected?: boolean; disabledNote?: string; onClick?: () => void }> = ({ r, selected, disabledNote, onClick }) => (
  <button
    type="button"
    disabled={Boolean(disabledNote)}
    onClick={onClick}
    className="flex w-full items-center gap-3 rounded-[12px] px-3 py-2.5 text-left"
    style={{ background: selected ? 'var(--accent-soft)' : 'var(--ctl-base)', boxShadow: selected ? 'inset 0 0 0 1px var(--accent)' : undefined, opacity: disabledNote ? 0.55 : 1 }}
  >
    <AccountAvatar profile={{ name: r.name, emoji: r.emoji, avatar: r.avatar, initials: r.name.slice(0, 1) }} size={32} />
    <span className="min-w-0 flex-1">
      <span className="t-base block truncate font-medium">{r.name}</span>
      <span className="t-xs block truncate" style={{ color: 'var(--ink-3)' }}>
        {disabledNote ?? r.username}
      </span>
    </span>
    {r.hasPassword && (
      <span style={{ color: 'var(--ink-3)' }}>
        <Icon name="password" size={15} still />
      </span>
    )}
  </button>
);

/**
 * 登录云端账户: the WebDAV folder, 查找账户, an account picked (its 账户密码
 * when it has one), 登录. On a fresh install this PC's empty account becomes
 * it; when this PC already has records, Go changes nothing and the sheet
 * asks: 合并到这个账户 or 添加为新账户. onDone follows a sign-in.
 */
export const SignInSheet: React.FC<{ open: boolean; onClose: () => void; onDone?: () => void }> = ({ open, onClose, onDone }) => {
  const t = useT();
  const { activeProfile, profiles, accountSignIn, switchingAccount } = useApp();
  const finder = useCloudFinder(open, activeProfile);
  const [picked, setPicked] = useState('');
  const [pass, setPass] = useState('');
  const [error, setError] = useState('');
  const [ask, setAsk] = useState(false);
  const [busy, setBusy] = useState<'' | 'sign' | 'merge' | 'new'>('');

  useEffect(() => {
    setPicked('');
    setPass('');
    setError('');
    setAsk(false);
  }, [finder.result, open]);

  const account = finder.remote.find((r) => r.id === picked);
  const ready = Boolean(account) && (!account?.hasPassword || pass !== '');
  // What a pick or the question adds at the bottom scrolls into view.
  const tail = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    if (!picked && !ask) return;
    const id = window.setTimeout(() => tail.current?.scrollIntoView({ block: 'nearest', behavior: document.documentElement.dataset.motion === 'reduced' ? 'auto' : 'smooth' }), 60);
    return () => window.clearTimeout(id);
  }, [picked, ask]);
  const run = async (mode: '' | 'merge' | 'new') => {
    if (!account) return;
    setBusy(mode || 'sign');
    setError('');
    const r = await accountSignIn(finder.loc, account.id, pass, mode);
    setBusy('');
    if (r === 'ask') setAsk(true);
    else if (r) setError(r);
    else {
      onClose();
      onDone?.();
    }
  };

  return (
    <Sheet
      open={open}
      onClose={onClose}
      width={560}
      title={t('account.signIn')}
      footer={
        <>
          <FinderTestButton finder={finder} label={t('account.findAccounts')} />
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          {!ask && (
            <Button variant="primary" loading={busy === 'sign'} disabled={!ready || switchingAccount} onClick={() => void run('')}>
              {t('account.signInBtn')}
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-4 pt-1">
        <SyncLocationFields finder={finder} />
        {finder.result?.ok && (
          <section className="anim-pop space-y-2">
            <span className="t-xs block font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
              {t('account.pickAccount')}
            </span>
            {finder.remote.length === 0 ? (
              <div className="t-sm" style={{ color: 'var(--ink-3)' }}>
                {t('account.noRemoteAccounts')}
              </div>
            ) : (
              <div className="space-y-1.5">
                {finder.remote.map((r) => {
                  const here = profiles.some((p) => p.syncEnabled && p.syncId === r.id);
                  return (
                    <RemoteAccountRow
                      key={r.id}
                      r={r}
                      selected={picked === r.id}
                      disabledNote={here ? t('account.alreadyHere') : undefined}
                      onClick={() => {
                        setPicked(r.id);
                        setPass('');
                        setError('');
                        setAsk(false);
                      }}
                    />
                  );
                })}
              </div>
            )}
            {account?.hasPassword && !ask && (
              <form
                className="pt-1"
                onSubmit={(e) => {
                  e.preventDefault();
                  if (ready) void run('');
                }}
              >
                <PasswordField
                  data-autofocus
                  label={t('settings.account.password')}
                  value={pass}
                  invalid={Boolean(error)}
                  onChange={(e) => {
                    setPass(e.target.value);
                    setError('');
                  }}
                />
                <button type="submit" className="hidden" />
              </form>
            )}
          </section>
        )}
        {ask && account && (
          <div className="anim-pop space-y-3 rounded-[14px] px-4 py-3.5" style={{ background: 'var(--ctl-base)' }}>
            <div className="flex items-center gap-3">
              <AccountAvatar profile={{ name: account.name, emoji: account.emoji, avatar: account.avatar, initials: account.name.slice(0, 1) }} size={36} />
              <div className="t-base min-w-0 flex-1 font-medium">{t('account.signInAsk')}</div>
            </div>
            <div className="flex justify-end gap-2">
              <Button loading={busy === 'new'} disabled={busy !== ''} onClick={() => void run('new')}>
                {t('account.addAsNew')}
              </Button>
              <Button variant="primary" loading={busy === 'merge'} disabled={busy !== ''} onClick={() => void run('merge')}>
                {t('account.mergeHere')}
              </Button>
            </div>
          </div>
        )}
        {error && (
          <div className="t-xs" style={{ color: 'var(--err)', userSelect: 'text' }}>
            {error}
          </div>
        )}
        <div ref={tail} />
      </div>
    </Sheet>
  );
};

/**
 * 开启云同步 (a local account) or 更改位置 (a cloud one): the WebDAV folder,
 * tested; when it already has an account of this username the sheet asks
 * whether to merge the two, or to save this one as a new account under
 * another username. Never merges on its own.
 */
export const CloudSheet: React.FC<{ open: boolean; move: boolean; onClose: () => void }> = ({ open, move, onClose }) => {
  const t = useT();
  const { activeProfile, accountCloudEnable, switchingAccount } = useApp();
  const finder = useCloudFinder(open, activeProfile);
  const [saveAs, setSaveAs] = useState(false);
  const [newName, setNewName] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState<'' | 'new' | 'merge'>('');

  useEffect(() => {
    if (!open) return;
    setSaveAs(false);
    setError('');
    setNewName(`${activeProfile.username || cleanUsername(activeProfile.name)}_2`);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);
  useEffect(() => {
    setSaveAs(false);
    setError('');
  }, [finder.result]);

  const tested = Boolean(finder.result?.ok);
  const conflict = tested ? finder.remote.find((r) => sameUsername(r.username, activeProfile.username) && r.id !== activeProfile.syncId) : undefined;

  const run = async (mode: 'new' | 'merge', username = '') => {
    setBusy(mode);
    setError('');
    const err = await accountCloudEnable(finder.loc, mode, username);
    setBusy('');
    if (err) setError(err);
    else onClose();
  };

  return (
    <Sheet
      open={open}
      onClose={onClose}
      width={560}
      title={move ? t('account.cloudMoveTitle') : t('account.cloudEnableTitle')}
      footer={
        <>
          <FinderTestButton finder={finder} />
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          {!conflict && (
            <Button variant="primary" loading={busy === 'new' || (switchingAccount && busy !== '')} disabled={!tested} onClick={() => void run('new')}>
              {move ? t('account.cloudMoveHere') : t('account.cloudEnable')}
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-4 pt-1">
        <SyncLocationFields finder={finder} />
        {conflict && (
          <div className="anim-pop space-y-3 rounded-[14px] px-4 py-3.5" style={{ background: 'var(--ctl-base)' }}>
            <div className="flex items-center gap-3">
              <AccountAvatar profile={{ name: conflict.name, emoji: conflict.emoji, avatar: conflict.avatar, initials: conflict.name.slice(0, 1) }} size={36} />
              <div className="t-base min-w-0 flex-1 font-medium">{t('account.cloudConflict', { name: conflict.username })}</div>
            </div>
            {!saveAs ? (
              <div className="flex justify-end gap-2">
                <Button onClick={() => setSaveAs(true)}>{t('account.saveAsNew')}</Button>
                <Button variant="primary" loading={busy === 'merge'} onClick={() => void run('merge')}>
                  {t('account.merge')}
                </Button>
              </div>
            ) : (
              <form
                className="flex items-end gap-2"
                onSubmit={(e) => {
                  e.preventDefault();
                  if (cleanUsername(newName)) void run('new', newName);
                }}
              >
                <TextField data-autofocus containerClassName="min-w-0 flex-1" label={t('account.newUsername')} value={newName} onChange={(e) => setNewName(e.target.value)} />
                <Button type="submit" variant="primary" loading={busy === 'new'} disabled={!cleanUsername(newName)}>
                  {t('account.saveAsNewConfirm')}
                </Button>
              </form>
            )}
          </div>
        )}
        {error && (
          <div className="t-xs" style={{ color: 'var(--err)', userSelect: 'text' }}>
            {error}
          </div>
        )}
      </div>
    </Sheet>
  );
};
