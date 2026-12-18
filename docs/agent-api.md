# AI 接入

MyPlayerGO 自带一个本机 HTTP 接口。打开后，任何能运行命令或发 HTTP 请求的 AI 工具（Claude Code、Codex、Cursor 等）或脚本都能控制播放器：搜索片库、播放、暂停、跳转、调音量、换字幕、修改部分设置等。不需要安装插件、MCP 客户端或额外进程，用 `curl` 或 PowerShell 的 `Invoke-RestMethod` 即可。

## 开启

1. 打开 设置 › **AI 接入**。
2. 打开「允许 AI 控制」。页面会显示实际监听的地址，例如 `监听中 127.0.0.1:47800`。
3. 点「复制提示词」，粘贴给你的 AI。提示词里已经写好了地址、令牌和调用规则。
4. 想先确认接口正常，可以点「复制 curl 测试命令」，在终端运行，返回当前播放状态即可。

默认关闭。接口只在主程序里运行，额外打开的播放窗口不提供。

## 地址和端口

- 地址：`http://127.0.0.1:<端口>/api`，只监听本机，局域网里的其他设备访问不到。
- 端口默认 47800，可以在设置里改（1024–65535）。端口被占用时会依次尝试后面的端口（最多 20 个），设置页显示实际使用的端口。

## 令牌

- 每个请求都要带请求头 `Authorization: Bearer <令牌>`（也接受 `X-MyPlayerGO-Token: <令牌>`）。令牌缺失或错误返回 401。
- 第一次开启时自动生成随机令牌（`mpg_` 开头）。设置页可以显示、复制或重新生成；重新生成后旧令牌立即失效，需要把新的提示词再发给 AI。
- 令牌和接口设置保存在数据目录的 `agent.json` 里（不在 `state.json` 中），不会随配置导出，也不会同步到云端账户。
- 不要把令牌发给本机以外的任何地方。

## 接入提示词

「复制提示词」得到的是一段可以直接粘贴的说明（中文或英文），内容包括：

- 接口地址和令牌；
- 第一步先调用 `GET /api`，按返回的操作列表调用，不要猜操作名和参数；
- curl 和 PowerShell 的调用示例；
- 常用流程：先 `search` 再 `play`，用 `status` 查看播放状态，先 `get_settings` 再 `set_settings`；
- 规则：破坏性操作先征得用户同意；不要索要密码、服务器地址或任何凭据；遇到 `read_only` 或 401 怎么处理；不要频繁轮询。

设置页下方有提示词预览。

## 调用方式

- `GET /api`：自描述。返回调用规则和全部操作，每个操作带名称、中英文说明、参数的 JSON Schema、示例，以及是否会改动、是否需要确认。
- `POST /api/<操作名>`：请求体是 JSON 对象（`Content-Type: application/json`，UTF-8）。只读的操作也可以用 `GET`，参数放在查询串里。
- 返回：
  - 成功：`{"status":"ok","result":...}`
  - 失败：`{"status":"error","error":{"code":"...","message":"..."}}`
  - 需要确认：HTTP 202，`{"status":"needs_confirmation","confirmId":"..."}`

示例：

```sh
curl -s -H "Authorization: Bearer <令牌>" http://127.0.0.1:47800/api/status
curl -s -X POST -H "Authorization: Bearer <令牌>" -H "Content-Type: application/json" \
  -d '{"query":"沙丘 2021"}' http://127.0.0.1:47800/api/play
```

Windows 命令提示符里请写 `curl.exe`。PowerShell 发送中文参数时，请按 UTF-8 编码请求体。

## 安全规则

- **只接受本机程序的请求。** 只监听 127.0.0.1；不发送任何 CORS 头；带 `Origin` 的请求、跨站请求和 OPTIONS 预检一律返回 403，网页无法调用这个接口。`Host` 不是 127.0.0.1 或 localhost 时也返回 403（防 DNS 重绑定）。
- **只读模式。** 打开后只能查询状态、搜索和读取记录；控制播放、修改设置等操作返回 403 `read_only`。会改动的操作不接受 `GET`。
- **破坏性操作要在软件里确认。** 清空播放记录、恢复默认设置、清空搜索索引、重新刮削全部这几个操作，接口只登记请求并返回 `needs_confirmation`，MyPlayerGO 主窗口会弹出确认框，用户点「确认执行」才会执行，2 分钟内不确认自动取消。接口本身没有确认的入口。同一时间只能有一个待确认的操作，可以用 `confirmation_status` 查询结果。
- **不会泄露凭据。** 返回的路径会去掉 URL 里的用户名、密码以及 token、key 一类的查询参数；媒体服务器的串流地址不会返回，条目用短的 `ref` 表示。服务器密码、TMDB Key、账户和同步设置都无法通过接口读取或修改。
- **设置白名单。** `set_settings` 只能修改白名单里的设置（外观、常规、播放、字幕样式、HDR、跳过片头片尾、搜索等），每一项都会检查类型和取值范围。服务器、账户与同步、TMDB Key、文件关联、截图文件夹等不在白名单里。
- **限速。** 每秒 20 次，突发最多 40 次，超出返回 429。请求体最大 64 KB。
- **最近调用。** 设置页列出最近 40 次调用的操作名、时间和结果，只保存在内存里，不记录参数和令牌。
- 设置页的「恢复默认」会关闭接口、端口改回 47800、关闭只读模式并生成新令牌。其他「恢复默认」不影响 AI 接入。

## 操作一览

共 37 个操作，完整说明以 `GET /api` 的返回为准。

| 分组 | 操作 |
| --- | --- |
| 播放 | `status`、`play`、`pause`、`resume`、`toggle_pause`、`stop`、`seek`、`set_volume`、`set_speed`、`next`、`previous`、`chapter`、`set_track`、`set_sub_delay`、`fullscreen`、`screenshot` |
| 媒体库 | `search`、`list_sources`、`browse`、`history`、`favorites`、`recently_added` |
| 刮削 | `scrape_folder`、`rematch`、`unmatched`、`scrape_status` |
| 设置 | `get_settings`、`set_settings` |
| 电视直播 | `iptv_search`、`iptv_play` |
| 统计 | `tickets`、`stats` |
| 需要确认 | `clear_history`、`reset_settings`、`clear_search_index`、`rescrape_all`，以及查询结果的 `confirmation_status` |

几点说明：

- `play` 接受 `query`（按片名或文件名搜索，如 `"某剧 S01E03"`）、`ref`（`search`、`browse`、`recently_added` 返回的条目）、`path`（本机文件，或服务器上的路径加 `serverId`）或 `historyIndex` 之一；剧集可以加 `season`、`episode`，还可以加 `startSec`、`fromStart`、`muted`。默认从上次的位置继续。
- `search` 使用和顶部搜索栏相同的匹配规则（拼音、繁简、错字、年份、SxxExx）。
- `seek` 支持绝对秒数、相对秒数和百分比。
- `screenshot` 直接保存到截图文件夹并返回文件路径。

## 相关代码

- `internal/service/agent.go`：服务器、认证、来源检查、限速、最近调用、确认流程、设置页接口
- `internal/service/agent_actions.go`：操作表、自描述、设置白名单和各操作的实现
- `frontend/src/lib/agent.ts`：设置页状态和提示词
- `frontend/src/components/AgentSettings.tsx`、`frontend/src/components/AgentHost.tsx`：设置页，以及主窗口里的搜索 / 播放桥和确认框
