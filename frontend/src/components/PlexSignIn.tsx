import React, { useEffect, useRef, useState } from 'react';
import { useT } from '../i18n';
import { desktopBridge, errorMessage } from '../lib/bridge';
import { Button, PasswordField } from './ui/Primitives';
import { Glyph, Icon } from './icons/Icon';
import type { MountServer, PlexPin, PlexServer } from '../types/app';

/** How long a sign-in waits for the browser page (plex.tv's codes expire too). */
const WAIT_MS = 10 * 60 * 1000;

/** Browser preview: a signed-in account with two servers. */
const PREVIEW_SERVERS: PlexServer[] = [
  { name: 'Living Room', owned: true, token: 'preview-token', scheme: 'http', host: '192.168.1.20', port: 32400, local: true, relay: false, online: true, version: '1.41.3', clientId: 'a' },
  { name: 'Friend’s Plex', owned: false, token: 'preview-token-2', scheme: 'https', host: '203-0-113-9.abcdef.plex.direct', port: 32400, local: false, relay: true, online: true, clientId: 'b' },
];

type Phase = 'idle' | 'waiting' | 'finding' | 'done' | 'error';

/**
 * The account part of a Plex server: sign in with a Plex account (plex.tv's
 * page in the browser), then pick one of its servers, which fills in the
 * address and the server's token. The token can also be pasted.
 */
export const PlexSignIn: React.FC<{ draft: MountServer; patch: (p: Partial<MountServer>) => void }> = ({ draft, patch }) => {
  const t = useT();
  const desktop = desktopBridge.isDesktop();
  const [phase, setPhase] = useState<Phase>('idle');
  const [pin, setPin] = useState<PlexPin | null>(null);
  const [user, setUser] = useState('');
  const [servers, setServers] = useState<PlexServer[]>([]);
  const [error, setError] = useState('');
  const run = useRef(0);

  useEffect(() => () => void (run.current += 1), []);

  const pick = (s: PlexServer) => {
    patch({ scheme: s.scheme, host: s.host, port: s.port === 32400 ? undefined : s.port, password: s.token, name: draft.name || s.name, skipTlsVerify: false });
  };

  const findServers = async (token: string, me: number) => {
    setPhase('finding');
    const list = desktop ? await desktopBridge.plexServers(token) : PREVIEW_SERVERS;
    if (me !== run.current) return;
    setServers(list);
    setPhase('done');
    // One server that answered: take it.
    const online = list.filter((s) => s.online);
    if (online.length === 1 && !draft.host.trim()) pick(online[0]);
  };

  const signIn = async () => {
    const me = ++run.current;
    setError('');
    setServers([]);
    if (!desktop) {
      setUser('preview');
      patch({ username: 'preview' });
      await findServers('preview', me);
      return;
    }
    try {
      const p = await desktopBridge.plexSignInStart();
      if (me !== run.current) return;
      setPin(p);
      setPhase('waiting');
      void desktopBridge.openExternal(p.authUrl).catch(() => {});
      const until = Date.now() + WAIT_MS;
      while (me === run.current && Date.now() < until) {
        await new Promise((r) => setTimeout(r, 2000));
        if (me !== run.current) return;
        const acct = await desktopBridge.plexSignInCheck(p.id);
        if (acct.token) {
          setUser(acct.username);
          patch({ username: acct.username });
          await findServers(acct.token, me);
          return;
        }
      }
      if (me === run.current) {
        setPhase('error');
        setError(t('servers.editor.plexWaiting'));
      }
    } catch (err) {
      if (me !== run.current) return;
      setPhase('error');
      setError(errorMessage(err));
    }
  };

  const signedIn = user || draft.username;
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2.5">
        <Button variant={draft.password ? 'secondary' : 'primary'} loading={phase === 'waiting' || phase === 'finding'} onClick={() => void signIn()}>
          {draft.password || phase === 'done' ? t('servers.editor.plexSignInAgain') : t('servers.editor.plexSignIn')}
        </Button>
        {phase === 'waiting' && pin && (
          <button type="button" className="t-xs underline-offset-2 hover:underline" style={{ color: 'var(--ink-2)' }} onClick={() => void desktopBridge.openExternal(pin.authUrl).catch(() => {})}>
            {t('servers.editor.plexOpenAgain')}
          </button>
        )}
        {phase !== 'waiting' && signedIn && (
          <span className="t-xs flex items-center gap-1.5" style={{ color: 'var(--ink-2)' }}>
            <Icon name="circle-check" size={14} still />
            {t('servers.editor.plexSignedIn', { user: signedIn })}
          </span>
        )}
      </div>
      {phase === 'waiting' && (
        <div className="t-xs anim-fade" style={{ color: 'var(--ink-3)' }}>
          {t('servers.editor.plexWaiting')}
        </div>
      )}
      {phase === 'error' && error && (
        <div className="t-xs anim-fade" style={{ color: 'var(--err)' }}>
          {error}
        </div>
      )}
      {phase === 'finding' && (
        <div className="t-xs anim-fade" style={{ color: 'var(--ink-3)' }}>
          {t('servers.editor.plexFinding')}
        </div>
      )}
      {phase === 'done' && (
        <div className="anim-fade space-y-1.5">
          <span className="t-xs" style={{ color: 'var(--ink-3)' }}>
            {servers.length ? t('servers.editor.plexChooseServer') : t('servers.editor.plexNoServers')}
          </span>
          <div className="flex flex-wrap gap-1.5">
            {servers.map((s) => {
              const on = draft.host === s.host && draft.password === s.token;
              const tags = [!s.owned && t('servers.editor.plexShared'), s.relay && t('servers.editor.plexRelay'), !s.online && t('servers.editor.plexOffline')].filter(Boolean).join(t('common.listSep'));
              return (
                <button
                  key={`${s.clientId}-${s.name}`}
                  type="button"
                  disabled={!s.online && !s.host}
                  onClick={() => pick(s)}
                  className="ease-ui t-xs flex h-7 items-center gap-1.5 rounded-full px-3 font-medium"
                  style={{ background: on ? 'var(--accent)' : 'var(--ctl-base)', color: on ? 'var(--accent-fg)' : 'var(--ink-1)', opacity: s.online ? 1 : 0.6 }}
                >
                  {on && <Glyph name="check" size={12} strokeWidth={2.2} />}
                  {s.name}
                  {tags && <span style={{ opacity: 0.7 }}>{tags}</span>}
                </button>
              );
            })}
          </div>
        </div>
      )}
      <PasswordField label={t('servers.editor.plexToken')} value={draft.password ?? ''} placeholder={t('common.optional')} onChange={(e) => patch({ password: e.target.value })} hint={t('servers.editor.plexTokenHint')} />
    </div>
  );
};
