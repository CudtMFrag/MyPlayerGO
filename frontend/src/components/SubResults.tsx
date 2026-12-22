import React, { useRef, useState } from 'react';
import { useT, type MessageKey } from '../i18n';
import { errorMessage, type OnlineSub, type OnlineSubSourceId } from '../lib/bridge';
import { formatDuration } from '../data/mockData';
import { Glyph, Icon } from './icons/Icon';
import { IconButton } from './ui/Primitives';
import { useGlide, type SubSearch } from './subSearch';
import './subSearch.css';

/** What 在线字幕 looks like, on a film's page and in the player. */

const SOURCE_NAME: Record<OnlineSubSourceId, MessageKey | null> = { xunlei: 'onlineSubs.xunlei', assrt: 'onlineSubs.assrt', opensubtitles: null };
const useSourceName = () => {
  const t = useT();
  return (id: OnlineSubSourceId) => {
    const k = SOURCE_NAME[id];
    return k ? t(k) : 'OpenSubtitles';
  };
};

export const SubSearchField: React.FC<{ s: SubSearch }> = ({ s }) => {
  const t = useT();
  const input = useRef<HTMLInputElement | null>(null);
  return (
    <form
      className="osub-field"
      onSubmit={(e) => {
        e.preventDefault();
        s.search(s.query.trim());
      }}
    >
      <Glyph name="search" size={15} strokeWidth={2} />
      <input ref={input} value={s.query} placeholder={t('onlineSubs.query')} aria-label={t('onlineSubs.query')} spellCheck={false} autoComplete="off" onChange={(e) => s.setQuery(e.target.value)} />
      <span className="osub-slot" data-open={s.query ? '' : undefined}>
        <span>
          <IconButton
            glyph="x"
            label={t('onlineSubs.clear')}
            size="sm"
            tone="ghost"
            onClick={() => {
              s.setQuery('');
              input.current?.focus();
            }}
          />
          <IconButton glyph="arrow-right" label={t('onlineSubs.search')} size="sm" onClick={() => s.search(s.query.trim())} />
        </span>
      </span>
    </form>
  );
};

/** The sources: a click takes one in or leaves it out. One without a key
 * leads to where it is entered. */
export const SubSources: React.FC<{ s: SubSearch; onKey?: () => void }> = ({ s, onKey }) => {
  const t = useT();
  const nameOf = useSourceName();
  return (
    <div className="flex flex-wrap gap-1.5">
      {s.sources.map((x) => {
        const on = x.on && x.ready;
        return (
          <button
            key={x.id}
            type="button"
            className="osub-chip"
            data-on={on || undefined}
            data-locked={!x.ready || undefined}
            aria-pressed={on}
            data-tip={!x.ready ? t('onlineSubs.needKey') : x.error || undefined}
            onClick={() => (x.ready ? s.toggle(x.id) : onKey?.())}
          >
            <span className="osub-slot" data-side="start" data-open={on || !x.ready || undefined}>
              <span>
                <Glyph name={x.ready ? 'check' : 'plus'} size={12} strokeWidth={2.4} />
              </span>
            </span>
            {nameOf(x.id)}
            <span className="osub-slot" data-side="end" data-open={(on && x.phase !== 'idle') || undefined}>
              <span>{x.phase === 'busy' ? <i className="osub-spin" /> : x.phase === 'error' ? <Glyph name="x" size={11} strokeWidth={2.4} /> : <span className="osub-count">{x.count}</span>}</span>
            </span>
          </button>
        );
      })}
    </div>
  );
};

const LANG_TILE: Record<string, string> = { 'zh-Hans': '简', 'zh-Hant': '繁', en: 'EN' };

export interface Picked {
  id: string;
  saved: boolean;
}

export const SubRows: React.FC<{
  s: SubSearch;
  filmSec: number;
  picked: Picked | null;
  /** Uses one (save: keeps it too). */
  onPick: (x: OnlineSub, save: boolean) => Promise<void>;
  onError: (text: string) => void;
  /** Narrow (the player): the whole row uses it, the name takes two lines. */
  compact?: boolean;
}> = ({ s, filmSec, picked, onPick, onError, compact }) => {
  const t = useT();
  const nameOf = useSourceName();
  const box = useRef<HTMLDivElement | null>(null);
  const [busy, setBusy] = useState<{ id: string; save: boolean } | null>(null);
  // The ones that turned out to be no subtitle: not tried again.
  const [bad, setBad] = useState<ReadonlySet<string>>(new Set());
  useGlide(box, s.rows);
  const many = s.sources.filter((x) => x.on && x.ready).length > 1;
  const pick = (x: OnlineSub, save: boolean) => {
    if (busy || bad.has(x.id)) return;
    setBusy({ id: x.id, save });
    onPick(x, save)
      .catch((e) => {
        onError(errorMessage(e));
        setBad((b) => new Set(b).add(x.id));
      })
      .finally(() => setBusy(null));
  };
  if (s.rows === null)
    return (
      <div className="osub-empty osub-wait">
        <i className="osub-spin" style={{ width: 20, height: 20, borderWidth: 2 }} />
      </div>
    );
  if (!s.rows.length) {
    const failed = s.sources.find((x) => x.phase === 'error');
    const none = !s.sources.some((x) => x.on && x.ready);
    return (
      <div className="osub-empty" key={none ? 'none' : 'empty'}>
        <Icon name="subtitles" size={26} still />
        {none ? t('onlineSubs.noSource') : failed ? failed.error : t('onlineSubs.empty')}
      </div>
    );
  }
  return (
    <div ref={box} className="osub-list" data-stale={s.stale || undefined}>
      {s.rows.map((x, i) => {
        const mine = picked?.id === x.id;
        const using = busy?.id === x.id && !busy.save;
        const dead = bad.has(x.id);
        const off = filmSec > 0 && x.durationSec > filmSec + 60;
        return (
          <div key={x.id} data-glide={x.id} data-picked={mine || undefined} data-bad={dead || undefined} data-tap={compact || undefined} className="osub-row osub-enter" style={{ '--i': i } as React.CSSProperties} onClick={compact ? () => !mine && pick(x, false) : undefined}>
            <span className="osub-tile" aria-hidden="true">
              <span>{compact && using ? <i className="osub-spin" style={{ width: 13, height: 13 }} /> : LANG_TILE[x.lang] ?? <Icon name="subtitles" size={compact ? 14 : 17} still />}</span>
              <span>
                <Glyph name="check" size={compact ? 14 : 16} strokeWidth={2.4} />
              </span>
            </span>
            <span className="min-w-0 flex-1">
              <span className="osub-name block">{x.name}</span>
              <span className="osub-meta">
                {x.best && <span className="osub-fit">{t('onlineSubs.fits')}</span>}
                {many && <span>{nameOf(x.source)}</span>}
                {x.ext && <span>{x.ext.toUpperCase()}</span>}
                {x.durationSec > 0 && <span style={off ? { color: 'var(--warn)' } : undefined}>{formatDuration(x.durationSec)}</span>}
              </span>
            </span>
            {!compact && (
            <button type="button" className="osub-use" disabled={Boolean(busy) || mine || dead} onClick={() => pick(x, false)}>
              <span className="osub-swap" data-hidden={using || mine || undefined}>
                {t('onlineSubs.use')}
              </span>
              <span className="osub-swap" data-hidden={using || !mine || undefined}>
                {t('onlineSubs.inUse')}
              </span>
              <span className="osub-swap" data-hidden={!using || undefined}>
                <i className="osub-spin block" style={{ width: 14, height: 14 }} />
              </span>
            </button>
            )}
            <IconButton
              icon={mine && picked?.saved ? 'circle-check' : 'download'}
              label={mine && picked?.saved ? t('onlineSubs.saved') : t('common.save')}
              size="sm"
              tone="ghost"
              on={mine && picked?.saved}
              disabled={Boolean(busy) || dead || (mine && picked?.saved)}
              onClick={(e) => {
                e.stopPropagation();
                pick(x, true);
              }}
            />
          </div>
        );
      })}
    </div>
  );
};
