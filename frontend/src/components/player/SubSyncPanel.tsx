import React, { useEffect, useState } from 'react';
import { useT } from '../../i18n';
import { desktopBridge, errorMessage, onDesktopEvent } from '../../lib/bridge';
import type { SubSyncState } from '../../types/app';
import { Switch } from '../ui/Primitives';
import { PanelHead } from './PlayerPanels';
import { ExtDownload, extState, SUBSYNC_ID, useExtensions } from './playerExt';

export const SubSyncPanel: React.FC<{ onBack: () => void; maxH: number }> = ({ onBack, maxH }) => {
  const tr = useT();
  const { list } = useExtensions();
  const [state, setState] = useState<SubSyncState>({ phase: '' });
  const [pending, setPending] = useState(false);
  const [extend, setExtend] = useState(false);
  const [error, setError] = useState('');
  useEffect(() => {
    let live = true;
    let received = false;
    const off = onDesktopEvent<SubSyncState>('myplayergo:sub-sync', (next) => {
      received = true;
      setState(next);
    });
    void desktopBridge.subSyncGet().then((next) => {
      if (live && !received) setState(next);
    }).catch((err) => live && setError(errorMessage(err)));
    return () => {
      live = false;
      off();
    };
  }, []);
  const ext = extState(list, SUBSYNC_ID);
  const enabled = list?.find((item) => item.id === SUBSYNC_ID)?.enabled;
  const busy = state.phase === 'running';
  const done = state.phase === 'done';
  const action = async () => {
    setPending(true);
    setError('');
    try {
      if (busy) await desktopBridge.subSyncCancel();
      else if (done) await desktopBridge.subSyncRestore();
      else await desktopBridge.subSyncStart(extend);
      setState(await desktopBridge.subSyncGet());
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setPending(false);
    }
  };
  const status = error || state.error || (
    busy ? tr('subSync.running') : done ? tr('subSync.done') : state.phase === 'unchanged' ? tr('subSync.unchanged') : ''
  );
  return (
    <div className="flex flex-col" style={{ maxHeight: maxH }}>
      <PanelHead title={tr('subSync.title')} onBack={onBack} />
      <div className="scroll-area min-h-0 flex-1 space-y-3 px-4 pb-4">
        {ext === 'missing' || ext === 'outdated' ? (
          <ExtDownload id={SUBSYNC_ID} text={tr('subSync.needDownload')} update={ext === 'outdated'} />
        ) : ext === 'ok' && enabled ? (
          <>
            <fieldset disabled={busy || pending || done} className="flex items-center justify-between gap-3">
              <span className="t-xs text-white/70">{tr('subSync.extend')}</span>
              <Switch darkSurface checked={extend} onChange={setExtend} ariaLabel={tr('subSync.extend')} />
            </fieldset>
            <button
              type="button"
              disabled={pending}
              onClick={() => void action()}
              className="ease-ui rounded-full bg-white/10 px-3.5 py-1.5 text-[12px] font-medium text-white hover:bg-white/20 disabled:opacity-50"
            >
              {busy ? tr('common.stop') : done ? tr('subSync.restore') : tr('subSync.start')}
            </button>
          </>
        ) : ext === 'ok' ? (
          <div className="t-xs text-white/55">{tr('subSync.turnedOff')}</div>
        ) : null}
        {status && <div role="status" className="t-xs text-white/70">{status}</div>}
      </div>
    </div>
  );
};
