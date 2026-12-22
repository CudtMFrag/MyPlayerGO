import React, { forwardRef, useRef, useState } from 'react';
import { useT } from '../../i18n';
import { Glyph, Icon, type IconName } from '../icons/Icon';
import { GlidePill, useGlideActive } from './Glide';
import type { TipSide } from './Tooltip';

/* ---------- Round icon button ---------- */

export type RoundSize = 'xs' | 'sm' | 'md' | 'lg' | 'xl';
export type RoundTone = 'default' | 'accent' | 'ghost' | 'danger';

interface IconButtonProps extends Omit<React.ButtonHTMLAttributes<HTMLButtonElement>, 'children'> {
  icon?: IconName;
  glyph?: React.ComponentProps<typeof Glyph>['name'];
  /** Tooltip text (also the accessible name). */
  label: string;
  kbd?: string;
  tipSide?: TipSide;
  size?: RoundSize;
  tone?: RoundTone;
  on?: boolean;
  iconSize?: number;
  children?: React.ReactNode;
}

const ICON_PX: Record<RoundSize, number> = { xs: 13, sm: 15, md: 17, lg: 19, xl: 24 };

export const IconButton = forwardRef<HTMLButtonElement, IconButtonProps>(function IconButton(
  { icon, glyph, label, kbd, tipSide, size = 'md', tone = 'default', on, iconSize, children, className = '', onClick, ...rest },
  ref,
) {
  const [pulse, setPulse] = useState(false);
  return (
    <button
      ref={ref}
      type="button"
      aria-label={label}
      aria-pressed={on === undefined ? undefined : on}
      data-tip={label}
      data-tip-kbd={kbd}
      data-tip-side={tipSide}
      data-kubai-trigger
      data-size={size}
      data-tone={tone === 'default' ? undefined : tone}
      data-on={on ? 'true' : undefined}
      data-pulse={pulse ? 'true' : undefined}
      className={`btn-round app-no-drag ${className}`}
      onClick={(e) => {
        setPulse(false);
        requestAnimationFrame(() => setPulse(true));
        onClick?.(e);
      }}
      onAnimationEnd={() => setPulse(false)}
      {...rest}
    >
      {icon && <Icon name={icon} size={iconSize ?? ICON_PX[size]} />}
      {glyph && <Glyph name={glyph} size={iconSize ?? ICON_PX[size] - 2} strokeWidth={1.8} />}
      {children}
    </button>
  );
});

/* ---------- Pill button ---------- */

interface ButtonProps extends React.ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: 'primary' | 'secondary' | 'ghost' | 'danger';
  size?: 'sm' | 'md' | 'lg';
  icon?: IconName;
  glyph?: React.ComponentProps<typeof Glyph>['name'];
  loading?: boolean;
  tip?: string;
}

export const Button = forwardRef<HTMLButtonElement, ButtonProps>(function Button(
  { variant = 'secondary', size = 'md', icon, glyph, loading, tip, children, className = '', type = 'button', ...rest },
  ref,
) {
  const px = size === 'sm' ? 14 : 16;
  return (
    <button
      ref={ref}
      type={type}
      data-variant={variant === 'secondary' ? undefined : variant}
      data-size={size === 'md' ? undefined : size}
      data-tip={tip}
      data-kubai-trigger
      className={`btn app-no-drag ${className}`}
      {...rest}
    >
      {loading ? (
        <span className="spinner" style={{ width: px - 2, height: px - 2 }} />
      ) : icon ? (
        <Icon name={icon} size={px} />
      ) : glyph ? (
        <Glyph name={glyph} size={px - 1} strokeWidth={1.8} />
      ) : null}
      {children}
    </button>
  );
});

/* ---------- Switch ---------- */

interface SwitchProps {
  checked: boolean;
  onChange: (next: boolean) => void;
  ariaLabel: string;
  darkSurface?: boolean;
  size?: 'sm' | 'md';
}

export const Switch: React.FC<SwitchProps> = ({ checked, onChange, ariaLabel, darkSurface = false, size = 'md' }) => {
  const w = size === 'sm' ? 32 : 40;
  const h = size === 'sm' ? 18 : 22;
  const k = h - 4;
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={ariaLabel}
      onClick={() => onChange(!checked)}
      className="app-no-drag relative inline-flex shrink-0 items-center rounded-full"
      style={{
        width: w,
        height: h,
        background: checked
          ? darkSurface
            ? 'var(--accent, #fff)'
            : 'var(--accent)'
          : darkSurface
            ? 'rgba(255,255,255,0.16)'
            : 'var(--line-strong)',
        transition: 'background-color var(--dur-2) var(--ease-out)',
      }}
    >
      <span
        className="block rounded-full"
        style={{
          width: k,
          height: k,
          background: checked ? 'var(--accent-fg)' : '#fff',
          boxShadow: '0 1px 3px rgba(0,0,0,0.22), 0 0 0 0.5px rgba(0,0,0,0.05)',
          transform: `translateX(${checked ? w - k - 2 : 2}px)`,
          transition: 'transform var(--dur-3) var(--ease-spring), background-color var(--dur-2) var(--ease-out)',
        }}
      />
    </button>
  );
};

/* ---------- Segmented control (sliding thumb) ---------- */

interface SegmentedOption<T extends string> {
  value: T;
  label: string;
  icon?: IconName;
}

interface SegmentedProps<T extends string> {
  value: T;
  options: SegmentedOption<T>[];
  onChange: (v: T) => void;
  darkSurface?: boolean;
  size?: 'sm' | 'md';
  stretch?: boolean;
}

export function Segmented<T extends string>({ value, options, onChange, darkSurface = false, size = 'md', stretch = false }: SegmentedProps<T>) {
  const ref = useRef<HTMLDivElement | null>(null);
  const glide = useGlideActive(ref, value, [options.length]);
  const h = size === 'sm' ? 28 : 32;
  return (
    <div
      ref={ref}
      role="radiogroup"
      className={`app-no-drag relative ${stretch ? 'flex w-full' : 'inline-flex'} items-center rounded-full p-[3px]`}
      style={{
        height: h,
        background: darkSurface ? 'rgba(255,255,255,0.08)' : 'var(--ctl-base)',
      }}
    >
      <GlidePill
        {...glide}
        className="rounded-full"
        style={{
          background: darkSurface ? 'rgba(255,255,255,0.18)' : 'var(--bg-raised)',
          boxShadow: darkSurface ? 'none' : 'var(--shadow-nav)',
        }}
      />
      {options.map((opt) => {
        const active = opt.value === value;
        return (
          <button
            key={opt.value}
            type="button"
            role="radio"
            aria-checked={active}
            data-glide={opt.value}
            data-kubai-trigger
            onClick={() => onChange(opt.value)}
            className={`relative z-[1] inline-flex h-full items-center justify-center gap-1.5 rounded-full px-3 whitespace-nowrap ${stretch ? 'flex-1' : ''}`}
            style={{
              fontSize: 'var(--text-xs)',
              fontWeight: 500,
              color: active
                ? darkSurface
                  ? '#fff'
                  : 'var(--ink-1)'
                : darkSurface
                  ? 'rgba(255,255,255,0.6)'
                  : 'var(--ink-2)',
              transition: 'color var(--dur-2) var(--ease-out)',
            }}
          >
            {opt.icon && <Icon name={opt.icon} size={14} />}
            {opt.label}
          </button>
        );
      })}
    </div>
  );
}

/* ---------- Badge ---------- */

interface BadgeProps {
  children: React.ReactNode;
  tone?: 'neutral' | 'solid' | 'ok' | 'warn' | 'err' | 'accent';
  darkSurface?: boolean;
  mono?: boolean;
}

export const Badge: React.FC<BadgeProps> = ({ children, tone = 'neutral', darkSurface = false, mono = false }) => {
  const map: Record<string, { bg: string; fg: string }> = {
    neutral: darkSurface
      ? { bg: 'rgba(255,255,255,0.1)', fg: 'rgba(255,255,255,0.82)' }
      : { bg: 'var(--ctl-base)', fg: 'var(--ink-2)' },
    solid: darkSurface ? { bg: '#fff', fg: '#111318' } : { bg: 'var(--accent)', fg: 'var(--accent-fg)' },
    accent: { bg: 'var(--accent-soft-strong)', fg: 'var(--accent-ink)' },
    ok: { bg: 'var(--ok-soft)', fg: 'var(--ok)' },
    warn: { bg: 'var(--warn-soft)', fg: 'var(--warn)' },
    err: { bg: 'var(--err-soft)', fg: 'var(--err)' },
  };
  const c = map[tone];
  return (
    <span
      className={`t-num inline-flex h-[20px] items-center rounded-full px-2 whitespace-nowrap ${mono ? 't-mono' : ''}`}
      style={{ background: c.bg, color: c.fg, fontSize: 11, fontWeight: 600, letterSpacing: '0.01em' }}
    >
      {children}
    </span>
  );
};

/* ---------- Setting rows ---------- */

interface SettingRowProps {
  label: string;
  meta?: string;
  description?: React.ReactNode;
  icon?: IconName;
  control: React.ReactNode;
  last?: boolean;
  /** The description is a path or code (mono, broken anywhere). */
  mono?: boolean;
  /** More words the settings search finds the row by (not shown). */
  words?: string;
}

/* data-setting / data-setting-desc / data-setting-words / data-setting-icon / data-setting-group feed the settings search (SettingsView), which reads them from every section. */
export const SettingRow: React.FC<SettingRowProps> = ({ label, meta, description, icon, control, last = false, mono = false, words }) => (
  <div className={`flex min-h-[56px] items-center justify-between gap-4 px-4 py-3 ${last ? '' : 'hairline-b'}`} data-setting={label} data-setting-desc={typeof description === 'string' && description ? description : undefined} data-setting-words={words} data-setting-icon={icon}>
    <div className="flex min-w-0 items-center gap-3">
      {icon && (
        <span className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full" style={{ background: 'var(--ctl-base)', color: 'var(--ink-2)' }}>
          <Icon name={icon} size={16} still />
        </span>
      )}
      <div className="min-w-0">
        <div className="flex items-center gap-2">
          <span className="t-base font-medium" style={{ color: 'var(--ink-1)' }}>
            {label}
          </span>
          {meta && (
            <span className="t-xs t-num" style={{ color: 'var(--ink-3)' }}>
              {meta}
            </span>
          )}
        </div>
        {description && (
          <div className={`t-xs mt-0.5 ${mono ? 't-mono break-all' : ''}`} style={{ color: 'var(--ink-3)' }}>
            {description}
          </div>
        )}
      </div>
    </div>
    <div className="shrink-0">{control}</div>
  </div>
);

export const SettingGroup: React.FC<{ title?: string; children: React.ReactNode; action?: React.ReactNode }> = ({ title, children, action }) => (
  <section className="space-y-2" data-setting-group={title || undefined}>
    {(title || action) && (
      <div className="flex items-center justify-between px-1">
        {title && (
          <h3 className="t-xs font-semibold tracking-[0.02em]" style={{ color: 'var(--ink-3)' }}>
            {title}
          </h3>
        )}
        {action}
      </div>
    )}
    <div className="card overflow-hidden">{children}</div>
  </section>
);

/* ---------- Text fields ---------- */

interface TextFieldProps extends Omit<React.InputHTMLAttributes<HTMLInputElement>, 'size'> {
  label?: string;
  hint?: React.ReactNode;
  invalid?: boolean;
  leading?: React.ReactNode;
  trailing?: React.ReactNode;
  mono?: boolean;
  containerClassName?: string;
}

export const TextField = forwardRef<HTMLInputElement, TextFieldProps>(function TextField(
  { label, hint, invalid, leading, trailing, mono, containerClassName = '', className = '', ...rest },
  ref,
) {
  return (
    <label className={`block ${containerClassName}`}>
      {label && <span className="field-label">{label}</span>}
      <span className="field" data-invalid={invalid ? 'true' : undefined}>
        {leading}
        <input ref={ref} spellCheck={false} autoComplete="off" className={`${mono ? 't-mono' : ''} ${className}`} {...rest} />
        {trailing}
      </span>
      {hint && <span className="field-hint block">{hint}</span>}
    </label>
  );
});

export const PasswordField = forwardRef<HTMLInputElement, Omit<TextFieldProps, 'type' | 'trailing'>>(function PasswordField(props, ref) {
  const t = useT();
  const [show, setShow] = useState(false);
  return (
    <TextField
      ref={ref}
      type={show ? 'text' : 'password'}
      trailing={
        <button
          type="button"
          tabIndex={-1}
          aria-label={show ? t('common.hidePassword') : t('common.showPassword')}
          data-tip={show ? t('common.hidePassword') : t('common.showPassword')}
          onClick={() => setShow((v) => !v)}
          className="flex h-6 w-6 items-center justify-center rounded-full"
          style={{ color: 'var(--ink-3)' }}
        >
          <Glyph name={show ? 'eye-off' : 'eye'} size={15} />
        </button>
      }
      {...props}
    />
  );
});

/* ---------- Range with accent fill ---------- */

export const Slider: React.FC<{
  value: number;
  min: number;
  max: number;
  step?: number;
  onChange: (v: number) => void;
  className?: string;
  ariaLabel: string;
}> = ({ value, min, max, step = 1, onChange, className = '', ariaLabel }) => {
  const pct = ((value - min) / (max - min)) * 100;
  return (
    <input
      type="range"
      aria-label={ariaLabel}
      min={min}
      max={max}
      step={step}
      value={value}
      onChange={(e) => onChange(Number(e.target.value))}
      className={`slider app-no-drag ${className}`}
      style={{ '--fill': `${pct}%` } as React.CSSProperties}
    />
  );
};

/* ---------- Empty state ---------- */

export const EmptyState: React.FC<{
  icon: IconName;
  title: string;
  description?: string;
  children?: React.ReactNode;
}> = ({ icon, title, description, children }) => (
  <div className="anim-page flex flex-col items-center justify-center gap-4 px-6 py-16 text-center">
    <div
      className="flex h-[76px] w-[76px] items-center justify-center rounded-full"
      style={{ background: 'var(--accent-soft)', color: 'var(--accent-ink)' }}
      data-kubai-trigger
    >
      <Icon name={icon} level="hero" size={38} />
    </div>
    <div className="space-y-1.5">
      <div className="t-lg font-semibold">{title}</div>
      {description && (
        <div className="t-base mx-auto max-w-[420px]" style={{ color: 'var(--ink-3)' }}>
          {description}
        </div>
      )}
    </div>
    {children && <div className="mt-1 flex flex-wrap items-center justify-center gap-2.5">{children}</div>}
  </div>
);
