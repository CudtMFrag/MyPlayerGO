<div align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/brand/logo-dark.png" />
    <img src="assets/brand/logo-light.png" width="72" height="72" alt="MyPlayerGO Logo" />
  </picture>
  <h1>MyPlayerGO</h1>
  <p><strong>开箱即用的桌面播放器与海报墙媒体库，基于 MyGO 和 mpv 搭建。</strong></p>
  <p>本地 / SMB / WebDAV / NFS / SFTP / FTP / Jellyfin / Emby / Plex<br />双层杜比 · 蓝光菜单 · HDR 映射 · 实时亮度分析 · 多源刮削 · 离线下载 · IPTV 直播 · 云同步 · AI 接口</p>

  <p>
    <a href="https://github.com/WhiteBr1ck/MyPlayerGO/releases"><img src="https://img.shields.io/github/v/release/WhiteBr1ck/MyPlayerGO?label=Release&color=2563eb" height="20" alt="Release" /></a>
    <a href="LICENSE"><img src="https://img.shields.io/github/license/WhiteBr1ck/MyPlayerGO?label=License&color=16a34a" height="20" alt="GPL-3.0 License" /></a>
    <img src="https://img.shields.io/badge/Core-mpv%20%2B%20libplacebo-0f172a" height="20" alt="mpv + libplacebo" />
    <img src="https://img.shields.io/badge/Platform-Windows%2010%2F11%20%7C%20macOS%20(Apple%20Silicon)-475569" height="20" alt="Windows 10/11 & macOS Apple Silicon" />
  </p>

  <p><strong>简体中文</strong> | <a href="README.en.md">English</a></p>
  <p>
    <a href="#主要功能">主要功能</a> |
    <a href="#界面预览">界面预览</a> |
    <a href="#视觉与交互">视觉与交互</a> |
    <a href="#扩展插件持续更新中">扩展插件</a> |
    <a href="#ai-接入默认关闭">AI 接入</a> |
    <a href="#安装与更新">安装与更新</a> |
    <a href="#配置说明">配置说明</a> |
    <a href="#更新日志">更新日志</a>
  </p>
</div>

<p align="center">
  <img src="docs/images/hero-main.png" alt="MyPlayerGO 主界面" width="100%" />
</p>

---

## 主要功能

- **播放能力**
  - **视频格式**：支持 MKV、MP4、M4V、MOV、TS、M2TS、AVI、WebM、FLV、WMV 等主流封装格式。
  - **蓝光原盘**：本地、所有网络共享（SMB、WebDAV、NFS、SFTP、FTP）及媒体服务器（Jellyfin、Emby、Plex）上的 BDMV 目录与 ISO 镜像均支持直接播放正片或打开完整交互菜单（HDMV 与 BD-J，需安装蓝光菜单扩展），完整处理多段无缝分支「肉酱盘」，选片后自动切回直放保留增强层。
  - **HDR 与杜比视界**：支持 HDR10、HDR10+、HLG 与 Dolby Vision（Profile 4 / 5 / 7 / 8，双层 Profile 7 的 FEL / MEL）；Windows 与 macOS 屏幕均可原生输出 HDR。
  - **音频格式**：支持 FLAC、ALAC、WAV、AIFF、APE、WavPack、DSD（DSF / DFF）等无损与 Hi-Res 音频，以及 MP3、AAC、Opus、Ogg、WMA。
- **网络协议**：支持本地文件夹、SMB、WebDAV、NFS（内置 NFSv3 客户端，Windows 家庭版免配置）、SFTP（支持密钥登录）、FTP / FTPS，以及 Jellyfin、Emby 与 Plex 媒体服务器（支持多版本切换与记录进度）。
- **海报墙媒体库与刮削**：支持 TMDB、Bangumi、TVmaze、iTunes 与本地 NFO 自动刮削海报与简介（罗马音番剧也可直匹 TMDB），可手动修正匹配并锁定；全局搜索支持拼音、繁简、错字容错、年份、`SxxExx` 与 TMDB 在线检索。
- **增强功能**：专业的 HDR 色调映射；支持实时查看 HDR 画面亮度统计（最亮 / 最暗点直接标注尼特值）、CIE 1976 色域分布、亮度示波器、亮度伪色图与色域伪色图；按需开启 Anime4K、SDR 转 HDR、NVIDIA RTX 超分 / RTX HDR。
- **字幕支持**：支持 ASS、SSA、SRT、VTT、PGS（SUP）、SUB+IDX 内封与外挂字幕，SMB / WebDAV / NFS / SFTP / FTP 共享上的同名字幕也会自动加载；支持双字幕、样式调节、水平垂直缩放、图形字幕位置保护及 HDR 字幕压暗；可加载本地字体文件夹 `.ttf / .otf / .ttc / .otc` 匹配 ASS 字体，无需安装到系统。
- **片头片尾跳过**：依据媒体服务器标记与章节信息自动识别剧集片头、前情提要、片尾与下集预告，支持一键跳过、自动跳过或播完自动下一集。
- **离线下载**：支持从 SMB、WebDAV、NFS、SFTP、FTP 与 Jellyfin、Emby、Plex 下载原文件、同名外挂字幕及整个文件夹（含蓝光原盘），支持断点续传、限速与并发控制；播已下载影片时自动使用本地文件并保留原条目进度，可选播时暂停下载及看完自动删除。
- **电视直播（IPTV）**：支持远程或本地 M3U / M3U8 直播源与 XMLTV 电子节目单（EPG），提供分组浏览、收藏、最近观看、正在播出与下个节目预告、自定义 User-Agent 与定时刷新。
- **账号与云同步**：支持本机多账户切换与跨设备云同步，可将同步文件存在任意 SMB、WebDAV、SFTP、NFS 或 FTP 服务器文件夹中，在 Windows 与 macOS 多台设备间自动同步观看记录、收藏、媒体服务器与软件设置。
- **AI 接入**：开启后复制提示词发给 Claude Code、Codex、Cursor 等工具，即可让 AI 搜片、播放、切音轨字幕、刮削片库或查记录。
- **独立播放器模式**：不建片库也能直接当作本地独立播放器使用。关联视频或音频文件后双击、拖放即可直接拉起独立播放窗口，不弹出媒体库主界面，还支持同时多开多个播放窗口。
- **开箱即用**：内置 mpv、libplacebo 与 MediaInfo，装好即可播放 4K HDR、双层杜比与蓝光原盘，不用自己折腾配置文件和脚本；首次启动自带引导向导，专业扩展在应用内按需一键下载。

---

## 界面预览

<table>
  <tr>
    <th width="50%">片库首页（深色）</th>
    <th width="50%">外观主题、强调色与分层设置（浅色）</th>
  </tr>
  <tr>
    <td>
      <img src="docs/images/card-home-dark.png" alt="片库首页深色主题" width="100%" />
      <p>统一浏览本地、SMB、WebDAV、NFS、SFTP、FTP 及 Jellyfin / Emby / Plex 片源，自由切换 3 种首页风格，随时按拼音全局搜索。</p>
    </td>
    <td>
      <img src="docs/images/card-settings-light.png" alt="浅色主题与设置页" width="100%" />
      <p>支持浅色、深色、跟随系统及自定义强调色；10 个设置分组支持跨组搜索与按组恢复默认。</p>
    </td>
  </tr>
  <tr>
    <th>窗口化播放与独立控制栏</th>
    <th>详情页、多源刮削与 MediaInfo</th>
  </tr>
  <tr>
    <td>
      <img src="docs/images/card-player-windowed.png" alt="窗口化播放界面" width="100%" />
      <p>窗口化播放时上下栏完全让出画面，不遮挡视频与字幕；支持进度条帧预览、网速显示、章节跳转与截图。</p>
    </td>
    <td>
      <img src="docs/images/card-detail-mediainfo.png" alt="影片详情与 MediaInfo" width="100%" />
      <p>自动获取海报、演职员与剧集简介，点一下即可用内置 MediaInfo 查看完整编码、杜比视界与音轨规格。</p>
    </td>
  </tr>
  <tr>
    <th>画面与 HDR 调校、画质增强</th>
    <th>HDR 实时分析叠层（扩展插件）</th>
  </tr>
  <tr>
    <td>
      <img src="docs/images/card-hdr-enhance.png" alt="HDR 调校与画质增强面板" width="100%" />
      <p>直接切换 4 种 HDR 映射观感、开启实时分屏对比，或调用 Anime4K、SDR 转 HDR、RTX 超分。</p>
    </td>
    <td>
      <img src="docs/images/card-hdr-analysis.png" alt="HDR 实时分析" width="100%" />
      <p>播放时实时叠加亮度卡片（极值点直接标注尼特）、CIE 1976 色域分布图、亮度示波器、亮度伪色图与色域伪色图。</p>
    </td>
  </tr>
  <tr>
    <th>电视直播（M3U + XMLTV EPG）</th>
    <th>离线下载与多协议云同步</th>
  </tr>
  <tr>
    <td>
      <img src="docs/images/card-iptv.png" alt="电视直播界面" width="100%" />
      <p>支持 M3U 直播源与 EPG 节目单，按分组切换频道、收藏常用台，并查看正在播出与下个节目预告。</p>
    </td>
    <td>
      <img src="docs/images/card-downloads-sync.png" alt="离线下载与账户同步" width="100%" />
      <p>远端影片与蓝光目录一键下载到本地离线观看；多设备通过你自己的 SMB / WebDAV / SFTP / NFS / FTP 同步记录与设置。</p>
    </td>
  </tr>
  <tr>
    <th colspan="2">全协议蓝光交互菜单（HDMV / BD-J 扩展）</th>
  </tr>
  <tr>
    <td colspan="2">
      <img src="docs/images/card-bluray-menu.png" alt="蓝光交互菜单预览" width="100%" />
      <p>本地、SMB、WebDAV、NFS、SFTP、FTP 与媒体服务器上的 BDMV / ISO 均支持打开完整蓝光交互菜单，支持键盘方向键与鼠标直接点选正片、章节、音轨、字幕与花絮，也可一键切回「直接播放正片」保留杜比视界增强层。</p>
    </td>
  </tr>
</table>

---

## 视觉与交互

<table>
  <tr>
    <th width="50%">渐进式模糊</th>
    <th width="50%">实时片上毛玻璃</th>
  </tr>
  <tr>
    <td>
      <img src="docs/images/visual-progressive-blur.png" alt="顶栏与弹窗渐进式模糊" width="100%" />
      <p>列表滚过顶栏时，顶部区域会由清晰平滑过渡到模糊，没有生硬的分割线；打开弹窗时，背景从四周向中心逐渐虚化，让视觉重心自然落在弹窗上。</p>
    </td>
    <td>
      <img src="docs/images/visual-island-glass.png" alt="播放器实时毛玻璃" width="100%" />
      <p>全屏播放时的控制条、设置面板和统计卡片都带有实时毛玻璃效果，能直接透出下方流动的视频画面并随面板柔和淡入淡出，在亮画面下也清晰可读，可在设置中一键关闭。</p>
    </td>
  </tr>
  <tr>
    <th>观影票根与票夹（可关闭）</th>
    <th>独立动画与悬浮交互</th>
  </tr>
  <tr>
    <td>
      <img src="docs/images/visual-ticket-wallet.webp" alt="观影票根与票夹展开动效" width="100%" />
      <p>认真看完一部电影或剧集后会自动生成纪念票根，从海报提取配色，印上片名 Logo、观影来源、画质音轨与二维码，支持打分、写一句短评或导出图片。票根按月叠放在「票夹」里，悬停时前后票根会微弹让开，点击弹出完整票根与短评卡片。</p>
    </td>
    <td>
      <img src="docs/images/visual-motion.webp" alt="滑动提示与胶囊动效" width="100%" />
      <p>动画与透明质感独立于系统设置，即使在关闭了系统动效的电脑上也能保持流畅。悬停按钮显示名称与快捷键，移向相邻按钮时提示框会直接平滑滑过去切换，不会反复闪出；侧栏与标签页高亮也会随指针连续滑动。</p>
    </td>
  </tr>
</table>

---

## 扩展插件（持续更新中）

| 扩展 | 分类 | 体积 | 说明 |
| --- | --- | --- | --- |
| 蓝光菜单 | 交互 | ~45 MB | 启用 BDMV / ISO 完整蓝光交互菜单（含 libbluray BD-J 与运行时） |
| 画面增强 | 画质 | ~0.3 MB | 解锁 Anime4K、SDR 转 HDR、HDR 转 SDR 精调以及 NVIDIA RTX / Intel 超分 |
| HDR 分析 | 专业 | ~0.2 MB | 播放时实时查看亮度统计（极值点直接标注尼特）、CIE 1976 色域分布、亮度示波器、亮度伪色图与色域伪色图 |

> 扩展均在 **设置 › 扩展插件** 中按需一键下载；已安装的扩展有新版本时支持后台自动更新（正在播放时会等播完再替换），也可在设置中关闭。

---

## 没什么用的功能（但很帅）

<p align="center">
  <img src="docs/images/card-turntable.webp" alt="黑胶唱片机音乐舞台预览" width="100%" />
</p>

<p align="center">
  <img src="docs/images/card-hdr-splash.webp" alt="HDR 开场格式徽标预览" width="100%" />
</p>

- **黑胶唱片机音乐**：播放音乐时自动切到黑胶唱机界面。唱片匀速旋转、中心贴着专辑封面，播放时唱臂自动落针、暂停时抬起归位，一旁显示歌手、专辑与无损 / Hi-Res 音频规格。
- **HDR 开场格式徽标**：播放 HDR 影片时，右上角会短暂滑出对应的格式徽标（Dolby Vision / HDR10+ / HDR10 / HLG），窗口与全屏切换时也能自然衔接，可在设置中关闭。

---

## AI 接入（默认关闭）

在 **设置 › AI 接入** 打开开关，点击「复制提示词」发给 Claude Code、Codex、Cursor 或任意脚本工具，就能直接让 AI 帮你搜片、播放、切音轨字幕、刮削片库、看直播或查票根统计，不需要额外安装插件或配置 MCP。

接口只在本机运行，默认不暴露任何服务器密码与密钥，支持只读模式；清空记录、重置设置、全库重新刮削这类敏感操作必须在软件主窗口手动确认后才会执行。完整接口说明见 [AI 接入说明](docs/agent-api.md)。

---

## 安装与更新

> 平台支持：提供 **Windows 10 / 11（64 位）** 与 **macOS（Apple Silicon）** 版本。Windows 端依赖系统自带的 WebView2 运行时（Windows 11 默认内置）。

### Windows 安装

从 [Releases](https://github.com/WhiteBr1ck/MyPlayerGO/releases) 下载 `MyPlayerGO-<版本>-windows-x64-setup.exe` 运行，三步即可完成安装（选项、安装、完成），默认安装到当前用户目录，无需管理员权限。安装时可选关联视频与音频文件，首次启动会有引导帮你配好外观、账户与媒体服务器。

### macOS 安装（Apple Silicon）

从 [Releases](https://github.com/WhiteBr1ck/MyPlayerGO/releases) 下载 `MyPlayerGO-<版本>-macos-arm64.dmg`，拖入「应用程序」文件夹即可。

### 在线更新

- Windows 安装版与 macOS 版默认每 3 天自动检查更新（可在 **设置 › 关于** 调整频率或关闭），后台下载时自动校验文件完整性。
- 手动点击「检查更新」会先弹窗展示新版本号与中英双语更新内容，点击「下载并安装」后自动完成下载并重启更新。

---

## 配置说明

所有设置项分布在 10 个分组中实时生效，支持跨组搜索与按组恢复默认。

<details>
<summary><strong>展开查看全部设置项与数据目录</strong></summary>

### 外观

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| 主题 | 浅色 | 支持浅色、深色、跟随系统 |
| 强调色 | 石墨灰 | 支持多套预设或自定义颜色 |
| 首页风格 | 片库 | 可选「欢迎页 / 片库 / 媒体中心」 |
| 界面语言 | 简体中文 | 支持简体中文、English |
| 窗口材质 / 动画效果 | 实色 / 完整 | 独立于系统设置，可单独关闭模糊以节省性能 |

### 常规与下载

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| 关闭窗口时最小化到托盘 | 开启 | 关闭主窗口后保留在系统托盘 |
| 多开独立播放窗口 | 关闭 | 开启后从片库播新文件会新开一个独立窗口 |
| 截图方式 | 剪贴板 | 可选剪贴板、另存为或保存到指定文件夹（可同时复制） |
| 离线下载位置 | `视频\MyPlayerGO` / `~/Movies/MyPlayerGO` | 可自定义路径（支持 `~`）；下载文件归本机所有，不参与账号同步 |
| 同时下载数 / 限速 | `2` / 不限 | 并发 1 - 3；限速可选不限、2 / 5 / 10 / 20 MB/s |
| 播放时暂停下载 / 看完自动删除 | 开启 / 关闭 | 在线播放时避让带宽；看完后可自动清理本地文件 |

### 播放、字幕与 HDR

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| 硬件解码 | `d3d11va` / `videotoolbox` | Windows / macOS 默认启用硬件解码，流畅播放 4K 与双层杜比视界 |
| 记忆播放进度 / 播完动作 | 开启 / 暂停 | 播完可选停在末帧、关闭窗口或循环播放 |
| 全屏时隐藏播放器界面 | `3 秒` | 可选永不隐藏、1 / 2 / 3 / 5 秒后隐藏，或仅在鼠标移到画面顶部、底部边缘时显示 |
| 快进 / 快退步长 | `10 秒` / `10 秒` | 可自定义步长及是否按关键帧跳转 |
| 首选音轨 / 字幕语言 | 原声 / 简中→繁中→英 | 按顺序自动匹配音轨与字幕，自动加载外挂字幕 |
| 字幕样式与 HDR 防刺眼 | 底部 / 开启 | 支持双字幕、ASS 样式覆写、图形字幕保护与 HDR 亮度压暗 |
| 字幕字体目录 | 空 | 添加本地字体文件夹，直接供字幕加载使用 |
| HDR 色调映射 | 标准 | 支持 4 种观感、峰值调节、色域模式与实时分屏对比 |
| 蓝光交互菜单 / 选片交接直放 | 关闭 / 开启 | 需安装「蓝光菜单」扩展；选片后默认切回直放保留增强层 |
| 跳过片头 / 片尾 | 提示 | 识别服务器标记与章节名，可选自动跳过或自动切下集 |
| 进度条帧预览 / 网速显示 | 自动 / 关闭 | 预览默认仅对本地文件开启，不消耗额外网络流量 |

### 媒体库、搜索、账号与 AI

| 配置项 | 默认值 | 说明 |
| --- | --- | --- |
| 缓存大小 / 预取线程 | `512 MB` / `8` | 调节网络串流缓冲大小与并发数 |
| 元数据刮削 | 开启（自动） | 默认按 TMDB → Bangumi → TVmaze → iTunes 匹配，支持自填 TMDB Key 与写入 NFO |
| 全局搜索与排除规则 | 开启 | 支持排除特定目录关键词、关闭在线搜索或搜索历史 |
| 账户与云同步 | 关闭（本地档案） | 开启后支持多账户切换、任意 SMB / WebDAV / SFTP / NFS / FTP 文件夹云同步与可选加密同步登录信息 |
| AI 接入 | 关闭 | 本机接口，默认端口 47800，支持改端口、只读模式与重置令牌 |

### 数据目录

| 路径 / 变量 | 说明 |
| --- | --- |
| `%LOCALAPPDATA%\Programs\MyPlayerGO\` | Windows 安装版默认程序目录 |
| `%APPDATA%\MyPlayerGO\` | Windows 默认数据目录（设置、记录、服务器、刮削缓存、票夹、扩展插件）；可在 **设置 › 关于** 中一键迁移到其他磁盘 |
| `~/Library/Application Support/MyPlayerGO/` | macOS 默认数据目录 |
| `<便携版目录>\data\` | Windows 便携版默认数据目录 |
| `视频\MyPlayerGO\` / `~/Movies/MyPlayerGO/` | Windows / macOS 默认离线下载目录 |
| `MPG_DATA_DIR` | 环境变量，用于指定自定义数据目录 |

</details>

---

## 更新日志

### v0.0.15

**新功能**
- **播放器** 新增「全屏时隐藏播放器界面」设置（永不 / 1 / 2 / 3 / 5 秒 / 仅在顶底边缘显示）
- **字幕** SMB、WebDAV、NFS、SFTP、FTP 上的远端视频自动加载同目录同名字幕，菜单直接显示字幕文件名
- **HDR 分析** 最亮 / 最暗标记旁直接标出亮度尼特值（如 `1001 nits`、`0.05 nits`）；伪色图细分为「亮度伪色图」与「色域伪色图」

**改进与修复**
- **同步与刮削** 重做同步文件夹选择器；罗马音命名的番剧也能直接匹配 TMDB；优化 WebDAV 分片 MP4 跳转与断线续读
- **macOS** 改用 `.dmg` 安装包（内置 TMDB 密钥），优化窗口拖动与冷启动，修复片库卡片与票夹阴影闪烁
- **播放** 修复 WebDAV 蓝光 ISO 直放即停、`[字幕组]` 文件名切集重启 mpv 及末帧暂停影响下一部起播的问题

### v0.0.14

- **多设备同步** 云同步不再限于单独的 WebDAV 地址，可直接存到账户中任意 SMB、WebDAV、SFTP、NFS 或 FTP 服务器的文件夹里；自动隐藏跨系统不可访问的本地文件路径但保留数据
- **进度条** 播放时进度条匀速顺滑移动且更省电，网络片源拖动后不再回弹；macOS 补齐杜比视界 P5 预览图色彩映射

### v0.0.13

- **macOS** 首个 Apple Silicon 原生版本发布，支持 VideoToolbox 硬件解码、XDR 屏原生 HDR / 双层杜比视界输出、蓝光菜单扩展、菜单栏、访达打开方式与应用内更新
- **媒体服务器** Jellyfin、Emby、Plex 支持在详情页选择电影多版本并记忆选择；支持直接打开服务器上的蓝光 ISO 菜单或分段直放正片

### v0.0.12

- **蓝光菜单** 升级自编译 mpv 运行时，SMB、WebDAV、NFS、SFTP、FTP 上的 BDMV 与 ISO 全部支持完整交互菜单（HDMV 与 BD-J），选片交接更稳定；强化凭据与令牌安全

### v0.0.11

- **网络协议** 新增 Plex 账户登录与完整片库浏览、SFTP（密码 / 私钥与主机指纹校验）、FTP / FTPS；NFS 改用内置 NFSv3 客户端，Windows 家庭版免配置可用

<details>
<summary>查看更早版本（v0.0.1 - v0.0.10）</summary>

### v0.0.10
- **更新** 验证新版在线更新流程，功能内容与 `v0.0.9` 一致

### v0.0.9
- **扩展插件** 已安装的扩展有新版本时自动在后台更新（播放期间等播完再替换），可在设置中关闭
- **检查更新** 右侧按钮随状态直接切换，下载时行高不再跳动

### v0.0.8
- **界面与稳定性** 恢复详情页返回毛玻璃，修复侧栏抖动、播放记录片名 Logo 与令牌隔离，以及离线下载、并发 SMB、多账户同步与退出卡住等稳定性问题

### v0.0.7
- **文件夹** 快速加载的文件夹不再闪骨架屏；已访问文件夹切回立即显示并后台静默刷新

### v0.0.6
- **启动与托盘** 限制单实例运行，资源管理器双击交由已运行窗口播放；修复托盘菜单定位偏移

### v0.0.5
- **离线下载** 新增 SMB、WebDAV、Jellyfin、Emby 离线下载、同名字幕、整季/未看剧集下载、断点续传、限速与看完自动删除

### v0.0.4
- **更新** 手动检查更新改为先展示新版本与中英双语说明，确认后再下载安装；版本号统一为 `v0.0.x`

### v0.0.3
- **引导与扩展** 新增首次启动引导向导与云账户直接登录；HDR 分析、画面增强、OLED 暗室预设改为按需独立下载

### v0.0.2
- **更新** 验证从 `v0.0.1` 应用内在线更新至 `v0.0.2`

### v0.0.1
- **核心** 基于 mpv 内核实现 HDR 映射、字幕样式、跳过片头片尾、多协议片库刮削、IPTV 直播、WebDAV 云同步与应用内更新

</details>

---

## 协议与链接

- **开源协议**：[GPL-3.0-or-later](LICENSE)
- **第三方组件**：见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)
- **问题反馈**：[GitHub Issues](https://github.com/WhiteBr1ck/MyPlayerGO/issues)（提交时请附上系统版本、软件版本与复现步骤）
