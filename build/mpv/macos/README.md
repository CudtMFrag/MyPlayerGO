# Building macOS `libmpv` for MyPlayerGO

`build-libmpv.sh` builds pinned `libbluray` 1.5.1 from source and a patched `libmpv.2.dylib` (and `mpv` CLI helper) linked against it for macOS arm64 with:

- `libbluray` 1.5.1 built from VideoLAN source (matching `libbluray-j2se-1.5.1.jar` and `libbluray-awt-j2se-1.5.1.jar`)
- `vo=gpu-next` + `gpu-api=vulkan` + `gpu-context=macvk` (MoltenVK, HDR/EDR, compute shaders, VideoToolbox zero-copy hwdec)
- `build/mpv/patches/0001-stream_bluray-open-discs-served-over-HTTP.patch`: HTTP Blu-ray disc support
- `build/mpv/macos/patches/0002-mac-vulkan-wid-embedding.patch`: vendored upstream PR [mpv-player/mpv#19011](https://github.com/mpv-player/mpv/pull/19011) adding `--wid=<NSView*>` embedding to `macvk`
- `build/mpv/macos/patches/0003-mac-displaylink-fallback.patch`: fallback to `CVDisplayLinkCreateWithCGDisplay` when `CVDisplayLinkCreateWithActiveCGDisplays` fails and guard `swapBuffer()` when no DisplayLink is available

## Prerequisites

Install Xcode (or Command Line Tools with Swift) and Homebrew dependencies:

```sh
brew install \
  ffmpeg libplacebo molten-vk vulkan-loader vulkan-headers \
  libass luajit libudfread freetype fontconfig uchardet little-cms2 \
  meson ninja pkgconf
```

To also compile the BD-J 1.5.1 JARs (`dist/libmpv-macos/share/java/libbluray-*j2se-1.5.1.jar`), have Apache Ant and a JDK 17 on `PATH` and pass `BDJ_JAR_OPT=enabled`.

## Build

```sh
./build/mpv/macos/build-libmpv.sh
```

Output is installed to `dist/libmpv-macos/` (`lib/libbluray.4.dylib`, `lib/libmpv.2.dylib`, `bin/mpv`, `include/`).
The script verifies that `libbluray` is version `1.5.1`, that `libmpv` links it rather than Homebrew's `libbluray`, and that `"Opening Blu-ray folder over HTTP."` is present in the built library.

Environment overrides:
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
