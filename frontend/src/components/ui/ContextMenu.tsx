import React, { createContext, useCallback, useContext, useEffect, useLayoutEffect, useRef, useState } from 'react';
import { t } from '../../i18n';
import { modKbd } from '../../lib/bridge';
import { createPortal } from 'react-dom';
import { Glyph, Icon, type IconName } from '../icons/Icon';
import { GlidePill, useGlideHover } from './Glide';

/**
 * MyPlayerGO's own context menus (the web view's is never shown): a small
 * panel that opens from the pointer, a highlight that glides from item to
 * item, one level of submenus, full keyboard use.
 */

export type MenuEntry =
  | {
      type?: 'item';
      label: string;
      icon?: IconName;
      kbd?: string;
      danger?: boolean;
      /** Shows a check (radio/toggle items). */
      checked?: boolean;
      disabled?: boolean;
      onSelect: () => void;
    }
  | { type: 'sub'; label: string; icon?: IconName; items: MenuEntry[] }
  | { type: 'sep' }
  | { type: 'label'; label: string };

type Items = MenuEntry[] | (() => MenuEntry[]);

interface MenuState {
  x: number;
  y: number;
  items: MenuEntry[];
  seq: number;
}

interface MenuApi {
  /** Opens a menu at the pointer of a contextmenu (or any mouse) event. */
  open: (e: { clientX: number; clientY: number; preventDefault: () => void; stopPropagation: () => void }, items: Items) => void;
  /** Opens a menu below an element (a button's dropdown). */
  openAt: (el: HTMLElement, items: Items, align?: 'start' | 'end') => void;
  close: () => void;
}

const Ctx = createContext<MenuApi | null>(null);

export function useContextMenu(): MenuApi {
  const api = useContext(Ctx);
  if (!api) throw new Error('useContextMenu needs ContextMenuProvider');
  return api;
}

function resolve(items: Items): MenuEntry[] {
  const list = typeof items === 'function' ? items() : items;
  // No leading/trailing/double separators after conditional items.
  const out: MenuEntry[] = [];
  for (const it of list) {
    if (it.type === 'sep' && (out.length === 0 || out[out.length - 1].type === 'sep')) continue;
    out.push(it);
  }
  while (out.length && out[out.length - 1].type === 'sep') out.pop();
  return out;
}

export const ContextMenuProvider: React.FC<{ children: React.ReactNode }> = ({ children }) => {
  const [menu, setMenu] = useState<MenuState | null>(null);
  const [closing, setClosing] = useState(false);
  const seq = useRef(0);
  const closeTimer = useRef(0);

  const close = useCallback(() => {
    setClosing(true);
    window.clearTimeout(closeTimer.current);
    closeTimer.current = window.setTimeout(() => {
      setMenu(null);
      setClosing(false);
    }, 110);
  }, []);

  const show = useCallback((x: number, y: number, items: Items) => {
    const list = resolve(items);
    if (list.length === 0) return;
    window.clearTimeout(closeTimer.current);
    seq.current += 1;
    setClosing(false);
    setMenu({ x, y, items: list, seq: seq.current });
  }, []);

  const api = useRef<MenuApi>({
    open: () => {},
    openAt: () => {},
    close: () => {},
  });
  api.current.open = (e, items) => {
    e.preventDefault();
    e.stopPropagation();
    show(e.clientX, e.clientY, items);
  };
  api.current.openAt = (el, items, align = 'start') => {
    const r = el.getBoundingClientRect();
    show(align === 'end' ? r.right : r.left, r.bottom + 6, items);
  };
  api.current.close = close;

  const stable = useRef<MenuApi>({
    open: (e, items) => api.current.open(e, items),
    openAt: (el, items, align) => api.current.openAt(el, items, align),
    close: () => api.current.close(),
  }).current;

  return (
    <Ctx.Provider value={stable}>
      {children}
      {menu && createPortal(<MenuPanel key={menu.seq} menu={menu} closing={closing} onClose={close} />, document.body)}
    </Ctx.Provider>
  );
};

const MenuPanel: React.FC<{ menu: MenuState; closing: boolean; onClose: () => void; sub?: boolean; parentRect?: DOMRect }> = ({ menu, closing, onClose, sub, parentRect }) => {
  const ref = useRef<HTMLDivElement | null>(null);
  const listRef = useRef<HTMLDivElement | null>(null);
  const hover = useGlideHover(listRef);
  const [pos, setPos] = useState<{ x: number; y: number; ox: string } | null>(null);
  const [active, setActive] = useState(-1);
  const [openSub, setOpenSub] = useState<{ index: number; rect: DOMRect } | null>(null);
  const subTimer = useRef(0);

  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return;
    const w = el.offsetWidth;
    const h = el.offsetHeight;
    const vw = window.innerWidth;
    const vh = window.innerHeight;
    let x = menu.x;
    let y = menu.y;
    let ox = 'left';
    let oy = 'top';
    if (sub && parentRect) {
      x = parentRect.right + 4;
      y = parentRect.top - 6;
      if (x + w > vw - 6) {
        x = parentRect.left - w - 4;
        ox = 'right';
      }
    } else if (x + w > vw - 6) {
      x = Math.max(6, x - w);
      ox = 'right';
    }
    if (y + h > vh - 6) {
      y = Math.max(6, (sub ? y + 40 : y) - h);
      oy = 'bottom';
    }
    setPos({ x: Math.round(x), y: Math.round(y), ox: `${ox} ${oy}` });
  }, [menu, sub, parentRect]);

  // Close on outside press, scroll, resize, blur, Escape.
  useEffect(() => {
    if (sub) return;
    const onDown = (e: PointerEvent) => {
      if (!(e.target as Element)?.closest?.('.ctx-menu')) onClose();
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault();
        e.stopPropagation();
        onClose();
      }
    };
    const onScroll = (e: Event) => {
      if (!(e.target as Element)?.closest?.('.ctx-menu')) onClose();
    };
    window.addEventListener('pointerdown', onDown, true);
    window.addEventListener('keydown', onKey, true);
    window.addEventListener('wheel', onScroll, { capture: true, passive: true });
    window.addEventListener('resize', onClose);
    window.addEventListener('blur', onClose);
    return () => {
      window.removeEventListener('pointerdown', onDown, true);
      window.removeEventListener('keydown', onKey, true);
      window.removeEventListener('wheel', onScroll, true);
      window.removeEventListener('resize', onClose);
      window.removeEventListener('blur', onClose);
    };
  }, [onClose, sub]);

  const selectable = menu.items.map((it, i) => (it.type === undefined || it.type === 'item' || it.type === 'sub') && !('disabled' in it && it.disabled) ? i : -1).filter((i) => i >= 0);

  // Keyboard navigation for the top menu.
  useEffect(() => {
    if (sub) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
        e.preventDefault();
        const at = selectable.indexOf(active);
        const next = e.key === 'ArrowDown' ? selectable[(at + 1) % selectable.length] : selectable[(at - 1 + selectable.length) % selectable.length];
        setActive(next ?? -1);
      } else if (e.key === 'Enter' && active >= 0) {
        e.preventDefault();
        const it = menu.items[active];
        if (it.type === undefined || it.type === 'item') {
          onClose();
          it.onSelect();
        }
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  return (
    <div
      ref={ref}
      className="ctx-menu"
      data-state={closing ? 'closed' : 'open'}
      role="menu"
      style={{ left: pos?.x ?? -9999, top: pos?.y ?? -9999, transformOrigin: pos?.ox ?? 'left top', visibility: pos ? 'visible' : 'hidden' }}
      onContextMenu={(e) => e.preventDefault()}
    >
      <div ref={listRef} className="relative">
        <GlidePill {...hover} className="ctx-hover" />
        {menu.items.map((it, i) => {
          if (it.type === 'sep') return <div key={i} className="ctx-sep" />;
          if (it.type === 'label') return <div key={i} className="ctx-label">{it.label}</div>;
          const isSub = it.type === 'sub';
          const disabled = !isSub && it.disabled;
          return (
            <button
              key={i}
              type="button"
              role="menuitem"
              data-glide={disabled ? undefined : `i${i}`}
              data-active={active === i || openSub?.index === i || undefined}
              data-danger={!isSub && it.danger ? 'true' : undefined}
              disabled={disabled}
              className="ctx-item"
              onPointerEnter={(e) => {
                setActive(i);
                window.clearTimeout(subTimer.current);
                if (isSub) {
                  const rect = e.currentTarget.getBoundingClientRect();
                  subTimer.current = window.setTimeout(() => setOpenSub({ index: i, rect }), 120);
                } else {
                  subTimer.current = window.setTimeout(() => setOpenSub(null), 180);
                }
              }}
              onClick={(e) => {
                if (isSub) {
                  setOpenSub({ index: i, rect: e.currentTarget.getBoundingClientRect() });
                  return;
                }
                onClose();
                it.onSelect();
              }}
            >
              <span className="ctx-icon">
                {'checked' in it && it.checked ? <Glyph name="check" size={14} strokeWidth={2.2} /> : it.icon ? <Icon name={it.icon} size={15} still /> : null}
              </span>
              <span className="ctx-text">{it.label}</span>
              {!isSub && it.kbd && <span className="ctx-kbd">{it.kbd}</span>}
              {isSub && (
                <span className="ctx-kbd">
                  <Glyph name="chevron-right" size={12} />
                </span>
              )}
            </button>
          );
        })}
      </div>
      {openSub && menu.items[openSub.index]?.type === 'sub' && (
        <MenuPanel
          key={openSub.index}
          sub
          parentRect={openSub.rect}
          closing={closing}
          onClose={onClose}
          menu={{ x: 0, y: 0, seq: 0, items: resolve((menu.items[openSub.index] as Extract<MenuEntry, { type: 'sub' }>).items) }}
        />
      )}
    </div>
  );
};

/* ---------- Text fields: cut / copy / paste ---------- */

/** The context menu of text inputs, replacing the web view's. */
export function textFieldMenu(el: HTMLInputElement | HTMLTextAreaElement): MenuEntry[] {
  const hasSel = (el.selectionStart ?? 0) !== (el.selectionEnd ?? 0);
  const editable = !el.readOnly && !el.disabled;
  const insert = (text: string) => {
    el.focus();
    document.execCommand('insertText', false, text);
  };
  return [
    { label: t('contextMenu.cut'), icon: 'copy', kbd: modKbd('X'), disabled: !hasSel || !editable, onSelect: () => { el.focus(); document.execCommand('cut'); } },
    { label: t('contextMenu.copy'), icon: 'copy-check', kbd: modKbd('C'), disabled: !hasSel, onSelect: () => { el.focus(); document.execCommand('copy'); } },
    {
      label: t('contextMenu.paste'),
      icon: 'clipboard',
      kbd: modKbd('V'),
      disabled: !editable,
      onSelect: () => {
        void navigator.clipboard?.readText().then(insert).catch(() => { el.focus(); document.execCommand('paste'); });
      },
    },
    { type: 'sep' },
    { label: t('contextMenu.selectAll'), icon: 'text-cursor', kbd: modKbd('A'), disabled: !el.value, onSelect: () => { el.focus(); el.select(); } },
  ];
}

/** Writes text to the clipboard. */
export function copyText(text: string): Promise<void> {
  if (navigator.clipboard?.writeText) return navigator.clipboard.writeText(text);
  const ta = document.createElement('textarea');
  ta.value = text;
  document.body.appendChild(ta);
  ta.select();
  document.execCommand('copy');
  ta.remove();
  return Promise.resolve();
}
