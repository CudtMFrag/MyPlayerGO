import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { desktopBridge, errorMessage, type OnlineSub, type OnlineSubFilm, type OnlineSubState } from '../lib/bridge';
import { openSettingsSection } from '../lib/settingsNav';
import { Icon } from './icons/Icon';
import { Button, IconButton } from './ui/Primitives';
import { Sheet } from './ui/Overlay';
import { SubRows, SubSearchField, SubSources, type Picked } from './SubResults';
import { useSubSearch } from './subSearch';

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
        {name || t('onlineSubs.none')}
      </span>
      {name && temp && <span className="shrink-0 text-white/50">{t('onlineSubs.once')}</span>}
      <button type="button" className="shrink-0 font-semibold text-white underline-offset-2 hover:underline" onClick={name ? forget : () => subs.setOpen(true)}>
        {name ? t('onlineSubs.remove') : t('onlineSubs.find')}
      </button>
    </div>
  );
};

export const OnlineSubsSheet: React.FC<{ subs: OnlineSubs | null; onPlay: () => void }> = ({ subs, onPlay }) => {
  const t = useT();
  const { showToast, setNav } = useApp();
  const [picked, setPicked] = useState<Picked | null>(null);
  const open = Boolean(subs?.open);
  const film = subs?.film;
  const s = useSubSearch(film, open);
  useEffect(() => {
    if (open) setPicked(null);
  }, [open]);
  const close = () => subs?.setOpen(false);

  const pick = async (x: OnlineSub, save: boolean) => {
    if (!subs) return;
    if (save) {
      const r = await desktopBridge.onlineSubSave(subs.film, x.id);
      showToast(t(r.place === 'beside' ? 'onlineSubs.savedBeside' : 'onlineSubs.savedApp'));
    } else await desktopBridge.onlineSubUse(subs.film, x.id);
    setPicked({ id: x.id, saved: save });
    subs.refresh();
  };

  return (
    <Sheet
      open={open}
      onClose={close}
      width={660}
      title={t('onlineSubs.title')}
      subtitle={film?.title || film?.file}
      leading={
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--accent-soft)', color: 'var(--accent-ink)' }}>
          <Icon name="subtitles" level="nav" size={20} />
        </span>
      }
      footer={
        <>
          <div className="flex-1" />
          <Button variant="ghost" onClick={close}>
            {t('common.close')}
          </Button>
          <Button
            variant="primary"
            icon="play"
            disabled={!picked}
            onClick={() => {
              close();
              onPlay();
            }}
          >
            {t('common.play')}
          </Button>
        </>
      }
    >
      <div className="sf">
        <SubSearchField s={s} />
        <div className="mt-3 mb-3.5">
          <SubSources
            s={s}
            onKey={() => {
              close();
              openSettingsSection('playback', setNav);
            }}
          />
        </div>
        {/* One height, whatever is in it: nothing jumps while results come. */}
        <div className="-mx-1 h-[min(46vh,430px)] overflow-y-auto px-1" style={{ scrollbarGutter: 'stable' }}>
          <SubRows s={s} filmSec={film?.durationSec ?? 0} picked={picked} onPick={pick} onError={showToast} />
        </div>
      </div>
    </Sheet>
  );
};
