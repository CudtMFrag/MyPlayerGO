import { useCallback, useSyncExternalStore } from 'react';
import { isMacOS } from '../lib/bridge';
import { zhCN } from './zh-CN';
import { enUS } from './en-US';

/** Recursive structural type derived from zh-CN so every locale must supply every key. */
export type DeepMessages<T> = {
  readonly [K in keyof T]: T[K] extends readonly string[]
    ? readonly string[]
    : T[K] extends string
      ? string
      : DeepMessages<T[K]>;
};

export type Messages = DeepMessages<typeof zhCN>;

/** Dot-separated union of every string leaf key in the catalogue. */
type LeafKeys<T, Prefix extends string = ''> = {
  [K in keyof T & string]: T[K] extends readonly string[]
    ? never
    : T[K] extends string
      ? `${Prefix}${K}`
      : LeafKeys<T[K], `${Prefix}${K}.`>;
}[keyof T & string];

export type MessageKey = LeafKeys<typeof zhCN>;

/**
 * Registry of supported locales.
 * To add a language (e.g. 'ja-JP'), add a catalogue file typed with `satisfies Messages`
 * and register it in LOCALES and LOCALE_OPTIONS below.
 */
export const LOCALES = {
  'zh-CN': zhCN,
  'en-US': enUS,
} as const satisfies Record<string, Messages>;

export type Locale = keyof typeof LOCALES;

/** Language names are intentionally written in their own language. */
export const LOCALE_OPTIONS: readonly { value: Locale; label: string }[] = [
  { value: 'zh-CN', label: '简体中文' },
  { value: 'en-US', label: 'English' },
];

export type TranslateParams = Record<string, string | number | undefined>;
export type TranslateFn = (key: MessageKey, params?: TranslateParams) => string;

/* ---------- Reactive locale state ---------- */

let currentLocale: Locale = 'zh-CN';
const listeners = new Set<() => void>();

export function normalizeLocale(lang?: string | null): Locale {
  if (lang && lang in LOCALES) return lang as Locale;
  return 'zh-CN';
}

export function getLocale(): Locale {
  return currentLocale;
}

export function setLocale(lang?: string | null): void {
  const next = normalizeLocale(lang);
  if (next === currentLocale) return;
  currentLocale = next;
  if (typeof document !== 'undefined') document.documentElement.lang = next;
  listeners.forEach((fn) => fn());
}

export function subscribeLocale(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

/* ---------- Lookup, interpolation & simple plurals ---------- */

function resolvePath(obj: unknown, key: string): unknown {
  let cur: unknown = obj;
  for (const part of key.split('.')) {
    if (cur == null || typeof cur !== 'object') return undefined;
    cur = (cur as Record<string, unknown>)[part];
  }
  return cur;
}

/**
 * Expands simple ICU-like plural blocks:
 *   {count, plural, =0 {none} one {# item} other {# items}}
 */
function expandPlurals(text: string, params: TranslateParams): string {
  return text.replace(/\{(\w+),\s*plural,\s*([^{}]*(?:\{[^{}]*\}[^{}]*)*)\}/g, (_, name: string, body: string) => {
    const raw = Number(params[name] ?? 0);
    const rules = new Map<string, string>();
    const re = /(=\d+|one|other)\s*\{([^{}]*)\}/g;
    let m: RegExpExecArray | null;
    while ((m = re.exec(body)) !== null) rules.set(m[1], m[2]);
    const picked = rules.get(`=${raw}`) ?? (raw === 1 ? rules.get('one') : undefined) ?? rules.get('other') ?? '';
    return picked.replace(/#/g, String(raw));
  });
}

function formatMessage(template: string, params?: TranslateParams): string {
  if (!params) return template;
  const withPlurals = template.includes(', plural,') ? expandPlurals(template, params) : template;
  return withPlurals.replace(/\{(\w+)\}/g, (match, name: string) => {
    const val = params[name];
    return val === undefined ? match : String(val);
  });
}

export function tFor(locale: Locale, key: MessageKey, params?: TranslateParams): string {
  const raw = resolvePath(LOCALES[locale], key) ?? resolvePath(zhCN, key);
  if (typeof raw !== 'string') return key;
  return formatMessage(raw, params);
}

/** Module-level translator reading the currently active locale. */
export function t(key: MessageKey, params?: TranslateParams): string {
  return tFor(currentLocale, key, params);
}

/** Read the full catalogue for the active locale (e.g. for word lists). */
export function getMessages(locale: Locale = currentLocale): Messages {
  return LOCALES[locale];
}

/** React hook returning the active locale (re-renders live on language switch). */
export function useLocale(): Locale {
  return useSyncExternalStore(subscribeLocale, getLocale, getLocale);
}

/** React hook returning a locale-bound `t(key, params)` function. */
export function useT(): TranslateFn {
  const locale = useLocale();
  return useCallback((key: MessageKey, params?: TranslateParams) => tFor(locale, key, params), [locale]);
}

/* ---------- Locale-aware formatting helpers ---------- */

/** Formats a duration in seconds as "2 小时 35 分钟" / "2 hr 35 min". */
export function formatRuntime(sec: number, locale: Locale = currentLocale): string {
  if (!sec || sec <= 0) return '';
  const m = Math.round(sec / 60);
  const h = Math.floor(m / 60);
  return h > 0 ? tFor(locale, 'time.hrMin', { h, m: m % 60 }) : tFor(locale, 'time.minOnly', { m });
}

/** Returns localized display strings for built-in extensions (even if state.json stored zh-CN). */
export function extLabel(id: string, fallback: string, locale: Locale = currentLocale): string {
  const map: Record<string, MessageKey> = {
    'ext-bdj-menu': 'settings.lab.ext.bdjName',
    'ext-subtitle-translate': 'subTrans.name',
    'ext-subtitle-sync': 'subSync.title',
    'ext-hdr-falsecolor': 'settings.lab.ext.hdrAnalysisName',
    'ext-enhance': 'settings.lab.ext.enhanceName',
    'ext-nvidia-interp': 'settings.lab.ext.nvidiaInterpName',
    'ext-cloud-drives': 'drives.extName',
    'ext-anime4k': 'settings.lab.ext.anime4kName',
    'ext-sdr2hdr': 'settings.lab.ext.sdr2hdrName',
    'ext-hdr2sdr': 'settings.lab.ext.hdr2sdrName',
    'ext-rtx': 'settings.lab.ext.rtxName',
    'ext-fsrcnnx': 'settings.lab.ext.fsrcnnxName',
    'ext-projector-preset': 'settings.lab.ext.projectorPresetName',
    'ext-anime-fonts': 'settings.lab.ext.animeFontsName',
  };
  const key = map[id];
  return key ? tFor(locale, key) : fallback;
}

/** An extension's one-line description ('' for one without). */
export function extDescLabel(id: string, locale: Locale = currentLocale): string {
  const map: Record<string, MessageKey> = {
    'ext-bdj-menu': 'settings.lab.ext.bdjDesc',
    'ext-subtitle-translate': 'subTrans.desc',
    'ext-subtitle-sync': 'subSync.desc',
    'ext-hdr-falsecolor': 'settings.lab.ext.hdrAnalysisDesc',
    'ext-enhance': isMacOS() ? 'settings.lab.ext.enhanceDescMac' : 'settings.lab.ext.enhanceDesc',
    'ext-nvidia-interp': 'settings.lab.ext.nvidiaInterpDesc',
    'ext-cloud-drives': 'drives.extDesc',
    'ext-fsrcnnx': 'settings.lab.ext.fsrcnnxDesc',
    'ext-projector-preset': 'settings.lab.ext.projectorPresetDesc',
    'ext-anime-fonts': 'settings.lab.ext.animeFontsDesc',
  };
  const key = map[id];
  return key ? tFor(locale, key) : '';
}

export function extTagLabel(tag: string, locale: Locale = currentLocale): string {
  if (tag === '超分 / HDR') return tFor(locale, 'settings.lab.ext.enhanceTag');
  if (tag === '逆色调映射') return tFor(locale, 'settings.lab.ext.sdr2hdrTag');
  if (tag === '色调映射') return tFor(locale, 'settings.lab.ext.hdr2sdrTag');
  return tag;
}

export function extSizeLabel(size: string, locale: Locale = currentLocale): string {
  if (size === '内置') return tFor(locale, 'common.builtin');
  return size;
}

export function profileNameLabel(name: string, locale: Locale = currentLocale): string {
  if (name === '本地档案') return tFor(locale, 'account.defaultProfileName');
  return name;
}

export function hasLastSynced(val?: string): boolean {
  return Boolean(val) && val !== '未启用' && val !== 'Disabled';
}

export function lastSyncedLabel(val: string, locale: Locale = currentLocale): string {
  if (val === '未启用') return tFor(locale, 'account.syncDisabled');
  if (val === '刚刚') return tFor(locale, 'time.justNow');
  return val;
}
