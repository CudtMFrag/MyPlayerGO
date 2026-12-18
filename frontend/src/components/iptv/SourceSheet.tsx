import React, { useEffect, useState } from 'react';
import { useApp } from '../../context/AppStore';
import { useT } from '../../i18n';
import { errorMessage } from '../../lib/bridge';
import { iptvApi, patchIptv, reloadIptv, useIptv, type IptvSource } from '../../lib/iptv';
import { Sheet } from '../ui/Overlay';
import { Button, IconButton, TextField } from '../ui/Primitives';
import { Select } from '../ui/Select';
import { Glyph, Icon } from '../icons/Icon';

type Every = '6' | '12' | '0' | '168' | '-1';

/** Adds a playlist (URL or local file, optional guide) or edits one (and offers to delete it: onDelete asks first). */
export const SourceSheet: React.FC<{ open: boolean; source: IptvSource | null; onClose: () => void; onSaved?: (s: IptvSource) => void; onDelete?: (s: IptvSource) => void }> = ({
  open,
  source,
  onClose,
  onSaved,
  onDelete,
}) => {
  const t = useT();
  const { isDesktop, showToast } = useApp();
  const { data } = useIptv();
  const [name, setName] = useState('');
  const [url, setUrl] = useState('');
  const [epg, setEpg] = useState('');
  const [ua, setUa] = useState('');
  const [every, setEvery] = useState<Every>('0');
  const [advanced, setAdvanced] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  useEffect(() => {
    if (!open) return;
    setName(source?.name ?? '');
    setUrl(source?.url ?? '');
    setEpg(source?.epgUrl ?? '');
    setUa(source?.userAgent ?? '');
    setEvery(String(source?.refreshHours ?? 0) as Every);
    setAdvanced(Boolean(source?.userAgent));
    setBusy(false);
    setError('');
  }, [open, source]);

  const submit = async () => {
    if (!url.trim() || busy) return;
    setBusy(true);
    setError('');
    const draft: Partial<IptvSource> = { ...(source ?? {}), name: name.trim(), url: url.trim(), epgUrl: epg.trim(), userAgent: ua.trim(), refreshHours: Number(every) };
    try {
      let saved: IptvSource;
      if (isDesktop) saved = await iptvApi.saveSource(draft);
      else {
        // Browser preview: keep it in the page's data.
        saved = { channelCount: 0, groupCount: 0, epgChannels: 0, ...draft, id: source?.id ?? `src-${Date.now()}`, name: draft.name || 'IPTV' } as IptvSource;
        if (data) patchIptv({ sources: source ? data.sources.map((s) => (s.id === saved.id ? saved : s)) : [...data.sources, saved] });
      }
      reloadIptv();
      showToast(source ? t('iptv.toast.saved', { name: saved.name }) : t('iptv.toast.added', { name: saved.name, count: saved.channelCount }));
      onSaved?.(saved);
      onClose();
    } catch (e) {
      setError(errorMessage(e));
      setBusy(false);
    }
  };

  const everyOptions: { value: Every; label: string }[] = [
    { value: '6', label: t('iptv.source.every6h') },
    { value: '12', label: t('iptv.source.every12h') },
    { value: '0', label: t('iptv.source.daily') },
    { value: '168', label: t('iptv.source.weekly') },
    { value: '-1', label: t('iptv.source.never') },
  ];
  const playlistEpg = source?.playlistEpg && !epg.trim() ? source.playlistEpg.split(',')[0] : '';

  return (
    <Sheet
      open={open}
      onClose={busy ? () => {} : onClose}
      width={500}
      title={source ? t('iptv.source.editTitle') : t('iptv.source.addTitle')}
      leading={
        <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--accent-soft)', color: 'var(--accent-ink)' }}>
          <Icon name="tv" level="nav" size={20} />
        </span>
      }
      footer={
        <>
          {busy ? (
            <span className="t-xs flex min-w-0 flex-1 items-center gap-2" style={{ color: 'var(--ink-3)' }}>
              <span className="spinner" style={{ width: 13, height: 13 }} />
              <span className="truncate">{t('iptv.source.loading')}</span>
            </span>
          ) : (
            <div className="flex min-w-0 flex-1">
              {source && onDelete && (
                <Button variant="ghost" icon="trash" className="!text-[var(--err)]" onClick={() => onDelete(source)}>
                  {t('iptv.source.delete')}
                </Button>
              )}
            </div>
          )}
          <Button variant="ghost" onClick={onClose} disabled={busy}>
            {t('common.cancel')}
          </Button>
          <Button variant="primary" disabled={!url.trim() || busy} onClick={() => void submit()}>
            {source ? t('common.save') : t('iptv.source.add')}
          </Button>
        </>
      }
    >
      <div className="space-y-3 pt-1">
        <TextField
          label={t('iptv.source.url')}
          mono
          data-autofocus
          value={url}
          placeholder={t('iptv.source.urlPlaceholder')}
          onChange={(e) => setUrl(e.target.value)}
          onKeyDown={(e) => e.key === 'Enter' && void submit()}
          trailing={
            isDesktop ? (
              <IconButton
                icon="folder-open"
                label={t('iptv.source.pickFile')}
                size="xs"
                tone="ghost"
                onClick={async () => {
                  const p = await iptvApi.pickFile().catch(() => '');
                  if (p) setUrl(p);
                }}
              />
            ) : undefined
          }
        />
        <TextField label={t('iptv.source.name')} value={name} placeholder={t('iptv.source.namePlaceholder')} onChange={(e) => setName(e.target.value)} onKeyDown={(e) => e.key === 'Enter' && void submit()} />
        <TextField
          label={t('iptv.source.epg')}
          mono
          value={epg}
          placeholder={playlistEpg ? `${t('iptv.source.epgFromPlaylist')}: ${playlistEpg}` : t('iptv.source.epgPlaceholder')}
          onChange={(e) => setEpg(e.target.value)}
          onKeyDown={(e) => e.key === 'Enter' && void submit()}
        />
        <div className="flex items-center justify-between gap-3 pt-1">
          <span className="field-label !mb-0">{t('iptv.source.refreshEvery')}</span>
          <Select value={every} options={everyOptions} onChange={setEvery} ariaLabel={t('iptv.source.refreshEvery')} width={180} />
        </div>
        <button
          type="button"
          onClick={() => setAdvanced((v) => !v)}
          className="t-xs ease-ui -ml-1 flex items-center gap-1 rounded-full px-1.5 py-1 font-medium"
          style={{ color: 'var(--ink-3)' }}
          aria-expanded={advanced}
        >
          <span style={{ display: 'inline-flex', transform: advanced ? 'rotate(90deg)' : undefined, transition: 'transform var(--dur-2) var(--ease-out)' }}>
            <Glyph name="chevron-right" size={12} strokeWidth={2} />
          </span>
          {t('iptv.source.advanced')}
        </button>
        {advanced && (
          <div className="anim-fade">
            <TextField label={t('iptv.source.userAgent')} mono value={ua} placeholder={t('iptv.source.optional')} onChange={(e) => setUa(e.target.value)} />
          </div>
        )}
        {error && (
          <div className="t-xs anim-fade flex items-start gap-2 rounded-[10px] px-3 py-2.5" style={{ background: 'var(--err-soft)', color: 'var(--err)', userSelect: 'text' }}>
            <span className="mt-px shrink-0">
              <Icon name="circle-alert" size={14} still />
            </span>
            <span className="min-w-0 break-words">{error}</span>
          </div>
        )}
      </div>
    </Sheet>
  );
};
