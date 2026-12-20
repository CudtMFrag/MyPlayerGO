#!/usr/bin/env bash
# Build pinned FFmpeg (with Vulkan + libplacebo), libbluray 1.5.1, and patched
# libmpv (+ mpv CLI helper) for macOS arm64 with Vulkan/MoltenVK (gpu-next +
# macvk --wid embedding) and HTTP Blu-ray support.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"

BREW_PREFIX="${BREW_PREFIX:-$(command -v brew >/dev/null 2>&1 && brew --prefix || echo /opt/homebrew)}"
export PATH="$BREW_PREFIX/bin:$BREW_PREFIX/sbin:$PATH"

MPV_REPO="${MPV_REPO:-https://github.com/mpv-player/mpv.git}"
MPV_COMMIT="${MPV_COMMIT:-ec87451370bfe19ad36976bc27658cce1648828d}"
FFMPEG_VERSION="${FFMPEG_VERSION:-9.1}"
FFMPEG_TARBALL_URL="${FFMPEG_TARBALL_URL:-https://ffmpeg.org/releases/ffmpeg-${FFMPEG_VERSION}.tar.xz}"
FFMPEG_TARBALL_SHA256="${FFMPEG_TARBALL_SHA256:-1a4d394ae63d190a526cd052eb4415c156b5c5e2df37efab41a7de0b8fde2433}"
LIBBLURAY_REPO="${LIBBLURAY_REPO:-https://code.videolan.org/videolan/libbluray.git}"
LIBBLURAY_TAG="${LIBBLURAY_TAG:-1.5.1}"
LIBBLURAY_COMMIT="${LIBBLURAY_COMMIT:-a24f4fad4d62893de647abc8671397747b2359dd}"
BUILD_DIR="${BUILD_DIR:-${TMPDIR:-/tmp}/myplayergo-libmpv-macos}"
OUT_DIR="${OUT_DIR:-$REPO_ROOT/dist/libmpv-macos}"

PATCH_HTTP_BLURAY="$REPO_ROOT/build/mpv/patches/0001-stream_bluray-open-discs-served-over-HTTP.patch"
PATCH_MACVK_WID="$SCRIPT_DIR/patches/0002-mac-vulkan-wid-embedding.patch"
PATCH_DISPLAYLINK="$SCRIPT_DIR/patches/0003-mac-displaylink-fallback.patch"
PATCH_FFMPEG_VK="$SCRIPT_DIR/patches/ffmpeg-0001-vulkan-portability-subset.patch"

for tool in git curl tar shasum patch make meson ninja pkgconf clang swiftc; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "error: required tool '$tool' not found in PATH ($PATH)" >&2
    exit 1
  fi
done

for patch in "$PATCH_HTTP_BLURAY" "$PATCH_MACVK_WID" "$PATCH_DISPLAYLINK" "$PATCH_FFMPEG_VK"; do
  if [ ! -f "$patch" ]; then
    echo "error: missing patch file: $patch" >&2
    exit 1
  fi
done

SRC_DIR="$BUILD_DIR/mpv"
MESON_DIR="$BUILD_DIR/build"
FFMPEG_TARBALL="$BUILD_DIR/ffmpeg-${FFMPEG_VERSION}.tar.xz"
FFMPEG_SRC_DIR="$BUILD_DIR/ffmpeg-${FFMPEG_VERSION}"
FFMPEG_BUILD_DIR="$BUILD_DIR/build-ffmpeg"
BLURAY_SRC_DIR="$BUILD_DIR/libbluray"
BLURAY_MESON_DIR="$BUILD_DIR/build-libbluray"

mkdir -p "$BUILD_DIR"

if [ ! -f "$FFMPEG_TARBALL" ]; then
  echo "==> Downloading FFmpeg $FFMPEG_VERSION..."
  curl -fsSL "$FFMPEG_TARBALL_URL" -o "$FFMPEG_TARBALL.tmp"
  mv "$FFMPEG_TARBALL.tmp" "$FFMPEG_TARBALL"
fi
if [ -n "$FFMPEG_TARBALL_SHA256" ]; then
  GOT_SHA="$(shasum -a 256 "$FFMPEG_TARBALL" | awk '{print $1}')"
  if [ "$GOT_SHA" != "$FFMPEG_TARBALL_SHA256" ]; then
    echo "error: SHA-256 mismatch for $FFMPEG_TARBALL (expected $FFMPEG_TARBALL_SHA256, got $GOT_SHA)" >&2
    exit 1
  fi
fi
echo "==> Extracting FFmpeg $FFMPEG_VERSION..."
rm -rf "$FFMPEG_SRC_DIR"
tar -xf "$FFMPEG_TARBALL" -C "$BUILD_DIR"
patch -p1 -d "$FFMPEG_SRC_DIR" < "$PATCH_FFMPEG_VK"

if [ ! -d "$BLURAY_SRC_DIR/.git" ]; then
  echo "==> Cloning libbluray $LIBBLURAY_TAG..."
  git clone --filter=blob:none "$LIBBLURAY_REPO" "$BLURAY_SRC_DIR"
fi

echo "==> Checking out libbluray $LIBBLURAY_TAG ($LIBBLURAY_COMMIT)..."
git -C "$BLURAY_SRC_DIR" fetch --tags origin "$LIBBLURAY_TAG" 2>/dev/null || git -C "$BLURAY_SRC_DIR" fetch --tags origin
git -C "$BLURAY_SRC_DIR" reset --hard "$LIBBLURAY_COMMIT"
git -C "$BLURAY_SRC_DIR" clean -fdx

if [ ! -d "$SRC_DIR/.git" ]; then
  echo "==> Cloning mpv..."
  git clone --filter=blob:none "$MPV_REPO" "$SRC_DIR"
fi

echo "==> Checking out mpv commit $MPV_COMMIT..."
git -C "$SRC_DIR" fetch --tags origin "$MPV_COMMIT" 2>/dev/null || git -C "$SRC_DIR" fetch origin
git -C "$SRC_DIR" reset --hard "$MPV_COMMIT"
git -C "$SRC_DIR" clean -fdx

echo "==> Applying patches..."
git -C "$SRC_DIR" apply --check "$PATCH_HTTP_BLURAY"
git -C "$SRC_DIR" apply "$PATCH_HTTP_BLURAY"
git -C "$SRC_DIR" apply --check "$PATCH_MACVK_WID"
git -C "$SRC_DIR" apply "$PATCH_MACVK_WID"
git -C "$SRC_DIR" apply --check "$PATCH_DISPLAYLINK"
git -C "$SRC_DIR" apply "$PATCH_DISPLAYLINK"

rm -rf "$FFMPEG_BUILD_DIR" "$BLURAY_MESON_DIR" "$MESON_DIR" "$OUT_DIR"

export PKG_CONFIG_PATH="$OUT_DIR/lib/pkgconfig:$BREW_PREFIX/opt/openssl@4/lib/pkgconfig:$BREW_PREFIX/lib/pkgconfig:$BREW_PREFIX/share/pkgconfig:${PKG_CONFIG_PATH:-}"
export MACOSX_DEPLOYMENT_TARGET="${MACOSX_DEPLOYMENT_TARGET:-14.0}"

echo "==> Building FFmpeg $FFMPEG_VERSION (with Vulkan + libplacebo) from source..."
mkdir -p "$FFMPEG_BUILD_DIR"
(
  cd "$FFMPEG_BUILD_DIR"
  "$FFMPEG_SRC_DIR/configure" \
    --prefix="$OUT_DIR" \
    --enable-shared \
    --disable-static \
    --disable-programs \
    --disable-doc \
    --enable-pthreads \
    --enable-version3 \
    --enable-gpl \
    --cc=clang \
    --extra-cflags="-I$BREW_PREFIX/include -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET" \
    --extra-ldflags="-L$BREW_PREFIX/lib -mmacosx-version-min=$MACOSX_DEPLOYMENT_TARGET" \
    --host-cflags= \
    --host-ldflags= \
    --enable-libsvtav1 \
    --enable-libopus \
    --enable-libx264 \
    --enable-libmp3lame \
    --enable-libdav1d \
    --enable-libvmaf \
    --enable-libvpx \
    --enable-libx265 \
    --enable-openssl \
    --enable-vulkan \
    --enable-libplacebo \
    --enable-videotoolbox \
    --enable-audiotoolbox \
    --disable-debug \
    --disable-hwaccel='*_vulkan' \
    --disable-encoder='*_vulkan' \
    --disable-filter='*_vulkan' \
    --disable-sdl2 \
    --disable-libxcb \
    --disable-xlib \
    --enable-neon
  make -j"$(sysctl -n hw.ncpu)"
  make install
)

AVFILTER_PREFIX="$(pkg-config --variable=prefix libavfilter)"
if [ "$AVFILTER_PREFIX" != "$OUT_DIR" ]; then
  echo "error: expected libavfilter pkg-config prefix $OUT_DIR, got $AVFILTER_PREFIX" >&2
  exit 1
fi
if ! otool -L "$OUT_DIR/lib/libavfilter."*.dylib | grep -F "libplacebo" >/dev/null; then
  echo "error: built libavfilter does not link libplacebo" >&2
  exit 1
fi
echo "==> Installed FFmpeg $FFMPEG_VERSION (libavfilter $(pkg-config --modversion libavfilter)) into $OUT_DIR"

echo "==> Building libbluray $LIBBLURAY_TAG from source..."
BDJ_JAR_OPT="${BDJ_JAR_OPT:-auto}"
meson setup "$BLURAY_MESON_DIR" "$BLURAY_SRC_DIR" \
  --prefix="$OUT_DIR" \
  --buildtype=release \
  -Ddefault_library=shared \
  -Denable_docs=false \
  -Denable_tools=false \
  -Denable_devtools=false \
  -Denable_examples=false \
  -Dbdj_jar="$BDJ_JAR_OPT" \
  -Dfreetype=enabled \
  -Dfontconfig=enabled \
  -Dlibxml2=enabled
meson compile -C "$BLURAY_MESON_DIR"
meson install -C "$BLURAY_MESON_DIR"

BLURAY_VER="$(pkg-config --modversion libbluray)"
if [ "$BLURAY_VER" != "$LIBBLURAY_TAG" ]; then
  echo "error: expected libbluray $LIBBLURAY_TAG from pkg-config, got $BLURAY_VER" >&2
  exit 1
fi
echo "==> Installed libbluray $BLURAY_VER into $OUT_DIR"

echo "==> Configuring mpv with Meson..."
meson setup "$MESON_DIR" "$SRC_DIR" \
  --prefix="$OUT_DIR" \
  --buildtype=release \
  -Dlibmpv=true \
  -Dcplayer=true \
  -Dcocoa=enabled \
  -Dvulkan=enabled \
  -Dvideotoolbox-pl=enabled \
  -Dlibbluray=enabled \
  -Dlua=luajit \
  -Duchardet=enabled \
  -Dlcms2=enabled \
  -Dswift-build=enabled \
  -Dcoreaudio=enabled \
  -Dx11=disabled \
  -Dmanpage-build=disabled \
  -Dhtml-build=disabled \
  -Dpdf-build=disabled \
  -Dtests=false

echo "==> Building mpv & libmpv..."
meson compile -C "$MESON_DIR"

echo "==> Installing to $OUT_DIR..."
meson install -C "$MESON_DIR"

DYLIB="$OUT_DIR/lib/libmpv.2.dylib"
if [ ! -f "$DYLIB" ]; then
  echo "error: expected $DYLIB after install" >&2
  exit 1
fi

MARKER="Opening Blu-ray folder over HTTP."
if ! LC_ALL=C grep -aFq "$MARKER" "$DYLIB"; then
  echo "error: HTTP Blu-ray marker string not found in $DYLIB" >&2
  exit 1
fi
echo "==> Verified HTTP Blu-ray marker in $DYLIB"

if [ -x "$OUT_DIR/bin/mpv" ]; then
  if ! LC_ALL=C grep -aFq "$MARKER" "$OUT_DIR/bin/mpv"; then
    echo "error: HTTP Blu-ray marker string not found in $OUT_DIR/bin/mpv" >&2
    exit 1
  fi
  if ! "$OUT_DIR/bin/mpv" --no-config --vf=help | grep -F "  libplacebo " >/dev/null; then
    echo "error: built mpv does not list libplacebo in --vf=help" >&2
    exit 1
  fi
  echo "==> Verified libplacebo avfilter in $OUT_DIR/bin/mpv"
  echo "==> Built mpv version:"
  "$OUT_DIR/bin/mpv" --version | head -n 3
fi

echo "==> libmpv dynamic dependencies:"
otool -L "$DYLIB"
for target in "$DYLIB" "$OUT_DIR/bin/mpv"; do
  [ -f "$target" ] || continue
  if ! otool -L "$target" | grep -F "$OUT_DIR/lib/libbluray" >/dev/null; then
    if ! otool -L "$target" | grep -F "@rpath/libbluray" >/dev/null; then
      echo "error: $target is not linked against libbluray built in $OUT_DIR" >&2
      exit 1
    fi
  fi
  if otool -L "$target" | grep -F "$BREW_PREFIX/opt/libbluray" >/dev/null; then
    echo "error: $target unexpectedly linked Homebrew libbluray instead of $LIBBLURAY_TAG" >&2
    exit 1
  fi
  if ! otool -L "$target" | grep -F "$OUT_DIR/lib/libavfilter" >/dev/null; then
    echo "error: $target is not linked against FFmpeg built in $OUT_DIR" >&2
    exit 1
  fi
  if otool -L "$target" | grep -E "$BREW_PREFIX/(opt|Cellar)/ffmpeg" >/dev/null; then
    echo "error: $target unexpectedly linked Homebrew FFmpeg instead of $OUT_DIR" >&2
    exit 1
  fi
done
echo "==> Done: $OUT_DIR"
