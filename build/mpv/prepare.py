#!/usr/bin/env python3
"""Adds MyPlayerGO's changes to an mpv-winbuild-cmake checkout.

    prepare.py <mpv-winbuild-cmake dir>

- every patch in patches/ is applied to mpv (git am, like the build's own
  patched packages);
- libbluray is pinned to the release whose BD-J jars the 蓝光菜单 extension
  ships (the jars and the native library must match).
"""
import pathlib
import sys

LIBBLURAY_TAG = "1.5.1"
OPENSSL_TAG = "openssl-3.6.5"

here = pathlib.Path(__file__).resolve().parent
root = pathlib.Path(sys.argv[1]).resolve()
packages = root / "packages"


def write(f, s):
    # Only on a change: a newer recipe file makes the build regenerate and
    # run patch steps again on trees that already have the patches.
    if not f.exists() or f.read_text() != s:
        f.write_text(s)


patches = sorted((here / "patches").glob("*.patch"))
for p in patches:
    write(packages / p.name, p.read_text())

mpv = packages / "mpv.cmake"
s = mpv.read_text()
if "MyPlayerGO patches" not in s and not all(p.name in s for p in patches):
    cmds = "\n".join(
        "    PATCH_COMMAND ${EXEC} git am --3way ${CMAKE_CURRENT_SOURCE_DIR}/" + p.name if i == 0
        else "        COMMAND ${EXEC} git am --3way ${CMAKE_CURRENT_SOURCE_DIR}/" + p.name
        for i, p in enumerate(patches))
    marker = '    UPDATE_COMMAND ""\n    CONFIGURE_COMMAND'
    if marker not in s:
        sys.exit("mpv.cmake changed: UPDATE_COMMAND/CONFIGURE_COMMAND not found")
    s = s.replace(marker, '    UPDATE_COMMAND ""\n    # MyPlayerGO patches\n' + cmds + "\n    CONFIGURE_COMMAND", 1)
    write(mpv, s)

def pin(name, repo_url, tag):
    f = packages / (name + ".cmake")
    s = f.read_text()
    if "GIT_TAG" not in s:
        repo = "    GIT_REPOSITORY " + repo_url + "\n"
        if repo not in s:
            sys.exit(name + ".cmake changed: GIT_REPOSITORY not found")
        s = s.replace(repo, repo + "    GIT_TAG " + tag + "\n", 1)
    # A pinned package's patch step can run again (a rebuild): back to the
    # tag first, so its patches apply onto a clean tree every time.
    am = "    PATCH_COMMAND ${EXEC} git am --3way"
    if am in s and "git reset -q --hard " + tag not in s:
        s = s.replace(am, "    PATCH_COMMAND ${EXEC} git reset -q --hard " + tag + "\n        COMMAND ${EXEC} git am --3way", 1)
    write(f, s)


pin("libbluray", "https://code.videolan.org/videolan/libbluray.git", LIBBLURAY_TAG)
# OpenSSL's development branch breaks ngtcp2's QUIC check (curl's HTTP/3):
# a release.
pin("openssl", "https://github.com/openssl/openssl.git", OPENSSL_TAG)

# curl without HTTP/3: ngtcp2's QUIC check can't link a static OpenSSL that
# has Brotli in it with GNU ld (library order), and mpv only needs HTTP/1.1
# and HTTP/2. Without ECH too: OpenSSL releases don't have it yet.
curl = packages / "curl.cmake"
s = curl.read_text()
for dep in ("        ngtcp2\n", "        nghttp3\n"):
    s = s.replace(dep, "", 1)
for opt in ("NGHTTP3", "NGTCP2", "PROXY_HTTP3", "ECH"):
    s = s.replace("-DUSE_" + opt + "=ON", "-DUSE_" + opt + "=OFF")
write(curl, s)

print("prepared:", ", ".join(p.name for p in patches), "| libbluray", LIBBLURAY_TAG, "| openssl", OPENSSL_TAG)
