# Building macOS `libmpv` for MyPlayerGO

`build-libmpv.sh` builds a patched `libmpv.2.dylib` (and `mpv` CLI helper) for macOS arm64 with:

- `vo=gpu-next` + `gpu-api=vulkan` + `gpu-context=macvk` (MoltenVK, HDR/EDR, compute shaders, VideoToolbox zero-copy hwdec)
- `build/mpv/patches/0001-stream_bluray-open-discs-served-over-HTTP.patch`: HTTP Blu-ray disc support
- `build/mpv/macos/patches/0002-mac-vulkan-wid-embedding.patch`: vendored upstream PR [mpv-player/mpv#19011](https://github.com/mpv-player/mpv/pull/19011) adding `--wid=<NSView*>` embedding to `macvk`
- `build/mpv/macos/patches/0003-mac-displaylink-fallback.patch`: fallback to `CVDisplayLinkCreateWithCGDisplay` when `CVDisplayLinkCreateWithActiveCGDisplays` fails (observed returning `-6661` on macOS 27.2) and guard `swapBuffer()` when no DisplayLink is available

## Prerequisites

Install Xcode (or Command Line Tools with Swift) and Homebrew dependencies:

```sh
brew install \
  ffmpeg libplacebo molten-vk vulkan-loader vulkan-headers \
  libass luajit libbluray uchardet little-cms2 \
  meson ninja pkgconf
```

## Build

```sh
./build/mpv/macos/build-libmpv.sh
```

Output is installed to `dist/libmpv-macos/` (`lib/libmpv.2.dylib`, `bin/mpv`, `include/mpv/`).
The script checks that `"Opening Blu-ray folder over HTTP."` is present in the built library.

Environment overrides:
- `MPV_COMMIT`: upstream mpv commit SHA (defaults to the pinned tested commit)
- `OUT_DIR`: install prefix (default `dist/libmpv-macos`)
- `BUILD_DIR`: scratch build directory (default `$TMPDIR/myplayergo-libmpv-macos`)
- `MACOSX_DEPLOYMENT_TARGET`: minimum macOS target (default `14.0`)
