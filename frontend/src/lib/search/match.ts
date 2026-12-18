import { isHan, pinyinOf, simplified } from './cjk';

/*
 * The search matcher: text is folded (case, full-width forms, accents,
 * Traditional -> Simplified, punctuation -> spaces), a query is split into
 * terms plus a year and a season/episode, and each term must match some
 * field of a document: as a substring, as pinyin (full or initials, "xjcy"
 * -> 星际穿越), or, for Latin words, with a typo or two.
 */

/* ---------- Folding ---------- */

const MARKS = /[̀-ͯ]/g;
const SPECIAL: Record<string, string> = { ß: 'ss', æ: 'ae', œ: 'oe', ø: 'o', đ: 'd', ł: 'l', þ: 'th', ı: 'i' };

/** The folded form of one character (may be '', ' ' or several chars). */
function foldChar(ch: string, cp: number): string {
  if (cp < 128) {
    if (cp >= 65 && cp <= 90) return String.fromCharCode(cp + 32);
    if ((cp >= 97 && cp <= 122) || (cp >= 48 && cp <= 57)) return ch;
    if (cp === 39) return ''; // apostrophes join: Schindler's -> schindlers
    return ' ';
  }
  if (isHan(cp)) return simplified(cp) ?? ch;
  if (cp >= 0xff01 && cp <= 0xff5e) return foldChar(String.fromCharCode(cp - 0xfee0), cp - 0xfee0);
  if (cp === 0x2019 || cp === 0x2018) return '';
  if ((cp >= 0x3000 && cp <= 0x303f) || (cp >= 0x2000 && cp <= 0x206f) || cp === 0xb7 || cp === 0x30fb || (cp >= 0xff5f && cp <= 0xff65) || cp === 0xa0) return ' ';
  const lower = ch.toLowerCase();
  if (SPECIAL[lower]) return SPECIAL[lower];
  if ((cp >= 0xc0 && cp <= 0x24f) || (cp >= 0x1e00 && cp <= 0x1eff)) return lower.normalize('NFD').replace(MARKS, '');
  const k = lower.normalize('NFKC');
  if (k === lower) return lower;
  let out = '';
  for (const c of k.toLowerCase().normalize('NFD').replace(MARKS, '')) out += c.codePointAt(0)! < 128 ? foldChar(c, c.codePointAt(0)!) : c;
  return out;
}

/** Folds text for matching; spaces collapse and trim. */
export function fold(s: string): string {
  let out = '';
  let space = true;
  for (let i = 0; i < s.length; i++) {
    let cp = s.charCodeAt(i);
    let ch = s[i];
    if (cp >= 0xd800 && cp <= 0xdbff && i + 1 < s.length) {
      cp = s.codePointAt(i)!;
      ch = s.slice(i, i + 2);
      i++;
    }
    const f = cp < 128 && ((cp >= 97 && cp <= 122) || (cp >= 48 && cp <= 57)) ? ch : foldChar(ch, cp);
    for (let j = 0; j < f.length; j++) {
      const c = f[j];
      if (c === ' ') {
        if (!space) out += ' ';
        space = true;
      } else {
        out += c;
        space = false;
      }
    }
  }
  return space && out.endsWith(' ') ? out.slice(0, -1) : out;
}

/** Folded text with, for each folded char, the index of its source char. */
export function foldWithMap(s: string): { f: string; map: number[] } {
  let out = '';
  const map: number[] = [];
  let space = true;
  for (let i = 0; i < s.length; i++) {
    const at = i;
    let cp = s.charCodeAt(i);
    let ch = s[i];
    if (cp >= 0xd800 && cp <= 0xdbff && i + 1 < s.length) {
      cp = s.codePointAt(i)!;
      ch = s.slice(i, i + 2);
      i++;
    }
    const f = foldChar(ch, cp);
    for (let j = 0; j < f.length; j++) {
      const c = f[j];
      if (c === ' ') {
        if (space) continue;
        space = true;
      } else space = false;
      out += c;
      map.push(at);
    }
  }
  if (out.endsWith(' ')) {
    out = out.slice(0, -1);
    map.pop();
  }
  return { f: out, map };
}

/* ---------- Season / episode / year ---------- */

const CN_DIGITS: Record<string, number> = { 零: 0, 〇: 0, 一: 1, 二: 2, 两: 2, 三: 3, 四: 4, 五: 5, 六: 6, 七: 7, 八: 8, 九: 9 };

/** "12", "十二", "二十三" -> number (0 when not a number). */
export function parseNum(s: string): number {
  if (/^\d+$/.test(s)) return parseInt(s, 10);
  let total = 0;
  let cur = 0;
  for (const ch of s) {
    if (ch === '十') {
      total += (cur || 1) * 10;
      cur = 0;
    } else if (ch === '百') {
      total += (cur || 1) * 100;
      cur = 0;
    } else if (ch in CN_DIGITS) cur = CN_DIGITS[ch];
    else return 0;
  }
  return total + cur;
}

const NUM = '(\\d{1,3}|[零〇一二两三四五六七八九十百]{1,4})';
const SE_PATTERNS: { re: RegExp; s?: number; e?: number }[] = [
  { re: /(?:^| )s(\d{1,2}) ?e(?:p ?)?(\d{1,4})(?= |$)/, s: 1, e: 2 },
  { re: /(?:^| )(\d{1,2})x(\d{2,3})(?= |$)/, s: 1, e: 2 },
  { re: new RegExp(`第 ?${NUM} ?季 ?第 ?${NUM} ?[集话話]`), s: 1, e: 2 },
  { re: /(?:^| )season ?(\d{1,2})(?= |$)/, s: 1 },
  { re: /(?:^| )s(\d{1,2})(?= |$)/, s: 1 },
  { re: new RegExp(`第 ?${NUM} ?季`), s: 1 },
  { re: /(?:^| )(?:episode|ep|e)(?: )?(\d{1,4})(?= |$)/, e: 1 },
  { re: new RegExp(`第 ?${NUM} ?[集话話]`), e: 1 },
];

/** Finds season / episode markers in folded text; `rest` is the text without them. */
export function findSE(f: string): { season: number; episode: number; rest: string } {
  let season = 0;
  let episode = 0;
  let rest = f;
  for (const p of SE_PATTERNS) {
    if ((p.s && season) || (p.e && episode)) continue;
    const m = rest.match(p.re);
    if (!m) continue;
    if (p.s) season = parseNum(m[p.s]);
    if (p.e) episode = parseNum(m[p.e]);
    rest = (rest.slice(0, m.index) + ' ' + rest.slice(m.index! + m[0].length)).replace(/ +/g, ' ').trim();
  }
  return { season, episode, rest };
}

/* ---------- Queries ---------- */

export interface Term {
  text: string;
  /** Only letters: may be pinyin. */
  letters: boolean;
  /** A Latin word long enough to forgive typos in. */
  fuzzy: boolean;
}

export interface Query {
  raw: string;
  terms: Term[];
  year: number;
  season: number;
  episode: number;
}

export function parseQuery(raw: string): Query {
  const se = findSE(fold(raw));
  let year = 0;
  const terms: Term[] = [];
  for (const tok of se.rest.split(' ')) {
    if (!tok) continue;
    if (!year && /^(19|20)\d{2}$/.test(tok)) {
      year = parseInt(tok, 10);
      continue;
    }
    terms.push({ text: tok, letters: /^[a-z][a-z0-9]*$/.test(tok), fuzzy: /^[a-z]{4,}$/.test(tok) });
  }
  return { raw, terms, year, season: se.season, episode: se.episode };
}

export function isEmptyQuery(q: Query): boolean {
  return !q.terms.length && !q.year && !q.season && !q.episode;
}

/* ---------- Documents ---------- */

export interface FieldInput {
  text: string | undefined | null;
  /** Weight: 1 a title, ~0.85 another title, ~0.6 a person, ~0.3 a path. */
  w: number;
  /** Match pinyin in it (titles, names). */
  py?: boolean;
  /** Forgive typos in its Latin words. */
  fuzzy?: boolean;
  /** Counts only for queries with a season or episode (an episode's show title). */
  ctx?: boolean;
}

export interface DocInput {
  fields: FieldInput[];
  year?: number;
  season?: number;
  episode?: number;
  /** Read a season / episode from the first field when none is given (file names). */
  parseSE?: boolean;
}

interface Unit {
  /** Pinyin readings of a character, or the character itself. */
  o: string[];
  han: boolean;
  /** Index in the folded field. */
  i: number;
}

interface PField {
  f: string;
  w: number;
  units: Unit[] | null;
  mask: number;
  /** Latin words, as ids in the shared vocabulary (typo matching). */
  words: Int32Array | null;
  ctx: boolean;
}

/* Every Latin word of every prepared field, once: a query measures each
   word's distance to its terms once, not once per document. */
const VOCAB: string[] = [];
const VOCAB_ID = new Map<string, number>();

function wordId(w: string): number {
  let id = VOCAB_ID.get(w);
  if (id === undefined) {
    id = VOCAB.length;
    VOCAB.push(w);
    VOCAB_ID.set(w, id);
  }
  return id;
}

export interface Prepared {
  fields: PField[];
  year: number;
  season: number;
  episode: number;
}

function unitsOf(f: string): { units: Unit[]; mask: number } | null {
  let han = false;
  const units: Unit[] = [];
  let mask = 0;
  for (let i = 0; i < f.length; i++) {
    let cp = f.charCodeAt(i);
    const at = i;
    if (cp >= 0xd800 && cp <= 0xdbff) {
      cp = f.codePointAt(i)!;
      i++;
    }
    if (cp === 32) continue;
    if (isHan(cp)) {
      const r = pinyinOf(cp);
      units.push({ o: r ?? [], han: true, i: at });
      if (r) {
        han = true;
        for (const s of r) mask |= 1 << (s.charCodeAt(0) - 97);
      }
    } else if ((cp >= 97 && cp <= 122) || (cp >= 48 && cp <= 57)) {
      units.push({ o: [String.fromCharCode(cp)], han: false, i: at });
      if (cp >= 97) mask |= 1 << (cp - 97);
    } else units.push({ o: [], han: false, i: at });
  }
  return han ? { units, mask } : null;
}

export function prepare(d: DocInput): Prepared {
  const fields: PField[] = [];
  for (const fi of d.fields) {
    if (!fi.text) continue;
    const f = fold(fi.text);
    if (!f) continue;
    const u = fi.py ? unitsOf(f) : null;
    let words: Int32Array | null = null;
    if (fi.fuzzy) {
      const ws = f.split(' ').filter((w) => w.length >= 3 && /^[a-z]+$/.test(w));
      if (ws.length) words = Int32Array.from(ws, wordId);
    }
    fields.push({ f, w: fi.w, units: u?.units ?? null, mask: u?.mask ?? 0, words, ctx: Boolean(fi.ctx) });
  }
  let season = d.season ?? 0;
  let episode = d.episode ?? 0;
  if (d.parseSE && !season && !episode && fields[0]) {
    const se = findSE(fields[0].f);
    season = se.season;
    episode = se.episode;
  }
  return { fields, year: d.year ?? 0, season, episode };
}

/* ---------- Pinyin ---------- */

interface PyHit {
  start: number;
  end: number;
  full: boolean;
}

/** Matches letters against characters' readings: each character takes its
 * whole syllable or a prefix of it ("xingjcy", "xjcy"), digits and Latin
 * letters take themselves; the match is a contiguous run of characters. */
export function matchPinyin(units: Unit[], q: string): PyHit | null {
  if (q.length < 2) return null;
  const n = units.length;
  const c0 = q[0];
  budget = 4000;
  for (let s = 0; s < n; s++) {
    const o = units[s].o;
    let ok = false;
    for (let k = 0; k < o.length; k++) if (o[k][0] === c0) ok = true;
    if (!ok) continue;
    const hit = walk(units, s, q, 0, 0, true);
    if (hit) return { start: s, end: hit.end, full: hit.full };
  }
  return null;
}

/** Steps left for one field: repeated characters cannot blow the search up. */
let budget = 0;

function walk(units: Unit[], ui: number, q: string, qi: number, hanUsed: number, full: boolean): { end: number; full: boolean } | null {
  if (--budget < 0) return null;
  if (qi === q.length) {
    // Some character must be read, and an abbreviation must span two
    // characters or more (one syllable's prefix is noise).
    if (!hanUsed || (!full && hanUsed < 2)) return null;
    return { end: ui, full };
  }
  if (ui >= units.length) return null;
  const u = units[ui];
  if (!u.han) {
    if (u.o.length && u.o[0] === q[qi]) return walk(units, ui + 1, q, qi + 1, hanUsed, full);
    return null;
  }
  for (const r of u.o) {
    const max = Math.min(r.length, q.length - qi);
    // The longest common start of the reading and the rest of the query.
    let common = 0;
    while (common < max && r.charCodeAt(common) === q.charCodeAt(qi + common)) common++;
    for (let k = common; k >= 1; k--) {
      const res = walk(units, ui + 1, q, qi + k, hanUsed + 1, full && k === r.length);
      if (res) return res;
    }
  }
  return null;
}

/* ---------- Typos ---------- */

/** Optimal string alignment distance, or max+1 once it exceeds max. */
export function editDistance(a: string, b: string, max: number): number {
  const la = a.length;
  const lb = b.length;
  if (Math.abs(la - lb) > max) return max + 1;
  let prev2: number[] = [];
  let prev = Array.from({ length: lb + 1 }, (_, j) => j);
  for (let i = 1; i <= la; i++) {
    const cur = [i];
    let rowMin = i;
    for (let j = 1; j <= lb; j++) {
      const cost = a.charCodeAt(i - 1) === b.charCodeAt(j - 1) ? 0 : 1;
      let v = Math.min(prev[j] + 1, cur[j - 1] + 1, prev[j - 1] + cost);
      if (i > 1 && j > 1 && a.charCodeAt(i - 1) === b.charCodeAt(j - 2) && a.charCodeAt(i - 2) === b.charCodeAt(j - 1)) v = Math.min(v, prev2[j - 2] + 1);
      cur.push(v);
      if (v < rowMin) rowMin = v;
    }
    if (rowMin > max) return max + 1;
    prev2 = prev;
    prev = cur;
  }
  return prev[lb];
}

/** How far a word is from a query term, as a whole word or as its start
 * (typing "interstel" for interstellar, +0.5); max+1 when too far. */
function wordDistance(term: string, word: string, max: number): number {
  let d = max + 1;
  if (Math.abs(word.length - term.length) <= max) d = editDistance(term, word, max);
  if (d > max && term.length >= 5 && word.length > term.length) d = editDistance(term, word.slice(0, term.length), max) + 0.5;
  return d;
}

/** One query's cache: each term's distance to each vocabulary word. */
export interface ScoreCtx {
  dist: Map<string, Float32Array>;
}

export function newScoreCtx(): ScoreCtx {
  return { dist: new Map() };
}

function termDistance(ctx: ScoreCtx, term: string, id: number, max: number): number {
  let arr = ctx.dist.get(term);
  if (!arr || arr.length <= id) {
    const next = new Float32Array(Math.max(VOCAB.length, id + 1)).fill(-1);
    if (arr) next.set(arr);
    arr = next;
    ctx.dist.set(term, arr);
  }
  let d = arr[id];
  if (d < 0) arr[id] = d = wordDistance(term, VOCAB[id], max);
  return d;
}

const maxTypos = (t: string) => (t.length >= 8 ? 2 : 1);

/* ---------- Scoring ---------- */

function substringScore(f: string, t: Term): number {
  const idx = f.indexOf(t.text);
  if (idx < 0) return 0;
  const wordStart = idx === 0 || f.charCodeAt(idx - 1) === 32;
  const ascii = t.text.charCodeAt(0) < 128;
  // A short Latin term counts only at the start of a word ("an" is not in "planet").
  if (ascii && !wordStart && t.text.length <= 2) return 0;
  let s = ascii && !wordStart ? 0.7 : 1;
  if (idx === 0) s += f.length === t.text.length ? 0.8 : 0.4;
  else if (wordStart) s += 0.25;
  return s + (0.3 * t.text.length) / f.length;
}

/** Scores a document (0: no match). ctx caches typo distances for one query. */
export function score(d: Prepared, q: Query, ctx: ScoreCtx = newScoreCtx()): number {
  if (q.season && d.season !== q.season) return 0;
  if (q.episode && d.episode !== q.episode) return 0;
  const useCtx = Boolean(q.season || q.episode);
  let total = 0;
  if (q.year) {
    if (d.year === q.year) total += 0.6;
    else {
      const y = String(q.year);
      let best = 0;
      for (const fl of d.fields) if ((!fl.ctx || useCtx) && fl.f.includes(y)) best = Math.max(best, 0.4 * fl.w);
      if (!best) return 0;
      total += best;
    }
  }
  for (const t of q.terms) {
    let best = 0;
    for (const fl of d.fields) {
      if (fl.ctx && !useCtx) continue;
      const s = substringScore(fl.f, t) * fl.w;
      if (s > best) best = s;
    }
    if (!best && t.letters && t.text.length >= 2) {
      const bit = 1 << (t.text.charCodeAt(0) - 97);
      for (const fl of d.fields) {
        if (!fl.units || !(fl.mask & bit) || (fl.ctx && !useCtx)) continue;
        const h = matchPinyin(fl.units, t.text);
        if (!h) continue;
        let s = h.full ? 0.85 : 0.7;
        if (h.start === 0) s += 0.2;
        if (h.start === 0 && h.end === fl.units.length) s += 0.3;
        s *= fl.w;
        if (s > best) best = s;
      }
    }
    if (!best && t.fuzzy) {
      const max = maxTypos(t.text);
      for (const fl of d.fields) {
        if (!fl.words || (fl.ctx && !useCtx)) continue;
        for (let wi = 0; wi < fl.words.length; wi++) {
          const dist = termDistance(ctx, t.text, fl.words[wi], max);
          if (dist > max + 0.5) continue;
          const s = (dist <= 1 ? 0.55 : dist <= 1.5 ? 0.5 : dist <= 2 ? 0.4 : 0.35) * fl.w;
          if (s > best) best = s;
        }
      }
    }
    if (!best) return 0;
    total += best;
  }
  if (!q.terms.length && !q.year) return q.season || q.episode ? 0.5 : 0;
  return total;
}

/* ---------- Highlighting ---------- */

/** The ranges [start, end) of `text` that the query matched, for marking. */
export function highlight(text: string, q: Query): [number, number][] {
  if (!text) return [];
  const { f, map } = foldWithMap(text);
  const out: [number, number][] = [];
  const end = (k: number) => {
    const at = map[k];
    const cp = text.codePointAt(at) ?? 0;
    return at + (cp > 0xffff ? 2 : 1);
  };
  const mark = (from: number, to: number) => {
    if (from < to) out.push([map[from], end(to - 1)]);
  };
  const terms = q.terms.map((t) => t.text);
  if (q.year) terms.push(String(q.year));
  let units: Unit[] | null | undefined;
  for (let ti = 0; ti < terms.length; ti++) {
    const t = terms[ti];
    let idx = f.indexOf(t);
    if (idx >= 0) {
      while (idx >= 0) {
        mark(idx, idx + t.length);
        idx = f.indexOf(t, idx + t.length);
      }
      continue;
    }
    const term = q.terms[ti];
    if (!term) continue;
    if (term.letters) {
      if (units === undefined) units = unitsOf(f)?.units ?? null;
      const h = units ? matchPinyin(units, t) : null;
      if (h) {
        for (let u = h.start; u < h.end; u++) {
          const i0 = units![u].i;
          mark(i0, i0 + (f.codePointAt(i0)! > 0xffff ? 2 : 1));
        }
        continue;
      }
    }
    if (term.fuzzy) {
      const max = maxTypos(t);
      let pos = 0;
      for (const w of f.split(' ')) {
        if (w.length >= 3 && wordDistance(t, w, max) <= max + 0.5) mark(pos, pos + w.length);
        pos += w.length + 1;
      }
    }
  }
  // Season / episode markers ("S02E04", "第4集") the query asked for.
  if (q.season || q.episode) {
    for (const p of SE_PATTERNS) {
      if (!((q.season && p.s) || (q.episode && p.e))) continue;
      const re = new RegExp(p.re.source, 'g');
      let m: RegExpExecArray | null;
      while ((m = re.exec(f))) {
        if ((q.season && p.s && parseNum(m[p.s]) !== q.season) || (q.episode && p.e && parseNum(m[p.e]) !== q.episode)) continue;
        const a = f[m.index] === ' ' ? m.index + 1 : m.index;
        mark(a, m.index + m[0].length);
      }
    }
  }
  out.sort((a, b) => a[0] - b[0]);
  const merged: [number, number][] = [];
  for (const r of out) {
    const last = merged[merged.length - 1];
    if (last && r[0] <= last[1]) last[1] = Math.max(last[1], r[1]);
    else merged.push([r[0], r[1]]);
  }
  return merged;
}
