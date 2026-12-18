/*
 * The 票夹 of the browser preview (no Go): a few passes in memory, with
 * posters drawn here (flat colour, one shape, the title), so the pass
 * colour and the export can be tried without a library.
 */
import type { Ticket } from './ticketModel';

interface MockPoster {
  bg: string;
  shape: string;
  ink: string;
  title: string;
  kind: 'sun' | 'bands' | 'ring' | 'grid' | 'arch' | 'wave';
}

const POSTERS: Record<string, MockPoster> = {
  dune: { bg: '#c9773d', shape: '#3b1d10', ink: '#fff3e3', title: 'DUNE', kind: 'sun' },
  mood: { bg: '#7d1f24', shape: '#d8a25a', ink: '#f6e3c4', title: '花样年华', kind: 'arch' },
  blade: { bg: '#1f3c52', shape: '#e88a3a', ink: '#f2e6d8', title: '2049', kind: 'bands' },
  oppen: { bg: '#24211f', shape: '#e7a24b', ink: '#f4efe6', title: 'OPPENHEIMER', kind: 'ring' },
  spirit: { bg: '#5f8f86', shape: '#e9d9a8', ink: '#fffdf4', title: '千与千寻', kind: 'wave' },
  reply: { bg: '#e7dcc6', shape: '#c0563f', ink: '#3a2a20', title: '1988', kind: 'grid' },
  fall: { bg: '#d9d4cc', shape: '#2c2a28', ink: '#2c2a28', title: 'ANATOMIE', kind: 'bands' },
};

const posterCache = new Map<string, string>();

export function mockPoster(id: string): string {
  const cached = posterCache.get(id);
  if (cached) return cached;
  const p = POSTERS[id];
  if (!p || typeof document === 'undefined') return '';
  const c = document.createElement('canvas');
  c.width = 400;
  c.height = 600;
  const g = c.getContext('2d')!;
  g.fillStyle = p.bg;
  g.fillRect(0, 0, 400, 600);
  g.fillStyle = p.shape;
  g.strokeStyle = p.shape;
  switch (p.kind) {
    case 'sun':
      g.beginPath();
      g.arc(200, 250, 120, 0, Math.PI * 2);
      g.fill();
      g.fillRect(0, 380, 400, 220);
      break;
    case 'arch':
      g.beginPath();
      g.moveTo(110, 520);
      g.lineTo(110, 230);
      g.arc(200, 230, 90, Math.PI, 0);
      g.lineTo(290, 520);
      g.closePath();
      g.fill();
      break;
    case 'bands':
      for (let i = 0; i < 6; i++) g.fillRect(0, 120 + i * 46, 400, 18 - i * 2);
      break;
    case 'ring':
      g.lineWidth = 26;
      g.beginPath();
      g.arc(200, 260, 120, 0, Math.PI * 2);
      g.stroke();
      g.beginPath();
      g.arc(200, 260, 40, 0, Math.PI * 2);
      g.fill();
      break;
    case 'wave':
      g.beginPath();
      g.moveTo(0, 360);
      for (let x = 0; x <= 400; x += 10) g.lineTo(x, 360 + Math.sin(x / 40) * 26);
      g.lineTo(400, 600);
      g.lineTo(0, 600);
      g.closePath();
      g.fill();
      g.beginPath();
      g.arc(290, 170, 46, 0, Math.PI * 2);
      g.fill();
      break;
    case 'grid':
      for (let y = 0; y < 5; y++) for (let x = 0; x < 4; x++) if ((x + y) % 2 === 0) g.fillRect(40 + x * 82, 90 + y * 70, 70, 58);
      break;
  }
  g.fillStyle = p.ink;
  g.textAlign = 'center';
  g.font = '600 44px "MPG Latin", "MPG CJK", sans-serif';
  g.fillText(p.title, 200, 560, 360);
  const url = c.toDataURL('image/jpeg', 0.9);
  posterCache.set(id, url);
  return url;
}

/** Title logos (transparent, with their own margins, as clearlogos come). */
const LOGOS: Record<string, { text: string; sub?: string; color: string; font: string; spacing: number; w: number; h: number }> = {
  dune: { text: 'DUNE', sub: 'PART  TWO', color: '#f4ede2', font: '300 150px "MPG Latin", sans-serif', spacing: 46, w: 900, h: 300 },
  oppen: { text: 'OPPENHEIMER', color: '#ffffff', font: '600 120px "MPG Latin", sans-serif', spacing: 18, w: 1200, h: 220 },
  reply: { text: '请回答1988', color: '#ffffff', font: '700 130px "MPG CJK", sans-serif', spacing: 4, w: 900, h: 260 },
  spirit: { text: '千与千寻', color: '#f2c14e', font: '700 150px "MPG CJK", serif', spacing: 10, w: 800, h: 280 },
};

const logoCache = new Map<string, string>();

export function mockLogo(id: string): string {
  const cached = logoCache.get(id);
  if (cached) return cached;
  const l = LOGOS[id];
  if (!l || typeof document === 'undefined') return '';
  const c = document.createElement('canvas');
  c.width = l.w;
  c.height = l.h;
  const g = c.getContext('2d')!;
  g.fillStyle = l.color;
  g.textAlign = 'center';
  g.textBaseline = 'middle';
  g.font = l.font;
  (g as unknown as { letterSpacing: string }).letterSpacing = `${l.spacing}px`;
  g.fillText(l.text, l.w / 2 + l.spacing / 2, l.sub ? l.h * 0.42 : l.h / 2, l.w - 60);
  if (l.sub) {
    g.font = '500 44px "MPG Latin", sans-serif';
    (g as unknown as { letterSpacing: string }).letterSpacing = '30px';
    g.fillText(l.sub, l.w / 2 + 15, l.h * 0.82);
  }
  const url = c.toDataURL('image/png');
  logoCache.set(id, url);
  return url;
}

const DAY = 86400e3;

function at(y: number, mo: number, d: number, h: number, mi: number): number {
  return new Date(y, mo - 1, d, h, mi).getTime();
}

function seed(): Ticket[] {
  const mk = (no: number, poster: string, t: Partial<Ticket> & Pick<Ticket, 'title' | 'startedAt' | 'durationSec'>): Ticket => ({
    id: `mock-${no}`,
    no,
    kind: 'movie',
    endedAt: t.startedAt + t.durationSec * 1000 + 4 * 60e3,
    createdAt: t.startedAt,
    path: `\\\\NAS\\Movies\\${t.title}.mkv`,
    serverId: 'srv-nas',
    poster: `mock:${poster}`,
    logo: LOGOS[poster] ? `mock:${poster}` : undefined,
    ...t,
  });
  return [
    mk(7, 'dune', { title: '沙丘：第二部', originalTitle: 'Dune: Part Two', year: 2024, startedAt: at(2026, 12, 12, 21, 37), durationSec: 166 * 60, venue: 'NAS 影音库', picture: '4K Dolby Vision P7 FEL', sound: 'Dolby Atmos 7.1', rating: 4.5, review: '沙虫出场那一刻，客厅变成了 IMAX。', link: 'https://www.themoviedb.org/movie/693134' }),
    mk(8, '', { title: '指环王：王者无敌（加长版）The Return of the King Extended', year: 2003, startedAt: at(2026, 12, 14, 13, 58), durationSec: 263 * 60, venue: '网络串流', rating: 3, path: 'https://example.invalid/lotr.mkv', serverId: 'url' }),
    mk(6, 'reply', { title: '请回答 1988', kind: 'episode', episode: 'S01E05 再见了，初恋', year: 2015, startedAt: at(2026, 12, 3, 22, 5), durationSec: 92 * 60, venue: 'Jellyfin 客厅', picture: '1080P', sound: 'AAC 2.0' }),
    mk(5, 'oppen', { title: '奥本海默', originalTitle: 'Oppenheimer', year: 2023, startedAt: at(2026, 11, 22, 19, 50), durationSec: 180 * 60, venue: 'NAS 影音库', picture: '4K HDR10', sound: 'DTS-HD MA 5.1', rating: 4 }),
    mk(4, 'mood', { title: '花样年华', originalTitle: 'In the Mood for Love', year: 2000, startedAt: at(2026, 11, 8, 23, 12), durationSec: 98 * 60, venue: '本机', picture: '1080P', sound: 'Dolby Digital 5.1', review: '旗袍换了二十多身，心事一句没说出口。' }),
    mk(3, 'spirit', { title: '千与千寻', originalTitle: '千と千尋の神隠し', year: 2001, startedAt: at(2026, 9, 14, 15, 2), durationSec: 125 * 60, venue: 'NAS 影音库', picture: '4K', sound: 'DTS-HD MA 5.1', rating: 5 }),
    mk(2, 'blade', { title: '银翼杀手 2049', originalTitle: 'Blade Runner 2049', year: 2017, startedAt: at(2025, 12, 30, 20, 44), durationSec: 164 * 60, venue: 'NAS 影音库', picture: '4K HDR10', sound: 'Dolby Atmos 7.1', rating: 4.5 }),
    mk(1, 'fall', { title: '坠落的审判', originalTitle: 'Anatomie d’une chute', year: 2023, startedAt: at(2025, 10, 4, 20, 10), durationSec: 151 * 60, venue: 'Jellyfin 客厅', picture: '1080P', sound: 'Dolby Digital Plus 5.1', rating: 4 }),
  ];
}

let mockList: Ticket[] | null = null;

function listNow(): Ticket[] {
  if (!mockList) {
    mockList = seed().map((t) => ({ ...t, poster: t.poster?.startsWith('mock:') ? mockPoster(t.poster.slice(5)) : t.poster, logo: t.logo?.startsWith('mock:') ? mockLogo(t.logo.slice(5)) : t.logo }));
    if (new URLSearchParams(window.location.search).get('wallet') === 'empty') mockList = [];
  }
  return mockList;
}

/** The demo film that just ended (?ticket=new in the preview). */
export function mockPrompt(): { ticket: Ticket; poster: string; logo?: string } {
  const start = Date.now() - 151 * 60e3;
  return {
    ticket: {
      id: '',
      no: 0,
      kind: 'movie',
      title: '沙丘：第二部',
      originalTitle: 'Dune: Part Two',
      year: 2024,
      path: '\\\\NAS\\Movies\\Dune.Part.Two.2024.2160p.mkv',
      serverId: 'srv-nas',
      startedAt: start - DAY * 0,
      endedAt: Date.now(),
      durationSec: 166 * 60,
      venue: 'NAS 影音库',
      picture: '4K Dolby Vision P7 FEL',
      sound: 'Dolby Atmos 7.1',
      link: 'https://www.themoviedb.org/movie/693134',
      createdAt: 0,
    },
    poster: mockPoster('dune'),
    logo: new URLSearchParams(window.location.search).get('nologo') === '1' ? '' : mockLogo('dune'),
  };
}

function download(dataUrl: string, name: string) {
  const a = document.createElement('a');
  a.href = dataUrl;
  a.download = `${name}.png`;
  a.click();
}

export async function mockCall<T>(method: string, args: unknown[]): Promise<T> {
  const list = listNow();
  switch (method) {
    case 'TicketList': {
      // Pass colours from the posters, as a real pass gets when it is made.
      const paint = await import('./ticketPaint');
      for (const tk of list)
        if (!tk.color && tk.poster) {
          const img = await paint.loadImage(tk.poster);
          tk.color = (img && paint.dominantColor(img)) || undefined;
        }
      return [...list].sort((a, b) => b.endedAt - a.endedAt) as T;
    }
    case 'TicketImageBase':
      return '' as T;
    case 'TicketSave': {
      const [t, poster] = args as [Ticket, string];
      const i = list.findIndex((x) => x.id === t.id && t.id);
      if (i >= 0) {
        list[i] = { ...t, poster: list[i].poster, no: list[i].no };
        return list[i] as T;
      }
      const no = list.reduce((m, x) => Math.max(m, x.no), 0) + 1;
      const saved = { ...t, id: `mock-${Date.now()}`, no, createdAt: Date.now(), poster: poster || '' };
      list.push(saved);
      return saved as T;
    }
    case 'TicketDelete': {
      const [id] = args as [string];
      mockList = list.filter((x) => x.id !== id);
      return undefined as T;
    }
    case 'TicketFetchImage':
      return args[0] as T;
    case 'TicketExportPNG': {
      const [b64, name] = args as [string, string];
      download(b64, name);
      return { path: `${name}.png` } as T;
    }
    case 'TicketCopyPNG': {
      const [b64] = args as [string];
      const blob = await (await fetch(b64)).blob();
      await navigator.clipboard.write([new ClipboardItem({ 'image/png': blob })]);
      return undefined as T;
    }
  }
  throw new Error(`mock: ${method}`);
}
