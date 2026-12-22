#!/usr/bin/env bash
# Prepare a self-contained x86_64 macOS dependency sysroot (dist/deps-x64)
# plus host-architecture build tools (dist/tools-x64-host) using pinned
# conda-forge explicit lock files via pinned standalone micromamba, then build
# the three small libraries not packaged on conda-forge (libudfread, uchardet,
# libvmaf) for x86_64 with -mmacosx-version-min=${MACOSX_DEPLOYMENT_TARGET:-14.0}.
#
# Works without sudo, without Rosetta, and without touching /opt/homebrew or
# /usr/local — both on Apple Silicon Macs (cross-compiling to x86_64) and on
# Intel macOS runners (such as GitHub Actions macos-15-intel).
#
# Refreshing the pinned lock files:
#   1. To bump micromamba, update MICROMAMBA_VERSION and both platform SHA-256
#      digests from https://github.com/mamba-org/micromamba-releases/releases
#      (SHA-256 of micromamba-osx-arm64.tar.bz2 and micromamba-osx-64.tar.bz2).
#   2. To refresh the conda-forge explicit locks, resolve fresh temporary
#      environments and export exact URLs + SHA-256 digests:
#        TMP="$(mktemp -d)"
#        "$MAMBA_BIN" create -y --no-rc -p "$TMP/deps" --platform osx-64 \
#          -c conda-forge --override-channels \
#          dav1d-devel libjpeg-turbo lame libvpx openssl libopus svt-av1 \
#          x264 x265 xz libplacebo shaderc moltenvk libvulkan-loader \
#          libvulkan-headers libass luajit freetype fontconfig expat \
#          harfbuzz lcms2 libpng zlib
#        { printf '# platform: osx-64\n@EXPLICIT\n'; \
#          "$MAMBA_BIN" list -p "$TMP/deps" --explicit --sha256 | grep '^https://'; \
#        } > build/mpv/macos/conda-deps-osx-64.lock
#        for sub in osx-arm64 osx-64; do
#          "$MAMBA_BIN" create -y --no-rc -p "$TMP/tools-$sub" --platform "$sub" \
#            -c conda-forge --override-channels \
#            nasm cmake meson ninja pkg-config
#          { printf '# platform: %s\n@EXPLICIT\n' "$sub"; \
#            "$MAMBA_BIN" list -p "$TMP/tools-$sub" --explicit --sha256 | grep '^https://'; \
#          } > "build/mpv/macos/conda-tools-${sub}.lock"
#        done
#        rm -rf "$TMP"
#   3. Rebuild from empty dist/deps-x64 and dist/tools-x64-host with --force
#      and re-run build-libmpv.sh + build-macos-app.sh Mach-O verification.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/../../.." && pwd)"

FORCE=0
while [ $# -gt 0 ]; do
  case "$1" in
    --force) FORCE=1; shift ;;
    *)
      echo "usage: $0 [--force]" >&2
      exit 1
      ;;
  esac
done

export MACOSX_DEPLOYMENT_TARGET="${MACOSX_DEPLOYMENT_TARGET:-14.0}"
X64_DEPS_PREFIX="${X64_DEPS_PREFIX:-$REPO_ROOT/dist/deps-x64}"
TOOLS_PREFIX="${TOOLS_PREFIX:-$REPO_ROOT/dist/tools-x64-host}"
DEPS_BUILD_DIR="${DEPS_BUILD_DIR:-${TMPDIR:-/tmp}/myplayergo-x64-deps-build}"
HOST_ARCH="$(uname -m)"

MICROMAMBA_VERSION="${MICROMAMBA_VERSION:-2.10.0-1}"
case "$HOST_ARCH" in
  arm64|aarch64)
    MAMBA_SUBDIR="osx-arm64"
    DEFAULT_MICROMAMBA_SHA256="9288bb5412a65b1f71ee0651292750fe53c91bd49561707a5d4d164d6afdeb6f"
    ;;
  x86_64)
    MAMBA_SUBDIR="osx-64"
    DEFAULT_MICROMAMBA_SHA256="535116f6c9ef426f43ca9500615954951fc6f0664f98d43f0d20bc02d6ee8acf"
    ;;
  *)
    echo "error: unsupported host architecture '$HOST_ARCH'" >&2
    exit 1
    ;;
esac
MICROMAMBA_URL="${MICROMAMBA_URL:-https://github.com/mamba-org/micromamba-releases/releases/download/${MICROMAMBA_VERSION}/micromamba-${MAMBA_SUBDIR}.tar.bz2}"
MICROMAMBA_SHA256="${MICROMAMBA_SHA256:-$DEFAULT_MICROMAMBA_SHA256}"

DEPS_LOCK_FILE="${DEPS_LOCK_FILE:-$SCRIPT_DIR/conda-deps-osx-64.lock}"
TOOLS_LOCK_FILE="${TOOLS_LOCK_FILE:-$SCRIPT_DIR/conda-tools-${MAMBA_SUBDIR}.lock}"
for lock in "$DEPS_LOCK_FILE" "$TOOLS_LOCK_FILE"; do
  if [ ! -f "$lock" ]; then
    echo "error: required conda explicit lock file not found: $lock" >&2
    exit 1
  fi
done

LIBUDFREAD_VERSION="${LIBUDFREAD_VERSION:-1.2.0}"
LIBUDFREAD_URL="${LIBUDFREAD_URL:-https://code.videolan.org/videolan/libudfread/-/archive/${LIBUDFREAD_VERSION}/libudfread-${LIBUDFREAD_VERSION}.tar.bz2}"
LIBUDFREAD_SHA256="${LIBUDFREAD_SHA256:-b7febc6c05af412d0dac20039a76438739986be9b22f8451a4babe69e06a2543}"

UCHARDET_VERSION="${UCHARDET_VERSION:-0.0.8}"
UCHARDET_URL="${UCHARDET_URL:-https://www.freedesktop.org/software/uchardet/releases/uchardet-${UCHARDET_VERSION}.tar.xz}"
UCHARDET_SHA256="${UCHARDET_SHA256:-e97a60cfc00a1c147a674b097bb1422abd9fa78a2d9ce3f3fdcc2e78a34ac5f0}"

LIBVMAF_VERSION="${LIBVMAF_VERSION:-3.2.1}"
LIBVMAF_URL="${LIBVMAF_URL:-https://github.com/Netflix/vmaf/archive/refs/tags/v${LIBVMAF_VERSION}.tar.gz}"
LIBVMAF_SHA256="${LIBVMAF_SHA256:-5df7386911bc15fd1ca783132528748d219768ae4fc5f8e0b61184f041648092}"

# Official MediaArea universal macOS CLI (BSD-2-Clause): links only macOS
# system libraries (CoreFoundation, libz, libc++, libSystem) and supports HTTP
# URLs via system libcurl, avoiding conda-forge's libmediainfo -> libcurl ->
# libpsl -> libicudata (~32 MB) dependency chain.
MEDIAINFO_VERSION="${MEDIAINFO_VERSION:-26.12}"
MEDIAINFO_DMG_URL="${MEDIAINFO_DMG_URL:-https://mediaarea.net/download/binary/mediainfo/${MEDIAINFO_VERSION}/MediaInfo_CLI_${MEDIAINFO_VERSION}_Mac.dmg}"
MEDIAINFO_DMG_SHA256="${MEDIAINFO_DMG_SHA256:-18b2943fe085714c67138740f9a2c4664eca6c2cc2cebc3825c3749488098e9b}"

STAMP_FILE="$X64_DEPS_PREFIX/.myplayergo-x64-deps-v4"
LOCK_FINGERPRINT="$(cat "$SCRIPT_DIR/setup-x64-deps.sh" "$DEPS_LOCK_FILE" "$TOOLS_LOCK_FILE" | shasum -a 256 | awk '{print $1}')"
if [ "$FORCE" -eq 0 ] && [ -f "$STAMP_FILE" ] && [ "$(cat "$STAMP_FILE")" = "$LOCK_FINGERPRINT" ] && [ -x "$TOOLS_PREFIX/bin/nasm" ] && [ -x "$TOOLS_PREFIX/bin/meson" ]; then
  echo "==> Reusing existing x86_64 sysroot at $X64_DEPS_PREFIX (pass --force to rebuild)"
  exit 0
fi

for tool in curl tar shasum clang clang++ xcrun lipo vtool hdiutil pkgutil; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "error: required tool '$tool' not found in PATH" >&2
    exit 1
  fi
done

fetch_verified() {
  local url="$1"
  local dst="$2"
  local sha="$3"
  if [ ! -f "$dst" ]; then
    echo "==> Downloading $(basename "$dst")..."
    curl -fsSL "$url" -o "$dst.tmp"
    mv "$dst.tmp" "$dst"
  fi
  local got
  got="$(shasum -a 256 "$dst" | awk '{print $1}')"
  if [ "$got" != "$sha" ]; then
    echo "error: SHA-256 mismatch for $dst (expected $sha, got $got)" >&2
    exit 1
  fi
}

mkdir -p "$DEPS_BUILD_DIR/bin" "$DEPS_BUILD_DIR/src" "$DEPS_BUILD_DIR/mamba-root"
MAMBA_TAR="$DEPS_BUILD_DIR/src/micromamba-${MICROMAMBA_VERSION}-${MAMBA_SUBDIR}.tar.bz2"
MAMBA_BIN="$DEPS_BUILD_DIR/bin/micromamba-${MICROMAMBA_VERSION}-${MAMBA_SUBDIR}"
if [ "$FORCE" -eq 1 ] || [ ! -x "$MAMBA_BIN" ]; then
  fetch_verified "$MICROMAMBA_URL" "$MAMBA_TAR" "$MICROMAMBA_SHA256"
  echo "==> Extracting micromamba $MICROMAMBA_VERSION ($MAMBA_SUBDIR)..."
  rm -rf "$DEPS_BUILD_DIR/mamba-extract"
  mkdir -p "$DEPS_BUILD_DIR/mamba-extract"
  tar -xjf "$MAMBA_TAR" -C "$DEPS_BUILD_DIR/mamba-extract" bin/micromamba
  mv "$DEPS_BUILD_DIR/mamba-extract/bin/micromamba" "$MAMBA_BIN"
  chmod 755 "$MAMBA_BIN"
  rm -rf "$DEPS_BUILD_DIR/mamba-extract"
fi

if [ "$FORCE" -eq 1 ] || [ ! -f "$STAMP_FILE" ] || [ "$(cat "$STAMP_FILE")" != "$LOCK_FINGERPRINT" ]; then
  rm -rf "$X64_DEPS_PREFIX" "$TOOLS_PREFIX"
fi

if [ ! -x "$TOOLS_PREFIX/bin/nasm" ] || [ ! -x "$TOOLS_PREFIX/bin/cmake" ] || [ ! -x "$TOOLS_PREFIX/bin/meson" ] || [ ! -x "$TOOLS_PREFIX/bin/ninja" ] || [ ! -x "$TOOLS_PREFIX/bin/pkg-config" ]; then
  echo "==> Installing pinned host build tools ($MAMBA_SUBDIR) from $(basename "$TOOLS_LOCK_FILE") into $TOOLS_PREFIX..."
  rm -rf "$TOOLS_PREFIX"
  "$MAMBA_BIN" create -y --no-rc -r "$DEPS_BUILD_DIR/mamba-root" -p "$TOOLS_PREFIX" --file "$TOOLS_LOCK_FILE"
fi

export PATH="$TOOLS_PREFIX/bin:$PATH"

if [ ! -f "$X64_DEPS_PREFIX/lib/libMoltenVK.dylib" ] || [ ! -f "$X64_DEPS_PREFIX/lib/pkgconfig/dav1d.pc" ] || [ ! -f "$X64_DEPS_PREFIX/lib/pkgconfig/harfbuzz.pc" ]; then
  echo "==> Installing pinned conda-forge osx-64 sysroot from $(basename "$DEPS_LOCK_FILE") into $X64_DEPS_PREFIX..."
  rm -rf "$X64_DEPS_PREFIX"
  CONDA_SUBDIR=osx-64 "$MAMBA_BIN" create -y --no-rc -r "$DEPS_BUILD_DIR/mamba-root" -p "$X64_DEPS_PREFIX" --file "$DEPS_LOCK_FILE"
fi

# Remove headers that shadow macOS SDK system modules (the same keg-only set
# Homebrew hides from /opt/homebrew/include) so Swift's Darwin module imports
# cleanly when mpv passes -I$X64_DEPS_PREFIX/include.
for item in \
  curses.h cursesapp.h cursesf.h cursesm.h cursesp.h cursesw.h cursslk.h \
  eti.h etip.h form.h menu.h ncurses.h ncurses_dll.h nc_tparm.h panel.h \
  term.h term_entry.h termcap.h tic.h unctrl.h \
  editline histedit.h krb5 krb5.h gssapi gssapi.h com_err.h profile.h \
  curl iconv.h libcharset.h localcharset.h bzlib.h zlib.h zconf.h; do
  rm -rf "$X64_DEPS_PREFIX/include/$item"
done

SDK_PATH="$(xcrun --show-sdk-path)"
cat > "$X64_DEPS_PREFIX/lib/pkgconfig/libxml-2.0.pc" <<EOF
prefix=/usr
exec_prefix=\${prefix}
libdir=\${exec_prefix}/lib
includedir=${SDK_PATH}/usr/include

Name: libXML
Version: 2.9.13
Description: macOS SDK XML library
Libs: -lxml2
Cflags: -I\${includedir}/libxml2
EOF

MESON_CROSS_ARGS=()
if [ "$HOST_ARCH" != "x86_64" ]; then
  CROSS_FILE="$DEPS_BUILD_DIR/meson-cross-x86_64.ini"
  cat > "$CROSS_FILE" <<EOF
[binaries]
c = ['clang', '-arch', 'x86_64', '-mmacosx-version-min=${MACOSX_DEPLOYMENT_TARGET}']
cpp = ['clang++', '-arch', 'x86_64', '-mmacosx-version-min=${MACOSX_DEPLOYMENT_TARGET}']
objc = ['clang', '-arch', 'x86_64', '-mmacosx-version-min=${MACOSX_DEPLOYMENT_TARGET}']
objcpp = ['clang++', '-arch', 'x86_64', '-mmacosx-version-min=${MACOSX_DEPLOYMENT_TARGET}']
ar = 'ar'
strip = 'strip'
pkg-config = '${TOOLS_PREFIX}/bin/pkg-config'
nasm = '${TOOLS_PREFIX}/bin/nasm'

[built-in options]
c_args = ['-arch', 'x86_64', '-mmacosx-version-min=${MACOSX_DEPLOYMENT_TARGET}']
c_link_args = ['-arch', 'x86_64', '-mmacosx-version-min=${MACOSX_DEPLOYMENT_TARGET}']
cpp_args = ['-arch', 'x86_64', '-mmacosx-version-min=${MACOSX_DEPLOYMENT_TARGET}']
cpp_link_args = ['-arch', 'x86_64', '-mmacosx-version-min=${MACOSX_DEPLOYMENT_TARGET}']

[host_machine]
system = 'darwin'
cpu_family = 'x86_64'
cpu = 'x86_64'
endian = 'little'
EOF
  MESON_CROSS_ARGS=(--cross-file "$CROSS_FILE")
fi

export PKG_CONFIG_LIBDIR="$X64_DEPS_PREFIX/lib/pkgconfig:$X64_DEPS_PREFIX/share/pkgconfig"
unset PKG_CONFIG_PATH || true

# 1. libudfread 1.2.0 (Meson, LGPL-2.1+)
UDF_TAR="$DEPS_BUILD_DIR/src/libudfread-${LIBUDFREAD_VERSION}.tar.bz2"
fetch_verified "$LIBUDFREAD_URL" "$UDF_TAR" "$LIBUDFREAD_SHA256"
echo "==> Building libudfread $LIBUDFREAD_VERSION (x86_64)..."
rm -rf "$DEPS_BUILD_DIR/libudfread-${LIBUDFREAD_VERSION}" "$DEPS_BUILD_DIR/build-udfread"
tar -xjf "$UDF_TAR" -C "$DEPS_BUILD_DIR"
meson setup "$DEPS_BUILD_DIR/build-udfread" "$DEPS_BUILD_DIR/libudfread-${LIBUDFREAD_VERSION}" \
  --prefix="$X64_DEPS_PREFIX" \
  --libdir=lib \
  --buildtype=release \
  -Ddefault_library=shared \
  -Denable_examples=false \
  ${MESON_CROSS_ARGS[@]+"${MESON_CROSS_ARGS[@]}"}
meson compile -C "$DEPS_BUILD_DIR/build-udfread"
meson install -C "$DEPS_BUILD_DIR/build-udfread"

# 2. uchardet 0.0.8 (CMake, MPL-1.1 / GPL-2+ / LGPL-2.1+)
UCH_TAR="$DEPS_BUILD_DIR/src/uchardet-${UCHARDET_VERSION}.tar.xz"
fetch_verified "$UCHARDET_URL" "$UCH_TAR" "$UCHARDET_SHA256"
echo "==> Building uchardet $UCHARDET_VERSION (x86_64)..."
rm -rf "$DEPS_BUILD_DIR/uchardet-${UCHARDET_VERSION}" "$DEPS_BUILD_DIR/build-uchardet"
tar -xJf "$UCH_TAR" -C "$DEPS_BUILD_DIR"
cmake -S "$DEPS_BUILD_DIR/uchardet-${UCHARDET_VERSION}" -B "$DEPS_BUILD_DIR/build-uchardet" \
  -G Ninja \
  -DCMAKE_BUILD_TYPE=Release \
  -DCMAKE_INSTALL_PREFIX="$X64_DEPS_PREFIX" \
  -DCMAKE_INSTALL_LIBDIR=lib \
  -DCMAKE_OSX_ARCHITECTURES=x86_64 \
  -DCMAKE_OSX_DEPLOYMENT_TARGET="$MACOSX_DEPLOYMENT_TARGET" \
  -DCMAKE_POLICY_VERSION_MINIMUM=3.5 \
  -DBUILD_SHARED_LIBS=ON \
  -DBUILD_STATIC=OFF \
  -DBUILD_BINARY=OFF \
  -DBUILD_TESTING=OFF
cmake --build "$DEPS_BUILD_DIR/build-uchardet"
cmake --install "$DEPS_BUILD_DIR/build-uchardet"

# 3. libvmaf 3.2.1 (Meson, BSD-2-Clause-Patent)
VMAF_TAR="$DEPS_BUILD_DIR/src/vmaf-${LIBVMAF_VERSION}.tar.gz"
fetch_verified "$LIBVMAF_URL" "$VMAF_TAR" "$LIBVMAF_SHA256"
echo "==> Building libvmaf $LIBVMAF_VERSION (x86_64)..."
rm -rf "$DEPS_BUILD_DIR/vmaf-${LIBVMAF_VERSION}" "$DEPS_BUILD_DIR/build-vmaf"
tar -xzf "$VMAF_TAR" -C "$DEPS_BUILD_DIR"
meson setup "$DEPS_BUILD_DIR/build-vmaf" "$DEPS_BUILD_DIR/vmaf-${LIBVMAF_VERSION}/libvmaf" \
  --prefix="$X64_DEPS_PREFIX" \
  --libdir=lib \
  --buildtype=release \
  -Ddefault_library=shared \
  -Denable_tests=false \
  -Denable_docs=false \
  -Dbuilt_in_models=true \
  ${MESON_CROSS_ARGS[@]+"${MESON_CROSS_ARGS[@]}"}
meson compile -C "$DEPS_BUILD_DIR/build-vmaf"
meson install -C "$DEPS_BUILD_DIR/build-vmaf"

# 4. Official MediaInfo CLI (BSD-2-Clause, thinned to x86_64; avoids conda libcurl/icu chain)
MI_DMG="$DEPS_BUILD_DIR/src/MediaInfo_CLI_${MEDIAINFO_VERSION}_Mac.dmg"
fetch_verified "$MEDIAINFO_DMG_URL" "$MI_DMG" "$MEDIAINFO_DMG_SHA256"
echo "==> Extracting official MediaInfo CLI $MEDIAINFO_VERSION (x86_64 slice)..."
MI_MNT="$DEPS_BUILD_DIR/mi-mnt"
MI_PKG="$DEPS_BUILD_DIR/mi-pkg"
hdiutil detach -force "$MI_MNT" >/dev/null 2>&1 || true
rm -rf "$MI_MNT" "$MI_PKG"
mkdir -p "$MI_MNT" "$X64_DEPS_PREFIX/bin"
hdiutil attach -nobrowse -readonly -mountpoint "$MI_MNT" "$MI_DMG" >/dev/null
cleanup_mi_mnt() {
  hdiutil detach -force "$MI_MNT" >/dev/null 2>&1 || true
}
trap cleanup_mi_mnt EXIT
pkgutil --expand-full "$MI_MNT"/*.pkg "$MI_PKG"
MI_UNI="$(find "$MI_PKG" -name mediainfo -type f | head -n 1)"
if [ -z "$MI_UNI" ]; then
  echo "error: mediainfo binary not found inside $MI_DMG" >&2
  exit 1
fi
lipo -thin x86_64 "$MI_UNI" -output "$X64_DEPS_PREFIX/bin/mediainfo"
chmod 755 "$X64_DEPS_PREFIX/bin/mediainfo"
cleanup_mi_mnt
trap - EXIT
rm -rf "$MI_MNT" "$MI_PKG"

echo "==> Verifying x86_64 sysroot architectures and pkg-config modules..."
for f in \
  "$X64_DEPS_PREFIX/lib/libMoltenVK.dylib" \
  "$X64_DEPS_PREFIX/lib/libplacebo."*.dylib \
  "$X64_DEPS_PREFIX/lib/libudfread."*.dylib \
  "$X64_DEPS_PREFIX/lib/libuchardet."*.dylib \
  "$X64_DEPS_PREFIX/lib/libvmaf."*.dylib \
  "$X64_DEPS_PREFIX/bin/mediainfo"; do
  [ -f "$f" ] || continue
  rp="$(python3 -c 'import os,sys; print(os.path.realpath(sys.argv[1]))' "$f")"
  got="$(lipo -archs "$rp")"
  if [ "$got" != "x86_64" ]; then
    echo "error: expected $f to be x86_64, got '$got'" >&2
    exit 1
  fi
done

for pc in dav1d libjpeg vpx openssl opus SvtAv1Enc x264 x265 liblzma libplacebo shaderc vulkan libass luajit freetype2 fontconfig lcms2 libudfread uchardet libvmaf libxml-2.0; do
  pkg-config --exists "$pc" || { echo "error: pkg-config module '$pc' missing in $X64_DEPS_PREFIX" >&2; exit 1; }
done

printf '%s\n' "$LOCK_FINGERPRINT" > "$STAMP_FILE"
echo "==> x86_64 sysroot ready: $X64_DEPS_PREFIX"
