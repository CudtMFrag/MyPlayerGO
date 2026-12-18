import React, { useMemo, useState } from 'react';
import ReactDOM from 'react-dom/client';
import '../src/styles/fonts.css';
import '../src/index.css';
import { PlayerChrome } from '../src/components/player/PlayerChrome';
import { useSimPlayer } from '../src/components/player/usePlayer';
import { HdrVideoCanvas } from '../src/components/player/HdrVideoCanvas';
import { DEFAULT_HDR_MAP, DEFAULT_SUBTITLE_STYLE, INITIAL_MEDIA } from '../src/data/mockData';
import { setLocale } from '../src/i18n';
import { accentVars } from '../src/lib/accent';
import { useMockLive } from '../src/lib/iptv';
import type { PlayerSession } from '../src/types/app';

/**
 * Dev-only preview of the player on a live channel (open
 * /dev/LivePlayer.preview.html on the Vite dev server).
 * URL params:
 *   ch=<mock channel id>   the channel (default mock-101; mock-24 has no guide)
 *   fs=1                   full-screen layout
 *   card=channels          open the channel card
 *   lang=en-US             English
 */

const q = new URLSearchParams(location.search);
const CH = q.get('ch') || 'mock-101';
if (q.get('lang')) setLocale(q.get('lang'));

const SESSION: PlayerSession = {
  mediaId: INITIAL_MEDIA[0].id,
  standalone: false,
  playing: true,
  currentTimeSec: 1200,
  durationSec: INITIAL_MEDIA[0].durationSec,
  volume: 80,
  muted: false,
  playbackRate: 1,
  audioTrackId: INITIAL_MEDIA[0].audioTracks[0]?.id ?? '',
  subtitleTrackId: '',
  audioDelayMs: 0,
  audioDevice: '',
  audioDevices: [],
  audioPassthrough: false,
  analysisMode: 'off',
  showTelemetryCard: false,
  showBlurayMenu: false,
  activeDrawerTab: null,
};

const Preview: React.FC = () => {
  const media = INITIAL_MEDIA[0];
  const [player, setPlayer] = useState<PlayerSession>(SESSION);
  const live = useMockLive();
  const ch = live.channels.find((c) => c.id === CH) ?? live.channels[0];
  const sim = useSimPlayer({
    player,
    media,
    updatePlayer: (p) => setPlayer((cur) => ({ ...cur, ...p })),
    closePlayer: () => {},
    subStyle: DEFAULT_SUBTITLE_STYLE,
    hdrMap: DEFAULT_HDR_MAP,
    updateSubtitleStyle: () => {},
    updateHdrMap: () => {},
    saveSub: () => {},
    saveHdr: () => {},
    setAnalysisMode: () => {},
  });
  const ctl = useMemo(
    () => ({
      ...sim,
      snap: { ...sim.snap, live: true, channelId: ch.id, title: ch.name, duration: 0, chapters: [], hdrFormat: 'SDR', videoCodec: 'H.264', videoWidth: 1920, videoHeight: 1080 },
      win: { ...sim.win, fullscreen: q.get('fs') === '1' || sim.win.fullscreen },
    }),
    [sim, ch],
  );
  return (
    <div className="h-screen w-screen" style={accentVars('graphite', 'dark') as React.CSSProperties}>
      <PlayerChrome
        ctl={ctl}
        surface="sim"
        video={
          <div className="absolute inset-0">
            <HdrVideoCanvas media={{ ...media, hdrFormat: 'SDR' }} playing currentTimeSec={1200} analysisMode="off" hdrMap={DEFAULT_HDR_MAP} drawerOpen={false} onUpdateSplit={() => {}} onTelemetry={() => {}} />
          </div>
        }
      />
    </div>
  );
};

ReactDOM.createRoot(document.getElementById('root')!).render(<Preview />);

// Open the channel card once the bar is laid out.
if (q.get('card')) {
  window.setTimeout(() => document.querySelector<HTMLElement>(`[data-card="${q.get('card')}"]`)?.click(), 600);
}
