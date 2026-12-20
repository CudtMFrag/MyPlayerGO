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

mkdir -p "$BUILD_DIR"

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

rm -rf "$MESON_DIR" "$OUT_DIR"

export PKG_CONFIG_PATH="$BREW_PREFIX/lib/pkgconfig:$BREW_PREFIX/share/pkgconfig:${PKG_CONFIG_PATH:-}"
export MACOSX_DEPLOYMENT_TARGET="${MACOSX_DEPLOYMENT_TARGET:-14.0}"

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
echo "==> Done: $OUT_DIR"
