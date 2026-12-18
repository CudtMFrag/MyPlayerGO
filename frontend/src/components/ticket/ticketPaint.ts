import { formatRuntime, getLocale, t, type Locale } from '../../i18n';
import { encodeQR } from './qr';
import { countsFor, seatOf, type Ticket } from './ticketModel';
import logoUrl from '../../assets/brand/logo-light.png';

/*
 * Draws a 观影票根 in the anatomy of an Apple Wallet boarding pass: a header
 * strip (the app's mark and name as the airline's, the film's logo or
 * title, the seat), the primary fields (开场 →
 * 散场, the way a boarding pass shows FROM → TO), the poster beside the
 * secondary fields, an optional rating and review, the code in a white
 * box, then a perforation and the 入场券 stub. The pass and the stub are
 * two canvases (the stub tears off); the same code renders the PNG, so
 * the export is the pass on screen.
 */

export const PASS_W = 360;
export const STUB_H = 62;
const PAD = 20;
const RADIUS = 16;
const NOTCH = 11;
const HOLE = 2.4;
const HOLE_GAP = 10;
const FONT = '"MPG Latin", "MPG CJK", "Microsoft YaHei UI", system-ui, sans-serif';
/** The header: the app's row, then the film (its logo or its title). Its
 * text ends by y 91 (a logo's subtitle baseline is at most 88). */
export const PASS_HEAD = 104;
/** How far everything under the header sits below where it was laid out. */
const SHIFT = PASS_HEAD - 70;
/** How much of a pass shows in a wallet stack: the header and the empty
 * paper under it, so the next pass's edge never cuts through text (15 px
 * below the header's last line, 20 px above the 开场 labels at 126). */
export const PASS_PEEK = 106;
/** Down to the 开场 → 散场 row's dates (the wallet's front pass shows this much). */
export const PASS_PRIMARY = 186 + SHIFT;
const BRAND = 'MyPlayerGO';

export interface PassField {
  label: string;
  value: string;
  /** Takes the whole row. */
  wide?: boolean;
}

/** Everything a pass shows, as text. */
export interface PassView {
  title: string;
  sub: string;
  seatLabel: string;
  seat: string;
  startLabel: string;
  endLabel: string;
  start: string;
  end: string;
  startSub: string;
  endSub: string;
  fields: PassField[];
  rating: number;
  review: string;
  code: string;
  alt: string;
  stubLabel: string;
  stubTitle: string;
  stubDate: string;
  stubNo: string;
  color: string;
  ink: 'light' | 'dark';
}

/* ---------- Colour ---------- */

function hexToRgb(hex: string): [number, number, number] {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex.trim());
  if (!m) return [52, 54, 58];
  const n = parseInt(m[1], 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function rgbToHex(r: number, g: number, b: number): string {
  return `#${[r, g, b].map((v) => Math.round(Math.max(0, Math.min(255, v))).toString(16).padStart(2, '0')).join('')}`;
}

function rgbToHsl(r: number, g: number, b: number): [number, number, number] {
  r /= 255;
  g /= 255;
  b /= 255;
  const mx = Math.max(r, g, b);
  const mn = Math.min(r, g, b);
  const l = (mx + mn) / 2;
  if (mx === mn) return [0, 0, l];
  const d = mx - mn;
  const s = l > 0.5 ? d / (2 - mx - mn) : d / (mx + mn);
  let h = mx === r ? (g - b) / d + (g < b ? 6 : 0) : mx === g ? (b - r) / d + 2 : (r - g) / d + 4;
  h /= 6;
  return [h, s, l];
}

function hslToRgb(h: number, s: number, l: number): [number, number, number] {
  if (s === 0) return [l * 255, l * 255, l * 255];
  const q = l < 0.5 ? l * (1 + s) : l + s - l * s;
  const p = 2 * l - q;
  const f = (t: number) => {
    if (t < 0) t += 1;
    if (t > 1) t -= 1;
    if (t < 1 / 6) return p + (q - p) * 6 * t;
    if (t < 1 / 2) return q;
    if (t < 2 / 3) return p + (q - p) * (2 / 3 - t) * 6;
    return p;
  };
  return [f(h + 1 / 3) * 255, f(h) * 255, f(h - 1 / 3) * 255];
}

function luminance([r, g, b]: [number, number, number]): number {
  const c = (v: number) => {
    v /= 255;
    return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  };
  return 0.2126 * c(r) + 0.7152 * c(g) + 0.0722 * c(b);
}

/** Light or dark text on a colour, whichever has the higher contrast. */
export function inkFor(hex: string): 'light' | 'dark' {
  const L = luminance(hexToRgb(hex));
  const onWhite = 1.05 / (L + 0.05);
  const onDark = (L + 0.05) / (luminance([22, 23, 26]) + 0.05);
  // A slight lean to white text: the Wallet look on mid tones.
  return onWhite * 1.25 >= onDark ? 'light' : 'dark';
}

/**
 * The pass colour of a poster: its dominant hue (frequent and saturated
 * colours weigh most, near-black and near-white barely), settled into a
 * calm range so text stays legible and the pass looks printed, not neon.
 */
export function dominantColor(img: HTMLImageElement): string | null {
  try {
    const w = 40;
    const h = Math.max(1, Math.round((img.naturalHeight / Math.max(1, img.naturalWidth)) * w));
    const c = document.createElement('canvas');
    c.width = w;
    c.height = h;
    const ctx = c.getContext('2d', { willReadFrequently: true });
    if (!ctx) return null;
    ctx.drawImage(img, 0, 0, w, h);
    const px = ctx.getImageData(0, 0, w, h).data;
    // Colourfulness is chroma (max - min), not HSL saturation, which calls
    // a pale cream "saturated".
    const bins = new Map<number, { n: number; r: number; g: number; b: number }>();
    for (let i = 0; i < px.length; i += 4) {
      const [r, g, b] = [px[i], px[i + 1], px[i + 2]];
      const [hh, , ll] = rgbToHsl(r, g, b);
      if (ll < 0.06 || ll > 0.96) continue;
      const chroma = (Math.max(r, g, b) - Math.min(r, g, b)) / 255;
      const key = chroma < 0.1 ? 100 + Math.min(3, Math.floor(ll * 4)) : Math.floor(hh * 18) * 4 + Math.min(3, Math.floor(ll * 4));
      const weight = (0.3 + chroma * 2) * Math.max(0.2, 1 - Math.abs(ll - 0.5) * 1.3);
      const bin = bins.get(key) ?? { n: 0, r: 0, g: 0, b: 0 };
      bin.n += weight;
      bin.r += r * weight;
      bin.g += g * weight;
      bin.b += b * weight;
      bins.set(key, bin);
    }
    let best: { n: number; r: number; g: number; b: number } | null = null;
    for (const v of bins.values()) if (!best || v.n > best.n) best = v;
    if (!best) return null;
    const [br, bg, bb] = [best.r / best.n, best.g / best.n, best.b / best.n];
    const chroma = (Math.max(br, bg, bb) - Math.min(br, bg, bb)) / 255;
    let [hh, ss, ll] = rgbToHsl(br, bg, bb);
    if (chroma >= 0.16) {
      // A colour: deep enough for white text, never neon.
      ss = Math.min(Math.max(ss, 0.3), 0.6);
      ll = Math.max(0.22, Math.min(ll, 0.44));
      // Bright hues (greens, cyans, yellows) go deeper until white text
      // reads at 4.5:1.
      while (ll > 0.16 && luminance(hslToRgb(hh, ss, ll)) > 0.18) ll -= 0.02;
    } else if (ll > 0.62) {
      // A pale neutral: a cream or paper pass with dark text.
      ss = Math.min(ss, 0.38);
      ll = Math.min(Math.max(ll, 0.82), 0.9);
    } else {
      ss = Math.min(ss, 0.16);
      ll = Math.max(0.18, Math.min(ll, 0.34));
    }
    const [r, g, b] = hslToRgb(hh, ss, ll);
    return rgbToHex(r, g, b);
  } catch {
    return null;
  }
}

/** A calm colour for a pass without a poster, steady per film. */
export function fallbackColor(seed: string): string {
  const palette = ['#2f3a4a', '#4a3a33', '#33463f', '#4b3346', '#3d3d48', '#5a4632', '#2e4752', '#4f3a3a'];
  let h = 0;
  for (const ch of seed) h = (h * 31 + ch.charCodeAt(0)) | 0;
  return palette[Math.abs(h) % palette.length];
}

/* ---------- Images ---------- */

const images = new Map<string, Promise<HTMLImageElement | null>>();

export function loadImage(src: string): Promise<HTMLImageElement | null> {
  if (!src) return Promise.resolve(null);
  let p = images.get(src);
  if (!p) {
    p = new Promise((resolve) => {
      const img = new Image();
      if (!src.startsWith('data:') && !src.startsWith('blob:')) img.crossOrigin = 'anonymous';
      img.decoding = 'async';
      img.onload = () => resolve(img);
      img.onerror = () => {
        images.delete(src);
        resolve(null);
      };
      img.src = src;
    });
    images.set(src, p);
  }
  return p;
}

export function loadLogo(): Promise<HTMLImageElement | null> {
  return loadImage(logoUrl);
}

/** A title logo's drawn part (its transparent margins trimmed) and how
 * light it is (relative luminance of its opaque pixels; -1 unknown). */
interface LogoInfo {
  sx: number;
  sy: number;
  sw: number;
  sh: number;
  lum: number;
}

const logoInfos = new WeakMap<HTMLImageElement, LogoInfo>();

function logoInfo(img: HTMLImageElement): LogoInfo {
  const known = logoInfos.get(img);
  if (known) return known;
  const W = img.naturalWidth;
  const H = img.naturalHeight;
  let info: LogoInfo = { sx: 0, sy: 0, sw: W, sh: H, lum: -1 };
  try {
    const k = Math.min(1, 320 / Math.max(W, H));
    const w = Math.max(1, Math.round(W * k));
    const h = Math.max(1, Math.round(H * k));
    const c = document.createElement('canvas');
    c.width = w;
    c.height = h;
    const g = c.getContext('2d', { willReadFrequently: true });
    if (g) {
      g.drawImage(img, 0, 0, w, h);
      const px = g.getImageData(0, 0, w, h).data;
      let x0 = w;
      let y0 = h;
      let x1 = -1;
      let y1 = -1;
      let sum = 0;
      let wsum = 0;
      for (let y = 0; y < h; y++)
        for (let x = 0; x < w; x++) {
          const i = (y * w + x) * 4;
          const a = px[i + 3];
          if (a < 24) continue;
          if (x < x0) x0 = x;
          if (x > x1) x1 = x;
          if (y < y0) y0 = y;
          if (y > y1) y1 = y;
          sum += luminance([px[i], px[i + 1], px[i + 2]]) * a;
          wsum += a;
        }
      if (x1 >= x0 && y1 >= y0) {
        const pad = 1;
        const sx = Math.max(0, (x0 - pad) / k);
        const sy = Math.max(0, (y0 - pad) / k);
        info = { sx, sy, sw: Math.min(W, (x1 + 1 + pad) / k) - sx, sh: Math.min(H, (y1 + 1 + pad) / k) - sy, lum: wsum ? sum / wsum : -1 };
      }
    }
  } catch {
    /* a picture from another origin: drawn whole, as it is */
  }
  logoInfos.set(img, info);
  return info;
}

/**
 * Draws a film's title logo into the box (left aligned, vertically centred),
 * sized by area so wide and compact logos look equally weighty. A logo
 * that wouldn't stand out from the pass is printed in the pass's ink.
 * Returns the drawn rectangle's bottom.
 */
function drawTitleLogo(ctx: CanvasRenderingContext2D, img: HTMLImageElement, x: number, top: number, maxW: number, maxH: number, color: string, ink: string, scale: number): number {
  const li = logoInfo(img);
  if (li.sw < 1 || li.sh < 1) return top;
  const r = li.sw / li.sh;
  const area = 5400;
  let h = Math.sqrt(area / r);
  let w = h * r;
  if (h > maxH) {
    h = maxH;
    w = h * r;
  }
  if (w > maxW) {
    w = maxW;
    h = w / r;
  }
  const y = top + (maxH - h) / 2;
  const bg = luminance(hexToRgb(color));
  const contrast = li.lum < 0 ? 21 : (Math.max(bg, li.lum) + 0.05) / (Math.min(bg, li.lum) + 0.05);
  if (contrast >= 2.4) {
    ctx.drawImage(img, li.sx, li.sy, li.sw, li.sh, x, y, w, h);
    return y + h;
  }
  // In the ink: the logo's shape, filled.
  const c = document.createElement('canvas');
  c.width = Math.max(1, Math.round(w * scale));
  c.height = Math.max(1, Math.round(h * scale));
  const g = c.getContext('2d');
  if (!g) return y + h;
  g.drawImage(img, li.sx, li.sy, li.sw, li.sh, 0, 0, c.width, c.height);
  g.globalCompositeOperation = 'source-in';
  g.fillStyle = ink;
  g.fillRect(0, 0, c.width, c.height);
  ctx.drawImage(c, x, y, w, h);
  return y + h;
}

let fontsReady: Promise<unknown> | null = null;
export function passFontsReady(): Promise<unknown> {
  if (!fontsReady) {
    const f = document.fonts;
    fontsReady = Promise.all([
      f.load(`300 46px ${FONT}`, '0123456789:'),
      f.load(`600 16px ${FONT}`, 'A影'),
      f.load(`500 14px ${FONT}`, 'A影'),
    ]).catch(() => undefined);
  }
  return fontsReady;
}

/* ---------- The view ---------- */

function two(n: number): string {
  return String(n).padStart(2, '0');
}

function hm(ms: number): string {
  const d = new Date(ms);
  return `${two(d.getHours())}:${two(d.getMinutes())}`;
}

function dayLine(ms: number, locale: Locale): string {
  const d = new Date(ms);
  if (locale === 'zh-CN') {
    const wd = new Intl.DateTimeFormat('zh-CN', { weekday: 'short' }).format(d);
    return `${d.getMonth() + 1}月${d.getDate()}日 ${wd}`;
  }
  return new Intl.DateTimeFormat('en-US', { weekday: 'short', month: 'short', day: 'numeric' }).format(d);
}

function dotDate(ms: number): string {
  const d = new Date(ms);
  return `${d.getFullYear()}.${two(d.getMonth() + 1)}.${two(d.getDate())}`;
}

export function passNo(no: number): string {
  return String(Math.max(0, no)).padStart(4, '0');
}

/** The text of a pass; no is the serial it has (or will get). */
export function passView(tk: Ticket, all: Ticket[], no: number): PassView {
  const locale = getLocale();
  const { viewing, yearN, year } = countsFor(tk, all);
  const color = tk.color || fallbackColor(tk.title);
  const sub = tk.kind === 'episode' ? tk.episode || '' : [tk.year ? String(tk.year) : '', tk.originalTitle || ''].filter(Boolean).join('   ');
  const fields: PassField[] = [];
  if (tk.venue) fields.push({ label: t('ticket.venue'), value: tk.venue, wide: true });
  fields.push({ label: t('ticket.viewing'), value: t('ticket.viewingValue', { n: viewing }) });
  fields.push({ label: t('ticket.yearLabel', { year }), value: t('ticket.yearValue', { n: yearN }) });
  if (tk.picture) fields.push({ label: t('ticket.picture'), value: tk.picture });
  if (tk.sound) fields.push({ label: t('ticket.sound'), value: tk.sound });
  const code = tk.link || `MyPlayerGO No.${passNo(no)} ${tk.title}${tk.year ? ` (${tk.year})` : ''} ${dotDate(tk.endedAt)}`;
  return {
    title: tk.title,
    sub,
    seatLabel: t('ticket.seat'),
    seat: seatOf(tk.startedAt),
    startLabel: t('ticket.start'),
    endLabel: t('ticket.end'),
    start: hm(tk.startedAt),
    end: hm(tk.endedAt),
    startSub: dayLine(tk.startedAt, locale),
    endSub: formatRuntime(tk.durationSec) || dayLine(tk.endedAt, locale),
    fields,
    rating: tk.rating ?? 0,
    review: (tk.review ?? '').trim(),
    code,
    alt: `MPG ${new Date(tk.endedAt).getFullYear()} ${passNo(no)}`,
    stubLabel: t('ticket.admitOne'),
    stubTitle: tk.kind === 'episode' && tk.episode ? `${tk.title}  ${tk.episode.split(' ')[0]}` : tk.title,
    stubDate: dotDate(tk.endedAt),
    stubNo: `No. ${passNo(no)}`,
    color,
    ink: inkFor(color),
  };
}

/* ---------- Layout ---------- */

interface Placed {
  f: PassField;
  x: number;
  y: number;
  w: number;
}

interface Layout {
  fields: Placed[];
  posterY: number;
  posterW: number;
  posterH: number;
  ratingY: number;
  reviewLines: string[];
  reviewY: number;
  codeY: number;
  /** Where the perforation runs: the pass's height without the stub. */
  perf: number;
}

const POSTER_Y = 196 + SHIFT;
const FIELD_ROW = 45;

function font(weight: number, size: number): string {
  return `${weight} ${size}px ${FONT}`;
}

/** Breaks text into lines: CJK anywhere, words at spaces. */
function wrap(ctx: CanvasRenderingContext2D, text: string, maxW: number, maxLines: number): string[] {
  const tokens = text.match(/[⺀-鿿가-힯豈-﫿＀-￯　-〿]|[^\s⺀-鿿가-힯豈-﫿＀-￯　-〿]+|\s+/g) ?? [];
  const lines: string[] = [];
  let cur = '';
  let i = 0;
  for (; i < tokens.length; i++) {
    const tok = tokens[i];
    const space = /^\s+$/.test(tok);
    if (!cur && space) continue;
    const next = cur + tok;
    if (ctx.measureText(next).width <= maxW || !cur) {
      cur = next;
      continue;
    }
    lines.push(cur.trimEnd());
    if (lines.length === maxLines) break;
    cur = space ? '' : tok;
  }
  if (lines.length < maxLines) {
    if (cur) lines.push(cur.trimEnd());
  } else if (i < tokens.length) lines[maxLines - 1] = ellipsize(ctx, lines[maxLines - 1] + '…', maxW);
  return lines;
}

function ellipsize(ctx: CanvasRenderingContext2D, text: string, maxW: number): string {
  if (ctx.measureText(text).width <= maxW) return text;
  let s = text.replace(/…$/, '');
  while (s.length > 1 && ctx.measureText(s + '…').width > maxW) s = s.slice(0, -1);
  return s.trimEnd() + '…';
}

function layout(ctx: CanvasRenderingContext2D, v: PassView): Layout {
  const posterW = 112;
  const posterH = 168;
  const x0 = PAD + posterW + 18;
  const colW = (PASS_W - PAD - x0) / 2;
  const placed: Placed[] = [];
  let row = 0;
  let half = 0;
  ctx.font = font(500, 14);
  for (const f of v.fields) {
    const wide = f.wide || ctx.measureText(f.value).width > colW - 10;
    if (wide) {
      if (half) {
        row++;
        half = 0;
      }
      placed.push({ f, x: x0, y: POSTER_Y + row * FIELD_ROW, w: colW * 2 });
      row++;
    } else {
      placed.push({ f, x: x0 + half * colW, y: POSTER_Y + row * FIELD_ROW, w: colW - 8 });
      if (half) {
        row++;
        half = 0;
      } else half = 1;
    }
  }
  if (half) row++;
  let y = Math.max(POSTER_Y + posterH, POSTER_Y + row * FIELD_ROW - 8) + 22;
  const ratingY = v.rating > 0 ? y : -1;
  if (v.rating > 0) y += 16 + (v.review ? 12 : 0);
  ctx.font = font(400, 14);
  const reviewLines = v.review ? wrap(ctx, `“${v.review}”`, PASS_W - PAD * 2, 3) : [];
  const reviewY = y;
  y += reviewLines.length * 21;
  if (v.rating > 0 || reviewLines.length) y += 20;
  const codeY = y;
  y += CODE_H + 22;
  return { fields: placed, posterY: POSTER_Y, posterW, posterH, ratingY, reviewLines, reviewY, codeY, perf: Math.round(y) };
}

const CODE_BOX = 140;
const CODE_H = 162;

/** The height of a pass (without the stub), for sizing before it paints. */
export function passHeight(v: PassView): number {
  const c = document.createElement('canvas').getContext('2d');
  return c ? layout(c, v).perf : 600;
}

/* ---------- Painting ---------- */

interface Ink {
  fg: string;
  label: string;
  faint: string;
}

function inkOf(v: PassView): Ink {
  return v.ink === 'light' ? { fg: '#ffffff', label: 'rgba(255,255,255,0.64)', faint: 'rgba(255,255,255,0.16)' } : { fg: '#16171a', label: 'rgba(22,23,26,0.6)', faint: 'rgba(22,23,26,0.12)' };
}

function setSpacing(ctx: CanvasRenderingContext2D, px: number) {
  (ctx as unknown as { letterSpacing: string }).letterSpacing = `${px}px`;
}

function label(ctx: CanvasRenderingContext2D, text: string, x: number, y: number, ink: Ink, align: CanvasTextAlign = 'left') {
  ctx.font = font(600, 10.5);
  ctx.fillStyle = ink.label;
  ctx.textAlign = align;
  const latin = !/[⺀-鿿]/.test(text);
  setSpacing(ctx, latin ? 1.1 : 0.6);
  ctx.fillText(latin ? text.toUpperCase() : text, x, y);
  setSpacing(ctx, 0);
}

/** Text shrunk to fit (down to minSize), then cut with an ellipsis. */
function fitText(ctx: CanvasRenderingContext2D, text: string, x: number, y: number, maxW: number, weight: number, size: number, minSize: number) {
  let s = size;
  ctx.font = font(weight, s);
  while (s > minSize && ctx.measureText(text).width > maxW) {
    s -= 0.5;
    ctx.font = font(weight, s);
  }
  ctx.fillText(ellipsize(ctx, text, maxW), x, y);
}

function roundRect(ctx: CanvasRenderingContext2D, x: number, y: number, w: number, h: number, r: number | [number, number, number, number]) {
  ctx.beginPath();
  ctx.roundRect(x, y, w, h, r);
}

/** Punches the side notches and the perforation's holes along y. */
function perforate(ctx: CanvasRenderingContext2D, y: number) {
  ctx.save();
  ctx.globalCompositeOperation = 'destination-out';
  ctx.beginPath();
  ctx.arc(0, y, NOTCH, 0, Math.PI * 2);
  ctx.arc(PASS_W, y, NOTCH, 0, Math.PI * 2);
  ctx.fill();
  ctx.beginPath();
  const n = Math.floor((PASS_W - 2 * (NOTCH + 10)) / HOLE_GAP);
  const x0 = (PASS_W - n * HOLE_GAP) / 2;
  for (let i = 0; i <= n; i++) {
    ctx.moveTo(x0 + i * HOLE_GAP + HOLE, y);
    ctx.arc(x0 + i * HOLE_GAP, y, HOLE, 0, Math.PI * 2);
  }
  ctx.fill();
  ctx.restore();
}

function star(ctx: CanvasRenderingContext2D, cx: number, cy: number, r: number) {
  ctx.beginPath();
  for (let i = 0; i < 10; i++) {
    const a = -Math.PI / 2 + (i * Math.PI) / 5;
    const rr = i % 2 === 0 ? r : r * 0.48;
    const x = cx + Math.cos(a) * rr;
    const y = cy + Math.sin(a) * rr;
    if (i === 0) ctx.moveTo(x, y);
    else ctx.lineTo(x, y);
  }
  ctx.closePath();
}

function drawCover(ctx: CanvasRenderingContext2D, img: HTMLImageElement, x: number, y: number, w: number, h: number) {
  const ir = img.naturalWidth / img.naturalHeight;
  const r = w / h;
  let sw = img.naturalWidth;
  let sh = img.naturalHeight;
  let sx = 0;
  let sy = 0;
  if (ir > r) {
    sw = sh * r;
    sx = (img.naturalWidth - sw) / 2;
  } else {
    sh = sw / r;
    sy = (img.naturalHeight - sh) * 0.3;
  }
  ctx.drawImage(img, sx, sy, sw, sh, x, y, w, h);
}

export interface PassImages {
  poster: HTMLImageElement | null;
  /** The app's mark. */
  logo: HTMLImageElement | null;
  /** The film's title logo, drawn in place of its title text. */
  title?: HTMLImageElement | null;
}

/** Paints the pass (above the perforation) at scale; returns its height. */
export function paintBody(ctx: CanvasRenderingContext2D, v: PassView, imgs: PassImages, scale: number): number {
  const L = layout(ctx, v);
  const ink = inkOf(v);
  ctx.save();
  ctx.scale(scale, scale);
  ctx.textBaseline = 'alphabetic';
  roundRect(ctx, 0, 0, PASS_W, L.perf, [RADIUS, RADIUS, 0, 0]);
  ctx.fillStyle = v.color;
  ctx.fill();

  // Header: the app as the airline (its mark and name), the film (its
  // logo, else its title) and the seat.
  if (imgs.logo) ctx.drawImage(imgs.logo, PAD - 2, 13, 26, 26);
  ctx.font = font(600, 13.5);
  ctx.fillStyle = ink.fg;
  ctx.textAlign = 'left';
  setSpacing(ctx, 0.1);
  ctx.fillText(BRAND, PAD + 31, 31);
  setSpacing(ctx, 0);
  ctx.font = font(600, 20);
  const seatW = Math.max(ctx.measureText(v.seat).width, 36);
  const filmW = PASS_W - PAD * 2 - seatW - 18;
  if (imgs.title) {
    const bottom = drawTitleLogo(ctx, imgs.title, PAD, v.sub ? 45 : 44, filmW, v.sub ? 29 : 40, v.color, ink.fg, scale);
    if (v.sub) {
      ctx.fillStyle = ink.label;
      ctx.textAlign = 'left';
      fitText(ctx, v.sub, PAD, Math.min(88, bottom + 14), filmW, 500, 12, 10.5);
    }
  } else {
    ctx.fillStyle = ink.fg;
    ctx.textAlign = 'left';
    fitText(ctx, v.title, PAD, 64, filmW, 600, 19, 14);
    if (v.sub) {
      ctx.fillStyle = ink.label;
      fitText(ctx, v.sub, PAD, 83, filmW, 500, 12, 10.5);
    }
  }
  label(ctx, v.seatLabel, PASS_W - PAD, 43, ink, 'right');
  ctx.font = font(600, 20);
  ctx.fillStyle = ink.fg;
  ctx.textAlign = 'right';
  ctx.fillText(v.seat, PASS_W - PAD, 65);

  // 开场 → 散场.
  ctx.save();
  ctx.translate(0, SHIFT);
  label(ctx, v.startLabel, PAD, 100, ink);
  label(ctx, v.endLabel, PASS_W - PAD, 100, ink, 'right');
  ctx.font = font(300, 46);
  ctx.fillStyle = ink.fg;
  ctx.textAlign = 'left';
  setSpacing(ctx, -0.5);
  ctx.fillText(v.start, PAD - 2, 146);
  const sw = ctx.measureText(v.start).width;
  ctx.textAlign = 'right';
  ctx.fillText(v.end, PASS_W - PAD + 1, 146);
  const ew = ctx.measureText(v.end).width;
  setSpacing(ctx, 0);
  const cy = 129;
  const a = PAD + sw + 14;
  const b = PASS_W - PAD - ew - 14;
  if (b - a > 40) {
    const mid = (a + b) / 2;
    ctx.save();
    ctx.strokeStyle = ink.label;
    ctx.lineWidth = 1.2;
    ctx.setLineDash([2, 4]);
    ctx.lineCap = 'round';
    ctx.beginPath();
    ctx.moveTo(a, cy);
    ctx.lineTo(mid - 16, cy);
    ctx.moveTo(mid + 16, cy);
    ctx.lineTo(b, cy);
    ctx.stroke();
    ctx.restore();
    ctx.beginPath();
    ctx.arc(mid, cy, 11, 0, Math.PI * 2);
    ctx.fillStyle = ink.faint;
    ctx.fill();
    ctx.beginPath();
    ctx.moveTo(mid - 3.2, cy - 5);
    ctx.lineTo(mid + 5.2, cy);
    ctx.lineTo(mid - 3.2, cy + 5);
    ctx.closePath();
    ctx.lineJoin = 'round';
    ctx.fillStyle = ink.fg;
    ctx.fill();
  }
  ctx.font = font(500, 12);
  ctx.fillStyle = ink.label;
  ctx.textAlign = 'left';
  ctx.fillText(v.startSub, PAD, 169);
  ctx.textAlign = 'right';
  ctx.fillText(v.endSub, PASS_W - PAD, 169);
  ctx.restore();

  // The poster and the secondary fields.
  ctx.save();
  roundRect(ctx, PAD, L.posterY, L.posterW, L.posterH, 9);
  ctx.clip();
  ctx.fillStyle = ink.faint;
  ctx.fillRect(PAD, L.posterY, L.posterW, L.posterH);
  if (imgs.poster) drawCover(ctx, imgs.poster, PAD, L.posterY, L.posterW, L.posterH);
  else {
    const mx = PAD + L.posterW / 2;
    const my = L.posterY + L.posterH / 2;
    ctx.beginPath();
    ctx.moveTo(mx - 9, my - 13);
    ctx.lineTo(mx + 13, my);
    ctx.lineTo(mx - 9, my + 13);
    ctx.closePath();
    ctx.fillStyle = ink.label;
    ctx.fill();
  }
  ctx.restore();
  roundRect(ctx, PAD + 0.5, L.posterY + 0.5, L.posterW - 1, L.posterH - 1, 8.5);
  ctx.strokeStyle = v.ink === 'light' ? 'rgba(255,255,255,0.14)' : 'rgba(0,0,0,0.12)';
  ctx.lineWidth = 1;
  ctx.stroke();
  for (const p of L.fields) {
    label(ctx, p.f.label, p.x, p.y + 11, ink);
    ctx.fillStyle = ink.fg;
    ctx.textAlign = 'left';
    fitText(ctx, p.f.value, p.x, p.y + 31, p.w, 500, 14, 11.5);
  }

  // Rating and review (only when given).
  if (L.ratingY >= 0) {
    for (let i = 0; i < 5; i++) {
      const cx = PAD + 7.5 + i * 20;
      const cyy = L.ratingY + 7;
      star(ctx, cx, cyy, 7.5);
      ctx.fillStyle = ink.faint;
      ctx.fill();
      const fill = Math.max(0, Math.min(1, v.rating - i));
      if (fill > 0) {
        ctx.save();
        ctx.beginPath();
        ctx.rect(cx - 8, cyy - 8, 16 * fill, 16);
        ctx.clip();
        star(ctx, cx, cyy, 7.5);
        ctx.fillStyle = ink.fg;
        ctx.fill();
        ctx.restore();
      }
    }
  }
  if (L.reviewLines.length) {
    ctx.font = font(400, 14);
    ctx.fillStyle = ink.fg;
    ctx.textAlign = 'left';
    L.reviewLines.forEach((line, i) => ctx.fillText(line, PAD, L.reviewY + 15 + i * 21));
  }

  // The code, in a white box as on a boarding pass.
  const bx = (PASS_W - CODE_BOX) / 2;
  roundRect(ctx, bx, L.codeY, CODE_BOX, CODE_H, 12);
  ctx.fillStyle = '#ffffff';
  ctx.fill();
  const grid = encodeQR(v.code);
  if (grid) {
    const n = grid.length;
    // Whole device pixels per module, so the code stays crisp at any scale.
    const mod = Math.max(1, Math.floor(((CODE_BOX - 24) * scale) / n)) / scale;
    const qs = mod * n;
    const qx = Math.round((bx + (CODE_BOX - qs) / 2) * scale) / scale;
    const qy = Math.round((L.codeY + 12 + (CODE_BOX - 24 - qs) / 2) * scale) / scale;
    ctx.fillStyle = '#111214';
    for (let y = 0; y < n; y++) {
      let run = -1;
      for (let x = 0; x <= n; x++) {
        const on = x < n && grid[y][x];
        if (on && run < 0) run = x;
        if (!on && run >= 0) {
          ctx.fillRect(qx + run * mod, qy + y * mod, (x - run) * mod, mod);
          run = -1;
        }
      }
    }
  }
  ctx.font = font(600, 10.5);
  setSpacing(ctx, 1.6);
  ctx.fillStyle = 'rgba(17,18,20,0.72)';
  ctx.textAlign = 'center';
  ctx.fillText(v.alt, PASS_W / 2 + 0.8, L.codeY + CODE_H - 13);
  setSpacing(ctx, 0);

  perforate(ctx, L.perf);
  ctx.restore();
  return L.perf;
}

/** Paints the 入场券 stub (below the perforation). */
export function paintStub(ctx: CanvasRenderingContext2D, v: PassView, scale: number) {
  const ink = inkOf(v);
  ctx.save();
  ctx.scale(scale, scale);
  roundRect(ctx, 0, 0, PASS_W, STUB_H, [0, 0, RADIUS, RADIUS]);
  ctx.fillStyle = v.color;
  ctx.fill();
  label(ctx, v.stubLabel, PAD, 27, ink);
  label(ctx, v.stubDate, PASS_W - PAD, 27, ink, 'right');
  ctx.fillStyle = ink.fg;
  ctx.textAlign = 'left';
  ctx.font = font(600, 14);
  const noW = ctx.measureText(v.stubNo).width;
  fitText(ctx, v.stubTitle, PAD, 47, PASS_W - PAD * 2 - noW - 16, 600, 14, 12);
  ctx.font = font(600, 14);
  ctx.textAlign = 'right';
  ctx.fillText(v.stubNo, PASS_W - PAD, 47);
  perforate(ctx, 0);
  ctx.restore();
}

/** The pass as a PNG (base64 data URL): scale × its size, with a soft
 * shadow on a transparent margin; stub: still attached. */
export async function renderPassPNG(v: PassView, imgs: PassImages, opts: { stub: boolean; scale?: number }): Promise<string> {
  await passFontsReady();
  const s = opts.scale ?? 3;
  const h = passHeight(v);
  const total = h + (opts.stub ? STUB_H : 0);
  const pass = document.createElement('canvas');
  pass.width = Math.round(PASS_W * s);
  pass.height = Math.round(total * s);
  const pc = pass.getContext('2d')!;
  paintBody(pc, v, imgs, s);
  if (opts.stub) {
    pc.save();
    pc.translate(0, Math.round(h * s));
    paintStub(pc, v, s);
    pc.restore();
  }
  const m = 36;
  const out = document.createElement('canvas');
  out.width = Math.round((PASS_W + m * 2) * s);
  out.height = Math.round((total + m * 2) * s);
  const oc = out.getContext('2d')!;
  oc.shadowColor = 'rgba(0,0,0,0.26)';
  oc.shadowBlur = 28 * s;
  oc.shadowOffsetY = 12 * s;
  oc.drawImage(pass, m * s, (m - 6) * s);
  return out.toDataURL('image/png');
}
