# Building macOS `libmpv` for MyPlayerGO

`build-libmpv.sh` builds pinned FFmpeg 9.1 (with Vulkan + `libplacebo` enabled), pinned `libbluray` 1.5.1 from source, and a patched `libmpv.2.dylib` (plus `mpv` CLI helper) linked against both for macOS arm64 with:

- FFmpeg 9.1 built from source with `--enable-vulkan --enable-libplacebo` (plus VideoToolbox, AudioToolbox, dav1d, opus, vpx, svt-av1, x264, x265, mp3lame, vmaf, openssl, NEON — matching Homebrew's FFmpeg 9.1 config so a single FFmpeg copy serves both `libmpv` and `mpv`, enabling `vf=lavfi=[libplacebo=...]` for Dolby Vision Profile 5 scrub thumbnails via MoltenVK)
- `libbluray` 1.5.1 built from VideoLAN source (matching `libbluray-j2se-1.5.1.jar` and `libbluray-awt-j2se-1.5.1.jar`)
- `vo=gpu-next` + `gpu-api=vulkan` + `gpu-context=macvk` (MoltenVK, HDR/EDR, compute shaders, VideoToolbox zero-copy hwdec)
- `build/mpv/patches/0001-stream_bluray-open-discs-served-over-HTTP.patch`: HTTP Blu-ray disc support
- `build/mpv/macos/patches/0002-mac-vulkan-wid-embedding.patch`: vendored upstream PR [mpv-player/mpv#19011](https://github.com/mpv-player/mpv/pull/19011) adding `--wid=<NSView*>` embedding to `macvk`
- `build/mpv/macos/patches/0003-mac-displaylink-fallback.patch`: fallback to `CVDisplayLinkCreateWithCGDisplay` when `CVDisplayLinkCreateWithActiveCGDisplays` fails and guard `swapBuffer()` when no DisplayLink is available

## Prerequisites

Install Xcode (or Command Line Tools with Swift) and Homebrew dependencies:

```sh
brew install \
  dav1d lame libvmaf libvpx openssl@4 opus svt-av1 x264 x265 xz \
  libplacebo shaderc molten-vk vulkan-loader vulkan-headers \
  libass luajit libudfread freetype fontconfig uchardet little-cms2 \
  meson ninja pkgconf
```

To also compile the BD-J 1.5.1 JARs (`dist/libmpv-macos/share/java/libbluray-*j2se-1.5.1.jar`), have Apache Ant and a JDK 17 on `PATH` and pass `BDJ_JAR_OPT=enabled`.

## Build

```sh
./build/mpv/macos/build-libmpv.sh
```

Output is installed to `dist/libmpv-macos/` (`lib/libav*.dylib`, `lib/libsw*.dylib`, `lib/libbluray.4.dylib`, `lib/libmpv.2.dylib`, `bin/mpv`, `include/`).
The script verifies that FFmpeg 9.1 (`libavfilter` linked with `libplacebo`) and `libbluray` `1.5.1` are built into `OUT_DIR`, that both `libmpv` and `mpv` link them rather than Homebrew's copies, that `mpv --no-config --vf=help` lists `libplacebo`, and that `"Opening Blu-ray folder over HTTP."` is present in the built binaries.

Environment overrides:
- `FFMPEG_VERSION` / `FFMPEG_TARBALL_URL` / `FFMPEG_TARBALL_SHA256`: FFmpeg release tarball settings (default `9.1`)
- `MPV_COMMIT`: upstream mpv commit SHA (defaults to the pinned tested commit)
- `LIBBLURAY_TAG` / `LIBBLURAY_COMMIT`: libbluray release tag and commit (default `1.5.1`)
- `BDJ_JAR_OPT`: `auto` (default), `enabled`, or `disabled`
- `OUT_DIR`: install prefix (default `dist/libmpv-macos`)
- `BUILD_DIR`: scratch build directory (default `$TMPDIR/myplayergo-libmpv-macos`)
- `MACOSX_DEPLOYMENT_TARGET`: minimum macOS target (default `14.0`)

## Packaging the macOS BD-J extension (`ext-bdj-menu`)

Place `libbluray-j2se-1.5.1.jar`, `libbluray-awt-j2se-1.5.1.jar`, and a Temurin 17 macOS aarch64 JRE (`Contents/Home` copied to `jre/`) into a staging directory, then run:

```sh
go run ./build/tools/extpack -out dist/extensions -only ext-bdj-menu -platform darwin-arm64 -bdj <staging-dir>
```
