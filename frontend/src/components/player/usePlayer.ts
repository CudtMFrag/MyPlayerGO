import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { desktopBridge, errorMessage, onDesktopEvent, type MusicInfo, type PlayerDefaults, type PlayerPrefs, type ScreenshotResult } from '../../lib/bridge';
import { setStatsOpen, statsOpen } from './popupLayer';
import { NO_OVERLAYS, saveOverlays } from './hdrAnalysis';
import { DEFAULT_HDR_MAP, DEFAULT_SUBTITLE_STYLE, MOCK_MUSIC } from '../../data/mockData';
import { isAudioPath } from './MusicStage';
import { normalizeLocale, setLocale } from '../../i18n';
import { applyBlurOff } from '../../lib/blurPref';
import type {
  AnalysisMode,
  AnalysisOverlays,
  HdrToneMappingSettings,
  MediaItem,
  MpvLiveSnapshot,
  MpvTrack,
  PlayerSession,
  PlayerWindowState,
  SubtitleStyleSettings,
} from '../../types/app';

export type WindowAction = 'minimize' | 'maximize' | 'close' | 'fullscreen' | 'exit-fullscreen' | 'library' | 'start-drag' | 'background';

/**
 * The playhead, kept outside React: mpv reports the time a few times a
 * second and the clock interpolates between reports, so the bars move
 * smoothly while the chrome itself only re-renders when something it lays
 * out from changes.
 */
export class PlaybackClock {
  private base = 0;
  private at = 0;
  private holdUntil = 0;
  private holdTarget = 0;
  private holdSince = 0;
  private holdFar = 0;
  running = false;
  rate = 1;
  duration = 0;
  cacheEnd = 0;
  /** Counts manual jumps (seeks the user made); dir is their direction. */
  jumpSeq = 0;
  jumpDir: 1 | -1 = 1;
  private subs = new Set<() => void>();

  now(t = performance.now()): number {
    if (!this.running) return this.base;
    const v = this.base + ((t - this.at) / 1000) * this.rate;
    return this.duration > 0 ? Math.min(this.duration, v) : v;
  }

  /** Takes mpv's state (report: false for the page's own optimistic
   * updates). Small backward corrections are ignored while playing so the
   * seconds never tick back and forth. After a seek the user made, the
   * playhead stays on its target until mpv has got there. */
  sync(s: Pick<MpvLiveSnapshot, 'timePos' | 'playing' | 'speed' | 'duration' | 'cacheEnd' | 'seeking' | 'buffering' | 'loading'>, report = true) {
    const t = performance.now();
    let running = s.playing && !s.seeking && !s.buffering && !s.loading;
    let pos = s.timePos;
    if (t < this.holdUntil) {
      if (report && this.settles(s, t)) this.holdUntil = 0;
      else {
        pos = this.holdTarget;
        running = false;
      }
    }
    const cur = this.now(t);
    if (this.running && running && cur > pos && cur - pos < 0.3) pos = cur;
    this.base = pos;
    this.at = t;
    this.running = running;
    this.rate = s.speed || 1;
    this.duration = s.duration;
    this.cacheEnd = s.cacheEnd;
    this.emit();
  }

  /** Whether a report after a seek the user made ends the hold. While mpv
   * seeks it reports the position of whichever seek it is doing; on a slow
   * source that is still one queued while dragging, after the pointer is
   * up. Not seeking and at the target settles it; not seeking somewhere
   * else is either a report from before mpv took the seek or where it
   * really landed: two in a row, a moment after the seek, settle it too. */
  private settles(s: Pick<MpvLiveSnapshot, 'timePos' | 'seeking'>, t: number): boolean {
    if (s.seeking) {
      this.holdFar = 0;
      return false;
    }
    if (Math.abs(s.timePos - this.holdTarget) < 1) return true;
    if (t - this.holdSince < 400) return false;
    this.holdFar += 1;
    return this.holdFar >= 2;
  }

  /** A seek the user made: moves at once and holds against stale reports
   * until mpv is there (at most 15 s, for a source that never answers). */
  jump(to: number) {
    const t = performance.now();
    this.jumpDir = to >= this.now(t) ? 1 : -1;
    this.jumpSeq += 1;
    this.base = to;
    this.at = t;
    this.running = false;
    this.holdTarget = to;
    this.holdSince = t;
    this.holdFar = 0;
    this.holdUntil = t + 15000;
    this.emit();
  }

  subscribe(fn: () => void): () => void {
    this.subs.add(fn);
    return () => this.subs.delete(fn);
  }

  private emit() {
    this.subs.forEach((f) => f());
  }
}

export { useTicker } from '../../lib/ticker';

/** What the player chrome drives: the real mpv, or the browser simulator. */
export interface PlayerController {
  kind: 'mpv' | 'sim';
  /** The state the chrome lays out from; its timePos is not live — use clock. */
  snap: MpvLiveSnapshot;
  clock: PlaybackClock;
  /** The latest full state, including fast-moving telemetry (bitrate, fps). */
  live: () => MpvLiveSnapshot;
  win: PlayerWindowState;
  subStyle: SubtitleStyleSettings;
  hdrMap: HdrToneMappingSettings;
  togglePause: () => void;
  seek: (sec: number, fast?: boolean) => void;
  seekBy: (delta: number) => void;
  /** To the next (1) or previous (-1) keyframe. */
  seekKeyframe: (dir: 1 | -1) => void;
  setVolume: (v: number) => void;
  toggleMute: () => void;
  setSpeed: (s: number) => void;
  /** Plays backward or forward again. */
  setReverse: (on: boolean) => void;
  /** 'sub2' is the second subtitle (0 turns it off). */
  setTrack: (kind: 'audio' | 'sub' | 'sub2', id: number) => void;
  setSubDelay: (ms: number) => void;
  addSubtitle: () => void;
  setChapter: (i: number) => void;
  setAnalysis: (m: AnalysisMode) => void;
  /** HDR 分析's measuring overlays. */
  setAnalysisOverlays: (o: AnalysisOverlays) => void;
  /** Toggle Dolby Vision Profile 7 enhancement layer (FEL/MEL) composition. */
  setDoviEL: (enabled: boolean) => void;
  patchHdr: (p: Partial<HdrToneMappingSettings>) => void;
  saveHdrDefault: () => void;
  patchSub: (p: Partial<SubtitleStyleSettings>) => void;
  saveSubDefault: () => void;
  /** Back to the factory subtitle style. */
  resetSub: () => void;
  /** Keeps the network speed in the top bar. */
  netSpeedPinned: boolean;
  setNetSpeedPinned: (on: boolean) => void;
  /** The seek steps and keyframe seeking from the settings. */
  prefs: PlayerPrefs;
  /** fit, fill, stretch, original, or a ratio such as 16:9. */
  setAspect: (mode: string) => void;
  setAudioOptions: (device: string, passthrough: boolean, delayMs: number) => void;
  toggleStats: () => void;
  openBlurayMenu: () => void;
  discNav: (action: string, x?: number, y?: number) => void;
  switchDiscMode: (menu: boolean, playlist?: string) => void;
  windowAction: (a: WindowAction) => void;
  screenshot: () => Promise<ScreenshotResult>;
  /** The browser preview's music tags (the desktop player asks the backend). */
  music?: MusicInfo;
}

export const EMPTY_SNAPSHOT: MpvLiveSnapshot = {
  running: false,
  loading: true,
  title: '',
  path: '',
  mediaId: '',
  serverId: '',
  playing: false,
  timePos: 0,
  duration: 0,
  volume: 100,
  muted: false,
  speed: 1,
  audioId: 0,
  subId: 0,
  secondarySubId: 0,
  audioDelayMs: 0,
  subDelayMs: 0,
  audioDevice: '',
  audioPassthrough: false,
  audioDevices: [],
  tracks: [],
  chapters: [],
  chapter: -1,
  videoWidth: 0,
  videoHeight: 0,
  videoCodec: '',
  fps: 0,
  bitrateMbps: 0,
  netSpeed: 0,
  hdrFormat: '',
  primaries: '',
  transfer: '',
  sigPeak: 0,
  maxCll: 0,
  maxFall: 0,
  doviProfile: 0,
  hwdecCurrent: '',
  buffering: false,
  cacheEnd: 0,
  seeking: false,
  eof: false,
  error: '',
  hasBlurayMenu: false,
  analysisMode: 'off',
  analysisOverlays: NO_OVERLAYS,
  splitCompare: false,
  matchedFonts: [],
  startSec: 0,
  updatedAt: 0,
};

const EMPTY_WIN: PlayerWindowState = { fullscreen: false, maximized: false, onTop: false, focused: true };

export const DEFAULT_PREFS: PlayerPrefs = { showNetSpeed: false, screenshotButton: false, seekForwardSec: 10, seekBackSec: 10, keyframeSeek: false, hdrSplash: true, language: 'zh-CN', hideChrome: '3' };

/** The playhead now, interpolated between mpv's updates while playing. */
export function currentTime(ctl: Pick<PlayerController, 'clock'>): number {
  return ctl.clock.now();
}

/** The fields that change on their own every moment while playing. */
function layoutKey(s: MpvLiveSnapshot): string {
  const { timePos: _t, cacheEnd: _c, updatedAt: _u, bitrateMbps: _b, fps: _f, netSpeed: _n, ...rest } = s;
  return JSON.stringify(rest);
}

/* ---------- Real mpv (desktop player window and overlay) ---------- */

let subSaveTimer = 0;
/** Saves the subtitle style a moment after the last change (sliders send many). */
function saveSubSoon(style: SubtitleStyleSettings) {
  window.clearTimeout(subSaveTimer);
  subSaveTimer = window.setTimeout(() => void desktopBridge.saveSubtitleDefaults({ ...style, delayMs: 0 }).catch(() => {}), 600);
}
export function useMpvPlayer(): PlayerController {
  const [snap, setSnap] = useState<MpvLiveSnapshot>(EMPTY_SNAPSHOT);
  const [win, setWin] = useState<PlayerWindowState>(EMPTY_WIN);
  const [subStyle, setSubStyle] = useState<SubtitleStyleSettings>(DEFAULT_SUBTITLE_STYLE);
  const [hdrMap, setHdrMap] = useState<HdrToneMappingSettings>(DEFAULT_HDR_MAP);
  const [netSpeedPinned, setNetSpeedPinned] = useState(false);
  const [prefs, setPrefs] = useState<PlayerPrefs>(DEFAULT_PREFS);
  const optimistic = useRef<{ until: number; patch: Partial<MpvLiveSnapshot> }>({ until: 0, patch: {} });
  const clock = useMemo(() => new PlaybackClock(), []);
  const liveRef = useRef<MpvLiveSnapshot>(EMPTY_SNAPSHOT);
  const lastKey = useRef('');

  useEffect(() => {
    const apply = (s: MpvLiveSnapshot) => {
      const o = optimistic.current;
      const merged = performance.now() < o.until ? { ...s, ...o.patch } : s;
      liveRef.current = merged;
      clock.sync(merged);
      // Re-render only for what the chrome lays out from; the clock and the
      // ticker move the bars and the time in between.
      const key = layoutKey(merged);
      if (key !== lastKey.current) {
        lastKey.current = key;
        setSnap(merged);
      }
    };
    void desktopBridge.getMpvSnapshot().then(apply).catch(() => {});
    void desktopBridge.playerGetWindowState().then(setWin).catch(() => {});
    void desktopBridge
      .getState()
      .then((st) => {
        if (st.defaultSubtitleStyle) setSubStyle(st.defaultSubtitleStyle);
        if (st.defaultHdrMap) setHdrMap(st.defaultHdrMap);
      })
      .catch(() => {});
    const takePrefs = (p: PlayerPrefs) => {
      setNetSpeedPinned(p.showNetSpeed);
      setPrefs({ ...DEFAULT_PREFS, ...p });
      if (p.language) setLocale(normalizeLocale(p.language));
      applyBlurOff(Boolean(p.blurOff));
    };
    void desktopBridge.playerPrefs().then(takePrefs).catch(() => {});
    const off1 = onDesktopEvent<MpvLiveSnapshot>('myplayergo:mpv-state', apply);
    const off2 = onDesktopEvent<PlayerWindowState>('myplayergo:player-window', setWin);
    const off3 = onDesktopEvent<PlayerPrefs>('myplayergo:player-prefs', takePrefs);
    // 恢复默认 in the settings: Go already applied them to mpv.
    const off4 = onDesktopEvent<PlayerDefaults>('myplayergo:player-defaults', (d) => {
      window.clearTimeout(subSaveTimer);
      if (d.defaultSubtitleStyle) setSubStyle(d.defaultSubtitleStyle);
      if (d.defaultHdrMap) setHdrMap(d.defaultHdrMap);
    });
    return () => {
      off1();
      off2();
      off3();
      off4();
    };
  }, [clock]);

  /** Shows a change at once; mpv's own update confirms it a moment later. */
  const optimisticSet = useCallback((patch: Partial<MpvLiveSnapshot>) => {
    const { timePos, ...rest } = patch;
    optimistic.current = { until: performance.now() + 450, patch: { ...optimistic.current.patch, ...rest } };
    if (timePos !== undefined) clock.jump(timePos);
    if (Object.keys(rest).length > 0) {
      setSnap((s) => {
        const next = { ...s, ...rest };
        lastKey.current = layoutKey(next);
        return next;
      });
      clock.sync({ ...liveRef.current, ...rest, timePos: clock.now() }, false);
    }
  }, [clock]);

  const lastFast = useRef(0);
  return useMemo<PlayerController>(
    () => ({
      kind: 'mpv',
      snap,
      clock,
      live: () => liveRef.current,
      win,
      subStyle,
      hdrMap,
      togglePause: () => {
        // At the end, play again from the start (the backend seeks there).
        optimisticSet(snap.eof ? { playing: true, eof: false, timePos: 0 } : { playing: !snap.playing });
        void desktopBridge.mpvTogglePause().catch(() => {});
      },
      seek: (sec, fast) => {
        const t = Math.max(0, snap.duration > 0 ? Math.min(snap.duration - 0.5, sec) : sec);
        optimisticSet({ timePos: t, eof: false });
        if (fast) {
          const now = performance.now();
          if (now - lastFast.current < 90) return;
          lastFast.current = now;
          void desktopBridge.mpvSeekFast(t).catch(() => {});
        } else {
          void desktopBridge.mpvSeek(t, false).catch(() => {});
        }
      },
      seekKeyframe: (dir) => {
        void desktopBridge.mpvSeekKeyframe(dir).catch(() => {});
      },
      seekBy: (d) => {
        const t = Math.max(0, clock.now() + d);
        optimisticSet({ timePos: snap.duration > 0 ? Math.min(snap.duration, t) : t });
        void desktopBridge.mpvSeek(d, true).catch(() => {});
      },
      setVolume: (v) => {
        const vol = Math.max(0, Math.min(150, Math.round(v)));
        optimisticSet({ volume: vol, muted: false });
        void desktopBridge.mpvSetVolume(vol, false).catch(() => {});
      },
      toggleMute: () => {
        optimisticSet({ muted: !snap.muted });
        void desktopBridge.mpvSetVolume(snap.volume, !snap.muted).catch(() => {});
      },
      setSpeed: (s) => {
        optimisticSet({ speed: s });
        void desktopBridge.mpvSetSpeed(s).catch(() => {});
      },
      setReverse: (on) => {
        optimisticSet({ reverse: on });
        void desktopBridge.mpvSetReverse(on).catch(() => {});
      },
      setTrack: (kind, id) => {
        optimisticSet(kind === 'audio' ? { audioId: id } : kind === 'sub2' ? { secondarySubId: id } : { subId: id });
        void desktopBridge.mpvSetTrack(kind, id).catch(() => {});
      },
      setSubDelay: (ms) => {
        optimisticSet({ subDelayMs: ms });
        void desktopBridge.mpvSetSubDelay(ms).catch(() => {});
      },
      addSubtitle: () => {
        void desktopBridge
          .pickSubtitleFile()
          .then((p) => (p ? desktopBridge.mpvAddSubtitle(p) : undefined))
          .catch(() => {});
      },
      setChapter: (i) => {
        const ch = snap.chapters[i];
        if (ch) optimisticSet({ timePos: ch.time, chapter: i });
        void desktopBridge.mpvSetChapter(i).catch(() => {});
      },
      setAnalysis: (m) => {
        optimisticSet({ analysisMode: m });
        void desktopBridge.mpvSetAnalysisMode(m).catch(() => {});
      },
      setAnalysisOverlays: (o) => {
        optimisticSet({ analysisOverlays: o });
        saveOverlays(o);
        void desktopBridge.mpvSetAnalysisOverlays(o).catch(() => {});
      },
      setDoviEL: (enabled) => {
        optimisticSet({ doviElDisabled: !enabled });
        void desktopBridge.mpvSetDoviEL(enabled).catch(() => {});
      },
      patchHdr: (p) => {
        setHdrMap((prev) => {
          const next = { ...prev, ...p };
          void desktopBridge.mpvApplyHdrMap(next).catch(() => {});
          return next;
        });
        if (p.splitCompare !== undefined) optimisticSet({ splitCompare: p.splitCompare });
      },
      saveHdrDefault: () => void desktopBridge.saveHdrDefaults(hdrMap).catch(() => {}),
      // Every change is the style from now on (no separate "set as
      // default"); the delay belongs to this film only.
      patchSub: (p) => {
        setSubStyle((prev) => {
          const next = { ...prev, ...p };
          void desktopBridge.mpvApplySubtitleStyle(next).catch(() => {});
          saveSubSoon(next);
          return next;
        });
      },
      saveSubDefault: () => void desktopBridge.saveSubtitleDefaults(subStyle).catch(() => {}),
      resetSub: () => {
        const next = { ...DEFAULT_SUBTITLE_STYLE, delayMs: subStyle.delayMs };
        setSubStyle(next);
        void desktopBridge.mpvApplySubtitleStyle(next).catch(() => {});
        saveSubSoon(next);
      },
      netSpeedPinned,
      setNetSpeedPinned: (on) => {
        setNetSpeedPinned(on);
        void desktopBridge.playerShowNetSpeed(on).catch(() => {});
      },
      prefs,
      setAspect: (mode) => {
        optimisticSet({ aspectMode: mode });
        void desktopBridge.mpvSetAspect(mode).catch(() => {});
      },
      setAudioOptions: (device, passthrough, delayMs) => {
        optimisticSet({ audioDevice: device, audioPassthrough: passthrough, audioDelayMs: delayMs });
        void desktopBridge.mpvSetAudioOptions(device, passthrough, delayMs).catch(() => {});
      },
      toggleStats: () => setStatsOpen(!statsOpen()),
      openBlurayMenu: () => {
        if (snap.discMenuMode) void desktopBridge.mpvDiscNav('menu').catch(() => {});
        else void desktopBridge.mpvSwitchDiscMode(true, '').catch(() => {});
      },
      discNav: (action, x = -1, y = -1) => void desktopBridge.mpvDiscNav(action, x, y).catch(() => {}),
      switchDiscMode: (menu, playlist = '') => void desktopBridge.mpvSwitchDiscMode(menu, playlist).catch(() => {}),
      windowAction: (a) => void desktopBridge.playerWindowAction(a).catch(() => {}),
      screenshot: async () => {
        try {
          return await desktopBridge.playerScreenshot();
        } catch (err) {
          throw new Error(errorMessage(err));
        }
      },
    }),
    [snap, clock, win, subStyle, hdrMap, optimisticSet, netSpeedPinned, prefs],
  );
}

/* ---------- Browser simulator ---------- */

interface SimDeps {
  player: PlayerSession;
  media: MediaItem;
  updatePlayer: (p: Partial<PlayerSession>) => void;
  closePlayer: () => void;
  subStyle: SubtitleStyleSettings;
  hdrMap: HdrToneMappingSettings;
  updateSubtitleStyle: (p: Partial<SubtitleStyleSettings>) => void;
  updateHdrMap: (p: Partial<HdrToneMappingSettings>) => void;
  saveSub: () => void;
  saveHdr: () => void;
  setAnalysisMode: (m: AnalysisMode) => void;
}

export function useSimPlayer(d: SimDeps): PlayerController {
  const { player, media } = d;
  const [fs, setFs] = useState(false);
  const [sub2, setSub2] = useState(0);
  const [netPinned, setNetPinned] = useState(false);
  const [aspect, setAspect] = useState('fit');
  const [simOverlays, setSimOverlays] = useState<AnalysisOverlays>(NO_OVERLAYS);
  const clock = useMemo(() => new PlaybackClock(), []);
  useEffect(() => {
    clock.sync({ timePos: player.currentTimeSec, playing: player.playing, speed: player.playbackRate, duration: media.durationSec, cacheEnd: Math.min(media.durationSec, player.currentTimeSec + 180), seeking: false, buffering: false, loading: false });
  }, [clock, player.currentTimeSec, player.playing, player.playbackRate, media.durationSec]);

  useEffect(() => {
    if (!player.playing) return;
    const id = window.setInterval(() => {
      d.updatePlayer({
        currentTimeSec: player.currentTimeSec + player.playbackRate >= media.durationSec ? 0 : player.currentTimeSec + player.playbackRate,
      });
    }, 1000);
    return () => window.clearInterval(id);
  }, [player.playing, player.currentTimeSec, player.playbackRate, media.durationSec, d]);

  const tracks: MpvTrack[] = useMemo(
    () => [
      { id: 1, type: 'video', title: '', lang: '', codec: media.videoCodec.toLowerCase(), selected: true, external: false, width: media.resolution === '4K' ? 3840 : 1920, height: media.resolution === '4K' ? 2160 : 1080 },
      ...media.audioTracks.map((t, i) => ({ id: i + 1, type: 'audio' as const, title: t.label, lang: t.language, codec: t.codec, selected: player.audioTrackId === t.id, external: false, default: t.isDefault })),
      ...media.subtitleTracks.map((t, i) => ({ id: i + 1, type: 'sub' as const, title: t.label, lang: t.language, codec: t.codec, selected: player.subtitleTrackId === t.id, external: false, default: t.isDefault, forced: t.isForced })),
    ],
    [media, player.audioTrackId, player.subtitleTrackId],
  );

  const snap: MpvLiveSnapshot = {
    ...EMPTY_SNAPSHOT,
    running: true,
    loading: false,
    title: media.title,
    path: media.path,
    mediaId: media.id,
    serverId: media.serverId,
    playing: player.playing,
    timePos: player.currentTimeSec,
    duration: media.durationSec,
    volume: player.volume,
    muted: player.muted,
    speed: player.playbackRate,
    audioId: Math.max(0, media.audioTracks.findIndex((t) => t.id === player.audioTrackId) + 1),
    subId: Math.max(0, media.subtitleTracks.findIndex((t) => t.id === player.subtitleTrackId) + 1),
    secondarySubId: sub2,
    netSpeed: 6_400_000,
    audioDelayMs: player.audioDelayMs,
    subDelayMs: d.subStyle.delayMs,
    audioDevice: player.audioDevice,
    audioPassthrough: player.audioPassthrough,
    audioDevices: player.audioDevices,
    tracks,
    chapters: media.chapters.map((c) => ({ title: c.title, time: c.timeSec })),
    chapter: media.chapters.reduce((acc, c, i) => (c.timeSec <= player.currentTimeSec ? i : acc), -1),
    videoWidth: media.resolution === '4K' ? 3840 : 1920,
    videoHeight: media.resolution === '4K' ? 2160 : 1080,
    videoCodec: media.videoCodec,
    fps: 23.976,
    bitrateMbps: media.bitrateMbps,
    hdrFormat: media.hdrFormat,
    primaries: media.gamut === 'BT.2020' ? 'BT.2020' : 'BT.709',
    transfer: media.hdrFormat === 'SDR' ? 'BT.1886' : 'PQ',
    sigPeak: media.maxCll / 203,
    maxCll: media.maxCll,
    maxFall: media.maxFall,
    hwdecCurrent: 'd3d11va',
    cacheEnd: Math.min(media.durationSec, player.currentTimeSec + 180),
    hasBlurayMenu: media.hasBlurayMenu,
    analysisMode: player.analysisMode,
    analysisOverlays: simOverlays,
    splitCompare: d.hdrMap.splitCompare,
    aspectMode: aspect,
    audio: isAudioPath(media.path),
    updatedAt: Date.now(),
  };

  const simSeek = (sec: number) => {
    const t = Math.max(0, Math.min(media.durationSec, sec));
    clock.jump(t);
    d.updatePlayer({ currentTimeSec: t });
  };
  return {
    kind: 'sim',
    snap,
    clock,
    live: () => snap,
    win: { fullscreen: fs, maximized: false, onTop: false, focused: true },
    subStyle: d.subStyle,
    hdrMap: d.hdrMap,
    togglePause: () => d.updatePlayer({ playing: !player.playing }),
    seek: (sec) => simSeek(sec),
    seekBy: (delta) => simSeek(clock.now() + delta),
    seekKeyframe: (dir) => simSeek(clock.now() + dir * 2),
    setVolume: (v) => d.updatePlayer({ volume: Math.max(0, Math.min(150, Math.round(v))), muted: false }),
    toggleMute: () => d.updatePlayer({ muted: !player.muted }),
    setSpeed: (s) => d.updatePlayer({ playbackRate: s }),
    setReverse: () => {},
    setTrack: (kind, id) => {
      if (kind === 'audio') d.updatePlayer({ audioTrackId: media.audioTracks[id - 1]?.id ?? '' });
      else if (kind === 'sub2') setSub2(id);
      else d.updatePlayer({ subtitleTrackId: id > 0 ? (media.subtitleTracks[id - 1]?.id ?? '') : '' });
    },
    setSubDelay: (ms) => d.updateSubtitleStyle({ delayMs: ms }),
    addSubtitle: () => {},
    setChapter: (i) => {
      const c = media.chapters[i];
      if (c) simSeek(c.timeSec);
    },
    setAnalysis: d.setAnalysisMode,
    setAnalysisOverlays: (o) => {
      setSimOverlays(o);
      saveOverlays(o);
    },
    setDoviEL: () => {},
    patchHdr: d.updateHdrMap,
    saveHdrDefault: d.saveHdr,
    patchSub: d.updateSubtitleStyle,
    saveSubDefault: d.saveSub,
    resetSub: () => d.updateSubtitleStyle({ ...DEFAULT_SUBTITLE_STYLE, delayMs: d.subStyle.delayMs }),
    netSpeedPinned: netPinned,
    setNetSpeedPinned: setNetPinned,
    prefs: DEFAULT_PREFS,
    setAspect,
    setAudioOptions: (device, passthrough, delayMs) => d.updatePlayer({ audioDevice: device, audioPassthrough: passthrough, audioDelayMs: delayMs }),
    toggleStats: () => setStatsOpen(!statsOpen()),
    openBlurayMenu: () => d.updatePlayer({ showBlurayMenu: true }),
    discNav: () => {},
    switchDiscMode: () => {},
    windowAction: (a) => {
      if (a === 'close' || a === 'library') d.closePlayer();
      else if (a === 'fullscreen') {
        setFs((v) => !v);
        if (!document.fullscreenElement) void document.documentElement.requestFullscreen?.().catch(() => {});
        else void document.exitFullscreen?.().catch(() => {});
      } else if (a === 'exit-fullscreen') {
        setFs(false);
        if (document.fullscreenElement) void document.exitFullscreen?.().catch(() => {});
      }
    },
    screenshot: async () => ({ copied: true }),
    music: MOCK_MUSIC[media.id],
  };
}
