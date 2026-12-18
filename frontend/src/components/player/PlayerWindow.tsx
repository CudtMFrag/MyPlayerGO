import React, { useCallback, useState } from 'react';
import { useApp } from '../../context/AppStore';
import { HdrVideoCanvas, type LiveHdrTelemetry } from './HdrVideoCanvas';
import { PlayerChrome } from './PlayerChrome';
import { useSimPlayer } from './usePlayer';
import { accentVars } from '../../lib/accent';
import { isAudioPath } from './MusicStage';

/** The player in the browser preview, simulating mpv with a canvas. */
export const PlayerWindow: React.FC = () => {
  const app = useApp();
  const { player, activeMedia } = app;
  const [, setTelemetry] = useState<LiveHdrTelemetry | null>(null);
  const onTelemetry = useCallback((t: LiveHdrTelemetry) => setTelemetry(t), []);
  if (!player || !activeMedia) return null;
  return <SimPlayer onTelemetry={onTelemetry} />;
};

const SimPlayer: React.FC<{ onTelemetry: (t: LiveHdrTelemetry) => void }> = ({ onTelemetry }) => {
  const app = useApp();
  const player = app.player!;
  const media = app.activeMedia!;
  const ctl = useSimPlayer({
    player,
    media,
    updatePlayer: app.updatePlayer,
    closePlayer: app.closePlayer,
    subStyle: app.subtitleStyle,
    hdrMap: app.hdrMap,
    updateSubtitleStyle: app.updateSubtitleStyle,
    updateHdrMap: app.updateHdrMap,
    saveSub: app.saveSubtitleStyleAsDefault,
    saveHdr: app.saveHdrMapAsDefault,
    setAnalysisMode: app.setAnalysisMode,
  });
  const sub = media.subtitleTracks.find((t) => t.id === player.subtitleTrackId);
  const style = app.subtitleStyle;

  // A music file has no picture: the chrome shows the turntable.
  const video = isAudioPath(media.path) ? null : (
    <div className="absolute inset-0">
      <HdrVideoCanvas
        media={media}
        playing={player.playing}
        currentTimeSec={player.currentTimeSec}
        analysisMode={player.analysisMode}
        hdrMap={app.hdrMap}
        drawerOpen={false}
        onUpdateSplit={(splitPosition) => app.updateHdrMap({ splitPosition })}
        onTelemetry={onTelemetry}
      />
      {sub && media.sampleDialogue.main && (
        <div className="pointer-events-none absolute inset-x-0 flex justify-center px-10 text-center" style={{ top: `${style.verticalPos}%`, transform: 'translateY(-100%)' }}>
          <div
            style={{
              transform: `scale(${style.scaleX / 100}, ${style.scaleY / 100})`,
              transformOrigin: 'center bottom',
              fontSize: `${Math.round(style.fontSize * 0.56)}px`,
              lineHeight: 1.35,
              letterSpacing: `${style.letterSpacing}px`,
              fontWeight: 500,
              color: '#fff',
              textShadow: `0 1px ${style.outlineWidth * 2}px rgba(0,0,0,0.92), 0 0 ${style.outlineWidth}px rgba(0,0,0,0.95)`,
            }}
          >
            <div>{media.sampleDialogue.main}</div>
            <div style={{ fontSize: '0.72em', opacity: 0.86, marginTop: 2 }}>{media.sampleDialogue.secondary}</div>
          </div>
        </div>
      )}
    </div>
  );

  return (
    <div className="h-full w-full" style={accentVars(app.settings.accent || 'graphite', 'dark') as React.CSSProperties}>
      <PlayerChrome ctl={ctl} surface="sim" video={video} />
    </div>
  );
};
