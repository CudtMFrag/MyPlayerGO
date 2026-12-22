#!/usr/bin/env bash
# Build MyPlayerGO.app (darwin/arm64 or darwin/amd64) with embedded frontend,
# pure-Go binary, self-contained libmpv + MoltenVK Frameworks, and optional
# install to ~/Applications.

set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "$0")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"

RAW_ARCH="${TARGET_ARCH:-$(uname -m)}"
INSTALL_APP=0
SKIP_FRONTEND=0
MAKE_DMG=1

while [ $# -gt 0 ]; do
  case "$1" in
    --install) INSTALL_APP=1; shift ;;
    --skip-frontend) SKIP_FRONTEND=1; shift ;;
    --no-dmg) MAKE_DMG=0; shift ;;
    --arch)
      if [ $# -lt 2 ]; then
        echo "usage: $0 [--install] [--skip-frontend] [--no-dmg] [--arch <arm64|x64|amd64|x86_64>]" >&2
        exit 1
      fi
      RAW_ARCH="$2"
      shift 2
      ;;
    --arch=*)
      RAW_ARCH="${1#--arch=}"
      shift
      ;;
    *)
      echo "usage: $0 [--install] [--skip-frontend] [--no-dmg] [--arch <arm64|x64|amd64|x86_64>]" >&2
      exit 1
      ;;
  esac
done

case "$RAW_ARCH" in
  arm64|aarch64)
    GO_ARCH="arm64"
    DMG_ARCH="arm64"
    LIPO_ARCH="arm64"
    DEFAULT_BREW_PREFIX="/opt/homebrew"
    DEFAULT_LIBMPV_PREFIX="$REPO_ROOT/dist/libmpv-macos"
    ;;
  x86_64|amd64|x64)
    GO_ARCH="amd64"
    DMG_ARCH="x64"
    LIPO_ARCH="x86_64"
    DEFAULT_BREW_PREFIX="/usr/local"
    DEFAULT_LIBMPV_PREFIX="$REPO_ROOT/dist/libmpv-macos-x64"
    ;;
  *)
    echo "error: unsupported macOS architecture '$RAW_ARCH' (expected arm64 or x86_64)" >&2
    exit 1
    ;;
esac

if [ -z "${BREW_PREFIX:-}" ]; then
  if [ "$LIPO_ARCH" = "$(uname -m)" ] && command -v brew >/dev/null 2>&1; then
    BREW_PREFIX="$(brew --prefix)"
  elif [ -x "$DEFAULT_BREW_PREFIX/bin/brew" ]; then
    BREW_PREFIX="$("$DEFAULT_BREW_PREFIX/bin/brew" --prefix)"
  else
    BREW_PREFIX="$DEFAULT_BREW_PREFIX"
  fi
fi

# Dependency sysroot for MoltenVK, mediainfo, and transitive dylibs:
# - arm64 uses Homebrew (unchanged).
# - x86_64 prefers DEPS_PREFIX or dist/deps-x64 (conda-forge osx-64 sysroot),
#   falling back to Homebrew if present.
if [ -n "${DEPS_PREFIX:-}" ]; then
  :
elif [ "$LIPO_ARCH" = "x86_64" ] && [ -d "$REPO_ROOT/dist/deps-x64/lib" ]; then
  DEPS_PREFIX="$REPO_ROOT/dist/deps-x64"
else
  DEPS_PREFIX="$BREW_PREFIX"
fi

# Keep host tools (go, node, npm) on PATH even when cross-building for x86_64.
HOST_BREW_PREFIX="$(command -v brew >/dev/null 2>&1 && brew --prefix || echo /opt/homebrew)"
export PATH="$HOME/.local/bin:$BREW_PREFIX/bin:$BREW_PREFIX/sbin:$HOST_BREW_PREFIX/bin:$PATH"

LIBMPV_PREFIX="${LIBMPV_PREFIX:-$DEFAULT_LIBMPV_PREFIX}"
APP_OUT="${APP_OUT:-$REPO_ROOT/dist/MyPlayerGO.app}"
BUNDLE_ID="${BUNDLE_ID:-io.github.whitebr1ck.myplayergo}"
MIN_MACOS_VERSION="${MIN_MACOS_VERSION:-${MACOSX_DEPLOYMENT_TARGET:-14.0}}"

VERSION="$(tr -d '[:space:]' < "$REPO_ROOT/VERSION")"
if [ -z "$VERSION" ]; then
  echo "error: VERSION file is empty" >&2
  exit 1
fi

LIBMPV_DYLIB="$LIBMPV_PREFIX/lib/libmpv.2.dylib"
MPV_CLI="$LIBMPV_PREFIX/bin/mpv"
if [ -z "${MOLTENVK_DYLIB:-}" ]; then
  if [ -f "$DEPS_PREFIX/opt/molten-vk/lib/libMoltenVK.dylib" ]; then
    MOLTENVK_DYLIB="$DEPS_PREFIX/opt/molten-vk/lib/libMoltenVK.dylib"
  elif [ -f "$DEPS_PREFIX/lib/libMoltenVK.dylib" ]; then
    MOLTENVK_DYLIB="$DEPS_PREFIX/lib/libMoltenVK.dylib"
  else
    MOLTENVK_DYLIB="$DEPS_PREFIX/opt/molten-vk/lib/libMoltenVK.dylib"
  fi
fi
if [ -z "${MEDIAINFO_CLI:-}" ]; then
  if [ -x "$DEPS_PREFIX/bin/mediainfo" ]; then
    MEDIAINFO_CLI="$DEPS_PREFIX/bin/mediainfo"
  elif [ "$LIPO_ARCH" = "$(uname -m)" ]; then
    MEDIAINFO_CLI="$(command -v mediainfo || true)"
  else
    MEDIAINFO_CLI=""
  fi
fi
MEDIAINFO_LICENSE="${MEDIAINFO_LICENSE:-$REPO_ROOT/runtime/mediainfo/LICENSE}"

if [ ! -f "$LIBMPV_DYLIB" ]; then
  echo "error: $LIBMPV_DYLIB not found; run ./build/mpv/macos/build-libmpv.sh --arch $LIPO_ARCH first" >&2
  exit 1
fi
if [ ! -f "$MOLTENVK_DYLIB" ]; then
  echo "error: $MOLTENVK_DYLIB not found; install molten-vk via Homebrew or run ./build/mpv/macos/setup-x64-deps.sh" >&2
  exit 1
fi

# Read and validate optional built-in TMDB key before touching $APP_OUT
# (matches scripts/build-installer.ps1; never printed, never committed).
TMDB_KEY="${MPG_TMDB_KEY:-}"
if [ -z "$TMDB_KEY" ] && [ -f "$REPO_ROOT/secrets/tmdb.key" ]; then
  TMDB_KEY="$(cat "$REPO_ROOT/secrets/tmdb.key")"
fi
if [ -n "$TMDB_KEY" ]; then
  TMDB_KEY="$(printf '%s' "$TMDB_KEY" | sed -e 's/^[[:space:]]*//' -e 's/[[:space:]]*$//')"
fi
if [ -n "$TMDB_KEY" ]; then
  if ! printf '%s' "$TMDB_KEY" | grep -Eq '^[A-Za-z0-9._-]+$'; then
    unset TMDB_KEY
    echo "error: built-in TMDB key has unexpected characters" >&2
    exit 1
  fi
fi

if [ "$SKIP_FRONTEND" -eq 0 ]; then
  echo "==> Building frontend..."
  if [ ! -d "$REPO_ROOT/frontend/node_modules" ]; then
    (cd "$REPO_ROOT/frontend" && npm ci)
  fi
  (cd "$REPO_ROOT/frontend" && npm run build)
fi

echo "==> Preparing app bundle at $APP_OUT (version $VERSION)..."
rm -rf "$APP_OUT"
mkdir -p \
  "$APP_OUT/Contents/MacOS" \
  "$APP_OUT/Contents/Frameworks" \
  "$APP_OUT/Contents/Resources/vulkan/icd.d" \
  "$APP_OUT/Contents/Resources/runtime/mediainfo"

echo "==> Building Go binary (darwin/${GO_ARCH}, CGO_ENABLED=0)..."
LDFLAGS="-s -w -X github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo.Version=${VERSION}"
if [ -n "${TMDB_KEY:-}" ]; then
  LDFLAGS="${LDFLAGS} -X github.com/WhiteBr1ck/MyPlayerGO/internal/scrape.BuiltinTMDBKey=${TMDB_KEY}"
  echo "    with built-in TMDB key"
else
  echo "    no built-in TMDB key"
fi
(
  cd "$REPO_ROOT"
  CGO_ENABLED=0 GOOS=darwin GOARCH="$GO_ARCH" go build \
    -trimpath \
    -ldflags="$LDFLAGS" \
    -o "$APP_OUT/Contents/MacOS/MyPlayerGO" \
    ./cmd/myplayergo
)
unset TMDB_KEY LDFLAGS

echo "==> Generating MyPlayerGO.icns..."
ICON_SRC="$REPO_ROOT/assets/brand/logo-light.png"
if [ -f "$ICON_SRC" ] && command -v iconutil >/dev/null 2>&1; then
  ICON_TMP="$(mktemp -d)"
  ICONSET="$ICON_TMP/MyPlayerGO.iconset"
  mkdir -p "$ICONSET"
  if command -v swift >/dev/null 2>&1; then
    swift - "$ICON_SRC" "$ICONSET" <<'SWIFT'
import CoreGraphics
import Foundation
import ImageIO
import UniformTypeIdentifiers

let srcPath = CommandLine.arguments[1]
let iconsetDir = CommandLine.arguments[2]

guard let src = CGImageSourceCreateWithURL(URL(fileURLWithPath: srcPath) as CFURL, nil),
      let srcImg = CGImageSourceCreateImageAtIndex(src, 0, nil) else {
    fputs("error: failed to load \(srcPath)\n", stderr)
    exit(1)
}

let cs = CGColorSpace(name: CGColorSpace.sRGB)!
let masterSize = 1024
// macOS app icon HIG: 824x824 rounded-square body centered on a 1024x1024 canvas
// (100px margin on each side) with a subtle downward drop shadow.
let inset = 100.0
let body = Double(masterSize) - inset * 2.0

guard let masterCtx = CGContext(
    data: nil,
    width: masterSize,
    height: masterSize,
    bitsPerComponent: 8,
    bytesPerRow: 0,
    space: cs,
    bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
) else {
    fputs("error: failed to create master CGContext\n", stderr)
    exit(1)
}

masterCtx.interpolationQuality = .high
masterCtx.setShouldAntialias(true)
masterCtx.setAllowsAntialiasing(true)
let shadowColor = CGColor(colorSpace: cs, components: [0, 0, 0, 0.25])!
masterCtx.setShadow(offset: CGSize(width: 0, height: -12), blur: 24, color: shadowColor)
masterCtx.draw(srcImg, in: CGRect(x: inset, y: inset, width: body, height: body))

guard let masterImg = masterCtx.makeImage() else {
    fputs("error: failed to render master icon\n", stderr)
    exit(1)
}

func writePNG(_ img: CGImage, size: Int, path: String) {
    guard let ctx = CGContext(
        data: nil,
        width: size,
        height: size,
        bitsPerComponent: 8,
        bytesPerRow: 0,
        space: cs,
        bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue
    ) else {
        fputs("error: failed to create CGContext for size \(size)\n", stderr)
        exit(1)
    }
    ctx.interpolationQuality = .high
    ctx.draw(img, in: CGRect(x: 0, y: 0, width: size, height: size))
    guard let outImg = ctx.makeImage(),
          let dest = CGImageDestinationCreateWithURL(URL(fileURLWithPath: path) as CFURL, UTType.png.identifier as CFString, 1, nil) else {
        fputs("error: failed to write \(path)\n", stderr)
        exit(1)
    }
    CGImageDestinationAddImage(dest, outImg, nil)
    if !CGImageDestinationFinalize(dest) {
        fputs("error: failed to finalize \(path)\n", stderr)
        exit(1)
    }
}

for sz in [16, 32, 128, 256, 512] {
    writePNG(masterImg, size: sz, path: "\(iconsetDir)/icon_\(sz)x\(sz).png")
    writePNG(masterImg, size: sz * 2, path: "\(iconsetDir)/icon_\(sz)x\(sz)@2x.png")
}
SWIFT
  elif command -v sips >/dev/null 2>&1; then
    for sz in 16 32 128 256 512; do
      sips -z "$sz" "$sz" "$ICON_SRC" --out "$ICONSET/icon_${sz}x${sz}.png" >/dev/null
      sz2=$((sz * 2))
      sips -z "$sz2" "$sz2" "$ICON_SRC" --out "$ICONSET/icon_${sz}x${sz}@2x.png" >/dev/null
    done
  fi
  iconutil -c icns "$ICONSET" -o "$APP_OUT/Contents/Resources/MyPlayerGO.icns"
  rm -rf "$ICON_TMP"
fi

echo "==> Writing Info.plist..."
cat > "$APP_OUT/Contents/Info.plist" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>zh_CN</string>
  <key>CFBundleDisplayName</key>
  <string>MyPlayerGO</string>
  <key>CFBundleExecutable</key>
  <string>MyPlayerGO</string>
  <key>CFBundleIconFile</key>
  <string>MyPlayerGO</string>
  <key>CFBundleIdentifier</key>
  <string>${BUNDLE_ID}</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>MyPlayerGO</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>${VERSION}</string>
  <key>CFBundleVersion</key>
  <string>${VERSION}</string>
  <key>LSApplicationCategoryType</key>
  <string>public.app-category.video</string>
  <key>LSMinimumSystemVersion</key>
  <string>${MIN_MACOS_VERSION}</string>
  <key>NSHighResolutionCapable</key>
  <true/>
  <key>NSSupportsAutomaticGraphicsSwitching</key>
  <true/>
  <key>NSAppTransportSecurity</key>
  <dict>
    <key>NSAllowsArbitraryLoads</key>
    <true/>
  </dict>
  <key>CFBundleDocumentTypes</key>
  <array>
    <dict>
      <key>CFBundleTypeName</key>
      <string>Video</string>
      <key>CFBundleTypeRole</key>
      <string>Viewer</string>
      <key>LSHandlerRank</key>
      <string>Alternate</string>
      <key>CFBundleTypeExtensions</key>
      <array>
        <string>mkv</string>
        <string>mp4</string>
        <string>m4v</string>
        <string>mov</string>
        <string>avi</string>
        <string>ts</string>
        <string>m2ts</string>
        <string>mts</string>
        <string>webm</string>
        <string>wmv</string>
        <string>flv</string>
        <string>iso</string>
      </array>
      <key>LSItemContentTypes</key>
      <array>
        <string>public.movie</string>
        <string>public.mpeg-4</string>
        <string>com.apple.quicktime-movie</string>
        <string>public.avi</string>
        <string>public.mpeg-2-transport-stream</string>
        <string>org.matroska.mkv</string>
        <string>org.webmproject.webm</string>
        <string>com.microsoft.windows-media-wmv</string>
        <string>com.adobe.flash-video</string>
        <string>public.iso-image</string>
      </array>
    </dict>
    <dict>
      <key>CFBundleTypeName</key>
      <string>Audio</string>
      <key>CFBundleTypeRole</key>
      <string>Viewer</string>
      <key>LSHandlerRank</key>
      <string>Alternate</string>
      <key>CFBundleTypeExtensions</key>
      <array>
        <string>mp3</string>
        <string>flac</string>
        <string>m4a</string>
        <string>aac</string>
        <string>alac</string>
        <string>wav</string>
        <string>aif</string>
        <string>aiff</string>
        <string>ape</string>
        <string>ogg</string>
        <string>oga</string>
        <string>opus</string>
        <string>wma</string>
        <string>dsf</string>
        <string>dff</string>
        <string>wv</string>
      </array>
      <key>LSItemContentTypes</key>
      <array>
        <string>public.audio</string>
        <string>public.mp3</string>
        <string>org.xiph.flac</string>
        <string>public.mpeg-4-audio</string>
        <string>public.aac-audio</string>
        <string>com.microsoft.waveform-audio</string>
        <string>public.aiff-audio</string>
        <string>public.aifc-audio</string>
        <string>org.xiph.ogg-audio</string>
        <string>org.xiph.opus</string>
        <string>com.microsoft.windows-media-wma</string>
        <string>com.monkeysaudio.ape</string>
        <string>com.sony.dsf</string>
        <string>com.philips.dff</string>
        <string>com.wavpack.wv</string>
      </array>
    </dict>
  </array>
  <key>UTImportedTypeDeclarations</key>
  <array>
    <dict>
      <key>UTTypeIdentifier</key>
      <string>org.matroska.mkv</string>
      <key>UTTypeDescription</key>
      <string>Matroska Video</string>
      <key>UTTypeConformsTo</key>
      <array><string>public.movie</string></array>
      <key>UTTypeTagSpecification</key>
      <dict><key>public.filename-extension</key><array><string>mkv</string></array></dict>
    </dict>
    <dict>
      <key>UTTypeIdentifier</key>
      <string>org.webmproject.webm</string>
      <key>UTTypeDescription</key>
      <string>WebM Video</string>
      <key>UTTypeConformsTo</key>
      <array><string>public.movie</string></array>
      <key>UTTypeTagSpecification</key>
      <dict><key>public.filename-extension</key><array><string>webm</string></array></dict>
    </dict>
    <dict>
      <key>UTTypeIdentifier</key>
      <string>com.microsoft.windows-media-wmv</string>
      <key>UTTypeDescription</key>
      <string>Windows Media Video</string>
      <key>UTTypeConformsTo</key>
      <array><string>public.movie</string></array>
      <key>UTTypeTagSpecification</key>
      <dict><key>public.filename-extension</key><array><string>wmv</string></array></dict>
    </dict>
    <dict>
      <key>UTTypeIdentifier</key>
      <string>com.adobe.flash-video</string>
      <key>UTTypeDescription</key>
      <string>Flash Video</string>
      <key>UTTypeConformsTo</key>
      <array><string>public.movie</string></array>
      <key>UTTypeTagSpecification</key>
      <dict><key>public.filename-extension</key><array><string>flv</string></array></dict>
    </dict>
    <dict>
      <key>UTTypeIdentifier</key>
      <string>org.xiph.ogg-audio</string>
      <key>UTTypeDescription</key>
      <string>Ogg Audio</string>
      <key>UTTypeConformsTo</key>
      <array><string>public.audio</string></array>
      <key>UTTypeTagSpecification</key>
      <dict><key>public.filename-extension</key><array><string>ogg</string><string>oga</string></array></dict>
    </dict>
    <dict>
      <key>UTTypeIdentifier</key>
      <string>org.xiph.opus</string>
      <key>UTTypeDescription</key>
      <string>Opus Audio</string>
      <key>UTTypeConformsTo</key>
      <array><string>public.audio</string></array>
      <key>UTTypeTagSpecification</key>
      <dict><key>public.filename-extension</key><array><string>opus</string></array></dict>
    </dict>
    <dict>
      <key>UTTypeIdentifier</key>
      <string>com.microsoft.windows-media-wma</string>
      <key>UTTypeDescription</key>
      <string>Windows Media Audio</string>
      <key>UTTypeConformsTo</key>
      <array><string>public.audio</string></array>
      <key>UTTypeTagSpecification</key>
      <dict><key>public.filename-extension</key><array><string>wma</string></array></dict>
    </dict>
    <dict>
      <key>UTTypeIdentifier</key>
      <string>com.monkeysaudio.ape</string>
      <key>UTTypeDescription</key>
      <string>Monkey's Audio</string>
      <key>UTTypeConformsTo</key>
      <array><string>public.audio</string></array>
      <key>UTTypeTagSpecification</key>
      <dict><key>public.filename-extension</key><array><string>ape</string></array></dict>
    </dict>
    <dict>
      <key>UTTypeIdentifier</key>
      <string>com.sony.dsf</string>
      <key>UTTypeDescription</key>
      <string>DSD Stream File</string>
      <key>UTTypeConformsTo</key>
      <array><string>public.audio</string></array>
      <key>UTTypeTagSpecification</key>
      <dict><key>public.filename-extension</key><array><string>dsf</string></array></dict>
    </dict>
    <dict>
      <key>UTTypeIdentifier</key>
      <string>com.philips.dff</string>
      <key>UTTypeDescription</key>
      <string>DSDIFF Audio</string>
      <key>UTTypeConformsTo</key>
      <array><string>public.audio</string></array>
      <key>UTTypeTagSpecification</key>
      <dict><key>public.filename-extension</key><array><string>dff</string></array></dict>
    </dict>
    <dict>
      <key>UTTypeIdentifier</key>
      <string>com.wavpack.wv</string>
      <key>UTTypeDescription</key>
      <string>WavPack Audio</string>
      <key>UTTypeConformsTo</key>
      <array><string>public.audio</string></array>
      <key>UTTypeTagSpecification</key>
      <dict><key>public.filename-extension</key><array><string>wv</string></array></dict>
    </dict>
  </array>
</dict>
</plist>
EOF
plutil -lint "$APP_OUT/Contents/Info.plist" >/dev/null

echo "==> Bundling and relocating libmpv, MoltenVK, and non-system dylibs..."
cat > "$APP_OUT/Contents/Resources/vulkan/icd.d/MoltenVK_icd.json" <<'EOF'
{
    "file_format_version" : "1.0.0",
    "ICD": {
        "library_path": "../../../Frameworks/libMoltenVK.dylib",
        "api_version" : "1.4.0",
        "is_portability_driver" : true
    }
}
EOF

python3 - "$APP_OUT" "$LIBMPV_DYLIB" "$MOLTENVK_DYLIB" "$MPV_CLI" "$MEDIAINFO_CLI" "$MEDIAINFO_LICENSE" "$DEPS_PREFIX" <<'PYEOF'
import os
import shutil
import stat
import subprocess
import sys

app_out, libmpv_dylib, moltenvk_dylib, mpv_cli, mediainfo_cli, mediainfo_license, deps_prefix = sys.argv[1:8]
frameworks_dir = os.path.join(app_out, "Contents", "Frameworks")
macos_dir = os.path.join(app_out, "Contents", "MacOS")
mediainfo_dir = os.path.join(app_out, "Contents", "Resources", "runtime", "mediainfo")

SYSTEM_PREFIXES = ("/System/", "/usr/lib/")

def is_system(path: str) -> bool:
    return path.startswith(SYSTEM_PREFIXES)

def otool_id(mach_o: str) -> str:
    out = subprocess.check_output(["otool", "-D", mach_o], text=True)
    lines = [l.strip() for l in out.splitlines()[1:] if l.strip()]
    return lines[0] if lines else ""

def otool_deps(mach_o: str):
    out = subprocess.check_output(["otool", "-L", mach_o], text=True)
    lines = out.splitlines()[1:]
    deps = []
    for line in lines:
        s = line.strip()
        if not s:
            continue
        dep = s.split(" (", 1)[0]
        deps.append(dep)
    return deps

def otool_rpaths(mach_o: str):
    out = subprocess.check_output(["otool", "-l", mach_o], text=True)
    rpaths = []
    lines = out.splitlines()
    for i, line in enumerate(lines):
        if "cmd LC_RPATH" in line:
            for j in range(i + 1, min(i + 6, len(lines))):
                s = lines[j].strip()
                if s.startswith("path "):
                    rpaths.append(s[len("path "):].split(" (offset", 1)[0])
                    break
    return rpaths

def resolve_dep(dep: str, loader_src: str, rpaths: list[str]) -> str:
    if os.path.isabs(dep) and os.path.exists(dep):
        return dep
    loader_dir = os.path.dirname(loader_src)
    if dep.startswith("@loader_path/"):
        rel = dep[len("@loader_path/"):]
        cand = os.path.normpath(os.path.join(loader_dir, rel))
        if os.path.exists(cand):
            return cand
    if dep.startswith("@executable_path/"):
        rel = dep[len("@executable_path/"):]
        cand = os.path.normpath(os.path.join(loader_dir, rel))
        if os.path.exists(cand):
            return cand
    if dep.startswith("@rpath/"):
        rel = dep[len("@rpath/"):]
        for rp in rpaths:
            base = rp
            if base.startswith("@loader_path"):
                base = base.replace("@loader_path", loader_dir, 1)
            elif base.startswith("@executable_path"):
                base = base.replace("@executable_path", loader_dir, 1)
            cand = os.path.normpath(os.path.join(base, rel))
            if os.path.exists(cand):
                return cand
        for fallback in (os.path.dirname(libmpv_dylib), os.path.join(deps_prefix, "lib")):
            cand = os.path.join(fallback, rel)
            if os.path.exists(cand):
                return cand
    # Last resort: look up by basename in libmpv prefix, then dependency sysroot lib.
    base = os.path.basename(dep)
    for fallback in (os.path.dirname(libmpv_dylib), os.path.join(deps_prefix, "lib")):
        cand = os.path.join(fallback, base)
        if os.path.exists(cand):
            return cand
    raise RuntimeError(f"cannot resolve dependency {dep!r} referenced by {loader_src!r}")

# Map target basename -> source path on disk (for Frameworks dylibs)
bundled_sources: dict[str, str] = {}
queue: list[tuple[str, str, bool]] = [] # (dst_path, src_path, is_exe)

def enqueue_dylib(basename: str, src_path: str):
    real_src = os.path.realpath(src_path)
    dst_path = os.path.join(frameworks_dir, basename)
    if basename in bundled_sources:
        return dst_path
    bundled_sources[basename] = real_src
    shutil.copy2(real_src, dst_path)
    os.chmod(dst_path, os.stat(dst_path).st_mode | stat.S_IWUSR)
    queue.append((dst_path, real_src, False))
    return dst_path

enqueue_dylib("libmpv.2.dylib", libmpv_dylib)
enqueue_dylib("libMoltenVK.dylib", moltenvk_dylib)

if os.path.isfile(mpv_cli):
    mpv_dst = os.path.join(macos_dir, "mpv")
    shutil.copy2(os.path.realpath(mpv_cli), mpv_dst)
    os.chmod(mpv_dst, os.stat(mpv_dst).st_mode | stat.S_IWUSR | stat.S_IXUSR)
    queue.append((mpv_dst, os.path.realpath(mpv_cli), True))

if mediainfo_cli and os.path.isfile(mediainfo_cli):
    mi_real = os.path.realpath(mediainfo_cli)
    mi_dst = os.path.join(mediainfo_dir, "mediainfo")
    shutil.copy2(mi_real, mi_dst)
    os.chmod(mi_dst, os.stat(mi_dst).st_mode | stat.S_IWUSR | stat.S_IXUSR)
    queue.append((mi_dst, mi_real, True))
    # Keep the BSD-2-Clause license next to the bundled MediaInfo CLI.
    lic_candidates = [
        os.path.normpath(os.path.join(os.path.dirname(mi_real), "..", "LICENSE")),
        mediainfo_license,
    ]
    for lic in lic_candidates:
        if lic and os.path.isfile(lic):
            shutil.copy2(lic, os.path.join(mediainfo_dir, "LICENSE"))
            break

processed: list[tuple[str, bool]] = []
idx = 0
while idx < len(queue):
    dst_path, src_path, is_exe = queue[idx]
    idx += 1
    deps = otool_deps(src_path)
    own_id = "" if is_exe else otool_id(src_path)
    rpaths = otool_rpaths(src_path)
    rewrites = []
    rel_fw = os.path.relpath(frameworks_dir, os.path.dirname(dst_path)) if is_exe else ""
    for dep in deps:
        if is_system(dep):
            continue
        # For a dylib, skip its own LC_ID_DYLIB entry (even when copied under an unversioned alias like libMoltenVK.dylib).
        if not is_exe and (dep == own_id or os.path.basename(dep) == os.path.basename(dst_path)):
            continue
        resolved = resolve_dep(dep, src_path, rpaths)
        dep_base = os.path.basename(dep)
        enqueue_dylib(dep_base, resolved)
        if is_exe:
            new_ref = f"@executable_path/{rel_fw}/{dep_base}"
        else:
            new_ref = f"@loader_path/{dep_base}"
        if dep != new_ref:
            rewrites.append((dep, new_ref))

    cmd = ["install_name_tool"]
    if not is_exe:
        cmd += ["-id", f"@loader_path/{os.path.basename(dst_path)}"]
    for old_ref, new_ref in rewrites:
        cmd += ["-change", old_ref, new_ref]
    for rp in rpaths:
        if not is_system(rp):
            cmd += ["-delete_rpath", rp]
    if len(cmd) > 1:
        cmd.append(dst_path)
        subprocess.check_call(cmd)
    processed.append((dst_path, is_exe))

# Verify zero non-system absolute references remain.
bad = []
for dst_path, is_exe in processed:
    for dep in otool_deps(dst_path):
        if is_system(dep):
            continue
        if dep.startswith("@loader_path/") or dep.startswith("@executable_path/"):
            continue
        bad.append((dst_path, dep))
    for rp in otool_rpaths(dst_path):
        if not is_system(rp):
            bad.append((dst_path, f"LC_RPATH:{rp}"))

if bad:
    for path, dep in bad:
        print(f"ERROR: unrelocated reference in {path}: {dep}", file=sys.stderr)
    sys.exit(1)

# Verify a single self-built FFmpeg copy (from libmpv's prefix, not Homebrew)
# serves both libmpv and the mpv helper.
libmpv_lib_real = os.path.realpath(os.path.dirname(libmpv_dylib))
ffmpeg_prefixes = (
    "libavcodec.",
    "libavdevice.",
    "libavfilter.",
    "libavformat.",
    "libavutil.",
    "libswresample.",
    "libswscale.",
)
ffmpeg_found: dict[str, str] = {}
for base, real_src in bundled_sources.items():
    for pref in ffmpeg_prefixes:
        if base.startswith(pref):
            if not real_src.startswith(libmpv_lib_real + os.sep):
                print(f"ERROR: FFmpeg dylib {base} came from {real_src}, expected under {libmpv_lib_real}", file=sys.stderr)
                sys.exit(1)
            if pref in ffmpeg_found:
                print(f"ERROR: duplicate FFmpeg dylibs bundled for {pref}: {ffmpeg_found[pref]} and {base}", file=sys.stderr)
                sys.exit(1)
            ffmpeg_found[pref] = base

print(f"Relocated {len(bundled_sources)} dylibs into {frameworks_dir}")
PYEOF

echo "==> Verifying bundled Mach-O architectures ($LIPO_ARCH)..."
for bin in \
  "$APP_OUT/Contents/MacOS/MyPlayerGO" \
  "$APP_OUT/Contents/MacOS/mpv" \
  "$APP_OUT/Contents/Resources/runtime/mediainfo/mediainfo" \
  "$APP_OUT/Contents/Frameworks/"*.dylib; do
  [ -f "$bin" ] || continue
  GOT_ARCHS="$(lipo -archs "$bin")"
  if [ "$GOT_ARCHS" != "$LIPO_ARCH" ]; then
    echo "error: expected $bin architecture '$LIPO_ARCH', got '$GOT_ARCHS'" >&2
    exit 1
  fi
done

echo "==> Ad-hoc code signing bundle (inside-out)..."
for dylib in "$APP_OUT/Contents/Frameworks/"*.dylib; do
  codesign --force --sign - "$dylib" 2>/dev/null
done
if [ -f "$APP_OUT/Contents/MacOS/mpv" ]; then
  codesign --force --sign - "$APP_OUT/Contents/MacOS/mpv" 2>/dev/null
fi
if [ -f "$APP_OUT/Contents/Resources/runtime/mediainfo/mediainfo" ]; then
  codesign --force --sign - "$APP_OUT/Contents/Resources/runtime/mediainfo/mediainfo" 2>/dev/null
fi
codesign --force --sign - "$APP_OUT/Contents/MacOS/MyPlayerGO" 2>/dev/null
codesign --force --sign - "$APP_OUT" 2>/dev/null
codesign --verify --deep --strict "$APP_OUT"

echo "==> Verifying HTTP Blu-ray marker in bundled libmpv..."
LC_ALL=C grep -aFq "Opening Blu-ray folder over HTTP." "$APP_OUT/Contents/Frameworks/libmpv.2.dylib"

if [ -x "$APP_OUT/Contents/MacOS/mpv" ] && [ "$(uname -m)" = "$LIPO_ARCH" ]; then
  echo "==> Verifying libplacebo avfilter in bundled mpv..."
  "$APP_OUT/Contents/MacOS/mpv" --no-config --vf=help | grep -F "  libplacebo " >/dev/null
fi

echo "==> Bundle size:"
du -sh "$APP_OUT"

if [ "$MAKE_DMG" -eq 1 ]; then
  DMG_OUT="${DMG_OUT:-$REPO_ROOT/dist/MyPlayerGO-${VERSION}-macos-${DMG_ARCH}.dmg}"
  echo "==> Packaging disk image at $DMG_OUT..."
  rm -f "$DMG_OUT" "$DMG_OUT.sha256"
  DMG_STAGE="$(mktemp -d)"
  DMG_VERIFY_MNT=""
  cleanup_dmg() {
    if [ -n "$DMG_VERIFY_MNT" ]; then
      hdiutil detach -force "$DMG_VERIFY_MNT" >/dev/null 2>&1 || true
      rm -rf "$DMG_VERIFY_MNT"
    fi
    rm -rf "$DMG_STAGE"
  }
  trap cleanup_dmg EXIT
  ditto "$APP_OUT" "$DMG_STAGE/MyPlayerGO.app"
  ln -s /Applications "$DMG_STAGE/Applications"
  hdiutil create \
    -volname "MyPlayerGO" \
    -srcfolder "$DMG_STAGE" \
    -ov \
    -format UDZO \
    -imagekey zlib-level=9 \
    "$DMG_OUT" >/dev/null
  echo "==> Verifying disk image..."
  hdiutil verify "$DMG_OUT" >/dev/null
  DMG_VERIFY_MNT="$(mktemp -d)"
  hdiutil attach -nobrowse -readonly -noautoopen -mountpoint "$DMG_VERIFY_MNT" "$DMG_OUT" >/dev/null
  if [ ! -d "$DMG_VERIFY_MNT/MyPlayerGO.app" ]; then
    echo "error: MyPlayerGO.app missing from $DMG_OUT" >&2
    exit 1
  fi
  if [ "$(readlink "$DMG_VERIFY_MNT/Applications")" != "/Applications" ]; then
    echo "error: Applications symlink missing or wrong in $DMG_OUT" >&2
    exit 1
  fi
  codesign --verify --deep --strict "$DMG_VERIFY_MNT/MyPlayerGO.app"
  hdiutil detach "$DMG_VERIFY_MNT" >/dev/null
  rmdir "$DMG_VERIFY_MNT"
  DMG_VERIFY_MNT=""
  cleanup_dmg
  trap - EXIT
  (cd "$(dirname "$DMG_OUT")" && shasum -a 256 "$(basename "$DMG_OUT")" > "$(basename "$DMG_OUT").sha256")
  ls -lh "$DMG_OUT" "$DMG_OUT.sha256"
fi

if [ "$INSTALL_APP" -eq 1 ]; then
  mkdir -p "$HOME/Applications"
  rm -rf "$HOME/Applications/MyPlayerGO.app"
  ditto "$APP_OUT" "$HOME/Applications/MyPlayerGO.app"
  echo "==> Installed to $HOME/Applications/MyPlayerGO.app"
fi

echo "==> Done: $APP_OUT"
