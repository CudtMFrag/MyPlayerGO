import React from 'react';

/** The critics' score mark: a red tomato with its green calyx (fresh,
 * 60% and up) or a green splat (rotten), drawn after the familiar marks. */
export const TomatoMark: React.FC<{ fresh: boolean; size?: number }> = ({ fresh, size = 16 }) =>
  fresh ? (
    <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true" style={{ flexShrink: 0, overflow: 'visible' }}>
      <defs>
        <radialGradient id="tm-fresh" cx="38%" cy="34%" r="75%">
          <stop offset="0" stopColor="#ff6a3d" />
          <stop offset="0.55" stopColor="#fa320a" />
          <stop offset="1" stopColor="#c41f06" />
        </radialGradient>
      </defs>
      <path d="M12 6.4c5.2 0 9.3 3.3 9.3 8.1 0 4.6-4.1 7.9-9.3 7.9s-9.3-3.3-9.3-7.9c0-4.8 4.1-8.1 9.3-8.1z" fill="url(#tm-fresh)" />
      <ellipse cx="7.6" cy="11.6" rx="2.3" ry="1.25" fill="#fff" opacity="0.38" transform="rotate(-28 7.6 11.6)" />
      <path
        d="M12 4.1l1.35 2.15 2.75-.75-1.5 2.25 2.65 1.15-2.85.35-.35 2.45L12 10l-2.05 1.7-.35-2.45-2.85-.35 2.65-1.15-1.5-2.25 2.75.75z"
        fill="#00912d"
        stroke="#00912d"
        strokeWidth="0.5"
        strokeLinejoin="round"
      />
      <path d="M12 4.6c.1-1.3.8-2.2 1.9-2.6" stroke="#00912d" strokeWidth="1.3" strokeLinecap="round" fill="none" />
    </svg>
  ) : (
    <svg width={size} height={size} viewBox="0 0 24 24" aria-hidden="true" style={{ flexShrink: 0, overflow: 'visible' }}>
      <defs>
        <radialGradient id="tm-rotten" cx="42%" cy="38%" r="70%">
          <stop offset="0" stopColor="#3ee07a" />
          <stop offset="0.6" stopColor="#0ac855" />
          <stop offset="1" stopColor="#079a41" />
        </radialGradient>
      </defs>
      <path
        d="M12 4.3c1.1 0 1.5 1.8 2.5 2.2 1.1.4 2.6-.9 3.5 0 .9.9-.5 2.3-.1 3.3.4 1.1 2.8 1.1 2.8 2.5s-2.3 1.4-2.6 2.5c-.3 1.1 1.2 2.6.3 3.5-1 1-2.4-.4-3.5 0-1.1.4-1.3 2.6-2.9 2.6s-1.8-2.2-2.9-2.6c-1.1-.4-2.6 1-3.5 0-.9-.9.7-2.4.3-3.5-.3-1.1-2.7-1.1-2.7-2.5s2.4-1.4 2.8-2.5c.4-1-1-2.4-.1-3.3.9-.9 2.4.4 3.5 0 1-.4 1.4-2.2 2.6-2.2z"
        fill="url(#tm-rotten)"
      />
      <ellipse cx="9.4" cy="10" rx="1.9" ry="1" fill="#fff" opacity="0.32" transform="rotate(-30 9.4 10)" />
      <circle cx="3.6" cy="6.2" r="1" fill="#0ac855" />
      <circle cx="20.6" cy="20" r="0.9" fill="#0ac855" />
      <circle cx="21.2" cy="6.4" r="0.65" fill="#0ac855" />
      <circle cx="4.2" cy="20.4" r="0.55" fill="#0ac855" />
    </svg>
  );
