import type { MainNavId } from '../types/app';

const KEY = 'mpg.settings.section';
const EVENT = 'mpg:settings-section';

/** Opens a section of 设置, also when 设置 is the page already open. */
export function openSettingsSection(section: string, setNav: (n: MainNavId) => void) {
  localStorage.setItem(KEY, section);
  setNav('settings');
  window.dispatchEvent(new Event(EVENT));
}

/** The section asked for, once. */
export function takeSettingsSection(): string | null {
  const s = localStorage.getItem(KEY);
  localStorage.removeItem(KEY);
  return s;
}

/** The settings page: calls fn when a section is asked for while it is open. */
export function onSettingsSection(fn: (section: string) => void): () => void {
  const f = () => {
    const s = takeSettingsSection();
    if (s) fn(s);
  };
  window.addEventListener(EVENT, f);
  return () => window.removeEventListener(EVENT, f);
}
