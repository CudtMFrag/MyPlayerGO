import React, { useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { useT } from '../i18n';
import { ACCENT_PRESETS, isValidHex, resolveAccent } from '../lib/accent';
import { Glyph } from './icons/Icon';
import { GlidePill, useGlideActive } from './ui/Glide';

/** Accent colour swatches; graphite (the app's neutral ink) is the default. */
export const AccentPicker: React.FC<{ compact?: boolean }> = ({ compact = false }) => {
  const t = useT();
  const { settings, updateSettings, resolvedTheme } = useApp();
  const current = settings.accent || 'graphite';
  const isCustom = !ACCENT_PRESETS.some((p) => p.id === current);
  const [hex, setHex] = useState(isCustom ? current : '#7c5cff');
  const gridRef = useRef<HTMLDivElement | null>(null);
  const glide = useGlideActive(gridRef, isCustom ? 'custom' : current, []);
  const preset = ACCENT_PRESETS.find((p) => p.id === current);

  return (
    <div className={compact ? 'p-2' : ''}>
      {compact && (
        <div className="mb-2.5 flex items-center justify-between px-0.5">
          <span className="t-xs font-semibold" style={{ color: 'var(--ink-3)' }}>
            {t('accent.title')}
          </span>
          <span className="t-xs" style={{ color: 'var(--ink-2)' }}>
            {preset ? preset.name : t('accent.custom')}
          </span>
        </div>
      )}
      <div ref={gridRef} className={`relative grid ${compact ? 'grid-cols-7 gap-2' : 'grid-cols-[repeat(13,minmax(0,1fr))] gap-2.5'}`}>
        <GlidePill
          {...glide}
          className="rounded-full"
          style={{ boxShadow: '0 0 0 2px var(--bg-raised), 0 0 0 3.5px var(--accent)', borderRadius: 9999 }}
        />
        {ACCENT_PRESETS.map((p) => {
          const color = resolveAccent(p.id, resolvedTheme);
          const on = p.id === current;
          return (
            <button
              key={p.id}
              type="button"
              data-glide={p.id}
              data-tip={p.id === 'graphite' ? t('accent.graphiteDefault') : p.name}
              aria-label={p.name}
              aria-pressed={on}
              onClick={() => updateSettings({ accent: p.id })}
              className="relative z-[1] flex aspect-square w-full items-center justify-center rounded-full"
              style={{
                background:
                  p.id === 'graphite'
                    ? `conic-gradient(from 210deg, ${color} 0 50%, ${resolvedTheme === 'dark' ? '#3a3c43' : '#c9cbd1'} 50% 100%)`
                    : color,
                boxShadow: 'inset 0 0 0 0.5px rgba(0,0,0,0.12)',
                transition: 'transform var(--dur-2) var(--ease-spring)',
                minWidth: 26,
              }}
              onMouseEnter={(e) => (e.currentTarget.style.transform = 'scale(1.1)')}
              onMouseLeave={(e) => (e.currentTarget.style.transform = '')}
            >
              {on && (
                <span style={{ color: p.id === 'graphite' ? (resolvedTheme === 'dark' ? '#111' : '#fff') : 'var(--accent-fg)' }} className="anim-pop">
                  <Glyph name="check" size={13} strokeWidth={2.4} />
                </span>
              )}
            </button>
          );
        })}
        <label
          data-glide="custom"
          data-tip={t('accent.customColor')}
          className="relative z-[1] flex aspect-square w-full cursor-default items-center justify-center overflow-hidden rounded-full"
          style={{
            background: isCustom ? resolveAccent(current, resolvedTheme) : 'conic-gradient(#ff5f5f, #ffcf3d, #4ade80, #38bdf8, #a78bfa, #f472b6, #ff5f5f)',
            boxShadow: 'inset 0 0 0 0.5px rgba(0,0,0,0.12)',
            minWidth: 26,
          }}
        >
          <input
            type="color"
            value={isValidHex(hex) ? (hex.startsWith('#') ? hex : `#${hex}`) : '#7c5cff'}
            onChange={(e) => {
              setHex(e.target.value);
              updateSettings({ accent: e.target.value });
            }}
            className="absolute inset-0 cursor-default opacity-0"
            aria-label={t('accent.customColor')}
          />
          {isCustom ? (
            <span style={{ color: 'var(--accent-fg)' }}>
              <Glyph name="check" size={13} strokeWidth={2.4} />
            </span>
          ) : (
            <span className="h-2.5 w-2.5 rounded-full bg-white/90" />
          )}
        </label>
      </div>
      {!compact && (
        <div className="mt-3 flex items-center gap-2">
          <span className="field h-8 w-[140px]">
            <span className="t-xs" style={{ color: 'var(--ink-3)' }}>
              HEX
            </span>
            <input
              className="t-mono t-xs"
              value={hex}
              onChange={(e) => {
                const v = e.target.value.trim();
                setHex(v);
                if (isValidHex(v)) updateSettings({ accent: v.startsWith('#') ? v : `#${v}` });
              }}
            />
          </span>
          <span className="t-xs" style={{ color: 'var(--ink-3)' }}>
            {t('accent.current', { name: preset ? preset.name : t('accent.custom') })}
          </span>
        </div>
      )}
    </div>
  );
};
