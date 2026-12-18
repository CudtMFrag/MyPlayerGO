import React from 'react';
import { KUBAI, type KubaiName } from './registry';

/**
 * Icon levels — MyPlayerGO uses Kubai icons in three distinct voices:
 *
 *   nav     Level 1 — places & identity (sidebar, page heroes, protocol
 *           cards): Kubai's layered standard icons, tinted with the accent
 *           when selected.
 *   action  Level 2 — commands inside round buttons and toolbars: Kubai's
 *           duotone icons, a quiet base under a solid mark.
 *   glyph   Level 3 — tiny affordances inside text and fields (close,
 *           chevrons, check): hairline strokes, no motion, never compete.
 *
 * Every Kubai icon moves when its button is hovered (data-kubai-trigger).
 */
export type IconLevel = 'nav' | 'action' | 'hero';

export type IconName = KubaiName;

interface IconProps {
  name: IconName;
  level?: IconLevel;
  size?: number;
  color?: string;
  active?: boolean;
  className?: string;
  /** Animate on hover of the nearest [data-kubai-trigger] (default) or not. */
  still?: boolean;
}

/**
 * The icon style of a subtree: 'line' draws Kubai's line icons (the
 * player's controls, over the picture), 'auto' the levels above.
 */
export const IconStyleContext = React.createContext<'auto' | 'line'>('auto');

export const Icon: React.FC<IconProps> = ({
  name,
  level = 'action',
  size,
  color,
  active,
  className = '',
  still = false,
}) => {
  const style = React.useContext(IconStyleContext);
  const entry = KUBAI[name];
  if (!entry) return null;
  const px = size ?? (level === 'hero' ? 32 : level === 'nav' ? 19 : 17);
  if (style === 'line' && entry.l) {
    const Line = entry.l;
    return (
      <Line
        size={px}
        color={color}
        strokeWidth={1.75}
        trigger={still ? 'none' : 'parent'}
        active={active}
        className={`k-icon k-line ${className}`}
        style={{ display: 'block', flexShrink: 0 }}
      />
    );
  }
  const wantStd = level === 'nav' || level === 'hero';
  const Comp = (wantStd ? entry.s ?? entry.d : entry.d ?? entry.s ?? entry.l)!;
  const isDuo = Comp === entry.d;
  return (
    <Comp
      size={px}
      color={color}
      trigger={still ? 'none' : 'parent'}
      active={active}
      className={`k-icon ${isDuo ? 'k-duo' : 'k-std'} ${className}`}
      style={{ display: 'block', flexShrink: 0 }}
    />
  );
};

/* ---------- Level 3: hairline glyphs ---------- */

export type GlyphName =
  | 'x'
  | 'plus'
  | 'minus'
  | 'check'
  | 'chevron-left'
  | 'chevron-right'
  | 'chevron-down'
  | 'chevron-up'
  | 'arrow-left'
  | 'arrow-right'
  | 'arrow-up-right'
  | 'arrow-up'
  | 'arrow-down'
  | 'dot'
  | 'more'
  | 'restore'
  | 'square'
  | 'dash'
  | 'search'
  | 'copy'
  | 'eye'
  | 'eye-off'
  | 'grip'
  | 'play';

const GLYPHS: Record<GlyphName, React.ReactNode> = {
  x: <path d="M5 5l10 10M15 5L5 15" />,
  plus: <path d="M10 4.5v11M4.5 10h11" />,
  minus: <path d="M4.5 10h11" />,
  check: <path d="M4.5 10.5l3.6 3.5 7.4-8" />,
  'chevron-left': <path d="M12 4.5L6.5 10l5.5 5.5" />,
  'chevron-right': <path d="M8 4.5l5.5 5.5L8 15.5" />,
  'chevron-down': <path d="M4.5 8l5.5 5.5L15.5 8" />,
  'chevron-up': <path d="M4.5 12.5L10 7l5.5 5.5" />,
  'arrow-left': <path d="M16 10H4.5M9.5 5L4.5 10l5 5" />,
  'arrow-right': <path d="M4 10h11.5M10.5 5l5 5-5 5" />,
  'arrow-up-right': <path d="M6 14L14 6M7.5 6H14v6.5" />,
  'arrow-up': <path d="M10 15.5V4.5M5.5 9l4.5-4.5L14.5 9" />,
  'arrow-down': <path d="M10 4.5v11M5.5 11l4.5 4.5 4.5-4.5" />,
  dot: <circle cx="10" cy="10" r="2.6" fill="currentColor" stroke="none" />,
  more: (
    <g fill="currentColor" stroke="none">
      <circle cx="4.5" cy="10" r="1.5" />
      <circle cx="10" cy="10" r="1.5" />
      <circle cx="15.5" cy="10" r="1.5" />
    </g>
  ),
  restore: <path d="M7 4.5h8.5V13M4.5 7.5h8v8h-8z" />,
  square: <rect x="4.5" y="4.5" width="11" height="11" rx="1.5" />,
  dash: <path d="M4.5 10h11" />,
  search: <path d="M9 15a6 6 0 1 0 0-12 6 6 0 0 0 0 12zM13.5 13.5L17 17" />,
  copy: <path d="M7 7V4.5h8.5V13H13M4.5 7h8.5v8.5H4.5z" />,
  eye: (
    <>
      <path d="M2.5 10s2.8-5.2 7.5-5.2 7.5 5.2 7.5 5.2-2.8 5.2-7.5 5.2S2.5 10 2.5 10z" />
      <circle cx="10" cy="10" r="2.2" />
    </>
  ),
  'eye-off': (
    <>
      <path d="M3.5 3.5l13 13M8.2 5.1A7.7 7.7 0 0 1 10 4.8c4.7 0 7.5 5.2 7.5 5.2a13 13 0 0 1-2.2 2.9M12 14.8a7 7 0 0 1-2 .4C5.3 15.2 2.5 10 2.5 10a12.6 12.6 0 0 1 2.6-3.2" />
    </>
  ),
  play: <path d="M6.5 4.6v10.8c0 .5.5.8.9.5l8.1-5.4a.6.6 0 0 0 0-1L7.4 4.1c-.4-.3-.9 0-.9.5z" fill="currentColor" stroke="none" />,
  grip: (
    <g fill="currentColor" stroke="none">
      <circle cx="7.5" cy="6" r="1.2" />
      <circle cx="12.5" cy="6" r="1.2" />
      <circle cx="7.5" cy="10" r="1.2" />
      <circle cx="12.5" cy="10" r="1.2" />
      <circle cx="7.5" cy="14" r="1.2" />
      <circle cx="12.5" cy="14" r="1.2" />
    </g>
  ),
};

export const Glyph: React.FC<{
  name: GlyphName;
  size?: number;
  strokeWidth?: number;
  className?: string;
}> = ({ name, size = 14, strokeWidth = 1.6, className = '' }) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 20 20"
    fill="none"
    stroke="currentColor"
    strokeWidth={strokeWidth}
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
    className={`block shrink-0 ${className}`}
  >
    {GLYPHS[name]}
  </svg>
);
