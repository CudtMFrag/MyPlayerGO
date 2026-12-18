import React, { useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { useApp } from '../context/AppStore';
import { desktopBridge, errorMessage } from '../lib/bridge';
import { ServerLogo } from '../components/ServerLogo';
import { Button, EmptyState, IconButton } from '../components/ui/Primitives';
import { GlidePill, useGlideActive, useGlideHover } from '../components/ui/Glide';
import { MSStack, useMSNav } from '../components/ms/msCore';
import { MSFavoritesPage, MSHero, MSHomeRows, MSSearchPage, libraryTypes, renderMSRoute } from '../components/ms/MSPages';
import { MSLibraryCard } from '../components/ms/MSCards';
import { useT, type MessageKey } from '../i18n';
import type { MountServer, MSHome } from '../types/app';

type Tab = 'home' | 'libraries' | 'favorites' | 'search';

const TABS: { id: Tab; labelKey: MessageKey }[] = [
  { id: 'home', labelKey: 'ms.tabs.home' },
  { id: 'libraries', labelKey: 'ms.tabs.libraries' },
  { id: 'favorites', labelKey: 'ms.tabs.favorites' },
  { id: 'search', labelKey: 'ms.tabs.search' },
];

/** The signed-in user's avatar, or their initial. */
export const MSAvatar: React.FC<{ url?: string | null; name: string; size?: number }> = ({ url, name, size = 32 }) => {
  const [broken, setBroken] = useState(false);
  return (
    <span className="ms-avatar flex shrink-0 items-center justify-center overflow-hidden rounded-full" style={{ width: size, height: size, fontSize: size * 0.42 }}>
      {url && !broken ? <img src={url} alt="" draggable={false} className="h-full w-full object-cover" onError={() => setBroken(true)} /> : (name || '?').slice(0, 1).toUpperCase()}
    </span>
  );
};

/** The home and library pages of one server, cached across visits. */
export const homeCache = new Map<string, MSHome>();

export function useHome(serverId: string) {
  const { history } = useApp();
  const [home, setHome] = useState<MSHome | null>(() => homeCache.get(serverId) ?? null);
  const [error, setError] = useState<string | null>(null);
  const [loading, setLoading] = useState(false);
  const after = history[0]?.playedAt ?? 0;
  const load = () => {
    setLoading(true);
    desktopBridge
      .msHome(serverId)
      .then((h) => {
        homeCache.set(serverId, h);
        setHome(h);
        setError(null);
      })
      .catch((e) => setError(errorMessage(e)))
      .finally(() => setLoading(false));
  };
  useEffect(() => {
    setHome(homeCache.get(serverId) ?? null);
    load();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [serverId, after]);
  return { home, error, loading, reload: load };
}

const Tabs: React.FC<{ tab: Tab; onTab: (t: Tab) => void }> = ({ tab, onTab }) => {
  const tr = useT();
  const ref = useRef<HTMLDivElement | null>(null);
  const active = useGlideActive(ref, tab);
  const hover = useGlideHover(ref);
  return (
    <div ref={ref} className="ms-tabs relative flex items-center rounded-full p-1">
      <GlidePill {...hover} style={{ background: 'var(--row-hover)', borderRadius: 9999 }} />
      <GlidePill {...active} style={{ background: 'var(--bg-raised)', boxShadow: 'var(--shadow-nav)', borderRadius: 9999 }} />
      {TABS.map((t) => (
        <button
          key={t.id}
          type="button"
          data-glide={t.id}
          onClick={() => onTab(t.id)}
          className={`relative z-[1] h-8 rounded-full px-4 text-[13px] ${tab === t.id ? 'font-semibold' : 'font-medium'}`}
          style={{ color: tab === t.id ? 'var(--ink-1)' : 'var(--ink-2)' }}
        >
          {tr(t.labelKey)}
        </button>
      ))}
    </div>
  );
};

/** Opens a library once the home has loaded (a pinned library, 查看全部). */
const OpenInitial: React.FC<{ home: MSHome | null; viewId?: string }> = ({ home, viewId }) => {
  const nav = useMSNav();
  const done = useRef(false);
  useEffect(() => {
    if (done.current || !home || !viewId) return;
    done.current = true;
    const v = home.views.find((x) => x.id === viewId);
    if (v) nav.push({ kind: 'library', serverId: home.serverId, view: v });
  }, [home, viewId, nav]);
  return null;
};

const HomeTab: React.FC<{ server: MountServer; home: MSHome | null; error: string | null; reload: () => void; onEdit: () => void }> = ({ server, home, error, reload, onEdit }) => {
  const tr = useT();
  if (!home && error)
    return (
      <EmptyState icon="circle-alert" title={tr('ms.connectError', { name: server.name })} description={error}>
        <Button variant="primary" icon="rotate-cw" onClick={reload}>
          {tr('common.retry')}
        </Button>
        <Button icon="pencil" onClick={onEdit}>
          {tr('browser.checkConnection')}
        </Button>
      </EmptyState>
    );
  if (!home)
    return (
      <div className="space-y-8 pt-1">
        <div className="skeleton mx-5 h-[420px] rounded-[22px]" />
        <div className="flex gap-4 px-6">
          {Array.from({ length: 4 }).map((_, i) => (
            <div key={i} className="skeleton aspect-video w-[290px] rounded-[var(--radius-card)]" />
          ))}
        </div>
      </div>
    );
  return (
    <div className="space-y-9 pt-1 pb-12">
      {home.featured.length > 0 && <MSHero items={home.featured} />}
      <div className="space-y-9 px-6">
        <MSHomeRows home={home} />
      </div>
    </div>
  );
};

const LibrariesTab: React.FC<{ home: MSHome | null }> = ({ home }) => {
  const tr = useT();
  const nav = useMSNav();
  if (!home) return null;
  return (
    <div className="px-6 pt-1 pb-12">
      <div className="grid gap-x-4 gap-y-6" style={{ gridTemplateColumns: 'repeat(auto-fill, minmax(280px, 1fr))' }}>
        {home.views.map((v, i) => (
          <MSLibraryCard
            key={v.id}
            item={v}
            index={i}
            caption={libraryTypes(v).includes('Series') && !libraryTypes(v).includes('Movie') ? tr('common.series') : libraryTypes(v).includes('Movie') && !libraryTypes(v).includes('Series') ? tr('common.movie') : undefined}
            onOpen={() => nav.push({ kind: 'library', serverId: home.serverId, view: v })}
          />
        ))}
      </div>
    </div>
  );
};

/**
 * A Jellyfin or Emby server, browsed as itself: its home (featured, 继续观看,
 * 接下来, newest per library), libraries with sorting and filters, series
 * with seasons and episodes, favourites and search — the server's own data,
 * with watched marks and favourites written back to it.
 */
export const MediaServerView: React.FC<{ server: MountServer; onEditServer: (s: MountServer) => void; initialView?: string }> = ({ server, onEditServer, initialView }) => {
  const tr = useT();
  const [tab, setTab] = useState<Tab>('home');
  // Bumped to close every page opened over a tab: back to the server's home.
  const [resetSeq, setResetSeq] = useState(0);
  const { home, error, loading, reload } = useHome(server.id);
  useEffect(() => setTab('home'), [server.id]);
  // The bar of tabs sits under the floating top bar: its blur extends.
  useEffect(() => {
    const main = document.querySelector('main');
    main?.style.setProperty('--chrome-extra', '52px');
    return () => {
      main?.style.removeProperty('--chrome-extra');
    };
  }, []);
  // The bar goes into the top chrome's slot (see MainApp), above the blur.
  const [slot, setSlot] = useState<HTMLElement | null>(null);
  useEffect(() => setSlot(document.getElementById('chrome-sub')), []);
  const goHome = () => {
    setTab('home');
    setResetSeq((n) => n + 1);
  };
  const onTab = (t: Tab) => {
    if (t === tab) setResetSeq((n) => n + 1);
    else setTab(t);
  };

  let body: React.ReactNode;
  if (tab === 'home')
    body = (
      <>
        <OpenInitial home={home} viewId={initialView} />
        <HomeTab server={server} home={home} error={error} reload={reload} onEdit={() => onEditServer(server)} />
      </>
    );
  else if (tab === 'libraries') body = <LibrariesTab home={home} />;
  else if (tab === 'favorites') body = <MSFavoritesPage serverId={server.id} />;
  else body = <MSSearchPage serverId={server.id} />;

  return (
    <div className="min-h-full">
      <div className="h-[52px]" aria-hidden="true" />
      {slot && createPortal(
      <div className="ms-bar mx-auto flex h-[52px] w-full max-w-[1680px] items-center gap-3 px-6">
        <div className="flex min-w-0 flex-1 items-center gap-1.5">
          <button
            type="button"
            className="ms-home-btn flex min-w-0 items-center gap-2.5 rounded-full py-1.5 pr-3 pl-2"
            data-tip={tr('ms.backToHome', { protocol: server.protocol })}
            data-tip-side="bottom"
            onClick={goHome}
          >
            <ServerLogo protocol={server.protocol} size={20} />
            <span className="t-base truncate font-semibold">{home?.serverName && home.serverName !== server.name ? home.serverName : server.protocol}</span>
          </button>
          {loading && home && <span className="spinner" style={{ width: 12, height: 12, color: 'var(--ink-3)' }} />}
        </div>
        <Tabs tab={tab} onTab={onTab} />
        <div className="flex flex-1 items-center justify-end gap-2">
          <IconButton icon="rotate-cw" label={tr('common.refresh')} tipSide="bottom" size="sm" onClick={reload} />
          <IconButton icon="pencil" label={tr('browser.editConnection')} tipSide="bottom" size="sm" onClick={() => onEditServer(server)} />
          {home && (
            <span className="flex items-center gap-2 rounded-full py-1 pr-3 pl-1" style={{ background: 'var(--ctl-base)' }} data-tip={home.user.isAdmin ? tr('ms.admin') : tr('ms.user')} data-tip-side="bottom">
              <MSAvatar url={home.user.avatarUrl} name={home.user.name} size={26} />
              <span className="t-xs max-w-[120px] truncate font-medium">{home.user.name}</span>
            </span>
          )}
        </div>
      </div>,
      slot,
      )}
      <MSStack key={`${server.id}:${tab}`} resetKey={String(resetSeq)} root={body} render={renderMSRoute} />
    </div>
  );
};
