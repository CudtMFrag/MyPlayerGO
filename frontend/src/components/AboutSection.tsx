import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { errorMessage, isMyGoDesktop, onDesktopEvent } from '../lib/bridge';
import { formatBytes } from '../lib/servers';
import { appApi, mpvVersionLabel, noteBlocks, previewAppInfo, REPO_URL, useUpdateState, vLabel, type AppInfo, type DataDirProgress, type UpdateState } from '../lib/appUpdate';
import { Button, SettingGroup, SettingRow, Switch } from './ui/Primitives';
import { Glyph, Icon, type IconName } from './icons/Icon';
import { Sheet } from './ui/Overlay';
import { Select } from './ui/Select';
import { BrandMark } from './Sidebar';
import { openOnboarding } from './Onboarding';
import { useLocale, useT } from '../i18n';

/** A settings row whose description can hold more than text (a path, a progress bar). */
const Row: React.FC<{ icon: IconName; label: string; desc?: React.ReactNode; searchDesc?: string; control?: React.ReactNode; last?: boolean; extra?: React.ReactNode }> = ({ icon, label, desc, searchDesc, control, last, extra }) => (
  <div className={`relative flex min-h-[56px] items-center justify-between gap-4 px-4 py-3 ${last ? '' : 'hairline-b'}`} data-setting={label} data-setting-desc={searchDesc || undefined} data-setting-icon={icon}>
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
    {extra}
  </div>
);

const Bar: React.FC<{ value: number; running?: boolean }> = ({ value, running }) => (
  <div className="scrape-progress mt-2" data-running={running || undefined}>
    <div className="scrape-bar">
      <span style={{ width: `${Math.max(0, Math.min(100, value * 100))}%`, background: 'var(--accent)' }} />
    </div>
  </div>
);

/**
 * One button that changes with the update's phase: its content swaps with a
 * short fade and its width follows the new content, so 检查更新 turns into
 * 已是最新 (or 下载并安装, a percentage…) in place rather than jumping.
 */
const MorphButton: React.FC<{ k: string; variant?: 'primary' | 'secondary'; busy?: boolean; onClick?: () => void; children: React.ReactNode }> = ({ k, variant = 'secondary', busy, onClick, children }) => {
  const inner = useRef<HTMLSpanElement>(null);
  const [w, setW] = useState<number>();
  useLayoutEffect(() => {
    const el = inner.current;
    if (!el) return;
    const measure = () => setW(el.offsetWidth);
    measure();
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [k]);
  return (
    <Button size="sm" variant={variant} className="upd-morph" data-busy={busy || undefined} aria-busy={busy || undefined} style={w ? { width: w + 22 } : undefined} onClick={busy ? undefined : onClick}>
      <span ref={inner} key={k} className="upd-morph-in">
        {children}
      </span>
    </Button>
  );
};

/** The update row: its label stays 检查更新; the line under it says where
 * things are and the button on the right offers what comes next. The line
 * is always there and a download's progress runs along the row's bottom
 * edge, so the row keeps its height through every phase. */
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
  const current = info && /^\d/.test(info.version) ? tr('settings.about.currentVersion', { version: vLabel(info.version) }) : info ? tr('settings.about.devVersion') : '';
  const frac = phase === 'downloading' && st && st.total > 0 ? st.bytes / st.total : 0;
  let status = current;
  let statusTone = 'var(--ink-3)';
  let btn: React.ReactNode = (
    <MorphButton k="check" onClick={check}>
      {tr('settings.about.checkUpdateLabel')}
    </MorphButton>
  );
  switch (phase) {
    case 'checking':
      btn = (
        <MorphButton k="checking" busy>
          <span className="spinner" style={{ width: 12, height: 12 }} />
          {tr('settings.about.checkingShort')}
        </MorphButton>
      );
      break;
    case 'latest':
      // Still a button: pressing it checks again.
      btn = (
        <MorphButton k="latest" onClick={check}>
          <Glyph name="check" size={13} strokeWidth={2.2} />
          {tr('settings.about.upToDate')}
        </MorphButton>
      );
      break;
    case 'unavailable':
      status = tr('settings.about.unavailable');
      btn = (
        <MorphButton k="again" onClick={check}>
          {tr('settings.about.checkAgain')}
        </MorphButton>
      );
      break;
    case 'available':
      status = tr('settings.about.available', { version: v });
      statusTone = 'var(--ink-2)';
      btn = st?.installable ? (
        <MorphButton k="install" variant="primary" onClick={run(appApi.updateInstall)}>
          {tr('settings.about.downloadInstall')}
        </MorphButton>
      ) : (
        <MorphButton k="get" variant="primary" onClick={run(() => appApi.openExternal(st?.pageUrl || REPO_URL + '/releases/latest'))}>
          {tr('settings.about.goDownload')}
          <Glyph name="arrow-up-right" size={12} strokeWidth={2} />
        </MorphButton>
      );
      break;
    case 'downloading':
      // All bytes in: the checksum (and Windows' scan of the new file) follows.
      status =
        st && st.total > 0 && st.bytes >= st.total
          ? tr('settings.about.verifying', { version: v })
          : `${tr('settings.about.downloadingProgress', { version: v, done: formatBytes(st?.bytes || 0), total: formatBytes(st?.total || 0), speed: formatBytes(st?.speed || 0) })}${st?.installAfter ? tr('settings.about.installAfter') : ''}`;
      btn = (
        <MorphButton k="downloading" busy>
          <span className="t-num">{Math.floor(frac * 100)}%</span>
        </MorphButton>
      );
      break;
    case 'ready':
    case 'applying':
      status = phase === 'ready' ? tr('settings.about.ready', { version: v }) : tr('settings.about.applying');
      statusTone = 'var(--ink-2)';
      btn = (
        <MorphButton k="restart" variant="primary" busy={phase === 'applying'} onClick={run(appApi.updateApply)}>
          {phase === 'applying' && <span className="spinner" style={{ width: 12, height: 12 }} />}
          {tr('settings.about.restartUpdate')}
        </MorphButton>
      );
      break;
    case 'failed':
      status = st?.error || tr('settings.about.unavailable');
      statusTone = 'var(--err)';
      btn = (
        <MorphButton k="retry" onClick={run(appApi.updateDownload)}>
          {tr('common.retry')}
        </MorphButton>
      );
      break;
  }
  const showNotes = Boolean(st?.notes) && (phase === 'available' || phase === 'ready');
  return (
    <Row
      icon="download"
      label={tr('settings.about.checkUpdateLabel')}
      searchDesc={info ? tr('settings.about.version', { version: vLabel(info.version) }) : undefined}
      desc={
        <div key={phase} className="upd-status t-xs t-num mt-0.5 truncate" style={{ color: statusTone }} title={status || undefined}>
          {status || ' '}
        </div>
      }
      control={
        <>
          {showNotes && (
            <Button size="sm" variant="ghost" className="upd-notes" onClick={onNotes}>
              {tr('settings.about.notes')}
            </Button>
          )}
          {btn}
        </>
      }
      extra={
        <div className="upd-bar" data-on={phase === 'downloading' || undefined} aria-hidden>
          <span style={{ transform: `scaleX(${Math.max(0, Math.min(1, frac))})` }} />
        </div>
      }
    />
  );
};

type MoveAsk = { path: string; folder: string };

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
  const [ask, setAsk] = useState<MoveAsk | null>(() => (previewMove ? { path: 'D:/MyPlayerGO', folder: 'D:/' } : null));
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

  const pick = async () => {
    if (!desktop) return;
    try {
      const folder = await appApi.pickFolder(tr('settings.about.pickMoveTitle'));
      if (!folder) return;
      const path = await appApi.dataDirTarget(folder);
      setProg(null);
      setAsk({ path, folder });
    } catch (e) {
      showToast(errorMessage(e));
    }
  };
  const start = async () => {
    if (!ask) return;
    try {
      setProg({ phase: 'copying', bytes: 0, total: 0 });
      await appApi.dataDirMove(ask.folder);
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
          icon="circle-alert"
          label={tr('settings.about.feedbackLabel')}
          control={
            <Button size="sm" variant="ghost" glyph="arrow-up-right" onClick={open((info?.repoUrl || REPO_URL) + '/issues')}>
              GitHub Issues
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
          icon="layers"
          label={tr('settings.about.thirdPartyLabel')}
          control={
            <Button size="sm" variant="ghost" glyph="arrow-up-right" onClick={open((info?.repoUrl || REPO_URL) + '/blob/main/THIRD_PARTY_NOTICES.md')}>
              {tr('settings.about.view')}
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
        <SettingRow
          icon="eye-off"
          label={tr('settings.about.privacyLabel')}
          control={
            <span className="t-xs block max-w-[440px] text-right" style={{ color: 'var(--ink-3)' }}>
              {tr('settings.about.privacyDesc')}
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
          last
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
              <Button size="sm" onClick={() => void pick()}>
                {tr('settings.about.dataDirMove')}
              </Button>
            </>
          }
        />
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
        {/* The notes scroll with the app's overlay scrollbar: seen only while scrolling. */}
        <div className="scroll-area max-h-[50vh] pr-1" style={{ userSelect: 'text' }}>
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
        title={tr('settings.about.moveTitle')}
        footer={
          prog?.phase === 'copying' || prog?.phase === 'restarting' ? null : (
            <>
              <span className="flex-1" />
              <Button onClick={() => setAsk(null)}>{prog?.phase === 'failed' ? tr('common.close') : tr('common.cancel')}</Button>
              {prog?.phase !== 'failed' && (
                <Button variant="primary" onClick={() => void start()}>
                  {tr('settings.about.moveConfirm')}
                </Button>
              )}
            </>
          )
        }
      >
        <div className="space-y-4">
          <div>
            <div className="t-xs mb-1 font-semibold" style={{ color: 'var(--ink-3)' }}>
              {tr('settings.about.moveTo')}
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
              {tr('settings.about.moveNote')}
            </div>
          )}
        </div>
      </Sheet>
    </>
  );
};
