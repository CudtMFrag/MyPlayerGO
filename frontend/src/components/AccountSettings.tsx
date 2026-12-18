import React, { useEffect, useState } from 'react';
import { useApp } from '../context/AppStore';
import { hasLastSynced, lastSyncedLabel, profileNameLabel, useT } from '../i18n';
import { Button, IconButton, PasswordField, SettingGroup, SettingRow, Switch } from './ui/Primitives';
import { Glyph } from './icons/Icon';
import { Sheet } from './ui/Overlay';
import { AccountAvatar } from './Avatar';
import { AccountEditor } from './AccountEditor';
import { CloudSheet } from './AccountCloud';
import type { LocalProfile } from '../types/app';

const isCloud = (p: LocalProfile) => p.syncEnabled && Boolean(p.syncHost);

/** What the 账户密码 sheet does. */
type PasswordMode = 'set' | 'change' | 'enter';

/**
 * 设置 › 账号. Until an account is made, only 创建账户 (the default account,
 * which has held everything since the first launch, gets a name). Then: the
 * active account (name, avatar, kind, sync folder, last sync or why it
 * failed, 立即同步 or 开启云同步, 编辑, 自动同步, 账户密码) and every account
 * (switch, add, remove).
 */
export const AccountSettings: React.FC = () => {
  const tr = useT();
  const { settings, profiles, activeProfile, setActiveProfileId, removeProfile, updateProfile, accountSyncNow, syncing, switchingAccount, accountSheet, setAccountSheet } = useApp();
  const [removing, setRemoving] = useState<LocalProfile | null>(null);
  const [removeCloud, setRemoveCloud] = useState(false);
  const [password, setPassword] = useState<PasswordMode | null>(null);
  const [cloudSheet, setCloudSheet] = useState(false);
  const cloud = isCloud(activeProfile);
  const named = settings.accountEnabled;
  const pw: { meta: string; mode: PasswordMode; btn: string } = !activeProfile.loginRemote
    ? { meta: tr('settings.account.passwordNone'), mode: 'set', btn: tr('settings.account.passwordSetBtn') }
    : activeProfile.loginSync
      ? { meta: tr('settings.account.passwordOn'), mode: 'change', btn: tr('settings.account.passwordChangeBtn') }
      : { meta: tr('settings.account.passwordNeed'), mode: 'enter', btn: tr('settings.account.passwordEnterBtn') };

  const editor = <AccountEditor mode={accountSheet ?? 'edit'} open={Boolean(accountSheet)} onClose={() => setAccountSheet(null)} />;

  if (!named) {
    return (
      <>
        <SettingGroup title={tr('settings.account.groupTitle')}>
          <SettingRow
            icon="user"
            label={tr('settings.account.create')}
            last
            control={
              <Button variant="primary" glyph="plus" onClick={() => setAccountSheet('create')}>
                {tr('settings.account.createBtn')}
              </Button>
            }
          />
        </SettingGroup>
        {editor}
      </>
    );
  }

  return (
    <>
      <SettingGroup title={tr('settings.account.groupTitle')}>
        <div className={`flex items-center gap-4 px-4 py-4 ${cloud ? 'hairline-b' : ''}`}>
          <AccountAvatar profile={activeProfile} size={56} />
          <div className="min-w-0 flex-1">
            <div className="t-lg truncate font-semibold">{profileNameLabel(activeProfile.name)}</div>
            {activeProfile.signature && (
              <div className="t-sm truncate" style={{ color: 'var(--ink-2)' }}>
                {activeProfile.signature}
              </div>
            )}
            <div className="t-xs mt-0.5 flex min-w-0 items-center gap-2" style={{ color: 'var(--ink-3)' }}>
              <span className="shrink-0">{cloud ? tr('account.kindCloud') : tr('account.kindLocal')}</span>
              {cloud && (
                <span className="t-mono min-w-0 truncate" style={{ userSelect: 'text' }}>
                  {activeProfile.syncTarget}
                </span>
              )}
            </div>
            {cloud && activeProfile.syncError ? (
              <div className="t-xs mt-0.5" style={{ color: 'var(--err)', userSelect: 'text' }}>
                {tr('account.syncFailed')}：{activeProfile.syncError}
              </div>
            ) : (
              cloud &&
              hasLastSynced(activeProfile.lastSynced) && (
                <div className="t-xs mt-0.5" style={{ color: 'var(--ink-3)' }}>
                  {tr('account.lastSyncedAt', { time: lastSyncedLabel(activeProfile.lastSynced) })}
                </div>
              )
            )}
          </div>
          {cloud ? (
            <Button icon="sync" loading={syncing} onClick={() => void accountSyncNow()}>
              {tr('settings.account.syncNow')}
            </Button>
          ) : (
            <Button icon="cloud" onClick={() => setCloudSheet(true)}>
              {tr('account.cloudEnable')}
            </Button>
          )}
          <Button variant="primary" icon="pencil" onClick={() => setAccountSheet('edit')}>
            {tr('settings.account.editAccount')}
          </Button>
        </div>
        {cloud && (
          <SettingRow
            icon="sync"
            label={tr('settings.account.autoSync')}
            control={<Switch checked={!activeProfile.autoSyncOff} onChange={(v) => updateProfile(activeProfile.id, { autoSyncOff: !v })} ariaLabel={tr('settings.account.autoSync')} />}
          />
        )}
        {cloud && (
          <SettingRow
            icon="password"
            label={tr('settings.account.password')}
            meta={pw.meta}
            last
            control={
              <Button size="sm" onClick={() => setPassword(pw.mode)}>
                {pw.btn}
              </Button>
            }
          />
        )}
      </SettingGroup>

      <SettingGroup
        title={tr('settings.account.accounts')}
        action={
          <Button size="sm" glyph="plus" onClick={() => setAccountSheet('add')}>
            {tr('settings.account.add')}
          </Button>
        }
      >
        {profiles.map((p, i) => {
          const active = p.id === activeProfile.id;
          return (
            <div key={p.id} className={`flex items-center gap-3 px-4 py-2.5 ${i < profiles.length - 1 ? 'hairline-b' : ''}`}>
              <button type="button" className="flex min-w-0 flex-1 items-center gap-3 text-left" disabled={switchingAccount} onClick={() => setActiveProfileId(p.id)}>
                <AccountAvatar profile={p} size={30} />
                <span className="min-w-0">
                  <span className="t-base block truncate font-medium">{profileNameLabel(p.name)}</span>
                  <span className="t-xs block truncate" style={{ color: 'var(--ink-3)' }}>
                    {isCloud(p) ? tr('account.kindCloud') : tr('account.kindLocal')}
                  </span>
                </span>
              </button>
              {active && (
                <span style={{ color: 'var(--accent)' }}>
                  <Glyph name="check" size={16} />
                </span>
              )}
              {profiles.length > 1 && (
                <IconButton
                  icon="trash"
                  label={tr('settings.account.remove')}
                  size="sm"
                  onClick={() => {
                    setRemoveCloud(false);
                    setRemoving(p);
                  }}
                />
              )}
            </div>
          );
        })}
      </SettingGroup>

      <Sheet
        open={Boolean(removing)}
        onClose={() => setRemoving(null)}
        width={440}
        leading={removing ? <AccountAvatar profile={removing} size={40} /> : undefined}
        title={tr('settings.account.removeTitle', { name: removing ? profileNameLabel(removing.name) : '' })}
        footer={
          <>
            <div className="flex-1" />
            <Button variant="ghost" onClick={() => setRemoving(null)}>
              {tr('common.cancel')}
            </Button>
            <Button
              variant="danger"
              loading={switchingAccount}
              onClick={() => {
                if (!removing) return;
                void removeProfile(removing.id, removeCloud).then((ok) => ok && setRemoving(null));
              }}
            >
              {tr('settings.account.removeConfirm')}
            </Button>
          </>
        }
      >
        <div className="space-y-3 pt-1">
          <div className="t-sm" style={{ color: 'var(--ink-2)' }}>
            {tr('settings.account.removeDesc')}
          </div>
          {removing && isCloud(removing) && removing.syncId && (
            <div className="flex items-center justify-between gap-3 rounded-[10px] px-3 py-2.5" style={{ background: 'var(--ctl-base)' }}>
              <div className="t-sm font-medium">{tr('settings.account.removeCloud')}</div>
              <Switch size="sm" checked={removeCloud} onChange={setRemoveCloud} ariaLabel={tr('settings.account.removeCloud')} />
            </div>
          )}
        </div>
      </Sheet>

      <PasswordSheet mode={password} onClose={() => setPassword(null)} />
      <CloudSheet open={cloudSheet} move={false} onClose={() => setCloudSheet(false)} />
      {editor}
    </>
  );
};

/**
 * The 账户密码: set (twice), changed (the current one, then the new one
 * twice, or removed), or entered on a PC that doesn't have it yet.
 */
const PasswordSheet: React.FC<{ mode: PasswordMode | null; onClose: () => void }> = ({ mode, onClose }) => {
  const tr = useT();
  const { accountPasswordSet, accountPasswordEnter, syncing } = useApp();
  const [current, setCurrent] = useState('');
  const [pass, setPass] = useState('');
  const [again, setAgain] = useState('');
  const [error, setError] = useState('');
  const [removing, setRemoving] = useState(false);

  useEffect(() => {
    if (!mode) return;
    setCurrent('');
    setPass('');
    setAgain('');
    setError('');
    setRemoving(false);
  }, [mode]);

  const twice = mode === 'set' || mode === 'change';
  const mismatch = twice && again !== '' && again !== pass;
  const ready = mode === 'enter' ? pass !== '' : (mode === 'set' || current !== '') && pass !== '' && again === pass;
  const submit = async (remove = false) => {
    if (remove ? !current : !ready) return;
    setRemoving(remove);
    const err = remove ? await accountPasswordSet(current, '') : mode === 'enter' ? await accountPasswordEnter(pass) : await accountPasswordSet(current, pass);
    if (err) setError(err);
    else onClose();
  };
  const title = mode === 'set' ? tr('settings.account.passwordSetTitle') : mode === 'change' ? tr('settings.account.passwordChangeTitle') : tr('settings.account.passwordEnterTitle');

  return (
    <Sheet
      open={Boolean(mode)}
      onClose={onClose}
      width={440}
      title={title}
      footer={
        <>
          {mode === 'change' && (
            <Button variant="ghost" loading={syncing && removing} disabled={!current} onClick={() => void submit(true)}>
              {tr('settings.account.passwordRemove')}
            </Button>
          )}
          <div className="flex-1" />
          <Button variant="ghost" onClick={onClose}>
            {tr('common.cancel')}
          </Button>
          <Button variant="primary" loading={syncing && !removing} disabled={!ready} onClick={() => void submit()}>
            {mode === 'enter' ? tr('common.done') : tr('common.save')}
          </Button>
        </>
      }
    >
      <form
        className="space-y-3 pt-1"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        {mode === 'change' && (
          <PasswordField
            data-autofocus
            label={tr('settings.account.passwordCurrent')}
            value={current}
            invalid={Boolean(error)}
            onChange={(e) => {
              setCurrent(e.target.value);
              setError('');
            }}
          />
        )}
        <PasswordField
          data-autofocus={mode !== 'change' || undefined}
          label={mode === 'change' ? tr('settings.account.passwordNew') : tr('settings.account.password')}
          value={pass}
          invalid={mode === 'enter' && Boolean(error)}
          onChange={(e) => {
            setPass(e.target.value);
            setError('');
          }}
          hint={mode === 'set' ? tr('settings.account.passwordHint') : undefined}
        />
        {twice && (
          <PasswordField
            label={tr('settings.account.passwordAgain')}
            value={again}
            invalid={mismatch}
            onChange={(e) => setAgain(e.target.value)}
            hint={mismatch ? tr('settings.account.passwordMismatch') : undefined}
          />
        )}
        {error && (
          <div className="t-xs" style={{ color: 'var(--err)' }}>
            {error}
          </div>
        )}
        <button type="submit" className="hidden" />
      </form>
    </Sheet>
  );
};
