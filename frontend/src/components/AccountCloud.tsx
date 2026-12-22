import React, { useEffect, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { Sheet } from './ui/Overlay';
import { Button, PasswordField, TextField } from './ui/Primitives';
import { Icon } from './icons/Icon';
import { AccountAvatar } from './Avatar';
import { SyncFolderPicker, folderProfile, type SyncFolder } from './SyncFolderPicker';
import type { RemoteAccount } from '../lib/bridge';
import type { LocalProfile, ServerTestResult } from '../types/app';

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

/** Only the folder of an account. */
export function locationOf(p: Partial<LocalProfile>): LocalProfile {
  return {
    id: '',
    name: '',
    initials: '',
    syncEnabled: false,
    syncTarget: '',
    lastSynced: '',
    syncServerId: p.syncServerId,
    syncFolder: p.syncFolder,
  };
}

/** A sync folder being chosen (a server's folder), tested and listed. */
export function useCloudFinder(open: boolean, initial: Partial<LocalProfile>) {
  const { accountTestSync, accountListRemote } = useApp();
  const startOf = (): SyncFolder | null => (initial.syncServerId ? { serverId: initial.syncServerId, folder: initial.syncFolder || '/' } : null);
  const [chosen, setChosen] = useState<SyncFolder | null>(startOf);
  const [loc, setLoc] = useState<LocalProfile>(() => locationOf(initial));
  const [testing, setTesting] = useState(false);
  const [result, setResult] = useState<ServerTestResult | null>(null);
  const [remote, setRemote] = useState<RemoteAccount[]>([]);
  const seq = useRef(0);

  const test = async (l: LocalProfile) => {
    const n = ++seq.current;
    setTesting(true);
    setResult(null);
    setRemote([]);
    const r = await accountTestSync(l);
    const list = r.ok ? await accountListRemote(l) : [];
    if (n !== seq.current) return;
    setResult(r);
    setRemote(list);
    setTesting(false);
  };
  useEffect(() => {
    if (!open) return;
    const c = startOf();
    setChosen(c);
    setLoc(c ? folderProfile(c) : locationOf({}));
    setResult(null);
    setRemote([]);
    seq.current++;
    setTesting(false);
    if (c) void test(folderProfile(c));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  const choose = (f: SyncFolder) => {
    const l = folderProfile(f);
    setChosen(f);
    setLoc(l);
    void test(l);
  };
  const clear = () => {
    seq.current++;
    setChosen(null);
    setResult(null);
    setRemote([]);
    setTesting(false);
  };
  return { loc, chosen, choose, clear, testing, result, remote };
}

export type CloudFinder = ReturnType<typeof useCloudFinder>;

/** Where the account's file goes (or is): the folder picker, then whether that folder answered. */
export const SyncLocationFields: React.FC<{ finder: CloudFinder; open: boolean; signIn?: boolean }> = ({ finder, open, signIn }) => {
  const t = useT();
  const { result, testing } = finder;
  return (
    <div className="space-y-2.5">
      <SyncFolderPicker open={open} signIn={signIn} chosen={finder.chosen} onChoose={finder.choose} onClear={finder.clear} />
      {finder.chosen && testing && (
        <div className="t-xs flex items-center gap-2 px-1" style={{ color: 'var(--ink-3)' }}>
          <Icon name="loader" size={14} still />
          {t('account.testing')}
        </div>
      )}
      {finder.chosen && result && !result.ok && (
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
    </div>
  );
};

/** An account of the folder as a row (avatar, display name, username). */
export const RemoteAccountRow: React.FC<{ r: RemoteAccount; selected?: boolean; disabledNote?: string; onClick?: () => void; index?: number }> = ({ r, selected, disabledNote, onClick, index = 0 }) => (
  <button
    type="button"
    disabled={Boolean(disabledNote)}
    onClick={onClick}
    className="pick-card anim-item flex w-full items-center gap-3 rounded-[14px] px-3 py-2.5 text-left"
    style={{ '--i': index, background: selected ? 'var(--accent-soft)' : undefined, boxShadow: selected ? 'inset 0 0 0 1.5px var(--accent)' : undefined, opacity: disabledNote ? 0.55 : 1 } as React.CSSProperties}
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
 * asks: 合并到这个账户 or 添加为新账户. onDone follows a sign-in. A folder
 * without accounts offers to create one there (onCreate gets the folder).
 */
export const SignInSheet: React.FC<{ open: boolean; onClose: () => void; onDone?: () => void; onCreate?: (loc: LocalProfile) => void }> = ({ open, onClose, onDone, onCreate }) => {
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
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>
            {t('common.cancel')}
          </Button>
          {!ask && !(onCreate && finder.result?.ok && finder.remote.length === 0) && (
            <Button variant="primary" loading={busy === 'sign'} disabled={!ready || switchingAccount} onClick={() => void run('')}>
              {t('account.signInBtn')}
            </Button>
          )}
        </>
      }
    >
      <div className="space-y-4 pt-1">
        <SyncLocationFields finder={finder} open={open} signIn />
        {finder.result?.ok && (
          <section className="anim-pop space-y-2">
            <span className="t-xs block font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
              {t('account.pickAccount')}
            </span>
            {finder.remote.length === 0 ? (
              <div className="flex items-center justify-between gap-3">
                <span className="t-sm" style={{ color: 'var(--ink-3)' }}>
                  {t('account.noRemoteAccounts')}
                </span>
                {onCreate && (
                  <Button variant="primary" onClick={() => onCreate(finder.loc)}>
                    {t('account.createHere')}
                  </Button>
                )}
              </div>
            ) : (
              <div className="space-y-1.5">
                {finder.remote.map((r, i) => {
                  const here = profiles.some((p) => p.syncEnabled && p.syncId === r.id);
                  return (
                    <RemoteAccountRow
                      key={r.id}
                      r={r}
                      index={i}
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
        <SyncLocationFields finder={finder} open={open} />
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
