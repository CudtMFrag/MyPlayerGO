#!/usr/bin/env bash
# Build patched libmpv (+ mpv CLI helper) for macOS arm64 with Vulkan/MoltenVK
# (gpu-next + macvk --wid embedding) and HTTP Blu-ray support.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"

BREW_PREFIX="${BREW_PREFIX:-$(command -v brew >/dev/null 2>&1 && brew --prefix || echo /opt/homebrew)}"
export PATH="$BREW_PREFIX/bin:$BREW_PREFIX/sbin:$PATH"

MPV_REPO="${MPV_REPO:-https://github.com/mpv-player/mpv.git}"
MPV_COMMIT="${MPV_COMMIT:-ec87451370bfe19ad36976bc27658cce1648828d}"
LIBBLURAY_REPO="${LIBBLURAY_REPO:-https://code.videolan.org/videolan/libbluray.git}"
LIBBLURAY_TAG="${LIBBLURAY_TAG:-1.5.1}"
LIBBLURAY_COMMIT="${LIBBLURAY_COMMIT:-a24f4fad4d62893de647abc8671397747b2359dd}"
BUILD_DIR="${BUILD_DIR:-${TMPDIR:-/tmp}/myplayergo-libmpv-macos}"
OUT_DIR="${OUT_DIR:-$REPO_ROOT/dist/libmpv-macos}"

PATCH_HTTP_BLURAY="$REPO_ROOT/build/mpv/patches/0001-stream_bluray-open-discs-served-over-HTTP.patch"
PATCH_MACVK_WID="$SCRIPT_DIR/patches/0002-mac-vulkan-wid-embedding.patch"
PATCH_DISPLAYLINK="$SCRIPT_DIR/patches/0003-mac-displaylink-fallback.patch"

for tool in git meson ninja pkgconf clang swiftc; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "error: required tool '$tool' not found in PATH ($PATH)" >&2
    exit 1
  fi
done

for patch in "$PATCH_HTTP_BLURAY" "$PATCH_MACVK_WID" "$PATCH_DISPLAYLINK"; do
  if [ ! -f "$patch" ]; then
    echo "error: missing patch file: $patch" >&2
    exit 1
  fi
done

SRC_DIR="$BUILD_DIR/mpv"
MESON_DIR="$BUILD_DIR/build"
BLURAY_SRC_DIR="$BUILD_DIR/libbluray"
BLURAY_MESON_DIR="$BUILD_DIR/build-libbluray"

mkdir -p "$BUILD_DIR"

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

rm -rf "$BLURAY_MESON_DIR" "$MESON_DIR" "$OUT_DIR"

export PKG_CONFIG_PATH="$OUT_DIR/lib/pkgconfig:$BREW_PREFIX/lib/pkgconfig:$BREW_PREFIX/share/pkgconfig:${PKG_CONFIG_PATH:-}"
export MACOSX_DEPLOYMENT_TARGET="${MACOSX_DEPLOYMENT_TARGET:-14.0}"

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
  echo "==> Built mpv version:"
  "$OUT_DIR/bin/mpv" --version | head -n 3
fi

echo "==> libmpv dynamic dependencies:"
otool -L "$DYLIB"
if ! otool -L "$DYLIB" | grep -Fq "$OUT_DIR/lib/libbluray"; then
  if ! otool -L "$DYLIB" | grep -Fq "@rpath/libbluray"; then
    echo "error: $DYLIB is not linked against libbluray built in $OUT_DIR" >&2
    exit 1
  fi
fi
if otool -L "$DYLIB" | grep -Fq "$BREW_PREFIX/opt/libbluray"; then
  echo "error: $DYLIB unexpectedly linked Homebrew libbluray instead of $LIBBLURAY_TAG" >&2
  exit 1
fi
echo "==> Done: $OUT_DIR"
