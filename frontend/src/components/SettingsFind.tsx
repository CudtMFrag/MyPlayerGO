import React, { useEffect, useLayoutEffect, useRef, useState } from 'react';
import { useT } from '../i18n';
import { Glyph, Icon, type IconName } from './icons/Icon';
import { Hl } from './search/Parts';
import { cjkVersion, loadCjk, onCjk } from '../lib/search/cjk';
import { fold, highlight, prepare, score, type Prepared, type Query } from '../lib/search/match';
import '../styles/settings-find.css';

/*
 * 设置搜索. Nothing is listed by hand: every section of the settings is
 * rendered once, hidden, while the search is in use, and the index is read
 * from that markup: SettingRow (data-setting = its label, data-setting-desc,
 * data-setting-words, data-setting-icon), SettingGroup (data-setting-group = its title), and any
 * custom row that carries data-setting. A row added later is found as soon
 * as it renders; a row hidden by another setting is (rightly) not.
 */

export interface FindEntry {
  section: string;
  kind: 'section' | 'group' | 'row';
  label: string;
  desc: string;
  group: string;
  icon?: IconName;
  /** Which of the section's same-named rows (or groups) it is. */
  nth: number;
  doc: Prepared;
}

export interface FindSection {
  id: string;
  label: string;
  icon: IconName;
}

/** Reads the index from the hidden copy of every section ([data-find-section] children). */
export function harvestSettings(root: HTMLElement, sections: FindSection[]): FindEntry[] {
  const out: FindEntry[] = [];
  for (const s of sections) {
    const el = root.querySelector<HTMLElement>(`[data-find-section="${s.id}"]`);
    if (!el) continue;
    out.push({ section: s.id, kind: 'section', label: s.label, desc: '', group: '', icon: s.icon, nth: 0, doc: prepare({ fields: [{ text: s.label, w: 0.9, py: true }] }) });
    const seen = new Map<string, number>();
    const nth = (k: string) => {
      const n = seen.get(k) ?? 0;
      seen.set(k, n + 1);
      return n;
    };
    for (const g of Array.from(el.querySelectorAll<HTMLElement>('[data-setting-group], [data-setting]'))) {
      if (g.hasAttribute('data-setting-group')) {
        const title = g.getAttribute('data-setting-group') || '';
        out.push({ section: s.id, kind: 'group', label: title, desc: '', group: '', icon: s.icon, nth: nth(`g:${title}`), doc: prepare({ fields: [{ text: title, w: 0.95, py: true, fuzzy: true }] }) });
        continue;
      }
      const label = g.getAttribute('data-setting') || '';
      if (!label) continue;
      const desc = g.getAttribute('data-setting-desc') || '';
      const words = g.getAttribute('data-setting-words') || '';
      const group = g.parentElement?.closest('[data-setting-group]')?.getAttribute('data-setting-group') || '';
      out.push({
        section: s.id,
        kind: 'row',
        label,
        desc,
        group,
        icon: (g.getAttribute('data-setting-icon') as IconName | null) || undefined,
        nth: nth(`r:${label}`),
        doc: prepare({ fields: [{ text: label, w: 1, py: true, fuzzy: true }, { text: desc, w: 0.55, py: true, fuzzy: true }, { text: words, w: 0.5, py: true }] }),
      });
    }
  }
  return out;
}

/** A query of plain terms: settings have no years or episodes ("2000" is a nit level). */
export function settingsQuery(raw: string): Query {
  const terms = fold(raw)
    .split(' ')
    .filter(Boolean)
    .map((text) => ({ text, letters: /^[a-z][a-z0-9]*$/.test(text), fuzzy: /^[a-z]{4,}$/.test(text) }));
  return { raw, terms, year: 0, season: 0, episode: 0 };
}

export interface FindGroup {
  section: FindSection;
  hits: FindEntry[];
}

/** The matches by section, best first (a name match before a description match); ties keep the rail's and the page's order. */
export function findSettings(entries: FindEntry[], q: Query, sections: FindSection[]): FindGroup[] {
  if (!q.terms.length) return [];
  const by = new Map<string, { e: FindEntry; s: number; i: number }[]>();
  entries.forEach((e, i) => {
    const s = score(e.doc, q);
    if (s <= 0) return;
    const list = by.get(e.section) ?? [];
    list.push({ e, s, i });
    by.set(e.section, list);
  });
  const out: { g: FindGroup; best: number; i: number }[] = [];
  sections.forEach((sec, i) => {
    const hits = by.get(sec.id);
    if (!hits) return;
    // The page itself only when nothing on it matched.
    const inner = hits.filter((h) => h.e.kind !== 'section');
    const list = (inner.length ? inner : hits).sort((a, b) => b.s - a.s || a.i - b.i);
    out.push({ g: { section: sec, hits: list.map((h) => h.e) }, best: list[0].s, i });
  });
  return out.sort((a, b) => b.best - a.best || a.i - b.i).map((x) => x.g);
}

/** Scrolls the visible section to an entry and makes it glow; false when it isn't there. */
export function jumpToSetting(body: HTMLElement, e: FindEntry, smooth: boolean): boolean {
  let el: HTMLElement | undefined;
  if (e.kind === 'row') el = Array.from(body.querySelectorAll<HTMLElement>('[data-setting]')).filter((x) => x.getAttribute('data-setting') === e.label)[e.nth];
  else if (e.kind === 'group') {
    const g = Array.from(body.querySelectorAll<HTMLElement>('[data-setting-group]')).filter((x) => x.getAttribute('data-setting-group') === e.label)[e.nth];
    el = g?.querySelector<HTMLElement>('.card') ?? g;
  }
  if (!el) return false;
  el.scrollIntoView({ block: 'center', behavior: smooth ? 'smooth' : 'auto' });
  el.classList.remove('setting-flash');
  void el.offsetWidth; // restart the animation on a second jump
  el.classList.add('setting-flash');
  const done = () => el!.classList.remove('setting-flash');
  el.addEventListener('animationend', done, { once: true });
  window.setTimeout(done, 2200);
  return true;
}

/** Re-renders once the pinyin tables arrive (prepared entries depend on them). */
export function useCjkVersion(active: boolean): number {
  const [v, setV] = useState(cjkVersion());
  useEffect(() => {
    if (!active) return;
    void loadCjk();
    setV(cjkVersion());
    return onCjk(() => setV(cjkVersion()));
  }, [active]);
  return v;
}

/** Keeps the index current while the hidden sections render (async rows fill in later). */
export function useHarvest(root: React.RefObject<HTMLDivElement | null>, active: boolean, sections: FindSection[], deps: unknown[]): FindEntry[] {
  const [entries, setEntries] = useState<FindEntry[]>([]);
  const sectionsRef = useRef(sections);
  sectionsRef.current = sections;
  useLayoutEffect(() => {
    if (active && root.current) setEntries(harvestSettings(root.current, sectionsRef.current));
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [active, ...deps]);
  useEffect(() => {
    const el = root.current;
    if (!active || !el) return;
    let raf = 0;
    const mo = new MutationObserver(() => {
      cancelAnimationFrame(raf);
      raf = requestAnimationFrame(() => setEntries(harvestSettings(el, sectionsRef.current)));
    });
    mo.observe(el, { subtree: true, childList: true, characterData: true, attributes: true, attributeFilter: ['data-setting', 'data-setting-desc', 'data-setting-words', 'data-setting-group'] });
    return () => {
      mo.disconnect();
      cancelAnimationFrame(raf);
    };
  }, [active, root]);
  return entries;
}

/** The results: one card per section, each match a row that jumps to the setting. */
export const SettingsFindResults: React.FC<{ groups: FindGroup[]; q: Query; sel: number; onPick: (e: FindEntry) => void; onSection: (id: string) => void }> = ({ groups, q, sel, onPick, onSection }) => {
  const tr = useT();
  const listRef = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    listRef.current?.querySelector('[data-sel]')?.scrollIntoView({ block: 'nearest' });
  }, [sel]);
  if (!groups.length) {
    return (
      <div className="flex flex-col items-center gap-3 px-6 py-20 text-center" style={{ color: 'var(--ink-3)' }}>
        <Glyph name="search" size={28} strokeWidth={1.4} />
        <div className="t-base" style={{ color: 'var(--ink-2)' }}>
          {tr('settings.find.empty', { query: q.raw.trim() })}
        </div>
      </div>
    );
  }
  let i = -1;
  return (
    <div ref={listRef} className="space-y-6" role="listbox" aria-label={tr('settings.find.placeholder')}>
      {groups.map((g) => (
        <section key={g.section.id} className="space-y-2">
          <button type="button" className="sf-head" onClick={() => onSection(g.section.id)}>
            <Icon name={g.section.icon} size={14} still />
            <span className="t-xs font-semibold tracking-[0.02em]">{g.section.label}</span>
            <span className="sf-count t-num">{tr('settings.find.resultCount', { count: g.hits.length })}</span>
          </button>
          <div className="card overflow-hidden">
            {g.hits.map((h, k) => {
              i++;
              const on = i === sel;
              const descHit = h.desc && highlight(h.desc, q).length > 0;
              const sub = h.kind === 'section' ? tr('settings.find.openPage') : h.kind === 'group' ? '' : descHit ? h.desc : h.group;
              return (
                <button key={`${h.kind}:${h.label}:${h.nth}`} type="button" role="option" aria-selected={on} data-sel={on || undefined} className={`sf-row ${k < g.hits.length - 1 ? 'hairline-b' : ''}`} onClick={() => onPick(h)}>
                  <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
                    <Icon name={h.icon ?? g.section.icon} size={16} still />
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="t-base block truncate font-medium" style={{ color: 'var(--ink-1)' }}>
                      <Hl text={h.label} q={q} />
                    </span>
                    {sub && (
                      <span className="t-xs sf-path mt-0.5 block truncate">
                        {descHit ? <Hl text={sub} q={q} /> : sub}
                      </span>
                    )}
                  </span>
                  <span className="sf-row-chev">
                    <Glyph name="chevron-right" size={13} strokeWidth={2} />
                  </span>
                </button>
              );
            })}
          </div>
        </section>
      ))}
    </div>
  );
};
