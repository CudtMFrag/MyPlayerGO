import type { MediaItem, MetaCandidate, MountServer, MSItem } from '../../types/app';
import { parseQuery, prepare, score } from './match';
import type { FileIndex, FileRow, SMeta } from './sources';

/* The browser preview's stand-ins for what Go supplies (no real library). */

const PEOPLE: Record<string, { cast: string[]; directors: string[]; genres: string[]; original: string }> = {
  '星际穿越': { cast: ['马修·麦康纳', '安妮·海瑟薇', '杰西卡·查斯坦'], directors: ['克里斯托弗·诺兰'], genres: ['科幻', '剧情', '冒险'], original: 'Interstellar' },
  '奥本海默': { cast: ['基里安·墨菲', '艾米莉·布朗特', '小罗伯特·唐尼'], directors: ['克里斯托弗·诺兰'], genres: ['剧情', '历史'], original: 'Oppenheimer' },
  '沙丘 2': { cast: ['蒂莫西·查拉梅', '赞达亚', '丽贝卡·弗格森'], directors: ['丹尼斯·维伦纽瓦'], genres: ['科幻', '冒险'], original: 'Dune: Part Two' },
  '银翼杀手 2049': { cast: ['瑞恩·高斯林', '哈里森·福特'], directors: ['丹尼斯·维伦纽瓦'], genres: ['科幻', '惊悚'], original: 'Blade Runner 2049' },
  '铃芽之旅': { cast: ['原菜乃华', '松村北斗'], directors: ['新海诚'], genres: ['动画', '奇幻'], original: 'すずめの戸締まり' },
  '攻壳机动队': { cast: ['田中敦子', '大塚明夫'], directors: ['押井守'], genres: ['动画', '科幻'], original: '攻殻機動隊' },
  '2001 太空漫游': { cast: ['凯尔·杜拉'], directors: ['斯坦利·库布里克'], genres: ['科幻'], original: '2001: A Space Odyssey' },
};

export function mockMetas(media: MediaItem[]): Map<string, SMeta> {
  const out = new Map<string, SMeta>();
  media.forEach((m, i) => {
    const p = PEOPLE[m.title];
    if (!p) return;
    const key = `${m.serverId}|${m.path}`;
    out.set(key, { key, source: 'tmdb', id: 1000 + i, kind: 'movie', title: m.title, originalTitle: p.original, year: m.year, genres: p.genres, cast: p.cast, castImages: [], directors: p.directors, posterUrl: m.posterUrl });
  });
  return out;
}

export function mockFileIndex(media: MediaItem[]): FileIndex {
  const rows: FileRow[] = [];
  const seen = new Set<string>();
  const sources = ['srv:srv-nas', 'srv:srv-webdav'];
  const add = (src: number, path: string, dir: boolean, size = 0) => {
    if (seen.has(path)) return;
    seen.add(path);
    rows.push([src, path, dir ? 1 : 0, size, 0]);
  };
  for (const m of media) {
    if (!m.path.startsWith('/') || m.serverId !== 'srv-nas') continue;
    const parts = m.path.split('/').filter(Boolean);
    for (let i = 1; i < parts.length; i++) add(0, '/' + parts.slice(0, i).join('/'), true);
    add(0, m.path, false, m.sizeBytes || 58_000_000_000);
  }
  for (const p of [
    '/Media/剧集/星际牛仔 Cowboy Bebop',
    '/Media/剧集/星际牛仔 Cowboy Bebop/Cowboy.Bebop.S01E05.1080p.BluRay.mkv',
    '/Media/剧集/人生切割术 Severance/Season 2',
    '/Media/剧集/人生切割术 Severance/Season 2/Severance.S02E04.2160p.DV.mkv',
    '/Media/纪录片/地球脉动 第三季',
    '/Media/纪录片/地球脉动 第三季/Planet.Earth.III.S01E01.2160p.HDR.mkv',
    '/Media/电影/星际穿越 Interstellar (2014)/Interstellar.2014.IMAX.2160p.REMUX.mkv',
    '/Media/电影/星球大战 Star Wars',
  ])
    add(0, p, !/\.mkv$/.test(p), 31_400_000_000);
  add(1, '/cinema/Interstellar.Making.Of.mkv', false, 2_100_000_000);
  return { version: 1, sources, rows, crawling: false };
}

const MS_ITEMS: Omit<MSItem, 'serverId'>[] = [
  { id: 'e1', type: 'Movie', name: '星际穿越', originalTitle: 'Interstellar', year: 2014, genres: [], played: false, favorite: false },
  { id: 'e2', type: 'Series', name: '星际迷航：发现号', originalTitle: 'Star Trek: Discovery', year: 2017, genres: [], played: false, favorite: false },
  { id: 'e3', type: 'Movie', name: '沙丘', originalTitle: 'Dune', year: 2021, genres: [], played: false, favorite: false },
  { id: 'e4', type: 'Episode', name: '恢复期', seriesName: '人生切割术', parentIndex: 2, index: 4, year: 2025, genres: [], played: false, favorite: false },
];

export function mockMSItems(s: MountServer, text: string): MSItem[] {
  const q = parseQuery(text);
  return MS_ITEMS.filter((m) => score(prepare({ fields: [{ text: m.name, w: 1, py: true, fuzzy: true }, { text: m.originalTitle, w: 0.9, fuzzy: true }, { text: m.seriesName, w: 0.8, py: true }], year: m.year }), q) > 0).map((m) => ({ ...m, serverId: s.id }));
}

const ONLINE: MetaCandidate[] = [
  { source: 'tmdb', id: 1, kind: 'movie', title: '星际特工：千星之城', originalTitle: 'Valerian and the City of a Thousand Planets', year: 2017, overview: '', posterUrl: '', score: 70 },
  { source: 'tmdb', id: 2, kind: 'movie', title: '星际传奇', originalTitle: 'Pitch Black', year: 2000, overview: '', posterUrl: '', score: 60 },
  { source: 'tmdb', id: 3, kind: 'tv', title: '星际牛仔', originalTitle: 'Cowboy Bebop', year: 1998, overview: '', posterUrl: '', score: 65 },
  { source: 'tmdb', id: 4, kind: 'movie', title: '沙丘', originalTitle: 'Dune', year: 1984, overview: '', posterUrl: '', score: 55 },
];

export function mockOnline(text: string): MetaCandidate[] {
  const q = parseQuery(text);
  return ONLINE.filter((c) => score(prepare({ fields: [{ text: c.title, w: 1, py: true, fuzzy: true }, { text: c.originalTitle, w: 0.9, fuzzy: true }] }), q) > 0);
}
