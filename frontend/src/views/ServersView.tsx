import React, { useEffect, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useContextMenu } from '../components/ui/ContextMenu';
import { useItemMenus } from '../components/menus';
import { Button, EmptyState, IconButton } from '../components/ui/Primitives';
import { Glyph, Icon } from '../components/icons/Icon';
import { driveKind } from '../lib/drives';
import { PROTOCOLS, protocolMeta, serverType } from '../lib/servers';
import { ServerLogo, ServerLogoTile } from '../components/ServerLogo';
import type { MountServer } from '../types/app';
import { desktopBridge, type MSCounts } from '../lib/bridge';
import { useLocale, useT } from '../i18n';

/** A server's state as a small dot; hovering it tells the latency (or the error). */
export const StatusDot: React.FC<{ server: MountServer }> = ({ server }) => {
  const tr = useT();
  const s = server.status;
  const color = s === 'online' ? 'var(--ok)' : s === 'error' ? 'var(--err)' : s === 'checking' ? 'var(--accent-ink)' : 'var(--ink-4)';
  const ring = s === 'online' ? 'var(--ok-soft)' : s === 'error' ? 'var(--err-soft)' : 'transparent';
  const text = s === 'online' ? (server.latencyMs > 0 ? tr('servers.statusOnlineLatency', { ms: server.latencyMs }) : tr('servers.statusOnline')) : s === 'error' ? (server.lastError ? tr('servers.statusOfflineErr', { err: server.lastError }) : tr('servers.statusOffline')) : s === 'checking' ? tr('servers.statusChecking') : tr('servers.statusIdle');
  return (
    <span className="pointer-events-auto flex h-6 w-6 shrink-0 items-center justify-center" data-tip={text} aria-label={text}>
      <span className="status-dot" style={{ background: color, boxShadow: `0 0 0 3px ${ring}`, animation: s === 'checking' ? 'breathe 1s ease-in-out infinite' : undefined }} />
    </span>
  );
};

/** What a Jellyfin/Emby server holds, asked once per visit of the page. */
const countsCache = new Map<string, MSCounts>();
function useMSCounts(server: MountServer): MSCounts | null {
  const { isDesktop } = useApp();
  const isMS = server.protocol === 'Jellyfin' || server.protocol === 'Emby' || server.protocol === 'Plex';
  const [c, setC] = useState<MSCounts | null>(() => countsCache.get(server.id) ?? null);
  useEffect(() => {
    if (!isMS || !isDesktop || server.status === 'error') return;
    let alive = true;
    desktopBridge
      .msCounts(server.id)
      .then((r) => {
        countsCache.set(server.id, r);
        if (alive) setC(r);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [isMS, isDesktop, server.id, server.status]);
  return isMS ? c : null;
}

/** The library of a media server in numbers: 电影, 剧集, 集. */
const MediaCounts: React.FC<{ counts: MSCounts }> = ({ counts }) => {
  const tr = useT();
  const locale = useLocale();
  const parts: [number, string][] = [
    [counts.movies, tr('servers.countMovies', { count: counts.movies })],
    [counts.series, tr('servers.countSeries', { count: counts.series })],
    [counts.episodes, tr('servers.countEpisodes', { count: counts.episodes })],
    [counts.boxsets, tr('servers.countBoxsets', { count: counts.boxsets })],
    [counts.albums, tr('servers.countAlbums', { count: counts.albums })],
  ];
  const shown = parts.filter(([n]) => n > 0);
  if (!shown.length) return null;
  return (
    <div className="pointer-events-none relative flex flex-wrap items-baseline gap-x-5 gap-y-1 px-1">
      {shown.map(([n, label]) => (
        <span key={label} className="flex items-baseline gap-1">
          <span className="t-lg t-num font-semibold">{n.toLocaleString(locale)}</span>
          <span className="t-xs" style={{ color: 'var(--ink-3)' }}>
            {label}
          </span>
        </span>
      ))}
    </div>
  );
};

const ServerCard: React.FC<{ server: MountServer; index: number; onEdit: () => void; priv: boolean }> = ({ server, index, onEdit, priv }) => {
  // 隐藏敏感信息: addresses, user names and errors (which can name the host)
  // blur, and their cut-off text no longer shows in a tip.
  const hide = priv ? { 'data-sensitive': '', 'data-no-autotip': '' } : {};
  const tr = useT();
  const counts = useMSCounts(server);
  const { setNav, refreshServer, toggleServerPin, deleteServer, openSpeedTest } = useApp();
  const menu = useContextMenu();
  const menus = useItemMenus();
  const meta = protocolMeta(serverType(server));
  const drive = driveKind(server);
  const [confirmDelete, setConfirmDelete] = useState(false);
  useEffect(() => {
    if (!confirmDelete) return;
    const t = window.setTimeout(() => setConfirmDelete(false), 2600);
    return () => window.clearTimeout(t);
  }, [confirmDelete]);

  return (
    <div
      className="card anim-item group relative flex flex-col gap-3 p-4"
      style={
        {
          '--i': index,
          transition: 'transform var(--dur-2) var(--ease-spring), box-shadow var(--dur-2) var(--ease-out)',
        } as React.CSSProperties
      }
      onMouseEnter={(e) => (e.currentTarget.style.transform = 'translateY(-2px)')}
      onMouseLeave={(e) => (e.currentTarget.style.transform = '')}
      onContextMenu={(e) =>
        menu.open(e, () =>
          menus.server(server, { onOpen: () => setNav(`server:${server.id}`), onEdit, onDelete: () => deleteServer(server.id), onRefresh: () => void refreshServer(server.id) }),
        )
      }
    >
      <button type="button" className="absolute inset-0 rounded-[inherit]" aria-label={tr('servers.browseAria', { name: server.name })} onClick={() => setNav(`server:${server.id}`)} />
      <div className="pointer-events-none relative flex items-start gap-3">
        <ServerLogoTile protocol={serverType(server)} size={44} />

        <div className="min-w-0 flex-1 pt-0.5">
          <div className="flex items-center gap-2">
            <span className="t-base truncate font-semibold">{server.name}</span>
            {server.pinned && (
              <span style={{ color: 'var(--ink-3)' }} data-tip={tr('servers.pinnedTip')} className="pointer-events-auto">
                <Icon name="pin" size={13} still />
              </span>
            )}
          </div>
          <div className="t-xs mt-0.5 truncate" style={{ color: 'var(--ink-3)' }}>
            {server.remark || (drive ? tr('drives.extName') : meta.label)}
          </div>
        </div>
        <StatusDot server={server} />
      </div>

      <div className="pointer-events-none relative flex h-8 items-center gap-2 rounded-[9px] px-2.5" style={{ background: 'var(--bg-sunken)' }}>
        <span className="t-xs font-semibold" style={{ color: meta.hue }}>
          {meta.label}
        </span>
        <span className="t-xs t-mono min-w-0 flex-1 truncate" style={{ color: 'var(--ink-2)' }} {...hide}>
          {drive ? tr('drives.viaExt') : server.address.replace(/^\w+:\/\//, '')}
        </span>
      </div>

      {server.status === 'error' && server.lastError && (
        <div className="pointer-events-none relative t-xs flex items-center gap-1.5" style={{ color: 'var(--err)' }}>
          <Icon name="circle-alert" size={13} still />
          <span className="min-w-0 flex-1 truncate" {...hide}>{server.lastError}</span>
          {drive && server.needsLogin && (
            <button type="button" className="btn pointer-events-auto" data-size="sm" data-variant="primary" onClick={onEdit}>
              {tr('drives.signIn')}
            </button>
          )}
        </div>
      )}

      {counts && <MediaCounts counts={counts} />}

      <div className="relative flex items-center gap-1.5">
        <span className="pointer-events-none t-xs t-num flex min-w-0 flex-1 items-center gap-3 truncate" style={{ color: 'var(--ink-3)' }}>
          {server.username && (
            <span className="flex min-w-0 items-center gap-1 truncate">
              <Icon name="user" size={12} still />
              <span className="truncate" {...hide}>{server.username}</span>
            </span>
          )}
          {server.itemCount > 0 ? <span className="shrink-0">{tr('servers.itemsOnHome', { count: server.itemCount })}</span> : (server.libraryPaths ?? []).length ? <span className="shrink-0">{tr('servers.organizing')}</span> : null}
        </span>
        <IconButton icon="gauge" label={tr('servers.speedTest')} size="sm" onClick={() => openSpeedTest({ label: server.name, serverId: server.id, path: '/', isFile: false })} />
        <IconButton icon="pencil" label={tr('servers.editConnection')} size="sm" onClick={onEdit} />
        <IconButton icon={server.pinned ? 'pin-off' : 'pin'} label={server.pinned ? tr('servers.unpinSidebar') : tr('servers.pinSidebar')} size="sm" on={server.pinned} onClick={() => toggleServerPin(server.id)} />
        <IconButton
          icon="trash"
          label={confirmDelete ? tr('servers.confirmRemove') : tr('common.remove')}
          size="sm"
          tone="danger"
          on={confirmDelete}
          style={confirmDelete ? { background: 'var(--err)', color: '#fff' } : undefined}
          onClick={() => (confirmDelete ? deleteServer(server.id) : setConfirmDelete(true))}
        />
      </div>
    </div>
  );
};

export const ServersView: React.FC<{ onAdd: () => void; onEdit: (s: MountServer) => void }> = ({ onAdd, onEdit }) => {
  const tr = useT();
  const { servers, refreshLibrary, scanning } = useApp();
  const online = servers.filter((s) => s.status === 'online').length;
  // The eye in the corner: blur what would identify the user's servers (for
  // screenshots and screen sharing); remembered on this PC.
  const [priv, setPriv] = useState(() => localStorage.getItem('mpg.servers.private') === '1');
  const togglePriv = () => {
    const next = !priv;
    setPriv(next);
    localStorage.setItem('mpg.servers.private', next ? '1' : '0');
  };

  if (servers.length === 0) {
    return (
      <EmptyState icon="server-rack" title={tr('servers.emptyTitle')} description={tr('servers.emptyDesc')}>
        <Button variant="primary" glyph="plus" size="lg" onClick={onAdd}>
          {tr('servers.addServer')}
        </Button>
        <div className="mt-3 flex w-full flex-wrap justify-center gap-2">
          {PROTOCOLS.map((p) => (
            <span key={p.id} className="t-xs flex h-7 items-center gap-1.5 rounded-full px-3" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
              <ServerLogo protocol={p.id} size={13} still />

              {p.label}
            </span>
          ))}
        </div>
      </EmptyState>
    );
  }

  return (
    <div className="space-y-5 px-6 pt-2 pb-8">
      <div className="flex items-center justify-between gap-3">
        <div className="t-xs t-num" style={{ color: 'var(--ink-3)' }}>
          {tr('servers.summary', { total: servers.length, online })}
        </div>
        <div className="flex items-center gap-2">
          <IconButton icon={priv ? 'eye-off' : 'eye'} label={priv ? tr('servers.showPrivate') : tr('servers.hidePrivate')} tipSide="bottom" on={priv} onClick={togglePriv} />
          <IconButton icon="rotate-cw" label={tr('servers.reindexAll')} tipSide="bottom" onClick={() => void refreshLibrary()} className={scanning ? '[&_svg]:animate-[spin_1s_linear_infinite]' : ''} />
          <Button variant="primary" glyph="plus" onClick={onAdd}>
            {tr('servers.addServer')}
          </Button>
        </div>
      </div>

      <div className="grid gap-3.5" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(300px, 1fr))' }}>
        {servers.map((s, i) => (
          <ServerCard key={s.id} server={s} index={i} onEdit={() => onEdit(s)} priv={priv} />
        ))}
        <button
          type="button"
          onClick={onAdd}
          data-kubai-trigger
          className="anim-item ease-ui flex min-h-[176px] flex-col items-center justify-center gap-2.5 rounded-[var(--radius-card)] hover:bg-[var(--row-hover)]"
          style={{ '--i': servers.length, border: '1.5px dashed var(--line-strong)', color: 'var(--ink-3)' } as React.CSSProperties}
        >
          <span className="flex h-11 w-11 items-center justify-center rounded-full" style={{ background: 'var(--ctl-base)' }}>
            <Glyph name="plus" size={18} strokeWidth={1.8} />
          </span>
          <span className="t-base font-medium">{tr('servers.addServer')}</span>
        </button>
      </div>
    </div>
  );
};
