import React, { startTransition, useEffect, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { lastSyncedLabel, profileNameLabel, useT } from '../i18n';

/** "2026-12-18 07:05" as 刚刚同步 / 5 分钟前同步 / 今天 07:05 同步 / 昨天同步 / 12月3日同步. */
function relativeSynced(val: string, t: ReturnType<typeof useT>): string {
  if (val === '刚刚') return t('account.syncedJustNow');
  const m = /^(\d{4})-(\d{2})-(\d{2})[ T](\d{2}):(\d{2})/.exec(val);
  if (!m) return t('account.syncedAt', { time: val });
  const d = new Date(+m[1], +m[2] - 1, +m[3], +m[4], +m[5]);
  const mins = Math.floor((Date.now() - d.getTime()) / 60000);
  if (mins < 1) return t('account.syncedJustNow');
  if (mins < 60) return t('account.syncedMinutes', { n: mins });
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  const day = new Date(d);
  day.setHours(0, 0, 0, 0);
  const days = Math.round((today.getTime() - day.getTime()) / 86400000);
  if (days === 0) return t('account.syncedToday', { time: `${m[4]}:${m[5]}` });
  if (days === 1) return t('account.syncedYesterday');
  return t('account.syncedDate', { month: +m[2], day: +m[3] });
}
import { Glyph, Icon, type IconName } from './icons/Icon';
import { GlidePill, useGlideActive, useGlideHover } from './ui/Glide';
import { IconButton } from './ui/Primitives';
import { MenuItem, Popover } from './ui/Overlay';
import { ServerLogo } from './ServerLogo';
import { AccountAvatar } from './Avatar';
import { NowPlayingCard } from './NowPlayingCard';
import { useContextMenu, type MenuEntry } from './ui/ContextMenu';
import { useItemMenus } from './menus';
import { DownloadRing } from './DownloadControls';
import { getDesktopPlatform } from '../lib/bridge';
import { downloadsSummary, useDownloadSelect } from '../lib/downloads';
import type { MainNavId, MountServer } from '../types/app';
import logoDark from '../assets/brand/logo-dark.png';
import logoLight from '../assets/brand/logo-light.png';
import { isCloudAccount } from '../lib/syncLocation';
import { useSidebarReorder } from './sidebarReorder';

interface SidebarProps {
  onEditServer: (s: MountServer) => void;
}

/** The app's logo in the theme's variant, as macOS icons do: the light
 * (white) icon in the light theme, the dark one in the dark theme. */
export const BrandMark: React.FC<{ size?: number; tilt?: boolean }> = ({ size = 36, tilt = false }) => (
  <span className={`brand-mark relative flex shrink-0${tilt ? ' brand-tilt' : ''}`} style={{ width: size, height: size }} aria-hidden="true">
    <img src={logoLight} alt="" draggable={false} className="brand-for-light h-full w-full" />
    <img src={logoDark} alt="" draggable={false} className="brand-for-dark h-full w-full" />
  </span>
);

/** 下载's right side: a small ring of the progress while downloads run, else how many are done. */
const DownloadsNavMark: React.FC = () => {
  const t = useT();
  const mark = useDownloadSelect((s) => {
    const sum = downloadsSummary(s);
    return sum.running ? `run:${Math.round(sum.progress * 60)}` : `done:${sum.done}`;
  });
  const [kind, n] = mark.split(':');
  if (kind === 'run') {
    return (
      <span className="dl-nav-ring flex h-[13px] w-[13px] shrink-0 items-center justify-center" data-tip={t('downloads.downloadingTip', { pct: `${Math.floor((Number(n) / 60) * 100)}%` })} data-tip-side="right">
        <DownloadRing size={13} stroke={2} progress={Number(n) / 60} phase="downloading" />
      </span>
    );
  }
  return Number(n) > 0 ? (
    <span className="t-xs t-num" style={{ color: 'var(--ink-3)' }}>
      {n}
    </span>
  ) : null;
};

export const Sidebar: React.FC<SidebarProps> = ({ onEditServer }) => {
  const t = useT();
  const {
    nav,
    setNav,
    sidebarCollapsed,
    setSidebarCollapsed,
    servers,
    shortcuts,
    profiles,
    activeProfile,
    setActiveProfileId,
    setAccountSheet,
    favoriteIds,
    history,
    pins,
    sidebarOrder,
    saveSidebarOrder,
    removeShortcut,
    deleteServer,
    refreshServer,
    settings,
  } = useApp();
  const menu = useContextMenu();
  const menus = useItemMenus();

  const listRef = useRef<HTMLDivElement | null>(null);
  const footRef = useRef<HTMLDivElement | null>(null);
  // The selection moves at once; the page it opens renders as a transition,
  // so drawing it doesn't stall the highlight's slide (it jumped there).
  const [pendingNav, setPendingNav] = useState<MainNavId | null>(null);
  useEffect(() => setPendingNav(null), [nav]);
  const shownNav = pendingNav ?? nav;
  const go = (id: MainNavId) => {
    if (id === nav) return;
    setPendingNav(id);
    startTransition(() => setNav(id));
  };
  // The logo leans toward the pointer (as iOS's widget gallery does).
  const onBrandMove = (e: React.PointerEvent<HTMLElement>) => {
    const el = e.currentTarget.querySelector<HTMLElement>('.brand-tilt');
    if (!el) return;
    const r = el.getBoundingClientRect();
    const x = Math.max(-1, Math.min(1, (e.clientX - r.left - r.width / 2) / (r.width / 2)));
    const y = Math.max(-1, Math.min(1, (e.clientY - r.top - r.height / 2) / (r.height / 2)));
    el.style.setProperty('--tx', x.toFixed(3));
    el.style.setProperty('--ty', y.toFixed(3));
  };
  const onBrandLeave = (e: React.PointerEvent<HTMLElement>) => {
    const el = e.currentTarget.querySelector<HTMLElement>('.brand-tilt');
    el?.style.setProperty('--tx', '0');
    el?.style.setProperty('--ty', '0');
  };
  const profileBtn = useRef<HTMLButtonElement | null>(null);
  const [profileOpen, setProfileOpen] = useState(false);
  // "5 分钟前同步" ages: redraw once a minute while syncing is on.
  const [, setMinute] = useState(0);
  const cloudOn = isCloudAccount(activeProfile);
  useEffect(() => {
    if (!cloudOn) return;
    const id = window.setInterval(() => setMinute((n) => n + 1), 60000);
    return () => window.clearInterval(id);
  }, [cloudOn]);

  // The pinned servers and folders in the user's order (items it doesn't
  // name follow, in their lists' order); 网络文件夹 and local folders mix.
  const rank = new Map(sidebarOrder.map((k, i) => [k, i]));
  const ordered = <T,>(list: T[], key: (x: T) => string) =>
    list
      .map((x, i) => ({ x, i, r: rank.get(key(x)) ?? Number.POSITIVE_INFINITY }))
      .sort((a, b) => a.r - b.r || a.i - b.i)
      .map((e) => e.x);
  const pinned = ordered(
    servers.filter((s) => s.pinned),
    (s) => `server:${s.id}`,
  );
  type FolderItem = { key: string; pin?: (typeof pins)[number]; sc?: (typeof shortcuts)[number] };
  const folders = ordered<FolderItem>(
    [...pins.map((p) => ({ key: `pin:${p.id}`, pin: p })), ...shortcuts.map((sc) => ({ key: `shortcut:${sc.id}`, sc }))],
    (f) => f.key,
  );
  const serverKeys = pinned.map((s) => `server:${s.id}`);
  const folderKeys = folders.map((f) => f.key);
  const orderKey = [...serverKeys, ...folderKeys].join('|');
  const commitOrder = (group: string, keys: string[]) => saveSidebarOrder(group === 'servers' ? [...keys, ...folderKeys] : [...serverKeys, ...keys]);
  const reorderProps = useSidebarReorder(listRef, commitOrder);
  // 上移 / 下移 / 移到最前, for those who don't drag (and the keyboard).
  const moveEntries = (group: 'servers' | 'folders', key: string): MenuEntry[] => {
    const keys = group === 'servers' ? serverKeys : folderKeys;
    const i = keys.indexOf(key);
    const move = (to: number) => {
      const next = keys.slice();
      next.splice(i, 1);
      next.splice(to, 0, key);
      commitOrder(group, next);
    };
    if (keys.length < 2) return [];
    return [
      { type: 'sep' },
      { label: t('nav.moveTop'), icon: 'chevron-up', disabled: i <= 0, onSelect: () => move(0) },
      { label: t('nav.moveUp'), icon: 'arrow-up', disabled: i <= 0, onSelect: () => move(i - 1) },
      { label: t('nav.moveDown'), icon: 'arrow-down', disabled: i >= keys.length - 1, onSelect: () => move(i + 1) },
    ];
  };
  const collapsed = sidebarCollapsed;
  const isMac = getDesktopPlatform() === 'darwin';

  const listActive = useGlideActive(listRef, shownNav === 'settings' ? null : shownNav, [collapsed, orderKey]);
  const listHover = useGlideHover(listRef);
  const footActive = useGlideActive(footRef, shownNav === 'settings' ? 'settings' : null, [collapsed]);
  const footHover = useGlideHover(footRef);

  const item = (id: MainNavId, label: string, icon: IconName | React.ReactNode, trailing?: React.ReactNode, color?: string, ctx?: () => MenuEntry[]) => {
    const glyph = (size: number, c?: string) => (typeof icon === 'string' ? <Icon name={icon as IconName} level="nav" size={size} color={c} /> : icon);
    const active = shownNav === id;
    const onContextMenu = ctx ? (e: React.MouseEvent) => menu.open(e, ctx) : undefined;
    if (collapsed) {
      return (
        <div key={id} className="flex justify-center py-[3px]">
          <button
            type="button"
            data-glide={id}
            data-tip={label}
            data-tip-side="right"
            data-kubai-trigger
            aria-current={active ? 'page' : undefined}
            onClick={() => go(id)}
            onContextMenu={onContextMenu}
            className="app-no-drag relative z-[1] flex h-10 w-10 items-center justify-center rounded-full"
            style={{
              color: active ? 'var(--accent-ink)' : 'var(--ink-2)',
              transition: 'color var(--dur-2) var(--ease-out), transform var(--dur-2) var(--ease-spring)',
            }}
          >
            {glyph(20, active ? undefined : color)}
          </button>
        </div>
      );
    }
    return (
      <button
        key={id}
        type="button"
        data-glide={id}
        data-kubai-trigger
        aria-current={active ? 'page' : undefined}
        onClick={() => go(id)}
        onContextMenu={onContextMenu}
        className="app-no-drag relative z-[1] flex h-[38px] w-full items-center gap-3 rounded-[11px] px-3 text-left"
        style={{ color: active ? 'var(--ink-1)' : 'var(--ink-2)', transition: 'color var(--dur-2) var(--ease-out)' }}
      >
        <span style={{ color: active ? 'var(--accent-ink)' : color }}>
          {glyph(19)}
        </span>
        <span className={`t-base min-w-0 flex-1 truncate ${active ? 'font-semibold' : 'font-medium'}`}>{label}</span>
        {trailing}
      </button>
    );
  };

  const count = (n: number) =>
    n > 0 ? (
      <span className="t-xs t-num" style={{ color: 'var(--ink-3)' }}>
        {n}
      </span>
    ) : undefined;

  const section = (title: string) =>
    collapsed ? (
      <div className="mx-auto my-2 h-px w-6" style={{ background: 'var(--line)' }} />
    ) : (
      <div className="mt-5 mb-1 flex h-7 items-center pl-3">
        <span className="t-xs font-semibold tracking-[0.04em]" style={{ color: 'var(--ink-3)' }}>
          {title}
        </span>
      </div>
    );
  return (
    <aside
      className="relative flex h-full shrink-0 flex-col"
      style={{
        width: collapsed ? 76 : 240,
        transition: 'width var(--dur-3) var(--ease-out)',
      }}
    >
      {/* Traffic-light clearance on macOS; collapses to 0 in fullscreen. */}
      {isMac && (
        <div
          className="app-drag shrink-0"
          style={{ height: 'var(--mygo-titlebar-controls-bottom, 0px)' }}
        />
      )}
      {/* Brand */}
      <div className={`app-drag flex shrink-0 items-center ${isMac ? 'h-[50px]' : 'h-[58px]'} ${collapsed ? 'justify-center' : 'justify-between pr-3 pl-3.5'}`}>
        {!collapsed && (
          <button type="button" onClick={() => go('home')} onPointerMove={onBrandMove} onPointerLeave={onBrandLeave} className="brand-btn app-no-drag flex min-w-0 items-center gap-3 rounded-[10px] py-1 pr-2 pl-0.5">
            <BrandMark size={36} tilt />
            <span className="truncate text-[16.5px] leading-none font-semibold tracking-[-0.025em]" style={{ color: 'var(--ink-1)' }}>
              MyPlayerGO
            </span>
          </button>
        )}
        <IconButton
          icon="sidebar"
          label={collapsed ? t('nav.expandSidebar') : t('nav.collapseSidebar')}
          size="sm"
          tone="ghost"
          tipSide={collapsed ? 'right' : 'bottom'}
          onClick={() => setSidebarCollapsed(!collapsed)}
        />
      </div>

      {/* Navigation */}
      {/* The scrollbar's gutter is always kept (it stands in for the right
          padding), so a long list doesn't narrow the rows when it appears. */}
      <div className="scroll-area side-scroll min-h-0 flex-1">
        <div ref={listRef} className={`relative pb-3 ${collapsed ? 'pr-0 pl-2' : 'pr-1 pl-3'}`}>
          <GlidePill {...listHover} className="rounded-[11px]" style={{ background: 'var(--row-hover)', borderRadius: collapsed ? 9999 : 11 }} />
          <GlidePill
            {...listActive}
            instant
            className="rounded-[11px]"
            style={{
              background: collapsed ? 'var(--accent-soft-strong)' : 'var(--bg-raised)',
              boxShadow: collapsed ? 'none' : 'var(--shadow-nav)',
              borderRadius: collapsed ? 9999 : 11,
            }}
          />
          <div className="space-y-[2px]">
            {item('home', t('nav.home'), 'home')}
            {item('servers', t('nav.servers'), 'server-rack', count(servers.length))}
            {item('history', t('nav.history'), 'history', count(history.length))}
            {item('favorites', t('nav.favorites'), 'heart', count(favoriteIds.size))}
            {item('downloads', t('nav.downloads'), 'download', <DownloadsNavMark />)}
            {item('iptv', t('iptv.nav'), 'tv')}
            {/* 搜索 lives in the top bar (Ctrl K); restore this line to list it here again. */}
            {/* {item('search', t('nav.search'), 'search')} */}
          </div>

          {/* Network shares: the servers the user pinned; no placeholder when empty. */}
          {pinned.length > 0 && (
            <>
              {section(t('nav.networkShares'))}
              <div className="space-y-[2px]">
                {pinned.map((srv) => (
                  <div key={srv.id} {...reorderProps('servers', `server:${srv.id}`)}>
                    {item(
                    `server:${srv.id}`,
                    srv.name,
                    <ServerLogo protocol={srv.protocol} size={collapsed ? 20 : 19} />,
                    <span
                      className="h-[7px] w-[7px] shrink-0 rounded-full"
                      title={srv.status === 'error' ? srv.lastError : undefined}
                      style={{
                        background: srv.status === 'online' ? 'var(--ok)' : srv.status === 'error' ? 'var(--err)' : 'var(--ink-4)',
                        boxShadow: srv.status === 'online' ? '0 0 0 3px var(--ok-soft)' : undefined,
                        animation: srv.status === 'checking' ? 'breathe 1.2s ease-in-out infinite' : undefined,
                      }}
                    />,
                    undefined,
                    () => [
                      ...menus.server(srv, {
                        onOpen: () => setNav(`server:${srv.id}`),
                        onEdit: () => onEditServer(srv),
                        onDelete: () => deleteServer(srv.id),
                        onRefresh: () => void refreshServer(srv.id),
                      }),
                      ...moveEntries('servers', `server:${srv.id}`),
                    ],
                    )}
                  </div>
                ))}
              </div>
            </>
          )}

          {/* Folder bookmarks: pinned folders of any source, and local folders. */}
          {folders.length > 0 && (
            <>
              {section(t('nav.folderFavorites'))}
              <div className="space-y-[2px]">
                {folders.map(({ key, pin: p, sc }) => (
                  <div key={key} {...reorderProps('folders', key)}>
                    {p
                      ? item(`pin:${p.id}`, p.name, 'folder-star', undefined, undefined, () =>
                          menus.folder({ kind: p.kind, serverId: p.serverId, path: p.path, name: p.name, open: () => setNav(`pin:${p.id}`) }, moveEntries('folders', key).slice(1)),
                        )
                      : sc &&
                        item(`shortcut:${sc.id}`, sc.name, 'folder', count(sc.itemCount), undefined, () =>
                          menus.folder({ kind: 'shortcut', serverId: sc.id, path: '/', name: sc.name, open: () => setNav(`shortcut:${sc.id}`) }, [
                            { label: t('nav.removeFolder'), icon: 'trash', danger: true, onSelect: () => removeShortcut(sc.id) },
                            ...moveEntries('folders', key),
                          ]),
                        )}
                  </div>
                ))}
              </div>
            </>
          )}        </div>
      </div>

      <div className={`shrink-0 ${collapsed ? 'px-2' : 'px-3'}`}>
        <NowPlayingCard collapsed={collapsed} />
      </div>

      {/* Footer */}
      <div ref={footRef} className={`relative shrink-0 space-y-1 pt-2 pb-3 ${collapsed ? 'px-2' : 'px-3'}`}>
        <div className="absolute inset-x-4 top-0 h-px" style={{ background: 'var(--line)' }} />
        <GlidePill {...footHover} style={{ background: 'var(--row-hover)', borderRadius: collapsed ? 9999 : 11 }} />
        <GlidePill
          {...footActive}
          instant
          style={{
            background: collapsed ? 'var(--accent-soft-strong)' : 'var(--bg-raised)',
            boxShadow: collapsed ? 'none' : 'var(--shadow-nav)',
            borderRadius: collapsed ? 9999 : 11,
          }}
        />
        {item('settings', t('nav.settings'), 'settings')}
        {/* No account made yet: 登录, whose menu creates one or signs in. */}
        {!settings.accountEnabled && (
          <div className={collapsed ? 'flex justify-center' : ''}>
            <button
              ref={profileBtn}
              type="button"
              data-glide="profile"
              data-tip={collapsed ? t('account.signInShort') : undefined}
              data-tip-side="right"
              onClick={() => setProfileOpen((v) => !v)}
              className={`app-no-drag relative z-[1] flex items-center gap-3 rounded-[11px] text-left ${collapsed ? 'h-10 w-10 justify-center rounded-full' : 'h-11 w-full px-2.5'}`}
            >
              <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
                <Icon name="user" size={16} still />
              </span>
              {!collapsed && <span className="t-base min-w-0 flex-1 truncate font-medium">{t('account.signInShort')}</span>}
            </button>
          </div>
        )}
        {settings.accountEnabled && (
        <div className={collapsed ? 'flex justify-center' : ''}>
          <button
            ref={profileBtn}
            type="button"
            data-glide="profile"
            data-tip={collapsed ? profileNameLabel(activeProfile.name) : undefined}
            data-tip-side="right"
            onClick={() => setProfileOpen((v) => !v)}
            className={`app-no-drag relative z-[1] flex items-center gap-3 rounded-[11px] text-left ${collapsed ? 'h-10 w-10 justify-center rounded-full' : 'h-12 w-full px-2.5'}`}
          >
            <span className="relative flex shrink-0">
              <AccountAvatar profile={activeProfile} size={32} />
              {/* A failed sync stays visible where the status line isn't shown. */}
              {isCloudAccount(activeProfile) && activeProfile.syncError && (collapsed || activeProfile.signature) && (
                <span className="absolute -right-0.5 -bottom-0.5 h-2.5 w-2.5 rounded-full" style={{ background: 'var(--err)', boxShadow: '0 0 0 2px var(--bg-window)' }} />
              )}
            </span>
            {!collapsed && (
              <>
                <div className="min-w-0 flex-1">
                  <div className="t-base truncate font-medium">{profileNameLabel(activeProfile.name)}</div>
                  {/* One short word under the name: 本地账户, 刚刚同步 / 5 分钟前同步
                      / 昨天同步, or 同步失败; the exact time in its tip (the full
                      date was cut off). A 自定义签名 takes its place (the status
                      moves to the tip). */}
                  {(() => {
                    const p = activeProfile;
                    const cloud = isCloudAccount(p);
                    const at = cloud && !p.syncError && p.lastSynced && p.lastSynced !== '未启用' ? p.lastSynced : '';
                    const status = !cloud ? t('account.kindLocal') : p.syncError ? t('account.syncFailed') : at ? relativeSynced(at, t) : t('account.syncOn');
                    const tip = at ? t('account.syncedAt', { time: lastSyncedLabel(at) }) : undefined;
                    if (p.signature) {
                      return (
                        <div className="t-xs truncate" style={{ color: 'var(--ink-3)' }} data-tip={cloud ? (tip ?? status) : undefined} data-tip-side="right">
                          {p.signature}
                        </div>
                      );
                    }
                    return (
                      <div className="t-xs truncate" style={{ color: cloud && p.syncError ? 'var(--err)' : 'var(--ink-3)' }} data-tip={tip} data-tip-side="right">
                        {status}
                      </div>
                    );
                  })()}
                </div>
                <span style={{ color: 'var(--ink-3)' }}>
                  <Glyph name="more" size={16} />
                </span>
              </>
            )}
          </button>
        </div>
        )}
      </div>

      <Popover
        open={profileOpen}
        onClose={() => setProfileOpen(false)}
        anchor={profileBtn.current}
        side={collapsed ? 'right' : 'top'}
        align="start"
        width={248}
      >
        <div className="t-xs px-2.5 pt-1.5 pb-1 font-semibold" style={{ color: 'var(--ink-3)' }}>
          {t('account.title')}
        </div>
        {!settings.accountEnabled &&
          ([
            ['create', 'user', t('settings.account.create')],
            ['signin', 'cloud', t('account.signIn')],
          ] as const).map(([mode, icon, label]) => (
            <MenuItem
              key={mode}
              leading={<Icon name={icon} size={15} />}
              onClick={() => {
                setProfileOpen(false);
                localStorage.setItem('mpg.settings.section', 'account');
                setNav('settings');
                setAccountSheet(mode);
              }}
            >
              {label}
            </MenuItem>
          ))}
        {settings.accountEnabled && <>
        {profiles.map((p) => (
          <MenuItem
            key={p.id}
            active={p.id === activeProfile.id}
            onClick={() => {
              setActiveProfileId(p.id);
              setProfileOpen(false);
            }}
            leading={
              <AccountAvatar profile={p} size={24} />
            }
            trailing={p.id === activeProfile.id ? <Glyph name="check" size={14} /> : undefined}
          >
            {profileNameLabel(p.name)}
          </MenuItem>
        ))}
        <div className="my-1.5 h-px" style={{ background: 'var(--line)' }} />
        <MenuItem
          leading={<Glyph name="plus" size={15} />}
          onClick={() => {
            setProfileOpen(false);
            localStorage.setItem('mpg.settings.section', 'account');
            setNav('settings');
            setAccountSheet('add');
          }}
        >
          {t('settings.account.add')}
        </MenuItem>
        <MenuItem
          leading={<Icon name="cloud" size={15} />}
          onClick={() => {
            setProfileOpen(false);
            localStorage.setItem('mpg.settings.section', 'account');
            setNav('settings');
          }}
        >
          {t('account.accountAndSync')}
        </MenuItem>
        </>}
      </Popover>
    </aside>
  );
};
