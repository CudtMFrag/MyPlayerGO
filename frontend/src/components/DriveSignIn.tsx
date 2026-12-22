import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { desktopBridge, errorMessage, onDesktopEvent } from '../lib/bridge';
import { driveMeta, inSentence } from '../lib/drives';
import { Button, Segmented } from './ui/Primitives';
import { DriveForm } from './DriveForm';
import { DriveMark } from './DrivePicker';
import { Glyph, Icon } from './icons/Icon';
import type { DriveSignInState, MountServer } from '../types/app';
import '../styles/drive-signin.css';

export const DRIVES_EXT = 'ext-cloud-drives';

/** Browser preview: a pattern that looks like a QR code. */
function previewQR(): string {
  const n = 29;
  const c = document.createElement('canvas');
  c.width = c.height = n * 6;
  const g = c.getContext('2d')!;
  g.fillStyle = '#fff';
  g.fillRect(0, 0, c.width, c.height);
  g.fillStyle = '#000';
  let s = 7;
  for (let y = 0; y < n; y++) for (let x = 0; x < n; x++) if ((s = (s * 1103515245 + 12345) & 0x7fffffff) & 0x10000) g.fillRect(x * 6, y * 6, 6, 6);
  for (const [x, y] of [[0, 0], [n - 7, 0], [0, n - 7]]) {
    g.fillStyle = '#000';
    g.fillRect(x * 6, y * 6, 42, 42);
    g.fillStyle = '#fff';
    g.fillRect(x * 6 + 6, y * 6 + 6, 30, 30);
    g.fillStyle = '#000';
    g.fillRect(x * 6 + 12, y * 6 + 12, 18, 18);
  }
  return c.toDataURL();
}

/** What needs the 网盘 extension, or its download while it isn't there. */
export const DriveExtGate: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const t = useT();
  const { isDesktop, extensions, extProgress, installExtension, toggleExtension } = useApp();
  const ext = extensions.find((e) => e.id === DRIVES_EXT);
  const prog = extProgress[DRIVES_EXT];
  if (!isDesktop || (ext?.installed && ext.enabled)) return <>{children}</>;
  if (ext?.installed)
    return (
      <div className="drive-signin">
        <div className="drive-qr" data-plain>
          <Icon name="cloud" size={44} level="hero" />
        </div>
        <div className="drive-say">
          <div className="t-md font-semibold">{t('drives.extOff')}</div>
        </div>
        <div className="drive-act">
          <Button variant="primary" onClick={() => toggleExtension(DRIVES_EXT)}>
            {t('drives.turnOn')}
          </Button>
        </div>
      </div>
    );
  const pct = prog && prog.total > 0 ? Math.min(100, Math.round((prog.bytes / prog.total) * 100)) : 0;
  return (
    <div className="drive-signin">
      <div className="drive-qr" data-plain>
        <Icon name="download" size={40} level="hero" />
      </div>
      <div className="drive-say">
        <div className="t-md font-semibold">{t('drives.needExt')}</div>
        <div className="t-xs mt-1" style={{ color: 'var(--ink-3)' }}>
          {t('drives.needExtHint', { size: ext?.size ?? '' })}
        </div>
      </div>
      <div className="drive-act">
        {prog ? (
          <div className="w-[220px]">
            <div className="drive-bar">
              <span style={{ width: `${prog.phase === 'download' ? pct : 100}%` }} />
            </div>
            <div className="t-xs t-num mt-1.5 text-center" style={{ color: 'var(--ink-3)' }}>
              {prog.phase === 'download' ? `${pct}%` : t('drives.installing')}
            </div>
          </div>
        ) : (
          <Button variant="primary" icon="download" onClick={() => installExtension(DRIVES_EXT)}>
            {t('common.download')}
          </Button>
        )}
      </div>
    </div>
  );
};

interface SignInProps {
  kind: string;
  serverId?: string;
  onDone: (server: MountServer) => void;
}

/** Signing in to a cloud drive, new or (serverId) again: its QR code, its page, or a form. */
export const DriveSignIn: React.FC<SignInProps> = (props) => (
  <DriveExtGate>{driveMeta(props.kind).how === 'form' ? <DriveForm {...props} /> : <DriveScan {...props} />}</DriveExtGate>
);

/**
 * The QR code of a drive, scanned with its app on the phone, or its page in
 * a window of its own. Go does the talking (service/driveflows.go); this
 * shows how far it is, in one frame that never changes its size.
 */
const DriveScan: React.FC<SignInProps> = ({ kind, serverId = '', onDone }) => {
  const t = useT();
  const meta = driveMeta(kind);
  const [st, setSt] = useState<DriveSignInState | null>(null);
  const [failed, setFailed] = useState('');
  /** 阿里云盘 has two places for files, and a sign-in is for one of them. */
  const [space, setSpace] = useState<'resource' | 'backup'>('resource');
  /** A page opens when it is asked for, not with the sheet. */
  const [asked, setAsked] = useState(meta.how !== 'page');
  const id = useRef(0);
  const done = useRef(onDone);
  done.current = onDone;

  const start = useCallback(async () => {
    setFailed('');
    setSt(null);
    if (!desktopBridge.isDesktop()) {
      window.setTimeout(() => setSt({ id: 1, kind, phase: 'qr', qr: previewQR() }), 600);
      return;
    }
    try {
      const s = await desktopBridge.driveSignInStart(kind, serverId, kind === 'aliyun' ? { space } : {});
      id.current = s.id;
      setSt((now) => (now?.id === s.id ? now : s));
    } catch (err) {
      setFailed(errorMessage(err));
    }
  }, [kind, serverId, space]);

  useEffect(() => {
    if (!asked) return;
    const off = onDesktopEvent<DriveSignInState>('myplayergo:drive-signin', (s) => {
      if (s.kind !== kind || s.id < id.current) return;
      if (s.phase === 'cancelled' && s.id !== id.current) return;
      id.current = s.id;
      setSt(s);
      if (s.phase === 'done' && s.server) done.current(s.server);
    });
    void start();
    return () => {
      off();
      if (id.current) void desktopBridge.driveSignInCancel(id.current).catch(() => {});
    };
  }, [asked, kind, start]);

  const phase = !asked ? 'idle' : failed ? 'error' : (st?.phase ?? 'loading');
  const over = phase === 'scanned' || phase === 'opening' || phase === 'done';
  const page = phase === 'idle' || phase === 'page' || (meta.how === 'page' && phase === 'loading');
  const title =
    phase === 'error' ? t('drives.failed')
    : phase === 'cancelled' ? t('drives.expired')
    : phase === 'scanned' ? t('drives.confirmOnPhone')
    : phase === 'opening' || phase === 'done' ? t('drives.opening', { name: inSentence(meta.label) })
    : phase === 'page' ? t('drives.onPage')
    : page ? t('drives.pageTitle', { name: inSentence(meta.label) })
    : t('drives.scan', { app: inSentence(meta.app ?? meta.label) });
  const sub = phase === 'error' ? failed || st?.error || '' : phase === 'qr' || phase === 'loading' || phase === 'idle' || phase === 'page' ? t(meta.viaOpenList ? 'drives.viaOpenList' : 'drives.scanHint') : '';
  const showPage = () => id.current && void desktopBridge.driveSignInPage(id.current).catch(() => {});
  return (
    <div className="drive-signin">
      {kind === 'aliyun' && (
        <Segmented<'resource' | 'backup'>
          size="sm"
          value={space}
          onChange={setSpace}
          options={[
            { value: 'resource', label: t('drives.aliResource') },
            { value: 'backup', label: t('drives.aliBackup') },
          ]}
        />
      )}
      <div className="drive-qr" data-phase={phase} data-plain={page || undefined}>
        {page ? (
          phase === 'loading' ? <span className="drive-spin" data-plain /> : <DriveMark drive={meta} size={96} />
        ) : st?.qr && phase !== 'error' && phase !== 'cancelled' ? (
          <img key={st.qr.length + st.qr.slice(-40)} src={st.qr} alt={title} draggable={false} data-dim={over || undefined} />
        ) : phase === 'loading' ? (
          <span className="drive-qr-wait" />
        ) : null}
        {(over || phase === 'error' || phase === 'cancelled') && (
          <span className="drive-qr-mark anim-pop" data-tone={phase === 'error' ? 'err' : phase === 'cancelled' ? 'idle' : 'ok'}>
            {phase === 'opening' ? <span className="drive-spin" /> : phase === 'error' ? <Glyph name="x" size={28} strokeWidth={2.4} /> : phase === 'cancelled' ? <Icon name="rotate-cw" size={28} still /> : <Glyph name="check" size={30} strokeWidth={2.4} />}
          </span>
        )}
      </div>
      <div key={title} className="drive-say anim-fade">
        <div className="t-md font-semibold">{title}</div>
        <div className="t-xs mt-1" style={{ color: phase === 'error' ? 'var(--err)' : 'var(--ink-3)' }}>
          {sub}
        </div>
      </div>
      <div className="drive-act">
        {phase === 'idle' ? (
          <Button variant="primary" onClick={() => setAsked(true)}>
            {t('drives.openPage')}
          </Button>
        ) : phase === 'error' || phase === 'cancelled' ? (
          <Button variant="primary" icon="rotate-cw" onClick={() => void start()}>
            {t('common.retry')}
          </Button>
        ) : phase === 'page' ? (
          <Button size="sm" onClick={showPage}>
            {t('drives.showPage')}
          </Button>
        ) : (phase === 'qr' || phase === 'loading') && meta.otherWays ? (
          <Button variant="ghost" size="sm" disabled={phase === 'loading'} onClick={showPage}>
            {t('drives.otherWays')}
          </Button>
        ) : null}
      </div>
    </div>
  );
};