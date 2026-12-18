import React from 'react';
import type { LocalProfile } from '../types/app';

/** The account's picture, else its emoji, else its initial. */
export const AccountAvatar: React.FC<{ profile: Pick<LocalProfile, 'avatar' | 'emoji' | 'initials' | 'name'>; size?: number }> = ({ profile, size = 32 }) => (
  <span
    className="account-avatar flex shrink-0 items-center justify-center overflow-hidden rounded-full font-semibold"
    style={{ width: size, height: size, fontSize: profile.emoji && !profile.avatar ? size * 0.56 : size * 0.4 }}
  >
    {profile.avatar ? (
      <img src={profile.avatar} alt="" draggable={false} className="h-full w-full object-cover" />
    ) : profile.emoji ? (
      <span style={{ lineHeight: 1 }}>{profile.emoji}</span>
    ) : (
      (profile.initials || profile.name || '?').slice(0, 1)
    )}
  </span>
);
