import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { desktopBridge, errorMessage, getDesktopPlatform, isMacOS } from '../lib/bridge';
import { REMOTE_FS, playablePath, readablePath } from '../lib/servers';
import { copyText, type MenuEntry } from './ui/ContextMenu';
import type { MediaItem, MountServer, SidebarPin } from '../types/app';
import { metaOf, openMatchPicker, rescrapeItems, resetMatch, scrapable } from '../lib/meta';
import { canDownload, requestForFolder, requestFromItem } from '../lib/downloads';
import { useDownloadActions } from './DownloadControls';
import { markable, useWatchedMarks } from './watched';

/** The ways a menu plays an item. */
export type MediaPlayOpts = { fromStart?: boolean; blurayMenu?: boolean; forceDirect?: boolean };

/** A path on this computer (drive letter/UNC on Windows, or an absolute POSIX
 * path on macOS/Linux when serverId is absent or "local"). */
export function isLocalPath(p: string, serverId?: string): boolean {
  if (!p) return false;
  if (/^[a-zA-Z]:[\\/]/.test(p) || p.startsWith('\\\\')) return true;
  if (getDesktopPlatform() !== 'windows' && p.startsWith('/') && (!serverId || serverId === 'local')) {
    return true;
  }
  return false;
}

export interface FolderTarget {
  kind: SidebarPin['kind'];
  serverId: string;
  path: string;
  name: string;
  open: () => void;
}

/** The context menus of things in the library, sharing one vocabulary. */
export function useItemMenus() {
  const t = useT();
  const app = useApp();
  const { playItem, toggleFavorite, favoriteIds, openMediaInfo, openSpeedTest, showToast, togglePin, isPinned, toggleHomeFolder, isHomeFolder, servers } = app;
  const downloads = useDownloadActions();
  const { isWatched, setWatched } = useWatchedMarks();

  const copy = (text: string, what = t('menus.whatPath')) => void copyText(text).then(() => showToast(t('menus.copiedWhat', { what })));

  // 刮削: matching is apart from the library; none of these add anything to it.
  const scrapeEntries = (item: MediaItem): MenuEntry[] => {
    const m = metaOf(item);
    const own = Boolean(m && (m.locked || m.custom));
    return [
      { type: 'sep' },
      { label: t('menus.fixMatch'), icon: 'search', onSelect: () => openMatchPicker(item) },
      {
        label: t('menus.rescrape'),
        icon: 'sync',
        onSelect: () =>
          void rescrapeItems([item])
            .then(() => showToast(m?.custom ? t('menus.rescrapeCustomNote') : t('menus.rescrapeStarted')))
            .catch((e) => showToast(errorMessage(e))),
      },
      { label: t('menus.customInfo'), icon: 'pencil', onSelect: () => openMatchPicker(item, { custom: true }) },
      ...(own
        ? [
            {
              label: t('menus.restoreAutoMatch'),
              icon: 'rotate-cw' as const,
              onSelect: () => void resetMatch(item).catch((e) => showToast(errorMessage(e))),
            },
          ]
        : []),
    ];
  };

  const scrapeFolder = (target: FolderTarget, force: boolean) => {
    showToast(t('menus.findingVideos'));
    desktopBridge
      .metaScrapeFolder(target.kind, target.serverId, target.path, force)
      .then((r) => {
        if (!r.videos) showToast(t('menus.noVideosInFolder'));
        else if (!r.queued) showToast(t('menus.alreadyScraped'));
        else showToast(t('menus.scrapingStarted', { count: r.queued }));
      })
      .catch((e) => showToast(errorMessage(e)));
  };

  /**
   * A media item's menu. opts.play plays it another way than playItem (the
   * history's own entries); opts.favorite false leaves out 收藏 (an item
   * the library doesn't have, which 收藏 couldn't show).
   */
  const media = (item: MediaItem, extra: MenuEntry[] = [], opts: { play?: (o?: MediaPlayOpts) => void; favorite?: boolean } = {}): MenuEntry[] => {
    const local = isLocalPath(item.path, item.serverId);
    const fav = favoriteIds.has(item.id);
    const remote = !local && item.serverId !== 'local';
    const isDisc = item.hasBlurayMenu || item.container === 'BDMV' || item.container === 'ISO';
    const watched = isWatched(item);
    const play = opts.play ?? ((o?: MediaPlayOpts) => playItem(item, o));
    return [
      { label: item.progress > 0.02 && item.progress < 0.95 ? t('menus.continuePlay') : t('common.play'), icon: 'play', onSelect: () => play() },
      ...(item.progress > 0.02 && item.progress < 0.95 ? [{ label: t('detail.fromStart'), icon: 'rewind' as const, onSelect: () => play({ fromStart: true }) }] : []),
      ...(isDisc
        ? [
            { label: t('detail.openBlurayMenu'), icon: 'disc' as const, onSelect: () => play({ blurayMenu: true }) },
            ...(app.settings.blurayMenuEnabled ? [{ label: t('menus.playDirectFeature'), icon: 'film' as const, onSelect: () => play({ forceDirect: true }) }] : []),
          ]
        : []),
      { type: 'sep' },
      ...(opts.favorite === false ? [] : [{ label: fav ? t('detail.unfavorite') : t('detail.favorite'), icon: 'heart' as const, onSelect: () => toggleFavorite(item.id) }]),
      ...(markable(item) ? [{ label: watched ? t('ms.markUnplayed') : t('ms.markPlayed'), icon: watched ? ('eye-off' as const) : ('circle-check' as const), onSelect: () => setWatched([item], !watched) }] : []),
      { label: t('detail.mediaInfo'), icon: 'info', kbd: 'I', onSelect: () => openMediaInfo({ title: item.title, serverId: item.serverId, path: playablePath(item), display: item.path }) },
      ...(remote ? [{ label: t('servers.speedTest'), icon: 'gauge' as const, onSelect: () => openSpeedTest({ label: item.title, serverId: item.serverId, path: playablePath(item), isFile: true }) }] : []),
      ...(canDownload(item, servers) ? downloads.itemEntries(item, () => requestFromItem(item)) : []),
      ...(scrapable(item) ? scrapeEntries(item) : []),
      { type: 'sep' },
      { label: t('menus.copyPath'), icon: 'copy', onSelect: () => copy(readablePath(item.path)) },
      ...(local
        ? [
            {
              label: isMacOS() ? t('menus.revealInFinder') : t('menus.revealInExplorer'),
              icon: 'folder-open' as const,
              onSelect: () => void desktopBridge.revealInExplorer(item.path).catch((e) => showToast(errorMessage(e))),
            },
          ]
        : []),
      ...(extra.length ? [{ type: 'sep' } as MenuEntry, ...extra] : []),
    ];
  };

  const folder = (target: FolderTarget, extra: MenuEntry[] = []): MenuEntry[] => {
    const pinned = isPinned(target.kind, target.serverId, target.path);
    const srv = target.kind === 'server' ? servers.find((s) => s.id === target.serverId) : undefined;
    const canHome = Boolean(srv) && target.path !== '/';
    const home = canHome && isHomeFolder(target.serverId, target.path);
    // Media servers bring their own metadata.
    const canScrape = desktopBridge.isDesktop() && (target.kind === 'shortcut' || (Boolean(srv) && srv?.protocol !== 'Jellyfin' && srv?.protocol !== 'Emby' && srv?.protocol !== 'Plex'));
    return [
      { label: t('common.open'), icon: 'folder-open', onSelect: target.open },
      { type: 'sep' },
      { label: pinned ? t('menus.unpinFromSidebar') : t('menus.pinToSidebar'), icon: pinned ? 'pin-off' : 'pin', onSelect: () => togglePin({ kind: target.kind, serverId: target.serverId, path: target.path, name: target.name }) },
      ...(canHome ? [{ label: home ? t('menus.removeFromHome') : t('menus.addToHome'), icon: (home ? 'circle-check' : 'circle-plus') as 'circle-check', onSelect: () => toggleHomeFolder(target.serverId, target.path) }] : []),
      ...(srv && srv.protocol !== '本地' ? [{ label: t('servers.speedTest'), icon: 'gauge' as const, onSelect: () => openSpeedTest({ label: target.name, serverId: target.serverId, path: target.path, isFile: false }) }] : []),
      ...(srv && (srv.protocol === 'SMB' || srv.protocol === 'WebDAV' || REMOTE_FS.has(srv.protocol)) && target.path !== '/'
        ? [{ label: t('downloads.downloadFolder'), icon: 'download' as const, onSelect: () => void downloads.start([requestForFolder(target.serverId, target.path, target.name)]) }]
        : []),
      ...(canScrape
        ? [
            { type: 'sep' } as MenuEntry,
            { label: t('menus.scrapeFolder'), icon: 'wand' as const, onSelect: () => scrapeFolder(target, false) },
            { label: t('menus.rescrapeFolder'), icon: 'sync' as const, onSelect: () => scrapeFolder(target, true) },
          ]
        : []),
      { type: 'sep' },
      { label: t('menus.copyPath'), icon: 'copy', onSelect: () => copy(srv ? `${srv.address.replace(/\/$/, '')}${target.path === '/' ? '' : target.path}` : target.path) },
      ...(extra.length ? [{ type: 'sep' } as MenuEntry, ...extra] : []),
    ];
  };

  /** What a film's menu adds when the film stands for its folder. */
  const filmFolder = (target: FolderTarget): MenuEntry[] => {
    const pinned = isPinned(target.kind, target.serverId, target.path);
    return [
      { label: t('menus.openFolder'), icon: 'folder-open', onSelect: target.open },
      { label: pinned ? t('menus.unpinFromSidebar') : t('menus.pinToSidebar'), icon: pinned ? 'pin-off' : 'pin', onSelect: () => togglePin({ kind: target.kind, serverId: target.serverId, path: target.path, name: target.name }) },
    ];
  };

  const server = (s: MountServer, opts: { onOpen: () => void; onEdit: () => void; onDelete: () => void; onRefresh: () => void }): MenuEntry[] => [
    { label: t('common.open'), icon: 'folder-open', onSelect: opts.onOpen },
    { type: 'sep' },
    { label: s.pinned ? t('menus.unpinFromSidebar') : t('menus.pinToSidebar'), icon: s.pinned ? 'pin-off' : 'pin', onSelect: () => togglePin({ kind: 'server', serverId: s.id, path: '/', name: s.name }) },
    { label: t('menus.editConnection'), icon: 'pencil', onSelect: opts.onEdit },
    { label: t('servers.speedTest'), icon: 'gauge', onSelect: () => openSpeedTest({ label: s.name, serverId: s.id, path: '/', isFile: false }) },
    { label: t('menus.reorganizeHome'), icon: 'sync', disabled: !(s.libraryPaths?.length), onSelect: opts.onRefresh },
    { type: 'sep' },
    { label: t('menus.copyAddress'), icon: 'copy', onSelect: () => copy(s.address, t('menus.whatAddress')) },
    { type: 'sep' },
    { label: t('menus.removeServer'), icon: 'trash', danger: true, onSelect: opts.onDelete },
  ];

  return { media, folder, filmFolder, server };
}
