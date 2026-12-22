// SPDX-License-Identifier: MIT
// What vsvfx.dll (the VapourSynth plugin, inside mpv) and vfg-worker.exe
// (which alone loads NVIDIA's libraries) share: one section of memory, holding
// this header and three frames, and two auto-reset events. All of them are
// unnamed and reach the worker by inheritance, so no other process can open
// them or take their names first.
#pragma once

#include <cstdint>

namespace vfg {

constexpr uint32_t kMagic = 0x56464732u; // "VFG2"
constexpr uint64_t kHeaderBytes = 4096;  // the frames start on a page of their own

enum Command : uint32_t { kInit = 1, kGenerate = 2 };

// What the worker takes from the section before it makes a frame. After a step
// to the next pair, the later frame of the last one is the earlier one now.
enum Upload : uint32_t { kNone = 0, kBoth = 1, kNext = 2 };

struct Format {
  uint32_t width;
  uint32_t height;
  uint32_t bits;  // 8 to 16
  uint32_t bytes; // per sample
  uint32_t subW;
  uint32_t subH;

  bool operator==(const Format& o) const {
    return width == o.width && height == o.height && bits == o.bits && bytes == o.bytes &&
           subW == o.subW && subH == o.subH;
  }
};

struct Header {
  uint32_t magic;
  uint32_t command;
  int32_t status; // 0, or -1 with error set
  Format format;

  uint32_t multi; // output frames per source frame
  uint32_t index; // 1 .. multi-1
  uint32_t upload;
  uint32_t matrix; // H.273 matrix coefficients
  uint32_t fullRange;

  char error[256];
};
static_assert(sizeof(Header) <= kHeaderBytes, "the header outgrew its page");

inline uint64_t alignUp(uint64_t v, uint64_t a) { return (v + a - 1) & ~(a - 1); }

// Where the planes are. Both sides work it out from the format; neither reads
// it from the section, which the other one can write.
struct Layout {
  uint64_t yStride, uvStride, yBytes, uvBytes, frameBytes;
  uint64_t frameA, frameB, frameOut, total;

  explicit Layout(const Format& f) {
    yStride = alignUp(uint64_t(f.width) * f.bytes, 64);
    uvStride = alignUp(uint64_t(f.width >> f.subW) * f.bytes, 64);
    yBytes = yStride * f.height;
    uvBytes = uvStride * (f.height >> f.subH);
    frameBytes = yBytes + 2 * uvBytes;
    const uint64_t slot = alignUp(frameBytes, 4096);
    frameA = kHeaderBytes;
    frameB = frameA + slot;
    frameOut = frameB + slot;
    total = frameOut + slot;
  }
};

// The luma weights of the matrices the worker converts; false for one it
// doesn't know (BT.2020 constant luminance, ICtCp, Dolby Vision's own).
inline bool lumaWeights(uint32_t matrix, float& kr, float& kb) {
  switch (matrix) {
    case 1: kr = 0.2126f; kb = 0.0722f; return true; // BT.709
    case 4: kr = 0.30f; kb = 0.11f; return true;     // FCC
    case 5:
    case 6: kr = 0.299f; kb = 0.114f; return true;   // BT.601
    case 7: kr = 0.212f; kb = 0.087f; return true;   // SMPTE 240M
    case 9: kr = 0.2627f; kb = 0.0593f; return true; // BT.2020
  }
  return false;
}

} // namespace vfg
