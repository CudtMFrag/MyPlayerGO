import { useEffect, useState } from 'react';
import { isMyGoDesktop, onDesktopEvent } from './bridge';

/** 关于: the app's version, data folder and mpv (AppInfo in internal/service/datadir.go). */
export interface AppInfo {
  version: string;
  /** Set up by the installer: updates install themselves. */
  installed: boolean;
  dataDir: string;
  defaultDataDir: string;
  dataDirMissing?: string;
  dataMoveError?: string;
  mpvVersion: string;
  repoUrl: string;
}

export type UpdatePhase = 'idle' | 'checking' | 'latest' | 'unavailable' | 'available' | 'downloading' | 'ready' | 'applying' | 'failed';

/** The update state (internal/service/appupdate.go), pushed as myplayergo:update. */
export interface UpdateState {
  phase: UpdatePhase;
  current: string;
  version?: string;
  notes?: string;
  pageUrl?: string;
  bytes: number;
  total: number;
  speed: number;
  error?: string;
  installable: boolean;
  autoDownload: boolean;
  checkedAt: number;
}

/** A data move or import (myplayergo:datadir). */
export interface DataDirProgress {
  phase: 'copying' | 'restarting' | 'failed';
  bytes: number;
  total: number;
  error?: string;
}

export const REPO_URL = 'https://github.com/WhiteBr1ck/MyPlayerGO';

async function call<T>(method: string, ...args: unknown[]): Promise<T> {
  if (!window.mygo?.call) throw new Error(`Desktop bridge unavailable for ${method}`);
  return (await window.mygo.call(`AppAPI.${method}`, ...args)) as T;
}

export const appApi = {
  info: () => call<AppInfo>('AppInfo'),
  updateGet: () => call<UpdateState>('UpdateGet'),
  updateCheck: () => call<UpdateState>('UpdateCheck'),
  updateDownload: () => call<UpdateState>('UpdateDownload'),
  updateApply: () => call<void>('UpdateApply'),
  dataDirOpen: () => call<void>('DataDirOpen'),
  /** Where data moved to folder would go (folder itself, or folder\MyPlayerGO when it isn't empty). */
  dataDirTarget: (folder: string) => call<string>('DataDirTarget', folder),
  dataDirMove: (folder: string) => call<void>('DataDirMove', folder),
  dataDirImportSource: (folder: string) => call<string>('DataDirImportSource', folder),
  dataDirImport: (folder: string) => call<void>('DataDirImport', folder),
  pickFolder: (title: string) => call<string>('PickFolder', title),
  openExternal: (url: string) => call<void>('OpenExternal', url),
};

/** Browser preview: ?update=<phase> shows a state (design review). */
function previewUpdate(): UpdateState {
  const phase = (new URLSearchParams(window.location.search).get('update') as UpdatePhase | null) || 'latest';
  return {
    phase,
    current: '0.0.1',
    version: phase === 'latest' || phase === 'checking' || phase === 'unavailable' ? undefined : '0.0.2',
    notes: '- 新增：安装版与自动更新\n- 改进：启动时不再闪白\n- 修复：若干播放问题',
    pageUrl: REPO_URL + '/releases',
    bytes: phase === 'downloading' ? 61_340_000 : 0,
    total: 152_800_000,
    speed: 4_200_000,
    error: phase === 'failed' ? '下载没有完成，请稍后重试' : undefined,
    installable: true,
    autoDownload: true,
    checkedAt: Date.now(),
  };
}

export function previewAppInfo(): AppInfo {
  return {
    version: '0.0.1',
    installed: true,
    dataDir: 'C:\\Users\\you\\AppData\\Roaming\\MyPlayerGO',
    defaultDataDir: 'C:\\Users\\you\\AppData\\Roaming\\MyPlayerGO',
    mpvVersion: 'mpv v0.42.0-229-gd32c910be Copyright © 2000-2026 mpv/MPlayer/mplayer2 projects',
    repoUrl: REPO_URL,
  };
}

/** The update state, kept current from Go's events. */
export function useUpdateState(): [UpdateState | null, (s: UpdateState) => void] {
  const [st, setSt] = useState<UpdateState | null>(() => (isMyGoDesktop() ? null : previewUpdate()));
  useEffect(() => {
    if (!isMyGoDesktop()) return;
    let alive = true;
    const off = onDesktopEvent<UpdateState>('myplayergo:update', (s) => alive && setSt(s));
    void appApi
      .updateGet()
      .then((s) => alive && setSt(s))
      .catch(() => {});
    return () => {
      alive = false;
      off();
    };
  }, []);
  return [st, setSt];
}

/** "mpv v0.42.0-229-g… Copyright…" → "mpv 0.42.0". */
export function mpvVersionLabel(raw: string): string {
  const m = /v?(\d+\.\d+(?:\.\d+)?)/.exec(raw || '');
  return m ? `mpv ${m[1]}` : 'mpv';
}

/** Release notes in Markdown, as plain lines. */
export function plainNotes(md: string): string {
  return (md || '')
    .replace(/\r\n/g, '\n')
    .replace(/^#{1,6}\s*/gm, '')
    .replace(/\*\*(.+?)\*\*/g, '$1')
    .replace(/`([^`]+)`/g, '$1')
    .replace(/\[([^\]]+)\]\([^)]+\)/g, '$1')
    .replace(/^\s*[-*]\s+/gm, '• ')
    .trim();
}
