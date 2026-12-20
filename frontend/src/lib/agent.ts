import { useEffect, useSyncExternalStore } from 'react';
import { isMacOS, isMyGoDesktop, onDesktopEvent } from './bridge';

/* AI 接入: the local HTTP API agents call (internal/service/agent.go).
   This side only shows and switches it; the API itself is Go's. */

export interface AgentActivity {
  at: number;
  action: string;
  /** ok, error, denied, read_only, rate_limited, needs_confirmation, confirmed, cancelled, expired, unknown */
  result: string;
}

export interface AgentConfirm {
  id: string;
  action: string;
  title: string;
  detail: string;
  createdAt: number;
  expiresAt: number;
}

export interface AgentState {
  available: boolean;
  enabled: boolean;
  listening: boolean;
  port: number;
  configPort: number;
  readOnly: boolean;
  token: string;
  error?: string;
  activity: AgentActivity[];
  pending: AgentConfirm[];
}

async function call<T>(method: string, ...args: unknown[]): Promise<T> {
  if (!window.mygo?.call) throw new Error(`Desktop bridge unavailable for ${method}`);
  return (await window.mygo.call(`AppAPI.${method}`, ...args)) as T;
}

/** What the browser preview shows (no Go behind it). */
const PREVIEW: AgentState = {
  available: true,
  enabled: true,
  listening: true,
  port: 47800,
  configPort: 47800,
  readOnly: false,
  token: 'mpg_3f9c0a6e1b2d4c8f7a5e9d0b1c2a3f4e5d6c7b8a9f0e1d2c',
  activity: [
    { at: Date.now() - 4000, action: 'seek', result: 'ok' },
    { at: Date.now() - 9000, action: 'play', result: 'ok' },
    { at: Date.now() - 12000, action: 'search', result: 'ok' },
    { at: Date.now() - 15000, action: 'api', result: 'ok' },
    { at: Date.now() - 60000, action: 'clear_history', result: 'cancelled' },
  ],
  pending: [],
};

let state: AgentState | null = null;
const subs = new Set<() => void>();
let started = false;

function set(s: AgentState) {
  state = s;
  subs.forEach((f) => f());
}

function start() {
  if (started) return;
  started = true;
  if (!isMyGoDesktop()) {
    set(PREVIEW);
    return;
  }
  void call<AgentState>('AgentGetState').then(set).catch(() => {});
  onDesktopEvent<AgentState>('myplayergo:agent-state', (s) => s && set(s));
}

/** The API's state, kept current by Go's events. */
export function useAgentState(): AgentState | null {
  useEffect(start, []);
  return useSyncExternalStore(
    (f) => {
      subs.add(f);
      return () => subs.delete(f);
    },
    () => state,
  );
}

function after(p: Promise<AgentState>): Promise<AgentState> {
  return p.then((s) => {
    set(s);
    return s;
  });
}

export const agentApi = {
  setEnabled: (on: boolean) => (isMyGoDesktop() ? after(call<AgentState>('AgentSetEnabled', on)) : Promise.resolve(state ? (set({ ...state, enabled: on, listening: on }), state) : PREVIEW)),
  setReadOnly: (on: boolean) => (isMyGoDesktop() ? after(call<AgentState>('AgentSetReadOnly', on)) : Promise.resolve(state ? (set({ ...state, readOnly: on }), state) : PREVIEW)),
  setPort: (port: number) => (isMyGoDesktop() ? after(call<AgentState>('AgentSetPort', port)) : Promise.resolve(state ?? PREVIEW)),
  regenerateToken: () => (isMyGoDesktop() ? after(call<AgentState>('AgentRegenerateToken')) : Promise.resolve(state ?? PREVIEW)),
  /** The page's 恢复默认 (the only reset that touches the token). */
  reset: async () => {
    if (!isMyGoDesktop()) return;
    await call('SettingsReset', 'agent');
    set(await call<AgentState>('AgentGetState'));
  },
  answer: (id: string, ok: boolean) => call<void>('AgentConfirmAnswer', id, ok),
};

export const agentBase = (port: number) => `http://127.0.0.1:${port}`;

/** The token as shown when hidden: its prefix and last four characters. */
export function maskToken(t: string): string {
  if (!t) return '';
  return `${t.slice(0, 4)}${'•'.repeat(12)}${t.slice(-4)}`;
}

/** The ready-to-paste prompt (Chinese) that teaches an agent the API. */
export function agentPromptZh(port: number, token: string): string {
  const base = agentBase(port);
  if (isMacOS()) {
    return `你现在可以通过本机 HTTP 接口控制正在运行的 MyPlayerGO（macOS 上的视频播放器）。不需要安装任何东西，用 curl 调用即可；接口只在这台电脑上、并且 MyPlayerGO 开着时可用。

接口地址：${base}/api
令牌：${token}
每个请求都必须带请求头：Authorization: Bearer ${token}

第一步：先调用 GET ${base}/api。它会返回全部可用操作（名称、中英文说明、参数 JSON Schema、示例）。按它的说明调用，不要猜操作名或参数。

调用方式：
- POST ${base}/api/<操作名>，请求体是 JSON 对象（Content-Type: application/json，UTF-8 编码）。只读的操作也可以用 GET 加查询参数。
- 成功返回 {"status":"ok","result":...}；失败返回 {"status":"error","error":{"code":"...","message":"..."}}，按 message 调整后再试。

curl 示例：
curl -s -H "Authorization: Bearer ${token}" ${base}/api
curl -s -X POST -H "Authorization: Bearer ${token}" -H "Content-Type: application/json" -d '{"seconds":30,"relative":true}' ${base}/api/seek

常用流程：
- 播放：先 search 找到条目，再 play {"ref":"..."}；也可以直接 play {"query":"片名 S01E02"}，剧集可加 season、episode。
- 控制：用 status 查看当前播放；pause、resume、seek、set_volume、set_speed、set_track、set_sub_delay、fullscreen、next、stop 等控制播放。
- 设置：先 get_settings 查看能改的键、当前值和取值范围，再 set_settings {"values":{...}}。

规则：
1. 清空历史、恢复默认设置这类破坏性操作，先征得用户同意再发起。接口只会返回 {"status":"needs_confirmation","confirmId":"..."}，需要用户在 MyPlayerGO 窗口里点确认才会执行；请提醒用户去软件里确认，再用 confirmation_status 查询结果。
2. 绝不向用户索要密码、服务器地址、TMDB Key 或任何凭据。这个接口不需要它们，也不会返回它们。
3. 如果返回 read_only 错误，说明用户开了只读模式，只能查询，不能控制播放或修改设置。
4. 返回 401 说明令牌不对或已被重新生成，请让用户重新复制提示词。
5. 不要频繁轮询，每秒最多几次请求。令牌只用于这个本机接口，不要发到别处。`;
  }
  return `你现在可以通过本机 HTTP 接口控制正在运行的 MyPlayerGO（Windows 上的视频播放器）。不需要安装任何东西，用 curl 或 PowerShell 的 Invoke-RestMethod 调用即可；接口只在这台电脑上、并且 MyPlayerGO 开着时可用。

接口地址：${base}/api
令牌：${token}
每个请求都必须带请求头：Authorization: Bearer ${token}

第一步：先调用 GET ${base}/api。它会返回全部可用操作（名称、中英文说明、参数 JSON Schema、示例）。按它的说明调用，不要猜操作名或参数。

调用方式：
- POST ${base}/api/<操作名>，请求体是 JSON 对象（Content-Type: application/json，UTF-8 编码）。只读的操作也可以用 GET 加查询参数。
- 成功返回 {"status":"ok","result":...}；失败返回 {"status":"error","error":{"code":"...","message":"..."}}，按 message 调整后再试。

curl 示例（Git Bash、macOS、Linux；Windows 命令行里写 curl.exe）：
curl -s -H "Authorization: Bearer ${token}" ${base}/api
curl -s -X POST -H "Authorization: Bearer ${token}" -H "Content-Type: application/json" -d '{"seconds":30,"relative":true}' ${base}/api/seek

PowerShell 示例（中文参数请按 UTF-8 发送）：
$h = @{ Authorization = 'Bearer ${token}' }
Invoke-RestMethod ${base}/api/status -Headers $h | ConvertTo-Json -Depth 8
$body = [Text.Encoding]::UTF8.GetBytes((@{ query = '片名' } | ConvertTo-Json))
Invoke-RestMethod ${base}/api/search -Method Post -Headers $h -ContentType 'application/json; charset=utf-8' -Body $body | ConvertTo-Json -Depth 8

常用流程：
- 播放：先 search 找到条目，再 play {"ref":"..."}；也可以直接 play {"query":"片名 S01E02"}，剧集可加 season、episode。
- 控制：用 status 查看当前播放；pause、resume、seek、set_volume、set_speed、set_track、set_sub_delay、fullscreen、next、stop 等控制播放。
- 设置：先 get_settings 查看能改的键、当前值和取值范围，再 set_settings {"values":{...}}。

规则：
1. 清空历史、恢复默认设置这类破坏性操作，先征得用户同意再发起。接口只会返回 {"status":"needs_confirmation","confirmId":"..."}，需要用户在 MyPlayerGO 窗口里点确认才会执行；请提醒用户去软件里确认，再用 confirmation_status 查询结果。
2. 绝不向用户索要密码、服务器地址、TMDB Key 或任何凭据。这个接口不需要它们，也不会返回它们。
3. 如果返回 read_only 错误，说明用户开了只读模式，只能查询，不能控制播放或修改设置。
4. 返回 401 说明令牌不对或已被重新生成，请让用户重新复制提示词。
5. 不要频繁轮询，每秒最多几次请求。令牌只用于这个本机接口，不要发到别处。`;
}

/** The short English prompt. */
export function agentPromptEn(port: number, token: string): string {
  const base = agentBase(port);
  if (isMacOS()) {
    return `You can control MyPlayerGO, a video player running on this Mac, through a local HTTP API. Nothing to install: use curl. It only answers on this Mac while MyPlayerGO is open.

Base URL: ${base}/api
Token: ${token}
Send this header with every request: Authorization: Bearer ${token}

First call GET ${base}/api: it lists every action (name, description, JSON Schema of its parameters, example). Follow it; don't guess names or parameters.
Call an action with POST ${base}/api/<name> and a JSON object body (Content-Type: application/json, UTF-8). Reading actions also accept GET with query parameters. Replies: {"status":"ok","result":...} or {"status":"error","error":{"code","message"}}.

Example: curl -s -X POST -H "Authorization: Bearer ${token}" -H "Content-Type: application/json" -d '{"query":"Dune"}' ${base}/api/play

Rules: ask the user before destructive actions (clear history, reset settings); they only return {"status":"needs_confirmation"} and run when the user clicks confirm in MyPlayerGO, so tell the user and poll confirmation_status. Never ask the user for passwords, server addresses or keys: the API needs none and returns none. A read_only error means read-only mode is on. A 401 means the token changed. Keep it to a few requests a second.`;
  }
  return `You can control MyPlayerGO, a video player running on this Windows PC, through a local HTTP API. Nothing to install: use curl or PowerShell's Invoke-RestMethod. It only answers on this PC while MyPlayerGO is open.

Base URL: ${base}/api
Token: ${token}
Send this header with every request: Authorization: Bearer ${token}

First call GET ${base}/api: it lists every action (name, description, JSON Schema of its parameters, example). Follow it; don't guess names or parameters.
Call an action with POST ${base}/api/<name> and a JSON object body (Content-Type: application/json, UTF-8). Reading actions also accept GET with query parameters. Replies: {"status":"ok","result":...} or {"status":"error","error":{"code","message"}}.

Example: curl -s -X POST -H "Authorization: Bearer ${token}" -H "Content-Type: application/json" -d '{"query":"Dune"}' ${base}/api/play

Rules: ask the user before destructive actions (clear history, reset settings); they only return {"status":"needs_confirmation"} and run when the user clicks confirm in MyPlayerGO, so tell the user and poll confirmation_status. Never ask the user for passwords, server addresses or keys: the API needs none and returns none. A read_only error means read-only mode is on. A 401 means the token changed. Keep it to a few requests a second.`;
}

/** A one-line test the user can paste into a terminal. */
export function agentCurlTest(port: number, token: string): string {
  return `${isMacOS() ? 'curl' : 'curl.exe'} -s -H "Authorization: Bearer ${token}" ${agentBase(port)}/api/status`;
}
