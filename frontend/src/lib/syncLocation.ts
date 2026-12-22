import type { LocalProfile, MountServer } from '../types/app';
import { driveKind } from './drives';
import type { ServerProtocol } from './servers';

/** The kinds of server that can hold an account's sync files. */
export const SYNC_PROTOCOLS: ServerProtocol[] = ['WebDAV', 'SMB', 'SFTP', 'NFS', 'FTP'];

export const canHoldSync = (s: MountServer) => !driveKind(s) && SYNC_PROTOCOLS.includes(s.protocol as ServerProtocol);

/** A sync folder in one line: "<server> › /<folder>", or the WebDAV address of an older location. */
export function syncLocationLabel(p: Partial<LocalProfile>, servers: MountServer[]): string {
  if (p.syncServerId) {
    const name = servers.find((s) => s.id === p.syncServerId)?.name || p.syncServerId;
    return `${name} › /${(p.syncFolder ?? '').replace(/^\/+|\/+$/g, '')}`;
  }
  if (!p.syncHost) return '';
  const scheme = p.syncScheme || 'https';
  const port = p.syncPort ? `:${p.syncPort}` : '';
  const path = p.syncPath ? `/${p.syncPath.replace(/^\/+/, '')}` : '';
  return `${scheme}://${p.syncHost}${port}${path}`;
}

/** The account names a folder to sync with (a server's folder, or an older WebDAV address). */
export const hasSyncLocation = (p?: Partial<LocalProfile> | null) => Boolean(p && (p.syncServerId || p.syncHost));

/** A cloud account: syncing, and with somewhere to sync to. */
export const isCloudAccount = (p?: Partial<LocalProfile> | null) => Boolean(p?.syncEnabled && hasSyncLocation(p));
