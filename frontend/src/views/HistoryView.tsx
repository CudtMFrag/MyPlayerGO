import React, { useEffect, useMemo, useState } from 'react';
import { useApp } from '../context/AppStore';
import { formatDuration } from '../data/mockData';
import { Button, EmptyState, IconButton, Segmented } from '../components/ui/Primitives';
import { useContextMenu } from '../components/ui/ContextMenu';
import { ticketable, useMakeTicket } from '../components/ticket/TicketSheet';
import { TicketWallet } from '../components/ticket/TicketWallet';
import { consumeWalletRequest, sourceFromHistory, useTickets } from '../components/ticket/ticketModel';
import { isMacOS, isMyGoDesktop } from '../lib/bridge';
import { Art } from '../components/MediaCard';
import { ServerLogo } from '../components/ServerLogo';
import { Icon } from '../components/icons/Icon';
import { REMOTE_FS, relativeTime, serverType } from '../lib/servers';
import { isLocalPath, useItemMenus, type MediaPlayOpts } from '../components/menus';
import { showsScrapedTitle, useMeta, withMeta } from '../lib/meta';
import { mediaFromHistory } from './HomeView';
import { t, useT } from '../i18n';
import type { HistoryEntry, MediaItem, MetaView, MountServer } from '../types/app';

function dayLabel(ts: number): string {
  const d = new Date(ts);
  const today = new Date();
  const y = new Date();
  y.setDate(today.getDate() - 1);
  if (d.toDateString() === today.toDateString()) return t('history.today');
  if (d.toDateString() === y.toDateString()) return t('history.yesterday');
  const diff = (today.getTime() - ts) / 86400e3;
  if (diff < 7) return t('history.thisWeek');
  if (diff < 31) return t('history.thisMonth');
  return t('history.earlier');
}

/** The Jellyfin/Emby item an entry played: recorded, or read from its
 * stream address (entries made before it was recorded). */
function remoteIdOf(h: HistoryEntry): string {
  if (h.remoteId) return h.remoteId;
  const m = /\/(?:Videos|Audio)\/([0-9a-f-]{16,})\//i.exec(h.path);
  return m ? m[1] : '';
}

/**
 * An entry's picture: the media server's own artwork (its backdrop, else its
 * still or poster), the library's poster or backdrop, a frame from the file
 * where the setting allows, and the placeholder last.
 */
const HistoryArt: React.FC<{ h: HistoryEntry; item: MediaItem; server?: MountServer }> = ({ h, item, server }) => {
  const { gatewayBase } = useApp();
  const remote = server && (server.protocol === 'Jellyfin' || server.protocol === 'Emby' || server.protocol === 'Plex') ? remoteIdOf(h) : '';
  const tries = remote && gatewayBase ? ['Backdrop', 'Primary', 'Thumb'].map((t) => `${gatewayBase}/proxy/image/${encodeURIComponent(h.serverId)}/${encodeURIComponent(remote)}?type=${t}&w=480`) : [];
  const [i, setI] = useState(0);
  if (i < tries.length) return <img src={tries[i]} alt="" draggable={false} loading="lazy" onError={() => setI((n) => n + 1)} className="h-full w-full object-cover" />;
  return <Art item={item} aspect="wide" bare />;
};

/** Where an entry came from: the server (with its mark) or this PC. */
const Source: React.FC<{ server?: MountServer; serverId?: string; path: string }> = ({ server, serverId, path }) => {
  const tr = useT();
  if (server)
    return (
      <span className="flex min-w-0 items-center gap-1.5">
        <ServerLogo protocol={serverType(server)} size={13} still />
        <span className="truncate">{server.name}</span>
      </span>
    );
  const local = isLocalPath(path, serverId);
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      <Icon name={local ? 'hard-drive' : 'link'} size={13} still />
      <span className="truncate">{local ? tr(isMacOS() ? 'history.thisMac' : 'history.thisPc') : tr('history.networkUrl')}</span>
    </span>
  );
};

/** The file of an entry as the scraped-data lookup reads it: a WebDAV file
 * is recorded by its address, which only its gateway stream marks as a file
 * on a share (not a URL stream). */
function lookupItem(item: MediaItem, server?: MountServer): MediaItem {
  if (server?.protocol === 'WebDAV' && /^https?:/i.test(item.path) && !/\/stream\/webdav\//.test(item.streamUrl ?? '')) return { ...item, streamUrl: '/stream/webdav/' };
  return item;
}

/** What an entry is called: a scraped episode is its show, the season and
 * episode, and the episode's own title; a scraped film its title. */
function entryTitle(item: MediaItem, m: MetaView | null): string {
  if (!m || !showsScrapedTitle()) return item.title;
  if (m.kind === 'tv' && m.season && m.episode) {
    const ep = m.episodeTitle && m.episodeTitle !== m.title ? `　${m.episodeTitle}` : '';
    return t('history.episodeFmt', { title: m.title || item.title, season: m.season, episode: m.episode, ep });
  }
  return m.title || item.title;
}

/** Media and disc images the player opens by their extension. */
const MEDIA_EXT = /\.(mkv|mp4|m4v|mov|avi|ts|m2ts|mts|webm|flv|wmv|mpg|mpeg|vob|rmvb|rm|3gp|iso|mp3|flac|m4a|aac|alac|wav|aif|aiff|ape|ogg|oga|opus|wma|dsf|dff|wv)$/i;

/** An entry of a disc folder recorded before discs were marked as such: a
 * file share's address that names no media file (only a folder plays). */
function discFolderEntry(h: HistoryEntry, server?: MountServer): boolean {
  if (h.container === 'BDMV' || h.container === 'ISO') return true;
  const share = server ? server.protocol === 'SMB' || server.protocol === 'WebDAV' || REMOTE_FS.has(server.protocol) : isLocalPath(h.path, h.serverId);
  return share && !h.path.includes('?') && !MEDIA_EXT.test(h.path.replace(/[/\\]+$/, ''));
}

const HistoryRow: React.FC<{ h: HistoryEntry; index: number }> = ({ h, index }) => {
  const tr = useT();
  const { media, servers, playRawPath, playItem, removeHistory } = useApp();
  const m = media.find((x) => x.id === h.mediaId || x.path === h.path);
  const server = servers.find((s) => s.id === h.serverId);
  const base = useMemo(() => {
    const it = m ?? mediaFromHistory(h);
    return lookupItem(!m && discFolderEntry(h, server) ? { ...it, hasBlurayMenu: true, container: h.container === 'ISO' ? 'ISO' : 'BDMV' } : it, server);
  }, [m, h, server]);
  const scraped = useMeta(base);
  const item = useMemo(() => withMeta(base, scraped), [base, scraped]);
  const title = entryTitle(base, scraped);
  const pct = h.durationSec > 0 ? Math.min(1, h.positionSec / h.durationSec) : 0;
  const done = pct > 0.95;
  // The library's own item when it has one; else the entry as recorded
  // (its media server item, its progress), and the menu's other ways
  // (from the start, the disc's menu) through playItem.
  const play = (o?: MediaPlayOpts) => {
    if (m) playItem(m, o);
    else if (o) playItem({ ...item, remoteId: remoteIdOf(h) || undefined }, o);
    else void playRawPath(h.path, h.title);
  };
  const menu = useContextMenu();
  const menus = useItemMenus();
  const makeTicket = useMakeTicket();
  const canTicket = ticketable(h.path);
  return (
    <div
      role="button"
      tabIndex={0}
      onClick={() => play()}
      onContextMenu={(e) =>
        menu.open(
          e,
          menus.media(
            { ...item, progress: done ? 1 : pct },
            [
              ...(canTicket ? [{ label: tr('ticket.make'), icon: 'ticket' as const, onSelect: () => makeTicket(sourceFromHistory(h, m)) }] : []),
              { label: tr('history.removeFromHistory'), icon: 'trash', danger: true, onSelect: () => removeHistory(h.mediaId) },
            ],
            { play, favorite: Boolean(m) },
          ),
        )
      }
      data-kubai-trigger
      className="anim-item ease-ui group flex h-[84px] items-center gap-4 rounded-[12px] px-2.5 hover:bg-[var(--row-hover)]"
      style={{ '--i': index } as React.CSSProperties}
    >
      <div className="relative h-[63px] w-[112px] shrink-0 overflow-hidden rounded-[9px]" style={{ background: 'var(--bg-sunken)' }}>
        <HistoryArt h={h} item={item} server={server} />
        {pct > 0 && !done && (
          <div className="absolute inset-x-1.5 bottom-1.5 h-[3px] overflow-hidden rounded-full bg-white/35">
            <div className="h-full rounded-full bg-white" style={{ width: `${Math.round(pct * 100)}%` }} />
          </div>
        )}
      </div>
      <div className="min-w-0 flex-1">
        <div className="t-base truncate font-medium" title={title}>
          {title}
        </div>
        <div className="t-xs t-num mt-1 flex min-w-0 items-center gap-3" style={{ color: 'var(--ink-3)' }}>
          <Source server={server} serverId={h.serverId} path={h.path} />
          <span className="shrink-0">{done ? tr('history.watched') : h.durationSec > 0 ? tr('history.progress', { pos: formatDuration(h.positionSec), dur: formatDuration(h.durationSec) }) : tr('history.played')}</span>
          <span className="shrink-0">{relativeTime(h.playedAt)}</span>
        </div>
      </div>
      <span className="flex items-center gap-1 opacity-0 transition-opacity duration-200 group-hover:opacity-100">
        {canTicket && (
          <IconButton
            icon="ticket"
            label={tr('ticket.make')}
            size="sm"
            onClick={(e) => {
              e.stopPropagation();
              makeTicket(sourceFromHistory(h, m));
            }}
          />
        )}
        <IconButton
          icon="trash"
          label={tr('history.removeFromHistory')}
          size="sm"
          tone="danger"
          onClick={(e) => {
            e.stopPropagation();
            removeHistory(h.mediaId);
          }}
        />
      </span>
    </div>
  );
};

export const HistoryView: React.FC = () => {
  const tr = useT();
  const { history, clearHistory } = useApp();
  // 票夹 lives here as a second tab: the passes are what the history ended in.
  const { tickets } = useTickets();
  const [tab, setTab] = useState<'history' | 'tickets'>(() => (consumeWalletRequest() || (!isMyGoDesktop() && new URLSearchParams(window.location.search).get('tab') === 'tickets') ? 'tickets' : 'history'));
  useEffect(() => {
    const open = () => {
      consumeWalletRequest();
      setTab('tickets');
    };
    window.addEventListener('myplayergo:open-wallet', open);
    return () => window.removeEventListener('myplayergo:open-wallet', open);
  }, []);
  const tabs = (
    <Segmented<'history' | 'tickets'>
      size="sm"
      value={tab}
      onChange={setTab}
      options={[
        { value: 'history', label: tr('ticket.wallet.historyTab') },
        { value: 'tickets', label: tickets.length ? `${tr('ticket.wallet.tab')}  ${tickets.length}` : tr('ticket.wallet.tab') },
      ]}
    />
  );

  const groups = useMemo(() => {
    const out: { label: string; items: HistoryEntry[] }[] = [];
    for (const h of history) {
      const label = dayLabel(h.playedAt);
      const g = out.find((x) => x.label === label);
      if (g) g.items.push(h);
      else out.push({ label, items: [h] });
    }
    return out;
  }, [history, tr]);

  if (tab === 'tickets') {
    return (
      <div className="space-y-7 px-6 pt-2 pb-12">
        <div className="flex h-8 items-center">{tabs}</div>
        <TicketWallet />
      </div>
    );
  }

  if (history.length === 0) {
    return (
      <div className="px-6 pt-2">
        <div className="flex h-8 items-center">{tabs}</div>
        <EmptyState icon="history" title={tr('history.emptyTitle')} description={tr('history.emptyDesc')} />
      </div>
    );
  }

  let idx = 0;
  return (
    <div className="space-y-7 px-6 pt-2 pb-12">
      <div className="flex items-center justify-between">
        <div className="flex items-center gap-4">
          {tabs}
          <span className="t-xs t-num" style={{ color: 'var(--ink-3)' }}>
            {tr('history.count', { count: history.length })}
          </span>
        </div>
        <Button variant="ghost" size="sm" icon="trash" onClick={clearHistory}>
          {tr('history.clearHistory')}
        </Button>
      </div>
      {groups.map((g) => (
        <section key={g.label}>
          <h3 className="t-xs mb-2 px-1 font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
            {g.label}
          </h3>
          <div className="card p-1.5">
            {g.items.map((h) => (
              <HistoryRow key={h.path} h={h} index={idx++} />
            ))}
          </div>
        </section>
      ))}
    </div>
  );
};
