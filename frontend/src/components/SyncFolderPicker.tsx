import React, { useEffect, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { Badge, Button, TextField } from './ui/Primitives';
import { Icon } from './icons/Icon';
import { ServerLogo } from './ServerLogo';
import { ServerEditor } from './ServerEditor';
import { SYNC_PROTOCOLS, canHoldSync, syncLocationLabel } from '../lib/syncLocation';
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

const rowStyle: React.CSSProperties = { background: 'var(--ctl-base)' };

/**
 * 存到哪里 / 同步文件在哪里: one of the account's servers that can hold files
 * (or 添加服务器…, which joins the list), then a folder on it — breadcrumbs,
 * 新建文件夹, a suggested MyPlayerGO folder at the top, how many accounts the
 * open folder holds — and 就用这个文件夹. Once chosen it shows as one line
 * with 更改.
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
    setNewName(null);
    setPath(childPath(clean));
  };

  const folders: DirEntry[] = (listing?.entries ?? []).filter((e) => FOLDER_KINDS.has(e.kind));
  const suggested = atBase ? folders.find((e) => e.name.toLowerCase() === SUGGESTED.toLowerCase()) : undefined;
  const ordered = suggested ? [suggested, ...folders.filter((e) => e !== suggested)] : folders;

  const heading = (
    <span className="t-xs block font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
      {signIn ? t('account.syncWhereSignIn') : t('account.syncWhere')}
    </span>
  );

  if (stage === 'chosen' && chosen) {
    const s = servers.find((x) => x.id === chosen.serverId);
    return (
      <section className="space-y-2">
        {heading}
        <div className="flex h-11 items-center gap-2.5 rounded-[12px] pl-3 pr-1.5" style={{ background: 'var(--bg-sunken)', boxShadow: 'inset 0 0 0 0.5px var(--line)' }}>
          <ServerLogo protocol={s?.protocol ?? 'WebDAV'} size={16} still />
          <span className="t-sm t-mono min-w-0 flex-1 truncate" style={{ color: 'var(--ink-1)', userSelect: 'text' }}>
            {syncLocationLabel(folderProfile(chosen), servers)}
          </span>
          <Button
            size="sm"
            variant="ghost"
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
      </section>
    );
  }

  return (
    <section className="space-y-2">
      {heading}
      {stage === 'servers' ? (
        <div className="space-y-1.5">
          {eligible.length === 0 && (
            <div className="px-1 pb-1">
              <div className="t-sm">{t('account.syncNoServers')}</div>
              <div className="t-xs" style={{ color: 'var(--ink-3)' }}>
                {t('account.syncServerKinds')}
              </div>
            </div>
          )}
          {eligible.map((s) => (
            <button key={s.id} type="button" onClick={() => openServer(s.id)} className="flex w-full items-center gap-3 rounded-[12px] px-3 py-2.5 text-left" style={rowStyle}>
              <ServerLogo protocol={s.protocol} size={20} still />
              <span className="min-w-0 flex-1">
                <span className="t-base block truncate font-medium">{s.name}</span>
                <span className="t-xs t-mono block truncate" style={{ color: 'var(--ink-3)' }}>
                  {s.address}
                </span>
              </span>
              <span style={{ color: 'var(--ink-3)' }}>
                <Icon name="chevron-right" size={15} still />
              </span>
            </button>
          ))}
          <button type="button" onClick={() => setEditor(true)} className="flex w-full items-center gap-3 rounded-[12px] px-3 py-2.5 text-left" style={{ color: 'var(--accent-ink)' }}>
            <Icon name="circle-plus" size={20} still />
            <span className="t-base font-medium">{t('account.addServer')}</span>
          </button>
        </div>
      ) : (
        <div className="overflow-hidden rounded-[14px]" style={{ boxShadow: 'inset 0 0 0 0.5px var(--line)' }}>
          <div className="flex h-10 items-center gap-1 px-1.5" style={{ background: 'var(--bg-sunken)' }}>
            <button type="button" className="btn-round" data-size="sm" data-tip={t('common.back')} onClick={() => setStage('servers')}>
              <Icon name="chevron-left" size={15} still />
            </button>
            <div className="t-xs flex min-w-0 flex-1 items-center gap-0.5 overflow-hidden">
              {(listing?.crumbs ?? [{ name: srv?.name ?? '', path: '/' }]).map((c, i, all) => (
                <React.Fragment key={c.path}>
                  {i > 0 && (
                    <span style={{ color: 'var(--ink-4)' }}>
                      <Icon name="chevron-right" size={11} still />
                    </span>
                  )}
                  <button
                    type="button"
                    className="truncate rounded-[6px] px-1.5 py-0.5"
                    style={{ color: i === all.length - 1 ? 'var(--ink-1)' : 'var(--ink-3)', fontWeight: i === all.length - 1 ? 600 : 400, maxWidth: 180 }}
                    onClick={() => setPath(c.path || '/')}
                  >
                    {i === 0 ? srv?.name || c.name : c.name}
                  </button>
                </React.Fragment>
              ))}
            </div>
          </div>
          <div className="max-h-[232px] min-h-[120px] space-y-0.5 overflow-y-auto p-1.5">
            {loading && (
              <div className="t-sm flex items-center gap-2 px-2 py-3" style={{ color: 'var(--ink-3)' }}>
                <Icon name="loader" size={15} still />
                {t('account.readingFolder')}
              </div>
            )}
            {!loading && error && (
              <div className="t-xs px-2 py-3" style={{ color: 'var(--err)', userSelect: 'text' }}>
                {error}
              </div>
            )}
            {!loading && !error && atBase && !suggested && !shareList && (
              <button type="button" disabled={creating} onClick={() => void make(SUGGESTED)} className="flex w-full items-center gap-2.5 rounded-[10px] px-2.5 py-2 text-left" style={{ color: 'var(--accent-ink)' }}>
                <Icon name="folder-plus" size={17} still />
                <span className="t-sm flex-1 font-medium">{t('account.createSuggested')}</span>
                <Badge tone="accent">{t('account.suggested')}</Badge>
              </button>
            )}
            {!loading &&
              !error &&
              ordered.map((e) => (
                <button key={e.path} type="button" onClick={() => setPath(e.path)} className="picker-row flex w-full items-center gap-2.5 rounded-[10px] px-2.5 py-2 text-left">
                  <span style={{ color: 'var(--ink-3)' }}>
                    <Icon name={e === suggested ? 'folder-star' : 'folder'} size={17} still />
                  </span>
                  <span className="t-sm min-w-0 flex-1 truncate">{e.name}</span>
                  {e === suggested && <Badge tone="accent">{t('account.suggested')}</Badge>}
                </button>
              ))}
            {!loading && !error && ordered.length === 0 && (atBase ? Boolean(suggested) || shareList : true) && (
              <div className="t-sm px-2.5 py-3" style={{ color: 'var(--ink-3)' }}>
                {t('account.noSubfolders')}
              </div>
            )}
            {newName !== null && (
              <form
                className="flex items-end gap-2 px-1 pb-1 pt-1.5"
                onSubmit={(e) => {
                  e.preventDefault();
                  void make(newName);
                }}
              >
                <TextField data-autofocus containerClassName="min-w-0 flex-1" placeholder={t('account.newFolderPlaceholder')} value={newName} onChange={(e) => setNewName(e.target.value)} />
                <Button type="submit" loading={creating} disabled={!newName.trim()}>
                  {t('account.create')}
                </Button>
              </form>
            )}
          </div>
          <div className="flex h-12 items-center gap-2 px-3" style={{ background: 'var(--bg-sunken)', boxShadow: 'inset 0 0.5px 0 var(--line)' }}>
            <span className="t-xs min-w-0 flex-1 truncate" style={{ color: here && here.length > 0 ? 'var(--ink-1)' : 'var(--ink-3)' }}>
              {shareList ? t('account.pickShare') : here === null ? '' : here.length > 0 ? t('account.accountsHere', { n: here.length }) : t('account.noAccountsHere')}
            </span>
            {!shareList && newName === null && (
              <Button size="sm" variant="ghost" icon="folder-plus" onClick={() => setNewName('')}>
                {t('account.newFolder')}
              </Button>
            )}
            <Button
              size="sm"
              variant="primary"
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
      )}
      <ServerEditor open={editor} server={null} protocols={SYNC_PROTOCOLS} onClose={() => setEditor(false)} onSaved={(s) => openServer(s.id)} />
    </section>
  );
};
