import React, { useEffect, useRef, useState } from 'react';
import { AVATAR_EMOJI, randomIdentity, useApp, type AccountSheetMode } from '../context/AppStore';
import { t, useT } from '../i18n';
import { MenuItem, Popover, Sheet } from './ui/Overlay';
import { Button, PasswordField, Segmented, TextField } from './ui/Primitives';
import { Icon } from './icons/Icon';
import { AccountAvatar } from './Avatar';
import { ServerLogo } from './ServerLogo';
import { CloudSheet, RemoteAccountRow, SyncLocationFields, cleanUsername, useCloudFinder } from './AccountCloud';
import { isCloudAccount, syncLocationLabel } from '../lib/syncLocation';
import type { LocalProfile } from '../types/app';

/** Scales a picked image down to a small square data URL. */
function shrinkImage(file: File, size = 192): Promise<string> {
  return new Promise((resolve, reject) => {
    const img = new Image();
    const url = URL.createObjectURL(file);
    img.onload = () => {
      const c = document.createElement('canvas');
      c.width = size;
      c.height = size;
      const ctx = c.getContext('2d')!;
      const s = Math.min(img.width, img.height);
      ctx.drawImage(img, (img.width - s) / 2, (img.height - s) / 2, s, s, 0, 0, size, size);
      URL.revokeObjectURL(url);
      resolve(c.toDataURL('image/jpeg', 0.86));
    };
    img.onerror = () => {
      URL.revokeObjectURL(url);
      reject(new Error(t('account.readImageError')));
    };
    img.src = url;
  });
}

/** A new account's starting point (添加账户). */
type StartFrom = 'copy' | 'fresh';
/** 添加账户: a new local account, or one from a WebDAV folder. */
type AddKind = 'new' | 'cloud';

const SIGNATURE_MAX = 30;

const SectionLabel: React.FC<{ children: React.ReactNode }> = ({ children }) => (
  <span className="t-xs block font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
    {children}
  </span>
);

/** The account's avatar as a button: a click opens the emoji grid, 选择图片 and 移除图片. */
const AvatarPicker: React.FC<{ draft: LocalProfile; onChange: (p: Partial<LocalProfile>) => void; onPickImage: () => void }> = ({ draft, onChange, onPickImage }) => {
  const t = useT();
  const btn = useRef<HTMLButtonElement | null>(null);
  const [open, setOpen] = useState(false);
  return (
    <>
      <button ref={btn} type="button" className="avatar-pick" aria-label={t('account.changeAvatar')} aria-expanded={open} data-on={open || undefined} onClick={() => setOpen((v) => !v)}>
        <AccountAvatar profile={draft} size={84} />
        <span className="avatar-pick-badge">
          <Icon name="pencil" size={13} still />
        </span>
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={btn.current} align="center" width={320}>
        <div className="grid grid-cols-8 gap-1 p-1.5">
          {AVATAR_EMOJI.map((e) => (
            <button
              key={e}
              type="button"
              onClick={() => {
                onChange({ emoji: e, avatar: '' });
                setOpen(false);
              }}
              className="emoji-pick"
              data-on={(!draft.avatar && draft.emoji === e) || undefined}
              aria-label={e}
            >
              {e}
            </button>
          ))}
        </div>
        <div className="mx-1.5 my-1 h-px" style={{ background: 'var(--line)' }} />
        <MenuItem
          leading={<Icon name="image" size={15} still />}
          onClick={() => {
            setOpen(false);
            onPickImage();
          }}
        >
          {t('account.pickImage')}
        </MenuItem>
        {draft.avatar && (
          <MenuItem
            leading={<Icon name="trash" size={15} still />}
            danger
            onClick={() => {
              onChange({ avatar: '' });
              setOpen(false);
            }}
          >
            {t('account.removePhoto')}
          </MenuItem>
        )}
      </Popover>
    </>
  );
};

/**
 * The account sheet. 创建账户 names the default account (which keeps
 * everything) and 添加账户 makes a new local one (this one's settings
 * copied, or from scratch) or adds one 从云端添加 (downloaded as a new
 * account, never merged). Both choose the 用户名, fixed afterwards. 编辑账户
 * only edits the account itself: display name, avatar, signature, and for
 * a cloud account where it syncs (更改位置, 停止云同步); a local one can
 * 开启云同步.
 */
export const AccountEditor: React.FC<{ mode: AccountSheetMode; open: boolean; onClose: () => void; onDone?: () => void; cloudAt?: LocalProfile | null }> = ({ mode, open, onClose, onDone, cloudAt }) => {
  const t = useT();
  const { accountCloudEnable, activeProfile, profiles, servers, updateProfile, nameDefaultAccount, createProfile, switchingAccount, accountAddFromCloud, accountCloudDisable, showToast } = useApp();
  const [draft, setDraft] = useState<LocalProfile>(activeProfile);
  // The username follows the display name until it is typed in.
  const [userTyped, setUserTyped] = useState(false);
  const [startFrom, setStartFrom] = useState<StartFrom>('copy');
  const [addKind, setAddKind] = useState<AddKind>('new');
  const [picked, setPicked] = useState('');
  const [pass, setPass] = useState('');
  const [error, setError] = useState('');
  const [cloudSheet, setCloudSheet] = useState(false);
  const [stopping, setStopping] = useState(false);
  const fileRef = useRef<HTMLInputElement | null>(null);
  const finder = useCloudFinder(open && mode === 'add', activeProfile);

  useEffect(() => {
    if (!open) return;
    const r = randomIdentity();
    if (mode === 'add') {
      setDraft({ id: '', name: r.name, username: cleanUsername(r.name), initials: r.name.slice(0, 1), emoji: r.emoji, syncEnabled: false, syncTarget: '', lastSynced: '未启用' });
    } else if (mode === 'create') {
      const unnamed = !activeProfile.name || activeProfile.name === '本地档案';
      const name = unnamed ? r.name : activeProfile.name;
      setDraft({ ...activeProfile, name, username: cleanUsername(name), emoji: activeProfile.emoji || r.emoji });
    } else {
      setDraft({ ...activeProfile });
    }
    setUserTyped(false);
    setStartFrom('copy');
    setAddKind('new');
    setPicked('');
    setPass('');
    setError('');
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, mode]);
  useEffect(() => {
    setPicked('');
    setPass('');
    setError('');
  }, [finder.result]);

  const patch = (p: Partial<LocalProfile>) => {
    setDraft((d) => {
      const next = { ...d, ...p };
      if ('name' in p && !userTyped && mode !== 'edit') next.username = cleanUsername(p.name ?? '');
      return next;
    });
    setError('');
  };

  const fromCloud = mode === 'add' && addKind === 'cloud';
  const pickedAccount = finder.remote.find((r) => r.id === picked);
  const hereAlready = (id: string) => profiles.find((p) => p.syncEnabled && p.syncId === id);

  const save = async () => {
    if (fromCloud) {
      if (!pickedAccount) return;
      const err = await accountAddFromCloud(finder.loc, pickedAccount.id, pass);
      if (err) setError(err);
      else {
        onClose();
        onDone?.();
      }
      return;
    }
    const name = draft.name.trim() || randomIdentity().name;
    const next: LocalProfile = { ...draft, name, initials: name.slice(0, 1).toUpperCase(), username: cleanUsername(draft.username || name), signature: (draft.signature ?? '').trim() };
    if (mode === 'edit') {
      updateProfile(activeProfile.id, { name: next.name, initials: next.initials, emoji: next.emoji, avatar: next.avatar, signature: next.signature });
      showToast(t('account.savedToast'));
    } else if (!(mode === 'create' ? await nameDefaultAccount(next) : await createProfile(next, startFrom === 'copy'))) {
      return;
    }
    // Created from an empty sync folder (登录云端账户): it syncs there at
    // once. Should that fail, the account stays, a local one for now.
    if (mode === 'create' && cloudAt) {
      const err = await accountCloudEnable(cloudAt, 'new', '');
      if (err) showToast(t('account.createdNoSync', { reason: err }));
    }
    onClose();
    onDone?.();
  };

  const cloud = isCloudAccount(activeProfile);
  const canSave = fromCloud ? Boolean(pickedAccount) && (!pickedAccount?.hasPassword || pass !== '') : Boolean(cleanUsername(draft.username || draft.name));

  return (
    <>
      <Sheet
        open={open}
        onClose={onClose}
        width={mode === 'add' ? 560 : 460}
        title={mode === 'add' ? t('account.addTitle') : mode === 'create' ? t('account.createTitle') : t('account.editTitle')}
        footer={
          <>
            <div className="flex-1" />
            <Button variant="ghost" onClick={onClose}>
              {t('common.cancel')}
            </Button>
            <Button variant="primary" loading={switchingAccount} disabled={!canSave} onClick={() => void save()}>
              {mode === 'edit' ? t('common.save') : fromCloud ? t('account.addBtn') : mode === 'create' && cloudAt ? t('account.createAndSync') : t('account.create')}
            </Button>
          </>
        }
      >
        <div className="space-y-5 pt-1">
          {mode === 'add' && (
            <Segmented<AddKind>
              stretch
              value={addKind}
              onChange={(k) => {
                setAddKind(k);
                setError('');
              }}
              options={[
                { value: 'new', label: t('account.addNew') },
                { value: 'cloud', label: t('account.addFromCloud') },
              ]}
            />
          )}

          {fromCloud ? (
            <>
              <SyncLocationFields finder={finder} open={open && mode === 'add'} signIn />
              {finder.result?.ok && (
                <section className="anim-pop space-y-2">
                  <SectionLabel>{t('account.pickAccount')}</SectionLabel>
                  {finder.remote.length === 0 ? (
                    <div className="t-sm" style={{ color: 'var(--ink-3)' }}>
                      {t('account.noRemoteAccounts')}
                    </div>
                  ) : (
                    <div className="space-y-1.5">
                      {finder.remote.map((r, i) => {
                        const here = hereAlready(r.id);
                        return <RemoteAccountRow key={r.id} r={r} index={i} selected={picked === r.id} disabledNote={here ? t('account.alreadyHere') : undefined} onClick={() => setPicked(r.id)} />;
                      })}
                    </div>
                  )}
                  {pickedAccount?.hasPassword && (
                    <form
                      className="pt-1"
                      onSubmit={(e) => {
                        e.preventDefault();
                        if (canSave) void save();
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
            </>
          ) : (
            <>
              {/* Who the account is: the avatar (its picker on a click), then name, username, signature */}
              <section className="space-y-4">
                <div className="flex justify-center pt-1">
                  <AvatarPicker draft={draft} onChange={patch} onPickImage={() => fileRef.current?.click()} />
                  <input
                    ref={fileRef}
                    type="file"
                    accept="image/*"
                    className="hidden"
                    onChange={(e) => {
                      const f = e.target.files?.[0];
                      e.target.value = '';
                      if (f) void shrinkImage(f).then((avatar) => patch({ avatar })).catch((err) => showToast(err.message));
                    }}
                  />
                </div>
                <div className="space-y-3">
                  <TextField
                    data-autofocus={mode !== 'edit' || undefined}
                    label={t('account.displayName')}
                    value={draft.name}
                    placeholder={t('account.namePlaceholder')}
                    onChange={(e) => patch({ name: e.target.value })}
                    trailing={
                      mode !== 'edit' && (
                        <button
                          type="button"
                          tabIndex={-1}
                          aria-label={t('account.randomOne')}
                          data-tip={t('account.randomOne')}
                          onClick={() => {
                            const r = randomIdentity();
                            patch(draft.avatar ? { name: r.name } : { name: r.name, emoji: r.emoji });
                          }}
                          className="flex h-6 w-6 items-center justify-center rounded-full"
                          style={{ color: 'var(--ink-3)' }}
                        >
                          <Icon name="sparkles" size={14} still />
                        </button>
                      )
                    }
                  />
                  {mode === 'edit' ? (
                    <TextField label={t('account.accountUsername')} value={draft.username ?? ''} readOnly disabled hint={t('account.usernameFixed')} />
                  ) : (
                    <TextField
                      label={t('account.accountUsername')}
                      value={draft.username ?? ''}
                      onChange={(e) => {
                        setUserTyped(true);
                        setDraft((d) => ({ ...d, username: e.target.value }));
                      }}
                      onBlur={() => setDraft((d) => ({ ...d, username: cleanUsername(d.username ?? '') }))}
                      hint={t('account.usernameHint')}
                    />
                  )}
                  <TextField
                    label={t('account.signature')}
                    value={draft.signature ?? ''}
                    maxLength={SIGNATURE_MAX}
                    placeholder={t('account.signaturePlaceholder')}
                    onChange={(e) => patch({ signature: e.target.value })}
                  />
                </div>
              </section>

              {/* A new account: this one's settings, or the defaults */}
              {mode === 'add' && (
                <section className="space-y-3">
                  <SectionLabel>{t('account.startFrom')}</SectionLabel>
                  <Segmented<StartFrom>
                    stretch
                    value={startFrom}
                    onChange={setStartFrom}
                    options={[
                      { value: 'copy', label: t('account.copyPrefs') },
                      { value: 'fresh', label: t('account.fresh') },
                    ]}
                  />
                </section>
              )}

              {/* Where it syncs */}
              {mode === 'edit' && (
                <section className="space-y-3">
                  <SectionLabel>{t('account.cloudSection')}</SectionLabel>
                  {cloud ? (
                    <>
                      <div className="flex h-10 items-center gap-2.5 rounded-[12px] px-3" style={{ background: 'var(--bg-sunken)', boxShadow: 'inset 0 0 0 0.5px var(--line)' }}>
                        <ServerLogo protocol={servers.find((x) => x.id === activeProfile.syncServerId)?.protocol ?? 'WebDAV'} size={16} still />
                        <span className="t-xs t-mono min-w-0 flex-1 truncate" style={{ color: 'var(--ink-1)', userSelect: 'text' }}>
                          {syncLocationLabel(activeProfile, servers) || activeProfile.syncTarget}
                        </span>
                      </div>
                      <div className="flex gap-2">
                        <Button size="sm" icon="folder" onClick={() => setCloudSheet(true)}>
                          {t('account.cloudMove')}
                        </Button>
                        <Button size="sm" variant="ghost" onClick={() => setStopping(true)}>
                          {t('account.cloudStop')}
                        </Button>
                      </div>
                    </>
                  ) : (
                    <div className="flex items-center justify-between gap-3 rounded-[12px] px-3 py-2.5" style={{ background: 'var(--ctl-base)' }}>
                      <span className="t-sm" style={{ color: 'var(--ink-2)' }}>
                        {t('account.kindLocal')}
                      </span>
                      <Button size="sm" icon="cloud" onClick={() => setCloudSheet(true)}>
                        {t('account.cloudEnable')}
                      </Button>
                    </div>
                  )}
                </section>
              )}
            </>
          )}
          {error && (
            <div className="t-xs" style={{ color: 'var(--err)', userSelect: 'text' }}>
              {error}
            </div>
          )}
        </div>
      </Sheet>

      <CloudSheet open={cloudSheet} move={cloud} onClose={() => setCloudSheet(false)} />
      <Sheet
        open={stopping}
        onClose={() => setStopping(false)}
        width={440}
        title={t('account.cloudStopTitle')}
        footer={
          <>
            <div className="flex-1" />
            <Button variant="ghost" onClick={() => setStopping(false)}>
              {t('common.cancel')}
            </Button>
            <Button
              variant="primary"
              loading={switchingAccount}
              onClick={() => void accountCloudDisable(activeProfile.id).then((ok) => ok && setStopping(false))}
            >
              {t('account.cloudStop')}
            </Button>
          </>
        }
      >
        <div className="t-sm pt-1" style={{ color: 'var(--ink-2)' }}>
          {t('account.cloudStopDesc')}
        </div>
      </Sheet>
    </>
  );
};
