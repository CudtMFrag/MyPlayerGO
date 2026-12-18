import React, { memo, useMemo, useState } from 'react';
import { Icon } from '../icons/Icon';
import { Glyph } from '../icons/Icon';
import { useT } from '../../i18n';
import { monogram, monogramHue } from '../../lib/iptv';
import type { GroupId, Hit } from '../../lib/search/engine';
import { highlight, type Query } from '../../lib/search/match';
import type { MessageKey } from '../../i18n';

/** Text with the characters the query matched marked. */
export const Hl: React.FC<{ text: string; q: Query }> = memo(({ text, q }) => {
  const ranges = useMemo(() => highlight(text, q), [text, q]);
  if (!ranges.length) return <>{text}</>;
  const out: React.ReactNode[] = [];
  let at = 0;
  ranges.forEach(([a, b], i) => {
    if (a > at) out.push(text.slice(at, a));
    out.push(
      <mark key={i} className="sb-hl">
        {text.slice(a, b)}
      </mark>,
    );
    at = b;
  });
  if (at < text.length) out.push(text.slice(at));
  return <>{out}</>;
});

/** A result's picture: its artwork, a channel's logo or monogram, else an icon. */
export const HitArt: React.FC<{ hit: Hit; className?: string; size?: number }> = ({ hit, className = 'sb-art', size = 16 }) => {
  const [broken, setBroken] = useState(false);
  const logo = Boolean(hit.channel && hit.art);
  if (hit.art && !broken) {
    return (
      <span className={className} data-shape={hit.shape} data-logo={logo || undefined}>
        <img src={hit.art} alt="" draggable={false} loading="lazy" onError={() => setBroken(true)} />
        {hit.progress !== undefined && (
          <span className="sb-art-progress">
            <span style={{ width: `${Math.round(hit.progress * 100)}%` }} />
          </span>
        )}
      </span>
    );
  }
  if (hit.monogram) {
    const hue = monogramHue(hit.monogram);
    return (
      <span className={className} data-shape={hit.shape} style={{ background: `oklch(0.42 0.07 ${hue})`, color: '#fff', fontWeight: 700, fontSize: size * 0.72 }}>
        {monogram(hit.monogram)}
      </span>
    );
  }
  return (
    <span className={className} data-shape={hit.shape}>
      <Icon name={hit.icon ?? 'film'} size={size} still />
    </span>
  );
};

export const GROUP_LABEL: Record<GroupId, MessageKey> = {
  films: 'search.group.films',
  series: 'search.group.series',
  episodes: 'search.group.episodes',
  music: 'search.group.music',
  people: 'search.group.people',
  channels: 'search.group.channels',
  servers: 'search.group.servers',
  folders: 'search.group.folders',
  files: 'search.group.files',
  actions: 'search.group.actions',
  online: 'search.group.online',
};

/** One result in the panel. */
export const HitRow: React.FC<{
  hit: Hit;
  q: Query;
  active: boolean;
  index: number;
  onPick: (hit: Hit) => void;
  onReveal?: (hit: Hit) => void;
  onHover: (index: number) => void;
}> = memo(({ hit, q, active, index, onPick, onReveal, onHover }) => {
  const t = useT();
  const revealable = Boolean(onReveal && ((hit.file && !hit.file.dir) || (hit.item && hit.item.isRealFile && !/^https?:/i.test(hit.item.path))));
  return (
    <div
      role="option"
      aria-selected={active}
      data-row={index}
      data-active={active}
      data-shape={hit.shape}
      className="sb-row"
      onMouseMove={() => onHover(index)}
      onMouseDown={(e) => e.preventDefault()}
      onClick={() => onPick(hit)}
    >
      <HitArt hit={hit} />
      <span className="sb-row-text">
        <span className="sb-row-title truncate">
          <Hl text={hit.title} q={q} />
          {hit.action?.place && (
            <span className="sb-row-sub" style={{ marginLeft: 8 }}>
              {hit.action.place}
            </span>
          )}
        </span>
        {hit.sub && !hit.action && (
          <span className="sb-row-sub truncate">
            <Hl text={hit.sub} q={q} />
          </span>
        )}
      </span>
      {hit.badges?.map((b) => (
        <span key={b} className="sb-badge">
          {b}
        </span>
      ))}
      {hit.side && <span className="sb-row-side">{hit.side}</span>}
      {revealable && (
        <button
          type="button"
          className="sb-row-go"
          aria-label={t('search.reveal')}
          data-tip={t('search.reveal')}
          onMouseDown={(e) => e.preventDefault()}
          onClick={(e) => {
            e.stopPropagation();
            onReveal?.(hit);
          }}
        >
          <Icon name="folder-open" size={14} still />
        </button>
      )}
      {hit.group === 'actions' && (
        <span className="sb-row-go" style={{ opacity: active ? 1 : undefined }}>
          <Glyph name="arrow-right" size={13} />
        </span>
      )}
    </div>
  );
});
