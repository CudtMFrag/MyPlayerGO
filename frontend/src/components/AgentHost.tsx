import React, { useEffect, useRef, useState } from 'react';
import { useApp } from '../context/AppStore';
import { errorMessage, isMyGoDesktop, onDesktopEvent } from '../lib/bridge';
import { agentApi, useAgentState, type AgentConfirm } from '../lib/agent';
import { iptvApi } from '../lib/iptv';
import { loadCjk } from '../lib/search/cjk';
import { baseName, metaKeyOf, runQuery, type Hit } from '../lib/search/engine';
import { findSE, fold, parseQuery } from '../lib/search/match';
import { knownMeta, resolveFile, type Scope } from '../lib/search/sources';
import { useSearchCorpus, type Corpus } from '../lib/search/useSearch';
import type { MediaItem } from '../types/app';
import { useT } from '../i18n';
import { Button } from './ui/Primitives';
import { Sheet } from './ui/Overlay';

/* AI 接入, the library window's side (Go: internal/service/agent*.go):
   window.__mpgAgent answers the agent's search and play with the top
   bar's own matcher and play path, and destructive requests wait here
   for the user's click. */

declare global {
  interface Window {
    __mpgAgent?: {
      search: (a: { query: string; scope?: string; limit?: number }) => Promise<unknown>;
      play: (a: { key?: string; query?: string; season?: number; episode?: number; fromStart?: boolean }) => Promise<unknown>;
    };
  }
}

/** A path shown to an agent: no user info, no query (a media server's key). */
function cleanPath(p: string | undefined): string | undefined {
  if (!p || !p.includes('://')) return p;
  return p.replace(/\/\/[^/@]*@/, '//').replace(/[?#].*$/, '');
}

function seOf(it: MediaItem): { season?: number; episode?: number } {
  const m = knownMeta(metaKeyOf(it.serverId, it.path));
  if (m?.season || m?.episode) return { season: m.season, episode: m.episode };
  const se = findSE(fold(baseName(it.path)));
  return se.season || se.episode ? { season: se.season || undefined, episode: se.episode || undefined } : {};
}

const playable = (h: Hit) => Boolean(h.item || h.episodes?.length || h.channel || (h.file && !h.file.dir));

/** The search and play side of the bridge; mounted while the API is on. */
const AgentSearchBridge: React.FC = () => {
  const corpus = useSearchCorpus();
  const app = useApp();
  const corpusRef = useRef<Corpus>(corpus);
  corpusRef.current = corpus;
  const appRef = useRef(app);
  appRef.current = app;
  const hits = useRef(new Map<string, Hit>());

  useEffect(() => {
    const ready = async () => {
      await loadCjk().catch(() => {});
      // The file index and the Chinese tables arrive after the first render.
      for (let i = 0; i < 30 && !corpusRef.current.files; i++) await new Promise((r) => setTimeout(r, 100));
      await new Promise((r) => setTimeout(r, 30));
      return corpusRef.current;
    };
    const find = async (query: string, scope: Scope, limit: number) => {
      const c = await ready();
      const res = runQuery(c.docs, parseQuery(query), scope, limit);
      return res.groups.flatMap((g) => g.hits).filter((h) => h.group !== 'actions' && h.group !== 'people');
    };
    const remember = (h: Hit) => {
      hits.current.set(h.key, h);
      if (hits.current.size > 600) hits.current.delete(hits.current.keys().next().value as string);
    };
    /** The episode to play: the one asked for, else the first not finished. */
    const pickEpisode = (eps: MediaItem[], season?: number, episode?: number): MediaItem | undefined => {
      const list = eps.map((it) => ({ it, ...seOf(it) })).sort((a, b) => (a.season ?? 0) - (b.season ?? 0) || (a.episode ?? 0) - (b.episode ?? 0));
      if (season || episode) return list.find((e) => (!season || e.season === season) && (!episode || e.episode === episode))?.it;
      const hist = appRef.current.history;
      const done = (it: MediaItem) => {
        const h = hist.find((x) => x.path === it.path || x.mediaId === it.id);
        return Boolean(h && h.durationSec > 0 && h.positionSec >= h.durationSec - 20);
      };
      return (list.find((e) => !done(e.it)) ?? list[0])?.it;
    };
    const playHit = async (h: Hit, a: { season?: number; episode?: number; fromStart?: boolean }) => {
      const { playItem } = appRef.current;
      const opts = { fromStart: Boolean(a.fromStart) };
      if (h.item) {
        playItem(h.item, opts);
        return { title: h.title, kind: h.group };
      }
      if (h.episodes?.length) {
        const ep = pickEpisode(h.episodes, a.season, a.episode);
        if (!ep) return { error: `no episode S${a.season ?? '?'}E${a.episode ?? '?'} in ${h.title}` };
        playItem(ep, opts);
        const se = seOf(ep);
        return { title: h.title, kind: 'episode', season: se.season, episode: se.episode };
      }
      if (h.channel) {
        await iptvApi.play(h.channel.id, '');
        return { title: h.channel.name, kind: 'channel' };
      }
      if (h.file && !h.file.dir) {
        const item = await resolveFile(h.file.src, h.file.path);
        playItem(item, opts);
        return { title: h.title, kind: 'file' };
      }
      return { error: `${h.title} is not playable` };
    };

    window.__mpgAgent = {
      search: async ({ query, scope, limit }) => {
        const sc: Scope = scope === 'library' || scope === 'files' || scope === 'iptv' ? scope : 'all';
        const list = await find(query, sc, Math.max(1, Math.min(50, limit || 8)));
        list.forEach(remember);
        return {
          query,
          hits: list.map((h) => ({
            ref: h.key,
            group: h.group,
            title: h.title,
            sub: h.sub || undefined,
            year: h.side && /^\d{4}$/.test(h.side) ? Number(h.side) : undefined,
            size: h.file && h.side && !/^\d{4}$/.test(h.side) ? h.side : undefined,
            playable: playable(h),
            episodes: h.episodes?.length,
            path: cleanPath(h.item?.path ?? (h.file ? h.file.path : undefined)),
            serverId: h.item?.serverId ?? h.file?.serverId,
            source: h.file?.sourceName,
            channel: h.channel ? { id: h.channel.id, number: h.channel.number } : undefined,
          })),
        };
      },
      play: async (a) => {
        try {
          let hit: Hit | undefined;
          if (a.key) {
            hit = hits.current.get(a.key) ?? (await ready()).docs.find((d) => d.hit.key === a.key)?.hit as Hit | undefined;
            if (!hit) return { error: 'unknown ref; search again' };
          } else if (a.query) {
            const list = await find(a.query, 'all', 8);
            hit = list.find(playable);
            if (!hit) return { error: `nothing playable matches "${a.query}"` };
          } else return { error: 'give key or query' };
          const played = await playHit(hit, a);
          return 'error' in played ? played : { played };
        } catch (e) {
          return { error: errorMessage(e) };
        }
      },
    };
    return () => {
      delete window.__mpgAgent;
    };
  }, []);
  return null;
};

/** The confirmation of a destructive request (only the user's click runs it). */
const AgentConfirmSheet: React.FC<{ pending: AgentConfirm[] }> = ({ pending }) => {
  const tr = useT();
  const { showToast } = useApp();
  const [queue, setQueue] = useState<AgentConfirm[]>([]);
  const [busy, setBusy] = useState(false);
  const [now, setNow] = useState(Date.now());
  const shown = useRef<AgentConfirm | null>(null);
  // Answered or expired: a late state event must not bring them back.
  const done = useRef(new Set<string>());
  const drop = (id: string) => {
    done.current.add(id);
    setQueue((q) => q.filter((x) => x.id !== id));
  };

  // Requests arrive by event; a window that (re)loads picks up the waiting one.
  useEffect(() => {
    if (pending.length) setQueue((q) => [...q, ...pending.filter((p) => !done.current.has(p.id) && !q.some((x) => x.id === p.id))]);
  }, [pending]);
  useEffect(() => {
    const off1 = onDesktopEvent<AgentConfirm>('myplayergo:agent-confirm', (c) => c && !done.current.has(c.id) && setQueue((q) => (q.some((x) => x.id === c.id) ? q : [...q, c])));
    const off2 = onDesktopEvent<string>('myplayergo:agent-confirm-done', drop);
    return () => {
      off1();
      off2();
    };
  }, []);
  const cur = queue[0] ?? null;
  if (cur) shown.current = cur;
  useEffect(() => {
    if (!cur) return;
    const t = window.setInterval(() => setNow(Date.now()), 1000);
    return () => window.clearInterval(t);
  }, [cur?.id]);
  useEffect(() => {
    if (cur && now > cur.expiresAt) drop(cur.id);
  }, [now, cur]);

  const answer = async (ok: boolean) => {
    if (!cur) return;
    setBusy(true);
    try {
      await agentApi.answer(cur.id, ok);
      if (ok) showToast(tr('agent.confirm.done', { title: cur.title }));
    } catch (e) {
      showToast(errorMessage(e));
    } finally {
      setBusy(false);
      drop(cur.id);
    }
  };
  const c = shown.current;
  const left = c ? Math.max(0, Math.round((c.expiresAt - now) / 1000)) : 0;
  return (
    <Sheet
      open={cur !== null}
      onClose={() => !busy && void answer(false)}
      width={480}
      title={tr('agent.confirm.title')}
      footer={
        <>
          <span className="t-xs t-num flex-1" style={{ color: 'var(--ink-3)' }}>
            {tr('agent.confirm.expires', { sec: left })}
          </span>
          <Button onClick={() => void answer(false)} disabled={busy} data-agent-confirm="cancel">
            {tr('common.cancel')}
          </Button>
          <Button variant="danger" loading={busy} disabled={busy} onClick={() => void answer(true)} data-agent-confirm="ok">
            {tr('agent.confirm.ok')}
          </Button>
        </>
      }
    >
      {c && (
        <div className="space-y-3">
          <div className="t-lg font-semibold" style={{ color: 'var(--ink-1)' }}>
            {c.title}
          </div>
          <div className="t-base" style={{ color: 'var(--ink-2)' }}>
            {c.detail}
          </div>
          <div className="t-xs" style={{ color: 'var(--ink-3)' }}>
            {tr('agent.confirm.note')}
          </div>
        </div>
      )}
    </Sheet>
  );
};

/** Mounted once in the library window. */
export const AgentHost: React.FC = () => {
  const st = useAgentState();
  if (!isMyGoDesktop() || !st?.available) return null;
  return (
    <>
      {st.enabled && <AgentSearchBridge />}
      <AgentConfirmSheet pending={st.pending} />
    </>
  );
};
