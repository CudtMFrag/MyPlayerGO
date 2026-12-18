import React, { useEffect, useRef } from 'react';
import type { AnalysisMode, HdrToneMappingSettings, MediaItem } from '../../types/app';
import { useT } from '../../i18n';

export interface LiveHdrTelemetry {
  framePeakNits: number;
  frameAvgNits: number;
  p3Percent: number;
  bt2020Percent: number;
  history: number[];
}

interface HdrVideoCanvasProps {
  media: MediaItem;
  playing: boolean;
  currentTimeSec: number;
  analysisMode: AnalysisMode;
  hdrMap: HdrToneMappingSettings;
  drawerOpen: boolean;
  onUpdateSplit: (pct: number) => void;
  onTelemetry: (t: LiveHdrTelemetry) => void;
}

function hexToRgb(hex: string): [number, number, number] {
  const clean = hex.replace('#', '');
  const num = parseInt(clean, 16);
  return [(num >> 16) & 255, (num >> 8) & 255, num & 255];
}

function falseColorForNits(nits: number): [number, number, number] {
  if (nits < 15) return [24, 28, 42];
  if (nits < 100) {
    const t = (nits - 15) / 85;
    const v = Math.round(45 + t * 90);
    return [v, v + 6, v + 14];
  }
  if (nits < 400) {
    const t = (nits - 100) / 300;
    return [Math.round(28 + t * 34), Math.round(156 + t * 64), Math.round(92 - t * 24)];
  }
  if (nits < 1000) {
    const t = (nits - 400) / 600;
    return [Math.round(212 + t * 38), Math.round(196 - t * 62), Math.round(42 - t * 22)];
  }
  if (nits < 2000) {
    const t = (nits - 1000) / 1000;
    return [242, Math.round(88 - t * 56), Math.round(36 + t * 44)];
  }
  return [246, 122, 232];
}

export const HdrVideoCanvas: React.FC<HdrVideoCanvasProps> = ({
  media,
  playing,
  currentTimeSec,
  analysisMode,
  hdrMap,
  drawerOpen,
  onUpdateSplit,
  onTelemetry,
}) => {
  const tr = useT();
  const canvasRef = useRef<HTMLCanvasElement | null>(null);
  const containerRef = useRef<HTMLDivElement | null>(null);
  const draggingSplitRef = useRef(false);
  const phaseRef = useRef(0);
  const historyRef = useRef<number[]>(Array.from({ length: 32 }, (_, i) => 420 + Math.sin(i * 0.4) * 140));
  const lastTelemetryRef = useRef(0);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;
    const ctx = canvas.getContext('2d', { willReadFrequently: true });
    if (!ctx) return;

    const W = 480;
    const H = 270;
    canvas.width = W;
    canvas.height = H;

    const baseRgb = hexToRgb(media.posterTheme.base);
    const midRgb = hexToRgb(media.posterTheme.mid);
    const accentRgb = hexToRgb(media.posterTheme.accent);
    const hiRgb = hexToRgb(media.posterTheme.highlight);

    let rafId = 0;

    const render = (now: number) => {
      if (playing) {
        phaseRef.current += 0.012;
      }
      const phase = phaseRef.current + currentTimeSec * 0.015;

      // 1. Paint base cinematic frame with high-nit light sources & rich saturated highlights
      const bg = ctx.createLinearGradient(0, 0, W, H);
      bg.addColorStop(0, media.posterTheme.base);
      bg.addColorStop(0.55, media.posterTheme.mid);
      bg.addColorStop(1, '#07080a');
      ctx.fillStyle = bg;
      ctx.fillRect(0, 0, W, H);

      // Moving primary high-nit specular sun / studio light
      const sunX = W * (0.64 + Math.sin(phase * 0.65) * 0.11);
      const sunY = H * (0.34 + Math.cos(phase * 0.45) * 0.06);
      const sunGrad = ctx.createRadialGradient(sunX, sunY, 4, sunX, sunY, 170);
      sunGrad.addColorStop(0, '#ffffff');
      sunGrad.addColorStop(0.14, media.posterTheme.highlight);
      sunGrad.addColorStop(0.42, media.posterTheme.accent);
      sunGrad.addColorStop(1, 'rgba(0,0,0,0)');
      ctx.fillStyle = sunGrad;
      ctx.fillRect(0, 0, W, H);

      // Secondary wide-gamut rim light
      const rimX = W * (0.24 + Math.cos(phase * 0.5) * 0.08);
      const rimY = H * 0.62;
      const rimGrad = ctx.createRadialGradient(rimX, rimY, 2, rimX, rimY, 130);
      rimGrad.addColorStop(0, media.posterTheme.accent);
      rimGrad.addColorStop(0.55, `rgba(${accentRgb[0]}, ${accentRgb[1]}, ${accentRgb[2]}, 0.25)`);
      rimGrad.addColorStop(1, 'rgba(0,0,0,0)');
      ctx.fillStyle = rimGrad;
      ctx.fillRect(0, 0, W, H);

      // Architectural silhouette geometry for crisp spatial depth
      ctx.fillStyle = `rgba(${baseRgb[0]}, ${baseRgb[1]}, ${baseRgb[2]}, 0.72)`;
      ctx.beginPath();
      ctx.moveTo(0, H * 0.72);
      ctx.quadraticCurveTo(W * 0.3, H * 0.62, W * 0.62, H * 0.7);
      ctx.quadraticCurveTo(W * 0.84, H * 0.75, W, H * 0.66);
      ctx.lineTo(W, H);
      ctx.lineTo(0, H);
      ctx.closePath();
      ctx.fill();

      // Organic elliptical specular reflection on ground (no hard rectangular box in false color)
      ctx.save();
      ctx.translate(sunX, H * 0.84);
      ctx.scale(2.1, 0.55);
      const streakGrad = ctx.createRadialGradient(0, 0, 4, 0, 0, 72);
      streakGrad.addColorStop(0, `rgba(${hiRgb[0]}, ${hiRgb[1]}, ${hiRgb[2]}, 0.36)`);
      streakGrad.addColorStop(0.5, `rgba(${midRgb[0]}, ${midRgb[1]}, ${midRgb[2]}, 0.14)`);
      streakGrad.addColorStop(1, 'rgba(0,0,0,0)');
      ctx.fillStyle = streakGrad;
      ctx.beginPath();
      ctx.arc(0, 0, 72, 0, Math.PI * 2);
      ctx.fill();
      ctx.restore();

      // Subtle atmospheric light beam
      ctx.save();
      ctx.globalCompositeOperation = 'screen';
      const beam = ctx.createLinearGradient(sunX - 40, 0, sunX - 110, H);
      beam.addColorStop(0, `rgba(${hiRgb[0]}, ${hiRgb[1]}, ${hiRgb[2]}, 0.22)`);
      beam.addColorStop(1, 'rgba(0,0,0,0)');
      ctx.fillStyle = beam;
      ctx.beginPath();
      ctx.moveTo(sunX - 24, 0);
      ctx.lineTo(sunX + 46, 0);
      ctx.lineTo(sunX - 36, H);
      ctx.lineTo(sunX - 130, H);
      ctx.closePath();
      ctx.fill();
      ctx.restore();

      // 2. Pixel-level Tone-Mapping / False-Color / Gamut Analysis Pass
      const img = ctx.getImageData(0, 0, W, H);
      const data = img.data;
      const splitX = Math.round((hdrMap.splitPosition / 100) * W);
      const maxSourceNits = Math.max(100, media.maxCll);

      // Algorithm response curve factors
      const algoGamma =
        hdrMap.algorithm === 'bt.2446a'
          ? 0.96
          : hdrMap.algorithm === 'spline'
            ? 0.9
            : hdrMap.algorithm === 'st2094-40'
              ? 1.02
              : hdrMap.algorithm === 'reinhard'
                ? 0.86
                : 1.18;
      const peakScale = Math.min(1.35, Math.max(0.58, Math.log10(hdrMap.targetPeak / 100 + 1) * 0.95));
      const contrastBoost = 1 + hdrMap.contrastRecovery * 0.35;

      let peakNits = 0;
      let sumNits = 0;
      let p3Hits = 0;
      let bt2020Hits = 0;
      const sampleStep = 4;
      let sampled = 0;

      for (let y = 0; y < H; y++) {
        for (let x = 0; x < W; x++) {
          const i = (y * W + x) * 4;
          const r = data[i] / 255;
          const g = data[i + 1] / 255;
          const b = data[i + 2] / 255;

          const luma = 0.2627 * r + 0.678 * g + 0.0593 * b;
          const estNits = Math.pow(luma, 2.2) * maxSourceNits * 1.15;

          if ((x & 3) === 0 && (y & 3) === 0) {
            sampled++;
            sumNits += estNits;
            if (estNits > peakNits) peakNits = estNits;
            const maxC = Math.max(r, g, b);
            const minC = Math.min(r, g, b);
            const sat = maxC > 0.02 ? (maxC - minC) / maxC : 0;
            if (sat > 0.42 && luma > 0.14) p3Hits++;
            if (sat > 0.62 && luma > 0.24) bt2020Hits++;
          }

          if (analysisMode === 'false-color') {
            const [fr, fg, fb] = falseColorForNits(estNits);
            data[i] = fr;
            data[i + 1] = fg;
            data[i + 2] = fb;
            continue;
          }

          if (analysisMode === 'gamut-warning') {
            const maxC = Math.max(r, g, b);
            const minC = Math.min(r, g, b);
            const sat = maxC > 0.02 ? (maxC - minC) / maxC : 0;
            if (sat > 0.62 && luma > 0.24) {
              data[i] = 240;
              data[i + 1] = 68;
              data[i + 2] = 212;
            } else if (sat > 0.44 && luma > 0.14) {
              data[i] = 56;
              data[i + 1] = 204;
              data[i + 2] = 228;
            } else {
              const gray = Math.round(luma * 110);
              data[i] = gray;
              data[i + 1] = gray;
              data[i + 2] = gray;
            }
            continue;
          }

          // Tone mapping visualization (either full frame or right half in A/B split)
          const applyMapped = !hdrMap.splitCompare || x >= splitX;
          if (applyMapped) {
            const tm = (c: number) => {
              let v = Math.pow(Math.max(0, c), algoGamma) * peakScale;
              if (hdrMap.algorithm === 'clip') {
                v = Math.min(1, v * 1.25);
              } else {
                v = v / (1 + v * (hdrMap.computePeak ? 0.28 : 0.42)) * 1.24;
              }
              v = (v - 0.5) * contrastBoost + 0.5;
              return Math.max(0, Math.min(255, Math.round(v * 255)));
            };
            data[i] = tm(r);
            data[i + 1] = tm(g);
            data[i + 2] = tm(b);
          } else {
            // Left half: raw unmapped clip reference
            const raw = (c: number) => Math.max(0, Math.min(255, Math.round(Math.pow(c, 0.85) * 295)));
            data[i] = raw(r);
            data[i + 1] = raw(g);
            data[i + 2] = raw(b);
          }
        }
      }

      ctx.putImageData(img, 0, 0);

      // Throttle telemetry callbacks to ~4 Hz
      if (now - lastTelemetryRef.current > 260) {
        lastTelemetryRef.current = now;
        const clampedPeak = Math.min(maxSourceNits, Math.round(peakNits));
        const avg = Math.round(sumNits / Math.max(1, sampled));
        const p3 = Math.min(98, Math.round((p3Hits / Math.max(1, sampled)) * 220 + (media.gamut === 'BT.2020' ? 38 : 12)));
        const bt2020 = media.gamut === 'BT.2020'
          ? Math.min(64, Math.round((bt2020Hits / Math.max(1, sampled)) * 180 + 14))
          : 0;
        const nextHist = [...historyRef.current.slice(1), clampedPeak];
        historyRef.current = nextHist;
        onTelemetry({
          framePeakNits: clampedPeak,
          frameAvgNits: avg,
          p3Percent: p3,
          bt2020Percent: bt2020,
          history: nextHist,
        });
      }

      void sampleStep;
      if (playing) {
        rafId = window.requestAnimationFrame(render);
      }
    };

    rafId = window.requestAnimationFrame(render);
    return () => window.cancelAnimationFrame(rafId);
  }, [media, playing, currentTimeSec, analysisMode, hdrMap, onTelemetry]);

  const handlePointerMove = (e: React.PointerEvent) => {
    if (!draggingSplitRef.current || !containerRef.current) return;
    const rect = containerRef.current.getBoundingClientRect();
    const pct = Math.max(10, Math.min(90, ((e.clientX - rect.left) / rect.width) * 100));
    onUpdateSplit(Math.round(pct));
  };

  return (
    <div
      ref={containerRef}
      onPointerMove={handlePointerMove}
      onPointerUp={() => {
        draggingSplitRef.current = false;
      }}
      onPointerLeave={() => {
        draggingSplitRef.current = false;
      }}
      className="relative h-full w-full overflow-hidden bg-black"
    >
      <canvas ref={canvasRef} className="block h-full w-full object-cover" />

      {/* A/B Split Compare Divider */}
      {hdrMap.splitCompare && analysisMode === 'off' && (
        <>
          <div
            className="pointer-events-none absolute top-[62px] left-4 z-20 px-2.5 py-1 t-xs text-white/92"
            style={{
              borderRadius: 'var(--radius-control)',
              background: 'rgba(15,16,20,0.72)',
              backdropFilter: 'blur(16px)',
              border: '0.5px solid rgba(255,255,255,0.16)',
            }}
          >
            {tr('player.canvas.originalSignal')}
          </div>
          <div
            className="ease-ui pointer-events-none absolute top-[62px] z-20 px-2.5 py-1 t-xs text-white/92"
            style={{
              right: drawerOpen ? '366px' : '16px',
              borderRadius: 'var(--radius-control)',
              background: 'rgba(15,16,20,0.72)',
              backdropFilter: 'blur(16px)',
              border: '0.5px solid rgba(255,255,255,0.16)',
            }}
          >
            {hdrMap.algorithm} / {hdrMap.targetPeak} nit
          </div>

          <div
            onPointerDown={(e) => {
              e.stopPropagation();
              draggingSplitRef.current = true;
            }}
            className="absolute inset-y-0 z-10 w-[20px] -translate-x-1/2 cursor-ew-resize"
            style={{ left: `${hdrMap.splitPosition}%` }}
          >
            <div className="mx-auto h-full w-[0.5px] bg-white/80" />
            <div
              className="absolute top-1/2 left-1/2 flex h-[28px] w-[28px] -translate-x-1/2 -translate-y-1/2 items-center justify-center rounded-full text-white"
              style={{
                background: 'rgba(15,16,20,0.78)',
                border: '0.5px solid rgba(255,255,255,0.4)',
              }}
            >
              <span className="t-xs t-mono">↔</span>
            </div>
          </div>
        </>
      )}

      {/* False color / gamut legend */}
      {analysisMode !== 'off' && (
        <div
          className="player-hud-glass pointer-events-none absolute bottom-[108px] left-4 z-10 flex items-center gap-3 px-3 py-1.5"
          style={{ borderRadius: 'var(--radius-card)' }}
        >
          {analysisMode === 'false-color' ? (
            <>
              <span className="t-xs font-medium text-white">{tr('player.canvas.falseColorLegend')}</span>
              {[
                { label: '0-100', color: '#6b7280' },
                { label: '100-400', color: '#22c55e' },
                { label: '400-1000', color: '#eab308' },
                { label: '1000-2000', color: '#ef4444' },
                { label: '2000+', color: '#f472b6' },
              ].map((s) => (
                <span key={s.label} className="t-xs t-num flex items-center gap-1 text-white/80">
                  <span
                    className="h-[8px] w-[8px] rounded-[2px]"
                    style={{ background: s.color }}
                  />
                  {s.label}
                </span>
              ))}
            </>
          ) : (
            <>
              <span className="t-xs font-medium text-white">{tr('player.canvas.gamutWarning')}</span>
              <span className="t-xs flex items-center gap-1 text-white/80">
                <span className="h-[8px] w-[8px] rounded-[2px] bg-[#6b7280]" />
                Rec.709
              </span>
              <span className="t-xs flex items-center gap-1 text-white/80">
                <span className="h-[8px] w-[8px] rounded-[2px] bg-[#38cce4]" />
                DCI-P3
              </span>
              <span className="t-xs flex items-center gap-1 text-white/80">
                <span className="h-[8px] w-[8px] rounded-[2px] bg-[#f044d4]" />
                BT.2020
              </span>
            </>
          )}
        </div>
      )}
    </div>
  );
};
