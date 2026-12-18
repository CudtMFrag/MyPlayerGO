import { useCallback } from 'react';
import { useApp } from '../../context/AppStore';
import { t } from '../../i18n';
import { errorMessage } from '../../lib/bridge';
import { openLocalDetail } from '../../lib/detail';
import { iptvApi } from '../../lib/iptv';
import { metaOf, scrapable } from '../../lib/meta';
import { metaKeyOf, type Hit } from '../../lib/search/engine';
import { knownMeta, recrawlFiles, resolveFile } from '../../lib/search/sources';
import { openOnline, search, setPendingOpen } from '../../lib/search/store';
import type { MainNavId, MediaItem } from '../../types/app';

/** The folder of a library file, as a page to open (null when unknown). */
export function folderNav(serverId: string, path: string, shortcuts: { id: string; path: string }[], shortcutId?: string, isDir = false): MainNavId | null {
  if (serverId === 'local') {
    const sc = shortcuts.find((s) => s.id === shortcutId) ?? shortcuts.find((s) => path.toLowerCase().startsWith(s.path.toLowerCase()));
    if (!sc) return null;
    let rel = path.startsWith('/') ? path : path.slice(sc.path.length).replace(/\\/g, '/');
    if (!rel.startsWith('/')) rel = '/' + rel;
    const dir = isDir ? rel : rel.replace(/\/[^/]*$/, '') || '/';
    return dir === '/' ? `shortcut:${sc.id}` : `browse:sc~${sc.id}:${encodeURIComponent(dir)}`;
  }
  if (/^https?:/i.test(path)) return null;
  const dir = isDir ? path : path.replace(/[\\/][^\\/]*$/, '') || '/';
  return `browse:${serverId}:${encodeURIComponent(dir)}`;
}

/**
 * What choosing a result does: a scraped film opens its page (others
 * play), a series or a media-server item opens over the results page, a
 * person searches their films, a channel tunes in, a folder opens, a file
 * plays, an online film shows its details, an action runs.
 */
export function useActivate() {
  const app = useApp();
  const { setNav, setSearchQuery, playItem, showToast, shortcuts, updateSettings, openLocalFilePicker, refreshLibrary, isDesktop } = app;

  const openItem = useCallback(
    (item: MediaItem) => {
      if (scrapable(item) && (metaOf(item) || knownMeta(metaKeyOf(item.serverId, item.path)) || !isDesktop)) openLocalDetail(item);
      else playItem(item);
    },
    [playItem, isDesktop],
  );

  return useCallback(
    (hit: Hit, query: string, opts: { reveal?: boolean } = {}) => {
      const toPage = () => {
        setSearchQuery(query);
        setNav('search');
      };
      if (hit.group !== 'actions') search.addRecent(query);
      search.close();
      if (opts.reveal) {
        const f = hit.file;
        const nav = f ? folderNav(f.serverId, f.path, shortcuts, f.shortcutId, f.dir) : hit.item ? folderNav(hit.item.serverId, hit.item.path, shortcuts, hit.item.shortcutId) : null;
        if (nav) setNav(nav);
        return;
      }
      if (hit.item) {
        // A scraped film or episode opens its page, the rest plays.
        if (hit.group === 'music') playItem(hit.item);
        else openItem(hit.item);
        return;
      }
      if (hit.episodes) {
        setPendingOpen({ kind: 'series', hit });
        toPage();
        return;
      }
      if (hit.person) {
        search.setScope('library');
        setSearchQuery(hit.person);
        setNav('search');
        return;
      }
      if (hit.channel) {
        if (!isDesktop) showToast(`${hit.channel.number}  ${hit.channel.name}`);
        else void iptvApi.play(hit.channel.id, '').catch((e) => showToast(errorMessage(e)));
        return;
      }
      if (hit.file) {
        const f = hit.file;
        if (f.dir) {
          const nav = folderNav(f.serverId, f.path, shortcuts, f.shortcutId, true);
          if (nav) setNav(nav);
          return;
        }
        if (!isDesktop) {
          showToast(hit.title);
          return;
        }
        void resolveFile(f.src, f.path)
          .then((item) => openItem(item))
          .catch((e) => showToast(errorMessage(e)));
        return;
      }
      if (hit.ms) {
        setPendingOpen({ kind: 'ms', item: hit.ms });
        toPage();
        return;
      }
      if (hit.online) {
        openOnline(hit.online);
        return;
      }
      const a = hit.action;
      if (!a) return;
      if (a.id.startsWith('settings:')) {
        localStorage.setItem('mpg.settings.section', a.id.slice(9));
        // Already on the settings page: leave it for a moment so the section opens.
        if (app.nav === 'settings') {
          setNav('home');
          window.setTimeout(() => setNav('settings'), 0);
        } else setNav('settings');
      } else if (a.id.startsWith('nav:')) setNav(a.id.slice(4) as MainNavId);
      else if (a.id === 'open-file') void openLocalFilePicker();
      else if (a.id === 'theme-light') updateSettings({ theme: 'light' });
      else if (a.id === 'theme-dark') updateSettings({ theme: 'dark' });
      else if (a.id === 'theme-system') updateSettings({ theme: 'system' });
      else if (a.id === 'refresh-library') void refreshLibrary();
      else if (a.id === 'reindex') {
        if (isDesktop) void recrawlFiles().then(() => showToast(t('search.reindexStarted')));
        else showToast(t('search.reindexStarted'));
      }
    },
    [app.nav, setNav, setSearchQuery, playItem, showToast, shortcuts, updateSettings, openLocalFilePicker, refreshLibrary, isDesktop, openItem],
  );
}
