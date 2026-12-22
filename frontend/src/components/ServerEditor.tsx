import React, { useEffect, useMemo, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { t as tr, useT } from '../i18n';
import { Sheet } from './ui/Overlay';
import { Badge, Button, PasswordField, Segmented, Switch, TextField } from './ui/Primitives';
import { Glyph, Icon } from './icons/Icon';
import { ServerLogo, ServerLogoTile } from './ServerLogo';
import { PlexSignIn } from './PlexSignIn';
import { DriveExtGate, DriveSignIn } from './DriveSignIn';
import { DriveMark, DrivePicker, MoreDrives } from './DrivePicker';
import { driveKind, driveMeta, inSentence } from '../lib/drives';
import {
  PROTOCOLS,
  defaultPort,
  displayAddress,
  emptyServer,
  parseAddress,
  protocolMeta,
  serverType,
  type ServerProtocol,
} from '../lib/servers';
import type { HttpScheme, MountServer, ServerTestResult } from '../types/app';

interface ServerEditorProps {
  open: boolean;
  server: MountServer | null;
  onClose: () => void;
  /** Only these kinds are offered (e.g. those that can hold sync files). */
  protocols?: ServerProtocol[];
  /** Called with the saved server instead of opening it (adding one from another sheet). */
  onSaved?: (server: MountServer) => void;
}

/** The digits typed in a number field, capped at max (0 when none). */
function numField(v: string, max: number): number {
  const n = parseInt(v.replace(/\D/g, ''), 10);
  return Number.isFinite(n) ? Math.min(max, n) : 0;
}

/** Guesses a protocol from a pasted address. */
function detectProtocol(raw: string): ServerProtocol | null {
  const a = raw.trim().toLowerCase();
  if (!a) return null;
  if (a.startsWith('smb://') || a.startsWith('\\\\') || a.startsWith('//')) return 'SMB';
  if (a.startsWith('sftp://')) return 'SFTP';
  if (a.startsWith('ftp://') || a.startsWith('ftps://')) return 'FTP';
  if (a.startsWith('nfs://') || /^[\w.-]+:\/\w/.test(a)) return 'NFS';
  if (/^https?:\/\//.test(a) || /:\d+/.test(a)) {
    if (a.includes('dav')) return 'WebDAV';
    if (a.includes('plex') || /:32400\b/.test(a)) return 'Plex';
    if (a.includes('jellyfin')) return 'Jellyfin';
    if (a.includes('emby') || /:(8096|8920)\b/.test(a)) return 'Emby';
    return 'WebDAV';
  }
  return null;
}

/** One tile for all the cloud drives; which one comes next. */
const DRIVES_TILE = { id: 'drives', hue: '#1f6bff', get label() { return tr('drives.extName'); }, get blurb() { return tr('drives.tileHint'); } };

export const ServerEditor: React.FC<ServerEditorProps> = ({ open, server, onClose, protocols, onSaved }) => {
  const t = useT();
  const { saveServer, testServer, showToast, setNav } = useApp();
  const editing = Boolean(server?.id);
  const [step, setStep] = useState<'type' | 'form' | 'drives' | 'more' | 'drive'>('type');
  /** The cloud drive being signed in to (step 'drive'), and the step it was picked in. */
  const [signing, setSigning] = useState('quark');
  const [pickedIn, setPickedIn] = useState<'drives' | 'more'>('drives');
  const [signName, setSignName] = useState('');
  const pickDrive = (kind: string, from: 'drives' | 'more', name = '') => {
    setSigning(kind);
    setSignName(name);
    setPickedIn(from);
    setStep('drive');
  };
  const [draft, setDraft] = useState<MountServer>(emptyServer());
  const [testing, setTesting] = useState(false);
  const [result, setResult] = useState<ServerTestResult | null>(null);
  const [saving, setSaving] = useState(false);
  const [showDetail, setShowDetail] = useState(false);
  const [pasteHint, setPasteHint] = useState('');
  const [quickPaste, setQuickPaste] = useState('');
  const [touched, setTouched] = useState(false);
  const hostRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (!open) return;
    if (server) {
      setDraft({ ...emptyServer(server.protocol as ServerProtocol), ...server });
      const drive = driveKind(server);
      if (drive) setSigning(drive);
      setSignName('');
      setStep(drive && server.needsLogin ? 'drive' : 'form');
    } else {
      setDraft(emptyServer());
      setStep('type');
    }
    setResult(null);
    setShowDetail(false);
    setPasteHint('');
    setQuickPaste('');
    setTouched(false);
  }, [open, server]);

  useEffect(() => {
    if (open && step === 'form') {
      const t = window.setTimeout(() => hostRef.current?.focus(), 320);
      return () => window.clearTimeout(t);
    }
  }, [open, step]);

  const drive = driveKind(draft);
  const meta = protocolMeta(serverType(draft));
  const signLabel = signName || driveMeta(signing).label;
  const patch = (p: Partial<MountServer>) => {
    setDraft((d) => ({ ...d, ...p }));
    setResult(null);
  };
  const preview = useMemo(() => displayAddress(draft), [draft]);
  const hostMissing = touched && !draft.host.trim();
  /** SFTP: a key pasted as text (shown as a chip, not as its secret text). */
  const pastedKey = (draft.privateKey ?? '').includes('-----BEGIN');

  const choose = (p: ServerProtocol, pasted?: string) => {
    const base = emptyServer(p);
    let next = { ...base, pinned: true };
    if (pasted) {
      const parsed = parseAddress(p, pasted);
      if (parsed) next = { ...next, ...parsed, scheme: parsed.scheme ?? next.scheme };
    }
    setDraft(next);
    setResult(null);
    setStep('form');
  };

  const applyPaste = (value: string): boolean => {
    const parsed = parseAddress(draft.protocol, value);
    if (!parsed || !parsed.host) return false;
    const found: string[] = [];
    if (parsed.port) found.push(t('servers.editor.parsedPort', { port: parsed.port }));
    if (parsed.path) found.push(t('servers.editor.parsedPath', { path: parsed.path }));
    if (parsed.scheme && meta.usesHttp) found.push(parsed.scheme.toUpperCase());
    patch({
      host: parsed.host,
      port: parsed.port ?? draft.port,
      path: parsed.path || draft.path,
      scheme: meta.usesHttp || draft.protocol === 'FTP' ? (parsed.scheme ?? draft.scheme) : draft.scheme,
    });
    setPasteHint(found.length ? t('servers.editor.parsedHint', { parts: found.join(t('common.listSep')) }) : '');
    return true;
  };

  const runTest = async () => {
    setTouched(true);
    if (!draft.host.trim()) {
      hostRef.current?.focus();
      return;
    }
    setTesting(true);
    setResult(null);
    setShowDetail(false);
    const r = await testServer(draft);
    setTesting(false);
    setResult(r);
    // SFTP: the key seen on a first successful connection is remembered with the server.
    if (r.ok && r.hostKey && draft.protocol === 'SFTP' && !draft.hostKey) setDraft((d) => ({ ...d, hostKey: r.hostKey }));
  };

  const save = async (andOpen: boolean) => {
    setTouched(true);
    if (!draft.host.trim()) {
      hostRef.current?.focus();
      return;
    }
    setSaving(true);
    try {
      const saved = await saveServer({ ...draft, name: draft.name.trim() || (drive ? meta.label : draft.host.trim()) });
      showToast(editing ? t('servers.editor.savedToast', { name: saved.name }) : t('servers.editor.addedToast', { name: saved.name }));
      onClose();
      if (onSaved) onSaved(saved);
      else if (andOpen) setNav(`server:${saved.id}`);
    } catch (err) {
      setResult({ ok: false, latencyMs: 0, message: err instanceof Error ? err.message : t('servers.editor.saveFailed') });
    } finally {
      setSaving(false);
    }
  };

  /** The drive took the sign-in: a new one opens, one that was there goes on. */
  const signedIn = async (srv: MountServer) => {
    const saved = await saveServer(srv).catch(() => srv);
    showToast(editing ? t('drives.signedIn') : t('servers.editor.addedToast', { name: saved.name }));
    onClose();
    if (onSaved) onSaved(saved);
    else if (!editing) setNav(`server:${saved.id}`);
  };

  /** A pasted address's kind, when it is one this sheet offers. */
  const pasted = (raw: string) => {
    const p = detectProtocol(raw);
    return p && (!protocols || protocols.includes(p)) ? p : null;
  };

  const typeStep = (
    <div className="space-y-4 pt-1">
      <div className="grid grid-cols-2 gap-2.5">
        {[...PROTOCOLS.filter((p) => !protocols || protocols.includes(p.id)), ...(protocols ? [] : [DRIVES_TILE])].map((p, i) => (
          <button
            key={p.id}
            type="button"
            data-kubai-trigger
            onClick={() => (p.id === DRIVES_TILE.id ? setStep('drives') : choose(p.id as ServerProtocol))}
            className="anim-item group flex items-center gap-3.5 rounded-[14px] p-3.5 text-left"
            style={
              {
                '--i': i,
                background: 'var(--bg-canvas)',
                boxShadow: 'inset 0 0 0 0.5px var(--line)',
                transition: 'transform var(--dur-2) var(--ease-spring), box-shadow var(--dur-2) var(--ease-out), background-color var(--dur-2) var(--ease-out)',
              } as React.CSSProperties
            }
            onMouseEnter={(e) => {
              e.currentTarget.style.transform = 'translateY(-2px)';
              e.currentTarget.style.boxShadow = `inset 0 0 0 1px ${p.hue}55, 0 10px 24px -14px ${p.hue}`;
            }}
            onMouseLeave={(e) => {
              e.currentTarget.style.transform = '';
              e.currentTarget.style.boxShadow = 'inset 0 0 0 0.5px var(--line)';
            }}
          >
            {p.id === DRIVES_TILE.id ? (
              <span className="flex h-12 w-12 shrink-0 items-center justify-center rounded-full" style={{ background: `${p.hue}1c`, color: p.hue }}>
                <Icon name="cloud" level="hero" size={27} />
              </span>
            ) : (
              <ServerLogoTile protocol={p.id} size={48} />
            )}
            <span className="min-w-0">
              <span className="t-base block font-semibold">{p.label}</span>
              <span className="t-xs mt-0.5 block" style={{ color: 'var(--ink-3)' }}>
                {p.blurb}
              </span>
            </span>
          </button>
        ))}
        <div className="anim-item flex flex-col justify-center gap-2 rounded-[14px] p-3.5" style={{ '--i': PROTOCOLS.length + (protocols ? 0 : 1), background: 'var(--ctl-base)' } as React.CSSProperties}>
          <span className="t-xs font-medium" style={{ color: 'var(--ink-2)' }}>
            {t('servers.editor.pastePrompt')}
          </span>
          <span className="field h-9" style={{ background: 'var(--bg-raised)' }}>
            <input
              value={quickPaste}
              placeholder={t('servers.editor.pastePlaceholder')}
              className="t-xs t-mono"
              onChange={(e) => setQuickPaste(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  const p = pasted(quickPaste);
                  if (p) choose(p, quickPaste);
                }
              }}
            />
            {pasted(quickPaste) && (
              <button type="button" className="btn" data-variant="primary" data-size="sm" style={{ height: 24 }} onClick={() => choose(pasted(quickPaste)!, quickPaste)}>
                {pasted(quickPaste)}
                <Glyph name="arrow-right" size={12} strokeWidth={2} />
              </button>
            )}
          </span>
        </div>
      </div>
    </div>
  );

  const portPlaceholder = String(defaultPort(draft.protocol, draft.scheme));

  const formStep = (
    <div className="space-y-5 pt-1">
      {drive && (
        <section className="space-y-3">
          <span className="t-xs block font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
            {t('drives.sectionSignIn')}
          </span>
          <div className="flex items-center justify-between gap-3 rounded-[12px] px-3.5 py-3" style={{ background: 'var(--ctl-base)' }}>
            <div className="flex min-w-0 items-center gap-2.5">
              <span style={{ color: draft.needsLogin ? 'var(--warn)' : 'var(--ok)' }}>
                <Icon name={draft.needsLogin ? 'circle-alert' : 'circle-check'} size={17} still />
              </span>
              <span className="t-base font-medium">{draft.needsLogin ? t('drives.notSignedIn') : t('drives.signedIn')}</span>
            </div>
            <Button size="sm" onClick={() => setStep('drive')}>
              {draft.needsLogin ? t('drives.signIn') : t('drives.signInAgain')}
            </Button>
          </div>
        </section>
      )}

      {/* Address */}
      {!drive && (
      <>
      <section className="space-y-3">
        <div className="flex items-center justify-between">
          <span className="t-xs font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
            {t('servers.editor.sectionAddress')}
          </span>
          {draft.protocol === 'FTP' && (
            <Segmented<'ftp' | 'ftps'>
              size="sm"
              value={draft.scheme === 'ftps' ? 'ftps' : 'ftp'}
              onChange={(v) => patch({ scheme: v === 'ftps' ? 'ftps' : undefined })}
              options={[
                { value: 'ftp', label: 'FTP' },
                { value: 'ftps', label: 'FTPS' },
              ]}
            />
          )}
          {meta.usesHttp && (
            <Segmented<HttpScheme>
              size="sm"
              value={(draft.scheme as HttpScheme | undefined) ?? 'http'}
              onChange={(scheme) => patch({ scheme, port: draft.port === defaultPort(draft.protocol, draft.scheme) ? undefined : draft.port })}
              options={[
                { value: 'http', label: 'HTTP' },
                { value: 'https', label: 'HTTPS' },
              ]}
            />
          )}
        </div>
        <div className={`grid gap-2.5 ${draft.protocol === 'NFS' ? 'grid-cols-[1fr_96px_96px]' : 'grid-cols-[1fr_112px]'}`}>
          <TextField
            ref={hostRef}
            label={t('servers.editor.host')}
            mono
            value={draft.host}
            invalid={hostMissing}
            placeholder={meta.hostPlaceholder}
            onChange={(e) => {
              const v = e.target.value;
              if (/[/\\]/.test(v) && v.length > 6 && applyPaste(v)) return;
              patch({ host: v });
              setPasteHint('');
            }}
            onPaste={(e) => {
              const text = e.clipboardData.getData('text');
              if (/[/\\]|:\d/.test(text) && applyPaste(text)) e.preventDefault();
            }}
            hint={hostMissing ? <span style={{ color: 'var(--err)' }}>{t('servers.editor.hostRequired')}</span> : pasteHint || t('servers.editor.hostHint')}
          />
          <TextField
            label={t('servers.editor.port')}
            mono
            inputMode="numeric"
            value={draft.port ? String(draft.port) : ''}
            placeholder={portPlaceholder}
            onChange={(e) => {
              const n = parseInt(e.target.value.replace(/\D/g, ''), 10);
              patch({ port: Number.isFinite(n) && n > 0 ? Math.min(65535, n) : undefined });
            }}
            hint={t('servers.editor.portHint')}
          />
          {draft.protocol === 'NFS' && (
            <TextField
              label={t('servers.editor.mountPort')}
              mono
              inputMode="numeric"
              value={draft.mountPort ? String(draft.mountPort) : ''}
              placeholder={t('servers.editor.auto')}
              onChange={(e) => patch({ mountPort: numField(e.target.value, 65535) || undefined })}
              hint={t('servers.editor.mountPortHint')}
            />
          )}
        </div>
        <TextField
          label={meta.pathLabel}
          mono
          value={draft.path ?? ''}
          placeholder={meta.pathPlaceholder}
          onChange={(e) => patch({ path: e.target.value })}
          leading={
            <span style={{ color: 'var(--ink-3)' }}>
              <Icon name="folder" size={15} still />
            </span>
          }
        />
        {result?.shares && result.shares.length > 0 && (
          <div className="anim-fade space-y-1.5">
            <span className="t-xs" style={{ color: 'var(--ink-3)' }}>
              {t('servers.editor.chooseShare')}
            </span>
            <div className="flex flex-wrap gap-1.5">
              {result.shares.map((s) => {
                const on = (draft.path ?? '').split('/')[0] === s;
                return (
                  <button
                    key={s}
                    type="button"
                    onClick={() => {
                      setDraft((d) => ({ ...d, path: s, name: d.name || s }));
                    }}
                    className="ease-ui t-xs flex h-7 items-center gap-1.5 rounded-full px-3 font-medium"
                    style={{
                      background: on ? 'var(--accent)' : 'var(--ctl-base)',
                      color: on ? 'var(--accent-fg)' : 'var(--ink-1)',
                    }}
                  >
                    {on && <Glyph name="check" size={12} strokeWidth={2.2} />}
                    {s}
                  </button>
                );
              })}
            </div>
          </div>
        )}
        {((draft.scheme === 'https' && meta.usesHttp) || (draft.scheme === 'ftps' && draft.protocol === 'FTP')) && (
          <div className="flex items-center justify-between rounded-[10px] px-3 py-2" style={{ background: 'var(--ctl-base)' }}>
            <div>
              <div className="t-xs font-medium">{t('servers.editor.skipTls')}</div>
              <div className="t-xs" style={{ color: 'var(--ink-3)' }}>
                {t('servers.editor.skipTlsHint')}
              </div>
            </div>
            <Switch size="sm" checked={Boolean(draft.skipTlsVerify)} onChange={(skipTlsVerify) => patch({ skipTlsVerify })} ariaLabel={t('servers.editor.skipTls')} />
          </div>
        )}
        {meta.usesHttp && (
          <TextField
            label="User-Agent"
            mono
            value={draft.userAgent ?? ''}
            placeholder={t('servers.editor.userAgentPlaceholder')}
            onChange={(e) => patch({ userAgent: e.target.value })}
            hint={t('servers.editor.userAgentHint')}
          />
        )}
      </section>

      {/* Account */}
      <section className="space-y-3">
        <span className="t-xs block font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
          {t('servers.editor.sectionAccount')}
        </span>
        {draft.protocol === 'Plex' ? (
          <PlexSignIn draft={draft} patch={patch} />
        ) : draft.protocol === 'NFS' ? (
          <div className="grid grid-cols-2 gap-2.5">
            <TextField label="UID" mono inputMode="numeric" value={draft.uid ? String(draft.uid) : ''} placeholder="0" onChange={(e) => patch({ uid: numField(e.target.value, 4294967295) || undefined })} hint={t('servers.editor.uidHint')} />
            <TextField label="GID" mono inputMode="numeric" value={draft.gid ? String(draft.gid) : ''} placeholder="0" onChange={(e) => patch({ gid: numField(e.target.value, 4294967295) || undefined })} />
          </div>
        ) : (
        <div className="grid grid-cols-2 gap-2.5">
          <TextField
            label={t('servers.editor.username')}
            value={draft.username ?? ''}
            placeholder={draft.protocol === 'SMB' ? t('servers.editor.usernameSmbPlaceholder') : t('common.optional')}
            onChange={(e) => patch({ username: e.target.value })}
            hint={meta.userHint}
          />
          <PasswordField
            label={draft.protocol === 'Emby' || draft.protocol === 'Jellyfin' ? t('servers.editor.passwordOrApiKey') : t('servers.editor.password')}
            value={draft.password ?? ''}
            placeholder={t('common.optional')}
            onChange={(e) => patch({ password: e.target.value })}
          />
        </div>
        )}
        {draft.protocol === 'SFTP' && (
          <>
            <div className="grid grid-cols-2 gap-2.5">
              {pastedKey ? (
                <label className="block">
                  <span className="field-label">{t('servers.editor.privateKey')}</span>
                  <span className="field">
                    <span style={{ color: 'var(--ink-3)' }}>
                      <Icon name="password" size={15} still />
                    </span>
                    <span className="t-base min-w-0 flex-1 truncate">{t('servers.editor.keyPasted')}</span>
                    <button type="button" className="t-xs font-medium" style={{ color: 'var(--accent-ink)' }} onClick={() => patch({ privateKey: '', keyPassphrase: '' })}>
                      {t('servers.editor.clear')}
                    </button>
                  </span>
                </label>
              ) : (
                <TextField
                  label={t('servers.editor.privateKey')}
                  mono
                  value={draft.privateKey ?? ''}
                  placeholder={t('servers.editor.privateKeyPlaceholder')}
                  onChange={(e) => patch({ privateKey: e.target.value })}
                  onPaste={(e) => {
                    // A pasted key keeps its line breaks (an input field drops them).
                    const text = e.clipboardData.getData('text');
                    if (text.includes('-----BEGIN')) {
                      e.preventDefault();
                      patch({ privateKey: text.trim() + '\n' });
                    }
                  }}
                />
              )}
              <PasswordField label={t('servers.editor.keyPassphrase')} value={draft.keyPassphrase ?? ''} placeholder={t('common.optional')} onChange={(e) => patch({ keyPassphrase: e.target.value })} />
            </div>
            <div className="flex items-center justify-between gap-3 rounded-[10px] px-3 py-2" style={{ background: 'var(--ctl-base)' }}>
              <div className="min-w-0">
                <div className="t-xs font-medium">{t('servers.editor.hostKey')}</div>
                <div className="t-xs t-mono truncate" style={{ color: 'var(--ink-3)', userSelect: 'text' }}>
                  {draft.hostKey || t('servers.editor.hostKeyNone')}
                </div>
              </div>
              {draft.hostKey && (
                <Button size="sm" variant="ghost" onClick={() => patch({ hostKey: '' })}>
                  {t('servers.editor.clear')}
                </Button>
              )}
            </div>
          </>
        )}
      </section>

      </>
      )}

      {/* Display */}
      <section className="space-y-3">
        <span className="t-xs block font-semibold tracking-[0.03em]" style={{ color: 'var(--ink-3)' }}>
          {t('servers.editor.sectionDisplay')}
        </span>
        <div className="grid grid-cols-2 gap-2.5">
          <TextField label={t('servers.editor.name')} value={draft.name} placeholder={drive ? meta.label : draft.host || t('servers.editor.namePlaceholder')} onChange={(e) => patch({ name: e.target.value })} />
          <TextField label={t('servers.editor.remark')} value={draft.remark ?? ''} placeholder={t('servers.editor.remarkPlaceholder')} onChange={(e) => patch({ remark: e.target.value })} />
        </div>
        <div className="flex items-center justify-between rounded-[10px] px-3 py-2.5" style={{ background: 'var(--ctl-base)' }}>
          <div className="flex items-center gap-2.5">
            <Icon name="pin" size={16} still />
            <span className="t-base font-medium">{t('servers.editor.pinToSidebar')}</span>
          </div>
          <Switch size="sm" checked={draft.pinned} onChange={(pinned) => patch({ pinned })} ariaLabel={t('servers.editor.pinToSidebar')} />
        </div>
      </section>

      {/* Preview + result */}
      <div className="space-y-2">
        {!drive && (
        <div className="flex h-10 items-center gap-2.5 rounded-[12px] px-3" style={{ background: 'var(--bg-sunken)', boxShadow: 'inset 0 0 0 0.5px var(--line)' }}>
          <span style={{ color: meta.hue }}>
            <ServerLogo protocol={draft.protocol} size={16} still />
          </span>
          <span className="t-xs t-mono min-w-0 flex-1 truncate" style={{ color: preview ? 'var(--ink-1)' : 'var(--ink-3)', userSelect: 'text' }}>
            {preview ? `${preview}${draft.username ? `\u2003${t('servers.editor.previewUser', { user: draft.username })}` : ''}` : t('servers.editor.previewEmpty')}
          </span>
        </div>
        )}
        {result && (
          <div
            className="anim-pop overflow-hidden rounded-[12px] px-3.5 py-3"
            style={{ background: result.ok ? 'var(--ok-soft)' : 'var(--err-soft)', color: result.ok ? 'var(--ok)' : 'var(--err)' }}
          >
            <div className="flex items-start gap-2.5">
              <span className="mt-0.5">
                <Icon name={result.ok ? 'circle-check' : 'circle-alert'} size={17} still />
              </span>
              <div className="min-w-0 flex-1">
                <div className="t-base font-semibold">{result.message}</div>
                <div className="t-xs mt-0.5 flex flex-wrap items-center gap-x-3 gap-y-1" style={{ color: 'var(--ink-2)' }}>
                  {result.latencyMs > 0 && <span className="t-num">{t('servers.editor.latencyMs', { ms: result.latencyMs })}</span>}
                  {result.serverName && <span>{result.serverName}</span>}
                  {result.version && <span className="t-mono">v{result.version}</span>}
                  {result.detail && (
                    <button type="button" className="underline-offset-2 hover:underline" onClick={() => setShowDetail((v) => !v)}>
                      {showDetail ? t('servers.editor.hideDetail') : t('servers.editor.techDetail')}
                    </button>
                  )}
                </div>
                {showDetail && result.detail && (
                  <div className="t-xs t-mono anim-fade mt-2 rounded-[8px] px-2.5 py-2" style={{ background: 'var(--bg-raised)', color: 'var(--ink-2)', userSelect: 'text' }}>
                    {result.detail}
                  </div>
                )}
              </div>
            </div>
          </div>
        )}
      </div>
    </div>
  );

  return (
    <Sheet
      open={open}
      onClose={onClose}
      width={600}
      leading={
        step === 'drive' ? (
          <DriveMark drive={driveMeta(signing, signName)} size={40} />
        ) : step === 'drives' || step === 'more' ? (
          <span className="flex h-10 w-10 items-center justify-center rounded-full" style={{ background: `${DRIVES_TILE.hue}1c`, color: DRIVES_TILE.hue }}>
            <Icon name="cloud" level="nav" size={20} />
          </span>
        ) : step !== 'type' && !editing ? (
          <button
            type="button"
            data-tip={t('servers.editor.changeType')}
            onClick={() => setStep('type')}
            className="btn-round"
            data-size="lg"
            style={{ background: 'transparent', padding: 0 }}
            data-kubai-trigger
          >
            <ServerLogoTile protocol={meta.id} size={40} />
          </button>
        ) : step !== 'type' ? (
          <ServerLogoTile protocol={meta.id} size={40} />
        ) : (
          <span className="flex h-10 w-10 items-center justify-center rounded-full" style={{ background: 'var(--accent-soft-strong)', color: 'var(--accent-ink)' }}>
            <Icon name="server-rack" level="nav" size={20} />
          </span>
        )
      }
      title={step === 'type' ? t('servers.editor.titleAdd') : step === 'drives' ? t('drives.pickTitle') : step === 'more' ? t('drives.more') : step === 'drive' ? t('drives.signInTitle', { name: inSentence(signLabel) }) : editing ? t('servers.editor.titleEdit', { name: server?.name }) : t('servers.editor.titleConnect', { label: meta.label })}
      subtitle={step === 'type' ? t('servers.editor.subtitleAdd') : step === 'drives' ? t('drives.pickHint') : step === 'more' ? t('drives.moreHint') : step === 'drive' ? undefined : drive ? t('drives.viaExt') : meta.blurb}
      footer={
        step === 'form' ? (
          <>
            <Button icon="activity" loading={testing} onClick={() => void runTest()}>
              {testing ? t('servers.editor.testing') : t('servers.editor.testConnection')}
            </Button>
            {result && (
              <Badge tone={result.ok ? 'ok' : 'err'}>{result.ok ? t('servers.editor.okMs', { ms: result.latencyMs }) : t('servers.editor.connectFailed')}</Badge>
            )}
            <div className="flex-1" />
            <Button variant="ghost" onClick={onClose}>
              {t('common.cancel')}
            </Button>
            <Button variant="primary" loading={saving} onClick={() => void save(!editing)}>
              {editing || onSaved ? t('common.save') : t('servers.editor.saveAndOpen')}
            </Button>
          </>
        ) : step !== 'type' && !(editing && draft.needsLogin) ? (
          <>
            <Button variant="ghost" glyph="arrow-left" onClick={() => setStep(step === 'drives' ? 'type' : step === 'more' ? 'drives' : editing ? 'form' : pickedIn)}>
              {t('common.back')}
            </Button>
            <div className="flex-1" />
          </>
        ) : undefined
      }
    >
      <div key={step} className="anim-page">
        {step === 'type' ? (
          typeStep
        ) : step === 'drives' ? (
          <DrivePicker onPick={(k) => pickDrive(k, 'drives')} onMore={() => setStep('more')} />
        ) : step === 'more' ? (
          <DriveExtGate>
            <MoreDrives onPick={(k, name) => pickDrive(k, 'more', name)} />
          </DriveExtGate>
        ) : step === 'drive' ? (
          <DriveSignIn kind={signing} serverId={server?.id} onDone={(s) => void signedIn(s)} />
        ) : (
          formStep
        )}
      </div>
    </Sheet>
  );
};
