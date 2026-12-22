import { getLocale, t } from '../i18n';
import type { IconName } from '../components/icons/Icon';
import type { DirEntry, DirListing, HttpScheme, MediaItem, MountServer, ProtocolType, ServerTestResult } from '../types/app';

export type ServerProtocol = Exclude<ProtocolType, '本地'>;

export interface ProtocolMeta {
  id: ServerProtocol;
  label: string;
  icon: IconName;
  hue: string;
  blurb: string;
  usesHttp: boolean;
  pathLabel: string;
  pathPlaceholder: string;
  hostPlaceholder: string;
  userHint?: string;
}

export const PROTOCOLS: ProtocolMeta[] = [
  {
    id: 'SMB',
    label: 'SMB',
    icon: 'server',
    hue: '#3b7bf6',
    get blurb() { return t('servers.protocols.smbBlurb'); },
    usesHttp: false,
    get pathLabel() { return t('servers.protocols.smbPathLabel'); },
    get pathPlaceholder() { return t('servers.protocols.smbPathPlaceholder'); },
    get hostPlaceholder() { return t('servers.protocols.smbHostPlaceholder'); },
    get userHint() { return t('servers.protocols.smbUserHint'); },
  },
  {
    id: 'WebDAV',
    label: 'WebDAV',
    icon: 'cloud',
    hue: '#0f9b8e',
    get blurb() { return t('servers.protocols.webdavBlurb'); },
    usesHttp: true,
    get pathLabel() { return t('servers.protocols.webdavPathLabel'); },
    get pathPlaceholder() { return t('servers.protocols.webdavPathPlaceholder'); },
    hostPlaceholder: 'dav.example.com',
  },
  {
    id: 'Jellyfin',
    label: 'Jellyfin',
    icon: 'clapperboard',
    hue: '#8b5cf6',
    get blurb() { return t('servers.protocols.jellyfinBlurb'); },
    usesHttp: true,
    get pathLabel() { return t('servers.protocols.jellyfinPathLabel'); },
    get pathPlaceholder() { return t('servers.protocols.jellyfinPathPlaceholder'); },
    hostPlaceholder: '192.168.1.12',
  },
  {
    id: 'Emby',
    label: 'Emby',
    icon: 'tv',
    hue: '#2e9f5b',
    get blurb() { return t('servers.protocols.embyBlurb'); },
    usesHttp: true,
    get pathLabel() { return t('servers.protocols.embyPathLabel'); },
    get pathPlaceholder() { return t('servers.protocols.embyPathPlaceholder'); },
    hostPlaceholder: '192.168.1.10',
    get userHint() { return t('servers.protocols.embyUserHint'); },
  },
  {
    id: 'Plex',
    label: 'Plex',
    icon: 'play',
    hue: '#e5a00d',
    get blurb() { return t('servers.protocols.plexBlurb'); },
    usesHttp: true,
    get pathLabel() { return t('servers.protocols.plexPathLabel'); },
    get pathPlaceholder() { return t('servers.protocols.plexPathPlaceholder'); },
    hostPlaceholder: '192.168.1.20',
  },
  {
    id: 'NFS',
    label: 'NFS',
    icon: 'hard-drive',
    hue: '#f2711c',
    get blurb() { return t('servers.protocols.nfsBlurb'); },
    usesHttp: false,
    get pathLabel() { return t('servers.protocols.nfsPathLabel'); },
    pathPlaceholder: '/volume1/media',
    hostPlaceholder: '10.0.0.5',
  },
  {
    id: 'SFTP',
    label: 'SFTP',
    icon: 'password',
    hue: '#0e7490',
    get blurb() { return t('servers.protocols.sftpBlurb'); },
    usesHttp: false,
    get pathLabel() { return t('servers.protocols.folderLabel'); },
    pathPlaceholder: '/home/user/media',
    hostPlaceholder: 'nas.local',
  },
  {
    id: 'FTP',
    label: 'FTP',
    icon: 'arrow-up-down',
    hue: '#c2410c',
    get blurb() { return t('servers.protocols.ftpBlurb'); },
    usesHttp: false,
    get pathLabel() { return t('servers.protocols.folderLabel'); },
    pathPlaceholder: '/Movies',
    hostPlaceholder: '192.168.1.20',
    get userHint() { return t('servers.protocols.ftpUserHint'); },
  },
];

/** Cloud drives (网盘 extension): WebDAV servers of the app's own making, at addresses that mean nothing to people (Go: package drives). */
export type DriveKind = 'quark';

export const DRIVES: (Omit<ProtocolMeta, 'id'> & { id: DriveKind })[] = [
  {
    id: 'quark',
    get label() { return t('drives.quark'); },
    icon: 'cloud',
    hue: '#1f6bff',
    get blurb() { return t('drives.quarkBlurb'); },
    usesHttp: true,
    pathLabel: '',
    pathPlaceholder: '',
    hostPlaceholder: '',
  },
];

const DRIVE_HOST = /^([a-z0-9]+)-[a-z0-9]+\.drive\.invalid$/i;

/** The cloud drive a server is, null for a server of any other kind. */
export function driveKind(s?: Pick<MountServer, 'host'> | null): DriveKind | null {
  const k = s?.host?.match(DRIVE_HOST)?.[1].toLowerCase();
  return DRIVES.find((d) => d.id === k)?.id ?? null;
}

/** What a server is to people, for its logo and name: its drive, else its protocol. */
export function serverType(s?: Pick<MountServer, 'host' | 'protocol'> | null): ProtocolType | DriveKind {
  return driveKind(s) ?? s?.protocol ?? 'WebDAV';
}

/** Media servers are browsed through their own API (home rows, libraries, user data), not as folders. */
export function isMediaServerProtocol(p: ProtocolType | string | undefined | null): boolean {
  return p === 'Jellyfin' || p === 'Emby' || p === 'Plex';
}

/** Protocols read as plain files by the app's own NFS, SFTP and FTP clients. */
export const REMOTE_FS = new Set<ProtocolType>(['NFS', 'SFTP', 'FTP']);

export function protocolMeta(p: ProtocolType | DriveKind): ProtocolMeta {
  const drive = DRIVES.find((d) => d.id === p);
  if (drive) return drive as unknown as ProtocolMeta;
  return PROTOCOLS.find((m) => m.id === p) ?? { ...PROTOCOLS[0], id: 'SMB', label: p, icon: 'folder', hue: '#6b7280', blurb: '' };
}

export function defaultPort(protocol: ProtocolType, scheme?: HttpScheme | 'ftps'): number {
  switch (protocol) {
    case 'SMB':
      return 445;
    case 'NFS':
      return 2049;
    case 'SFTP':
      return 22;
    case 'FTP':
      return 21;
    case 'Jellyfin':
    case 'Emby':
      return scheme === 'https' ? 8920 : 8096;
    case 'Plex':
      return 32400;
    case 'WebDAV':
      return scheme === 'http' ? 80 : 443;
    default:
      return 0;
  }
}

export function displayAddress(s: Pick<MountServer, 'protocol' | 'scheme' | 'host' | 'port' | 'path'>): string {
  const host = (s.host || '').trim();
  if (!host) return '';
  const meta = protocolMeta(s.protocol);
  const path = (s.path || '').trim().replace(/\\/g, '/');
  if (s.protocol === 'SMB') {
    const port = s.port && s.port !== 445 ? `:${s.port}` : '';
    const p = path.replace(/^\/+|\/+$/g, '');
    return `smb://${host}${port}${p ? `/${p}` : ''}`;
  }
  if (REMOTE_FS.has(s.protocol)) {
    // Mirrors vfs.remoteDisplay in Go.
    const scheme = s.protocol === 'NFS' ? 'nfs' : s.protocol === 'SFTP' ? 'sftp' : s.scheme === 'ftps' ? 'ftps' : 'ftp';
    const h = host.includes(':') ? `[${host}]` : host;
    const port = s.port && s.port !== defaultPort(s.protocol) ? `:${s.port}` : '';
    const p = path.replace(/^\/+|\/+$/g, '');
    return `${scheme}://${h}${port}${p ? `/${p}` : ''}`;
  }
  if (meta.usesHttp) {
    const scheme = s.scheme || (s.protocol === 'WebDAV' ? 'https' : 'http');
    const std = scheme === 'https' ? 443 : 80;
    const port = s.port || defaultPort(s.protocol, scheme);
    const portPart = port && port !== std ? `:${port}` : '';
    const p = path.replace(/^\/+|\/+$/g, '');
    return `${scheme}://${host}${portPart}${p ? `/${p}` : ''}`;
  }
  return host;
}

/** Splits a pasted address into fields (mirrors vfs.ParseAddress in Go). */
export function parseAddress(
  protocol: ProtocolType,
  raw: string,
): { scheme?: HttpScheme | 'ftps'; host: string; port?: number; path?: string } | null {
  let a = raw.trim();
  if (!a) return null;
  const looksLikeAddress = /[/\\:]/.test(a);
  if (!looksLikeAddress) return null;
  if (protocol === 'SMB') {
    a = a.replace(/^smb:\/\//i, '').replace(/\\/g, '/').replace(/^\/+/, '');
    const [hostPart, ...rest] = a.split('/');
    const m = hostPart.match(/^\[?([^\]]+?)\]?(?::(\d+))?$/);
    return { host: m?.[1] ?? hostPart, port: m?.[2] ? Number(m[2]) : undefined, path: rest.join('/').replace(/\/+$/, '') };
  }
  if (protocol === 'NFS') {
    a = a.replace(/^nfs:\/\//i, '').replace(/\\/g, '/').replace(/^\/+/, '');
    const colon = a.indexOf(':/');
    if (colon > 0) return { host: a.slice(0, colon), path: a.slice(colon + 1) };
    const [hostPart, ...rest] = a.split('/');
    const m = hostPart.match(/^\[?([^\]]+?)\]?(?::(\d+))?$/);
    return { host: m?.[1] ?? hostPart, port: m?.[2] ? Number(m[2]) : undefined, path: '/' + rest.join('/') };
  }
  if (protocol === 'SFTP' || protocol === 'FTP') {
    // sftp://[user@]host[:port]/path, ftp(s)://…, user@host:/path (mirrors vfs.parseRemoteAddress)
    let scheme: 'ftps' | undefined;
    const sm = a.match(/^([a-z]+):\/\//i);
    if (sm) {
      if (protocol === 'FTP' && sm[1].toLowerCase() === 'ftps') scheme = 'ftps';
      a = a.slice(sm[0].length);
    }
    a = a.replace(/\\/g, '/');
    let [hostPart, ...rest] = a.split('/');
    hostPart = hostPart.slice(hostPart.lastIndexOf('@') + 1);
    let host = hostPart;
    let port: number | undefined;
    const br = hostPart.match(/^\[([^\]]+)\](?::(\d+))?$/);
    if (br) {
      host = br[1];
      port = br[2] ? Number(br[2]) : undefined;
    } else if (hostPart.split(':').length === 2) {
      const [h, after] = hostPart.split(':');
      host = h;
      if (/^\d+$/.test(after) && Number(after) > 0 && Number(after) < 65536) port = Number(after);
      else rest = [after, ...rest]; // scp style host:/path
    }
    const p = rest.join('/').replace(/^\/+|\/+$/g, '');
    return { scheme, host, port, path: p ? `/${p}` : '' };
  }
  if (!/^https?:\/\//i.test(a)) a = `${protocol === 'WebDAV' ? 'https' : 'http'}://${a}`;
  try {
    const u = new URL(a);
    return {
      scheme: u.protocol === 'https:' ? 'https' : 'http',
      host: u.hostname.replace(/^\[|\]$/g, ''),
      port: u.port ? Number(u.port) : undefined,
      path: decodeURIComponent(u.pathname).replace(/\/+$/, ''),
    };
  } catch {
    return null;
  }
}

export function emptyServer(protocol: ServerProtocol = 'SMB'): MountServer {
  return {
    id: '',
    name: '',
    remark: '',
    protocol,
    scheme: protocol === 'WebDAV' ? 'https' : protocolMeta(protocol).usesHttp ? 'http' : undefined,
    host: '',
    port: undefined,
    path: '',
    address: '',
    username: '',
    password: '',
    pinned: true,
    status: 'idle',
    itemCount: 0,
    latencyMs: 0,
  };
}

/* ---------- Browser preview mocks ---------- */

export async function mockTestServer(s: MountServer): Promise<ServerTestResult> {
  await new Promise((r) => setTimeout(r, 650));
  if (!s.host.trim()) return { ok: false, latencyMs: 0, message: t('servers.mock.hostRequired') };
  if (s.host.includes('bad')) return { ok: false, latencyMs: 812, message: t('servers.mock.hostNotFound'), detail: 'lookup bad.local: no such host' };
  if (s.protocol === 'SMB' && !s.path)
    return { ok: true, latencyMs: 9, message: t('servers.mock.smbFound'), shares: ['Media', 'Movies', 'TV', 'Shared'] };
  if (isMediaServerProtocol(s.protocol))
    return { ok: true, latencyMs: 12, message: t('servers.mock.loggedIn', { name: `${s.protocol} Home` }), serverName: `${s.protocol} Home`, version: '10.10.3' };
  if (s.protocol === 'SFTP' && !s.hostKey)
    return { ok: true, latencyMs: 11, message: t('servers.mock.hostKeyNew'), hostKey: 'SHA256:q3Xh0dYk2mN8bVt5wRz1cLp9sFg7uJe4aKiO6HyB0Ds' };
  return { ok: true, latencyMs: 14, message: t('servers.mock.connected') };
}

export async function mockListDirectory(srv: MountServer | undefined, path: string, media: MediaItem[]): Promise<DirListing> {
  await new Promise((r) => setTimeout(r, 260));
  const name = srv?.name ?? t('common.server');
  const parts = path.split('/').filter(Boolean);
  const crumbs = [{ name, path: '/' }, ...parts.map((p, i) => ({ name: p, path: '/' + parts.slice(0, i + 1).join('/') }))];
  const own = media.filter((m) => m.serverId === srv?.id);
  const pool = own.length ? own : media.slice(0, 6);
  let entries: DirEntry[];
  if (parts.length === 0) {
    const dirMovies = t('servers.mock.dirMovies');
    const dirSeries = t('servers.mock.dirSeries');
    const dirAnime = t('servers.mock.dirAnime');
    entries = [
      { name: dirMovies, path: `/${dirMovies}`, kind: isMediaServerProtocol(srv?.protocol) ? 'library' : 'folder', size: 0, modTime: Date.now() - 86400e3 },
      { name: dirSeries, path: `/${dirSeries}`, kind: isMediaServerProtocol(srv?.protocol) ? 'library' : 'folder', size: 0, modTime: Date.now() - 2 * 86400e3 },
      { name: dirAnime, path: `/${dirAnime}`, kind: 'folder', size: 0, modTime: Date.now() - 5 * 86400e3 },
      ...pool.slice(0, 3).map((m) => ({ name: m.title + '.mkv', path: '/' + m.title, kind: 'video' as const, size: 42e9, modTime: Date.now() - 3600e3, media: m })),
    ];
  } else {
    entries = pool.map((m) => ({ name: `${m.title}.${m.container === 'MP4' ? 'mp4' : 'mkv'}`, path: `${path}/${m.title}`, kind: 'video' as const, size: 38e9, modTime: Date.now() - 7200e3, media: m, year: m.year }));
  }
  return { serverId: srv?.id ?? '', path, title: crumbs[crumbs.length - 1].name, crumbs, entries };
}

export function formatBytes(n: number): string {
  if (!n || n <= 0) return '—';
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  let v = n;
  while (v >= 1024 && i < u.length - 1) {
    v /= 1024;
    i++;
  }
  return `${v >= 100 || i === 0 ? v.toFixed(0) : v.toFixed(1)} ${u[i]}`;
}

/** A moment as a date and time: 2025/11/16 14:32. */
export function dateTime(ms: number): string {
  if (!ms) return '';
  const d = new Date(ms);
  const p = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}/${d.getMonth() + 1}/${d.getDate()} ${p(d.getHours())}:${p(d.getMinutes())}`;
}

export function relativeTime(ms: number): string {
  if (!ms) return '';
  const d = Date.now() - ms;
  const m = Math.floor(d / 60000);
  if (m < 1) return t('time.justNow');
  if (m < 60) return t('time.minsAgo', { count: m });
  const h = Math.floor(m / 60);
  if (h < 24) return t('time.hoursAgo', { count: h });
  const days = Math.floor(h / 24);
  if (days < 30) return t('time.daysAgo', { count: days });
  return new Date(ms).toLocaleDateString(getLocale());
}

const RELEASE_TAG = /[\s.\-_[(](2160p|1080p|720p|4k|uhd|bluray|blu-ray|remux|web-?dl|webrip|hdtv|hdr10?|dv|dovi|x26[45]|h\.?26[45]|hevc|avc|truehd|atmos|dts|ddp?5\.1|aac|10bit)\b.*$/i;
const YEAR_TAIL = /^(.*\S)[\s.([]+((?:19|20)\d{2})(?:[\s.)\]].*)?$/;

/** "The.Movie.2025.2160p.WEB-DL.mkv" -> "The Movie (2025)" (mirrors vfs.PrettyTitle). */
export function prettyTitle(name: string): string {
  let t = name.trim().replace(/^.*[\\/]/, '');
  t = t.replace(/\.(mkv|mp4|m4v|mov|avi|ts|m2ts|webm|flv|wmv|iso)$/i, '');
  if (!t.includes(' ') || (t.match(/\./g) ?? []).length >= 2) t = t.replace(/[._]/g, ' ');
  t = t.replace(RELEASE_TAG, '');
  const m = t.match(YEAR_TAIL);
  if (m && m[1].trim().length > 1) t = `${m[1].trim()} (${m[2]})`;
  t = t.replace(/\s+/g, ' ').trim();
  return t || name;
}

/** The path the player is given for a library item: a stable address that
 * Go resolves (smb://…, nfs://, sftp://, ftp://…, WebDAV URL, local path), or a
 * media server's stream URL. */
export function playablePath(item: { path: string; streamUrl?: string }): string {
  const viaGateway = item.streamUrl?.includes('/stream/smb/') || item.streamUrl?.includes('/stream/webdav/') || item.streamUrl?.includes('/stream/rfs/');
  if (!item.streamUrl || viaGateway) return item.path;
  return item.streamUrl;
}

/** A path as people read it: gateway URLs of earlier runs become share paths. */
export function readablePath(p: string): string {
  const m = p.match(/\/stream\/smb\/[^?]+\?path=([^&]+)/);
  if (m) {
    try {
      return `smb://…/${decodeURIComponent(m[1])}`;
    } catch {
      return p;
    }
  }
  const r = p.match(/\/stream\/rfs\/[^?]+\?path=([^&]+)/);
  if (r) {
    try {
      return `…${decodeURIComponent(r[1])}`;
    } catch {
      return p;
    }
  }
  const w = p.match(/\/stream\/webdav\/[^?]+\?target=([^&]+)/);
  if (w) {
    try {
      return readablePath(decodeURIComponent(w[1]));
    } catch {
      return p;
    }
  }
  const d = p.match(/^http:\/\/([^/]+\.drive\.invalid)\/dav\/[^/]+(\/.*)?$/i);
  if (d) {
    const kind = driveKind({ host: d[1] });
    try {
      return `${kind ? protocolMeta(kind).label : ''}${decodeURIComponent(d[2] ?? '/')}`;
    } catch {
      return p;
    }
  }
  return p.replace(/([?&])api_key=[^&]+/, '$1api_key=…');
}
