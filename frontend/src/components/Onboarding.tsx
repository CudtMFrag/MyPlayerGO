import React, { useEffect, useReducer, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { LOCALE_OPTIONS, profileNameLabel, useT, type Locale } from '../i18n';
import { isMyGoDesktop } from '../lib/bridge';
import { usePresence } from './ui/Overlay';
import { Button } from './ui/Primitives';
import { Select } from './ui/Select';
import { Glyph, Icon, type IconName } from './icons/Icon';
import { BrandMark } from './Sidebar';
import { AccountAvatar } from './Avatar';
import { AccountEditor } from './AccountEditor';
import { SignInSheet } from './AccountCloud';
import { ServerEditor } from './ServerEditor';
import { ServerLogo, ServerLogoTile } from './ServerLogo';
import { driveKind } from '../lib/drives';
import { protocolMeta, serverType } from '../lib/servers';
import type { LocalProfile, SoftwareSettings } from '../types/app';
import { isCloudAccount } from '../lib/syncLocation';

/*
 * The first-launch 引导: full-window, one step at a time (欢迎, 外观, 账户,
 * 添加媒体服务器, 完成), 跳过 always there. Go marks a fresh data folder
 * "pending" (settings.onboarding) and an upgraded one "done"; finishing or
 * skipping marks this PC done. 关于 opens it again; the browser preview
 * forces it with ?onboarding=1 (&onbstep=0-4 opens a step).
 */

const preview = typeof window !== 'undefined' && !isMyGoDesktop() ? new URLSearchParams(window.location.search) : new URLSearchParams();

let forced = preview.get('onboarding') === '1';
const listeners = new Set<() => void>();
const emit = () => listeners.forEach((f) => f());

/** Opens the 引导 again (关于). */
export function openOnboarding() {
  forced = true;
  emit();
}

function useForced(): boolean {
  const [, force] = useReducer((x: number) => x + 1, 0);
  useEffect(() => {
    listeners.add(force);
    return () => {
      listeners.delete(force);
    };
  }, []);
  return forced;
}

const STEPS = ['welcome', 'appearance', 'account', 'servers', 'done'] as const;
type Step = (typeof STEPS)[number];

/** Shown on a first launch (main window only) or when opened again. */
export const OnboardingHost: React.FC = () => {
  const { settings, booted, updateSettings } = useApp();
  const open = useForced() || (booted && settings.onboarding === 'pending');
  const finish = () => {
    forced = false;
    emit();
    if (settings.onboarding !== 'done') updateSettings({ onboarding: 'done' });
  };
  return <Onboarding open={open} onFinish={finish} />;
};

const Onboarding: React.FC<{ open: boolean; onFinish: () => void }> = ({ open, onFinish }) => {
  const t = useT();
  const { settings, updateSettings, servers, activeProfile } = useApp();
  const { mounted, state } = usePresence(open, 440);
  const [index, setIndex] = useState(() => Math.min(STEPS.length - 1, Math.max(0, Number(preview.get('onbstep')) || 0)));
  const [dir, setDir] = useState<1 | -1>(1);
  const [sheet, setSheet] = useState<'' | 'signin' | 'create' | 'server'>('');
  // The empty sync folder an account is being created in.
  const [cloudAt, setCloudAt] = useState<LocalProfile | null>(null);
  // After signing in: servers from the cloud skip 添加媒体服务器.
  const [afterAccount, setAfterAccount] = useState<'' | 'signin' | 'create'>('');
  const primary = useRef<HTMLButtonElement | null>(null);
  const step: Step = STEPS[index];

  useEffect(() => {
    if (open) {
      setIndex(Math.min(STEPS.length - 1, Math.max(0, Number(preview.get('onbstep')) || 0)));
      setDir(1);
    }
  }, [open]);

  const go = (to: number) => {
    setDir(to >= index ? 1 : -1);
    setIndex(Math.max(0, Math.min(STEPS.length - 1, to)));
  };
  const next = () => (step === 'done' ? onFinish() : go(index + 1));
  const back = () => go(index - 1);

  useEffect(() => {
    if (!afterAccount) return;
    setAfterAccount('');
    go(STEPS.indexOf(afterAccount === 'signin' && servers.length > 0 ? 'done' : 'servers'));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [afterAccount, servers.length]);

  // Each step's main button takes the focus: Enter continues.
  useEffect(() => {
    if (!open) return;
    const id = window.setTimeout(() => primary.current?.focus({ preventScroll: true }), 80);
    return () => window.clearTimeout(id);
  }, [open, index]);

  // ← and → walk the steps (not while typing or a sheet is open).
  useEffect(() => {
    if (!open || sheet) return;
    const onKey = (e: KeyboardEvent) => {
      const el = e.target as HTMLElement | null;
      if (e.defaultPrevented || el?.closest('input, textarea, [role=listbox], [role=radiogroup]')) return;
      if (e.key === 'ArrowRight' && step !== 'done') next();
      else if (e.key === 'ArrowLeft' && index > 0) back();
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  if (!mounted) return null;
  const named = settings.accountEnabled;

  let body: React.ReactNode = null;
  let primaryLabel = t('onboarding.continue');
  let primaryVariant: 'primary' | 'secondary' = 'primary';
  if (step === 'welcome') {
    primaryLabel = t('onboarding.start');
    body = (
      <>
        <BrandMark size={112} tilt />
        <h1 className="onb-title mt-7">MyPlayerGO</h1>
        <p className="onb-lede">{t('onboarding.welcomeLine')}</p>
      </>
    );
  } else if (step === 'appearance') {
    body = (
      <>
        <h1 className="onb-title">{t('onboarding.appearanceTitle')}</h1>
        <div role="radiogroup" aria-label={t('onboarding.appearanceTitle')} className="mt-8 flex justify-center gap-5">
          {(['light', 'dark', 'system'] as const).map((th) => (
            <ThemeTile key={th} theme={th} on={settings.theme === th} onClick={() => updateSettings({ theme: th })} />
          ))}
        </div>
        <div className="mt-8 flex items-center justify-center gap-3">
          <span className="t-base" style={{ color: 'var(--ink-2)' }}>
            {t('onboarding.language')}
          </span>
          <Select<Locale> value={settings.language as Locale} width={160} ariaLabel={t('onboarding.language')} onChange={(language) => updateSettings({ language })} options={LOCALE_OPTIONS.map((o) => ({ value: o.value, label: o.label }))} />
        </div>
      </>
    );
  } else if (step === 'account') {
    if (!named) {
      primaryLabel = t('onboarding.later');
      primaryVariant = 'secondary';
    }
    body = (
      <>
        <h1 className="onb-title">{t('onboarding.accountTitle')}</h1>
        {named ? (
          <div className="onb-card mt-8 flex items-center gap-4 px-5 py-4 text-left">
            <AccountAvatar profile={activeProfile} size={48} />
            <div className="min-w-0 flex-1">
              <div className="t-base truncate font-semibold">{profileNameLabel(activeProfile.name)}</div>
              <div className="t-xs mt-0.5" style={{ color: 'var(--ink-3)' }}>
                {isCloudAccount(activeProfile) ? t('account.kindCloud') : t('account.kindLocal')}
              </div>
            </div>
            <span style={{ color: 'var(--ok)' }}>
              <Icon name="circle-check" size={20} still />
            </span>
          </div>
        ) : (
          <div className="mt-8 space-y-2.5">
            <Choice icon="cloud" title={t('account.signIn')} desc={t('onboarding.signInDesc')} onClick={() => setSheet('signin')} />
            <Choice icon="user" title={t('onboarding.createLocal')} desc={t('onboarding.createLocalDesc')} onClick={() => {
                setCloudAt(null);
                setSheet('create');
              }}
            />
          </div>
        )}
      </>
    );
  } else if (step === 'servers') {
    if (servers.length === 0) {
      primaryLabel = t('onboarding.later');
      primaryVariant = 'secondary';
    }
    body = (
      <>
        <div className="flex justify-center gap-3">
          {['SMB', 'WebDAV', 'Jellyfin', 'Emby', 'Plex'].map((p) => (
            <ServerLogoTile key={p} protocol={p} size={52} />
          ))}
        </div>
        <h1 className="onb-title mt-7">{t('onboarding.serversTitle')}</h1>
        <p className="onb-lede">{t('onboarding.serversLine')}</p>
        {servers.length > 0 && (
          <div className="onb-card mt-7 max-h-[188px] overflow-y-auto text-left">
            {servers.map((s, i) => (
              <div key={s.id} className={`flex items-center gap-3 px-4 py-2.5 ${i < servers.length - 1 ? 'hairline-b' : ''}`}>
                <ServerLogo protocol={serverType(s)} size={18} still />
                <span className="t-base min-w-0 flex-1 truncate font-medium">{s.name}</span>
                <span className="t-xs t-mono min-w-0 truncate" style={{ color: 'var(--ink-3)' }}>
                  {driveKind(s) ? protocolMeta(serverType(s)).label : s.host}
                </span>
              </div>
            ))}
          </div>
        )}
        <div className="mt-6 flex justify-center">
          <Button variant={servers.length ? 'ghost' : 'primary'} glyph="plus" onClick={() => setSheet('server')}>
            {servers.length ? t('onboarding.addAnother') : t('onboarding.addServer')}
          </Button>
        </div>
      </>
    );
  } else {
    primaryLabel = t('onboarding.finish');
    body = (
      <>
        {named ? (
          <span className="onb-done">
            <AccountAvatar profile={activeProfile} size={88} />
          </span>
        ) : (
          <span className="onb-done flex h-[88px] w-[88px] items-center justify-center rounded-full" style={{ background: 'var(--accent-soft)', color: 'var(--accent-ink)' }}>
            <Glyph name="check" size={42} strokeWidth={2.2} />
          </span>
        )}
        <h1 className="onb-title mt-7">{t('onboarding.doneTitle')}</h1>
        {named && <p className="onb-lede">{profileNameLabel(activeProfile.name)}</p>}
      </>
    );
  }

  return (
    <div className="onb fixed inset-0 z-[150]" data-state={state} role="dialog" aria-modal="true" aria-label={t('onboarding.title')}>
      <div className="app-drag absolute inset-x-0 top-0 h-[58px]" />
      {step !== 'done' && (
        <div className="app-no-drag absolute top-3.5" style={{ right: isMyGoDesktop() ? 'max(20px, calc(var(--mygo-titlebar-inset-right, 138px) + 12px))' : 20 }}>
          <Button variant="ghost" size="sm" onClick={onFinish}>
            {t('onboarding.skip')}
          </Button>
        </div>
      )}

      <div className="flex h-full flex-col items-center px-8 pt-[58px] pb-8">
        <div className="flex min-h-0 w-full flex-1 items-center justify-center">
          <div key={step} className="onb-step flex w-full max-w-[560px] flex-col items-center text-center" data-dir={dir}>
            {body}
          </div>
        </div>
        <div className="grid w-full max-w-[560px] grid-cols-[1fr_auto_1fr] items-center">
          <div>
            {index > 0 && step !== 'done' && (
              <Button variant="ghost" glyph="chevron-left" onClick={back}>
                {t('onboarding.back')}
              </Button>
            )}
          </div>
          <div className="flex items-center gap-2" aria-hidden="true">
            {STEPS.map((s, i) => (
              <span key={s} className="onb-dot" data-on={i === index || undefined} data-past={i < index || undefined} />
            ))}
          </div>
          <div className="flex justify-end">
            <Button ref={primary} variant={primaryVariant} size="lg" onClick={next}>
              {primaryLabel}
            </Button>
          </div>
        </div>
      </div>

      <SignInSheet
        open={sheet === 'signin'}
        onClose={() => setSheet('')}
        onDone={() => setAfterAccount('signin')}
        onCreate={(loc) => {
          setCloudAt(loc);
          setSheet('create');
        }}
      />
      <AccountEditor
        mode="create"
        open={sheet === 'create'}
        cloudAt={cloudAt}
        onClose={() => setSheet('')}
        onDone={() => setAfterAccount('create')}
      />
      <ServerEditor open={sheet === 'server'} server={null} onClose={() => setSheet('')} />
    </div>
  );
};

/** A step's choice: icon, title, one line, chevron. */
const Choice: React.FC<{ icon: IconName; title: string; desc: string; onClick: () => void }> = ({ icon, title, desc, onClick }) => (
  <button type="button" className="onb-choice flex w-[420px] max-w-full items-center gap-4 px-5 py-4 text-left" onClick={onClick}>
    <span className="flex h-10 w-10 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--accent-soft)', color: 'var(--accent-ink)' }}>
      <Icon name={icon} size={19} />
    </span>
    <span className="min-w-0 flex-1">
      <span className="t-base block font-semibold">{title}</span>
      <span className="t-xs mt-0.5 block" style={{ color: 'var(--ink-3)' }}>
        {desc}
      </span>
    </span>
    <span style={{ color: 'var(--ink-3)' }}>
      <Glyph name="chevron-right" size={15} />
    </span>
  </button>
);

/** 浅色 / 深色 / 跟随系统 as small app windows. */
const ThemeTile: React.FC<{ theme: SoftwareSettings['theme']; on: boolean; onClick: () => void }> = ({ theme, on, onClick }) => {
  const t = useT();
  const label = t(`settings.appearance.${theme}`);
  return (
    <button type="button" role="radio" aria-checked={on} className="onb-theme flex flex-col items-center gap-2.5" data-on={on || undefined} onClick={onClick}>
      <span className="onb-theme-art" data-theme-art={theme}>
        <span className="onb-win" data-tone="light">
          <i />
          <b />
          <b />
          <b />
        </span>
        <span className="onb-win" data-tone="dark">
          <i />
          <b />
          <b />
          <b />
        </span>
      </span>
      <span className="t-base font-medium" style={{ color: on ? 'var(--ink-1)' : 'var(--ink-2)' }}>
        {label}
      </span>
    </button>
  );
};
