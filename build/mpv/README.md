# MyPlayerGO 的 mpv

MyPlayerGO 自带的 mpv 由 [mpv-winbuild-cmake](https://github.com/shinchiro/mpv-winbuild-cmake) 编译，在上游 mpv 的基础上只多了 `patches/` 里的补丁：

- `0001-stream_bluray-open-discs-served-over-HTTP.patch`：`--bluray-device` 可以是 `http(s)://` 地址。libbluray 通过回调读取光盘（文件夹用 `bd_open_files`，镜像用 `bd_open_stream`），所以 MyPlayerGO 的网关能把任何来源（SMB、WebDAV、NFS、SFTP、FTP）上的原盘交给 mpv，菜单（HDMV 和 BD-J）照常可用。补丁只新增 `stream/bluray_http.c`，在 `stream/stream_bluray.c` 里改三处，升级 mpv 时一般能直接套上。

`prepare.py` 把补丁加进 mpv-winbuild-cmake 的 mpv 配方，并把 libbluray 固定在 1.5.1（和「蓝光菜单」扩展里的 BD-J jar 版本一致，两者必须匹配）。

## 编译

GitHub Actions：在仓库的 Actions 页面手动运行「Build mpv」，产物是 `mpv-x86_64` 压缩包。

本机（Docker）：

```bash
docker run -it -v mpvbuild:/build -v $PWD/build/mpv:/mpv archlinux:base-devel bash
# 容器里：按 .github/workflows/mpv.yml 的步骤安装依赖、克隆 mpv-winbuild-cmake、
# 运行 python3 /mpv/prepare.py <目录>，然后 ninja gcc && ninja mpv
```

产物在 `build64/mpv-package/`，把 `mpv.exe`、`mpv.com` 和 `doc/` 放进 `dist\MyPlayerGO-Portable\runtime\mpv` 后再打包安装包。

MyPlayerGO 靠 mpv.exe 里补丁独有的一句日志识别它（`internal/mpv/httpdisc.go`）：用的不是这个 mpv 时，SMB 原盘仍走 Windows 的 SMB 客户端打开菜单，其他协议直接播放正片。
