# 构建与发布

## 目录

| 路径 | 内容 |
|---|---|
| `cmd/myplayergo/` | 程序入口（`main` 包） |
| `internal/` | Go 代码；平台相关的代码用 `_windows.go` 等后缀放在同一个包里 |
| `frontend/` | 界面（React + Vite）；`frontend/dev/` 是只在 Vite 开发服务器上使用的预览页 |
| `build/windows/installer.iss` | Inno Setup 安装包脚本 |
| `build/tools/winres/` | 生成程序图标资源 `cmd/myplayergo/rsrc_windows_amd64.syso`（构建时生成，不进 git） |
| `build/tools/extpack/` | 打包扩展插件的 zip 和清单 |
| `build/tools/vsvfx/` | NVIDIA AI 插帧的滤镜和 worker（C++，用 llvm-mingw 编译） |
| `build/mpv/` | 自己编译的 mpv：补丁、准备脚本、当前版本 `runtime.json` |
| `scripts/` | 构建脚本（本文件所在目录） |

所有脚本都可以从任意目录运行，它们会切换到仓库根目录。Go 工具链优先使用仓库里的 `.tools\go\bin`，否则用 PATH 里的 `go`（`CGO_ENABLED=0`）。

## 便携版

```powershell
./scripts/build-portable.ps1
```

依次构建前端、运行 Go 测试、生成图标资源，然后编译 `dist\MyPlayerGO-Portable\MyPlayerGO.exe`，并复制仓库 `runtime\mediainfo` 里的 MediaInfo（如果有）。mpv 不在 git 里，需要事先放在 `dist\MyPlayerGO-Portable\runtime\mpv`。

开发时也可以直接构建（得到的是“开发版本”）：

```powershell
cd frontend; npm run build; cd ..
go run ./build/tools/winres
go build -ldflags -H=windowsgui -o dist\MyPlayerGO-Portable\MyPlayerGO.exe ./cmd/myplayergo
```

前端预览页：`cd frontend; npx vite`，然后打开 `http://localhost:5173/dev/MusicStage.preview.html` 等页面（使用模拟数据）。`vite build` 只构建 `index.html`。

# 发布新版本

MyPlayerGO 通过 GitHub Releases 分发和自动更新。v0.0.17 是第一个公开版本（之前的 Release 已删除）。每个版本上传两个文件，都是安装包，同时也是自动更新下载的文件：

- `MyPlayerGO-<版本>-windows-x64-setup.exe`：Windows
- `MyPlayerGO-<版本>-macos-arm64.dmg`：macOS（不再上传 .zip）

校验值不用另外上传：GitHub 会为每个附件生成 SHA-256（API 里的 `digest`），客户端读的就是它。附件没有 `digest` 时，客户端才会去找 `<安装包名>.sha256` 或 `SHA256SUMS.txt`。

已安装的 MyPlayerGO 会自动检查 `https://api.github.com/repos/WhiteBr1ck/MyPlayerGO/releases/latest`（设置 › 关于 › 自动检查更新，默认打开）：按「检查频率」每天、每 3 天（默认）或每周一次。上次检查的时间记在 `%LOCALAPPDATA%\MyPlayerGO\updates\last-check.json`，重启后不会重新计时；从没检查过时在启动约 20 秒后检查，检查失败一小时后重试。关闭自动检查时也不会自动下载。自动检查发现新版本后会在后台下载（「自动下载更新」，支持断点续传），校验 SHA-256，然后显示「重启并更新」。「检查更新」按钮始终可用，但只提示：发现新版本时弹出版本号和更新内容，用户点「下载并安装」才下载，下载校验完成后直接重启安装。安装时应用退出，显示一个进度条，安装包静默安装到原目录（无需管理员权限），然后自动启动新版本。用户不点击的话，退出应用时也会静默安装，下次打开就是新版本。

## 版本号

版本号只写在仓库根目录的 `VERSION` 文件里，格式为 `x.y.z`（预发布版本可写 `x.y.z-beta.1`）。对外一律写成 `v0.0.1` 这种形式：Release 标题、标签、更新说明和应用里显示的版本都带 `v`；只有 `VERSION` 文件和安装包文件名不带。构建时通过 `-ldflags -X .../internal/buildinfo.Version` 写入程序，安装包的文件名和版本信息也从这里读取。不带版本号直接 `go build` 得到的是开发版本（显示为“开发版本”），不会自动检查更新。

## 构建

需要 Inno Setup 7（`.tools\InnoSetup\ISCC.exe`，或安装到默认位置），以及仓库 `runtime\mediainfo` 里的 MediaInfo（不在 git 里）。mpv 用 `dist\MyPlayerGO-Portable\runtime\mpv` 里的；本机没有时，脚本按 `build\mpv\runtime.json` 从 `mpv-runtime` Release 下载并校验（缓存在 `dist\mpv-runtime`），见下面的「mpv」。扩展（蓝光菜单、画面增强、HDR 分析 暗室预设）都不打进安装包，见下面的「扩展插件」。

```powershell
# 1. 修改版本号
Set-Content -NoNewline VERSION 0.2.0

# 2. 构建（前端、Go 测试、程序、安装包）
./scripts/build-installer.ps1
```

生成 `dist\MyPlayerGO-0.2.0-windows-x64-setup.exe`，并打印它的 SHA-256（发布后可以和 GitHub 上显示的对照）。

`secrets\tmdb.key` 存在时会内置 TMDB Key（不会打印，也不会进入 git）。

## 发布

先提交并推送版本号修改，然后：

```powershell
$v = (Get-Content -Raw VERSION).Trim()
gh release create "v$v" --repo WhiteBr1ck/MyPlayerGO --target main --title "v$v" --notes-file notes.md "dist/MyPlayerGO-$v-windows-x64-setup.exe"
```

- 标签必须是 `v` 加上 `VERSION` 里的版本号，附件名里的版本号必须与标签一致，否则客户端不会把它当作这个版本的安装包。
- `notes.md` 是更新说明（Markdown），会显示在应用的「更新内容」里。写法见下面的「更新说明」。
- 不要勾选 pre-release：`releases/latest` 只返回正式版本。草稿版本也不会被检查到。
- 已发布版本的附件不要替换。需要修正就发布一个新的版本号。

### 更新说明

简洁、中英双语。不写开头的概括句（除非特别要求），直接按「新功能 / 改进 / 修复」（英文 Features / Improvements / Bug Fixes）分组，每条以加粗的模块名开头，一句话说清楚。两种语言各写一份，用注释标记，应用只显示界面语言那一份（GitHub 上两份都显示，注释不可见）：

```markdown
<!-- lang:zh -->
## 新功能
- **引导** 首次启动时一步步设置外观、账户和媒体服务器

## 修复
- **账户** 关闭账户窗口时不再闪出云同步窗口

---

<!-- lang:en -->
## Features
- **onboarding** A short guide sets up appearance, accounts and media servers on first launch

## Bug Fixes
- **accounts** Closing the account sheet no longer flashes the cloud sync sheet
```

## mpv

安装包里的 mpv 是自己编译的（mpv-winbuild-cmake 加上 `build\mpv` 里的补丁，蓝光菜单在所有网络共享上都能用靠它，见 `build\mpv\README.md`）。平时发版不重新编译 mpv，只在改了补丁、或要跟进上游 mpv / FFmpeg 时才编。

- 当前用的版本记在 `build\mpv\runtime.json`（下载地址、压缩包和 mpv.exe 的 SHA-256），文件放在固定的预发布 Release `mpv-runtime` 里（标成 pre-release，自动更新不会把它当成新版本）。
- `build-installer.ps1` 会检查 mpv.exe 里有补丁标记（没有就停止）；本机的 mpv.exe 和 `runtime.json` 记的不一样时给出警告。

换一个新编的 mpv：

1. GitHub Actions 里手动运行「Build mpv」（`.github/workflows/mpv.yml`，不到 2 小时），下载产物 `mpv-x86_64`。
2. 实测：蓝光菜单（选正片、换音轨、跳章节、回菜单）、杜比视界、普通播放。
3. 把 `mpv.exe`、`mpv.com`、`mpv\fonts.conf` 打成 `mpv-<版本>-x86_64.zip`（版本取 `mpv.com --version` 第一行），上传：`gh release upload mpv-runtime mpv-<版本>-x86_64.zip`。旧的压缩包留着（旧版本的发版还能复现）。
4. 更新 `build\mpv\runtime.json` 里的 version、url、sha256、exeSha256，提交；把新 mpv 放进 `dist\MyPlayerGO-Portable\runtime\mpv`。

## 扩展插件

应用没有内置扩展：扩展不随安装包和便携版分发，用户在 设置 › 扩展插件 里点「下载」时才下载（画面增强和 HDR 分析也可以在播放器对应的面板里直接下载），装到数据目录的 `extensions\<名称>`（例如 `%APPDATA%\MyPlayerGO\extensions\bdj`），不写程序目录。

| 扩展 | id | zip | 内容 | 目录 | 分类 |
| --- | --- | --- | --- | --- | --- |
| 蓝光菜单 | `ext-bdj-menu` | `bdj-menu-<版本>.zip` | libbluray 的 jar 和 Temurin 17 JRE（约 45 MB） | `bdj` | 交互 |
| 画面增强 | `ext-enhance` | `enhance-<版本>.zip` | Anime4K 着色器和 LICENSE.txt；装上后 Anime4K、SDR 转 HDR、HDR 转 SDR 调整、RTX 才可用 | `anime4k` | 画质 |
| 字幕翻译 | `ext-subtitle-translate` | `subtitle-translate-<版本>.zip` | `translate.json`：微软翻译的地址和给 AI 模型的提示词（微软改地址时只更新扩展就行） | `subtitle-translate` | 交互 |
| 网盘 | `ext-cloud-drives` | `cloud-drives-<版本>.zip`（每个平台一个） | 官方的 OpenList 程序，未改动，附许可证和源码地址（AGPL-3.0） | `cloud-drives` | 交互 |
| NVIDIA AI 插帧 | `ext-nvidia-interp` | `nvidia-interp-<版本>.zip` | VapourSynth、它需要的 Python，和我们的滤镜 `vsvfx.dll`、`vfg-worker.exe`（`build/tools/vsvfx`，MIT）。NVIDIA 的组件不在里面 | `nvidia-interp` | 画质 |
| HDR 分析 | `ext-hdr-falsecolor` | `hdr-analysis-<版本>.zip` | 由 `internal/shaders` 生成的 `hdr-analysis.glsl`、ABI 标记 `hdr-analysis.json` 和 LICENSE.txt | `hdr-analysis` | 专业 |

扩展的版本号是两位：`1.0`、`1.1`、`2.0`，从 `1.0` 开始，界面上显示为 `v1.0`。用旧的三位编号装过的扩展算作 `1.0`。

HDR 分析的着色器和应用代码互相依赖：`internal/shaders/hdr_analysis.go` 里的 `HDRAnalysisABI` 是两边约定的版本号，打包时写进 `hdr-analysis.json` 和清单的 `abi` 字段。应用只加载 ABI 和自己一致的着色器；不一致时显示「需要更新」，并且只接受清单里 ABI 一致的版本。改了着色器的参数或应用依赖的行为就把 `HDRAnalysisABI` 加一，重新打包 HDR 分析（`-Only ext-hdr-falsecolor`，配合 `-SetVersion` 换版本号），和新版应用一起发布。

所有扩展放在同一个仓库里**一个固定的 Release**：标签 `extensions`，勾选 pre-release。这样它不会成为 `releases/latest`，自动更新只看应用自己的版本（客户端也会忽略标签不是版本号的 Release 和 pre-release）。这个 Release 的附件：

- `extensions.json`：清单（`id`、`version`、`category`、`size`、`sha256`、`url`、可选的 `minApp` 和 `abi`），`url` 是相对清单的文件名
- 每个扩展一个 zip（见上表）
- `anime4k-4.0.1.zip` 和清单里的 `ext-anime4k` 条目留给 0.0.2 及更早的版本（它们按这个 id 下载 Anime4K），extpack 不再生成但会保留清单里的这个条目

客户端读取 `https://github.com/WhiteBr1ck/MyPlayerGO/releases/download/extensions/extensions.json`，下载 zip，按清单校验大小和 SHA-256，解压后写入版本标记（`.myplayergo-extension.json`），清单里的版本更新时显示「更新」。仓库为私有或这个 Release 还不存在时，下载按钮会提示“扩展暂未发布”（画面增强这时改从 Anime4K 的官方 Release 下载着色器）。旧版本装在程序目录 `runtime\bdj` 里的蓝光菜单算作已安装，从清单安装后会被移除。

### 构建扩展

```powershell
./scripts/build-extensions.ps1
```

生成 `dist\extensions\extensions.json` 和各个 zip。蓝光菜单默认取自 `dist\MyPlayerGO-Portable\data\extensions\bdj`，没有时取旧的 `runtime\bdj`（也可以 `-BdjSource <文件夹>`，文件夹里要有 `libbluray-j2se-*.jar` 和 `jre\`）；画面增强的 Anime4K 着色器取自便携版已下载的副本，没有时从官方 Release 下载并校验；HDR 分析的着色器由 extpack 当场生成。在便携版里卸载蓝光菜单会删掉这些文件，所以先构建一次，把 zip 留好。

- `-Only ext-bdj-menu`：只重新打包某个扩展，其他条目保留清单里原来的内容
- `-SetVersion ext-bdj-menu=1.1`：以新版本号发布（换了 JRE 或 jar 时），不需要发布新版应用
- `-MinApp 0.0.4`：需要更新版本的应用才能使用时填写

### NVIDIA AI 插帧

```powershell
./scripts/build-nvidia-interp.ps1 -ClangXX <llvm-mingw>\bin\x86_64-w64-mingw32-clang++.exe
./scripts/build-extensions.ps1 -Only ext-nvidia-interp
```

第一个脚本编译滤镜和 worker，下载 Python、VapourSynth 和 C++ 运行库（SHA-256 写在脚本里），只留用得到的文件，放进 `dist\nvidia-interp` 并打印文件清单；许可证在 `licenses\` 和 `NOTICE.txt`。

NVIDIA 的组件不能随扩展分发：用户在扩展的设置里同意 NVIDIA 的协议后，应用从 `pypi.nvidia.com` 的 `nvidia_vfx` 包里只取插帧要用的四个 DLL 和包里的全部许可证（约 179 MB，整包是 416 MB），放进数据目录的 `extensions\nvidia-vfx`，校验每个 DLL 的 SHA-256 和 NVIDIA 签名。版本和校验值在 `internal/mpv/nvidia_vfg.go`。只有 `vfg-worker.exe` 加载它们，mpv 不加载。NVIDIA 的协议不允许公开性能测试结果，代码、说明和提交信息里都不要写。

### 网盘

```powershell
./scripts/build-cloud-drives.ps1
./scripts/build-extensions.ps1 -Only ext-cloud-drives
```

应用只在用到网盘时启动 OpenList（`internal/drives`），只监听本机，随应用结束。用户拿到的是我们测过的版本，不会自己追上游最新版。

升级 OpenList：
1. 改 `build-cloud-drives.ps1` 里的版本号和三个 SHA-256（GitHub Release 页面上有）。
2. 跑 `go test ./internal/drives`，再用真实账号登录一次网盘，播放一个文件。
3. 以新的扩展版本号发布，不需要发布新版应用。

网盘自己的登录页改了，要改 `internal/drives` 里的 `Kinds`，或 `internal/service/drives.go` 里找二维码的脚本，这要发布新版应用。

### 发布扩展

第一次（创建 Release，pre-release，不会成为 latest）：

```powershell
gh release create extensions --repo WhiteBr1ck/MyPlayerGO --target main --prerelease --title "MyPlayerGO 扩展" --notes "" dist/extensions/extensions.json dist/extensions/bdj-menu-1.0.zip dist/extensions/enhance-1.0.zip dist/extensions/hdr-analysis-1.0.zip
```

之后更新某个扩展：先上传新的 zip（文件名带新版本号），最后覆盖清单：

```powershell
gh release upload extensions --repo WhiteBr1ck/MyPlayerGO dist/extensions/bdj-menu-1.1.zip
gh release upload extensions --repo WhiteBr1ck/MyPlayerGO --clobber dist/extensions/extensions.json
```

- 顺序很重要：清单最后上传，客户端看到新清单时 zip 已经在了。
- 旧版本的 zip 可以过几天再删（`gh release delete-asset extensions bdj-menu-1.0.zip --repo WhiteBr1ck/MyPlayerGO`）。
- 不要把这个 Release 改成正式版或设为 latest。
- 这个 Release 和 `mpv-runtime` 的说明留空：用户用不到它们，只放文件。

### 测试扩展下载

用本地服务器提供 `dist\extensions`，并用 `MPG_EXTENSIONS_FEED` 指向它的清单（再配合下面的 `MPG_DATA_DIR`、`MPG_APP_NAME`，不要动日常使用的数据）：

```powershell
python -m http.server 8765 --bind 127.0.0.1 --directory dist\extensions
$env:MPG_EXTENSIONS_FEED = 'http://127.0.0.1:8765/extensions.json'
```

## 仓库仍为私有时

私有仓库对未登录的请求返回 404，客户端会显示“已是最新版本”，不会报错，也不会下载。仓库公开后自动更新立即生效，客户端不需要任何改动。

## 第一次发布

第一个安装版需要用户手动下载安装一次（之前的便携版没有更新功能）。安装后可以在 设置 › 关于 › 从便携版导入 选择旧的便携版文件夹，把设置、记录和缓存搬过来。

## 测试更新流程

不要在自己正在使用的安装上测试。可以把安装包装到单独的文件夹，并用环境变量把它和日常使用的数据隔开：

| 变量 | 作用 |
|---|---|
| `MPG_UPDATE_FEED` | 替换检查更新的地址（返回与 GitHub `releases/latest` 相同格式的 JSON） |
| `MPG_DATA_DIR` | 使用这个数据目录 |
| `MPG_APP_NAME` | 使用独立的 WebView2 配置、窗口位置和更新缓存 |
| `MPG_EXTENSIONS_FEED` | 替换扩展清单 `extensions.json` 的地址 |

```powershell
dist\MyPlayerGO-0.0.1-windows-x64-setup.exe /VERYSILENT /NOICONS /TASKS="" /DIR="D:\test\MyPlayerGO"
```

构建一个更高版本的安装包（`build-installer.ps1 -Version 0.0.2`），用一个本地 HTTP 服务返回 GitHub 格式的 JSON 并提供下载，再用上面的环境变量启动测试副本。卸载：`D:\test\MyPlayerGO\unins000.exe /VERYSILENT`（静默卸载不会删除数据）。

## 相关文件

- `build/windows/installer.iss`：Inno Setup 脚本（按用户安装到 `%LOCALAPPDATA%\Programs\MyPlayerGO`，可选关联视频和音频文件，卸载时询问是否删除数据）。`AppId` 不能修改。
- `scripts/build-installer.ps1`、`scripts/build-portable.ps1`：构建脚本
- `internal/update`：检查、下载、校验和更新辅助进程
- `internal/service/appupdate.go`：更新状态和自动检查
- `scripts/build-extensions.ps1`、`build/tools/extpack`：构建扩展 zip 和清单
- `internal/extcat`：扩展清单的格式和地址；`internal/service/extensions.go`：下载、校验、安装、卸载和更新
- `internal/store/datadir.go`：数据目录（安装版在 `%APPDATA%\MyPlayerGO`，可更改位置）
