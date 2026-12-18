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
  /** The download was asked for by 下载并安装: the app restarts into the new version once it is verified. */
  installAfter?: boolean;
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
  /** 下载并安装: download the version a check found, then restart into it. */
  updateInstall: () => call<UpdateState>('UpdateInstall'),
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
    notes:
      '<!-- lang:zh -->\n首次启动有了引导。\n\n## 新功能\n- **引导** 首次启动时一步步完成外观、账户和媒体服务器的设置\n\n## 修复\n- **账户** 关闭账户窗口时不再闪出云同步窗口\n\n<!-- lang:en -->\nA first-launch guide.\n\n## Features\n- **onboarding** A short guide sets up appearance, accounts and media servers on first launch\n\n## Bug Fixes\n- **accounts** Closing the account sheet no longer flashes the cloud sync sheet',
    pageUrl: REPO_URL + '/releases',
    bytes: phase === 'downloading' ? 61_340_000 : 0,
    total: 152_800_000,
    speed: 4_200_000,
    error: phase === 'failed' ? '下载没有完成，请稍后重试' : undefined,
    installable: true,
    autoDownload: true,
    checkedAt: Date.now(),
    installAfter: phase === 'downloading',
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

/** "0.0.3" → "v0.0.3": versions are written with a v everywhere. */
export function vLabel(v?: string): string {
  const s = (v || '').trim().replace(/^[vV]/, '');
  return s ? `v${s}` : '';
}

/** A line of release notes: a heading, a paragraph, or a bullet with its optional bold tag ("**ui** Refreshed icons"). */
export interface NoteBlock {
  kind: 'h' | 'p' | 'li';
  text: string;
  tag?: string;
}

/**
 * Release notes (Markdown) as blocks in the UI's language. A bilingual body
 * marks its halves with <!-- lang:zh --> and <!-- lang:en --> (invisible on
 * GitHub); without the marks the whole body is shown.
 */
export function noteBlocks(md: string, lang: 'zh' | 'en'): NoteBlock[] {
  let body = (md || '').replace(/\r\n/g, '\n');
  const parts = body.split(/<!--\s*lang:(zh|en)\s*-->/);
  if (parts.length > 1) {
    const half: Record<string, string> = {};
    for (let i = 1; i < parts.length; i += 2) half[parts[i]] = (half[parts[i]] || '') + parts[i + 1];
    body = half[lang] ?? half.zh ?? half.en ?? body;
  }
  body = body.replace(/<!--[\s\S]*?-->/g, '');
  const inline = (x: string) => x.replace(/`([^`]+)`/g, '$1').replace(/\[([^\]]+)\]\([^)]+\)/g, '$1').replace(/\*\*(.+?)\*\*/g, '$1').trim();
  const out: NoteBlock[] = [];
  for (const raw of body.split('\n')) {
    const line = raw.trim();
    if (!line || /^([-*_])\1{2,}$/.test(line)) continue;
    const h = /^#{1,6}\s+(.*)$/.exec(line);
    if (h) {
      out.push({ kind: 'h', text: inline(h[1]) });
      continue;
    }
    const li = /^[-*]\s+(.*)$/.exec(line);
    if (li) {
      const tagged = /^\*\*(.+?)\*\*\s+(.*)$/.exec(li[1]);
      out.push(tagged ? { kind: 'li', tag: inline(tagged[1]), text: inline(tagged[2]) } : { kind: 'li', text: inline(li[1]) });
      continue;
    }
    out.push({ kind: 'p', text: inline(line) });
  }
  return out;
}
