import React from 'react';
import type { Feature } from '../lib/features';

/**
 * Feature badges in the manner of the formats' own marks, drawn in the
 * badge's colour (currentColor) so they sit on a backdrop or in the player:
 * the Dolby double-D before VISION / ATMOS / TrueHD / DIGITAL+, dts in its
 * heavy italic, HDR10+, IMAX, 4K, the frame's ratio. A light sweeps across a
 * badge under the pointer.
 */

/** The double-D's geometry, shared with the player's HDR splash. */
export const DOUBLE_D_VIEWBOX = '0 0 26 18';
export const DOUBLE_D_PATHS = ['M1 1h4.5a8 8 0 0 1 0 16H1z', 'M25 1h-4.5a8 8 0 0 0 0 16H25z'] as const;

export const DoubleD: React.FC<{ h: number }> = ({ h }) => (
  <svg width={(h * 26) / 18} height={h} viewBox={DOUBLE_D_VIEWBOX} aria-hidden="true" className="shrink-0">
    <path d={DOUBLE_D_PATHS[0]} fill="currentColor" />
    <path d={DOUBLE_D_PATHS[1]} fill="currentColor" />
  </svg>
);

const RatioMark: React.FC<{ h: number }> = ({ h }) => (
  <svg width={h * 1.5} height={h} viewBox="0 0 24 16" aria-hidden="true" className="shrink-0">
    <rect x="1" y="1" width="22" height="14" rx="2.5" fill="none" stroke="currentColor" strokeWidth="1.6" />
    <rect x="4" y="4.5" width="16" height="7" rx="1" fill="currentColor" opacity="0.55" />
  </svg>
);

export const FeatureBadge: React.FC<{ f: Feature; size?: 'sm' | 'md' }> = ({ f, size = 'md' }) => {
  const sm = size === 'sm';
  const markH = sm ? 9 : 11;
  let body: React.ReactNode;
  switch (f.kind) {
    case 'dv':
    case 'atmos':
    case 'truehd':
    case 'ddp':
    case 'dd':
      body = (
        <>
          <DoubleD h={markH} />
          <span className="fb-word fb-wide">{f.kind === 'dv' ? 'VISION' : f.kind === 'atmos' ? 'ATMOS' : f.kind === 'truehd' ? 'TrueHD' : f.kind === 'ddp' ? 'DIGITAL+' : 'DIGITAL'}</span>
        </>
      );
      break;
    case 'dtsx':
    case 'dtshd':
    case 'dts':
      body = (
        <>
          <span className="fb-dts">dts</span>
          {f.kind === 'dtsx' && <span className="fb-dts-x">:X</span>}
          {f.kind === 'dtshd' && <span className="fb-word">HD MA</span>}
        </>
      );
      break;
    case 'imax':
      body = <span className="fb-word fb-imax">IMAX</span>;
      break;
    case 'ratio':
      body = (
        <>
          <RatioMark h={markH} />
          <span className="fb-num">{f.label}</span>
        </>
      );
      break;
    case 'res':
      body = <span className="fb-res">{f.label}</span>;
      break;
    case 'hdr10plus':
    case 'hdr10':
    case 'hlg':
      body = <span className="fb-hdr">{f.label}</span>;
      break;
    default:
      body = <span className="fb-num">{f.label}</span>;
  }
  return (
    <span className="feature-badge" data-kind={f.kind} data-size={size} data-tip={f.title}>
      {body}
    </span>
  );
};

export const FeatureBadges: React.FC<{ features: Feature[]; size?: 'sm' | 'md'; className?: string }> = ({ features, size, className = '' }) => {
  if (!features.length) return null;
  return (
    <div className={`flex flex-wrap items-center gap-1.5 ${className}`}>
      {features.map((f) => (
        <FeatureBadge key={`${f.kind}-${f.label}`} f={f} size={size} />
      ))}
    </div>
  );
};
