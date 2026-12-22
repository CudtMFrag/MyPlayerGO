import { t } from '../../i18n';
import type { IconName } from '../../components/icons/Icon';
import type { IptvChannel } from '../iptv';
import { workKey } from '../workKey';
import type { FolderShortcut, MediaItem, MetaCandidate, MountServer, MSItem } from '../../types/app';
import { isEmptyQuery, newScoreCtx, prepare, score, type FieldInput, type Prepared, type Query } from './match';
import type { FileIndex, Scope, SMeta } from './sources';

/*
 * The search's documents and how a query runs over them: films, series and
 * episodes of the library (with their scraped titles, people and genres),
 * the people themselves, files and folders of the shares, TV channels and
 * the app's own pages and actions. Results come back grouped.
 */

export type GroupId = 'films' | 'series' | 'episodes' | 'music' | 'people' | 'channels' | 'servers' | 'folders' | 'files' | 'actions' | 'online';

export const GROUP_ORDER: GroupId[] = ['films', 'series', 'episodes', 'people', 'music', 'channels', 'servers', 'folders', 'files', 'actions', 'online'];

/** A group's weight when groups are ordered by their best hit. */
const GROUP_WEIGHT: Record<GroupId, number> = { films: 1, series: 1, episodes: 0.85, music: 0.9, people: 0.9, channels: 0.9, servers: 0.7, folders: 0.8, files: 0.72, actions: 0.95, online: 0.5 };

const SCOPE_GROUPS: Record<Scope, GroupId[]> = {
  all: ['films', 'series', 'episodes', 'music', 'people', 'channels', 'servers', 'folders', 'files', 'actions'],
  library: ['films', 'series', 'episodes', 'music', 'people'],
  files: ['folders', 'files'],
  servers: ['servers'],
  iptv: ['channels'],
  online: ['online'],
};

export function scopeHas(scope: Scope, g: GroupId): boolean {
  return SCOPE_GROUPS[scope].includes(g);
}

export interface ActionDef {
  id: string;
  icon: IconName;
  label: string;
  /** Where it lives ("设置"), shown beside the label. */
  place?: string;
  keywords: string;
}

export interface FileRef {
  src: string;
  serverId: string;
  shortcutId?: string;
  path: string;
  dir: boolean;
  /** The source's name (a server, a local folder). */
  sourceName: string;
}

export interface Hit {
  key: string;
  group: GroupId;
  title: string;
  /** A second line (original title, folder, what is on now). */
  sub?: string;
  /** A short fact at the end (a year). */
  side?: string;
  art?: string;
  shape: 'poster' | 'square' | 'round' | 'wide';
  icon?: IconName;
  /** Letters drawn on a coloured tile (a channel without a logo). */
  monogram?: string;
  badges?: string[];
  progress?: number;
  score: number;
  item?: MediaItem;
  episodes?: MediaItem[];
  person?: string;
  channel?: IptvChannel;
  file?: FileRef;
  ms?: MSItem;
  online?: MetaCandidate;
  action?: ActionDef;
}

export interface Facts {
  uhd: boolean;
  hdr: boolean;
  dv: boolean;
  /** Filter key of where it is: a server id or "sc:<shortcut>". */
  source: string;
  path: string;
}

export interface Doc {
  prep: Prepared;
  hit: Omit<Hit, 'score'>;
  facts?: Facts;
  /** A library file found again in the file index (hidden under 全部). */
  dup?: boolean;
}

export interface Filters {
  uhd?: boolean;
  hdr?: boolean;
  dv?: boolean;
  unwatched?: boolean;
  watching?: boolean;
  source?: string;
}

export function hasFilters(f: Filters): boolean {
  return Boolean(f.uhd || f.hdr || f.dv || f.unwatched || f.watching || f.source);
}

/* ---------- Helpers ---------- */

export function metaKeyOf(serverId: string, path: string): string {
  return `${serverId}|${path}`;
}

export function baseName(p: string): string {
  const n = p.split('?')[0].replace(/[\\/]+$/, '').split(/[\\/]/).pop() || p;
  try {
    return /^https?:/i.test(p) ? decodeURIComponent(n) : n;
  } catch {
    return n;
  }
}

function parentPath(p: string): string {
  const s = p.replace(/[\\/]+$/, '');
  const i = Math.max(s.lastIndexOf('/'), s.lastIndexOf('\\'));
  return i > 0 ? s.slice(0, i) : '';
}

const UHD = /(2160p|\b4k\b|\buhd\b)/i;
const DV = /(\bdv\b|dovi|dolby[ ._-]?vision)/i;
const HDR = /(hdr10\+?|\bhdr\b|\bhlg\b)/i;

function factsOfItem(item: MediaItem): Facts {
  const dv = item.hdrFormat?.startsWith('DV') || DV.test(item.path);
  return {
    uhd: item.resolution === '4K' || UHD.test(item.path),
    dv,
    hdr: dv || (item.hdrFormat && item.hdrFormat !== 'SDR') || HDR.test(item.path),
    source: item.serverId === 'local' && item.shortcutId ? `sc:${item.shortcutId}` : item.serverId,
    path: item.path,
  };
}

export function badgesOf(f: Facts | undefined): string[] {
  if (!f) return [];
  const out: string[] = [];
  if (f.uhd) out.push('4K');
  if (f.dv) out.push('DV');
  else if (f.hdr) out.push('HDR');
  return out;
}

const pad = (n: number) => String(n).padStart(2, '0');
export const epCode = (s?: number, e?: number) => (s && e ? `S${pad(s)}E${pad(e)}` : '');

/* ---------- Library ---------- */

export interface LibraryDocs {
  docs: Doc[];
  /** Genres by how many films have them (suggestions). */
  genres: [string, number][];
  years: number[];
  /** Keys ("serverId|path") of library files (file results hide them under 全部). */
  keys: Set<string>;
}

export function buildLibrary(media: MediaItem[], metas: Map<string, SMeta>, showScraped: boolean): LibraryDocs {
  const docs: Doc[] = [];
  const keys = new Set<string>();
  const genres = new Map<string, number>();
  const years = new Map<number, number>();
  const people = new Map<string, { count: number; image?: string; director: boolean; titles: string[] }>();
  const series = new Map<string, { meta: SMeta; items: MediaItem[] }>();
  const singles: { item: MediaItem; meta?: SMeta }[] = [];

  for (const item of media) {
    if (!item.path) continue;
    const key = metaKeyOf(item.serverId, item.path);
    keys.add(key);
    const m = metas.get(key);
    const sk = m && m.kind === 'tv' && m.season && m.episode ? workKey(m) : '';
    if (m && sk) {
      const g = series.get(sk);
      if (g) {
        g.items.push(item);
        if (!g.meta.posterUrl && m.posterUrl) g.meta = m;
      } else series.set(sk, { meta: m, items: [item] });
    } else singles.push({ item, meta: m });
    if (m) {
      for (const g of m.genres ?? []) genres.set(g, (genres.get(g) ?? 0) + 1);
      if (m.year) years.set(m.year, (years.get(m.year) ?? 0) + 1);
    }
  }

  const addPeople = (m: SMeta, titleOf: string) => {
    (m.cast ?? []).slice(0, 8).forEach((name, i) => {
      if (!name) return;
      const p = people.get(name) ?? { count: 0, director: false, titles: [] };
      if (!p.titles.includes(titleOf)) {
        p.count++;
        p.titles.push(titleOf);
      }
      p.image = p.image || m.castImages?.[i] || undefined;
      people.set(name, p);
    });
    for (const name of m.directors ?? []) {
      const p = people.get(name) ?? { count: 0, director: false, titles: [] };
      p.director = true;
      if (!p.titles.includes(titleOf)) {
        p.count++;
        p.titles.push(titleOf);
      }
      people.set(name, p);
    }
  };

  const titleFields = (m: SMeta | undefined, own: string, shown: string): FieldInput[] => {
    const f: FieldInput[] = [{ text: shown, w: 1, py: true, fuzzy: true }];
    if (m?.title && m.title !== shown) f.push({ text: m.title, w: 0.95, py: true, fuzzy: true });
    if (m?.originalTitle && m.originalTitle !== shown) f.push({ text: m.originalTitle, w: 0.85, py: true, fuzzy: true });
    if (own && own !== shown) f.push({ text: own, w: 0.8, py: true, fuzzy: true });
    return f;
  };
  const peopleFields = (m: SMeta | undefined): FieldInput[] => {
    if (!m) return [];
    const f: FieldInput[] = [];
    for (const n of (m.directors ?? []).slice(0, 3)) f.push({ text: n, w: 0.62, py: true, fuzzy: true });
    for (const n of (m.cast ?? []).slice(0, 8)) f.push({ text: n, w: 0.6, py: true, fuzzy: true });
    if (m.genres?.length) f.push({ text: m.genres.join(' '), w: 0.45 });
    return f;
  };

  // Several files of one matched film (versions, copies) are one result:
  // the best version stands for them, every file name stays searchable.
  const versions = new Map<string, { item: MediaItem; meta?: SMeta }[]>();
  for (const one of singles) {
    const m = one.meta;
    const k = m && workKey(m) ? `${workKey(m)}|${m.kind}|${m.season ?? 0}|${m.episode ?? 0}` : `item|${one.item.id}`;
    const list = versions.get(k);
    if (list) list.push(one);
    else versions.set(k, [one]);
  }
  const rank = (it: MediaItem) => {
    const f = factsOfItem(it);
    return (f.uhd ? 4 : 0) + (f.dv ? 2 : f.hdr ? 1 : 0) + Math.min(1, (it.sizeBytes ?? 0) / 1e12);
  };
  for (const group of versions.values()) {
    group.sort((a, b) => rank(b.item) - rank(a.item));
    const { item, meta: m } = group[0];
    const shown = (showScraped && m?.title) || item.title;
    const facts = factsOfItem(item);
    const music = item.kind === 'music';
    const year = m?.year || item.year || 0;
    if (m) addPeople(m, shown);
    const orig = m?.originalTitle && m.originalTitle !== shown ? m.originalTitle : item.originalTitle && item.originalTitle !== shown ? item.originalTitle : '';
    const others: FieldInput[] = group.slice(1).map((g) => ({ text: baseName(g.item.path), w: 0.3, fuzzy: true }));
    docs.push({
      prep: prepare({
        fields: [...titleFields(m, item.title, shown), ...peopleFields(m), { text: baseName(item.path), w: 0.3, fuzzy: true }, ...others, { text: parentPath(item.path), w: 0.2 }],
        year,
        season: m?.season,
        episode: m?.episode,
        parseSE: !m,
      }),
      hit: {
        key: `lib:${item.id}`,
        group: music ? 'music' : 'films',
        title: shown,
        sub: [orig || item.library || '', group.length > 1 ? t('search.versions', { count: group.length }) : ''].filter(Boolean).join('  ') || undefined,
        side: year ? String(year) : undefined,
        art: item.posterUrl || m?.posterUrl,
        shape: music ? 'square' : 'poster',
        icon: music ? 'music' : 'film',
        badges: music ? [] : badgesOf(facts),
        progress: item.progress > 0.02 && item.progress < 0.95 ? item.progress : undefined,
        item,
      },
      facts,
    });
  }

  for (const [sk, g] of series) {
    const m = g.meta;
    if (g.items.length < 2) {
      // One episode here: it stands as itself.
      const item = g.items[0];
      const facts = factsOfItem(item);
      addPeople(m, m.title);
      docs.push({
        prep: prepare({ fields: [...titleFields(m, item.title, m.title), { text: m.episodeTitle, w: 0.9, py: true, fuzzy: true }, ...peopleFields(m), { text: baseName(item.path), w: 0.3, fuzzy: true }], year: m.year, season: m.season, episode: m.episode }),
        hit: { key: `lib:${item.id}`, group: 'episodes', title: `${m.title} ${epCode(m.season, m.episode)}`, sub: m.episodeTitle || undefined, side: m.year ? String(m.year) : undefined, art: m.stillUrl || m.posterUrl || item.posterUrl, shape: 'wide', icon: 'film', badges: badgesOf(facts), item },
        facts,
      });
      continue;
    }
    addPeople(m, m.title);
    const first = g.items[0];
    const facts = factsOfItem(first);
    const seasons = new Set<number>();
    for (const it of g.items) {
      const em = metas.get(metaKeyOf(it.serverId, it.path));
      if (em?.season) seasons.add(em.season);
    }
    docs.push({
      prep: prepare({ fields: [...titleFields(m, '', m.title), ...peopleFields(m)], year: m.year }),
      hit: {
        key: `series:${sk}`,
        group: 'series',
        title: m.title,
        sub: [m.originalTitle && m.originalTitle !== m.title ? m.originalTitle : '', t('search.episodesCount', { count: g.items.length })].filter(Boolean).join('  '),
        side: m.year ? String(m.year) : undefined,
        art: m.posterUrl || first.posterUrl,
        shape: 'poster',
        icon: 'tv',
        badges: badgesOf(facts),
        episodes: g.items,
      },
      facts,
    });
    for (const it of g.items) {
      const em = metas.get(metaKeyOf(it.serverId, it.path)) ?? m;
      const ef = factsOfItem(it);
      docs.push({
        prep: prepare({
          fields: [{ text: em.episodeTitle, w: 1, py: true, fuzzy: true }, { text: m.title, w: 0.55, py: true, fuzzy: true, ctx: true }, { text: m.originalTitle, w: 0.5, py: true, fuzzy: true, ctx: true }, { text: baseName(it.path), w: 0.35, fuzzy: true }],
          year: em.year,
          season: em.season,
          episode: em.episode,
        }),
        hit: { key: `lib:${it.id}`, group: 'episodes', title: `${m.title} ${epCode(em.season, em.episode)}`, sub: em.episodeTitle || undefined, art: em.stillUrl || m.posterUrl, shape: 'wide', icon: 'film', badges: badgesOf(ef), item: it },
        facts: ef,
      });
    }
  }

  for (const [name, p] of people) {
    docs.push({
      prep: prepare({ fields: [{ text: name, w: 1, py: true, fuzzy: true }] }),
      hit: {
        key: `person:${name}`,
        group: 'people',
        title: name,
        sub: p.director ? t('search.personDirector', { count: p.count }) : t('search.personWorks', { count: p.count }),
        art: p.image,
        shape: 'round',
        icon: 'user',
        person: name,
      },
    });
  }

  return {
    docs,
    genres: [...genres].sort((a, b) => b[1] - a[1]),
    years: [...years].sort((a, b) => b[0] - a[0]).map(([y]) => y),
    keys,
  };
}

/* ---------- Files ---------- */

export function buildFiles(index: FileIndex | null, servers: MountServer[], shortcuts: FolderShortcut[], metas: Map<string, SMeta>, libraryKeys: Set<string>, showScraped: boolean): Doc[] {
  if (!index) return [];
  const docs: Doc[] = [];
  const srcInfo = index.sources.map((src) => {
    if (src.startsWith('srv:')) {
      const s = servers.find((x) => x.id === src.slice(4));
      return s ? { src, serverId: s.id, name: s.name, root: '' } : null;
    }
    const sc = shortcuts.find((x) => x.id === src.slice(3));
    return sc ? { src, serverId: 'local', shortcutId: sc.id, name: sc.name, root: sc.path } : null;
  });
  for (const [si, path, dir, size] of index.rows) {
    const s = srcInfo[si];
    if (!s) continue;
    const name = baseName(path);
    // The key a library item or a match of this file has.
    const full = s.root ? s.root.replace(/[\\/]+$/, '') + path.replace(/\//g, '\\') : path;
    const key = metaKeyOf(s.serverId, full);
    const m = dir ? undefined : metas.get(key);
    const facts: Facts = { uhd: UHD.test(name), dv: DV.test(name), hdr: DV.test(name) || HDR.test(name), source: s.shortcutId ? `sc:${s.shortcutId}` : s.serverId, path };
    const parent = parentPath(path) || '/';
    const fields: FieldInput[] = [{ text: name, w: 1, py: true, fuzzy: true }];
    if (m) fields.push({ text: m.title, w: 0.9, py: true, fuzzy: true }, { text: m.originalTitle, w: 0.8, py: true, fuzzy: true });
    fields.push({ text: parent, w: 0.3 });
    docs.push({
      prep: prepare({ fields, parseSE: true, year: m?.year }),
      hit: {
        key: `file:${s.src}:${path}`,
        group: dir ? 'folders' : 'files',
        title: name,
        sub: m && showScraped && m.title ? `${m.title}  ${s.name}  ${parent}` : `${s.name}  ${parent}`,
        side: !dir && size > 0 ? fmtSize(size) : undefined,
        art: m?.posterUrl,
        shape: m?.posterUrl ? 'poster' : 'square',
        icon: dir ? 'folder' : /\.(mp3|flac|m4a|aac|wav|ogg|opus|ape|wv|dsf|dff|wma)$/i.test(name) ? 'music' : /\.iso$/i.test(name) ? 'disc' : 'film',
        badges: dir ? [] : badgesOf(facts),
        file: { src: s.src, serverId: s.serverId, shortcutId: s.shortcutId, path, dir: Boolean(dir), sourceName: s.name },
      },
      facts,
      dup: !dir && libraryKeys.has(key),
    });
  }
  return docs;
}

export function fmtSize(b: number): string {
  if (b >= 1e12) return `${(b / 1e12).toFixed(1)} TB`;
  if (b >= 1e9) return `${(b / 1e9).toFixed(1)} GB`;
  if (b >= 1e6) return `${Math.round(b / 1e6)} MB`;
  return `${Math.max(1, Math.round(b / 1e3))} KB`;
}

/* ---------- Channels ---------- */

export function buildChannels(channels: IptvChannel[]): Doc[] {
  return channels.map((c) => ({
    prep: prepare({
      fields: [
        { text: c.name, w: 1, py: true, fuzzy: true },
        { text: c.tvgName, w: 0.8, py: true, fuzzy: true },
        { text: c.now?.title, w: 0.5, py: true },
        { text: c.group, w: 0.4, py: true },
      ],
    }),
    hit: {
      key: `ch:${c.id}`,
      group: 'channels',
      title: c.name,
      sub: c.now?.title ? t('search.onNow', { title: c.now.title }) : c.group || undefined,
      side: c.number ? String(c.number) : undefined,
      art: c.logo,
      shape: 'square',
      icon: 'tv',
      monogram: c.name,
      channel: c,
    },
  }));
}

/* ---------- Actions ---------- */

export function buildActions(actions: ActionDef[]): Doc[] {
  return actions.map((a) => ({
    prep: prepare({ fields: [{ text: a.label, w: 1, py: true, fuzzy: true }, { text: a.place, w: 0.5, py: true }, { text: a.keywords, w: 0.7, py: true, fuzzy: true }] }),
    hit: { key: `act:${a.id}`, group: 'actions', title: a.label, sub: a.place, shape: 'square', icon: a.icon, action: a },
  }));
}

/* ---------- Running a query ---------- */

export interface Group {
  id: GroupId;
  hits: Hit[];
  total: number;
}

export interface Result {
  groups: Group[];
  total: number;
  ms: number;
}

export interface WatchInfo {
  /** Progress (0-1) of files by path, from the history. */
  progress: Map<string, number>;
  /** Whether a file is marked watched. */
  watched?: (item: MediaItem) => boolean;
}

function passes(d: Doc, f: Filters, w: WatchInfo | undefined): boolean {
  const facts = d.facts;
  if (!facts) return !(f.uhd || f.hdr || f.dv || f.unwatched || f.watching || f.source);
  if (f.uhd && !facts.uhd) return false;
  if (f.dv && !facts.dv) return false;
  if (f.hdr && !facts.hdr) return false;
  if (f.source && facts.source !== f.source) return false;
  if (f.unwatched || f.watching) {
    const items = d.hit.episodes ?? (d.hit.item ? [d.hit.item] : []);
    const prog = (it: MediaItem) => (w?.watched?.(it) ? 1 : undefined) ?? w?.progress.get(it.path) ?? it.progress ?? 0;
    if (!items.length) return !f.watching && Boolean(f.unwatched) && !(w?.progress.get(facts.path));
    const ps = items.map(prog);
    if (f.unwatched && ps.some((p) => p > 0.02)) return false;
    if (f.watching && !ps.some((p) => p > 0.02 && p < 0.95)) return false;
  }
  return true;
}

/** Runs a query over the documents of a scope; perGroup caps each group's hits. */
export function runQuery(docs: Doc[], q: Query, scope: Scope, perGroup: number, filters: Filters = {}, watch?: WatchInfo): Result {
  const t0 = performance.now();
  const groups = new Map<GroupId, Hit[]>();
  if (isEmptyQuery(q) && !hasFilters(filters)) return { groups: [], total: 0, ms: 0 };
  const allowed = new Set(SCOPE_GROUPS[scope]);
  const filtering = hasFilters(filters);
  const ctx = newScoreCtx();
  const empty = isEmptyQuery(q);
  for (const d of docs) {
    const g = d.hit.group;
    if (!allowed.has(g)) continue;
    if (d.dup && scope === 'all') continue;
    if (filtering && !passes(d, filters, watch)) continue;
    const s = empty ? 1 : score(d.prep, q, ctx);
    if (s <= 0) continue;
    let list = groups.get(g);
    if (!list) groups.set(g, (list = []));
    list.push({ ...d.hit, score: s });
  }
  const out: Group[] = [];
  let total = 0;
  for (const [id, hits] of groups) {
    hits.sort((a, b) => b.score - a.score || a.title.length - b.title.length || a.title.localeCompare(b.title));
    total += hits.length;
    out.push({ id, hits: hits.slice(0, perGroup), total: hits.length });
  }
  orderGroups(out);
  return { groups: out, total, ms: performance.now() - t0 };
}

/** Orders groups by their best hit (weighted by kind), ties in the default order. */
export function orderGroups(groups: Group[]) {
  const best = (g: Group) => (g.hits[0]?.score ?? 0) * GROUP_WEIGHT[g.id];
  groups.sort((a, b) => best(b) - best(a) || GROUP_ORDER.indexOf(a.id) - GROUP_ORDER.indexOf(b.id));
}
