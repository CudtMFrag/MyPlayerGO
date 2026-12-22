import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { desktopBridge, errorMessage, type OnlineSub, type OnlineSubFilm, type OnlineSubSource, type OnlineSubState } from '../lib/bridge';
import { formatDuration } from '../data/mockData';
import { Icon } from './icons/Icon';
import { Button, IconButton, PasswordField, Segmented, TextField } from './ui/Primitives';
import { Sheet } from './ui/Overlay';

/**
 * 在线字幕 on a film's page: a button in the row of actions, a line under it
 * when the film has no subtitles (it only offers, nothing is looked for by
 * itself) or when one was picked, and the sheet that searches. A subtitle
 * found is used once or saved.
 */

export interface OnlineSubs {
  film: OnlineSubFilm;
  state: OnlineSubState | null;
  refresh: () => void;
  open: boolean;
  setOpen: (on: boolean) => void;
}

/** film null: this title takes none (a disc, a series). */
export function useOnlineSubs(film: OnlineSubFilm | null): OnlineSubs | null {
  const { isDesktop } = useApp();
  const [state, setState] = useState<OnlineSubState | null>(null);
  const [open, setOpen] = useState(false);
  const latest = useRef(film);
  latest.current = film;
  const id = film ? `${film.serverId}|${film.itemId}|${film.path}` : '';
  const refresh = useCallback(() => {
    const f = latest.current;
    if (!isDesktop || !f) return;
    desktopBridge
      .onlineSubState(f)
      .then((s) => latest.current && `${latest.current.serverId}|${latest.current.itemId}|${latest.current.path}` === id && setState(s))
      .catch(() => {});
  }, [isDesktop, id]);
  useEffect(() => {
    setState(null);
    setOpen(false);
    refresh();
  }, [refresh]);
  return film && isDesktop ? { film, state, refresh, open, setOpen } : null;
}

export const OnlineSubsButton: React.FC<{ subs: OnlineSubs | null }> = ({ subs }) => {
  const t = useT();
  if (!subs) return null;
  return <IconButton icon="subtitles" label={t('onlineSubs.title')} size="lg" className="detail-glass" on={Boolean(subs.state?.name)} onClick={() => subs.setOpen(true)} />;
};

/** inside: how many subtitles the film itself has (undefined: not known yet). */
export const OnlineSubsLine: React.FC<{ subs: OnlineSubs | null; inside?: number }> = ({ subs, inside }) => {
  const t = useT();
  const { showToast } = useApp();
  if (!subs?.state) return null;
  const { name, temp, beside } = subs.state;
  if (!name && (inside !== 0 || beside.length > 0)) return null;
  const forget = () =>
    void desktopBridge
      .onlineSubForget(subs.film)
      .then(subs.refresh)
      .catch((e) => showToast(errorMessage(e)));
  return (
    <div className="t-xs anim-fade mt-3.5 flex min-w-0 items-center gap-2 text-white/70">
      <Icon name="subtitles" size={14} still />
      <span className="min-w-0 truncate" title={name || undefined}>
        {name ? t(temp ? 'onlineSubs.usingOnce' : 'onlineSubs.using', { name }) : t('onlineSubs.none')}
      </span>
      <button type="button" className="shrink-0 font-semibold text-white underline-offset-2 hover:underline" onClick={name ? forget : () => subs.setOpen(true)}>
        {name ? t('onlineSubs.remove') : t('onlineSubs.find')}
      </button>
    </div>
  );
};

const LANGS = { 'zh-Hans': 'onlineSubs.hans', 'zh-Hant': 'onlineSubs.hant', en: 'onlineSubs.en' } as const;

/** Where a key comes from. */
const KEY_PAGE: Partial<Record<OnlineSubSource, string>> = { assrt: 'https://assrt.net/usercp.php', opensubtitles: 'https://www.opensubtitles.com/consumers' };

export const OnlineSubsSheet: React.FC<{ subs: OnlineSubs | null; onPlay: () => void }> = ({ subs, onPlay }) => {
  const t = useT();
  const { showToast } = useApp();
  const [query, setQuery] = useState('');
  const [list, setList] = useState<OnlineSub[] | null>(null);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState('');
  const [picked, setPicked] = useState<{ id: string; saved: boolean } | null>(null);
  const [source, setSource] = useState<OnlineSubSource>('xunlei');
  // The key form: asked for by the source, or opened to change the key.
  const [keyForm, setKeyForm] = useState(false);
  const [key, setKey] = useState('');
  const run = useRef(0);
  const open = Boolean(subs?.open);
  const film = subs?.film;

  const search = useCallback(
    (q: string) => {
      if (!film) return;
      const n = ++run.current;
      setList(null);
      setError('');
      desktopBridge
        .onlineSubSearch(film, q)
        .then((r) => {
          if (n !== run.current) return;
          setSource(r.source);
          setKeyForm(r.needKey);
          if (r.needKey) {
            setList([]);
            return;
          }
          setQuery(r.query);
          setList(r.list);
        })
        .catch((e) => {
          if (n !== run.current) return;
          setList([]);
          setError(errorMessage(e));
        });
    },
    [film],
  );
  const searchRef = useRef(search);
  searchRef.current = search;
  useEffect(() => {
    if (!open) {
      run.current++;
      return;
    }
    setPicked(null);
    setQuery('');
    setKeyForm(false);
    searchRef.current('');
  }, [open]);

  const typed = useRef('');
  typed.current = query;
  const choose = (src: OnlineSubSource) => {
    setSource(src);
    setPicked(null);
    setKeyForm(false);
    setKey('');
    setList(null);
    void desktopBridge
      .onlineSubSetSource(src)
      .then(() => searchRef.current(typed.current))
      .catch((e) => showToast(errorMessage(e)));
  };
  const saveKey = async () => {
    try {
      await desktopBridge.onlineSubSetKey(source, key);
      setKey('');
      searchRef.current(typed.current);
    } catch (e) {
      showToast(errorMessage(e));
    }
  };

  const pick = async (s: OnlineSub, save: boolean) => {
    if (!subs || busy) return;
    setBusy(s.id + (save ? ':save' : ':use'));
    try {
      if (save) {
        const r = await desktopBridge.onlineSubSave(subs.film, s.id);
        showToast(t(r.place === 'beside' ? 'onlineSubs.savedBeside' : 'onlineSubs.savedApp', { name: r.name }));
      } else {
        await desktopBridge.onlineSubUse(subs.film, s.id);
        showToast(t('onlineSubs.usedOnce'));
      }
      setPicked({ id: s.id, saved: save });
      subs.refresh();
    } catch (e) {
      showToast(errorMessage(e));
    } finally {
      setBusy('');
    }
  };

  const filmSec = film?.durationSec ?? 0;
  const rows = useMemo(() => list ?? [], [list]);
  return (
    <Sheet
      open={open}
      onClose={() => subs?.setOpen(false)}
      width={640}
      title={t('onlineSubs.title')}
      subtitle={film?.title || film?.file}
      leading={
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--accent-soft)', color: 'var(--accent-ink)' }}>
          <Icon name="subtitles" level="nav" size={20} />
        </span>
      }
      footer={
        <>
          <span className="t-xs min-w-0 flex-1 truncate" style={{ color: 'var(--ink-3)' }}>
            {t('onlineSubs.source', { name: source === 'xunlei' ? t('onlineSubs.xunlei') : source === 'assrt' ? t('onlineSubs.assrt') : 'OpenSubtitles' })}
          </span>
          <Button variant="ghost" onClick={() => subs?.setOpen(false)}>
            {t('common.close')}
          </Button>
          <Button
            variant="primary"
            icon="play"
            disabled={!picked}
            onClick={() => {
              subs?.setOpen(false);
              onPlay();
            }}
          >
            {t('common.play')}
          </Button>
        </>
      }
    >
      <div className="mb-3 flex items-center gap-2">
        <Segmented<OnlineSubSource>
          stretch
          size="sm"
          value={source}
          onChange={choose}
          options={[
            { value: 'xunlei', label: t('onlineSubs.xunlei') },
            { value: 'assrt', label: t('onlineSubs.assrt') },
            { value: 'opensubtitles', label: 'OpenSubtitles' },
          ]}
        />
        {source !== 'xunlei' && !keyForm && <IconButton icon="password" label={t('onlineSubs.changeKey')} size="sm" onClick={() => setKeyForm(true)} />}
      </div>
      {keyForm && source !== 'xunlei' && (
        <form
          className="anim-fade mb-3 space-y-2.5 rounded-[12px] p-3.5"
          style={{ background: 'var(--ctl-base)' }}
          onSubmit={(e) => {
            e.preventDefault();
            void saveKey();
          }}
        >
          <PasswordField label={t(source === 'assrt' ? 'onlineSubs.assrtKey' : 'onlineSubs.openSubKey')} value={key} onChange={(e) => setKey(e.target.value)} />
          <div className="flex items-center gap-2">
            <button type="button" className="t-xs min-w-0 flex-1 truncate text-left underline-offset-2 hover:underline" style={{ color: 'var(--accent-ink)' }} onClick={() => void desktopBridge.openExternal(KEY_PAGE[source] ?? '').catch(() => {})}>
              {t('onlineSubs.getKey')}
            </button>
            <Button type="submit" size="sm" variant="primary" disabled={!key.trim()}>
              {t('common.save')}
            </Button>
          </div>
        </form>
      )}
      <form
        className="mb-3 flex items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          search(query);
        }}
      >
        <TextField containerClassName="min-w-0 flex-1" value={query} aria-label={t('onlineSubs.query')} placeholder={t('onlineSubs.query')} onChange={(e) => setQuery(e.target.value)} />
        <Button type="submit" icon="search" loading={list === null}>
          {t('onlineSubs.search')}
        </Button>
      </form>
      <div className="min-h-[320px]">
        {list === null ? (
          <div className="space-y-2">
            {Array.from({ length: 6 }).map((_, i) => (
              <div key={i} className="skeleton h-[54px] rounded-[12px]" />
            ))}
          </div>
        ) : rows.length === 0 ? (
          <div className="t-base py-14 text-center" style={{ color: 'var(--ink-3)' }}>
            {keyForm ? t('onlineSubs.needKey') : error || t('onlineSubs.empty')}
          </div>
        ) : (
          <div className="anim-fade space-y-1.5">
            {rows.map((s) => {
              const off = filmSec > 0 && s.durationSec > 0 ? s.durationSec - filmSec : 0;
              const mine = picked?.id === s.id;
              return (
                <div key={s.id} className="flex items-center gap-3 rounded-[12px] px-3.5 py-2.5" style={{ background: mine ? 'var(--accent-soft)' : 'var(--ctl-base)' }}>
                  <div className="min-w-0 flex-1">
                    <div className="t-base truncate font-medium" title={s.name}>
                      {s.name}
                    </div>
                    <div className="t-xs t-num mt-0.5 flex items-center gap-x-3" style={{ color: 'var(--ink-3)' }}>
                      {s.best && <span style={{ color: 'var(--ok)' }}>{t('onlineSubs.fits')}</span>}
                      <span>{s.lang in LANGS ? t(LANGS[s.lang as keyof typeof LANGS]) : t('onlineSubs.unknownLang')}</span>
                      {s.ext && <span>{s.ext.toUpperCase()}</span>}
                      {s.durationSec > 0 && <span style={off > 60 ? { color: 'var(--warn)' } : undefined}>{t('onlineSubs.lasts', { time: formatDuration(s.durationSec) })}</span>}
                    </div>
                  </div>
                  <Button size="sm" variant="ghost" disabled={Boolean(busy)} loading={busy === `${s.id}:use`} onClick={() => void pick(s, false)}>
                    {t(mine && !picked?.saved ? 'onlineSubs.picked' : 'onlineSubs.use')}
                  </Button>
                  <Button size="sm" disabled={Boolean(busy) || (mine && picked?.saved)} loading={busy === `${s.id}:save`} onClick={() => void pick(s, true)}>
                    {t(mine && picked?.saved ? 'onlineSubs.saved' : 'common.save')}
                  </Button>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </Sheet>
  );
};
