import React, { useEffect, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { errorMessage, isMyGoDesktop, onDesktopEvent } from '../lib/bridge';
import { formatBytes } from '../lib/servers';
import { appApi, mpvVersionLabel, noteBlocks, previewAppInfo, REPO_URL, useUpdateState, vLabel, type AppInfo, type DataDirProgress, type UpdateState } from '../lib/appUpdate';
import { Button, SettingGroup, SettingRow, Switch } from './ui/Primitives';
import { Icon, type IconName } from './icons/Icon';
import { Sheet } from './ui/Overlay';
import { Select } from './ui/Select';
import { BrandMark } from './Sidebar';
import { openOnboarding } from './Onboarding';
import { useLocale, useT } from '../i18n';

/** A settings row whose description can hold more than text (a path, a progress bar). */
const Row: React.FC<{ icon: IconName; label: string; desc?: React.ReactNode; searchDesc?: string; control?: React.ReactNode; last?: boolean }> = ({ icon, label, desc, searchDesc, control, last }) => (
  <div className={`flex min-h-[56px] items-center justify-between gap-4 px-4 py-3 ${last ? '' : 'hairline-b'}`} data-setting={label} data-setting-desc={searchDesc || undefined} data-setting-icon={icon}>
    <div className="flex min-w-0 flex-1 items-center gap-3">
      <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
        <Icon name={icon} size={16} still />
      </span>
      <div className="min-w-0 flex-1">
        <div className="t-base font-medium" style={{ color: 'var(--ink-1)' }}>
          {label}
        </div>
        {desc}
      </div>
    </div>
    {control && <div className="flex shrink-0 items-center gap-2">{control}</div>}
  </div>
);

const Bar: React.FC<{ value: number; running?: boolean }> = ({ value, running }) => (
  <div className="scrape-progress mt-2" data-running={running || undefined}>
    <div className="scrape-bar">
      <span style={{ width: `${Math.max(0, Math.min(100, value * 100))}%`, background: 'var(--accent)' }} />
    </div>
  </div>
);

/** What the update row says and offers in each phase. */
const UpdateRow: React.FC<{ st: UpdateState | null; info: AppInfo | null; onNotes: () => void; setSt: (s: UpdateState) => void }> = ({ st, info, onNotes, setSt }) => {
  const tr = useT();
  const { showToast } = useApp();
  const desktop = isMyGoDesktop();
  const run = (fn: () => Promise<UpdateState | void>) => () => {
    if (!desktop) return;
    void fn()
      .then((s) => s && setSt(s))
      .catch((e) => showToast(errorMessage(e)));
  };
  const phase = st?.phase ?? 'idle';
  const v = vLabel(st?.version);
  // 检查更新 only reports: a newer version opens its notes, with 下载并安装.
  const check = () => {
    if (!desktop) return;
    void appApi
      .updateCheck()
      .then((s) => {
        setSt(s);
        if (s.phase === 'available' || s.phase === 'ready') onNotes();
      })
      .catch((e) => showToast(errorMessage(e)));
  };
  const notesBtn = st?.notes ? (
    <Button size="sm" variant="ghost" onClick={onNotes}>
      {tr('settings.about.notes')}
    </Button>
  ) : null;
  const checkBtn = (
    <Button size="sm" loading={phase === 'checking'} disabled={phase === 'checking'} onClick={check}>
      {tr('settings.about.checkUpdateLabel')}
    </Button>
  );
  let label = tr('settings.about.checkUpdateLabel');
  let desc: React.ReactNode = null;
  let control: React.ReactNode = checkBtn;
  switch (phase) {
    case 'checking':
      label = tr('settings.about.checking');
      break;
    case 'latest':
      label = tr('settings.about.latest');
      break;
    case 'unavailable':
      label = tr('settings.about.unavailable');
      break;
    case 'available':
      label = tr('settings.about.available', { version: v });
      control = (
        <>
          {notesBtn}
          {st?.installable ? (
            <Button size="sm" variant="primary" onClick={run(appApi.updateInstall)}>
              {tr('settings.about.downloadInstall')}
            </Button>
          ) : (
            <Button size="sm" variant="primary" glyph="arrow-up-right" onClick={run(() => appApi.openExternal(st?.pageUrl || REPO_URL + '/releases/latest'))}>
              {tr('settings.about.goDownload')}
            </Button>
          )}
        </>
      );
      break;
    case 'downloading': {
      const frac = st && st.total > 0 ? st.bytes / st.total : 0;
      // All bytes in: the checksum (and Windows' scan of the new file) follows.
      label = st && st.total > 0 && st.bytes >= st.total ? tr('settings.about.verifying', { version: v }) : tr('settings.about.downloading', { version: v });
      desc = (
        <>
          <Bar value={frac} running />
          <div className="t-xs t-num mt-1.5" style={{ color: 'var(--ink-3)' }}>
            {tr('settings.about.progress', { done: formatBytes(st?.bytes || 0), total: formatBytes(st?.total || 0), speed: formatBytes(st?.speed || 0) })}
            {st?.installAfter ? tr('settings.about.installAfter') : ''}
          </div>
        </>
      );
      control = (
        <span className="t-sm t-num w-[44px] text-right" style={{ color: 'var(--ink-2)' }}>
          {Math.floor(frac * 100)}%
        </span>
      );
      break;
    }
    case 'ready':
    case 'applying':
      label = phase === 'ready' ? tr('settings.about.ready', { version: v }) : tr('settings.about.applying');
      control = (
        <>
          {notesBtn}
          <Button size="sm" variant="primary" loading={phase === 'applying'} disabled={phase === 'applying'} onClick={run(appApi.updateApply)}>
            {tr('settings.about.restartUpdate')}
          </Button>
        </>
      );
      break;
    case 'failed':
      label = st?.error || tr('settings.about.unavailable');
      control = (
        <Button size="sm" onClick={run(appApi.updateDownload)}>
          {tr('common.retry')}
        </Button>
      );
      break;
  }
  return <Row icon="download" label={label} searchDesc={info ? tr('settings.about.version', { version: vLabel(info.version) }) : undefined} desc={desc} control={control} />;
};

type MoveAsk = { kind: 'move' | 'import'; path: string; folder: string };

export const AboutSection: React.FC = () => {
  const tr = useT();
  const { showToast, settings, updateSettings } = useApp();
  const locale = useLocale();
  const desktop = isMyGoDesktop();
  const autoCheck = !settings.updateCheckOff;
  const checkDays = ([1, 3, 7].includes(settings.updateCheckDays) ? String(settings.updateCheckDays) : '3') as '1' | '3' | '7';
  const [info, setInfo] = useState<AppInfo | null>(() => (desktop ? null : previewAppInfo()));
  const [st, setSt] = useUpdateState();
  const [notesOpen, setNotesOpen] = useState(false);
  // Browser preview: ?datamove=confirm|copying opens the move sheet.
  const previewMove = desktop ? null : new URLSearchParams(window.location.search).get('datamove');
  const [ask, setAsk] = useState<MoveAsk | null>(() => (previewMove ? { kind: 'move', path: 'D:/MyPlayerGO', folder: 'D:/' } : null));
  const [prog, setProg] = useState<DataDirProgress | null>(() => (previewMove === 'copying' ? { phase: 'copying', bytes: 412_000_000, total: 1_180_000_000 } : null));
  const shownAsk = useRef<MoveAsk | null>(null);
  if (ask) shownAsk.current = ask;

  useEffect(() => {
    if (!desktop) return;
    void appApi
      .info()
      .then(setInfo)
      .catch(() => {});
    return onDesktopEvent<DataDirProgress>('myplayergo:datadir', setProg);
  }, [desktop]);

  const version = info ? (/^\d/.test(info.version) ? tr('settings.about.version', { version: vLabel(info.version) }) : tr('settings.about.devVersion')) : '';
  const open = (url: string) => () => desktop && void appApi.openExternal(url).catch((e) => showToast(errorMessage(e)));

  const pick = async (kind: 'move' | 'import') => {
    if (!desktop) return;
    try {
      const folder = await appApi.pickFolder(kind === 'move' ? tr('settings.about.pickMoveTitle') : tr('settings.about.pickImportTitle'));
      if (!folder) return;
      const path = kind === 'move' ? await appApi.dataDirTarget(folder) : await appApi.dataDirImportSource(folder);
      setProg(null);
      setAsk({ kind, path, folder });
    } catch (e) {
      showToast(errorMessage(e));
    }
  };
  const start = async () => {
    if (!ask) return;
    try {
      setProg({ phase: 'copying', bytes: 0, total: 0 });
      await (ask.kind === 'move' ? appApi.dataDirMove(ask.folder) : appApi.dataDirImport(ask.folder));
    } catch (e) {
      setProg({ phase: 'failed', bytes: 0, total: 0, error: errorMessage(e) });
    }
  };
  const busy = prog?.phase === 'copying' || prog?.phase === 'restarting';
  const a = shownAsk.current;
  const notes = noteBlocks(st?.notes || '', locale === 'zh-CN' ? 'zh' : 'en');
  // The notes sheet's buttons: close it, then act.
  const notesAction = (fn: () => Promise<UpdateState | void>) => () => {
    setNotesOpen(false);
    if (!desktop) return;
    void fn()
      .then((s) => s && setSt(s))
      .catch((e) => showToast(errorMessage(e)));
  };

  return (
    <>
      <div className="card flex items-center gap-4 p-5">
        <BrandMark size={56} />
        <div className="min-w-0 flex-1">
          <div className="t-lg font-semibold">MyPlayerGO</div>
          <div className="t-xs t-num mt-0.5" style={{ color: 'var(--ink-3)', userSelect: 'text' }}>
            {version}
          </div>
        </div>
        <Button size="sm" variant="ghost" icon="sparkles" onClick={openOnboarding}>
          {tr('onboarding.reopen')}
        </Button>
      </div>

      <SettingGroup title={tr('settings.about.groupUpdate')}>
        <UpdateRow st={st} info={info} setSt={setSt} onNotes={() => setNotesOpen(true)} />
        <SettingRow
          icon="clock"
          label={tr('settings.about.autoCheckLabel')}
          last={!autoCheck}
          control={<Switch checked={autoCheck} onChange={(on) => updateSettings({ updateCheckOff: !on })} ariaLabel={tr('settings.about.autoCheckLabel')} />}
        />
        {/* Frequency and 自动下载更新 belong to the automatic checks: folded away with them. */}
        <div className="grid" style={{ gridTemplateRows: autoCheck ? '1fr' : '0fr', transition: 'grid-template-rows var(--dur-3) var(--ease-out)' }} aria-hidden={!autoCheck || undefined} inert={!autoCheck || undefined}>
          <div className="min-h-0 overflow-hidden">
            <SettingRow
              icon="calendar"
              label={tr('settings.about.checkFreqLabel')}
              control={
                <Select<'1' | '3' | '7'>
                  value={checkDays}
                  width={140}
                  ariaLabel={tr('settings.about.checkFreqLabel')}
                  onChange={(v) => updateSettings({ updateCheckDays: Number(v) })}
                  options={[
                    { value: '1', label: tr('settings.about.freqDaily') },
                    { value: '3', label: tr('settings.about.freq3Days') },
                    { value: '7', label: tr('settings.about.freqWeekly') },
                  ]}
                />
              }
            />
            <SettingRow
              icon="sync"
              label={tr('settings.about.autoDownloadLabel')}
              last
              control={<Switch checked={!settings.updateDownloadOff} onChange={(on) => updateSettings({ updateDownloadOff: !on })} ariaLabel={tr('settings.about.autoDownloadLabel')} />}
            />
          </div>
        </div>
      </SettingGroup>

      <SettingGroup title={tr('settings.about.groupProject')}>
        <SettingRow
          icon="globe"
          label={tr('settings.about.repoLabel')}
          control={
            <Button size="sm" variant="ghost" glyph="arrow-up-right" onClick={open(info?.repoUrl || REPO_URL)}>
              github.com/WhiteBr1ck/MyPlayerGO
            </Button>
          }
        />
        <SettingRow
          icon="clipboard"
          label={tr('settings.about.licenseLabel')}
          control={
            <Button size="sm" variant="ghost" glyph="arrow-up-right" onClick={open((info?.repoUrl || REPO_URL) + '/blob/main/LICENSE')}>
              GPL-3.0
            </Button>
          }
        />
        <SettingRow
          icon="disc"
          label={tr('settings.general.engineLabel')}
          control={
            <span className="t-sm t-num" style={{ color: 'var(--ink-2)', userSelect: 'text' }}>
              {mpvVersionLabel(info?.mpvVersion || '')}
            </span>
          }
        />
        {/* TMDB's required notice, on the right like the other rows' values. */}
        <SettingRow
          icon="film"
          label={tr('settings.about.metadataLabel')}
          last
          control={
            <span className="t-xs block max-w-[440px] text-right" style={{ color: 'var(--ink-3)' }}>
              {tr('settings.about.metadataDesc')}
            </span>
          }
        />
      </SettingGroup>

      <SettingGroup title={tr('settings.about.groupData')}>
        <Row
          icon="folder"
          label={tr('settings.general.dataDirLabel')}
          last={!info?.installed}
          desc={
            <>
              <div className="t-xs t-mono mt-0.5 truncate" style={{ color: 'var(--ink-3)', userSelect: 'text' }}>
                {info?.dataDir || ''}
              </div>
              {info?.dataDirMissing && (
                <div className="t-xs mt-0.5" style={{ color: 'var(--warn)' }}>
                  {tr('settings.about.dataDirMissing', { path: info.dataDirMissing })}
                </div>
              )}
              {info?.dataMoveError && (
                <div className="t-xs mt-0.5" style={{ color: 'var(--err)' }}>
                  {tr('settings.about.dataMoveFailed', { error: info.dataMoveError })}
                </div>
              )}
            </>
          }
          control={
            <>
              <Button size="sm" onClick={() => desktop && void appApi.dataDirOpen().catch((e) => showToast(errorMessage(e)))}>
                {tr('common.open')}
              </Button>
              <Button size="sm" onClick={() => void pick('move')}>
                {tr('settings.about.dataDirMove')}
              </Button>
            </>
          }
        />
        {info?.installed && (
          <SettingRow
            icon="import"
            label={tr('settings.about.importLabel')}
            description={tr('settings.about.importDesc')}
            last
            control={
              <Button size="sm" onClick={() => void pick('import')}>
                {tr('settings.about.importBtn')}
              </Button>
            }
          />
        )}
      </SettingGroup>

      <Sheet
        open={notesOpen}
        onClose={() => setNotesOpen(false)}
        width={520}
        title={st?.phase === 'available' || st?.phase === 'ready' ? tr('settings.about.foundTitle', { version: vLabel(st?.version) }) : tr('settings.about.notesTitle', { version: vLabel(st?.version) })}
        subtitle={st?.version ? tr('settings.about.foundFrom', { current: vLabel(st.current), version: vLabel(st.version) }) : undefined}
        footer={
          <>
            <span className="flex-1" />
            <Button onClick={() => setNotesOpen(false)}>{st?.phase === 'available' || st?.phase === 'ready' ? tr('settings.about.later') : tr('common.close')}</Button>
            {st?.phase === 'available' &&
              (st.installable ? (
                <Button variant="primary" onClick={notesAction(appApi.updateInstall)}>
                  {tr('settings.about.downloadInstall')}
                </Button>
              ) : (
                <Button variant="primary" glyph="arrow-up-right" onClick={notesAction(() => appApi.openExternal(st.pageUrl || REPO_URL + '/releases/latest'))}>
                  {tr('settings.about.goDownload')}
                </Button>
              ))}
            {st?.phase === 'ready' && (
              <Button variant="primary" onClick={notesAction(appApi.updateApply)}>
                {tr('settings.about.restartUpdate')}
              </Button>
            )}
          </>
        }
      >
        <div className="max-h-[50vh] overflow-y-auto pr-1" style={{ userSelect: 'text' }}>
          {notes.length === 0 ? (
            <div className="t-sm" style={{ color: 'var(--ink-3)' }}>
              {tr('settings.about.noNotes')}
            </div>
          ) : (
            notes.map((b, i) =>
              b.kind === 'h' ? (
                <div key={i} className="t-sm mb-1.5 mt-4 font-semibold first:mt-0" style={{ color: 'var(--ink-1)' }}>
                  {b.text}
                </div>
              ) : b.kind === 'li' ? (
                <div key={i} className="t-sm flex gap-2 py-0.5" style={{ color: 'var(--ink-2)' }}>
                  <span aria-hidden style={{ color: 'var(--ink-3)' }}>•</span>
                  <span className="min-w-0">
                    {b.tag && (
                      <span className="mr-1.5 font-semibold" style={{ color: 'var(--ink-1)' }}>
                        {b.tag}
                      </span>
                    )}
                    {b.text}
                  </span>
                </div>
              ) : (
                <div key={i} className="t-sm mb-2" style={{ color: 'var(--ink-2)' }}>
                  {b.text}
                </div>
              ),
            )
          )}
        </div>
      </Sheet>

      <Sheet
        open={ask !== null}
        onClose={() => !busy && setAsk(null)}
        dismissible={!busy}
        width={480}
        title={a?.kind === 'import' ? tr('settings.about.importTitle') : tr('settings.about.moveTitle')}
        footer={
          prog?.phase === 'copying' || prog?.phase === 'restarting' ? null : (
            <>
              <span className="flex-1" />
              <Button onClick={() => setAsk(null)}>{prog?.phase === 'failed' ? tr('common.close') : tr('common.cancel')}</Button>
              {prog?.phase !== 'failed' && (
                <Button variant="primary" onClick={() => void start()}>
                  {a?.kind === 'import' ? tr('settings.about.importConfirm') : tr('settings.about.moveConfirm')}
                </Button>
              )}
            </>
          )
        }
      >
        <div className="space-y-4">
          <div>
            <div className="t-xs mb-1 font-semibold" style={{ color: 'var(--ink-3)' }}>
              {a?.kind === 'import' ? tr('settings.about.importFrom') : tr('settings.about.moveTo')}
            </div>
            <div className="t-sm t-mono break-all" style={{ color: 'var(--ink-1)', userSelect: 'text' }}>
              {a?.path}
            </div>
          </div>
          {prog?.phase === 'copying' || prog?.phase === 'restarting' ? (
            <div>
              <Bar value={prog.phase === 'restarting' ? 1 : prog.total > 0 ? prog.bytes / prog.total : 0} running={prog.phase === 'copying'} />
              <div className="t-xs t-num mt-1.5" style={{ color: 'var(--ink-3)' }}>
                {prog.phase === 'restarting' ? tr('settings.about.restarting') : tr('settings.about.copying', { done: formatBytes(prog.bytes), total: formatBytes(prog.total) })}
              </div>
            </div>
          ) : prog?.phase === 'failed' ? (
            <div className="t-sm" style={{ color: 'var(--err)' }}>
              {prog.error}
            </div>
          ) : (
            <div className="t-sm" style={{ color: 'var(--ink-2)' }}>
              {a?.kind === 'import' ? tr('settings.about.importNote') : tr('settings.about.moveNote')}
            </div>
          )}
        </div>
      </Sheet>
    </>
  );
};
