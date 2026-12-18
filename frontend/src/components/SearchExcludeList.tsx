import React, { useLayoutEffect, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { desktopBridge } from '../lib/bridge';
import { Glyph, Icon } from './icons/Icon';
import { IconButton } from './ui/Primitives';

/**
 * 设置 → 媒体库与缓存 → 搜索 → 不索引的文件夹, as a list in the settings card
 * (the way macOS lists the places Spotlight leaves out): one row per entry
 * with its remove button, and 添加… at the bottom, which opens a field in
 * place (Enter adds, Esc cancels) with 选择文件夹… beside it on the desktop.
 * An entry is a folder name or a path; whatever contains it is left out.
 * Each change is saved at once.
 */
export const SearchExcludeList: React.FC = () => {
  const tr = useT();
  const { isDesktop, settings, updateSettings } = useApp();
  const list = settings.searchExclude ?? [];
  const [adding, setAdding] = useState(false);
  const [draft, setDraft] = useState('');
  const [dup, setDup] = useState(false);
  const inputRef = useRef<HTMLInputElement | null>(null);
  useLayoutEffect(() => {
    if (adding) inputRef.current?.focus();
  }, [adding]);

  const save = (next: string[]) => updateSettings({ searchExclude: next });
  const has = (v: string) => list.some((x) => x.toLowerCase() === v.toLowerCase());
  const add = (raw: string) => {
    const v = raw.trim();
    if (!v) return false;
    if (has(v)) {
      setDup(true);
      return false;
    }
    save([...list, v]);
    return true;
  };
  const commit = () => {
    if (!draft.trim()) {
      setAdding(false);
      return;
    }
    if (add(draft)) {
      setDraft('');
      setAdding(false);
    }
  };
  const cancel = () => {
    setDraft('');
    setDup(false);
    setAdding(false);
  };
  const pick = () => {
    void desktopBridge
      .pickFolder(tr('settings.search.excludePick'))
      .then((p) => {
        if (p && add(p)) cancel();
      })
      .catch(() => {});
  };
  const pathLike = (v: string) => /[\\/:]/.test(v);

  return (
    <div className="hairline-b">
      <div className="flex min-h-[56px] items-center gap-3 px-4 pt-3 pb-2">
        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
          <Icon name="eye-off" size={16} still />
        </span>
        <div className="min-w-0">
          <div className="t-base font-medium" style={{ color: 'var(--ink-1)' }}>
            {tr('settings.search.excludeLabel')}
          </div>
          <div className="t-xs mt-0.5" style={{ color: 'var(--ink-3)' }}>
            {tr('settings.search.excludeDesc')}
          </div>
        </div>
      </div>
      {/* The entries, under the label (aligned with its text). */}
      <div className="excl-list mr-4 mb-3 ml-[60px] overflow-hidden rounded-[12px]" style={{ background: 'var(--ctl-base)' }}>
        {list.length === 0 && !adding && (
          <div className="t-sm px-3.5 py-2.5" style={{ color: 'var(--ink-3)' }}>
            {tr('settings.search.excludeEmpty')}
          </div>
        )}
        {list.map((v) => (
          <div key={v} className="excl-row group flex h-10 items-center gap-2.5 pr-1.5 pl-3.5">
            <Icon name={pathLike(v) ? 'folder' : 'text-cursor'} size={15} still color="var(--ink-3)" />
            <span className={`min-w-0 flex-1 truncate ${pathLike(v) ? 't-mono text-[12.5px]' : 't-sm'}`} style={{ color: 'var(--ink-1)' }} data-tip={v.length > 36 ? v : undefined}>
              {v}
            </span>
            <IconButton glyph="minus" label={tr('settings.search.excludeRemove', { name: v })} size="xs" tone="ghost" onClick={() => save(list.filter((x) => x !== v))} />
          </div>
        ))}
        {adding ? (
          <div className="excl-row flex h-11 items-center gap-2 pr-1.5 pl-3.5">
            <span style={{ color: 'var(--accent-ink)', display: 'inline-flex' }}><Glyph name="plus" size={15} strokeWidth={2} /></span>
            <input
              ref={inputRef}
              className="t-sm min-w-0 flex-1 bg-transparent outline-none"
              style={{ color: 'var(--ink-1)' }}
              value={draft}
              placeholder={tr('settings.search.excludePlaceholder')}
              spellCheck={false}
              onChange={(e) => {
                setDraft(e.target.value);
                setDup(false);
              }}
              onKeyDown={(e) => {
                if (e.key === 'Enter') {
                  e.preventDefault();
                  commit();
                } else if (e.key === 'Escape') {
                  e.preventDefault();
                  e.stopPropagation();
                  cancel();
                }
              }}
              onBlur={(e) => {
                // Leaving for 选择文件夹… or 添加 keeps the field.
                if (e.relatedTarget instanceof HTMLElement && e.currentTarget.parentElement?.contains(e.relatedTarget)) return;
                if (!draft.trim()) cancel();
              }}
            />
            {dup && (
              <span className="t-xs shrink-0" style={{ color: 'var(--ink-3)' }}>
                {tr('settings.search.excludeDup')}
              </span>
            )}
            {isDesktop && <IconButton icon="folder-open" label={tr('settings.search.excludePick')} size="xs" tone="ghost" onClick={pick} />}
            <button type="button" className="excl-add-ok t-sm shrink-0 rounded-full px-3 py-1 font-medium" disabled={!draft.trim()} onClick={commit}>
              {tr('common.add')}
            </button>
          </div>
        ) : (
          <button type="button" className="excl-row excl-add t-sm flex h-10 w-full items-center gap-2.5 pl-3.5 text-left font-medium" onClick={() => setAdding(true)}>
            <Glyph name="plus" size={15} strokeWidth={2} />
            {tr('settings.search.excludeAdd')}
          </button>
        )}
      </div>
    </div>
  );
};
