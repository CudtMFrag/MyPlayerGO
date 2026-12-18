import React, { useEffect, useState } from 'react';
import { logoTone, logoToneCached, monogram, monogramHue, type IptvChannel, type LogoTone } from '../../lib/iptv';

/**
 * A channel's logo on its tile; without one (or when it fails to load), its
 * short name on a flat muted colour. `dark` draws for the player's dark
 * surfaces whatever the app theme. The tile follows the theme; a logo whose
 * ink would vanish on it (white marks on clear in the light theme, black
 * ones in the dark) gets a plate of the opposite tone (data-tone).
 */
export const ChannelLogo: React.FC<{ channel: Pick<IptvChannel, 'name' | 'logo'>; className?: string; pad?: string; dark?: boolean; textSize?: number }> = ({
  channel,
  className = '',
  pad = '14%',
  dark,
  textSize = 15,
}) => {
  const [failed, setFailed] = useState(false);
  const src = channel.logo && !failed ? channel.logo : '';
  const [tone, setTone] = useState<LogoTone | undefined>(() => (src ? logoToneCached(src) : undefined));
  useEffect(() => {
    if (!src) return;
    const kept = logoToneCached(src);
    if (kept !== undefined) {
      setTone(kept);
      return;
    }
    setTone(undefined);
    let alive = true;
    void logoTone(src).then((t) => alive && setTone(t));
    return () => {
      alive = false;
    };
  }, [src]);
  if (!src) {
    const hue = monogramHue(channel.name);
    return (
      <span
        className={`iptv-mono flex items-center justify-center overflow-hidden font-semibold tracking-[0.02em] select-none ${className}`}
        style={{ '--mono-h': hue, fontSize: textSize } as React.CSSProperties}
        aria-hidden="true"
      >
        {monogram(channel.name)}
      </span>
    );
  }
  return (
    <span className={`flex items-center justify-center overflow-hidden ${dark ? 'iptv-tile-dark' : 'iptv-tile'} ${className}`} data-tone={tone || undefined} style={{ padding: pad }}>
      <img src={src} alt="" draggable={false} loading="lazy" referrerPolicy="no-referrer" onError={() => setFailed(true)} className="iptv-logo h-full w-full object-contain" />
    </span>
  );
};
