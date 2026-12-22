import React, { useEffect, useState } from 'react';
import { useT } from '../../i18n';
import { desktopBridge, type OnlineSub, type OnlineSubFilm } from '../../lib/bridge';
import { SubRows, SubSearchField, SubSources, type Picked } from '../SubResults';
import { useSubSearch } from '../subSearch';
import { PanelHead } from './PlayerPanels';

/** 在线字幕 in the player: one that is picked shows over the picture at once. */
export const OnlineSubsPanel: React.FC<{ onBack: () => void; maxH: number }> = ({ onBack, maxH }) => {
  const t = useT();
  const [film, setFilm] = useState<OnlineSubFilm | null>(null);
  const [picked, setPicked] = useState<Picked | null>(null);
  const [note, setNote] = useState<{ text: string; bad?: boolean } | null>(null);
  useEffect(() => {
    let live = true;
    void desktopBridge
      .onlineSubPlaying()
      .then((f) => live && setFilm(f))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, []);
  const s = useSubSearch(film, Boolean(film?.path));
  const pick = async (x: OnlineSub, save: boolean) => {
    setNote(null);
    const r = await desktopBridge.onlineSubApply(x.id, save);
    setPicked({ id: x.id, saved: save });
    if (save) setNote({ text: t(r.place === 'beside' ? 'onlineSubs.savedBeside' : 'onlineSubs.savedApp') });
  };
  return (
    <div className="osub flex flex-col" style={{ height: Math.min(maxH, 560) }}>
      <PanelHead title={t('onlineSubs.title')} onBack={onBack} />
      <div className="shrink-0 space-y-2.5 px-3 pb-2.5">
        <SubSearchField s={s} />
        <SubSources s={s} />
      </div>
      <div className="scroll-area min-h-0 flex-1 px-1.5 pb-2" style={{ scrollbarGutter: 'auto' }}>
        <SubRows compact s={s} filmSec={film?.durationSec ?? 0} picked={picked} onPick={pick} onError={(text) => setNote({ text, bad: true })} />
      </div>
      <div className="osub-note" data-open={note ? '' : undefined} data-bad={note?.bad || undefined}>
        <span>{note?.text}</span>
      </div>
    </div>
  );
};
