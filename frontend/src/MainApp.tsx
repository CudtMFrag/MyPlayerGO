import React, { useEffect, useLayoutEffect, useMemo, useRef, useState } from 'react';
import { DropGuide } from './components/DropGuide';
import { MediaDetail } from './components/MediaDetail';
import { closeLocalDetail, openLocalDetail, useLocalDetail } from './lib/detail';
import { AppProvider, useApp } from './context/AppStore';
import { Sidebar } from './components/Sidebar';
import { HOME_STYLES, HomeView } from './views/HomeView';
import { ServersView } from './views/ServersView';
import { BrowserView } from './views/BrowserView';
import { HistoryView } from './views/HistoryView';
import { FavoritesView } from './views/FavoritesView';
import { DownloadsView } from './views/DownloadsView';
import { DownloadConfirmHost } from './components/DownloadControls';
import { LocalSeriesPage, previewSeriesGroup } from './components/LocalSeries';
import { SearchView } from './views/SearchView';
import { SearchBar, focusSearch } from './components/search/SearchBar';
import { IptvView } from './views/IptvView';
import { SettingsView } from './views/SettingsView';
import { MediaServerView } from './views/MediaServerView';
import { ServerEditor } from './components/ServerEditor';
import { SyncServerDeleteSheet } from './components/SyncServerDeleteSheet';
import { AddShortcutModal } from './components/MountModals';
import { PlayerWindow } from './components/player/PlayerWindow';
import { TooltipLayer } from './components/ui/Tooltip';
import { Toast, Popover, MenuItem, Sheet } from './components/ui/Overlay';
import { Button, IconButton, TextField } from './components/ui/Primitives';
import { Glyph, Icon } from './components/icons/Icon';
import { AccentPicker } from './components/AccentPicker';
import { ContextMenuProvider, textFieldMenu, useContextMenu } from './components/ui/ContextMenu';
import { MediaInfoSheet, SpeedTestSheet } from './components/ToolSheets';
import { MatchSheet } from './components/MatchSheet';
import { TicketHost } from './components/ticket/TicketSheet';
import { AgentHost } from './components/AgentHost';
import { OnboardingHost } from './components/Onboarding';
import { t, useT } from './i18n';
import { modKbd } from './lib/bridge';
import type { HomeStyle, MountServer } from './types/app';

/** The home page's title doubles as its style switch: the app's own
 * dropdown (the same Popover and rows as every Select), under the title. */
const HomeStylePicker: React.FC<{ value: HomeStyle; onChange: (id: HomeStyle) => void }> = ({ value, onChange }) => {
  const t = useT();
  const btn = useRef<HTMLButtonElement | null>(null);
  const [open, setOpen] = useState(false);
  return (
    <>
      <button
        ref={btn}
        type="button"
        className="home-title app-no-drag anim-fade flex items-center gap-1.5 rounded-full py-1 pr-2.5 pl-1"
        aria-haspopup="listbox"
        aria-expanded={open}
        data-tip={open ? undefined : t('header.homeStyle')}
        data-tip-side="bottom"
        style={{ background: open ? 'var(--ctl-hover)' : undefined }}
        onClick={() => setOpen((v) => !v)}
      >
        <span className="t-lg font-semibold">{HOME_STYLES.find((s) => s.id === value)?.label ?? t('nav.home')}</span>
        <span style={{ color: 'var(--ink-3)', transform: open ? 'rotate(180deg)' : undefined, transition: 'transform var(--dur-2) var(--ease-out)' }}>
          <Glyph name="chevron-down" size={13} strokeWidth={2.2} />
        </span>
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={btn.current} width={220} align="start">
        <div role="listbox" aria-label={t('header.homeStyle')}>
          {HOME_STYLES.map((s) => (
            <MenuItem
              key={s.id}
              active={s.id === value}
              leading={<Icon name={s.icon} size={16} />}
              onClick={() => {
                onChange(s.id);
                setOpen(false);
              }}
              trailing={
                s.id === value ? (
                  <span style={{ color: 'var(--accent-ink)' }}>
                    <Glyph name="check" size={14} strokeWidth={2} />
                  </span>
                ) : undefined
              }
            >
              {s.label}
            </MenuItem>
          ))}
        </div>
      </Popover>
    </>
  );
};

const Header: React.FC = () => {
  const t = useT();
  const { nav, servers, shortcuts, pins, settings, resolvedTheme, updateSettings, openLocalFilePicker, isDesktop, playRawPath } = useApp();
  const accentBtn = useRef<HTMLButtonElement | null>(null);
  const [accentOpen, setAccentOpen] = useState(false);
  // Open: a local file, or a network video by its address.
  const openBtn = useRef<HTMLButtonElement | null>(null);
  const [openMenu, setOpenMenu] = useState(false);
  const [urlOpen, setUrlOpen] = useState(false);
  const [url, setUrl] = useState('');
  const urlValid = /^(https?|rtmps?|rtsp|mms|udp|rtp|srt|ftp):\/\/\S+$/i.test(url.trim());
  const playUrl = () => {
    const u = url.trim();
    if (!urlValid) return;
    setUrlOpen(false);
    setUrl('');
    const name = decodeURIComponent(u.replace(/[?#].*$/, '').split('/').filter(Boolean).pop() || u);
    void playRawPath(u, name);
  };

  const title = useMemo(() => {
    if (nav === 'home') return t('nav.home');
    if (nav === 'servers') return t('nav.servers');
    if (nav === 'history') return t('nav.history');
    if (nav === 'favorites') return t('nav.favorites');
    if (nav === 'downloads') return t('nav.downloads');
    if (nav === 'iptv') return t('iptv.nav');
    if (nav === 'search') return t('nav.search');
    if (nav === 'settings') return t('nav.settings');
    if (nav.startsWith('server:')) return servers.find((s) => s.id === nav.slice(7))?.name ?? t('common.server');
    if (nav.startsWith('shortcut:')) return shortcuts.find((s) => s.id === nav.slice(9))?.name ?? t('common.folder');
    if (nav.startsWith('pin:')) return pins.find((p) => p.id === nav.slice(4))?.name ?? t('common.folder');
    if (nav.startsWith('browse:sc~')) return shortcuts.find((s) => s.id === nav.slice(10).split(':')[0])?.name ?? t('common.folder');
    if (nav.startsWith('browse:')) return servers.find((s) => s.id === nav.slice(7).split(':')[0])?.name ?? t('common.server');
    return '';
  }, [nav, servers, shortcuts, pins, t]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && (e.key === 'k' || e.key === 'f')) {
        e.preventDefault();
        focusSearch();
      }
      if ((e.ctrlKey || e.metaKey) && e.key === 'o') {
        e.preventDefault();
        void openLocalFilePicker();
      }
      if ((e.ctrlKey || e.metaKey) && e.key === 'u') {
        e.preventDefault();
        setUrlOpen(true);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [openLocalFilePicker]);

  const themeOrder = ['light', 'dark', 'system'] as const;
  const themeLabel = settings.theme === 'system' ? t('header.themeSystem') : resolvedTheme === 'light' ? t('header.themeLight') : t('header.themeDark');
  const themeIcon = settings.theme === 'system' ? 'monitor' : resolvedTheme === 'light' ? 'sun' : 'moon';

  return (
    <header
      className="app-drag absolute inset-x-0 top-0 z-30 flex h-[58px] items-center gap-4 pr-4 pl-6"
      style={{ paddingRight: isDesktop ? 'max(16px, calc(var(--mygo-titlebar-inset-right, 138px) + 8px))' : undefined }}
    >
      <ProgressiveBlur />
      {nav === 'home' ? (
        <div className="min-w-0 flex-1">
          <HomeStylePicker value={settings.homeStyle} onChange={(id) => updateSettings({ homeStyle: id })} />
        </div>
      ) : (
        <h1 key={title} className="t-lg anim-fade min-w-0 flex-1 truncate font-semibold">
          {title}
        </h1>
      )}

      <SearchBar />

      <div className="app-no-drag flex shrink-0 items-center gap-2">
        <IconButton ref={openBtn} icon="folder-open" label={t('header.open')} tipSide="bottom" on={openMenu} onClick={() => setOpenMenu((v) => !v)} />
        <IconButton
          icon={themeIcon}
          label={themeLabel}
          tipSide="bottom"
          onClick={() => updateSettings({ theme: themeOrder[(themeOrder.indexOf(settings.theme) + 1) % 3] })}
        />
        <IconButton ref={accentBtn} icon="palette" label={t('header.accent')} tipSide="bottom" on={accentOpen} onClick={() => setAccentOpen((v) => !v)} />
      </div>
      <Popover open={openMenu} onClose={() => setOpenMenu(false)} anchor={openBtn.current} width={232}>
        <div className="p-1">
          <MenuItem
            leading={<Icon name="folder-open" size={15} />}
            trailing={<span className="tip-kbd t-mono">{modKbd('O')}</span>}
            onClick={() => {
              setOpenMenu(false);
              void openLocalFilePicker();
            }}
          >
            {t('header.openLocalFile')}
          </MenuItem>
          <MenuItem
            leading={<Icon name="globe" size={15} />}
            trailing={<span className="tip-kbd t-mono">{modKbd('U')}</span>}
            onClick={() => {
              setOpenMenu(false);
              setUrlOpen(true);
            }}
          >
            {t('header.openUrl')}
          </MenuItem>
        </div>
      </Popover>
      <Sheet
        open={urlOpen}
        onClose={() => setUrlOpen(false)}
        title={t('header.openUrlTitle')}
        width={480}
        footer={
          <div className="flex justify-end gap-2">
            <Button onClick={() => setUrlOpen(false)}>{t('common.cancel')}</Button>
            <Button variant="primary" icon="play" disabled={!urlValid} onClick={playUrl}>
              {t('common.play')}
            </Button>
          </div>
        }
      >
        <div className="px-5 pb-2">
          <TextField
            data-autofocus
            mono
            value={url}
            placeholder="https://example.com/video.m3u8"
            hint={t('header.openUrlHint')}
            onChange={(e) => setUrl(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') playUrl();
            }}
          />
        </div>
      </Sheet>
      <Popover open={accentOpen} onClose={() => setAccentOpen(false)} anchor={accentBtn.current} width={288}>
        <AccentPicker compact />
      </Popover>
    </header>
  );
};

/**
 * The floating top bar's backdrop: the page scrolls under it, blurred
 * progressively, 24px at the top down to none, in bands of decreasing blur
 * under a gradient mask, so there is no hard edge; a matching tint keeps
 * the bar's text clear. Pages with a bar of their own under it (a media
 * server's tabs) set --chrome-extra to extend it.
 */
export const ProgressiveBlur: React.FC<{ className?: string }> = ({ className = '' }) => (
  <div className={`progressive-blur ${className}`} aria-hidden="true">
    <span />
    <span />
    <span />
    <span />
    <span />
    <span />
  </div>
);

/** A page that fails to draw shows what went wrong instead of blanking the window. */
class PageBoundary extends React.Component<{ resetKey: string; children: React.ReactNode }, { error: Error | null }> {
  state = { error: null as Error | null };
  static getDerivedStateFromError(error: Error) {
    return { error };
  }
  componentDidUpdate(prev: { resetKey: string }) {
    if (prev.resetKey !== this.props.resetKey && this.state.error) this.setState({ error: null });
  }
  render() {
    if (!this.state.error) return this.props.children;
    return (
      <div className="flex min-h-[60vh] flex-col items-center justify-center gap-3 px-8 text-center">
        <div className="t-lg font-semibold">{t('header.pageError')}</div>
        <div className="t-xs t-mono max-w-[560px]" style={{ color: 'var(--ink-3)', userSelect: 'text' }}>
          {this.state.error.message}
        </div>
        <button type="button" className="btn" data-variant="primary" onClick={() => this.setState({ error: null })}>
          {t('common.retry')}
        </button>
      </div>
    );
  }
}

const ViewStage: React.FC<{ onOpenAddServer: () => void; onEditServer: (s: MountServer) => void }> = ({ onOpenAddServer, onEditServer }) => {
  const { nav, pins, servers, media, isDesktop } = useApp();
  const scrollRef = useRef<HTMLDivElement | null>(null);
  const isMS = (id: string) => {
    const p = servers.find((s) => s.id === id)?.protocol;
    return p === 'Jellyfin' || p === 'Emby' || p === 'Plex';
  };
  const msServer = (id: string) => servers.find((s) => s.id === id)!;
  // A file's detail page opens over the page (kept mounted underneath) and
  // closing it brings that page back where it was scrolled to.
  const detail = useLocalDetail();
  const pageScroll = useRef(0);
  useEffect(() => {
    pageScroll.current = 0;
    closeLocalDetail();
    scrollRef.current?.scrollTo({ top: 0 });
  }, [nav]);
  useEffect(() => {
    if (isDesktop) return;
    const id = new URLSearchParams(window.location.search).get('detail');
    const item = id ? media.find((m) => m.id === id) : undefined;
    if (item) openLocalDetail(item);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  useLayoutEffect(() => {
    scrollRef.current?.scrollTo({ top: detail ? 0 : pageScroll.current });
  }, [detail]);
  let view: React.ReactNode = null;
  if (nav === 'home') view = <HomeView onOpenAddServer={onOpenAddServer} />;
  else if (nav === 'servers') view = <ServersView onAdd={onOpenAddServer} onEdit={onEditServer} />;
  else if (nav === 'history') view = <HistoryView />;
  else if (nav === 'favorites') view = <FavoritesView />;
  else if (nav === 'downloads') view = <DownloadsView />;
  if (!isDesktop && new URLSearchParams(window.location.search).has('localseries')) view = <LocalSeriesPage group={previewSeriesGroup()} onBack={() => {}} />;
  else if (nav === 'iptv') view = <IptvView />;
  else if (nav === 'search') view = <SearchView />;
  else if (nav === 'settings') view = <SettingsView />;
  else if (nav.startsWith('server:') && isMS(nav.slice(7))) view = <MediaServerView key={nav} server={msServer(nav.slice(7))} onEditServer={onEditServer} />;
  else if (nav.startsWith('server:')) view = <BrowserView key={nav} kind="server" targetId={nav.slice(7)} onEditServer={onEditServer} />;
  else if (nav.startsWith('shortcut:')) view = <BrowserView key={nav} kind="shortcut" targetId={nav.slice(9)} onEditServer={onEditServer} />;
  else if (nav.startsWith('pin:')) {
    const pin = pins.find((p) => p.id === nav.slice(4));
    if (pin && pin.kind === 'server' && isMS(pin.serverId)) view = <MediaServerView key={nav} server={msServer(pin.serverId)} initialView={pin.path.split('/').filter(Boolean).pop()} onEditServer={onEditServer} />;
    else if (pin) view = <BrowserView key={nav} kind={pin.kind} targetId={pin.serverId} initialPath={pin.path} onEditServer={onEditServer} />;
  } else if (nav.startsWith('browse:')) {
    const rest = nav.slice(7);
    const i = rest.indexOf(':');
    const sid = rest.slice(0, i);
    const p = decodeURIComponent(rest.slice(i + 1));
    view = isMS(sid) ? (
      <MediaServerView key={nav} server={msServer(sid)} initialView={p.split('/').filter(Boolean).pop()} onEditServer={onEditServer} />
    ) : (
      // "sc~<id>": a local folder (search opens its sub-folders this way).
      <BrowserView key={nav} kind={sid.startsWith('sc~') ? 'shortcut' : 'server'} targetId={sid.replace(/^sc~/, '')} initialPath={p} onEditServer={onEditServer} />
    );
  }
  return (
    <div
      ref={scrollRef}
      data-main-scroll
      className="main-scroll scroll-area relative min-h-0 flex-1"
      onScroll={(e) => {
        if (!detail) pageScroll.current = e.currentTarget.scrollTop;
      }}
    >
      <div key={nav.startsWith('server:') || nav.startsWith('pin:') || nav.startsWith('browse:') ? 'server' : nav} className="anim-page min-h-full pt-[58px]">
        <div className="page-frame">
          <PageBoundary resetKey={nav}>
            <div className={detail ? 'hidden' : 'contents'}>{view}</div>
            {detail && <MediaDetail key={detail.id} item={detail} onBack={closeLocalDetail} />}
          </PageBoundary>
        </div>
      </div>
    </div>
  );
};

const Shell: React.FC = () => {
  const { isDesktop, settings, player, toast, booted } = useApp();
  const { servers } = useApp();
  const [editor, setEditor] = useState<{ open: boolean; server: MountServer | null }>(() => {
    const p = !isDesktop ? new URLSearchParams(window.location.search).get('editor') : null;
    if (p === 'new') return { open: true, server: null };
    if (p) return { open: true, server: servers.find((s) => s.id === p) ?? null };
    return { open: false, server: null };
  });
  const [addShortcutOpen, setAddShortcutOpen] = useState(false);
  const isFloating = !isDesktop && settings.windowFrameMode === 'floating';

  if (player?.standalone) {
    return (
      <div className="flex h-full w-full items-center justify-center" style={{ background: '#000' }}>
        <PlayerWindow />
        <TooltipLayer />
        <Toast message={toast} />
      </div>
    );
  }

  return (
    <div className={`relative flex h-full w-full items-center justify-center ${isFloating ? 'p-5' : ''}`} style={{ background: isFloating ? 'var(--bg-sunken)' : undefined }}>
      <div
        className="flex h-full w-full overflow-hidden"
        style={{
          background: 'var(--bg-window)',
          ...(isFloating ? { maxWidth: 1440, maxHeight: 900, borderRadius: 18, boxShadow: 'var(--shadow-float)' } : {}),
          opacity: booted ? 1 : 0,
          transition: 'opacity var(--dur-4) var(--ease-out)',
        }}
      >
        <Sidebar onEditServer={(s) => setEditor({ open: true, server: s })} />
        <div className="flex min-w-0 flex-1 py-2 pr-2">
          <main className="surface-canvas relative flex min-w-0 flex-1 flex-col overflow-hidden">
            <Header />
            {/* A page's own bar under the top bar (a media server's tabs): it
                floats with it, above the blur. */}
            <div id="chrome-sub" className="pointer-events-none absolute inset-x-0 top-[58px] z-30 [&>*]:pointer-events-auto" />
            <ViewStage onOpenAddServer={() => setEditor({ open: true, server: null })} onEditServer={(s) => setEditor({ open: true, server: s })} />
          </main>
        </div>
      </div>

      {player && !player.standalone && (
        <div className="anim-fade fixed inset-0 z-40 flex items-center justify-center p-6" style={{ background: 'rgba(0,0,0,0.55)', backdropFilter: 'blur(8px)' }}>
          <div className="h-full max-h-[860px] w-full max-w-[1400px] overflow-hidden" style={{ borderRadius: 16, boxShadow: '0 30px 80px -20px rgba(0,0,0,0.6)' }}>
            <PlayerWindow />
          </div>
        </div>
      )}

      <ServerEditor open={editor.open} server={editor.server} onClose={() => setEditor((e) => ({ ...e, open: false }))} />
      <SyncServerDeleteSheet />
      <MediaInfoSheet />
      <MatchSheet />
      <SpeedTestSheet />
      <DownloadConfirmHost />
      <TicketHost />
      <AgentHost />
      <NativeMenuGuard />
      <AddShortcutModal open={addShortcutOpen} onClose={() => setAddShortcutOpen(false)} />
      <OnboardingHost />
      <DropGuide />
      <TooltipLayer />
      <Toast message={toast} />
    </div>
  );
};

/** The web view's own context menu never shows: text fields get ours
 * (cut, copy, paste), everything else only what a component offers. */
const NativeMenuGuard: React.FC = () => {
  const menu = useContextMenu();
  useEffect(() => {
    const on = (e: MouseEvent) => {
      e.preventDefault();
      const t = e.target as HTMLElement | null;
      const field = t?.closest?.('input, textarea') as HTMLInputElement | HTMLTextAreaElement | null;
      if (field && !(field instanceof HTMLInputElement && ['range', 'checkbox', 'radio', 'button'].includes(field.type))) {
        menu.open(e, textFieldMenu(field));
      }
    };
    window.addEventListener('contextmenu', on);
    return () => window.removeEventListener('contextmenu', on);
  }, [menu]);
  return null;
};

export const MainApp: React.FC = () => (
  <AppProvider>
    <ContextMenuProvider>
      <Shell />
    </ContextMenuProvider>
  </AppProvider>
);

export default MainApp;