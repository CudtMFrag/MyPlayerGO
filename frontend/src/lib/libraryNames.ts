/**
 * Names for the home page's libraries that tell same-named ones apart (a
 * "Home NAS" folder on two servers): such a library says where it is, its
 * server's name (when that isn't its own name) or else its folder; two of
 * one name on one server give the whole path.
 */
export interface NamedLibrary {
  name: string;
  serverId: string;
  path: string;
}

export function nameLibraries<L extends NamedLibrary>(libs: L[], serverName: (id: string) => string, label: (name: string, where: string) => string): L[] {
  const dupes = (list: L[]) => {
    const n = new Map<string, number>();
    for (const l of list) n.set(l.name, (n.get(l.name) ?? 0) + 1);
    return (l: L) => (n.get(l.name) ?? 0) > 1;
  };
  const where = (l: L, fully: boolean) => {
    const srv = serverName(l.serverId);
    const parts = srv && srv !== l.name ? [srv] : [];
    if (fully) parts.push(l.path);
    else if (!parts.length) parts.push(l.path.replace(/\/+$/, '').split('/').pop() || l.path);
    return label(l.name, parts.join(' '));
  };
  const isDupe = dupes(libs);
  const named = libs.map((l) => (isDupe(l) ? { ...l, name: where(l, false) } : l));
  const stillDupe = dupes(named);
  return named.map((l, i) => (stillDupe(l) ? { ...l, name: where(libs[i], true) } : l));
}
