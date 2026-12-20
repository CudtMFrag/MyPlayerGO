import React, { useEffect, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { Button, IconButton } from './ui/Primitives';
import { GlidePill, useGlideHover } from './ui/Glide';
import { SmoothHeight } from './ui/SmoothHeight';
import { Icon } from './icons/Icon';
import { ServerLogoTile } from './ServerLogo';
import { ServerEditor } from './ServerEditor';
import { AccountAvatar } from './Avatar';
import { SYNC_PROTOCOLS, canHoldSync } from '../lib/syncLocation';
import type { RemoteAccount } from '../lib/bridge';
import type { DirEntry, DirListing, LocalProfile } from '../types/app';

/** A sync folder: one of the account's servers and a folder on it. */
export interface SyncFolder {
  serverId: string;
  folder: string;
}

const SUGGESTED = 'MyPlayerGO';
const FOLDER_KINDS = new Set(['folder', 'share', 'library', 'series', 'season']);

/** Just a location, for asking Go what a folder holds. */
export function folderProfile(f: SyncFolder): LocalProfile {
  return { id: '', name: '', initials: '', syncEnabled: false, syncTarget: '', lastSynced: '', syncServerId: f.serverId, syncFolder: f.folder };
}

const folderLabel = (f: string) => `/${f.replace(/^\/+|\/+$/g, '')}`;

/** Up to four accounts' avatars, overlapping. */
const AvatarStack: React.FC<{ accounts: RemoteAccount[] }> = ({ accounts }) => (
  <span className="flex shrink-0 items-center">
    {accounts.slice(0, 4).map((r, i) => (
      <span key={r.id} className="anim-pop rounded-full" style={{ marginLeft: i ? -7 : 0, boxShadow: '0 0 0 2px var(--bg-raised)', animationDelay: `${i * 40}ms` }}>
        <AccountAvatar profile={{ name: r.name, emoji: r.emoji, avatar: r.avatar, initials: r.name.slice(0, 1) }} size={22} />
      </span>
    ))}
  </span>
);

/**
 * 存到哪里 / 同步文件在哪里, in three steps that slide into one another:
 * the account's servers that can hold files (and 添加服务器…, which comes
 * back here with the new server open); the folders of one server
 * (breadcrumbs, a suggested MyPlayerGO folder, 新建文件夹, the accounts the
 * open folder already holds); then the chosen folder as a card with 更改.
 */
export const SyncFolderPicker: React.FC<{
  open: boolean;
  signIn?: boolean;
  chosen: SyncFolder | null;
  onChoose: (f: SyncFolder) => void;
  onClear: () => void;
}> = ({ open, signIn, chosen, onChoose, onClear }) => {
  const t = useT();
  const { servers, listDirectory, serverMakeFolder, accountListRemote } = useApp();
  const eligible = servers.filter(canHoldSync);
  const [stage, setStage] = useState<'servers' | 'folders' | 'chosen'>('servers');
  const [srvId, setSrvId] = useState('');
  const [path, setPath] = useState('/');
  const [listing, setListing] = useState<DirListing | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState('');
  const [here, setHere] = useState<RemoteAccount[] | null>(null);
  const [newName, setNewName] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [editor, setEditor] = useState(false);
  const seq = useRef(0);
  const listRef = useRef<HTMLDivElement | null>(null);
  const hover = useGlideHover(listRef);

  useEffect(() => {
    if (!open) return;
    setStage(chosen ? 'chosen' : 'servers');
    setNewName(null);
    setError('');
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open]);

  const srv = servers.find((s) => s.id === srvId);
  const shareList = srv?.protocol === 'SMB' && (path === '/' || path === '');
  // Where the suggested folder goes: the server's root (a share's, on SMB).
  const atBase = srv?.protocol === 'SMB' ? (listing?.crumbs.length ?? 0) === 2 : path === '/' || path === '';

  useEffect(() => {
    if (stage !== 'folders' || !srvId) return;
    const n = ++seq.current;
    setLoading(true);
    setError('');
    setHere(null);
    listDirectory(srvId, path)
      .then((l) => {
        if (n !== seq.current) return;
        setListing(l);
        setLoading(false);
        if (srv?.protocol === 'SMB' && (path === '/' || path === '')) return;
        void accountListRemote(folderProfile({ serverId: srvId, folder: path })).then((r) => n === seq.current && setHere(r));
      })
      .catch((e: unknown) => {
        if (n !== seq.current) return;
        setListing(null);
        setLoading(false);
        setError(e instanceof Error ? e.message : String(e));
      });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [stage, srvId, path]);

  const openServer = (id: string) => {
    setSrvId(id);
    setPath('/');
    setListing(null);
    setNewName(null);
    setStage('folders');
  };
  const go = (p: string) => {
    setNewName(null);
    setPath(p || '/');
  };
  const childPath = (name: string) => `${path.replace(/\/+$/, '')}/${name}`;
  const make = async (name: string) => {
    const clean = name.trim().replace(/[\\/:*?"<>|]+/g, '');
    if (!clean || !srvId) return;
    setCreating(true);
    const err = await serverMakeFolder(srvId, childPath(clean));
    setCreating(false);
    if (err) {
      setError(err);
      return;
    }
    go(childPath(clean));
  };

  const folders: DirEntry[] = (listing?.entries ?? []).filter((e) => FOLDER_KINDS.has(e.kind));
  const suggested = atBase ? folders.find((e) => e.name.toLowerCase() === SUGGESTED.toLowerCase()) : undefined;
  const ordered = suggested ? [suggested, ...folders.filter((e) => e !== suggested)] : folders;
  const offerSuggested = !loading && !error && atBase && !suggested && !shareList;

  const heading = (
    <span className="t-xs block font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
      {signIn ? t('account.syncWhereSignIn') : t('account.syncWhere')}
    </span>
  );

  let body: React.ReactNode;
  if (stage === 'chosen' && chosen) {
    const s = servers.find((x) => x.id === chosen.serverId);
    body = (
      <div className="pick-chosen anim-pop flex items-center gap-3.5 rounded-[16px] py-3 pr-3 pl-3.5">
        <ServerLogoTile protocol={s?.protocol ?? 'WebDAV'} size={40} />
        <span className="min-w-0 flex-1">
          <span className="t-base block truncate font-semibold">{s?.name ?? chosen.serverId}</span>
          <span className="t-xs t-mono mt-0.5 flex min-w-0 items-center gap-1" style={{ color: 'var(--ink-3)', userSelect: 'text' }}>
            <Icon name="folder" size={12} still />
            <span className="truncate">{folderLabel(chosen.folder)}</span>
          </span>
        </span>
        <Button
          size="sm"
          onClick={() => {
            onClear();
            if (s) {
              setSrvId(s.id);
              setPath(chosen.folder || '/');
              setStage('folders');
            } else setStage('servers');
          }}
        >
          {t('account.changeLocation')}
        </Button>
      </div>
    );
  } else if (stage === 'servers') {
    body = (
      <div key="servers" className="anim-page space-y-2.5">
        {eligible.length === 0 && (
          <div className="t-sm px-0.5" style={{ color: 'var(--ink-2)' }}>
            {t('account.syncNoServers')}
            <span className="t-xs ml-1.5" style={{ color: 'var(--ink-3)' }}>
              {t('account.syncServerKinds')}
            </span>
          </div>
        )}
        <div className="grid grid-cols-2 gap-2.5">
          {eligible.map((s, i) => (
            <button key={s.id} type="button" onClick={() => openServer(s.id)} className="pick-card anim-item flex min-w-0 items-center gap-3 rounded-[14px] p-3 text-left" style={{ '--i': i } as React.CSSProperties}>
              <ServerLogoTile protocol={s.protocol} size={38} />
              <span className="min-w-0 flex-1">
                <span className="t-base block truncate font-semibold">{s.name}</span>
                <span className="t-xs t-mono mt-0.5 block truncate" style={{ color: 'var(--ink-3)' }}>
                  {s.address}
                </span>
              </span>
            </button>
          ))}
          <button type="button" onClick={() => setEditor(true)} className="pick-card pick-add anim-item flex min-w-0 items-center gap-3 rounded-[14px] p-3 text-left" style={{ '--i': eligible.length } as React.CSSProperties}>
            <span className="flex h-[38px] w-[38px] shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--accent-soft)', color: 'var(--accent-ink)' }}>
              <Icon name="circle-plus" size={19} still />
            </span>
            <span className="t-base min-w-0 flex-1 truncate font-medium" style={{ color: 'var(--accent-ink)' }}>
              {t('account.addServer')}
            </span>
          </button>
        </div>
      </div>
    );
  } else {
    const crumbs = listing?.crumbs ?? [{ name: srv?.name ?? '', path: '/' }];
    body = (
      <div key="folders" className="anim-page pick-box overflow-hidden rounded-[16px]">
        <div className="flex h-12 items-center gap-2 px-2">
          <IconButton glyph="chevron-left" size="sm" label={t('common.back')} onClick={() => setStage('servers')} />
          <ServerLogoTile protocol={srv?.protocol ?? 'WebDAV'} size={26} />
          <div className="t-sm flex min-w-0 flex-1 items-center gap-0.5 overflow-x-auto">
            {crumbs.map((c, i, all) => {
              const last = i === all.length - 1;
              return (
                <React.Fragment key={c.path || '/'}>
                  {i > 0 && (
                    <span className="shrink-0" style={{ color: 'var(--ink-4)' }}>
                      <Icon name="chevron-right" size={12} still />
                    </span>
                  )}
                  <button type="button" disabled={last} className="pick-crumb max-w-[200px] shrink-0 truncate rounded-full px-2 py-0.5" data-last={last || undefined} onClick={() => go(c.path)}>
                    {i === 0 ? srv?.name || c.name : c.name}
                  </button>
                </React.Fragment>
              );
            })}
          </div>
        </div>
        <div ref={listRef} className="pick-list relative max-h-[248px] min-h-[148px] overflow-y-auto px-1.5 pb-1.5">
          <GlidePill {...hover} className="pick-hover" />
          {loading ? (
            <div className="browse-skel space-y-1.5 px-1 pt-1">
              {[0, 1, 2, 3].map((i) => (
                <div key={i} className="flex items-center gap-2.5 px-1.5 py-1.5">
                  <span className="skeleton h-7 w-7 rounded-[8px]" />
                  <span className="skeleton h-3 rounded-full" style={{ width: `${48 - i * 7}%` }} />
                </div>
              ))}
            </div>
          ) : error ? (
            <div className="anim-fade flex items-start gap-2 px-2.5 py-3" style={{ color: 'var(--err)' }}>
              <Icon name="circle-alert" size={16} still />
              <span className="t-xs min-w-0 flex-1" style={{ userSelect: 'text' }}>
                {error}
              </span>
            </div>
          ) : (
            <div key={path} className="relative">
              {offerSuggested && (
                <button type="button" data-glide="suggest" disabled={creating} onClick={() => void make(SUGGESTED)} className="pick-row anim-item flex w-full items-center gap-2.5 rounded-[10px] px-2 py-1.5 text-left" style={{ '--i': 0 } as React.CSSProperties}>
                  <span className="pick-icon pick-icon-accent">
                    <Icon name="folder-plus" size={16} still />
                  </span>
                  <span className="t-sm min-w-0 flex-1 truncate font-medium" style={{ color: 'var(--accent-ink)' }}>
                    {t('account.createSuggested')}
                  </span>
                  <span className="pick-badge">{t('account.suggested')}</span>
                </button>
              )}
              {ordered.map((e, i) => (
                <button key={e.path} type="button" data-glide={e.path} onClick={() => go(e.path)} className="pick-row anim-item flex w-full items-center gap-2.5 rounded-[10px] px-2 py-1.5 text-left" style={{ '--i': i + (offerSuggested ? 1 : 0) } as React.CSSProperties}>
                  <span className={`pick-icon ${e === suggested ? 'pick-icon-accent' : ''}`}>
                    <Icon name={e === suggested ? 'folder-star' : 'folder'} size={16} still />
                  </span>
                  <span className="t-sm min-w-0 flex-1 truncate">{e.name}</span>
                  {e === suggested && <span className="pick-badge">{t('account.suggested')}</span>}
                  <span className="pick-chev" style={{ color: 'var(--ink-4)' }}>
                    <Icon name="chevron-right" size={13} still />
                  </span>
                </button>
              ))}
              {ordered.length === 0 && !offerSuggested && (
                <div className="anim-fade t-sm flex flex-col items-center gap-1.5 px-3 py-6" style={{ color: 'var(--ink-3)' }}>
                  <Icon name="folder-open" size={22} still />
                  {t('account.noSubfolders')}
                </div>
              )}
            </div>
          )}
          {newName !== null && (
            <form
              className="anim-pop mx-0.5 mt-1 flex items-center gap-2 rounded-[10px] px-2 py-1.5"
              style={{ background: 'var(--bg-raised)', boxShadow: 'inset 0 0 0 1px var(--accent)' }}
              onSubmit={(e) => {
                e.preventDefault();
                void make(newName);
              }}
            >
              <span className="pick-icon pick-icon-accent">
                <Icon name="folder-plus" size={16} still />
              </span>
              <input
                data-autofocus
                autoFocus
                className="t-sm min-w-0 flex-1 bg-transparent outline-none"
                placeholder={t('account.newFolderPlaceholder')}
                value={newName}
                onChange={(e) => setNewName(e.target.value)}
                onKeyDown={(e) => e.key === 'Escape' && (e.stopPropagation(), setNewName(null))}
              />
              <Button type="submit" size="sm" variant="primary" loading={creating} disabled={!newName.trim()}>
                {t('account.create')}
              </Button>
              <IconButton glyph="x" size="sm" label={t('common.cancel')} onClick={() => setNewName(null)} />
            </form>
          )}
        </div>
        <div className="pick-foot flex h-[52px] items-center gap-2.5 px-3">
          <span className="flex min-w-0 flex-1 items-center gap-2">
            {here && here.length > 0 && <AvatarStack accounts={here} />}
            <span key={`${path}-${here?.length ?? 'x'}`} className="anim-fade t-xs min-w-0 truncate" style={{ color: here && here.length > 0 ? 'var(--ink-1)' : 'var(--ink-3)' }}>
              {shareList ? t('account.pickShare') : here === null ? (loading ? '' : t('account.readingFolder')) : here.length > 0 ? t('account.accountsHere', { n: here.length }) : t('account.noAccountsHere')}
            </span>
          </span>
          {!shareList && newName === null && (
            <Button size="sm" variant="ghost" icon="folder-plus" onClick={() => setNewName('')}>
              {t('account.newFolder')}
            </Button>
          )}
          <Button
            size="sm"
            variant="primary"
            icon="check"
            disabled={shareList || loading || Boolean(error)}
            onClick={() => {
              onChoose({ serverId: srvId, folder: path });
              setStage('chosen');
            }}
          >
            {t('account.useThisFolder')}
          </Button>
        </div>
      </div>
    );
  }

  return (
    <section className="space-y-2">
      {heading}
      <SmoothHeight>{body}</SmoothHeight>
      <ServerEditor open={editor} server={null} protocols={SYNC_PROTOCOLS} onClose={() => setEditor(false)} onSaved={(s) => openServer(s.id)} />
    </section>
  );
};
