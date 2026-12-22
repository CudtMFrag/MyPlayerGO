import React, { useEffect, useState } from 'react';
import { useApp } from '../context/AppStore';
import { formatRuntime, t, useT } from '../i18n';
import { desktopBridge } from '../lib/bridge';
import { formatBytes, playablePath } from '../lib/servers';
import { formatDuration } from '../data/mockData';
import { Icon } from './icons/Icon';
import { IconButton } from './ui/Primitives';
import { StickyBack } from './ui/StickyBack';
import { useContextMenu } from './ui/ContextMenu';
import { useItemMenus } from './menus';
import { PosterArt } from './PosterArt';
import { qualityChips } from './MediaCard';
import { CopyName, MediaInfo, Overview } from './ms/MSPages';
import { useImmersive } from './ms/msCore';
import type { ItemDetail, MediaItem, MSSource, MSStream, ProbeResult } from '../types/app';
import { useFullBackdrop } from '../lib/backdrop';
import { metaKey, metaToDetail, useMeta, withMeta } from '../lib/meta';
import { resumeSec, watchProgress } from '../lib/resume';
import { ticketable, useMakeTicket } from './ticket/TicketSheet';
import { sourceFromItem } from './ticket/ticketModel';
import { DownloadButton } from './DownloadControls';
import { OnlineSubsButton, OnlineSubsLine, OnlineSubsSheet, useOnlineSubs } from './OnlineSubs';
import { markable, useWatchedMarks } from './watched';
import { canDownload, requestFromItem } from '../lib/downloads';

function runtime(sec: number): string {
  return formatRuntime(sec);
}

/** A probed file in the shape the media-server pages' 媒体信息 reads: its
 * own length, streams and sizes (which can differ from the scraped
 * edition's, an extended cut for instance). */
function probeToSources(item: MediaItem, p: ProbeResult): MSSource[] {
  const v = p.video;
  // The probe spells transfers in capitals ("PQ", "HLG").
  const tf = (v?.transfer || '').toLowerCase();
  const streams: MSStream[] = [];
  let idx = 0;
  for (const t of p.tracks) {
    if (t.type === 'video') {
      if (t.image) continue;
      const first = !streams.some((s) => s.type === 'Video');
      streams.push({
        type: 'Video',
        index: idx++,
        codec: t.codec,
        profile: t.profile || (first ? v?.profile : undefined),
        title: t.title || undefined,
        width: t.width || (first ? v?.width : undefined),
        height: t.height || (first ? v?.height : undefined),
        frameRate: t.fps || (first ? v?.fps : undefined),
        bitDepth: first && v?.pixelFormat ? (/10|p010/.test(v.pixelFormat) ? 10 : /12/.test(v.pixelFormat) ? 12 : 8) : undefined,
        // Jellyfin's spelling (bt2020), which the stream card expects.
        colorPrimaries: first && v?.primaries ? v.primaries.replace(/^bt\./i, 'bt') : undefined,
        colorTransfer: first ? (tf === 'pq' ? 'smpte2084' : tf === 'hlg' ? 'arib-std-b67' : v?.transfer) : undefined,
        videoRange: first ? (tf === 'pq' || tf === 'hlg' ? 'HDR' : 'SDR') : undefined,
        videoRangeType: first ? (v?.hdrFormat?.includes('HDR10+') ? 'HDR10Plus' : tf === 'hlg' ? 'HLG' : tf === 'pq' ? 'HDR10' : 'SDR') : undefined,
        dvProfile: (first ? v?.doviProfile : undefined) || t.doviProfile || undefined,
        isDefault: t.default,
      });
    } else if (t.type === 'audio') {
      streams.push({ type: 'Audio', index: idx++, codec: t.codec, profile: t.profile, title: t.title || undefined, language: t.lang || undefined, channels: t.channelCount, channelLayout: t.channels, sampleRate: t.sampleRate, isDefault: t.default, isForced: t.forced, isExternal: t.external });
    } else {
      streams.push({ type: 'Subtitle', index: idx++, codec: t.codec, title: t.title || undefined, language: t.lang || undefined, isDefault: t.default, isForced: t.forced, isExternal: t.external });
    }
  }
  return [{ id: item.id, name: item.title, path: item.path, container: p.format, size: p.sizeBytes || item.sizeBytes, bitrate: p.bitrateMbps ? p.bitrateMbps * 1_000_000 : undefined, streams }];
}

const sourceName = (s: string) => ({ tmdb: 'TMDB', bangumi: 'Bangumi', tvmaze: 'TVmaze', itunes: 'Apple TV', nfo: 'NFO', local: t('detail.sourceLocal'), custom: t('common.custom') }[s] ?? s);

/** The page's side padding (the same as a media server's detail pages). */
const PAD = 40;

/**
 * A film's page for a file on the user's own folders (scraped, or a media
 * server's item from the history): the same immersive layout as Jellyfin's
 * pages — the backdrop from the window's top edge, the logo or title with
 * the plain names to copy, one obvious 播放 / 继续播放, then the overview
 * with the short facts beside it, the cast and the file.
 */
export const MediaDetail: React.FC<{ item: MediaItem; onBack: () => void }> = ({ item: rawItem, onBack }) => {
  const t = useT();
  useImmersive();
  const scraped = useMeta(rawItem);
  const item = withMeta(rawItem, scraped);
  const { isDesktop, playItem, favoriteIds, toggleFavorite, openMediaInfo, servers } = useApp();
  const menu = useContextMenu();
  const menus = useItemMenus();
  const { history } = useApp();
  const makeTicket = useMakeTicket();
  const [serverDetail, setServerDetail] = useState<ItemDetail | null>(null);
  const [heroLoaded, setHeroLoaded] = useState(false);
  const server = servers.find((s) => s.id === item.serverId);
  const isMediaServer = server?.protocol === 'Jellyfin' || server?.protocol === 'Emby' || server?.protocol === 'Plex';

  useEffect(() => {
    if (!isDesktop || !isMediaServer || !item.remoteId) return;
    let alive = true;
    desktopBridge
      .mediaServerDetail(item.serverId, item.remoteId)
      .then((r) => alive && setServerDetail(r))
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [isDesktop, isMediaServer, item.serverId, item.remoteId]);

  // The file itself (its real length and streams): a media server describes
  // its own; a file on the user's folders is probed.
  const [probe, setProbe] = useState<ProbeResult | null>(null);
  useEffect(() => {
    if (!isDesktop || isMediaServer || !rawItem.isRealFile) return;
    let alive = true;
    desktopBridge
      .probeMedia(rawItem.serverId, playablePath(rawItem))
      .then((r) => alive && setProbe(r))
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [isDesktop, isMediaServer, rawItem]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const t = e.target as HTMLElement | null;
      if (e.key === 'Backspace' && !(t && (t.tagName === 'INPUT' || t.tagName === 'TEXTAREA' || t.isContentEditable))) {
        e.preventDefault();
        onBack();
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onBack]);

  // A media server's details, else what was scraped for the file.
  const d = serverDetail ?? (scraped ? metaToDetail(scraped, rawItem.title) : null);
  const backdrop = useFullBackdrop(d?.backdropUrl || item.backdropUrl, scraped && !serverDetail ? metaKey(rawItem) : undefined);
  const poster = d?.posterUrl || item.posterUrl;
  const logo = d?.logoUrl || item.logoUrl;
  const at = watchProgress(item, history);
  const progress = at > 0.02 && at < 0.95 ? at : 0;
  const resumeAt = progress > 0 ? resumeSec(item, history) : 0;
  const fav = favoriteIds.has(item.id);
  const { isWatched, setWatched } = useWatchedMarks();
  const watched = isWatched(rawItem);
  const chips = qualityChips(item);
  const isEp = d?.type === 'Episode';
  const title = (isEp ? d?.seriesName : d?.name) || item.title;
  const original = d?.originalTitle && d.originalTitle !== title ? d.originalTitle : '';
  const year = d?.year || item.year;
  const genres = d?.genres ?? [];
  const facts: [string, React.ReactNode][] = [];
  if (genres.length) facts.push([t('detail.genre'), genres.slice(0, 4).join(t('common.listSep'))]);
  if (year) facts.push([isEp ? t('detail.premiere') : t('detail.year'), String(year)]);
  // The file's own length first; the scraped edition's beside it when they
  // differ (an extended cut).
  const fileSec = probe?.durationSec || item.durationSec;
  const metaSec = d?.runtimeSec ?? 0;
  if (fileSec || metaSec) {
    const differs = fileSec > 0 && metaSec > 0 && Math.abs(fileSec - metaSec) > 120;
    facts.push([t('detail.runtime'), differs ? t('detail.runtimeWithMeta', { file: runtime(fileSec), meta: runtime(metaSec) }) : runtime(fileSec || metaSec)]);
  }
  const disc = item.hasBlurayMenu || item.container === 'BDMV' || item.container === 'ISO';
  const subs = useOnlineSubs(
    rawItem.isRealFile && !disc
      ? {
          serverId: rawItem.serverId,
          path: rawItem.path,
          itemId: isMediaServer ? rawItem.remoteId ?? '' : '',
          file: (isMediaServer ? d?.sources?.[0]?.path : rawItem.path)?.split(/[\\/]/).pop() ?? '',
          title,
          originalTitle: original,
          year: year || 0,
          season: scraped?.season ?? 0,
          episode: scraped?.episode ?? 0,
          durationSec: fileSec || 0,
        }
      : null,
  );
  const inside = probe ? probe.tracks.filter((x) => x.type === 'sub').length : serverDetail?.sources?.[0]?.streams.filter((x) => x.type === 'Subtitle').length;
  if (scraped?.source) facts.push([t('detail.source'), sourceName(scraped.source)]);
  const size = item.sizeBytes ? formatBytes(item.sizeBytes) : item.fileSize && item.fileSize !== '-' ? item.fileSize : '';

  return (
    <div className="ms-detail detail-page anim-fade relative min-h-full">
      <StickyBack onBack={onBack} pad={PAD} />
      <div className="ms-backdrop" aria-hidden="true">
        {backdrop ? (
          <img src={backdrop} alt="" draggable={false} onLoad={() => setHeroLoaded(true)} className="detail-backdrop" data-loaded={heroLoaded || undefined} />
        ) : poster ? (
          <img src={poster} alt="" draggable={false} className="ms-backdrop-poster" />
        ) : (
          <PosterArt media={item} aspect="wide" bare className="h-full w-full opacity-60" />
        )}
        <div className="ms-backdrop-scrim" />
      </div>

      {/* Hero */}
      <div className="relative z-[1] flex flex-col" style={{ minHeight: 'min(66vh, 680px)', padding: `8px ${PAD}px 30px` }}>
        <div className="h-10" />
        <div className="flex-1" />
        <div className="max-w-[720px]">
          {logo ? (
            <>
              <img src={logo} alt={title} draggable={false} className="detail-logo mb-3 max-h-[130px] max-w-[min(460px,80%)] object-contain object-left" />
              <div className="ms-names t-base mb-3.5 font-medium text-white/80">
                <CopyName text={title} />
                {original && <CopyName text={original} label={t('detail.copyOriginal')} className="text-white/55" />}
              </div>
            </>
          ) : (
            <>
              <h1 className="detail-title mb-2 text-[44px] leading-[1.08] font-semibold tracking-[-0.02em] text-white">
                <CopyName text={title} />
              </h1>
              {original ? (
                <div className="ms-names t-base mb-3.5 font-medium text-white/60">
                  <CopyName text={original} label={t('detail.copyOriginal')} />
                </div>
              ) : (
                <div className="mb-1.5" />
              )}
            </>
          )}
          {isEp && (d?.episodeLabel || d?.name) && (
            <div className="t-xl mb-2 font-semibold text-white">
              {d?.episodeLabel}
              {d?.episodeLabel && d?.name ? ' ' : ''}
              {d?.name !== title ? d?.name : ''}
            </div>
          )}
          <div className="t-base flex flex-wrap items-center gap-x-3.5 gap-y-1.5 text-white/80">
            {d && d.rating > 0 && (
              <span className="flex items-center gap-1 font-semibold text-white">
                <Icon name="star" size={14} still color="#f5c518" />
                {d.rating.toFixed(1)}
              </span>
            )}
            {year ? <span>{year}</span> : null}
            {d?.officialRating && <span className="ms-rating-frame">{d.officialRating}</span>}
            {(fileSec || metaSec) > 0 && <span>{runtime(fileSec || metaSec)}</span>}
            {genres.length > 0 && <span>{genres.slice(0, 3).join(t('common.listSep'))}</span>}
          </div>
          {chips.length > 0 && (
            <div className="mt-3.5 flex gap-1.5">
              {chips.map((c) => (
                <span key={c} className="inline-flex h-[22px] items-center rounded-[6px] px-2 text-[11px] font-bold tracking-[0.04em] text-white" style={{ background: 'rgba(255,255,255,0.14)', boxShadow: 'inset 0 0 0 0.5px rgba(255,255,255,0.22)' }}>
                  {c}
                </span>
              ))}
            </div>
          )}
          <div className="mt-6 flex items-center gap-2.5">
            <button type="button" className="resume-pill" onClick={() => playItem(item)} data-kubai-trigger>
              {progress > 0 && <span className="resume-fill" style={{ transform: `scaleX(${progress})` }} />}
              <span className="relative flex items-center gap-2">
                <Icon name="play" size={17} still />
                {progress > 0 ? (resumeAt > 0 ? t('detail.resumeAt', { time: formatDuration(resumeAt) }) : t('menus.continuePlay')) : t('common.play')}
              </span>
            </button>
            {progress > 0 && <IconButton icon="rewind" label={t('detail.fromStart')} size="lg" className="detail-glass" onClick={() => playItem(item, { fromStart: true })} />}
            {(item.hasBlurayMenu || item.container === 'BDMV' || item.container === 'ISO') && (
              <IconButton icon="disc" label={t('detail.openBlurayMenu')} size="lg" className="detail-glass" onClick={() => playItem(item, { blurayMenu: true })} />
            )}
            <IconButton icon="heart" label={fav ? t('detail.unfavorite') : t('detail.favorite')} size="lg" className="detail-glass" on={fav} onClick={() => toggleFavorite(item.id)} />
            {markable(rawItem) && <IconButton icon="circle-check" label={watched ? t('ms.markUnplayed') : t('ms.markPlayed')} size="lg" className="detail-glass" on={watched} onClick={() => setWatched([rawItem], !watched)} />}
            <IconButton icon="info" label={t('detail.mediaInfo')} size="lg" className="detail-glass" onClick={() => openMediaInfo({ title: item.title, serverId: item.serverId, path: playablePath(item), display: item.path })} />
            {ticketable(rawItem.path) && <IconButton icon="ticket" label={t('ticket.make')} size="lg" className="detail-glass" onClick={() => makeTicket(sourceFromItem(rawItem, history))} />}
            <OnlineSubsButton subs={subs} />
            {canDownload(rawItem, servers) && <DownloadButton k={rawItem} request={() => requestFromItem(item)} className="detail-glass" />}
            <IconButton glyph="more" label={t('common.more')} size="lg" className="detail-glass" onClick={(e) => menu.openAt(e.currentTarget, () => menus.media(rawItem))} />
          </div>
          <OnlineSubsLine subs={subs} inside={inside} />
        </div>
      </div>

      {/* Body */}
      <div className="relative z-[1] space-y-11" style={{ padding: `0 ${PAD}px 96px` }}>
        {(d?.tagline || d?.overview) && facts.length > 0 ? (
          <div className="ms-detail-cols">
            <div className="min-w-0 max-w-[880px]">
              <Overview tagline={d?.tagline} text={d?.overview} />
            </div>
            <FactGrid rows={facts} side />
          </div>
        ) : (
          <>
            {(d?.tagline || d?.overview) && (
              <div className="min-w-0 max-w-[880px]">
                <Overview tagline={d?.tagline} text={d?.overview} />
              </div>
            )}
            {facts.length > 0 && <FactGrid rows={facts} />}
          </>
        )}
        {d && d.people.length > 0 && (
          <section>
            <h2 className="t-lg mb-3.5 font-semibold">{t('detail.castAndCrew')}</h2>
            <div className="flex gap-4 overflow-x-auto pb-2" style={{ scrollbarWidth: 'none' }}>
              {d.people.map((p, i) => (
                <div key={`${p.name}-${i}`} className="anim-item w-[100px] shrink-0 text-center" style={{ '--i': Math.min(i, 14) } as React.CSSProperties}>
                  <div className="mx-auto h-[88px] w-[88px] overflow-hidden rounded-full" style={{ background: 'var(--bg-sunken)', boxShadow: 'inset 0 0 0 0.5px var(--line)' }}>
                    {p.imageUrl ? (
                      <img src={p.imageUrl} alt="" loading="lazy" draggable={false} className="h-full w-full object-cover" />
                    ) : (
                      <span className="flex h-full w-full items-center justify-center text-[22px] font-semibold" style={{ color: 'var(--ink-3)' }}>
                        {p.name.slice(0, 1)}
                      </span>
                    )}
                  </div>
                  <div className="t-xs mt-2 truncate font-medium" title={p.name}>
                    {p.name}
                  </div>
                  <div className="t-xs truncate" style={{ color: 'var(--ink-3)' }} title={p.role}>
                    {p.role || (p.type === 'Director' ? t('detail.roleDirector') : p.type === 'Writer' ? t('detail.roleWriter') : '')}
                  </div>
                </div>
              ))}
            </div>
          </section>
        )}
        {probe && <MediaInfo d={{ sources: probeToSources(rawItem, probe) }} />}
        <section className="ms-facts">
          <div className="ms-fact ms-fact-wide">
            <div className="t-xs mb-1.5" style={{ color: 'var(--ink-3)' }}>
              {t('detail.path')}
            </div>
            <div className="t-xs min-w-0 break-all leading-[1.7]" style={{ color: 'var(--ink-2)' }}>
              {item.path}
            </div>
          </div>
          {server && (
            <div className="ms-fact">
              <div className="t-xs mb-1.5" style={{ color: 'var(--ink-3)' }}>
                {t('detail.location')}
              </div>
              <div className="t-base">{server.name}</div>
            </div>
          )}
          {size && !probe && (
            <div className="ms-fact">
              <div className="t-xs mb-1.5" style={{ color: 'var(--ink-3)' }}>
                {t('detail.size')}
              </div>
              <div className="t-base t-num">{size}</div>
            </div>
          )}
        </section>
      </div>
      <OnlineSubsSheet subs={subs} onPlay={() => playItem(item)} />
    </div>
  );
};

const FactGrid: React.FC<{ rows: [string, React.ReactNode][]; side?: boolean }> = ({ rows, side }) => (
  <section className={side ? 'ms-facts ms-facts-side' : 'ms-facts'}>
    {rows.map(([k, v]) => (
      <div key={k} className="ms-fact">
        <div className="t-xs mb-1.5" style={{ color: 'var(--ink-3)' }}>
          {k}
        </div>
        <div className="t-base min-w-0">{v}</div>
      </div>
    ))}
  </section>
);
