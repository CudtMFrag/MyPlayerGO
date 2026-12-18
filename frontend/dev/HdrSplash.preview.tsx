import React, { useEffect, useState } from 'react';
import ReactDOM from 'react-dom/client';
import '../src/styles/fonts.css';
import '../src/index.css';
import { HdrSplash, hdrKind } from '../src/components/player/HdrSplash';

/**
 * Dev-only preview of the HDR splash (open
 * /dev/HdrSplash.preview.html on the Vite dev server).
 * URL params:
 *   t=<ms>      freeze every animation at that moment (default 1900, -1 = live)
 *   only=<fmt>  a single format, large, e.g. only=DV%20P7%20FEL
 *   demo=1      upgrade demo: HDR10, then DV P7 (with t: early, frozen t ms into the new plate)
 *   resume=<ms> another window started each show <ms> ago: the splashes join it there
 *               (frozen where they joined; past the life time they stay away)
 *   debug=1     list the frozen animations
 */

const q = new URLSearchParams(location.search);
const T = Number(q.get('t') ?? 1900);
const ONLY = q.get('only');
const DEMO = q.get('demo') === '1';
const RESUME = q.has('resume') ? Number(q.get('resume')) : null;

const FORMATS = ['DV P7 FEL', 'HDR10+', 'HDR10', 'HLG'];

// Start clean (the splash remembers what each playback showed); with resume,
// pretend another window started every show RESUME ms ago.
{
  const STORE = 'myplayergo.hdr-splash';
  localStorage.removeItem(STORE);
  if (RESUME !== null) {
    const rank = { hlg: 1, hdr10: 1, hdr10plus: 2, dv: 3 };
    const recs: Record<string, object> = {};
    const fmts = ONLY ? [ONLY] : FORMATS;
    const labels = ONLY ? ['bright', 'dark'] : null;
    for (const f of fmts) {
      const kind = hdrKind(f)!;
      for (const label of labels ?? [`${f} bright`, `${f} dark`, `${f} compact`]) recs[`k-${f}-${label}`] = { epoch: 0, rank: rank[kind], kind, format: f, mode: 'in', at: Date.now() - RESUME };
    }
    localStorage.setItem(STORE, JSON.stringify(recs));
  }
}

const BRIGHT: React.CSSProperties = {
  background: [
    'radial-gradient(circle at 86% 12%, #ffffff 0 7%, rgba(255,255,255,0.85) 12%, transparent 30%)',
    'linear-gradient(160deg, transparent 55%, rgba(120,140,165,0.35) 56%, transparent 70%)',
    'repeating-linear-gradient(100deg, rgba(160,180,200,0.18) 0 14px, transparent 14px 46px)',
    'linear-gradient(180deg, #d4e6f7 0%, #f1f6fc 40%, #ffffff 62%, #e6edf5 100%)',
  ].join(','),
};
const DARK: React.CSSProperties = {
  background: [
    'radial-gradient(circle at 80% 22%, #f3edcf 0 3%, rgba(243,237,207,0.22) 4.5%, transparent 12%)',
    'radial-gradient(1.5px 1.5px at 20% 30%, #fff, transparent), radial-gradient(1.5px 1.5px at 62% 18%, #fff, transparent), radial-gradient(1px 1px at 92% 40%, #fff, transparent), radial-gradient(1px 1px at 70% 8%, #fff, transparent)',
    'linear-gradient(170deg, transparent 62%, #05070d 63%)',
    'linear-gradient(180deg, #040712 0%, #0b1530 55%, #18233a 100%)',
  ].join(','),
};

const Frame: React.FC<{ bg: React.CSSProperties; w: number; h: number; format: string; compact?: boolean; label: string }> = ({ bg, w, h, format, compact, label }) => (
  <div style={{ position: 'relative', width: w, height: h, borderRadius: 10, overflow: 'hidden', ...bg }}>
    <span style={{ position: 'absolute', left: 12, bottom: 10, font: '600 11px var(--font-sans)', color: 'rgba(128,128,128,0.9)' }}>{label}</span>
    <HdrSplash format={format} playKey={`k-${format}-${label}`} compact={compact} />
  </div>
);

const Demo: React.FC = () => {
  const [fmt, setFmt] = useState('HDR10');
  // With t: upgrade early, then freeze the upgraded plate t ms into its life.
  const frozen = T >= 0 && q.has('t');
  useEffect(() => {
    const t = setTimeout(() => setFmt('DV P7'), frozen ? 400 : 1500);
    const u = setTimeout(() => setFmt('DV P7 FEL'), frozen ? 600 : 1900);
    const v = frozen
      ? setTimeout(() => document.getAnimations().forEach((a) => (a.pause(), (a.currentTime = T))), 900)
      : 0;
    return () => {
      clearTimeout(t);
      clearTimeout(u);
      clearTimeout(v);
    };
  }, [frozen]);
  return (
    <div style={{ position: 'relative', width: 900, height: 420, ...DARK }}>
      <HdrSplash format={fmt} playKey="demo" />
    </div>
  );
};

const Preview: React.FC = () => {
  useEffect(() => {
    if (T < 0 || DEMO) return;
    const id = setTimeout(() => {
      const all = document.getAnimations();
      all.forEach((a) => {
        a.pause();
        if (RESUME === null) a.currentTime = T;
      });
      if (q.get('debug')) {
        const pre = document.createElement('pre');
        pre.id = 'anim-debug';
        pre.style.cssText = 'position:fixed;left:16px;bottom:8px;z-index:9999;color:#9f9;font:11px monospace;margin:0';
        pre.textContent = all.map((a) => `${(a as CSSAnimation).animationName} ${a.currentTime} ${a.playState}`).join('\n');
        document.body.appendChild(pre);
      }
    }, 80);
    return () => clearTimeout(id);
  }, []);
  if (DEMO) return <Demo />;
  if (ONLY) {
    return (
      <div style={{ display: 'flex', flexDirection: 'column', gap: 16, padding: 16 }}>
        <Frame bg={BRIGHT} w={760} h={240} format={ONLY} label="bright" />
        <Frame bg={DARK} w={760} h={240} format={ONLY} label="dark" />
      </div>
    );
  }
  return (
    <div style={{ display: 'grid', gridTemplateColumns: '620px 620px 380px', gap: 16, padding: 16 }}>
      {FORMATS.map((f) => (
        <React.Fragment key={f}>
          <Frame bg={BRIGHT} w={620} h={190} format={f} label={`${f} bright`} />
          <Frame bg={DARK} w={620} h={190} format={f} label={`${f} dark`} />
          <Frame bg={f === 'HDR10' || f === 'HLG' ? BRIGHT : DARK} w={380} h={190} format={f} compact label={`${f} compact`} />
        </React.Fragment>
      ))}
    </div>
  );
};

ReactDOM.createRoot(document.getElementById('root')!).render(<Preview />);
