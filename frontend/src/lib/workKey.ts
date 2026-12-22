/* Which film or show a match is of, for grouping and de-duplicating files. */

interface Work {
  source: string;
  id: number;
  title: string;
  year?: number;
}

/** The source an id belongs to: an NFO carries TMDB's. */
export function idSource(m: Pick<Work, 'source'>): string {
  return !m.source || m.source === 'nfo' ? 'tmdb' : m.source;
}

/** "tmdb|1396", the title and year for an NFO without an id, "" when unknown. */
export function workKey(m: Work): string {
  if (m.id) return `${idSource(m)}|${m.id}`;
  return m.source === 'nfo' && m.title ? `nfo|${m.title}|${m.year || ''}` : '';
}
