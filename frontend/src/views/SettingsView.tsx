import React, { useMemo, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { desktopBridge, errorMessage, isMacOS, modKbd, type MetaProvider, type SettingsResetScope } from '../lib/bridge';
import { resetMetaMisses, useScrapeStatus } from '../lib/meta';
import { forgetCovers } from '../lib/folderCover';
import { onSettingsSection, takeSettingsSection } from '../lib/settingsNav';
import { useSubTransLangs } from '../lib/subTransLangs';
import { formatBytes } from '../lib/servers';
import { Badge, Button, IconButton, Segmented, SettingGroup, SettingRow, Slider, Switch, TextField } from '../components/ui/Primitives';
import { Glyph, Icon, type IconName } from '../components/icons/Icon';
import { useContextMenu } from '../components/ui/ContextMenu';
import { Popover, Sheet } from '../components/ui/Overlay';
import { GlidePill, useGlideActive, useGlideHover } from '../components/ui/Glide';
import { AccentPicker } from '../components/AccentPicker';
import { SkipSettings } from '../components/player/SkipSettings';
import { SearchExcludeList } from '../components/SearchExcludeList';
import { Select } from '../components/ui/Select';
import { AccountSettings } from '../components/AccountSettings';
import { findSettings, jumpToSetting, settingsQuery, SettingsFindResults, useCjkVersion, useHarvest, type FindEntry, type FindSection } from '../components/SettingsFind';
import type { BDJStatus, EndAction, EnhanceFeatureKey, EnhanceFeatures, ExtensionCatalog, ExtensionCategory, ExtensionItem, ExtensionProgress, FullscreenHide, HomeStyle, NvidiaInterpStatus, ThemePreference } from '../types/app';
import { AboutSection } from '../components/AboutSection';
import { appApi, vLabel } from '../lib/appUpdate';
import { downloadsApi, useDownloads } from '../lib/downloads';
import { AgentSettings } from '../components/AgentSettings';
import { extDescLabel, extLabel, extSizeLabel, extTagLabel, LOCALE_OPTIONS, t, useLocale, useT, type Locale, type MessageKey } from '../i18n';

type Section = 'appearance' | 'general' | 'playback' | 'shortcuts' | 'fonts' | 'lab' | 'library' | 'account' | 'agent' | 'about';

const CATEGORY_ICON: Record<ExtensionCategory, IconName> = {
  quality: 'wand',
  interact: 'disc',
  pro: 'gauge',
  font: 'type',
};

/** What a download shows on its button. */
function extProgressLabel(p: ExtensionProgress): string {
  if (p.phase === 'verify') return t('player.enhance.phaseVerify');
  if (p.phase === 'extract') return t('player.enhance.phaseExtract');
  return p.total > 0 ? t('player.enhance.phaseDownloadPct', { pct: Math.min(100, Math.round((p.bytes / p.total) * 100)) }) : t('player.enhance.phaseDownload');
}

const SECTIONS: { id: Section; labelKey: MessageKey; icon: IconName }[] = [
  { id: 'appearance', labelKey: 'settings.sections.appearance', icon: 'appearance' },
  { id: 'general', labelKey: 'settings.sections.general', icon: 'settings' },
  { id: 'playback', labelKey: 'settings.sections.playback', icon: 'play' },
  { id: 'fonts', labelKey: 'settings.sections.fonts', icon: 'subtitles' },
  { id: 'shortcuts', labelKey: 'settings.sections.shortcuts', icon: 'text-cursor' },
  { id: 'library', labelKey: 'settings.sections.library', icon: 'database' },
  { id: 'lab', labelKey: 'settings.sections.lab', icon: 'wand' },
  { id: 'account', labelKey: 'settings.sections.account', icon: 'user' },
  { id: 'agent', labelKey: 'settings.sections.agent', icon: 'sparkles' },
  { id: 'about', labelKey: 'settings.sections.about', icon: 'info' },
];

/** The languages a track can be preferred in ('orig': the film's own). */
const LANGS: { id: string; labelKey: MessageKey }[] = [
  { id: 'orig', labelKey: 'media.langs.orig' },
  { id: 'zh-Hans', labelKey: 'media.langs.zh-Hans' },
  { id: 'zh-Hant', labelKey: 'media.langs.zh-Hant' },
  { id: 'yue', labelKey: 'media.langs.yue' },
  { id: 'en', labelKey: 'media.langs.en' },
  { id: 'ja', labelKey: 'media.langs.ja' },
  { id: 'ko', labelKey: 'media.langs.ko' },
  { id: 'fr', labelKey: 'media.langs.fr' },
  { id: 'de', labelKey: 'media.langs.de' },
  { id: 'es', labelKey: 'media.langs.es' },
  { id: 'it', labelKey: 'media.langs.it' },
  { id: 'ru', labelKey: 'media.langs.ru' },
  { id: 'th', labelKey: 'media.langs.th' },
  { id: 'pt', labelKey: 'media.langs.pt' },
];

/**
 * An ordered list of preferred languages: the first that a file has wins.
 * The row shows them in one line; a popover orders them (move up, remove)
 * and adds more, however many there are.
 */
const LangOrder: React.FC<{ value: string[]; onChange: (v: string[]) => void; allowOrig?: boolean; label: string }> = ({ value, onChange, allowOrig, label }) => {
  const tr = useT();
  const menu = useContextMenu();
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement | null>(null);
  const label0 = (id: string) => {
    const found = LANGS.find((l) => l.id === id);
    return found ? tr(found.labelKey) : id;
  };
  const rest = LANGS.filter((l) => !value.includes(l.id) && (allowOrig || l.id !== 'orig'));
  const move = (i: number) => {
    const v = [...value];
    [v[i - 1], v[i]] = [v[i], v[i - 1]];
    onChange(v);
  };
  const summary = value.length ? value.map(label0).join(tr('common.listSep')) : tr('settings.playback.followFileDefault');
  return (
    <>
      <button
        ref={btn}
        type="button"
        className="btn app-no-drag"
        data-size="sm"
        aria-label={label}
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        style={{
          height: 32,
          paddingRight: 10,
          fontSize: 12,
          background: open ? 'var(--ctl-hover)' : undefined,
        }}
      >
        <span className="max-w-[240px] truncate">{summary}</span>
        <span
          style={{
            color: 'var(--ink-3)',
            transform: open ? 'rotate(180deg)' : undefined,
            transition: 'transform var(--dur-2) var(--ease-out)',
          }}
        >
          <Glyph name="chevron-down" size={12} strokeWidth={2} />
        </span>
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={btn.current} width={280} align="end">
        <div className="t-xs px-2.5 pt-1.5 pb-2" style={{ color: 'var(--ink-3)' }}>
          {tr('settings.playback.langOrderHint')}
        </div>
        <div className="scroll-area max-h-[300px]" style={{ scrollbarGutter: 'auto' }}>
          {value.map((id, i) => (
            <div key={id} className="lang-row">
              <span className="lang-rank">{i + 1}</span>
              <span className="t-base min-w-0 flex-1 truncate">{label0(id)}</span>
              <IconButton glyph="arrow-up" label={tr('settings.playback.moveUp')} size="xs" disabled={i === 0} onClick={() => move(i)} />
              <IconButton glyph="x" label={tr('common.remove')} size="xs" onClick={() => onChange(value.filter((x) => x !== id))} />
            </div>
          ))}
          {value.length === 0 && (
            <div className="t-xs px-2.5 py-2" style={{ color: 'var(--ink-3)' }}>
              {tr('settings.playback.noLangSelected')}
            </div>
          )}
        </div>
        {rest.length > 0 && (
          <button
            type="button"
            className="lang-add mt-1.5 w-full justify-center"
            onClick={(e) => menu.openAt(e.currentTarget, rest.map((l) => ({ label: tr(l.labelKey), onSelect: () => onChange([...value, l.id]) })))}
          >
            <Glyph name="plus" size={11} strokeWidth={2.2} />
            {tr('settings.playback.addLang')}
          </button>
        )}
      </Popover>
    </>
  );
};

/** Every key and gesture, as the player and the library handle them. */
function buildShortcuts(tr: ReturnType<typeof useT>): { group: string; rows: [string[], string][] }[] {
  return [
    {
      group: tr('settings.shortcuts.groupPlayback'),
      rows: [
        [['Space', 'K'], tr('settings.shortcuts.playPause')],
        [['←', '→'], tr('settings.shortcuts.seek')],
        [['Shift ←', 'Shift →'], tr('settings.shortcuts.seek3x')],
        [['J', 'L'], tr('settings.shortcuts.seek')],
        [['Home'], tr('settings.shortcuts.fromStart')],
        [['End'], tr('settings.shortcuts.toEnd')],
        [['0 – 9'], tr('settings.shortcuts.jumpPercent')],
        [['[', ']'], tr('settings.shortcuts.speedChange')],
        [['Backspace'], tr('settings.shortcuts.speedReset')],
        [['PgUp', 'PgDn'], tr('settings.shortcuts.prevNextChapter')],
        [['P', 'N'], tr('settings.shortcuts.prevNextChapter')],
      ],
    },
    {
      group: tr('settings.shortcuts.groupPictureAudio'),
      rows: [
        [['↑', '↓'], tr('settings.shortcuts.volume')],
        [['M'], tr('settings.shortcuts.mute')],
        [['F', 'Enter'], tr('settings.shortcuts.toggleFullscreen')],
        [[tr('settings.shortcuts.keyDoubleClick')], tr('settings.shortcuts.toggleFullscreen')],
        [[tr('settings.shortcuts.keyRightClick')], tr('settings.shortcuts.playPause')],
        [[tr('settings.shortcuts.keyScroll')], tr('settings.shortcuts.volume')],
        [['Esc'], tr('settings.shortcuts.escClose')],
        [[modKbd('S'), ...(isMacOS() ? [] : ['PrtSc'])], tr('settings.shortcuts.screenshot')],
        [[modKbd('W')], tr('settings.shortcuts.closePlayer')],
        [['S'], tr('skip.shortcut')],
      ],
    },
    {
      group: tr('settings.shortcuts.groupMenus'),
      rows: [
        [['S'], tr('settings.shortcuts.subtitle')],
        [['A'], tr('settings.shortcuts.audio')],
        [['H'], tr('settings.shortcuts.pictureHdr')],
        [['Shift H'], tr('settings.shortcuts.hdrAnalysis')],
        [['R'], tr('settings.shortcuts.aspect')],
        [['C'], tr('settings.shortcuts.chapters')],
        [['I'], tr('settings.shortcuts.mediaInfo')],
        [['Shift I'], tr('settings.shortcuts.videoStats')],
      ],
    },
    {
      group: tr('settings.shortcuts.groupLibrary'),
      rows: [
        [[modKbd('K'), modKbd('F')], tr('settings.shortcuts.search')],
        [[modKbd('O')], tr('settings.shortcuts.openLocal')],
        [['Backspace', isMacOS() ? '⌥ ←' : 'Alt ←'], tr('settings.shortcuts.goBack')],
        [[tr('settings.shortcuts.keyMouseBack')], tr('settings.shortcuts.goBack')],
      ],
    },
  ];
}

/** A jump: seconds, or to the next keyframe (-1), which excludes a length. */
function buildSeekOptions(tr: ReturnType<typeof useT>): { value: string; label: string; hint?: string }[] {
  return [
    ...[1, 2, 3, 5, 10, 15, 20, 30, 45, 60].map((n) => ({ value: String(n), label: tr('settings.playback.seekSeconds', { n }) })),
    { value: '-1', label: tr('settings.playback.seekKeyframe'), hint: tr('settings.playback.seekKeyframeHint') },
  ];
}

/** 全屏时隐藏播放器界面: what the chosen value does. */
function hideChromeDesc(tr: ReturnType<typeof useT>, v: FullscreenHide): string {
  if (v === 'never') return tr('settings.playback.hideChromeNeverDesc');
  if (v === 'edge') return tr('settings.playback.hideChromeEdgeDesc');
  return tr('settings.playback.hideChromeSecDesc', { sec: Number(v) });
}

function buildProviderFallback(tr: ReturnType<typeof useT>): MetaProvider[] {
  return [
    {
      id: 'tmdb',
      name: 'TMDB',
      desc: tr('settings.scrape.simTmdbDesc'),
      needsKey: true,
      ready: false,
      builtinKey: false,
    },
    {
      id: 'bangumi',
      name: tr('settings.scrape.simBangumiName'),
      desc: tr('settings.scrape.simBangumiDesc'),
      needsKey: false,
      ready: true,
      builtinKey: false,
    },
    {
      id: 'tvmaze',
      name: 'TVmaze',
      desc: tr('settings.scrape.simTvmazeDesc'),
      needsKey: false,
      ready: true,
      builtinKey: false,
    },
    {
      id: 'itunes',
      name: 'Apple TV (iTunes)',
      desc: tr('settings.scrape.simItunesDesc'),
      needsKey: false,
      ready: true,
      builtinKey: false,
    },
  ];
}

/**
 * 刮削: films on the user's shares get their artwork, story and cast from
 * the metadata sources, matched from the file name, out of the box (the
 * keyless sources need nothing; TMDB uses a built-in key when the build
 * has one, or the user's). Sources are tried in order; the first sure
 * match wins.
 */
/** 搜索: what the search may index and ask. */
const SearchSettings: React.FC = () => {
  const tr = useT();
  const { isDesktop, settings, updateSettings, showToast } = useApp();
  const [count, setCount] = useState<number | null>(null);
  const refresh = React.useCallback(() => {
    if (isDesktop) void desktopBridge.searchIndexCount().then(setCount).catch(() => {});
  }, [isDesktop]);
  React.useEffect(refresh, [refresh]);
  const clear = () => {
    if (!isDesktop) return;
    void desktopBridge.searchClearIndex().then(() => {
      setCount(0);
      showToast(tr('settings.search.cleared'));
    });
  };
  return (
    <SettingGroup title={tr('settings.search.group')}>
      <SettingRow
        icon="search"
        label={tr('settings.search.indexLabel')}
        description={tr('settings.search.indexDesc')}
        control={
          <Switch
            checked={!settings.searchIndexOff}
            onChange={(on) => {
              updateSettings({ searchIndexOff: !on });
              if (!on) clear();
            }}
            ariaLabel={tr('settings.search.indexLabel')}
          />
        }
      />
      <SettingRow
        icon="database"
        label={tr('settings.search.countLabel')}
        meta={count == null ? undefined : tr('settings.search.countMeta', { count })}
        control={
          <div className="flex gap-2">
            <Button size="sm" disabled={settings.searchIndexOff} onClick={() => isDesktop && void desktopBridge.searchRecrawl().then(() => window.setTimeout(refresh, 1500))}>
              {tr('settings.search.rebuild')}
            </Button>
            <Button size="sm" onClick={clear}>
              {tr('settings.search.clear')}
            </Button>
          </div>
        }
      />
      <SearchExcludeList />
      <SettingRow icon="globe" label={tr('settings.search.onlineLabel')} description={tr('settings.search.onlineDesc')} control={<Switch checked={!settings.searchOnlineOff} onChange={(on) => updateSettings({ searchOnlineOff: !on })} ariaLabel={tr('settings.search.onlineLabel')} />} />
      <SettingRow icon="history" label={tr('settings.search.historyLabel')} description={tr('settings.search.historyDesc')} last control={<Switch checked={!settings.searchHistoryOff} onChange={(on) => updateSettings({ searchHistoryOff: !on })} ariaLabel={tr('settings.search.historyLabel')} />} />
    </SettingGroup>
  );
};

const ScrapeSettings: React.FC = () => {
  const tr = useT();
  const { isDesktop, settings, updateSettings, showToast } = useApp();
  const [key, setKey] = useState(settings.tmdbKey);
  const [shown, setShown] = useState(false);
  const [testing, setTesting] = useState(false);
  const [info, setInfo] = useState<{ bytes: number; files: number } | null>(null);
  const [remoteProviders, setRemoteProviders] = useState<MetaProvider[] | null>(null);
  const providers = remoteProviders ?? buildProviderFallback(tr);
  const refresh = () => {
    if (isDesktop) void desktopBridge.metaCacheInfo().then(setInfo).catch(() => {});
  };
  const loadProviders = () => {
    if (isDesktop) void desktopBridge.metaProviders().then((p) => p?.length && setRemoteProviders(p)).catch(() => {});
  };
  React.useEffect(refresh, [isDesktop]);
  React.useEffect(loadProviders, [isDesktop, settings.tmdbKey, settings.language]);
  const enabled = settings.scrapeProviders ?? [];
  // Enabled sources in their order, then the others.
  const ordered = [...enabled.map((id) => providers.find((p) => p.id === id)).filter((p): p is MetaProvider => Boolean(p)), ...providers.filter((p) => !enabled.includes(p.id))];
  const setEnabled = (list: string[]) => {
    updateSettings({ scrapeProviders: list });
    resetMetaMisses();
  };
  const toggle = (id: string, on: boolean) => setEnabled(on ? ordered.filter((p) => p.id === id || enabled.includes(p.id)).map((p) => p.id) : enabled.filter((x) => x !== id));
  const moveUp = (id: string) => {
    const i = enabled.indexOf(id);
    if (i <= 0) return;
    const next = [...enabled];
    [next[i - 1], next[i]] = [next[i], next[i - 1]];
    setEnabled(next);
  };
  const tmdb = providers.find((p) => p.id === 'tmdb');
  const dirty = key.trim() !== settings.tmdbKey;
  const save = () => {
    const k = key.trim();
    if (!isDesktop || !k) {
      updateSettings({ tmdbKey: k });
      return;
    }
    setTesting(true);
    desktopBridge
      .metaTestKey(k)
      .then(() => {
        updateSettings({ tmdbKey: k });
        resetMetaMisses();
        showToast(tr('toast.tmdbConnected'));
      })
      .catch((e) => showToast(errorMessage(e)))
      .finally(() => setTesting(false));
  };  return (
    <SettingGroup title={tr('settings.scrape.groupTitle')}>
      <SettingRow
        icon="sparkles"
        label={tr('settings.scrape.enableLabel')}
        description={tr('settings.scrape.enableDesc')}
        control={<Switch checked={settings.scrapeEnabled} onChange={(scrapeEnabled) => updateSettings({ scrapeEnabled })} ariaLabel={tr('settings.scrape.enableLabel')} />}
      />
      {settings.scrapeEnabled && (
        <SettingRow
          icon="wand"
          label={tr('settings.scrape.autoLabel')}
          description={tr('settings.scrape.autoDesc')}
          control={
            <Switch
              checked={settings.scrapeAuto !== false}
              onChange={(scrapeAuto) => {
                updateSettings({ scrapeAuto });
                resetMetaMisses();
              }}
              ariaLabel={tr('settings.scrape.autoLabel')}
            />
          }
        />
      )}
      {settings.scrapeEnabled && (
        <SettingRow
          icon="globe"
          label={tr('settings.scrape.nfoOnlineLabel')}
          description={tr('settings.scrape.nfoOnlineDesc')}
          control={<Switch checked={Boolean(settings.scrapeNfoOnline)} onChange={(scrapeNfoOnline) => updateSettings({ scrapeNfoOnline })} ariaLabel={tr('settings.scrape.nfoOnlineLabel')} />}
        />
      )}
      <SettingRow
        icon="type"
        label={tr('settings.scrape.showTitleLabel')}
        description={tr('settings.scrape.showTitleDesc')}
        control={<Switch checked={settings.showScrapedTitle !== false} onChange={(showScrapedTitle) => updateSettings({ showScrapedTitle })} ariaLabel={tr('settings.scrape.showTitleLabel')} />}
      />
      <ScrapeProgressRow onIdle={refresh} />
      <div className="setting-sub px-4 pt-1 pb-3">
        <div className="t-xs mb-2" style={{ color: 'var(--ink-3)' }}>
          {tr('settings.scrape.sourcesHint')}
        </div>
        <div className="space-y-1">
          {ordered.map((p) => {
            const on = enabled.includes(p.id);
            const idx = enabled.indexOf(p.id);
            return (
              <div key={p.id} className="provider-row" data-off={!on || undefined}>
                <span className="provider-num t-num">{on ? idx + 1 : ''}</span>
                <span className="min-w-0 flex-1">
                  <span className="t-base block truncate font-medium">{p.name}</span>
                  <span className="t-xs block truncate" style={{ color: 'var(--ink-3)' }}>
                    {p.desc}
                  </span>
                </span>
                {p.needsKey && !p.ready && (
                  <span className="lang-tag shrink-0" data-warn="true">
                    {tr('settings.scrape.needsKey')}
                  </span>
                )}
                <IconButton glyph="arrow-up" label={tr('settings.scrape.moveForward')} size="xs" disabled={!on || idx <= 0} onClick={() => moveUp(p.id)} />
                <Switch checked={on} onChange={(v) => toggle(p.id, v)} ariaLabel={tr('settings.scrape.useSourceAria', { name: p.name })} />
              </div>
            );
          })}
        </div>
      </div>
      <SettingRow
        icon="languages"
        label={tr('settings.scrape.langLabel')}
        description={tr('settings.scrape.langDesc')}
        control={
          <Select
            ariaLabel={tr('settings.scrape.langLabel')}
            width={200}
            value={settings.scrapeLanguage || 'zh-CN'}
            onChange={(scrapeLanguage) => updateSettings({ scrapeLanguage })}
            options={[
              { value: 'zh-CN', label: '简体中文' },
              { value: 'zh-TW', label: '繁體中文（台灣）' },
              { value: 'zh-HK', label: '繁體中文（香港）' },
              { value: 'en-US', label: 'English' },
              { value: 'ja-JP', label: '日本語' },
              { value: 'ko-KR', label: '한국어' },
            ]}
          />
        }
      />
      <SettingRow
        icon="globe"
        label={tr('settings.scrape.regionLabel')}
        description={tr('settings.scrape.regionDesc')}
        control={
          <Select
            ariaLabel={tr('settings.scrape.regionLabel')}
            width={200}
            value={settings.scrapeRegion || 'any'}
            onChange={(v) => updateSettings({ scrapeRegion: v === 'any' ? '' : v })}
            options={[
              { value: 'any', label: tr('settings.scrape.regions.any') },
              { value: 'CN', label: tr('settings.scrape.regions.CN') },
              { value: 'HK', label: tr('settings.scrape.regions.HK') },
              { value: 'TW', label: tr('settings.scrape.regions.TW') },
              { value: 'US', label: tr('settings.scrape.regions.US') },
              { value: 'GB', label: tr('settings.scrape.regions.GB') },
              { value: 'JP', label: tr('settings.scrape.regions.JP') },
              { value: 'KR', label: tr('settings.scrape.regions.KR') },
            ]}
          />
        }
      />
      <SettingRow
        icon="password"
        label="TMDB API Key"
        meta={tr('common.optional')}
        words={KEY_WORDS}
        description={settings.tmdbKey ? tr('settings.scrape.tmdbSavedDesc') : tmdb?.builtinKey ? tr('settings.scrape.tmdbBuiltinDesc') : tr('settings.scrape.tmdbNeedDesc')}
        control={
          <div className="flex items-center gap-2">
            <div className="field w-[240px]" style={{ height: 32, borderRadius: 9999 }}>
              <input type={shown ? 'text' : 'password'} value={key} onChange={(e) => setKey(e.target.value)} placeholder={tr('settings.scrape.pasteKeyPlaceholder')} spellCheck={false} autoComplete="off" />
              <button type="button" aria-label={shown ? tr('common.hide') : tr('common.show')} onClick={() => setShown((v) => !v)} style={{ color: 'var(--ink-3)' }}>
                <Glyph name={shown ? 'eye-off' : 'eye'} size={14} />
              </button>
            </div>
            <Button size="sm" variant={dirty ? 'primary' : undefined} disabled={!dirty || testing} onClick={save}>
              {testing ? tr('settings.scrape.checkingKey') : tr('common.save')}
            </Button>
          </div>
        }
      />{' '}
      <SettingRow
        icon="sync"
        label={tr('settings.scrape.rescrapeLabel')}
        description={tr('settings.scrape.rescrapeDesc')}
        control={
          <div className="flex items-center gap-2">
            <Button
              size="sm"
              disabled={!isDesktop}
              onClick={() =>
                void desktopBridge
                  .metaClearMisses()
                  .then((n) => {
                    resetMetaMisses();
                    showToast(n ? tr('toast.missesCleared', { count: n }) : tr('toast.noMisses'));
                  })
                  .catch((e) => showToast(errorMessage(e)))
              }
            >
              {tr('settings.scrape.clearMissesBtn')}
            </Button>
            <Button
              size="sm"
              disabled={!isDesktop}
              onClick={() =>
                void desktopBridge
                  .metaRescrapeAll()
                  .then((n) => showToast(n ? tr('toast.rescrapeAllStarted', { count: n }) : tr('toast.noScrapedYet')))
                  .catch((e) => showToast(errorMessage(e)))
              }
            >
              {tr('settings.scrape.rescrapeAllBtn')}
            </Button>
          </div>
        }
      />
      <SettingRow
        icon="database"
        label={tr('settings.scrape.matchedDataLabel')}
        meta={info ? (info.files ? tr('settings.scrape.matchedDataMeta', { size: formatBytes(info.bytes), count: info.files }) : tr('common.empty')) : ''}
        last
        control={
          <Button
            size="sm"
            disabled={!info?.files}
            onClick={() =>
              void desktopBridge
                .metaClear()
                .then(() => {
                  resetMetaMisses(true);
                  forgetCovers();
                  refresh();
                  showToast(tr('toast.metaCacheCleared'));
                })
                .catch((e) => showToast(errorMessage(e)))
            }
          >
            {tr('settings.scrape.clearBtn')}
          </Button>
        }
      />
    </SettingGroup>
  );
};

/** A source error in words: "无法连接 Bangumi：连接超时" instead of Go's text. */
function friendlyScrapeError(e: string): string {
  const src = /(TMDB|Bangumi|TVmaze|iTunes|Apple TV)/i.exec(e)?.[1];
  const what = /deadline exceeded|timeout/i.test(e)
    ? t('settings.scrape.errTimeout')
    : /no such host|dial tcp|connection refused|unreachable|reset/i.test(e)
      ? t('settings.scrape.errConnect')
      : /429|too many/i.test(e)
        ? t('settings.scrape.errRateLimit')
        : /401|403|invalid api key/i.test(e)
          ? t('settings.scrape.errBadKey')
          : '';
  if (!what) return e;
  return src ? `${src} ${what}` : what;
}

/** 刮削进度: how far the queue got, the file being matched, and a stop button. */
const ScrapeProgressRow: React.FC<{ onIdle: () => void }> = ({ onIdle }) => {
  const tr = useT();
  const { isDesktop, showToast } = useApp();
  const st = useScrapeStatus();
  const wasRunning = useRef(false);
  React.useEffect(() => {
    if (wasRunning.current && !st.running) onIdle(); // the cache grew
    wasRunning.current = st.running;
  }, [st.running, onIdle]);
  if (!isDesktop) return null;
  const pct = st.total ? Math.min(100, Math.round((st.done / st.total) * 100)) : 0;
  const counts = [tr('settings.scrape.statMatched', { count: st.matched }), tr('settings.scrape.statUnmatched', { count: st.unmatched }), ...(st.failed ? [tr('settings.scrape.statFailed', { count: st.failed })] : [])].join(tr('common.commaSep'));
  const label = st.running ? tr('settings.scrape.progressRunning', { done: st.done, total: st.total }) : st.total ? tr('settings.scrape.progressDone', { total: st.total }) : tr('settings.scrape.progressIdle');
  const desc = st.running
    ? `${counts}${st.current ? tr('settings.scrape.progressMatching', { name: st.current }) : ''}`
    : st.total
      ? `${counts}${st.failed && st.lastError ? `；${friendlyScrapeError(st.lastError)}` : ''}`
      : tr('settings.scrape.progressIdleDesc');
  const retry = () =>
    void desktopBridge
      .metaRetryFailed()
      .then((n) => showToast(n ? tr('toast.retryingCount', { count: n }) : tr('toast.nothingToRetry')))
      .catch((e) => showToast(errorMessage(e)));
  const seg = (n: number) => (st.total ? `${(n / st.total) * 100}%` : '0%');
  const R = 14;
  const C = 2 * Math.PI * R;
  return (
    <div className="scrape-progress hairline-b px-4 py-3" data-running={st.running || undefined}>
      <div className="flex items-center gap-3">
        {/* A ring that fills as files finish; it turns while a batch runs. */}
        <span className="scrape-ring relative flex h-8 w-8 shrink-0 items-center justify-center">
          <svg width="32" height="32" viewBox="0 0 32 32" aria-hidden="true">
            <circle cx="16" cy="16" r={R} fill="none" stroke="var(--ctl-base)" strokeWidth="3" />
            <circle
              cx="16"
              cy="16"
              r={R}
              fill="none"
              stroke={st.failed && !st.running ? 'var(--warn, #d97706)' : 'var(--accent)'}
              strokeWidth="3"
              strokeLinecap="round"
              strokeDasharray={`${(C * (st.total ? pct : 0)) / 100} ${C}`}
              transform="rotate(-90 16 16)"
              style={{ transition: 'stroke-dasharray var(--dur-3) var(--ease-out)' }}
            />
            {st.running && (
              <circle className="scrape-ring-spin" cx="16" cy="16" r={R} fill="none" stroke="var(--accent)" strokeOpacity="0.35" strokeWidth="3" strokeLinecap="round" strokeDasharray={`${C * 0.18} ${C}`} />
            )}
          </svg>
          <span className="absolute inset-0 flex items-center justify-center" style={{ color: 'var(--ink-2)' }}>
            {st.running ? (
              <span className="t-num text-[9px] font-semibold">{pct}</span>
            ) : st.total ? (
              <Glyph name={st.failed ? 'dash' : 'check'} size={12} strokeWidth={2.4} />
            ) : (
              <Icon name="activity" size={13} still />
            )}
          </span>
        </span>
        <div className="min-w-0 flex-1">
          <div className="t-base t-num font-medium">{label}</div>
          <div className="t-xs mt-0.5 truncate" style={{ color: 'var(--ink-3)' }} title={desc}>
            {st.running && st.current ? (
              <>
                {counts}{tr('settings.scrape.matchingSuffix')}
                <span key={st.current} className="scrape-current">{tr('settings.scrape.matchingCurrent', { name: st.current })}</span>
              </>
            ) : (
              desc
            )}
          </div>
          {(st.running || st.total > 0) && (
            // Matched, not matched and failed, in proportion; a light sweeps
            // over it while the batch runs.
            <div className="scrape-bar mt-2.5" role="progressbar" aria-valuenow={pct} aria-valuemin={0} aria-valuemax={100}>
              <span style={{ width: seg(st.matched), background: 'var(--accent)' }} />
              <span style={{ width: seg(st.unmatched), background: 'var(--ink-4)' }} />
              <span style={{ width: seg(st.failed), background: 'var(--err, #e5484d)' }} />
            </div>
          )}
        </div>
        {st.running && (
          <Button
            size="sm"
            onClick={() =>
              void desktopBridge
                .metaScrapeStop()
                .then(() => showToast(tr('toast.scrapeStopped')))
                .catch((e) => showToast(errorMessage(e)))
            }
          >
            {tr('common.stop')}
          </Button>
        )}
        {!st.running && (st.retryable ?? 0) > 0 && (
          <Button size="sm" icon="rotate-cw" onClick={retry}>
            {tr('settings.scrape.retryCount', { count: st.retryable ?? 0 })}
          </Button>
        )}
      </div>
    </div>
  );
};

/**
 * 截图: whether the camera shows in the player's toolbar (Ctrl+S works
 * either way), and where a screenshot goes: the clipboard, a file chosen
 * each time, or straight into a folder; the saving modes copy it too.
 */
const ScreenshotSettings: React.FC = () => {
  const tr = useT();
  const { isDesktop, settings, updateSettings } = useApp();
  const [defDir, setDefDir] = useState('');
  React.useEffect(() => {
    if (isDesktop) void desktopBridge.playerScreenshotDir().then(setDefDir).catch(() => {});
    else setDefDir(isMacOS() ? tr('settings.screenshot.mockDirMac') : tr('settings.screenshot.mockDir'));
  }, [isDesktop, tr]);
  const mode = settings.screenshotMode || 'clipboard';
  const saving = mode !== 'clipboard';
  const dir = settings.screenshotFolder || defDir;
  return (
    <SettingGroup title={tr('settings.screenshot.groupTitle')}>
      <SettingRow
        icon="camera"
        label={tr('settings.screenshot.showBtnLabel')}
        description={tr('settings.screenshot.showBtnDesc', { key: isMacOS() ? '⌘S' : 'Ctrl+S' })}
        control={<Switch checked={settings.screenshotButton} onChange={(screenshotButton) => updateSettings({ screenshotButton })} ariaLabel={tr('settings.screenshot.showBtnLabel')} />}
      />
      <SettingRow
        icon="copy"
        label={tr('settings.screenshot.modeLabel')}
        last={!saving}
        control={
          <Select<typeof mode>
            ariaLabel={tr('settings.screenshot.modeLabel')}
            width={220}
            value={mode}
            onChange={(screenshotMode) => updateSettings({ screenshotMode })}
            options={[
              { value: 'clipboard', label: tr('settings.screenshot.modeClipboard') },
              { value: 'saveas', label: tr('settings.screenshot.modeSaveAs'), hint: tr('settings.screenshot.modeSaveAsHint') },
              { value: 'folder', label: tr('settings.screenshot.modeFolder') },
            ]}
          />
        }
      />
      {saving && (
        <>
          <SettingRow
            icon="folder"
            label={mode === 'folder' ? tr('settings.screenshot.saveToLabel') : tr('settings.screenshot.defaultLocLabel')}
            description={dir}
            control={
              <div className="flex items-center gap-2">
                {settings.screenshotFolder && (
                  <Button size="sm" onClick={() => updateSettings({ screenshotFolder: '' })}>
                    {tr('common.restoreDefault')}
                  </Button>
                )}
                <Button
                  size="sm"
                  onClick={async () => {
                    const d = isDesktop ? await desktopBridge.pickFolder(tr('settings.screenshot.pickShotFolder')).catch(() => '') : isMacOS() ? tr('settings.screenshot.mockPickDirMac') : tr('settings.screenshot.mockPickDir');
                    if (d) updateSettings({ screenshotFolder: d });
                  }}
                >
                  {tr('settings.screenshot.choose')}
                </Button>
              </div>
            }
          />
          <SettingRow
            icon="copy"
            label={tr('settings.screenshot.alsoCopyLabel')}
            last
            control={<Switch checked={settings.screenshotCopy} onChange={(screenshotCopy) => updateSettings({ screenshotCopy })} ariaLabel={tr('settings.screenshot.alsoCopyLabel')} />}
          />
        </>
      )}
    </SettingGroup>
  );
};

/** 下载: where downloads go, how many at once, a speed limit, pausing while
 * something plays online, and deleting what was watched. */
const DownloadSettings: React.FC = () => {
  const tr = useT();
  const { isDesktop, settings, updateSettings, showToast } = useApp();
  const dl = useDownloads();
  const dir = settings.downloadDir || dl.dir;
  return (
    <SettingGroup title={tr('downloads.settings.group')}>
      <SettingRow
        icon="folder"
        label={tr('downloads.settings.dirLabel')}
        description={dir || undefined}
        mono
        control={
          <div className="flex items-center gap-2">
            {settings.downloadDir && (
              <Button size="sm" onClick={() => updateSettings({ downloadDir: '' })}>
                {tr('common.restoreDefault')}
              </Button>
            )}
            <Button
              size="sm"
              onClick={async () => {
                const d = isDesktop ? await appApi.pickFolder(tr('downloads.settings.pickTitle')).catch(() => '') : '';
                if (d) updateSettings({ downloadDir: d });
              }}
            >
              {tr('downloads.settings.change')}
            </Button>
            <Button size="sm" onClick={() => void downloadsApi.openDir().catch((e) => showToast(errorMessage(e)))}>
              {tr('common.open')}
            </Button>
          </div>
        }
      />
      <SettingRow
        icon="layers"
        label={tr('downloads.settings.concurrencyLabel')}
        control={
          <Select
            ariaLabel={tr('downloads.settings.concurrencyLabel')}
            width={160}
            value={String(settings.downloadConcurrency || 2)}
            options={[1, 2, 3].map((n) => ({ value: String(n), label: tr('downloads.settings.concurrencyN', { count: n }) }))}
            onChange={(v) => updateSettings({ downloadConcurrency: Number(v) })}
          />
        }
      />
      <SettingRow
        icon="gauge"
        label={tr('downloads.settings.limitLabel')}
        control={
          <Select
            ariaLabel={tr('downloads.settings.limitLabel')}
            width={160}
            value={String(settings.downloadLimitMBps || 0)}
            options={[0, 2, 5, 10, 20].map((n) => ({ value: String(n), label: n ? tr('downloads.settings.limitN', { n }) : tr('downloads.settings.limitNone') }))}
            onChange={(v) => updateSettings({ downloadLimitMBps: Number(v) })}
          />
        }
      />
      <SettingRow
        icon="pause"
        label={tr('downloads.settings.pauseWhilePlayingLabel')}
        description={tr('downloads.settings.pauseWhilePlayingDesc')}
        control={<Switch checked={!settings.downloadKeepWhilePlaying} onChange={(on) => updateSettings({ downloadKeepWhilePlaying: !on })} ariaLabel={tr('downloads.settings.pauseWhilePlayingLabel')} />}
      />
      <SettingRow
        icon="trash"
        label={tr('downloads.settings.deleteWatchedLabel')}
        last
        control={<Switch checked={settings.downloadDeleteWatched} onChange={(downloadDeleteWatched) => updateSettings({ downloadDeleteWatched })} ariaLabel={tr('downloads.settings.deleteWatchedLabel')} />}
      />
    </SettingGroup>
  );
};

/** How much room the frame thumbnails take, with a way to clear them. */
const FrameCacheRow: React.FC = () => {
  const tr = useT();
  const { isDesktop, showToast } = useApp();
  const [info, setInfo] = useState<{ bytes: number; files: number } | null>(null);
  const refresh = () => {
    if (isDesktop) void desktopBridge.frameThumbCacheInfo().then(setInfo).catch(() => {});
    else setInfo({ bytes: 18_400_000, files: 412 });
  };
  React.useEffect(refresh, [isDesktop]);
  return (
    <SettingRow
      icon="database"
      label={tr('settings.library.thumbCacheLabel')}
      meta={info ? (info.files ? tr('settings.library.thumbCacheMeta', { size: formatBytes(info.bytes), count: info.files }) : tr('common.empty')) : ''}
      description={tr('settings.library.thumbCacheDesc')}
      last
      control={
        <Button
          size="sm"
          disabled={!info?.files}
          onClick={() => {
            if (isDesktop) void desktopBridge.clearFrameThumbs().then(refresh).then(() => showToast(tr('toast.thumbCacheCleared')));
            else setInfo({ bytes: 0, files: 0 });
          }}
        >
          {tr('settings.scrape.clearBtn')}
        </Button>
      }
    />
  );
};

/* ---------- 扩展插件 ---------- */

const BDJ_ID = 'ext-bdj-menu';
const ENHANCE_ID = 'ext-enhance';
const SUBTRANS_ID = 'ext-subtitle-translate';
const NV_INTERP_ID = 'ext-nvidia-interp';
/** The download of NVIDIA's own files for it. */
const NV_VFX_ID = 'nvidia-vfx';

/** The catalogue (what can be downloaded, and updates): read anew when the page opens, then again (cached) when the list changes. */
function useExtCatalog(extensions: ExtensionItem[]): ExtensionCatalog | null {
  const [cat, setCat] = useState<ExtensionCatalog | null>(null);
  const fresh = useRef(true);
  const key = extensions.map((e) => `${e.id}:${e.installed ? 1 : 0}:${e.version}`).join('|');
  React.useEffect(() => {
    if (!desktopBridge.isDesktop()) return;
    let live = true;
    const refresh = fresh.current;
    fresh.current = false;
    void desktopBridge
      .extensionCatalog(refresh)
      .then((c) => live && setCat(c))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, [key]);
  return cat;
}

/** The BD-J runtime's state, for its row and its dialog. */
function useBdjStatus() {
  const tr = useT();
  const { isDesktop, settings, extensions } = useApp();
  const [bdj, setBdj] = useState<BDJStatus | null>(null);
  const installed = Boolean(extensions.find((e) => e.id === BDJ_ID)?.installed);
  React.useEffect(() => {
    if (!isDesktop) return;
    let alive = true;
    void desktopBridge
      .bdjRuntimeStatus()
      .then((s) => alive && setBdj(s))
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [isDesktop, settings.javaHomePath, installed]);

  const desc = !isDesktop
    ? tr('settings.lab.bdj.webDesc')
    : !installed
      ? tr('settings.lab.bdj.notInstalledDesc')
      : !bdj
        ? tr('settings.lab.bdj.checkingDesc')
        : bdj.ready
          ? [
              bdj.javaSource === 'builtin'
                ? tr('settings.lab.bdj.builtinJava', { ver: bdj.javaVersion || '17' })
                : bdj.javaSource === 'custom'
                  ? tr('settings.lab.bdj.customJava', { ver: bdj.javaVersion || '' }).trim()
                  : tr('settings.lab.bdj.systemJava', { ver: bdj.javaVersion || '' }).trim(),
              'libbluray-j2se 1.5.1',
              bdj.runtimeSizeMb ? tr('settings.lab.bdj.approxMb', { mb: bdj.runtimeSizeMb }) : '',
            ]
              .filter(Boolean)
              .join(tr('common.commaSep'))
          : !bdj.jarReady
            ? tr('settings.lab.bdj.missingJar')
            : tr('settings.lab.bdj.missingJava');
  const ok = installed && Boolean(bdj?.ready);
  const label = !isDesktop ? tr('common.builtin') : !installed ? tr('common.notReady') : !bdj ? tr('common.checking') : bdj.ready ? tr('common.ready') : tr('common.notReady');
  return { ok, label, desc };
}

type BdjState = ReturnType<typeof useBdjStatus>;

/** One column of a row's buttons: a fixed width, so every row's buttons line up. */
const Slot: React.FC<{ w: number; children?: React.ReactNode }> = ({ w, children }) => (
  <div className="flex shrink-0 items-center justify-end" style={{ width: w }}>
    {children}
  </div>
);

/** A download's progress: a thin bar with what it is doing under it (the bar of 关于). */
const ExtProgressBar: React.FC<{ prog: ExtensionProgress }> = ({ prog }) => (
  <div className="w-[120px]" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={prog.total > 0 ? Math.round((prog.bytes / prog.total) * 100) : undefined}>
    <div className="scrape-progress" data-running>
      <div className="scrape-bar">
        <span style={{ width: `${prog.total > 0 ? Math.min(100, (prog.bytes / prog.total) * 100) : 0}%`, background: 'var(--accent)' }} />
      </div>
    </div>
    <div className="t-xs t-num mt-1 truncate text-right" style={{ color: 'var(--ink-3)' }}>
      {extProgressLabel(prog)}
    </div>
  </div>
);

/** 下载 (or 更新), which becomes the download's progress bar. */
const DownloadButton: React.FC<{ prog?: ExtensionProgress; onClick: () => void; label?: string; variant?: 'primary' | 'secondary'; disabled?: boolean; tip?: string }> = ({ prog, onClick, label, variant, disabled, tip }) => {
  const tr = useT();
  return prog ? (
    <ExtProgressBar prog={prog} />
  ) : (
    <Button size="sm" icon="download" variant={variant} disabled={disabled} tip={tip} onClick={onClick}>
      {label ?? tr('common.download')}
    </Button>
  );
};

/** The icon of an extension: its own, else its category's. */
const EXT_ICON: Record<string, IconName> = { [BDJ_ID]: 'disc', [ENHANCE_ID]: 'wand', 'ext-hdr-falsecolor': 'gauge', [SUBTRANS_ID]: 'languages', [NV_INTERP_ID]: 'film', 'ext-cloud-drives': 'cloud' };
const extIcon = (e: ExtensionItem): IconName => EXT_ICON[e.id] ?? CATEGORY_ICON[e.category] ?? 'sparkles';

/** The round icon of an extension (rows and dialogs). */
const ExtChip: React.FC<{ ext: ExtensionItem; size?: number }> = ({ ext, size = 36 }) => (
  <span className="flex shrink-0 items-center justify-center rounded-full" style={{ width: size, height: size, background: 'var(--accent-soft)', color: 'var(--accent-ink)' }} data-kubai-trigger>
    <Icon name={extIcon(ext)} size={size > 36 ? 20 : 17} />
  </span>
);

/** A dialog of an extension's options. */
const ExtSheet: React.FC<{ open: boolean; onClose: () => void; ext?: ExtensionItem; subtitle: string; children: React.ReactNode }> = ({ open, onClose, ext, subtitle, children }) => {
  const tr = useT();
  return (
    <Sheet
      open={open}
      onClose={onClose}
      width={600}
      title={ext ? extLabel(ext.id, ext.name) : undefined}
      subtitle={subtitle}
      leading={ext && <ExtChip ext={ext} size={40} />}
      footer={
        <>
          <span className="flex-1" />
          <Button variant="primary" onClick={onClose}>
            {tr('common.done')}
          </Button>
        </>
      }
    >
      <div className="hairline overflow-hidden rounded-[14px]">{children}</div>
    </Sheet>
  );
};

/** 蓝光菜单: the runtime, the disc menu options and 卸载. */
const BdjSheet: React.FC<{ open: boolean; onClose: () => void; ext?: ExtensionItem; status: BdjState }> = ({ open, onClose, ext, status }) => {
  const tr = useT();
  const { isDesktop, settings, updateSettings, uninstallExtension } = useApp();
  return (
    <ExtSheet open={open} onClose={onClose} ext={ext} subtitle={tr('settings.lab.bdj.sheetSubtitle')}>
      <SettingRow icon="disc" label={tr('settings.lab.bdj.runtimeLabel')} description={status.desc} control={<Badge tone={status.ok ? 'ok' : 'warn'}>{status.label}</Badge>} />
      <SettingRow
        icon="film"
        label={tr('settings.lab.bdj.defaultMenuLabel')}
        description={tr('settings.lab.bdj.defaultMenuDesc')}
        control={<Switch checked={Boolean(settings.blurayMenuEnabled)} onChange={(blurayMenuEnabled) => updateSettings({ blurayMenuEnabled })} ariaLabel={tr('settings.lab.bdj.defaultMenuLabel')} />}
      />
      <SettingRow
        icon="sparkles"
        label={tr('settings.lab.bdj.handoffLabel')}
        description={tr('settings.lab.bdj.handoffDesc', { key: isMacOS() ? '⌘M' : 'Ctrl M' })}
        control={<Switch checked={!settings.discMenuKeep} onChange={(on) => updateSettings({ discMenuKeep: !on })} ariaLabel={tr('settings.lab.bdj.handoffLabel')} />}
      />
      <SettingRow
        icon="folder"
        label={tr('settings.lab.bdj.javaHomeLabel')}
        description={tr('settings.lab.bdj.javaHomeDesc')}
        last={!(ext?.kind === 'download' && ext.installed)}
        control={
          <div className="flex items-center gap-2">
            <TextField mono containerClassName="w-[220px]" value={settings.javaHomePath} onChange={(e) => updateSettings({ javaHomePath: e.target.value })} placeholder={tr('settings.lab.bdj.javaHomePlaceholder')} />
            {isDesktop && (
              <IconButton
                icon="folder-open"
                label={tr('common.browse')}
                onClick={async () => {
                  const dir = await desktopBridge.pickFolder(tr('settings.lab.bdj.pickJavaHome')).catch(() => '');
                  if (dir) updateSettings({ javaHomePath: dir });
                }}
              />
            )}
          </div>
        }
      />
      {ext?.kind === 'download' && ext.installed && (
        <SettingRow
          icon="trash"
          label={tr('settings.lab.bdj.uninstallLabel')}
          description={tr('settings.lab.bdj.uninstallDesc')}
          last
          control={
            <Button
              size="sm"
              variant="danger"
              onClick={() => {
                onClose();
                uninstallExtension(BDJ_ID);
              }}
            >
              {tr('common.uninstall')}
            </Button>
          }
        />
      )}
    </ExtSheet>
  );
};

const SUBTRANS_PROTOCOLS = [
  { value: 'openai', label: 'OpenAI Chat Completions', base: 'https://api.openai.com/v1' },
  { value: 'openai-responses', label: 'OpenAI Responses', base: 'https://api.openai.com/v1' },
  { value: 'anthropic', label: 'Anthropic Messages', base: 'https://api.anthropic.com/v1' },
  { value: 'gemini', label: 'Google Gemini', base: 'https://generativelanguage.googleapis.com/v1beta' },
];

/** What people call an API key, whichever word the row uses. */
const KEY_WORDS = '密钥 秘钥 API Key Token';

/** 在线字幕: the keys of the sources that need one. */
const OnlineSubKeys: React.FC = () => {
  const tr = useT();
  const { settings, updateSettings } = useApp();
  const [shown, setShown] = useState<string | null>(null);
  const row = (key: 'assrtKey' | 'openSubKey', label: string, page: string, last = false) => (
    <SettingRow
      icon="password"
      label={label}
      last={last}
      words={KEY_WORDS}
      description={
        <button type="button" className="underline-offset-2 hover:underline" onClick={() => void desktopBridge.openExternal(page).catch(() => {})}>
          {tr('onlineSubs.getKey')}
        </button>
      }
      control={
        <TextField
          mono
          containerClassName="w-[280px]"
          aria-label={label}
          type={shown === key ? 'text' : 'password'}
          value={settings[key] ?? ''}
          onChange={(e) => updateSettings({ [key]: e.target.value.trim() })}
          trailing={
            <button type="button" aria-label={shown === key ? tr('common.hide') : tr('common.show')} onClick={() => setShown((v) => (v === key ? null : key))} style={{ color: 'var(--ink-3)' }}>
              <Glyph name={shown === key ? 'eye-off' : 'eye'} size={14} />
            </button>
          }
        />
      }
    />
  );
  return (
    <SettingGroup title={tr('onlineSubs.title')}>
      {row('assrtKey', tr('onlineSubs.assrtKey'), 'https://assrt.net/usercp.php')}
      {row('openSubKey', tr('onlineSubs.openSubKey'), 'https://www.opensubtitles.com/consumers', true)}
    </SettingGroup>
  );
};

/** 字幕翻译: who translates, into what, and 卸载. */
const SubTransSheet: React.FC<{ open: boolean; onClose: () => void; ext?: ExtensionItem }> = ({ open, onClose, ext }) => {
  const tr = useT();
  const { isDesktop, settings, updateSettings, uninstallExtension } = useApp();
  const langs = useSubTransLangs();
  const ai = settings.subTransEngine === 'ai';
  const protocol = SUBTRANS_PROTOCOLS.find((p) => p.value === settings.subTransProtocol) ?? SUBTRANS_PROTOCOLS[0];
  const [shown, setShown] = useState(false);
  const [test, setTest] = useState<{ busy: boolean; text: string }>({ busy: false, text: '' });
  // The fields are kept as typed; a test uses what they say now.
  const field = (key: 'subTransBaseUrl' | 'subTransModel' | 'subTransKey', placeholder: string, label: string, secret = false) => (
    <TextField
      mono
      containerClassName="w-[280px]"
      aria-label={label}
      type={secret && !shown ? 'password' : 'text'}
      value={settings[key] ?? ''}
      placeholder={placeholder}
      onChange={(e) => {
        updateSettings({ [key]: e.target.value });
        setTest({ busy: false, text: '' });
      }}
      trailing={
        secret ? (
          <button type="button" aria-label={shown ? tr('common.hide') : tr('common.show')} onClick={() => setShown((v) => !v)} style={{ color: 'var(--ink-3)' }}>
            <Glyph name={shown ? 'eye-off' : 'eye'} size={14} />
          </button>
        ) : undefined
      }
    />
  );
  const runTest = () => {
    setTest({ busy: true, text: '' });
    desktopBridge
      .subTransTest(settings)
      .then((text) => setTest({ busy: false, text }))
      .catch((e) => setTest({ busy: false, text: errorMessage(e) }));
  };
  return (
    <ExtSheet open={open} onClose={onClose} ext={ext} subtitle={tr('subTrans.sheetSubtitle')}>
      <SettingRow
        icon="languages"
        label={tr('subTrans.engine')}
        control={
          <Segmented<'microsoft' | 'ai'>
            size="sm"
            value={ai ? 'ai' : 'microsoft'}
            onChange={(v) => {
              updateSettings({ subTransEngine: v === 'ai' ? 'ai' : '' });
              setTest({ busy: false, text: '' });
            }}
            options={[
              { value: 'microsoft', label: tr('subTrans.microsoft') },
              { value: 'ai', label: tr('subTrans.custom') },
            ]}
          />
        }
      />
      {ai && (
        <>
          <SettingRow
            icon="sliders"
            label={tr('subTrans.protocol')}
            control={<Select ariaLabel={tr('subTrans.protocol')} width={280} value={protocol.value} onChange={(subTransProtocol) => updateSettings({ subTransProtocol })} options={SUBTRANS_PROTOCOLS.map(({ value, label }) => ({ value, label }))} />}
          />
          <SettingRow icon="globe" label={tr('subTrans.baseUrl')} control={field('subTransBaseUrl', protocol.base, tr('subTrans.baseUrl'))} />
          <SettingRow icon="sparkles" label={tr('subTrans.model')} control={field('subTransModel', '', tr('subTrans.model'))} />
          <SettingRow icon="password" label="API Key" control={field('subTransKey', '', 'API Key', true)} />
        </>
      )}
      <SettingRow icon="type" label={tr('subTrans.target')} control={<Select ariaLabel={tr('subTrans.target')} width={200} value={settings.subTransLang || 'zh-CN'} onChange={(subTransLang) => updateSettings({ subTransLang })} options={langs} />} />
      <SettingRow icon="layers" label={tr('subTrans.both')} control={<Switch checked={Boolean(settings.subTransBoth)} onChange={(subTransBoth) => updateSettings({ subTransBoth })} ariaLabel={tr('subTrans.both')} />} />
      <SettingRow
        icon="gauge"
        label={tr('subTrans.test')}
        description={test.text || undefined}
        last={!ext?.installed}
        control={
          <Button size="sm" disabled={!isDesktop || test.busy || !ext?.installed} onClick={runTest}>
            {test.busy ? tr('common.checking') : tr('subTrans.testBtn')}
          </Button>
        }
      />
      {ext?.installed && (
        <SettingRow
          icon="trash"
          label={tr('subTrans.uninstall')}
          last
          control={
            <Button
              size="sm"
              variant="danger"
              onClick={() => {
                onClose();
                uninstallExtension(SUBTRANS_ID);
              }}
            >
              {tr('common.uninstall')}
            </Button>
          }
        />
      )}
    </ExtSheet>
  );
};

const NO_FEATURES: EnhanceFeatures = { anime4k: true, anime4kInstalled: false, sdrToHdr: true, hdrToSdr: true, interp: true, rtx: true };

/** 画面增强: one row per part, and 卸载. */
const EnhanceSheet: React.FC<{ open: boolean; onClose: () => void; ext?: ExtensionItem; noRtx: boolean }> = ({ open, onClose, ext, noRtx }) => {
  const tr = useT();
  const { uninstallExtension, setEnhanceFeature } = useApp();
  const f = ext?.enhance ?? NO_FEATURES;
  const toggle = (key: EnhanceFeatureKey, label: string) => (
    <Slot w={40}>
      <Switch checked={f[key]} onChange={(on) => setEnhanceFeature(key, on)} ariaLabel={label} />
    </Slot>
  );
  return (
    <ExtSheet open={open} onClose={onClose} ext={ext} subtitle={ext?.enabled === false ? tr('settings.lab.enhance.disabledSub') : tr('settings.lab.enhance.enabledSub')}>
      <SettingRow icon="sparkles" label={tr('settings.lab.ext.anime4kName')} description={tr('settings.lab.enhance.a4kInstalledDesc')} control={toggle('anime4k', tr('settings.lab.ext.anime4kName'))} />
      <SettingRow icon="film" label={tr('player.enhance.groupInterp')} description={tr('settings.lab.enhance.interpDesc')} control={toggle('interp', tr('player.enhance.groupInterp'))} />
      <SettingRow icon="sun" label={tr('settings.lab.ext.sdr2hdrName')} description={tr('settings.lab.enhance.sdr2hdrDesc')} control={toggle('sdrToHdr', tr('settings.lab.ext.sdr2hdrName'))} />
      <SettingRow icon="sliders" label={tr('settings.lab.ext.hdr2sdrName')} description={tr('settings.lab.enhance.hdr2sdrDesc')} last={isMacOS() && !ext?.installed} control={toggle('hdrToSdr', tr('settings.lab.ext.hdr2sdrName'))} />
      {!isMacOS() && (
        <SettingRow
          icon="gauge"
          label={tr('settings.lab.ext.rtxName')}
          description={noRtx ? tr('player.enhance.needRtx') : tr('settings.lab.enhance.rtxDesc')}
          last={!ext?.installed}
          control={toggle('rtx', tr('settings.lab.ext.rtxName'))}
        />
      )}
      {ext?.installed && (
        <SettingRow
          icon="trash"
          label={tr('settings.lab.enhance.uninstallLabel')}
          description={tr('settings.lab.enhance.uninstallDesc')}
          last
          control={
            <Button
              size="sm"
              variant="danger"
              onClick={() => {
                onClose();
                uninstallExtension(ENHANCE_ID);
              }}
            >
              {tr('common.uninstall')}
            </Button>
          }
        />
      )}
    </ExtSheet>
  );
};

/** What NVIDIA AI 插帧 still needs, for its row and its dialog. */
function useNvidiaInterp() {
  const { isDesktop, extensions, extProgress } = useApp();
  const [st, setSt] = useState<NvidiaInterpStatus | null>(null);
  const installed = Boolean(extensions.find((e) => e.id === NV_INTERP_ID)?.installed);
  const prog = extProgress[NV_VFX_ID];
  const busy = Boolean(prog);
  React.useEffect(() => {
    if (!isDesktop || !installed) return;
    let alive = true;
    void desktopBridge
      .nvidiaInterpStatus()
      .then((s) => alive && setSt(s))
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, [isDesktop, installed, busy]);
  return { st, prog };
}

/** NVIDIA AI 插帧: the card, NVIDIA's files (its licence first) and 卸载. */
const NvidiaInterpSheet: React.FC<{ open: boolean; onClose: () => void; ext?: ExtensionItem; status: ReturnType<typeof useNvidiaInterp> }> = ({ open, onClose, ext, status: { st, prog } }) => {
  const tr = useT();
  const { uninstallExtension, showToast } = useApp();
  const [accepted, setAccepted] = useState(false);
  const link = (label: string, url?: string) => (
    <button type="button" className="underline-offset-2 hover:underline" onClick={() => url && void desktopBridge.openExternal(url).catch(() => {})}>
      {label}
    </button>
  );
  return (
    <ExtSheet open={open} onClose={onClose} ext={ext} subtitle={tr('settings.lab.ext.nvidiaInterpDesc')}>
      <SettingRow
        icon="gauge"
        label={tr('settings.lab.nvidiaInterp.gpu')}
        description={st?.supported ? tr('settings.lab.nvidiaInterp.gpuOk', { driver: st.driver ?? '' }) : tr('settings.lab.nvidiaInterp.gpuBad')}
        control={st && <Badge tone={st.supported ? 'ok' : 'warn'}>{tr(st.supported ? 'common.ready' : 'common.notReady')}</Badge>}
      />
      {st && !st.libraries && (
        <SettingRow
          icon="info"
          label={tr('settings.lab.nvidiaInterp.accept')}
          description={
            <>
              {link(tr('settings.lab.nvidiaInterp.license'), st.licenseUrl)}
              {tr('common.commaSep')}
              {link(tr('settings.lab.nvidiaInterp.terms'), st.termsUrl)}
            </>
          }
          control={<Switch checked={accepted} onChange={setAccepted} ariaLabel={tr('settings.lab.nvidiaInterp.accept')} />}
        />
      )}
      <SettingRow
        icon="download"
        label={tr('settings.lab.nvidiaInterp.files')}
        description={tr('settings.lab.nvidiaInterp.filesDesc', { size: formatBytes(st?.size ?? 0) })}
        control={
          st?.libraries ? (
            <Badge tone="ok">{tr('common.ready')}</Badge>
          ) : (
            <div className="flex items-center gap-2">
              <DownloadButton
                prog={prog}
                variant="primary"
                disabled={!accepted || !st?.supported}
                onClick={() => void desktopBridge.nvidiaVfxInstall(accepted).catch((e) => showToast(errorMessage(e)))}
              />
              {prog && <IconButton icon="x" size="sm" label={tr('common.cancel')} onClick={() => void desktopBridge.nvidiaVfxCancel().catch(() => {})} />}
            </div>
          )
        }
      />
      <SettingRow
        icon="trash"
        label={tr('common.uninstall')}
        description={tr('settings.lab.nvidiaInterp.uninstallDesc')}
        last
        control={
          <Button
            size="sm"
            variant="danger"
            onClick={() => {
              onClose();
              uninstallExtension(NV_INTERP_ID);
            }}
          >
            {tr('common.uninstall')}
          </Button>
        }
      />
    </ExtSheet>
  );
};

/** One extension's row: icon, name, one line under it, its controls on the right. */
const ExtRow: React.FC<{ ext: ExtensionItem; last: boolean; sub: React.ReactNode; children: React.ReactNode }> = ({ ext, last, sub, children }) => {
  const extName = extLabel(ext.id, ext.name);
  return (
    <div className={`flex min-h-[60px] items-center gap-3 px-4 py-3 ${last ? '' : 'hairline-b'}`} data-setting={extName} data-setting-desc={extDescLabel(ext.id) || undefined} data-setting-icon={extIcon(ext)}>
      <ExtChip ext={ext} />
      <div className="min-w-0 flex-1">
        <div className="t-base truncate font-medium">{extName}</div>
        <div className="t-xs truncate" style={{ color: 'var(--ink-3)' }}>
          {sub}
        </div>
      </div>
      <div className="flex shrink-0 items-center gap-2">{children}</div>
    </div>
  );
};

/** The extension list: 未安装 (download) and 已安装 (switches, settings, updates). */
const ExtensionList: React.FC<{ list: ExtensionItem[] }> = ({ list }) => {
  const tr = useT();
  const { extensions, extProgress, installExtension, uninstallExtension, toggleExtension } = useApp();
  const bdj = useBdjStatus();
  const nvidia = useNvidiaInterp();
  const cat = useExtCatalog(extensions);
  // Whether an NVIDIA RTX card renders (画面增强's RTX part says when not).
  const [noRtx, setNoRtx] = useState(false);
  React.useEffect(() => {
    if (!desktopBridge.isDesktop()) return;
    let live = true;
    void desktopBridge
      .enhanceCaps()
      .then((c) => live && setNoRtx(!c.nvidiaVsr))
      .catch(() => {});
    return () => {
      live = false;
    };
  }, []);
  const [dialog, setDialog] = useState<string | null>(null);

  const offer = (id: string) => cat?.items.find((i) => i.id === id);
  const hasSheet = (e: ExtensionItem) => e.id === BDJ_ID || e.id === ENHANCE_ID || e.id === SUBTRANS_ID || e.id === NV_INTERP_ID;
  // Every extension can be switched off without removing it.
  const hasSwitch = (e: ExtensionItem) => e.kind === 'download';
  const available = list.filter((e) => e.kind === 'download' && !e.installed);
  const installed = list.filter((e) => !(e.kind === 'download' && !e.installed));
  const sizeOf = (e: ExtensionItem) => {
    const o = offer(e.id);
    return o ? formatBytes(o.size) : extSizeLabel(e.size);
  };
  // A column shows when a row of the group needs it.
  const cols = {
    gear: installed.some((e) => hasSheet(e) || e.kind === 'download'),
    sw: installed.some(hasSwitch),
  };
  const catalogNote = cat?.state === 'none' ? tr('settings.lab.catalogNone') : cat?.state === 'unavailable' ? tr('settings.lab.catalogUnavailable') : '';

  return (
    <>
      {list.length === 0 && (
        <div className="card t-sm px-4 py-6 text-center" style={{ color: 'var(--ink-3)' }}>
          {tr('settings.lab.emptyCategory')}
        </div>
      )}
      {available.length > 0 && (
        <SettingGroup title={tr('settings.lab.groupAvailable')}>
          {available.map((ext, idx) => {
            const o = offer(ext.id);
            const platformUnavailable = Boolean(o?.platformUnavailable);
            const blocked = Boolean(o && !o.compatible && !platformUnavailable);
            return (
              <ExtRow
                key={ext.id}
                ext={ext}
                last={idx === available.length - 1}
                sub={platformUnavailable ? tr('settings.lab.platformUnavailable') : blocked ? tr('settings.lab.needApp', { version: vLabel(o!.minApp) }) : extDescLabel(ext.id) || extTagLabel(ext.tag)}
              >
                {!platformUnavailable && (
                  <span className="t-xs t-num whitespace-nowrap" style={{ color: 'var(--ink-3)' }}>
                    {sizeOf(ext)}
                  </span>
                )}
                <Slot w={120}>
                  {platformUnavailable ? (
                    <Badge tone="neutral">{tr('settings.lab.platformUnavailableBadge')}</Badge>
                  ) : (
                    <DownloadButton prog={extProgress[ext.id]} disabled={blocked} onClick={() => installExtension(ext.id)} />
                  )}
                </Slot>
              </ExtRow>
            );
          })}
        </SettingGroup>
      )}
      {available.length > 0 && catalogNote && (
        <div className="t-xs -mt-4 px-1" style={{ color: 'var(--ink-3)' }}>
          {catalogNote}
        </div>
      )}
      {installed.length > 0 && (
        <SettingGroup title={tr('settings.lab.groupInstalled')}>
          {installed.map((ext, idx) => {
            const extName = extLabel(ext.id, ext.name);
            const o = offer(ext.id);
            // An outdated copy (HDR 分析 of another ABI) isn't used: its update is offered even without a newer version, disabled while the catalogue has none that fits.
            const newer = ext.kind === 'download' && (o?.newer || ext.outdated);
            const stuck = Boolean(ext.outdated && !(o?.compatible && o.newer));
            const builtin = ext.kind !== 'download';
            const prog = extProgress[ext.id];
            const sub =
              ext.id === BDJ_ID ? (
                <span style={bdj.ok ? undefined : { color: 'var(--warn)' }}>{bdj.ok ? extDescLabel(ext.id) : bdj.label}</span>
              ) : ext.id === NV_INTERP_ID && nvidia.st && !(nvidia.st.supported && nvidia.st.libraries) ? (
                <span style={{ color: 'var(--warn)' }}>{tr(nvidia.st.supported ? 'settings.lab.nvidiaInterp.filesMissing' : 'settings.lab.nvidiaInterp.gpuBad')}</span>
              ) : ext.outdated ? (
                <span style={{ color: 'var(--warn)' }}>{tr('settings.lab.outdated')}</span>
              ) : (
                extDescLabel(ext.id) || extTagLabel(ext.tag)
              );
            return (
              <ExtRow key={ext.id} ext={ext} last={idx === installed.length - 1} sub={sub}>
                {(newer || prog) && (
                  <DownloadButton
                    prog={prog}
                    variant="primary"
                    label={tr('settings.lab.update')}
                    disabled={stuck}
                    tip={stuck ? tr('settings.lab.incompatible') : o ? tr('settings.lab.updateTitle', { version: vLabel(o.version) }) : undefined}
                    onClick={() => installExtension(ext.id)}
                  />
                )}
                <Slot w={56}>
                  <span className="t-xs t-num whitespace-nowrap" style={{ color: 'var(--ink-3)' }}>
                    {builtin ? tr('common.builtin') : `v${ext.version}`}
                  </span>
                </Slot>
                {cols.gear && (
                  <Slot w={28}>
                    {hasSheet(ext) ? (
                      <IconButton icon="settings" label={tr('common.settings')} size="sm" onClick={() => setDialog(ext.id)} />
                    ) : (
                      ext.kind === 'download' && <IconButton icon="trash" label={tr('common.uninstall')} size="sm" tone="danger" onClick={() => uninstallExtension(ext.id)} />
                    )}
                  </Slot>
                )}
                {cols.sw && <Slot w={32}>{hasSwitch(ext) && <Switch size="sm" checked={ext.enabled} onChange={() => toggleExtension(ext.id)} ariaLabel={tr('settings.lab.toggleExtAria', { name: extName })} />}</Slot>}
              </ExtRow>
            );
          })}
        </SettingGroup>
      )}
      <BdjSheet open={dialog === BDJ_ID} onClose={() => setDialog(null)} ext={extensions.find((e) => e.id === BDJ_ID)} status={bdj} />
      <SubTransSheet open={dialog === SUBTRANS_ID} onClose={() => setDialog(null)} ext={extensions.find((e) => e.id === SUBTRANS_ID)} />
      <EnhanceSheet open={dialog === ENHANCE_ID} onClose={() => setDialog(null)} ext={extensions.find((e) => e.id === ENHANCE_ID)} noRtx={noRtx} />
      <NvidiaInterpSheet open={dialog === NV_INTERP_ID} onClose={() => setDialog(null)} ext={extensions.find((e) => e.id === NV_INTERP_ID)} status={nvidia} />
    </>
  );
};

/* ---------- 恢复默认 ---------- */

/** The three resets, all in 常规: the player's, the rest of the app's,
 * everything. */
type ResetScope = Extract<SettingsResetScope, 'player' | 'app' | 'all'>;

/** Each scope's row: its name (for the dialog), what it covers, and its icon. */
const RESET_ROWS: Record<ResetScope, { nameKey: MessageKey; labelKey: MessageKey; descKey: MessageKey; descKeyMac?: MessageKey; icon: IconName }> = {
  player: { nameKey: 'settings.reset.playerName', labelKey: 'settings.reset.playerLabel', descKey: 'settings.reset.playerDesc', icon: 'play' },
  app: { nameKey: 'settings.reset.appName', labelKey: 'settings.reset.appLabel', descKey: 'settings.reset.appDesc', descKeyMac: 'settings.reset.appDescMac', icon: 'appearance' },
  all: { nameKey: 'settings.reset.allLabel', labelKey: 'settings.reset.allLabel', descKey: 'settings.reset.allDesc', icon: 'settings' },
};

/** What 恢复全部 covers, page by page, for its dialog. */
const ALL_PARTS: MessageKey[] = ['settings.sections.appearance', 'settings.sections.general', 'settings.sections.playback', 'settings.reset.subtitleLabel', 'settings.reset.hdrLabel', 'settings.sections.fonts', 'settings.sections.library', 'settings.reset.labDesc'];

/**
 * 恢复默认: a page's settings (and on 播放 the subtitle style and HDR
 * mapping, on 常规 everything) back to the defaults, after a dialog that
 * says what changes and what is kept (internal/store/reset.go).
 */
const ResetGroup: React.FC<{ scopes: ResetScope[]; onDone: () => void }> = ({ scopes, onDone }) => {
  const tr = useT();
  const { resetSettings, showToast } = useApp();
  const [ask, setAsk] = useState<ResetScope | null>(null);
  const [busy, setBusy] = useState(false);
  const shown = useRef<ResetScope>('all');
  if (ask) shown.current = ask;
  const row = RESET_ROWS[shown.current];
  const run = async () => {
    if (!ask) return;
    setBusy(true);
    try {
      await resetSettings(ask);
      if (ask === 'app' || ask === 'all') resetMetaMisses();
      // t, not tr: the reset may have just changed the language.
      showToast(ask === 'all' ? t('settings.reset.doneAll') : t('settings.reset.done', { name: t(RESET_ROWS[ask].nameKey) }));
      setAsk(null);
      onDone();
    } catch (e) {
      showToast(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <>
      <SettingGroup title={tr('settings.reset.group')}>
        {scopes.map((s, i) => (
          <SettingRow
            key={s}
            icon={RESET_ROWS[s].icon}
            label={tr(RESET_ROWS[s].labelKey)}
            description={tr(isMacOS() && RESET_ROWS[s].descKeyMac ? RESET_ROWS[s].descKeyMac! : RESET_ROWS[s].descKey)}
            last={i === scopes.length - 1}
            control={
              <Button size="sm" variant={s === 'all' ? 'danger' : undefined} onClick={() => setAsk(s)}>
                {s === 'all' ? tr('settings.reset.allBtn') : tr('common.restoreDefault')}
              </Button>
            }
          />
        ))}
      </SettingGroup>
      <Sheet
        open={ask !== null}
        onClose={() => !busy && setAsk(null)}
        width={480}
        title={shown.current === 'all' ? tr('settings.reset.confirmAllTitle') : tr('settings.reset.confirmTitle', { name: tr(row.nameKey) })}
        footer={
          <>
            <span className="flex-1" />
            <Button onClick={() => setAsk(null)} disabled={busy}>
              {tr('common.cancel')}
            </Button>
            <Button variant={shown.current === 'all' ? 'danger' : 'primary'} loading={busy} disabled={busy} onClick={() => void run()}>
              {shown.current === 'all' ? tr('settings.reset.allBtn') : tr('common.restoreDefault')}
            </Button>
          </>
        }
      >
        <div className="space-y-4">
          <div>
            <div className="t-xs mb-1 font-semibold" style={{ color: 'var(--ink-3)' }}>
              {tr('settings.reset.resets')}
            </div>
            <div className="t-base" style={{ color: 'var(--ink-1)' }}>
              {shown.current === 'all' ? ALL_PARTS.map((k) => tr(k)).join(tr('common.listSep')) : tr(isMacOS() && row.descKeyMac ? row.descKeyMac : row.descKey)}
            </div>
          </div>
          <div>
            <div className="t-xs mb-1 font-semibold" style={{ color: 'var(--ink-3)' }}>
              {tr('settings.reset.keeps')}
            </div>
            <div className="t-base" style={{ color: 'var(--ink-2)' }}>
              {tr(isMacOS() ? 'settings.reset.keepListMac' : 'settings.reset.keepList')}
            </div>
          </div>
        </div>
      </Sheet>
    </>
  );
};

const FallbackFontSelect: React.FC<{ value: string; onChange: (v: string) => void }> = ({ value, onChange }) => {
  const tr = useT();
  const locale = useLocale();
  const { isDesktop, fontFolders } = useApp();
  const mac = isMacOS();
  const [macFonts, setMacFonts] = useState<{ family: string; label: string }[]>([]);
  React.useEffect(() => {
    if (!mac) return;
    if (isDesktop) {
      void desktopBridge.subtitleFonts().then(setMacFonts).catch(() => setMacFonts([]));
    } else {
      setMacFonts([
        { family: 'PingFang SC', label: locale === 'en-US' ? 'PingFang SC' : '苹方-简' },
        { family: 'Hiragino Sans GB', label: locale === 'en-US' ? 'Hiragino Sans GB' : '冬青黑体简体中文' },
        { family: 'STHeiti', label: locale === 'en-US' ? 'STHeiti' : '华文黑体' },
        { family: 'Songti SC', label: locale === 'en-US' ? 'Songti SC' : '宋体-简' },
      ]);
    }
  }, [mac, isDesktop, locale, fontFolders]);

  const options = useMemo(() => {
    if (!mac) {
      const list = ['思源黑体 CN Medium', '方正准圆_GBK', 'Microsoft YaHei'].map((v) => ({ value: v, label: v }));
      if (value && !list.some((o) => o.value === value)) list.push({ value, label: value });
      return list;
    }
    const base =
      macFonts.length > 0
        ? macFonts.map((f) => ({ value: f.family, label: f.label, font: f.family }))
        : [
            { value: 'PingFang SC', label: locale === 'en-US' ? 'PingFang SC' : '苹方-简', font: 'PingFang SC' },
            { value: 'Hiragino Sans GB', label: locale === 'en-US' ? 'Hiragino Sans GB' : '冬青黑体简体中文', font: 'Hiragino Sans GB' },
            { value: 'STHeiti', label: locale === 'en-US' ? 'STHeiti' : '华文黑体', font: 'STHeiti' },
            { value: 'Songti SC', label: locale === 'en-US' ? 'Songti SC' : '宋体-简', font: 'Songti SC' },
          ];
    if (value && !base.some((o) => o.value === value)) return [...base, { value, label: value, font: value }];
    return base;
  }, [mac, macFonts, locale, value]);

  return <Select ariaLabel={tr('settings.fonts.fallbackLabel')} value={value} onChange={onChange} options={options} />;
};

export const SettingsView: React.FC = () => {
  const tr = useT();
  const app = useApp();
  const {
    isDesktop,
    settings,
    updateSettings,
    fontFolders,
    addFontFolder,
    pickAndAddFontFolder,
    toggleFontFolder,
    rescanFontFolder,
    removeFontFolder,
    availableFontFamilies,
    extensions,
    showToast,
  } = app;

  const [section, setSection] = useState<Section>(() => {
    const urlSec = new URLSearchParams(window.location.search).get('section') as Section | null;
    const s = (takeSettingsSection() as Section | null) || urlSec;
    return s && SECTIONS.some((x) => x.id === s) ? s : 'appearance';
  });
  // The account sheet opened from elsewhere (the sidebar's 添加账户) shows 账号.
  React.useEffect(() => {
    if (app.accountSheet) setSection('account');
  }, [app.accountSheet]);
  const [newFontPath, setNewFontPath] = useState('');
  const [extCategory, setExtCategory] = useState<'all' | ExtensionCategory>('all');
  const railRef = useRef<HTMLDivElement | null>(null);
  const bodyRef = useRef<HTMLDivElement | null>(null);
  const harvestRef = useRef<HTMLDivElement | null>(null);
  const findRef = useRef<HTMLInputElement | null>(null);
  // 设置搜索: the query (preview: ?find=), whether a result was opened (its
  // page shows, the text stays until Esc), and the keyboard's choice.
  const [query, setQuery] = useState(() => (isDesktop ? '' : (new URLSearchParams(window.location.search).get('find') ?? '')));
  const [picked, setPicked] = useState(false);
  const [findFocus, setFindFocus] = useState(false);
  const [sel, setSel] = useState(0);
  const [jumpSeq, setJumpSeq] = useState(0);
  const pendingJump = useRef<FindEntry | null>(null);
  // Bumped by 恢复默认: the page remounts, so fields holding a copy of a setting read it again.
  const [resetSeq, setResetSeq] = useState(0);
  const searching = query.trim() !== '' && !picked;
  // A section asked for (the account menu, the search) while this page is open.
  React.useEffect(
    () =>
      onSettingsSection((s) => {
        if (!SECTIONS.some((x) => x.id === s)) return;
        setQuery('');
        setPicked(false);
        setSection(s as Section);
      }),
    [],
  );
  const indexing = findFocus || query.trim() !== '';
  const findSections = useMemo<FindSection[]>(() => SECTIONS.map((s) => ({ id: s.id, label: tr(s.labelKey), icon: s.icon })), [tr]);
  const cjkV = useCjkVersion(indexing);
  const entries = useHarvest(harvestRef, indexing, findSections, [settings, extensions, fontFolders, extCategory, resetSeq, cjkV, findSections]);
  // Folded again once the Chinese tables arrive (繁 -> 简).
  const q = useMemo(() => settingsQuery(query), [query, cjkV]);
  const groups = useMemo(() => (searching ? findSettings(entries, q, findSections) : []), [searching, entries, q, findSections]);
  const flat = useMemo(() => groups.flatMap((g) => g.hits), [groups]);
  const matched = useMemo(() => new Set(groups.map((g) => g.section.id)), [groups]);
  const active = useGlideActive(railRef, searching ? null : section);
  const hover = useGlideHover(railRef);

  React.useLayoutEffect(() => {
    const scroller = document.querySelector<HTMLElement>('[data-main-scroll]');
    if (scroller && scroller.scrollTop > 0) scroller.scrollTop = 0;
  }, [section, searching]);

  React.useEffect(() => setSel(0), [query]);

  // Ctrl F (instead of the library search) or / puts the cursor in the field.
  React.useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const typing = Boolean((e.target as HTMLElement | null)?.closest?.('input, textarea, select, [contenteditable="true"]'));
      const ctrlF = (e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === 'f';
      const slash = e.key === '/' && !typing && !e.ctrlKey && !e.metaKey && !e.altKey;
      if ((!ctrlF && !slash) || document.querySelector('[role="dialog"]')) return;
      e.preventDefault();
      e.stopImmediatePropagation();
      findRef.current?.focus();
      findRef.current?.select();
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  }, []);

  /** Opens a result: its page, then (once rendered) the row scrolled into view with a glow. */
  const pick = (e: FindEntry) => {
    pendingJump.current = e.kind === 'section' ? null : e;
    setPicked(true);
    findRef.current?.blur();
    setSection(e.section as Section);
    setJumpSeq((n) => n + 1);
  };
  React.useEffect(() => {
    const e = pendingJump.current;
    const el = bodyRef.current;
    if (!e || !el || searching) return;
    pendingJump.current = null;
    requestAnimationFrame(() => jumpToSetting(el, e, settings.motion !== 'reduced'));
  }, [jumpSeq, section, searching, settings.motion]);

  const onFindKey = (e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.nativeEvent.isComposing) return;
    if (e.key === 'Escape') {
      e.preventDefault();
      e.stopPropagation();
      if (query) {
        setQuery('');
        setPicked(false);
      } else findRef.current?.blur();
    } else if (e.key === 'ArrowDown' && searching) {
      e.preventDefault();
      setSel((s) => Math.min(s + 1, flat.length - 1));
    } else if (e.key === 'ArrowUp' && searching) {
      e.preventDefault();
      setSel((s) => Math.max(s - 1, 0));
    } else if (e.key === 'Enter' && searching && flat[sel]) {
      e.preventDefault();
      pick(flat[sel]);
    }
  };

  const filteredExtensions = useMemo(() => extensions.filter((e) => (extCategory === 'all' || e.category === extCategory) && !(isMacOS() && e.id === NV_INTERP_ID)), [extensions, extCategory]);
  const onReset = () => setResetSeq((n) => n + 1);

  // One section's page: the one shown, and the hidden copies the search reads.
  const body = (section: Section) => (
      <div key={`${section}:${resetSeq}`} className="anim-dir-forward min-w-0 max-w-[760px] flex-1 space-y-6">
        {section === 'appearance' && (
          <>
            <SettingGroup title={tr('settings.appearance.groupTheme')}>
              <SettingRow
                icon="sun"
                label={tr('settings.appearance.modeLabel')}
                description={tr(isMacOS() ? 'settings.appearance.modeDescMac' : 'settings.appearance.modeDesc')}
                control={
                  <Segmented<ThemePreference>
                    value={settings.theme}
                    onChange={(theme) => updateSettings({ theme })}
                    options={[
                      { value: 'light', label: tr('settings.appearance.light') },
                      { value: 'dark', label: tr('settings.appearance.dark') },
                      { value: 'system', label: tr('settings.appearance.system') },
                    ]}
                  />
                }
                last
              />
            </SettingGroup>
            <SettingGroup title={tr('settings.appearance.groupAccent')}>
              <div className="space-y-3 p-4">
                <div className="t-xs" style={{ color: 'var(--ink-3)' }}>
                  {tr('settings.appearance.accentDesc')}
                </div>
                <AccentPicker />
              </div>
            </SettingGroup>
            <SettingGroup title={tr('settings.appearance.groupConsistency')}>
              <SettingRow
                icon="window-frame"
                label={tr('settings.appearance.materialLabel')}
                description={
                  settings.windowMaterial === 'system'
                    ? tr(isMacOS() ? 'settings.appearance.materialSystemDescMac' : 'settings.appearance.materialSystemDesc')
                    : tr(isMacOS() ? 'settings.appearance.materialSolidDescMac' : 'settings.appearance.materialSolidDesc')
                }
                control={
                  <Segmented<'solid' | 'system'>
                    value={settings.windowMaterial}
                    onChange={(windowMaterial) => {
                      updateSettings({ windowMaterial });
                      if (isDesktop) showToast(tr('toast.restartToApply'));
                    }}
                    options={[
                      { value: 'solid', label: tr('settings.appearance.materialSolid') },
                      { value: 'system', label: tr('settings.appearance.materialSystem') },
                    ]}
                  />
                }
              />
              <SettingRow
                icon="activity"
                label={tr('settings.appearance.motionLabel')}
                control={
                  <Segmented<'full' | 'reduced'>
                    value={settings.motion}
                    onChange={(motion) => updateSettings({ motion })}
                    options={[
                      { value: 'full', label: tr('settings.appearance.motionFull') },
                      { value: 'reduced', label: tr('settings.appearance.motionReduced') },
                    ]}
                  />
                }
              />
              <SettingRow
                icon="layers"
                label={tr('settings.appearance.blurOffLabel')}
                description={tr('settings.appearance.blurOffDesc')}
                control={<Switch checked={Boolean(settings.blurOff)} onChange={(blurOff) => updateSettings({ blurOff })} ariaLabel={tr('settings.appearance.blurOffLabel')} />}
                last
              />
            </SettingGroup>
          </>
        )}

        {section === 'general' && (
          <>
            <SettingGroup title={tr('settings.general.groupCommon')}>
              <SettingRow
                icon="languages"
                label={tr('settings.general.languageLabel')}
                control={
                  <Segmented<Locale>
                    value={settings.language}
                    onChange={(language) => updateSettings({ language })}
                    options={[...LOCALE_OPTIONS]}
                  />
                }
              />
              <SettingRow
                icon="home"
                label={tr('settings.general.homeStyleLabel')}
                description={settings.homeStyle === 'welcome' ? tr('settings.general.homeWelcomeDesc') : settings.homeStyle === 'media' ? tr('settings.general.homeMediaDesc') : tr('settings.general.homeLibraryDesc')}
                control={
                  <Segmented<HomeStyle>
                    value={settings.homeStyle}
                    onChange={(homeStyle) => updateSettings({ homeStyle })}
                    options={[
                      { value: 'welcome', label: tr('home.styles.welcome') },
                      { value: 'library', label: tr('home.styles.library') },
                      { value: 'media', label: tr('home.styles.media') },
                    ]}
                  />
                }
              />
              <SettingRow
                icon="minimize"
                label={tr(isMacOS() ? 'settings.general.closeToTrayLabelMac' : 'settings.general.closeToTrayLabel')}
                description={tr(isMacOS() ? 'settings.general.closeToTrayDescMac' : 'settings.general.closeToTrayDesc')}
                control={<Switch checked={settings.closeToTray} onChange={(closeToTray) => updateSettings({ closeToTray })} ariaLabel={tr(isMacOS() ? 'settings.general.closeToTrayLabelMac' : 'settings.general.closeToTrayLabel')} />}
              />
              {!isMacOS() && (
                <SettingRow icon="link" label={tr('settings.general.fileAssocLabel')} description={tr('settings.general.fileAssocDesc')} control={<Switch checked={settings.fileAssociation} onChange={(fileAssociation) => updateSettings({ fileAssociation })} ariaLabel={tr('settings.general.fileAssocLabel')} />} />
              )}
              <SettingRow
                icon="app-window"
                label={tr('settings.general.standaloneLabel')}
                description={tr('settings.general.standaloneDesc')}
                last
                control={<Switch checked={settings.standaloneOnOpen} onChange={(standaloneOnOpen) => updateSettings({ standaloneOnOpen })} ariaLabel={tr('settings.general.standaloneAria')} />}
              />
            </SettingGroup>
            <DownloadSettings />
            <ResetGroup scopes={['player', 'app', 'all']} onDone={onReset} />
          </>
        )}

        {section === 'playback' && (
          <>
            <SettingGroup title={tr('settings.playback.groupLang')}>
              <SettingRow
                icon="audio-lines"
                label={tr('settings.playback.prefAudioLabel')}
                description={tr('settings.playback.prefAudioDesc')}
                last
                control={<LangOrder label={tr('settings.playback.prefAudioLabel')} allowOrig value={settings.audioLangs} onChange={(audioLangs) => updateSettings({ audioLangs })} />}
              />
            </SettingGroup>
            <SettingGroup title={tr('settings.playback.groupSeek')}>
              <SettingRow
                icon="fast-forward"
                label={tr('settings.playback.seekForwardLabel')}
                description={tr('settings.playback.seekForwardDesc')}
                control={
                  <Select ariaLabel={tr('settings.playback.seekForwardLabel')} width={200} value={String(settings.seekForwardSec)} options={buildSeekOptions(tr)} onChange={(v) => updateSettings({ seekForwardSec: Number(v), keyframeSeek: false })} />
                }
              />
              <SettingRow
                icon="rewind"
                label={tr('settings.playback.seekBackLabel')}
                description={tr('settings.playback.seekBackDesc')}
                last
                control={
                  <Select ariaLabel={tr('settings.playback.seekBackLabel')} width={200} value={String(settings.seekBackSec)} options={buildSeekOptions(tr)} onChange={(v) => updateSettings({ seekBackSec: Number(v), keyframeSeek: false })} />
                }
              />
            </SettingGroup>
            <SkipSettings />
            <SettingGroup title={tr('settings.playback.groupDecode')}>
              <SettingRow
                icon="gauge"
                label={tr('settings.playback.hwdecLabel')}
                control={
                  isMacOS() ? (
                    <Select<typeof settings.hwdecMode>
                      ariaLabel={tr('settings.playback.hwdecLabel')}
                      value={
                        settings.hwdecMode === 'software'
                          ? 'software'
                          : settings.hwdecMode === 'auto' || settings.hwdecMode === 'auto-copy' || settings.hwdecMode === 'd3d11va-copy'
                            ? 'auto'
                            : 'videotoolbox'
                      }
                      onChange={(hwdecMode) => updateSettings({ hwdecMode })}
                      options={[
                        { value: 'videotoolbox', label: 'VideoToolbox', hint: tr('settings.playback.hwdecRec') },
                        { value: 'auto', label: tr('settings.playback.hwdecAuto'), hint: tr('settings.playback.hwdecAutoHint') },
                        { value: 'software', label: tr('settings.playback.hwdecOff'), hint: tr('settings.playback.hwdecCompat') },
                      ]}
                    />
                  ) : (
                    <Select<typeof settings.hwdecMode>
                      ariaLabel={tr('settings.playback.hwdecLabel')}
                      mono
                      value={settings.hwdecMode}
                      onChange={(hwdecMode) => updateSettings({ hwdecMode })}
                      options={[
                        { value: 'd3d11va', label: 'd3d11va', hint: tr('settings.playback.hwdecRec') },
                        { value: 'd3d11va-copy', label: 'd3d11va-copy', hint: tr('settings.playback.hwdecOldGpu') },
                        { value: 'auto-copy', label: 'auto-copy' },
                        { value: 'software', label: 'software', hint: tr('settings.playback.hwdecCompat') },
                      ]}
                    />
                  )
                }
              />
              <SettingRow icon="history" label={tr('settings.playback.rememberProgressLabel')} description={tr('settings.playback.rememberProgressDesc')} control={<Switch checked={settings.rememberProgress} onChange={(rememberProgress) => updateSettings({ rememberProgress })} ariaLabel={tr('settings.playback.rememberProgressLabel')} />} />
              <SettingRow
                icon="sun"
                label={tr('settings.playback.hdrSplashLabel')}
                description={tr('settings.playback.hdrSplashDesc')}
                control={<Switch checked={!settings.hideHdrSplash} onChange={(on) => updateSettings({ hideHdrSplash: !on })} ariaLabel={tr('settings.playback.hdrSplashLabel')} />}
              />
              <SettingRow
                icon="ticket"
                label={tr('ticket.settingLabel')}
                description={tr('ticket.settingDesc')}
                control={<Switch checked={!settings.ticketPromptOff} onChange={(on) => updateSettings({ ticketPromptOff: !on })} ariaLabel={tr('ticket.settingLabel')} />}
              />
              <SettingRow
                icon="app-window"
                label={tr('settings.playback.multiInstanceLabel')}
                description={tr('settings.playback.multiInstanceDesc')}
                control={<Switch checked={Boolean(settings.multiInstance)} onChange={(multiInstance) => updateSettings({ multiInstance })} ariaLabel={tr('settings.playback.multiInstanceLabel')} />}
              />
              <SettingRow
                icon="square"
                label={tr('settings.playback.endActionLabel')}
                description={settings.endAction === 'close' ? tr('settings.playback.endCloseDesc') : settings.endAction === 'loop' ? tr('settings.playback.endLoopDesc') : tr('settings.playback.endPauseDesc')}
                control={
                  <Segmented<EndAction>
                    value={settings.endAction || 'pause'}
                    onChange={(endAction) => updateSettings({ endAction })}
                    options={[
                      { value: 'pause', label: tr('settings.playback.endPause') },
                      { value: 'loop', label: tr('settings.playback.endLoop') },
                      { value: 'close', label: tr('settings.playback.endClose') },
                    ]}
                  />
                }
              />
              <SettingRow
                icon="fullscreen"
                label={tr('settings.playback.hideChromeLabel')}
                description={hideChromeDesc(tr, settings.fullscreenHideChrome ?? '3')}
                control={
                  <Select<FullscreenHide>
                    ariaLabel={tr('settings.playback.hideChromeLabel')}
                    width={200}
                    value={settings.fullscreenHideChrome ?? '3'}
                    onChange={(fullscreenHideChrome) => updateSettings({ fullscreenHideChrome })}
                    options={[
                      { value: 'never', label: tr('settings.playback.hideChromeNever') },
                      { value: '1', label: tr('settings.playback.hideChromeSec', { sec: 1 }) },
                      { value: '2', label: tr('settings.playback.hideChromeSec', { sec: 2 }) },
                      { value: '3', label: tr('settings.playback.hideChromeSec', { sec: 3 }), hint: tr('settings.playback.hideChromeDefault') },
                      { value: '5', label: tr('settings.playback.hideChromeSec', { sec: 5 }) },
                      { value: 'edge', label: tr('settings.playback.hideChromeEdge') },
                    ]}
                  />
                }
              />
              <SettingRow
                icon="film"
                label={tr('settings.playback.scrubPreviewLabel')}
                description={tr('settings.playback.scrubPreviewDesc')}
                last
                control={
                  <Segmented<typeof settings.scrubPreview>
                    value={settings.scrubPreview}
                    onChange={(scrubPreview) => updateSettings({ scrubPreview })}
                    options={[
                      { value: 'auto', label: tr('settings.playback.localOnly') },
                      { value: 'on', label: tr('common.all') },
                      { value: 'off', label: tr('common.off') },
                    ]}
                  />
                }
              />
            </SettingGroup>
            <ScreenshotSettings />
          </>
        )}

        {section === 'shortcuts' &&
          buildShortcuts(tr).map((g) => (
            <SettingGroup key={g.group} title={g.group}>
              <div className="p-1.5">
                {g.rows.map(([keys, what]) => (
                  <div key={keys.join() + what} className="flex h-10 items-center justify-between gap-4 rounded-[10px] px-3" data-setting={what} data-setting-desc={keys.join('  ')} data-setting-icon="text-cursor">
                    <span className="t-base">{what}</span>
                    <span className="flex shrink-0 items-center gap-1.5">
                      {keys.map((k) => (
                        <kbd key={k} className="kbd-key">
                          {k}
                        </kbd>
                      ))}
                    </span>
                  </div>
                ))}
              </div>
            </SettingGroup>
          ))}

        {section === 'about' && <AboutSection />}

        {section === 'fonts' && (
          <>
            <SettingGroup title={tr('settings.fonts.groupLoad')}>
              <SettingRow
                icon="subtitles"
                label={tr('settings.playback.prefSubLabel')}
                control={<LangOrder label={tr('settings.playback.prefSubLabel')} value={settings.subLangs} onChange={(subLangs) => updateSettings({ subLangs })} />}
              />
              <SettingRow icon="folder-open" label={tr('settings.playback.autoExternalSubLabel')} last control={<Switch checked={settings.autoLoadExternalSub} onChange={(autoLoadExternalSub) => updateSettings({ autoLoadExternalSub })} ariaLabel={tr('settings.playback.autoExternalSubAria')} />} />
            </SettingGroup>
            <OnlineSubKeys />
            <SettingGroup title={tr('settings.fonts.groupFolders')} action={<Badge tone="accent">{tr('settings.fonts.activeFamilies', { count: availableFontFamilies.size })}</Badge>}>
              <form
                onSubmit={(e) => {
                  e.preventDefault();
                  if (newFontPath.trim()) {
                    void addFontFolder(newFontPath);
                    setNewFontPath('');
                  }
                }}
                className="hairline-b flex items-center gap-2 p-3"
              >
                <TextField containerClassName="flex-1" mono value={newFontPath} onChange={(e) => setNewFontPath(e.target.value)} placeholder={tr(isMacOS() ? 'settings.fonts.folderPlaceholderMac' : 'settings.fonts.folderPlaceholder')} />
                {isDesktop && (
                  <Button icon="folder-open" onClick={() => void pickAndAddFontFolder()}>
                    {tr('settings.fonts.choose')}
                  </Button>
                )}
                <Button type="submit" variant="primary" glyph="plus">
                  {tr('common.add')}
                </Button>
              </form>
              {fontFolders.length === 0 ? (
                <div className="t-xs px-4 py-6 text-center" style={{ color: 'var(--ink-3)' }}>
                  {tr('settings.fonts.empty')}
                </div>
              ) : (
                fontFolders.map((ff, idx) => (
                  <div key={ff.id} className={`flex items-center gap-3 px-4 py-3 ${idx < fontFolders.length - 1 ? 'hairline-b' : ''}`}>
                    <div className="min-w-0 flex-1 space-y-1.5">
                      <div className="flex items-center gap-2">
                        <span className="t-base t-mono truncate font-medium">{ff.path}</span>
                        <Badge tone={ff.status === 'indexed' ? 'ok' : 'warn'}>{ff.status === 'indexed' ? tr('settings.fonts.fontCount', { count: ff.fontCount }) : tr('settings.fonts.indexing')}</Badge>
                      </div>
                      <div className="flex flex-wrap gap-1">
                        {ff.families.slice(0, 10).map((fam) => (
                          <span key={fam} className="t-xs rounded-full px-2 py-[1px]" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
                            {fam}
                          </span>
                        ))}
                        {ff.families.length > 10 && (
                          <span className="t-xs" style={{ color: 'var(--ink-3)' }}>
                            +{ff.families.length - 10}
                          </span>
                        )}
                      </div>
                    </div>
                    <Switch size="sm" checked={ff.enabled} onChange={() => toggleFontFolder(ff.id)} ariaLabel={tr('common.enable')} />
                    <IconButton icon="rotate-cw" label={tr('settings.fonts.reindex')} size="sm" onClick={() => void rescanFontFolder(ff.id)} />
                    <IconButton icon="trash" label={tr('common.remove')} size="sm" tone="danger" onClick={() => removeFontFolder(ff.id)} />
                  </div>
                ))
              )}
            </SettingGroup>
            <SettingGroup title={tr('settings.fonts.groupFallback')}>
              <SettingRow
                icon="type"
                label={tr('settings.fonts.fallbackLabel')}
                last
                control={
                  <FallbackFontSelect value={settings.fallbackFont} onChange={(fallbackFont) => updateSettings({ fallbackFont })} />
                }
              />
            </SettingGroup>
          </>
        )}

        {section === 'library' && (
          <>
            <SettingGroup title={tr('settings.library.groupCovers')}>
              <SettingRow
                icon="image"
                label={tr('settings.library.frameThumbsLabel')}
                description={tr('settings.library.frameThumbsDesc')}
                control={
                  <Segmented<typeof settings.frameThumbs>
                    value={settings.frameThumbs}
                    onChange={(frameThumbs) => updateSettings({ frameThumbs })}
                    options={[
                      { value: 'auto', label: tr('settings.playback.localOnly') },
                      { value: 'on', label: tr('common.all') },
                      { value: 'off', label: tr('common.off') },
                    ]}
                  />
                }
              />
              <FrameCacheRow />
            </SettingGroup>
            <ScrapeSettings />
            <SearchSettings />
            <SettingGroup title={tr('settings.library.groupNetwork')}>
              <SettingRow
                icon="download"
                label={tr('settings.library.cacheSizeLabel')}
                meta={`${settings.cacheSizeMb} MB`}
                control={<Slider ariaLabel={tr('settings.library.cacheSizeLabel')} min={128} max={2048} step={128} value={settings.cacheSizeMb} onChange={(cacheSizeMb) => updateSettings({ cacheSizeMb })} className="w-[160px]" />}
              />
              <SettingRow
                icon="gauge"
                label={tr('settings.library.smbPrefetchLabel')}
                meta={tr('settings.library.smbPrefetchMeta', { count: settings.prefetchThreads })}
                description={tr('settings.library.smbPrefetchDesc')}
                last
                control={<Slider ariaLabel={tr('settings.library.smbPrefetchAria')} min={2} max={16} step={2} value={settings.prefetchThreads} onChange={(prefetchThreads) => updateSettings({ prefetchThreads })} className="w-[160px]" />}
              />
            </SettingGroup>
          </>
        )}

        {section === 'lab' && (
          <>
            <div className="flex flex-wrap items-center justify-between gap-2">
              <Segmented<'all' | ExtensionCategory>
                value={extCategory}
                onChange={setExtCategory}
                options={[
                  { value: 'all', label: tr('common.all') },
                  { value: 'quality', label: tr('settings.lab.catQuality') },
                  { value: 'interact', label: tr('settings.lab.catInteract') },
                  { value: 'pro', label: tr('settings.lab.catPro') },
                  { value: 'font', label: tr('settings.lab.catFont') },
                ]}
              />
            </div>
            <ExtensionList list={filteredExtensions} />
            <SettingGroup title={tr('settings.lab.groupUpdates')}>
              <SettingRow
                icon="sync"
                label={tr('settings.lab.autoUpdateLabel')}
                description={tr('settings.lab.autoUpdateDesc')}
                last
                control={<Switch checked={!settings.extAutoUpdateOff} onChange={(on) => updateSettings({ extAutoUpdateOff: !on })} ariaLabel={tr('settings.lab.autoUpdateLabel')} />}
              />
            </SettingGroup>
          </>
        )}

        {section === 'agent' && <AgentSettings />}

        {section === 'account' && (
          <>
            <AccountSettings />
            <SettingGroup title={tr('settings.account.groupMigration')}>
              <SettingRow
                icon="copy"
                label={tr('settings.account.configFileLabel')}
                description={tr('settings.account.configFileDesc')}
                last
                control={
                  <div className="flex items-center gap-2">
                    <Button
                      size="sm"
                      icon="import"
                      onClick={() => {
                        if (isDesktop) void desktopBridge.importConfig().then(() => showToast(tr('toast.configImported'))).catch(() => {});
                        else showToast(tr('toast.imported'));
                      }}
                    >
                      {tr('settings.account.importBtn')}
                    </Button>
                    <Button
                      size="sm"
                      icon="export"
                      onClick={async () => {
                        if (!isDesktop) return showToast(tr('toast.exported'));
                        const out = await desktopBridge.exportConfig().catch(() => '');
                        if (out) showToast(tr('toast.exportedTo', { path: out }));
                      }}
                    >
                      {tr('settings.account.exportBtn')}
                    </Button>
                  </div>
                }
              />
            </SettingGroup>
          </>
        )}
      </div>
  );

  return (
    // Match the visible viewport inside .main-scroll (100vh - 16px frame - 58px header)
    // so short sections never shrink below the sticky rail and never add phantom scroll.
    <div className="mx-auto flex w-full max-w-[1180px] gap-8 px-6 pt-2 pb-16" style={{ minHeight: 'calc(100vh - 74px)' }}>
      {/* The section list stays put under the top bar while a section scrolls. */}
      <div ref={railRef} className="sticky top-[66px] z-[1] w-[188px] shrink-0 self-start" style={{ transform: 'translateZ(0)' }}>
        <div className="sf-field relative z-[1]">
          <TextField
            ref={findRef}
            value={query}
            onChange={(e) => {
              setQuery(e.target.value);
              setPicked(false);
            }}
            onFocus={() => {
              setFindFocus(true);
              setPicked(false);
            }}
            onBlur={() => setFindFocus(false)}
            onKeyDown={onFindKey}
            placeholder={tr('settings.find.placeholder')}
            aria-label={tr('settings.find.placeholder')}
            role="searchbox"
            leading={
              <span style={{ color: 'var(--ink-3)' }}>
                <Glyph name="search" size={14} />
              </span>
            }
            trailing={
              query ? (
                <button
                  type="button"
                  className="sb-clear shrink-0"
                  aria-label={tr('common.clear')}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => {
                    setQuery('');
                    setPicked(false);
                    findRef.current?.focus();
                  }}
                >
                  <Glyph name="x" size={11} strokeWidth={2} />
                </button>
              ) : (
                !findFocus && <span className="sb-kbd t-mono shrink-0">{modKbd('F')}</span>
              )
            }
          />
        </div>
        <GlidePill {...hover} style={{ background: 'var(--row-hover)', borderRadius: 11 }} />
        <GlidePill {...active} style={{ background: 'var(--bg-raised)', boxShadow: 'var(--shadow-nav)', borderRadius: 11 }} />
        {SECTIONS.map((s) => {
          const on = s.id === section && !searching;
          return (
            <button
              key={s.id}
              type="button"
              data-glide={s.id}
              data-kubai-trigger
              data-dim={(searching && !matched.has(s.id)) || undefined}
              onClick={() => {
                setSection(s.id);
                if (query) setPicked(true);
              }}
              className="sf-rail-btn relative z-[1] flex h-10 w-full items-center gap-3 rounded-[11px] px-3 text-left"
              style={{ color: on ? 'var(--ink-1)' : 'var(--ink-2)' }}
            >
              <span style={{ color: on ? 'var(--accent-ink)' : undefined }}>
                <Icon name={s.icon} level="nav" size={18} />
              </span>
              <span className={`t-base ${on ? 'font-semibold' : 'font-medium'}`}>{tr(s.labelKey)}</span>
            </button>
          );
        })}
      </div>

      <div ref={bodyRef} className="min-w-0 max-w-[760px] flex-1">
        {searching ? (
          <div key="find" className="anim-dir-forward">
            <SettingsFindResults
              groups={groups}
              q={q}
              sel={sel}
              onPick={pick}
              onSection={(id) => {
                setSection(id as Section);
                setPicked(true);
              }}
            />
          </div>
        ) : (
          body(section)
        )}
      </div>
      {/* Every section, hidden, while the search is in use: its index is read from them. */}
      {indexing && (
        <div ref={harvestRef} hidden aria-hidden="true">
          {SECTIONS.map((s) => (
            <div key={s.id} data-find-section={s.id}>
              {body(s.id)}
            </div>
          ))}
        </div>
      )}
    </div>
  );
};
