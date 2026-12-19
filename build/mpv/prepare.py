#!/usr/bin/env python3
"""Adds MyPlayerGO's changes to an mpv-winbuild-cmake checkout.

    prepare.py <mpv-winbuild-cmake dir>

- every patch in patches/ is applied to mpv (git am, like the build's own
  patched packages);
- libbluray is pinned to the release whose BD-J jars the 蓝光菜单 extension
  ships (the jars and the native library must match).
"""
import pathlib
import shutil
import sys

LIBBLURAY_TAG = "1.5.1"

here = pathlib.Path(__file__).resolve().parent
root = pathlib.Path(sys.argv[1]).resolve()
packages = root / "packages"

patches = sorted((here / "patches").glob("*.patch"))
for p in patches:
    shutil.copy(p, packages / p.name)

mpv = packages / "mpv.cmake"
s = mpv.read_text()
if "MyPlayerGO patches" not in s:
    cmds = "\n".join(
        "    PATCH_COMMAND ${EXEC} git am --3way ${CMAKE_CURRENT_SOURCE_DIR}/" + p.name if i == 0
        else "        COMMAND ${EXEC} git am --3way ${CMAKE_CURRENT_SOURCE_DIR}/" + p.name
        for i, p in enumerate(patches))
    marker = '    UPDATE_COMMAND ""\n    CONFIGURE_COMMAND'
    if marker not in s:
        sys.exit("mpv.cmake changed: UPDATE_COMMAND/CONFIGURE_COMMAND not found")
    s = s.replace(marker, '    UPDATE_COMMAND ""\n    # MyPlayerGO patches\n' + cmds + "\n    CONFIGURE_COMMAND", 1)
    mpv.write_text(s)

lb = packages / "libbluray.cmake"
s = lb.read_text()
if "GIT_TAG" not in s:
    repo = "    GIT_REPOSITORY https://code.videolan.org/videolan/libbluray.git\n"
    if repo not in s:
        sys.exit("libbluray.cmake changed: GIT_REPOSITORY not found")
    s = s.replace(repo, repo + "    GIT_TAG " + LIBBLURAY_TAG + "\n", 1)
    lb.write_text(s)

print("prepared:", ", ".join(p.name for p in patches), "| libbluray", LIBBLURAY_TAG)
