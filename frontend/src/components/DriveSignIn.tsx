import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { desktopBridge, errorMessage, onDesktopEvent } from '../lib/bridge';
import { protocolMeta, type DriveKind } from '../lib/servers';
import { Button } from './ui/Primitives';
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

/**
 * Signing in to a cloud drive: its QR code, scanned with the drive's app on
 * the phone. The code comes from the drive's own page, which Go keeps in a
 * hidden window (service/drives.go). Without the 网盘 extension its download
 * comes first. Everything happens in one frame that never changes its size.
 */
export const DriveSignIn: React.FC<{ kind: DriveKind; serverId?: string; onDone: (server: MountServer) => void }> = ({ kind, serverId = '', onDone }) => {
  const t = useT();
  const { isDesktop, extensions, extProgress, installExtension } = useApp();
  const meta = protocolMeta(kind);
  const installed = !isDesktop || Boolean(extensions.find((e) => e.id === DRIVES_EXT)?.installed);
  const prog = extProgress[DRIVES_EXT];
  const size = extensions.find((e) => e.id === DRIVES_EXT)?.size ?? '';
  const [st, setSt] = useState<DriveSignInState | null>(null);
  const [failed, setFailed] = useState('');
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
      const s = await desktopBridge.driveSignInStart(kind, serverId);
      id.current = s.id;
      setSt(s);
    } catch (err) {
      setFailed(errorMessage(err));
    }
  }, [kind, serverId]);

  useEffect(() => {
    if (!installed) return;
    const off = onDesktopEvent<DriveSignInState>('myplayergo:drive-signin', (s) => {
      if (s.id !== id.current) return;
      setSt(s);
      if (s.phase === 'done' && s.server) done.current(s.server);
    });
    void start();
    return () => {
      off();
      if (id.current) void desktopBridge.driveSignInCancel(id.current).catch(() => {});
      id.current = 0;
    };
  }, [installed, start]);

  const phase = failed ? 'error' : (st?.phase ?? 'loading');
  const over = phase === 'scanned' || phase === 'opening' || phase === 'done';
  const pct = prog && prog.total > 0 ? Math.min(100, Math.round((prog.bytes / prog.total) * 100)) : 0;

  if (!installed) {
    return (
      <div className="drive-signin">
        <div className="drive-qr" data-plain>
          <Icon name="download" size={40} level="hero" />
        </div>
        <div className="drive-say">
          <div className="t-md font-semibold">{t('drives.needExt')}</div>
          <div className="t-xs mt-1" style={{ color: 'var(--ink-3)' }}>
            {t('drives.needExtHint', { size })}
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
  }

  const title =
    phase === 'error' ? t('drives.failed') : phase === 'cancelled' ? t('drives.expired') : phase === 'scanned' ? t('drives.confirmOnPhone') : phase === 'opening' || phase === 'done' ? t('drives.opening', { name: meta.label }) : t('drives.scan', { app: t(`drives.${kind}App`) });
  const sub = phase === 'error' ? failed || st?.error || '' : phase === 'qr' || phase === 'loading' ? t('drives.scanHint') : '';
  return (
    <div className="drive-signin">
      <div className="drive-qr" data-phase={phase}>
        {st?.qr && phase !== 'error' && phase !== 'cancelled' ? <img key={st.qr.length + st.qr.slice(-40)} src={st.qr} alt={title} draggable={false} data-dim={over || undefined} /> : phase === 'loading' ? <span className="drive-qr-wait" /> : null}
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
        {phase === 'error' || phase === 'cancelled' ? (
          <Button variant="primary" icon="rotate-cw" onClick={() => void start()}>
            {t('common.retry')}
          </Button>
        ) : phase === 'qr' || phase === 'loading' ? (
          <Button variant="ghost" size="sm" disabled={phase === 'loading'} onClick={() => id.current && void desktopBridge.driveSignInPage(id.current).catch(() => {})}>
            {t('drives.otherWays')}
          </Button>
        ) : null}
      </div>
    </div>
  );
};
