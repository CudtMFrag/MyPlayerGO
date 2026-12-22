import React, { useId } from 'react';
import { Icon } from './icons/Icon';
import { PROTOCOLS, protocolMeta } from '../lib/servers';
import { driveMeta } from '../lib/drives';
import { DriveMark } from './DrivePicker';
import type { ProtocolType } from '../types/app';

/*
 * Jellyfin's icon is from the Jellyfin project (jellyfin-ux branding),
 * licensed CC BY-SA 4.0, copyright the Jellyfin contributors. Emby's is the
 * Emby logo mark and Plex's chevron, used to name the server type.
 */

const JellyfinMark: React.FC<{ size: number }> = ({ size }) => {
  const id = useId().replace(/:/g, '');
  return (
    <svg width={size} height={size} viewBox="0 0 512 512" aria-hidden="true">
      <defs>
        <linearGradient id={`jf-${id}`} gradientUnits="userSpaceOnUse" x1="110.25" y1="213.3" x2="496.14" y2="436.09">
          <stop offset="0" stopColor="#AA5CC3" />
          <stop offset="1" stopColor="#00A4DC" />
        </linearGradient>
      </defs>
      <path d="M256,201.6c-20.4,0-86.2,119.3-76.2,139.4s142.5,19.9,152.4,0S276.5,201.6,256,201.6z" fill={`url(#jf-${id})`} />
      <path
        d="M256,23.3c-61.6,0-259.8,359.4-229.6,420.1s429.3,60,459.2,0S317.6,23.3,256,23.3z M406.5,390.8c-19.6,39.3-281.1,39.8-300.9,0s110.1-275.3,150.4-275.3S426.1,351.4,406.5,390.8z"
        fill={`url(#jf-${id})`}
      />
    </svg>
  );
};

const EmbyMark: React.FC<{ size: number }> = ({ size }) => (
  <svg width={size} height={size} viewBox="0 0 512 512" aria-hidden="true">
    <path d="m97.1 229.4 26.5 26.5L0 379.5l132.4 132.4 26.5-26.5L282.5 609l141.2-141.2-26.5-26.5L512 326.5 379.6 194.1l-26.5 26.5L229.5 97z" fill="#52B54B" transform="translate(0 -97)" />
    <path d="M196.8 351.2v-193L366 254.7 281.4 303z" fill="#fff" />
  </svg>
);

const PlexMark: React.FC<{ size: number }> = ({ size }) => (
  <svg width={size} height={size} viewBox="0 0 512 512" aria-hidden="true">
    <path d="M128 40h132l124 216-124 216H128l124-216z" fill="#E5A00D" />
  </svg>
);

/** A server type's mark (serverType): Jellyfin's, Emby's and Plex's own logos, else MyPlayerGO's icon. */
export const ServerLogo: React.FC<{ protocol: ProtocolType | string; size?: number; still?: boolean }> = ({ protocol, size = 18, still }) => {
  if (protocol === 'Jellyfin') return <JellyfinMark size={size} />;
  if (protocol === 'Emby') return <EmbyMark size={size} />;
  if (protocol === 'Plex') return <PlexMark size={size} />;
  const drive = PROTOCOLS.some((p) => p.id === protocol) ? null : driveMeta(protocol);
  if (drive?.logo) return <DriveMark drive={drive} size={size} />;
  const meta = protocolMeta(protocol as ProtocolType);
  return (
    <span style={{ color: meta.hue, display: 'inline-flex' }}>
      <Icon name={meta.icon} size={size} still={still} />
    </span>
  );
};

/** The logo in its round tile (server cards, the editor). */
export const ServerLogoTile: React.FC<{ protocol: ProtocolType | string; size?: number }> = ({ protocol, size = 44 }) => {
  const meta = protocolMeta(protocol as ProtocolType);
  if (protocol !== '本地' && !PROTOCOLS.some((p) => p.id === protocol)) return <DriveMark drive={driveMeta(protocol)} size={size} />;
  const brand = protocol === 'Jellyfin' || protocol === 'Emby' || protocol === 'Plex';
  return (
    <span className="flex shrink-0 items-center justify-center rounded-full" style={{ width: size, height: size, background: brand ? 'var(--bg-canvas)' : `${meta.hue}1c`, boxShadow: brand ? 'inset 0 0 0 0.5px var(--line)' : undefined, color: meta.hue }}>
      {brand ? <ServerLogo protocol={protocol} size={Math.round(size * 0.56)} /> : <Icon name={meta.icon} level="hero" size={Math.round(size * 0.56)} />}
    </span>
  );
};
