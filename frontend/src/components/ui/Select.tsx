import { useRef, useState } from 'react';
import { Popover, MenuItem } from './Overlay';
import { Glyph } from '../icons/Icon';

interface SelectProps<T extends string> {
  value: T;
  /** font: draw the label in that font family (a font list). */
  options: { value: T; label: string; hint?: string; font?: string }[];
  onChange: (v: T) => void;
  ariaLabel: string;
  mono?: boolean;
  width?: number;
}

/** A pill dropdown drawn by the app (the library window's selects). */
export function Select<T extends string>({ value, options, onChange, ariaLabel, mono, width = 220 }: SelectProps<T>) {
  const btn = useRef<HTMLButtonElement | null>(null);
  const [open, setOpen] = useState(false);
  const current = options.find((o) => o.value === value);
  return (
    <>
      <button
        ref={btn}
        type="button"
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        onClick={() => setOpen((v) => !v)}
        className={`btn app-no-drag ${mono ? 't-mono' : ''}`}
        data-size="sm"
        style={{ height: 32, paddingRight: 10, fontSize: 12, background: open ? 'var(--ctl-hover)' : undefined }}
      >
        <span className="max-w-[180px] truncate" style={current?.font ? { fontFamily: `\"${current.font}\"` } : undefined}>
          {current?.label ?? value}
        </span>
        <span style={{ color: 'var(--ink-3)', transform: open ? 'rotate(180deg)' : undefined, transition: 'transform var(--dur-2) var(--ease-out)' }}>
          <Glyph name="chevron-down" size={12} strokeWidth={2} />
        </span>
      </button>
      <Popover open={open} onClose={() => setOpen(false)} anchor={btn.current} width={width} align="end">
        <div role="listbox" aria-label={ariaLabel} className="scroll-area max-h-[min(560px,70vh)]" style={{ scrollbarGutter: 'auto' }}>
          {options.map((o) => (
            <MenuItem
              key={o.value}
              active={o.value === value}
              onClick={() => {
                onChange(o.value);
                setOpen(false);
              }}
              trailing={
                o.value === value ? (
                  <span style={{ color: 'var(--accent-ink)' }}>
                    <Glyph name="check" size={14} strokeWidth={2} />
                  </span>
                ) : o.hint ? (
                  <span className="t-xs" style={{ color: 'var(--ink-3)' }}>
                    {o.hint}
                  </span>
                ) : undefined
              }
            >
              <span className={mono ? 't-mono' : ''} style={o.font ? { fontFamily: `\"${o.font}\"` } : undefined}>
                {o.label}
              </span>
            </MenuItem>
          ))}
        </div>
      </Popover>
    </>
  );
}
