import React, { useEffect, useState } from 'react';
import { useApp } from '../../context/AppStore';
import { getLocale, useT } from '../../i18n';
import { desktopBridge } from '../../lib/bridge';
import { openOnline, search, useOnline } from '../../lib/search/store';
import type { MetaView } from '../../types/app';
import { Icon } from '../icons/Icon';
import { Sheet } from '../ui/Overlay';
import { Button } from '../ui/Primitives';

/** A film or series found online (not in the library): its details, a link
 * to its TMDB page, and a search of the files for it. */
export const OnlineSheet: React.FC = () => {
  const t = useT();
  const c = useOnline();
  const { isDesktop, setSearchQuery, setNav } = useApp();
  const [detail, setDetail] = useState<MetaView | null>(null);
  const [shown, setShown] = useState(c);
  useEffect(() => {
    if (c) setShown(c);
    setDetail(null);
    if (!c || !isDesktop) return;
    let dead = false;
    void desktopBridge
      .metaPreview(c.source, c.kind, c.id)
      .then((m) => {
        if (!dead) setDetail(m);
      })
      .catch(() => {});
    return () => {
      dead = true;
    };
  }, [c, isDesktop]);

  const cand = c ?? shown;
  if (!cand) return null;
  const tmdb = (cand.source || 'tmdb') === 'tmdb';
  const url = tmdb ? `https://www.themoviedb.org/${cand.kind === 'tv' ? 'tv' : 'movie'}/${cand.id}` : '';
  const poster = detail?.posterUrl || cand.posterUrl;
  const overview = detail?.overview || cand.overview;
  const facts = [cand.year ? String(cand.year) : '', cand.kind === 'tv' ? t('common.series') : t('common.movie'), detail?.runtimeMin ? t('search.minutes', { count: detail.runtimeMin }) : '', detail?.rating ? `TMDB ${detail.rating.toFixed(1)}` : ''].filter(Boolean);

  return (
    <Sheet
      open={Boolean(c)}
      onClose={() => openOnline(null)}
      width={620}
      title={t('search.onlineTitle')}
      footer={
        <div className="flex w-full items-center justify-end gap-2">
          <Button
            icon="search"
            onClick={() => {
              openOnline(null);
              search.setScope('files');
              setSearchQuery(cand.originalTitle || cand.title);
              setNav('search');
            }}
          >
            {t('search.findInFiles')}
          </Button>
          {url && (
            <Button variant="primary" icon="external-link" onClick={() => void desktopBridge.openExternal(url).catch(() => window.open(url, '_blank'))}>
              {t('search.openTmdb')}
            </Button>
          )}
        </div>
      }
    >
      <div className="flex gap-5" data-search-keep>
        <div className="sr-tile-art shrink-0" style={{ width: 132, aspectRatio: '2 / 3' }}>
          {poster ? (
            <img src={poster} alt="" draggable={false} />
          ) : (
            <span className="sr-tile-icon">
              <Icon name={cand.kind === 'tv' ? 'tv' : 'film'} size={30} still />
            </span>
          )}
        </div>
        <div className="min-w-0 flex-1 space-y-2.5" style={{ userSelect: 'text' }}>
          <div>
            <div className="t-lg font-semibold">{detail?.title || cand.title}</div>
            {(detail?.originalTitle || cand.originalTitle) && (detail?.originalTitle || cand.originalTitle) !== (detail?.title || cand.title) && (
              <div className="t-base" style={{ color: 'var(--ink-3)' }}>
                {detail?.originalTitle || cand.originalTitle}
              </div>
            )}
          </div>
          <div className="flex flex-wrap gap-1.5">
            {facts.map((f) => (
              <span key={f} className="sb-badge" style={{ height: 20, fontSize: 11, fontWeight: 600, letterSpacing: 0 }}>
                {f}
              </span>
            ))}
            <span className="sb-badge" style={{ height: 20, fontSize: 11, fontWeight: 600, letterSpacing: 0 }}>
              {t('search.notInLibrary')}
            </span>
          </div>
          {detail?.genres?.length ? (
            <div className="t-xs" style={{ color: 'var(--ink-2)' }}>
              {detail.genres.join(listSep())}
            </div>
          ) : null}
          {overview && (
            <p className="t-base" style={{ color: 'var(--ink-2)', display: '-webkit-box', WebkitLineClamp: 7, WebkitBoxOrient: 'vertical', overflow: 'hidden' }}>
              {overview}
            </p>
          )}
          {detail?.cast?.length ? (
            <div className="t-xs" style={{ color: 'var(--ink-3)' }}>
              {detail.cast
                .slice(0, 6)
                .map((p) => p.name)
                .join(listSep())}
            </div>
          ) : null}
        </div>
      </div>
    </Sheet>
  );
};

/** How a list is joined in the UI language. */
export function listSep(): string {
  return getLocale().startsWith('zh') ? '，' : ', ';
}
