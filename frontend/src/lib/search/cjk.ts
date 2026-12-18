/*
 * Chinese character tables for search: Traditional -> Simplified folding
 * and toneless pinyin readings. The tables (cjkData.ts, ~45 KB) load on
 * demand; until then matching works without them.
 */

let t2s: Map<number, string> | null = null;
let readings: Map<number, string[]> | null = null;
let loading: Promise<void> | null = null;
let version = 0;
const listeners = new Set<() => void>();

export interface CjkTables {
  PINYIN: string;
  T2S_T: string;
  T2S_S: string;
}

/** Installs the tables (the app loads them lazily; tests pass them in). */
export function installCjk(d: CjkTables) {
  const ts = new Map<number, string>();
  const tt = Array.from(d.T2S_T);
  const ss = Array.from(d.T2S_S);
  for (let i = 0; i < tt.length; i++) ts.set(tt[i].codePointAt(0)!, ss[i]);
  const py = new Map<number, string[]>();
  for (const group of d.PINYIN.split('|')) {
    let j = 0;
    while (j < group.length && group.charCodeAt(j) >= 97 && group.charCodeAt(j) <= 122) j++;
    const syl = group.slice(0, j);
    for (const ch of group.slice(j)) {
      const cp = ch.codePointAt(0)!;
      const cur = py.get(cp);
      if (cur) cur.push(syl);
      else py.set(cp, [syl]);
    }
  }
  t2s = ts;
  readings = py;
  version++;
  listeners.forEach((f) => f());
}

/** Loads the tables once (a separate chunk). */
export function loadCjk(): Promise<void> {
  if (readings) return Promise.resolve();
  if (!loading) loading = import('./cjkData').then((m) => installCjk(m)).catch(() => {
    loading = null;
  });
  return loading;
}

export function cjkReady(): boolean {
  return readings !== null;
}

/** Bumped when the tables arrive (prepared documents must be rebuilt). */
export function cjkVersion(): number {
  return version;
}

export function onCjk(f: () => void): () => void {
  listeners.add(f);
  return () => listeners.delete(f);
}

/** The simplified form of a traditional character, or undefined. */
export function simplified(cp: number): string | undefined {
  return t2s?.get(cp);
}

/** The toneless pinyin readings of a (simplified) character. */
export function pinyinOf(cp: number): string[] | undefined {
  return readings?.get(cp);
}

/** Whether a code point is a CJK ideograph. */
export function isHan(cp: number): boolean {
  return (cp >= 0x4e00 && cp <= 0x9fff) || (cp >= 0x3400 && cp <= 0x4dbf) || (cp >= 0x20000 && cp <= 0x2ebef) || (cp >= 0xf900 && cp <= 0xfaff);
}
