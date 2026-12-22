import React, { useEffect, useState } from 'react';
import { Switch } from '../ui/Primitives';
import { Select } from '../ui/Select';
import { useT } from '../../i18n';
import { desktopBridge, errorMessage, isMyGoDesktop, onDesktopEvent } from '../../lib/bridge';
import { useSubTransLangs } from '../../lib/subTransLangs';
import type { SubTransState } from '../../types/app';
import { PanelHead } from './PlayerPanels';
import { ExtDownload, extState, SUBTRANS_ID, useExtensions } from './playerExt';

const PREVIEW: SubTransState = { phase: '', done: 0, total: 0, engine: 'microsoft', ready: true, lang: 'zh-CN', both: false };

/** 字幕翻译's state, live. */
export function useSubTrans(): [SubTransState | null, (s: SubTransState) => void] {
  const [st, setSt] = useState<SubTransState | null>(isMyGoDesktop() ? null : PREVIEW);
  useEffect(() => {
    if (!isMyGoDesktop()) return;
    let live = true;
    void desktopBridge
      .subTransGet()
      .then((s) => live && setSt(s))
      .catch(() => {});
    const off = onDesktopEvent<SubTransState>('myplayergo:sub-translate', setSt);
    return () => {
      live = false;
      off();
    };
  }, []);
  return [st, setSt];
}

/** 翻译字幕: the selected subtitle into another language, shown as it comes. */
export const SubTranslatePanel: React.FC<{ onBack: () => void; maxH: number }> = ({ onBack, maxH }) => {
  const tr = useT();
  const { list } = useExtensions();
  const langs = useSubTransLangs();
  const [st, setSt] = useSubTrans();
  const [refused, setRefused] = useState('');
  const ext = extState(list, SUBTRANS_ID);
  const off = ext === 'ok' && list?.find((x) => x.id === SUBTRANS_ID)?.enabled === false;
  const run = (p: Promise<SubTransState>) => {
    setRefused('');
    p.then(setSt).catch((e) => setRefused(errorMessage(e)));
  };
  const busy = st?.phase === 'reading' || st?.phase === 'translating';
  const pct = st && st.total > 0 ? Math.round((st.done / st.total) * 100) : 0;
  const line =
    refused || (st?.phase === 'error' ? st.error : '') || (st?.phase === 'reading' ? tr('subTrans.reading') : st?.phase === 'translating' ? tr('subTrans.progress', { done: st.done, total: st.total }) : st?.phase === 'done' ? tr('subTrans.done') : '');
  const bad = Boolean(refused) || st?.phase === 'error';
  return (
    <div className="flex flex-col" style={{ maxHeight: maxH }}>
      <PanelHead title={tr('subTrans.title')} onBack={onBack} />
      <div className="scroll-area min-h-0 flex-1 px-3 pb-3" style={{ scrollbarGutter: 'auto' }}>
        <div className="space-y-3.5 rounded-[14px] p-3.5" style={{ background: 'rgba(255,255,255,0.05)', boxShadow: 'inset 0 0 0 0.5px rgba(255,255,255,0.06)' }}>
          {ext === 'missing' || ext === 'outdated' ? (
            <ExtDownload id={SUBTRANS_ID} text={tr('subTrans.needDownload')} update={ext === 'outdated'} />
          ) : off ? (
            <div className="t-xs text-white/55">{tr('subTrans.turnedOff')}</div>
          ) : !st ? null : (
            <>
              <div className="flex items-center justify-between gap-3">
                <span className="t-base text-white">{tr('subTrans.target')}</span>
                <Select ariaLabel={tr('subTrans.target')} width={170} value={st.lang} onChange={(v) => run(desktopBridge.subTransOptions(v, st.both))} options={langs} />
              </div>
              <div className="flex items-center justify-between gap-3">
                <span className="t-base text-white">{tr('subTrans.both')}</span>
                <Switch darkSurface checked={st.both} onChange={(on) => run(desktopBridge.subTransOptions(st.lang, on))} ariaLabel={tr('subTrans.both')} />
              </div>
              <div className="flex items-center justify-between gap-3">
                <span className="t-xs min-w-0 truncate text-white/55">{st.engine === 'ai' ? st.model || tr('subTrans.custom') : tr('subTrans.microsoft')}</span>
                <button
                  type="button"
                  onClick={() => run(busy ? desktopBridge.subTransStop() : desktopBridge.subTransStart())}
                  className="ease-ui shrink-0 rounded-full px-3.5 py-1.5 text-[12px] font-medium text-white hover:bg-white/20"
                  style={{ background: 'rgba(255,255,255,0.12)' }}
                >
                  {busy ? tr('common.stop') : st.phase === 'error' ? tr('common.retry') : tr('subTrans.start')}
                </button>
              </div>
              {busy && (
                <div className="h-1 overflow-hidden rounded-full" style={{ background: 'rgba(255,255,255,0.1)' }}>
                  <div className="h-full rounded-full bg-white/70" style={{ width: `${pct}%`, transition: 'width 200ms linear' }} />
                </div>
              )}
              {line && (
                <div className="t-xs t-num leading-[1.6]" style={{ color: bad ? 'rgba(255,200,120,0.85)' : 'rgba(255,255,255,0.55)' }}>
                  {line}
                </div>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  );
};
