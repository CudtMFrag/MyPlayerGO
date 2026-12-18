import { t, type MessageKey } from '../i18n';
import type { ResolvedTheme } from '../types/app';

/** Accent presets. "graphite" is MyPlayerGO's own neutral ink — the default. */
export interface AccentPreset {
  id: string;
  name: string;
  light: string;
  dark: string;
}

function preset(id: string, key: MessageKey, light: string, dark: string): AccentPreset {
  return { id, get name() { return t(key); }, light, dark };
}

export const ACCENT_PRESETS: AccentPreset[] = [
  preset('graphite', 'accent.presets.graphite', '#1d1f24', '#e9eaee'),
  preset('slate', 'accent.presets.slate', '#5b6474', '#9aa3b2'),
  preset('sky', 'accent.presets.sky', '#0a9fd8', '#28b5ec'),
  preset('blue', 'accent.presets.blue', '#2f6bff', '#5a8cff'),
  preset('indigo', 'accent.presets.indigo', '#5b5bd6', '#7b7cf0'),
  preset('violet', 'accent.presets.violet', '#8b5cf6', '#a37cfa'),
  preset('pink', 'accent.presets.pink', '#e5487f', '#f06a99'),
  preset('red', 'accent.presets.red', '#e5484d', '#f16a6e'),
  preset('orange', 'accent.presets.orange', '#f2711c', '#f78a3c'),
  preset('amber', 'accent.presets.amber', '#d99a06', '#f5b423'),
  preset('green', 'accent.presets.green', '#2e9f5b', '#46c47a'),
  preset('teal', 'accent.presets.teal', '#0f9b8e', '#2bbfb0'),
];

function hexToRgb(hex: string): [number, number, number] {
  const h = hex.replace('#', '');
  const full = h.length === 3 ? h.split('').map((c) => c + c).join('') : h;
  const n = parseInt(full.slice(0, 6), 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function rgbToHex(r: number, g: number, b: number): string {
  const c = (v: number) => Math.max(0, Math.min(255, Math.round(v))).toString(16).padStart(2, '0');
  return `#${c(r)}${c(g)}${c(b)}`;
}

function mix(a: string, b: string, t: number): string {
  const [r1, g1, b1] = hexToRgb(a);
  const [r2, g2, b2] = hexToRgb(b);
  return rgbToHex(r1 + (r2 - r1) * t, g1 + (g2 - g1) * t, b1 + (b2 - b1) * t);
}

function luminance(hex: string): number {
  const [r, g, b] = hexToRgb(hex).map((v) => {
    const s = v / 255;
    return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function rgba(hex: string, a: number): string {
  const [r, g, b] = hexToRgb(hex);
  return `rgba(${r}, ${g}, ${b}, ${a})`;
}

export function isValidHex(v: string): boolean {
  return /^#?[0-9a-fA-F]{6}$/.test(v.trim());
}

/** Resolves an accent setting (preset id or #hex) for a theme. */
export function resolveAccent(accent: string, theme: ResolvedTheme): string {
  const preset = ACCENT_PRESETS.find((p) => p.id === accent);
  if (preset) return theme === 'dark' ? preset.dark : preset.light;
  if (isValidHex(accent)) {
    const hex = accent.startsWith('#') ? accent : `#${accent}`;
    // Keep custom colours legible on dark surfaces.
    return theme === 'dark' && luminance(hex) < 0.12 ? mix(hex, '#ffffff', 0.25) : hex;
  }
  return theme === 'dark' ? ACCENT_PRESETS[0].dark : ACCENT_PRESETS[0].light;
}

/** The --accent-* variables for a setting and theme. */
export function accentVars(accent: string, theme: ResolvedTheme): Record<string, string> {
  const base = resolveAccent(accent, theme);
  const lum = luminance(base);
  const fg = lum > 0.5 ? '#111318' : '#ffffff';
  const graphite = accent === 'graphite' || !accent;
  const hover = theme === 'dark' ? mix(base, '#ffffff', lum > 0.5 ? 0 : 0.1) : mix(base, lum > 0.4 ? '#000000' : '#ffffff', 0.1);
  const ink = graphite
    ? theme === 'dark'
      ? '#eeeff2'
      : '#16181d'
    : theme === 'dark'
      ? mix(base, '#ffffff', 0.18)
      : lum > 0.45
        ? mix(base, '#000000', 0.32)
        : mix(base, '#000000', 0.06);
  return {
    '--accent': base,
    '--accent-hover': graphite && theme === 'dark' ? '#d8d9de' : hover,
    '--accent-fg': fg,
    '--accent-ink': ink,
    '--accent-soft': rgba(base, graphite ? (theme === 'dark' ? 0.09 : 0.06) : theme === 'dark' ? 0.16 : 0.1),
    '--accent-soft-strong': rgba(base, graphite ? (theme === 'dark' ? 0.15 : 0.1) : theme === 'dark' ? 0.24 : 0.16),
    '--accent-ring': rgba(base, graphite ? 0.3 : 0.42),
    '--accent-glow': rgba(base, graphite ? (theme === 'dark' ? 0.12 : 0.22) : 0.45),
  };
}

/** Writes the --accent-* variables for a setting onto the document. */
export function applyAccent(accent: string, theme: ResolvedTheme, root: HTMLElement = document.documentElement) {
  const vars = accentVars(accent, theme);
  for (const [k, v] of Object.entries(vars)) root.style.setProperty(k, v);
  root.dataset.accent = accent === 'graphite' || !accent ? 'graphite' : 'color';
}