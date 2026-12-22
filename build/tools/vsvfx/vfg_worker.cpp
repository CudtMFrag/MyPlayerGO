// SPDX-License-Identifier: MIT
// vfg-worker.exe: makes frames with NVIDIA Video Frame Generation for the
// vsvfx.dll that started it. It is the only program that loads the NVIDIA
// libraries the user downloaded. It lives in its starter's job, which ends it.

#define WIN32_LEAN_AND_MEAN
#include <windows.h>

#include <cstdint>
#include <cstdio>
#include <cstring>
#include <string>
#include <type_traits>
#include <utility>

#include "include/nvvfx/nvVideoEffects.h"
#include "vfg_ipc.h"
#include "yuv_ptx.h"

namespace {

// Names and values from the NVIDIA Video Effects SDK User Guide (Video Frame
// Generation; API type definitions) that the public headers don't have yet.
constexpr const char* kFxVideoFrameGeneration = "VideoFrameGeneration";
constexpr const char* kParamInputWidth = "InputWidth";
constexpr const char* kParamInputHeight = "InputHeight";
constexpr const char* kParamMode = "Mode";
constexpr const char* kParamAutoShotDetect = "AutomaticShotChangeDetectionEnabled";
constexpr const char* kParamFrameMultiplier = "FrameMultiplier";
constexpr const char* kParamFrameIndex = "FrameIndex";
constexpr const char* kParamShotChange = "ShotChange";
constexpr NvCVImage_PixelFormat kNvcvRgb10A2 = static_cast<NvCVImage_PixelFormat>(13);
constexpr NvCVImage_ComponentType kNvcvP32 = static_cast<NvCVImage_ComponentType>(11);

// The part of the CUDA driver API used here, from the driver's nvcuda.dll.
using CUresult = int;
using CUdevice = int;
using CUcontext = void*;
using CUmodule = void*;
using CUfunction = void*;
using CUdeviceptr = uint64_t;
constexpr CUresult kCudaSuccess = 0;
constexpr int kCuDevAttrComputeCapabilityMajor = 75;
constexpr int kCuDevAttrComputeCapabilityMinor = 76;

struct CudaApi {
  HMODULE dll = nullptr;
  CUresult(WINAPI* cuInit)(unsigned int) = nullptr;
  CUresult(WINAPI* cuDeviceGetCount)(int*) = nullptr;
  CUresult(WINAPI* cuDeviceGet)(CUdevice*, int) = nullptr;
  CUresult(WINAPI* cuDeviceGetAttribute)(int*, int, CUdevice) = nullptr;
  CUresult(WINAPI* cuDevicePrimaryCtxRetain)(CUcontext*, CUdevice) = nullptr;
  CUresult(WINAPI* cuCtxSetCurrent)(CUcontext) = nullptr;
  CUresult(WINAPI* cuMemAlloc)(CUdeviceptr*, size_t) = nullptr;
  CUresult(WINAPI* cuMemHostRegister)(void*, size_t, unsigned int) = nullptr;
  CUresult(WINAPI* cuMemcpyHtoDAsync)(CUdeviceptr, const void*, size_t, CUstream) = nullptr;
  CUresult(WINAPI* cuMemcpyDtoHAsync)(void*, CUdeviceptr, size_t, CUstream) = nullptr;
  CUresult(WINAPI* cuStreamSynchronize)(CUstream) = nullptr;
  CUresult(WINAPI* cuModuleLoadData)(CUmodule*, const void*) = nullptr;
  CUresult(WINAPI* cuModuleGetFunction)(CUfunction*, CUmodule, const char*) = nullptr;
  CUresult(WINAPI* cuLaunchKernel)(CUfunction, unsigned, unsigned, unsigned, unsigned, unsigned,
                                   unsigned, unsigned, CUstream, void**, void**) = nullptr;

  bool load(std::string& err) {
    dll = LoadLibraryExW(L"nvcuda.dll", nullptr, LOAD_LIBRARY_SEARCH_SYSTEM32);
    if (!dll) {
      err = "failed to load nvcuda.dll";
      return false;
    }
    auto get = [&](auto& fn, const char* name) -> bool {
      fn = reinterpret_cast<std::remove_reference_t<decltype(fn)>>(GetProcAddress(dll, name));
      if (!fn) {
        err = std::string("missing CUDA driver symbol: ") + name;
        return false;
      }
      return true;
    };
    return get(cuInit, "cuInit") &&
           get(cuDeviceGetCount, "cuDeviceGetCount") &&
           get(cuDeviceGet, "cuDeviceGet") &&
           get(cuDeviceGetAttribute, "cuDeviceGetAttribute") &&
           get(cuDevicePrimaryCtxRetain, "cuDevicePrimaryCtxRetain") &&
           get(cuCtxSetCurrent, "cuCtxSetCurrent") &&
           get(cuMemAlloc, "cuMemAlloc_v2") &&
           get(cuMemHostRegister, "cuMemHostRegister_v2") &&
           get(cuMemcpyHtoDAsync, "cuMemcpyHtoDAsync_v2") &&
           get(cuMemcpyDtoHAsync, "cuMemcpyDtoHAsync_v2") &&
           get(cuStreamSynchronize, "cuStreamSynchronize") &&
           get(cuModuleLoadData, "cuModuleLoadData") &&
           get(cuModuleGetFunction, "cuModuleGetFunction") &&
           get(cuLaunchKernel, "cuLaunchKernel");
  }
};

struct VfxApi {
  HMODULE cudart = nullptr;
  HMODULE nvcv = nullptr;
  HMODULE vfx = nullptr;

  NvCV_Status (*CreateEffect)(NvVFX_EffectSelector, NvVFX_Handle*) = nullptr;
  NvCV_Status (*SetU32)(NvVFX_Handle, NvVFX_ParameterSelector, unsigned int) = nullptr;
  NvCV_Status (*SetImage)(NvVFX_Handle, NvVFX_ParameterSelector, NvCVImage*) = nullptr;
  NvCV_Status (*SetCudaStream)(NvVFX_Handle, NvVFX_ParameterSelector, CUstream) = nullptr;
  NvCV_Status (*Load)(NvVFX_Handle) = nullptr;
  NvCV_Status (*Run)(NvVFX_Handle, int) = nullptr;
  NvCV_Status (*CudaStreamCreate)(CUstream*) = nullptr;
  NvCV_Status (*ImageInit)(NvCVImage*, unsigned, unsigned, int, void*, NvCVImage_PixelFormat,
                           NvCVImage_ComponentType, unsigned, unsigned) = nullptr;
  const char* (*GetErrorString)(NvCV_Status) = nullptr;

  bool load(const std::wstring& dir, std::string& err) {
    // The libraries find each other by name: only this folder and Windows' own
    // are searched, and nothing stands in for a missing one.
    SetDllDirectoryW(dir.c_str());
    wchar_t system[MAX_PATH]{};
    GetSystemDirectoryW(system, MAX_PATH);
    SetEnvironmentVariableW(L"PATH", (dir + L";" + system).c_str());
    auto loadFrom = [&](const wchar_t* name) -> HMODULE {
      return LoadLibraryExW((dir + L"\\" + name).c_str(), nullptr, LOAD_WITH_ALTERED_SEARCH_PATH);
    };
    cudart = loadFrom(L"cudart64_12.dll");
    if (!cudart) {
      err = "failed to load cudart64_12.dll";
      return false;
    }
    nvcv = loadFrom(L"NVCVImage.dll");
    if (!nvcv) {
      err = "failed to load NVCVImage.dll";
      return false;
    }
    vfx = loadFrom(L"NVVideoEffects.dll");
    if (!vfx) {
      err = "failed to load NVVideoEffects.dll";
      return false;
    }
    auto getVfx = [&](auto& fn, const char* name) -> bool {
      fn = reinterpret_cast<std::remove_reference_t<decltype(fn)>>(GetProcAddress(vfx, name));
      if (!fn) {
        err = std::string("missing NVVideoEffects symbol: ") + name;
        return false;
      }
      return true;
    };
    auto getCv = [&](auto& fn, const char* name) -> bool {
      fn = reinterpret_cast<std::remove_reference_t<decltype(fn)>>(GetProcAddress(nvcv, name));
      if (!fn) {
        err = std::string("missing NVCVImage symbol: ") + name;
        return false;
      }
      return true;
    };
    return getVfx(CreateEffect, "NvVFX_CreateEffect") &&
           getVfx(SetU32, "NvVFX_SetU32") &&
           getVfx(SetImage, "NvVFX_SetImage") &&
           getVfx(SetCudaStream, "NvVFX_SetCudaStream") &&
           getVfx(Load, "NvVFX_Load") &&
           getVfx(Run, "NvVFX_Run") &&
           getVfx(CudaStreamCreate, "NvVFX_CudaStreamCreate") &&
           getCv(ImageInit, "NvCVImage_Init") &&
           getCv(GetErrorString, "NvCV_GetErrorStringFromCode");
  }
};

struct ColorParams {
  float yOff, yGain, yInv;
  float cOff, cGain, cInv;
  float maxVal;
  float kr, kg, kb;
  float mRV, mGU, mGV, mBU;
  float uDenInv, vDenInv;
};

ColorParams makeColorParams(uint32_t bits, uint32_t matrix, bool fullRange) {
  ColorParams p{};
  const float scaleBits = static_cast<float>(1u << (bits > 8 ? (bits - 8) : 0));
  p.maxVal = static_cast<float>((1u << bits) - 1u);
  if (fullRange) {
    p.yOff = 0.0f;
    p.yGain = p.maxVal;
    p.cOff = static_cast<float>(1u << (bits - 1));
    p.cGain = p.maxVal;
  } else {
    p.yOff = 16.0f * scaleBits;
    p.yGain = 219.0f * scaleBits;
    p.cOff = 128.0f * scaleBits;
    p.cGain = 224.0f * scaleBits;
  }
  p.yInv = 1.0f / p.yGain;
  p.cInv = 1.0f / p.cGain;

  vfg::lumaWeights(matrix, p.kr, p.kb);
  p.kg = 1.0f - p.kr - p.kb;
  p.mRV = 2.0f * (1.0f - p.kr);
  p.mBU = 2.0f * (1.0f - p.kb);
  p.mGU = -2.0f * p.kb * (1.0f - p.kb) / p.kg;
  p.mGV = -2.0f * p.kr * (1.0f - p.kr) / p.kg;
  p.uDenInv = 1.0f / (2.0f * (1.0f - p.kb));
  p.vDenInv = 1.0f / (2.0f * (1.0f - p.kr));
  return p;
}

// The class's own constructor and destructor call into NVIDIA's library,
// which isn't linked: plain memory for NvCVImage_Init to fill.
struct Image {
  alignas(NvCVImage) uint8_t raw[sizeof(NvCVImage)]{};
  NvCVImage* get() { return reinterpret_cast<NvCVImage*>(raw); }
};

struct Worker {
  CudaApi cu;
  VfxApi vfx;
  CUstream stream = nullptr;
  CUfunction fnYuvToRgb = nullptr;
  CUfunction fnRgbToY = nullptr;
  CUfunction fnRgbToUv = nullptr;
  NvVFX_Handle effect = nullptr;

  uint8_t* base;
  const vfg::Format format;
  const vfg::Layout layout;
  uint32_t ten;      // RGB10A2 instead of RGBA8
  uint32_t rgbPitch;
  CUdeviceptr yuv = 0;
  CUdeviceptr rgb[2]{}; // the pair; rgb[first] is the earlier frame
  CUdeviceptr rgbOut = 0;
  int first = 0;
  Image image[2], imageOut;

  Worker(uint8_t* b, const vfg::Format& f)
      : base(b), format(f), layout(f), ten(f.bits > 8),
        rgbPitch(static_cast<uint32_t>(vfg::alignUp(uint64_t(f.width) * 4, 256))) {}

  bool nv(NvCV_Status s, const char* what, std::string& err) {
    if (s == NVCV_SUCCESS) return true;
    err = std::string(what) + ": " + vfx.GetErrorString(s);
    return false;
  }
  static bool cuda(CUresult r, const char* what, std::string& err) {
    if (r == kCudaSuccess) return true;
    err = std::string(what) + ": CUDA error " + std::to_string(r);
    return false;
  }

  // The first GPU of the Ada generation or later.
  bool pickDevice(CUdevice& dev, std::string& err) {
    int count = 0;
    if (!cuda(cu.cuInit(0), "cuInit", err) || !cuda(cu.cuDeviceGetCount(&count), "cuDeviceGetCount", err)) return false;
    for (int i = 0; i < count; i++) {
      int major = 0, minor = 0;
      if (cu.cuDeviceGet(&dev, i) == kCudaSuccess &&
          cu.cuDeviceGetAttribute(&major, kCuDevAttrComputeCapabilityMajor, dev) == kCudaSuccess &&
          cu.cuDeviceGetAttribute(&minor, kCuDevAttrComputeCapabilityMinor, dev) == kCudaSuccess &&
          (major > 8 || (major == 8 && minor >= 9)))
        return true;
    }
    err = "no GPU of the Ada generation or later";
    return false;
  }

  bool init(const std::wstring& vfxDir, std::string& err) {
    CUdevice dev = 0;
    CUcontext ctx = nullptr;
    CUmodule module = nullptr;
    if (!cu.load(err) || !pickDevice(dev, err) || !vfx.load(vfxDir, err)) return false;
    if (!cuda(cu.cuDevicePrimaryCtxRetain(&ctx, dev), "cuDevicePrimaryCtxRetain", err) ||
        !cuda(cu.cuCtxSetCurrent(ctx), "cuCtxSetCurrent", err) ||
        !nv(vfx.CudaStreamCreate(&stream), "NvVFX_CudaStreamCreate", err) ||
        !cuda(cu.cuModuleLoadData(&module, vfg_ptx::kYuvPtxSource), "cuModuleLoadData", err) ||
        !cuda(cu.cuModuleGetFunction(&fnYuvToRgb, module, "yuv_to_rgb"), "yuv_to_rgb", err) ||
        !cuda(cu.cuModuleGetFunction(&fnRgbToY, module, "rgb_to_yuv_y"), "rgb_to_yuv_y", err) ||
        !cuda(cu.cuModuleGetFunction(&fnRgbToUv, module, "rgb_to_yuv_uv"), "rgb_to_yuv_uv", err))
      return false;

    // Copies are much faster from pinned memory; they work without it.
    cu.cuMemHostRegister(base + vfg::kHeaderBytes, static_cast<size_t>(layout.total - vfg::kHeaderBytes), 0);

    const size_t rgbBytes = static_cast<size_t>(rgbPitch) * format.height;
    if (!cuda(cu.cuMemAlloc(&yuv, layout.frameBytes), "cuMemAlloc", err) ||
        !cuda(cu.cuMemAlloc(&rgb[0], rgbBytes), "cuMemAlloc", err) ||
        !cuda(cu.cuMemAlloc(&rgb[1], rgbBytes), "cuMemAlloc", err) ||
        !cuda(cu.cuMemAlloc(&rgbOut, rgbBytes), "cuMemAlloc", err) ||
        !wrap(image[0], rgb[0], err) || !wrap(image[1], rgb[1], err) || !wrap(imageOut, rgbOut, err))
      return false;

    // One frame of nothing at the end: what is only set up at the first run is
    // paid for here and not by the film.
    return nv(vfx.CreateEffect(kFxVideoFrameGeneration, &effect), "NvVFX_CreateEffect", err) &&
           nv(vfx.SetCudaStream(effect, NVVFX_CUDA_STREAM, stream), "CudaStream", err) && bindPair(err) &&
           nv(vfx.SetImage(effect, NVVFX_OUTPUT_IMAGE_0, imageOut.get()), "DstImage0", err) &&
           nv(vfx.SetU32(effect, kParamInputWidth, format.width), "InputWidth", err) &&
           nv(vfx.SetU32(effect, kParamInputHeight, format.height), "InputHeight", err) &&
           nv(vfx.SetU32(effect, kParamMode, 1), "Mode", err) &&
           nv(vfx.SetU32(effect, kParamAutoShotDetect, 1), "AutomaticShotChangeDetectionEnabled", err) &&
           nv(vfx.Load(effect), "NvVFX_Load", err) && make(vfg::kBoth, 2, 1, 1, false, err);
  }

  bool wrap(Image& im, CUdeviceptr p, std::string& err) {
    return nv(vfx.ImageInit(im.get(), format.width, format.height, static_cast<int>(rgbPitch), reinterpret_cast<void*>(p),
                            ten ? kNvcvRgb10A2 : NVCV_RGBA, ten ? kNvcvP32 : NVCV_U8, NVCV_CHUNKY, NVCV_CUDA),
              "NvCVImage_Init", err);
  }

  bool bindPair(std::string& err) {
    return nv(vfx.SetImage(effect, NVVFX_INPUT_IMAGE_0, image[first].get()), "SrcImage0", err) &&
           nv(vfx.SetImage(effect, NVVFX_INPUT_IMAGE_1, image[first ^ 1].get()), "SrcImage1", err);
  }

  bool upload(uint64_t from, CUdeviceptr to, const ColorParams& cp, std::string& err) {
    return cuda(cu.cuMemcpyHtoDAsync(yuv, base + from, layout.frameBytes, stream), "upload", err) &&
           launchYuvToRgb(yuv, to, cp, err);
  }

  bool make(uint32_t what, uint32_t multi, uint32_t index, uint32_t matrix, bool fullRange, std::string& err) {
    const ColorParams cp = makeColorParams(format.bits, matrix, fullRange);
    if (what == vfg::kBoth && !upload(layout.frameA, rgb[first], cp, err)) return false;
    if (what == vfg::kNext) {
      first ^= 1;
      if (!bindPair(err)) return false;
    }
    if (what != vfg::kNone && !upload(layout.frameB, rgb[first ^ 1], cp, err)) return false;

    return nv(vfx.SetU32(effect, kParamFrameMultiplier, multi), "FrameMultiplier", err) &&
           nv(vfx.SetU32(effect, kParamFrameIndex, index), "FrameIndex", err) &&
           nv(vfx.SetU32(effect, kParamShotChange, 0), "ShotChange", err) &&
           nv(vfx.Run(effect, 1), "NvVFX_Run", err) && launchRgbToYuv(rgbOut, yuv, cp, err) &&
           cuda(cu.cuMemcpyDtoHAsync(base + layout.frameOut, yuv, layout.frameBytes, stream), "download", err) &&
           cuda(cu.cuStreamSynchronize(stream), "cuStreamSynchronize", err);
  }

  bool launchYuvToRgb(CUdeviceptr srcYuv, CUdeviceptr dstRgb, const ColorParams& cp, std::string& err) {
    uint64_t yPtr = srcYuv;
    uint64_t uPtr = srcYuv + layout.yBytes;
    uint64_t vPtr = uPtr + layout.uvBytes;
    uint64_t dstPtr = dstRgb;
    uint32_t W = format.width, H = format.height, cW = W >> format.subW, cH = H >> format.subH;
    uint32_t ySt = static_cast<uint32_t>(layout.yStride), uvSt = static_cast<uint32_t>(layout.uvStride);
    uint32_t sW = format.subW, sH = format.subH, b = format.bytes, i10 = ten, pitch = rgbPitch;
    float yOff = cp.yOff, yInv = cp.yInv, cOff = cp.cOff, cInv = cp.cInv;
    float mRV = cp.mRV, mGU = cp.mGU, mGV = cp.mGV, mBU = cp.mBU;
    void* params[] = {
        &yPtr, &uPtr, &vPtr, &dstPtr, &W, &H, &cW, &cH, &ySt, &uvSt, &sW, &sH, &b, &i10,
        &yOff, &yInv, &cOff, &cInv, &mRV, &mGU, &mGV, &mBU, &pitch,
    };
    const unsigned gx = (W + 15) / 16;
    const unsigned gy = (H + 15) / 16;
    CUresult cr = cu.cuLaunchKernel(fnYuvToRgb, gx, gy, 1, 16, 16, 1, 0, stream, params, nullptr);
    if (cr != kCudaSuccess) {
      err = "cuLaunchKernel(yuv_to_rgb) failed: " + std::to_string(cr);
      return false;
    }
    return true;
  }

  bool launchRgbToYuv(CUdeviceptr srcRgb, CUdeviceptr dstYuv, const ColorParams& cp, std::string& err) {
    uint64_t srcPtr = srcRgb;
    uint64_t yPtr = dstYuv;
    uint64_t uPtr = dstYuv + layout.yBytes;
    uint64_t vPtr = uPtr + layout.uvBytes;
    uint32_t W = format.width, H = format.height, cW = W >> format.subW, cH = H >> format.subH;
    uint32_t pitch = rgbPitch, ySt = static_cast<uint32_t>(layout.yStride), uvSt = static_cast<uint32_t>(layout.uvStride);
    uint32_t sW = format.subW, sH = format.subH, b = format.bytes, i10 = ten;
    float maxVal = cp.maxVal, yOff = cp.yOff, yGain = cp.yGain, cOff = cp.cOff, cGain = cp.cGain;
    float kr = cp.kr, kg = cp.kg, kb = cp.kb, uDen = cp.uDenInv, vDen = cp.vDenInv;

    void* paramsY[] = {
        &srcPtr, &yPtr, &W, &H, &pitch, &ySt, &b, &i10, &maxVal, &yOff, &yGain, &kr, &kg, &kb,
    };
    CUresult cr = cu.cuLaunchKernel(fnRgbToY, (W + 15) / 16, (H + 15) / 16, 1, 16, 16, 1, 0,
                                    stream, paramsY, nullptr);
    if (cr != kCudaSuccess) {
      err = "cuLaunchKernel(rgb_to_yuv_y) failed: " + std::to_string(cr);
      return false;
    }

    void* paramsUv[] = {
        &srcPtr, &uPtr, &vPtr, &W, &H, &cW, &cH, &pitch, &uvSt, &sW, &sH, &b, &i10,
        &maxVal, &cOff, &cGain, &kr, &kg, &kb, &uDen, &vDen,
    };
    cr = cu.cuLaunchKernel(fnRgbToUv, (cW + 15) / 16, (cH + 15) / 16, 1, 16, 16, 1, 0,
                           stream, paramsUv, nullptr);
    if (cr != kCudaSuccess) {
      err = "cuLaunchKernel(rgb_to_yuv_uv) failed: " + std::to_string(cr);
      return false;
    }
    return true;
  }

};

} // namespace

// vfg-worker.exe <section> <request event> <reply event> <folder of NVIDIA's libraries>
int WINAPI wWinMain(HINSTANCE, HINSTANCE, PWSTR, int) {
  if (__argc != 5) return 2;
  auto handle = [](const wchar_t* s) { return reinterpret_cast<HANDLE>(static_cast<uintptr_t>(_wcstoui64(s, nullptr, 10))); };
  HANDLE section = handle(__wargv[1]), request = handle(__wargv[2]), reply = handle(__wargv[3]);
  // A crash ends the process and shows no dialog; the player goes on without.
  SetErrorMode(SEM_FAILCRITICALERRORS | SEM_NOGPFAULTERRORBOX | SEM_NOOPENFILEERRORBOX);

  auto* base = static_cast<uint8_t*>(MapViewOfFile(section, FILE_MAP_ALL_ACCESS, 0, 0, 0));
  if (!base) return 3;
  auto& h = *reinterpret_cast<vfg::Header*>(base);
  if (h.magic != vfg::kMagic) return 4;

  Worker worker(base, h.format);
  bool ready = false;
  while (WaitForSingleObject(request, INFINITE) == WAIT_OBJECT_0) {
    std::string err;
    bool ok = false;
    if (h.command == vfg::kInit && !ready) {
      ok = ready = worker.init(__wargv[4], err);
    } else if (h.command == vfg::kGenerate && ready && h.multi >= 2 && h.multi <= 8 && h.index >= 1 && h.index < h.multi) {
      ok = worker.make(h.upload, h.multi, h.index, h.matrix, h.fullRange != 0, err);
    } else {
      err = "bad request";
    }
    if (!ok) lstrcpynA(h.error, err.c_str(), sizeof(h.error));
    h.status = ok ? 0 : -1;
    SetEvent(reply);
  }
  return 5;
}
