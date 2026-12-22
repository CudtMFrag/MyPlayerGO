// SPDX-License-Identifier: MIT
// Clean-room PTX 7.0 kernels for planar YUV <-> packed RGBA8 / RGB10A2 conversion
// on NVIDIA GPUs via the CUDA Driver API (nvcuda.dll).
// Operates in code-value domain so SDR gamma and HDR10 PQ transfer values pass
// through intact.
#pragma once

namespace vfg_ptx {

// Three kernels:
// 1) yuv_to_rgb(u64 yPtr, u64 uPtr, u64 vPtr, u64 dstPtr,
//               u32 W, u32 H, u32 cW, u32 cH, u32 yStride, u32 uvStride,
//               u32 subW, u32 subH, u32 bytesPerSample, u32 is10Bit,
//               f32 yOff, f32 yInvScale, f32 cOff, f32 cInvScale,
//               f32 mRV, f32 mGU, f32 mGV, f32 mBU, u32 dstPitchBytes)
//
// 2) rgb_to_yuv_y(u64 srcPtr, u64 yPtr,
//                 u32 W, u32 H, u32 srcPitchBytes, u32 yStride,
//                 u32 bytesPerSample, u32 is10Bit, f32 maxVal,
//                 f32 yOff, f32 yGain, f32 kr, f32 kg, f32 kb)
//
// 3) rgb_to_yuv_uv(u64 srcPtr, u64 uPtr, u64 vPtr,
//                  u32 W, u32 H, u32 cW, u32 cH, u32 srcPitchBytes, u32 uvStride,
//                  u32 subW, u32 subH, u32 bytesPerSample, u32 is10Bit, f32 maxVal,
//                  f32 cOff, f32 cGain, f32 kr, f32 kg, f32 kb,
//                  f32 uDenomInv, f32 vDenomInv)
//
// Packed formats:
// - 8-bit  (is10Bit == 0): RGBA8   R[7:0] G[15:8] B[23:16] A[31:24]=255
// - 10-bit (is10Bit != 0): RGB10A2 R[9:0] G[19:10] B[29:20] A[31:30]=3

inline constexpr const char* kYuvPtxSource = R"PTX(
.version 7.0
.target sm_75
.address_size 64

.visible .entry yuv_to_rgb(
    .param .u64 p_y,
    .param .u64 p_u,
    .param .u64 p_v,
    .param .u64 p_dst,
    .param .u32 p_W,
    .param .u32 p_H,
    .param .u32 p_cW,
    .param .u32 p_cH,
    .param .u32 p_yStride,
    .param .u32 p_uvStride,
    .param .u32 p_subW,
    .param .u32 p_subH,
    .param .u32 p_bps,
    .param .u32 p_is10,
    .param .f32 p_yOff,
    .param .f32 p_yInv,
    .param .f32 p_cOff,
    .param .f32 p_cInv,
    .param .f32 p_mRV,
    .param .f32 p_mGU,
    .param .f32 p_mGV,
    .param .f32 p_mBU,
    .param .u32 p_dstPitch
) {
    .reg .pred %p<6>;
    .reg .u32  %r<40>;
    .reg .u64  %rd<16>;
    .reg .f32  %f<30>;

    mov.u32 %r0, %ctaid.x;
    mov.u32 %r1, %ntid.x;
    mov.u32 %r2, %tid.x;
    mad.lo.u32 %r3, %r0, %r1, %r2; // x

    mov.u32 %r4, %ctaid.y;
    mov.u32 %r5, %ntid.y;
    mov.u32 %r6, %tid.y;
    mad.lo.u32 %r7, %r4, %r5, %r6; // y

    ld.param.u32 %r8, [p_W];
    ld.param.u32 %r9, [p_H];
    setp.ge.u32 %p0, %r3, %r8;
    setp.ge.u32 %p1, %r7, %r9;
    or.pred %p0, %p0, %p1;
    @%p0 bra EXIT;

    ld.param.u64 %rd0, [p_y];
    ld.param.u64 %rd1, [p_u];
    ld.param.u64 %rd2, [p_v];
    ld.param.u64 %rd3, [p_dst];
    ld.param.u32 %r10, [p_cW];
    ld.param.u32 %r11, [p_cH];
    ld.param.u32 %r12, [p_yStride];
    ld.param.u32 %r13, [p_uvStride];
    ld.param.u32 %r14, [p_subW];
    ld.param.u32 %r15, [p_subH];
    ld.param.u32 %r16, [p_bps];
    ld.param.u32 %r17, [p_is10];
    ld.param.u32 %r18, [p_dstPitch];

    // cx = min(x >> subW, cW - 1), cy = min(y >> subH, cH - 1)
    shr.u32 %r19, %r3, %r14;
    shr.u32 %r20, %r7, %r15;
    sub.u32 %r21, %r10, 1;
    sub.u32 %r22, %r11, 1;
    min.u32 %r19, %r19, %r21;
    min.u32 %r20, %r20, %r22;

    // Offsets: yByteOff = y * yStride + x * bps
    mul.wide.u32 %rd4, %r7, %r12;
    mul.wide.u32 %rd5, %r3, %r16;
    add.u64 %rd4, %rd4, %rd5;
    add.u64 %rd4, %rd0, %rd4;

    // uvByteOff = cy * uvStride + cx * bps
    mul.wide.u32 %rd6, %r20, %r13;
    mul.wide.u32 %rd7, %r19, %r16;
    add.u64 %rd6, %rd6, %rd7;
    add.u64 %rd8, %rd1, %rd6; // uAddr
    add.u64 %rd9, %rd2, %rd6; // vAddr

    setp.eq.u32 %p2, %r16, 1;
    @%p2 bra LOAD_U8;

    ld.global.u16 %r23, [%rd4];
    ld.global.u16 %r24, [%rd8];
    ld.global.u16 %r25, [%rd9];
    bra LOAD_DONE;

LOAD_U8:
    ld.global.u8 %r23, [%rd4];
    ld.global.u8 %r24, [%rd8];
    ld.global.u8 %r25, [%rd9];

LOAD_DONE:
    cvt.rn.f32.u32 %f0, %r23; // Y
    cvt.rn.f32.u32 %f1, %r24; // U
    cvt.rn.f32.u32 %f2, %r25; // V

    ld.param.f32 %f3, [p_yOff];
    ld.param.f32 %f4, [p_yInv];
    ld.param.f32 %f5, [p_cOff];
    ld.param.f32 %f6, [p_cInv];
    ld.param.f32 %f7, [p_mRV];
    ld.param.f32 %f8, [p_mGU];
    ld.param.f32 %f9, [p_mGV];
    ld.param.f32 %f10, [p_mBU];

    sub.f32 %f11, %f0, %f3;
    mul.f32 %f11, %f11, %f4; // yn

    sub.f32 %f12, %f1, %f5;
    mul.f32 %f12, %f12, %f6; // un

    sub.f32 %f13, %f2, %f5;
    mul.f32 %f13, %f13, %f6; // vn

    // R = clamp(yn + mRV * vn, 0, 1)
    fma.rn.f32 %f14, %f7, %f13, %f11;
    max.f32 %f14, %f14, 0F00000000;
    min.f32 %f14, %f14, 0F3f800000;

    // G = clamp(yn + mGU * un + mGV * vn, 0, 1)
    fma.rn.f32 %f15, %f8, %f12, %f11;
    fma.rn.f32 %f15, %f9, %f13, %f15;
    max.f32 %f15, %f15, 0F00000000;
    min.f32 %f15, %f15, 0F3f800000;

    // B = clamp(yn + mBU * un, 0, 1)
    fma.rn.f32 %f16, %f10, %f12, %f11;
    max.f32 %f16, %f16, 0F00000000;
    min.f32 %f16, %f16, 0F3f800000;

    // Destination address: dst + y * dstPitch + x * 4
    mul.wide.u32 %rd10, %r7, %r18;
    shl.b32 %r26, %r3, 2;
    cvt.u64.u32 %rd11, %r26;
    add.u64 %rd10, %rd10, %rd11;
    add.u64 %rd10, %rd3, %rd10;

    setp.ne.u32 %p3, %r17, 0;
    @%p3 bra PACK_10;

    // Pack RGBA8: r | (g << 8) | (b << 16) | (0xff << 24)
    mul.f32 %f14, %f14, 0F437f0000;
    mul.f32 %f15, %f15, 0F437f0000;
    mul.f32 %f16, %f16, 0F437f0000;
    cvt.rni.u32.f32 %r27, %f14;
    cvt.rni.u32.f32 %r28, %f15;
    cvt.rni.u32.f32 %r29, %f16;
    shl.b32 %r28, %r28, 8;
    shl.b32 %r29, %r29, 16;
    or.b32 %r30, %r27, %r28;
    or.b32 %r30, %r30, %r29;
    or.b32 %r30, %r30, 0xff000000;
    st.global.u32 [%rd10], %r30;
    bra EXIT;

PACK_10:
    // Pack RGB10A2: R[9:0] | G[19:10] | B[29:20] | 3<<30
    mul.f32 %f14, %f14, 0F447fc000;
    mul.f32 %f15, %f15, 0F447fc000;
    mul.f32 %f16, %f16, 0F447fc000;
    cvt.rni.u32.f32 %r27, %f14;
    cvt.rni.u32.f32 %r28, %f15;
    cvt.rni.u32.f32 %r29, %f16;
    shl.b32 %r28, %r28, 10;
    shl.b32 %r29, %r29, 20;
    or.b32 %r30, %r27, %r28;
    or.b32 %r30, %r30, %r29;
    or.b32 %r30, %r30, 0xc0000000;
    st.global.u32 [%rd10], %r30;

EXIT:
    ret;
}

.visible .entry rgb_to_yuv_y(
    .param .u64 p_src,
    .param .u64 p_y,
    .param .u32 p_W,
    .param .u32 p_H,
    .param .u32 p_srcPitch,
    .param .u32 p_yStride,
    .param .u32 p_bps,
    .param .u32 p_is10,
    .param .f32 p_maxVal,
    .param .f32 p_yOff,
    .param .f32 p_yGain,
    .param .f32 p_kr,
    .param .f32 p_kg,
    .param .f32 p_kb
) {
    .reg .pred %p<5>;
    .reg .u32  %r<24>;
    .reg .u64  %rd<8>;
    .reg .f32  %f<18>;

    mov.u32 %r0, %ctaid.x;
    mov.u32 %r1, %ntid.x;
    mov.u32 %r2, %tid.x;
    mad.lo.u32 %r3, %r0, %r1, %r2; // x

    mov.u32 %r4, %ctaid.y;
    mov.u32 %r5, %ntid.y;
    mov.u32 %r6, %tid.y;
    mad.lo.u32 %r7, %r4, %r5, %r6; // y

    ld.param.u32 %r8, [p_W];
    ld.param.u32 %r9, [p_H];
    setp.ge.u32 %p0, %r3, %r8;
    setp.ge.u32 %p1, %r7, %r9;
    or.pred %p0, %p0, %p1;
    @%p0 bra EXIT_Y;

    ld.param.u64 %rd0, [p_src];
    ld.param.u64 %rd1, [p_y];
    ld.param.u32 %r10, [p_srcPitch];
    ld.param.u32 %r11, [p_yStride];
    ld.param.u32 %r12, [p_bps];
    ld.param.u32 %r13, [p_is10];

    mul.wide.u32 %rd2, %r7, %r10;
    shl.b32 %r14, %r3, 2;
    cvt.u64.u32 %rd3, %r14;
    add.u64 %rd2, %rd2, %rd3;
    add.u64 %rd2, %rd0, %rd2;
    ld.global.u32 %r15, [%rd2];

    setp.ne.u32 %p2, %r13, 0;
    @%p2 bra UNPACK10_Y;

    and.b32 %r16, %r15, 0xff;
    shr.u32 %r17, %r15, 8;
    and.b32 %r17, %r17, 0xff;
    shr.u32 %r18, %r15, 16;
    and.b32 %r18, %r18, 0xff;
    cvt.rn.f32.u32 %f0, %r16;
    cvt.rn.f32.u32 %f1, %r17;
    cvt.rn.f32.u32 %f2, %r18;
    mov.f32 %f3, 0F3b808081; // 1.0f / 255.0f
    mul.f32 %f0, %f0, %f3;
    mul.f32 %f1, %f1, %f3;
    mul.f32 %f2, %f2, %f3;
    bra COMPUTE_Y;

UNPACK10_Y:
    and.b32 %r16, %r15, 0x3ff;
    shr.u32 %r17, %r15, 10;
    and.b32 %r17, %r17, 0x3ff;
    shr.u32 %r18, %r15, 20;
    and.b32 %r18, %r18, 0x3ff;
    cvt.rn.f32.u32 %f0, %r16;
    cvt.rn.f32.u32 %f1, %r17;
    cvt.rn.f32.u32 %f2, %r18;
    mov.f32 %f3, 0F3a802008; // 1.0f / 1023.0f
    mul.f32 %f0, %f0, %f3;
    mul.f32 %f1, %f1, %f3;
    mul.f32 %f2, %f2, %f3;

COMPUTE_Y:
    ld.param.f32 %f4, [p_kr];
    ld.param.f32 %f5, [p_kg];
    ld.param.f32 %f6, [p_kb];
    ld.param.f32 %f7, [p_yGain];
    ld.param.f32 %f8, [p_yOff];
    ld.param.f32 %f9, [p_maxVal];

    mul.f32 %f10, %f4, %f0;
    fma.rn.f32 %f10, %f5, %f1, %f10;
    fma.rn.f32 %f10, %f6, %f2, %f10; // yn
    fma.rn.f32 %f10, %f10, %f7, %f8;
    max.f32 %f10, %f10, 0F00000000;
    min.f32 %f10, %f10, %f9;
    cvt.rni.u32.f32 %r19, %f10;

    mul.wide.u32 %rd4, %r7, %r11;
    mul.wide.u32 %rd5, %r3, %r12;
    add.u64 %rd4, %rd4, %rd5;
    add.u64 %rd4, %rd1, %rd4;

    setp.eq.u32 %p3, %r12, 1;
    @%p3 bra STORE_U8_Y;
    st.global.u16 [%rd4], %r19;
    bra EXIT_Y;
STORE_U8_Y:
    st.global.u8 [%rd4], %r19;
EXIT_Y:
    ret;
}

.visible .entry rgb_to_yuv_uv(
    .param .u64 p_src,
    .param .u64 p_u,
    .param .u64 p_v,
    .param .u32 p_W,
    .param .u32 p_H,
    .param .u32 p_cW,
    .param .u32 p_cH,
    .param .u32 p_srcPitch,
    .param .u32 p_uvStride,
    .param .u32 p_subW,
    .param .u32 p_subH,
    .param .u32 p_bps,
    .param .u32 p_is10,
    .param .f32 p_maxVal,
    .param .f32 p_cOff,
    .param .f32 p_cGain,
    .param .f32 p_kr,
    .param .f32 p_kg,
    .param .f32 p_kb,
    .param .f32 p_uDenInv,
    .param .f32 p_vDenInv
) {
    .reg .pred %p<8>;
    .reg .u32  %r<36>;
    .reg .u64  %rd<12>;
    .reg .f32  %f<28>;

    mov.u32 %r0, %ctaid.x;
    mov.u32 %r1, %ntid.x;
    mov.u32 %r2, %tid.x;
    mad.lo.u32 %r3, %r0, %r1, %r2; // cx

    mov.u32 %r4, %ctaid.y;
    mov.u32 %r5, %ntid.y;
    mov.u32 %r6, %tid.y;
    mad.lo.u32 %r7, %r4, %r5, %r6; // cy

    ld.param.u32 %r8, [p_cW];
    ld.param.u32 %r9, [p_cH];
    setp.ge.u32 %p0, %r3, %r8;
    setp.ge.u32 %p1, %r7, %r9;
    or.pred %p0, %p0, %p1;
    @%p0 bra EXIT_UV;

    ld.param.u64 %rd0, [p_src];
    ld.param.u64 %rd1, [p_u];
    ld.param.u64 %rd2, [p_v];
    ld.param.u32 %r10, [p_W];
    ld.param.u32 %r11, [p_H];
    ld.param.u32 %r12, [p_srcPitch];
    ld.param.u32 %r13, [p_uvStride];
    ld.param.u32 %r14, [p_subW];
    ld.param.u32 %r15, [p_subH];
    ld.param.u32 %r16, [p_bps];
    ld.param.u32 %r17, [p_is10];

    // Base luma coordinates x0 = cx << subW, y0 = cy << subH
    shl.b32 %r18, %r3, %r14;
    shl.b32 %r19, %r7, %r15;
    mov.u32 %r20, 1;
    shl.b32 %r21, %r20, %r14; // nx = 1 or 2
    shl.b32 %r22, %r20, %r15; // ny = 1 or 2
    sub.u32 %r23, %r10, 1;    // W - 1
    sub.u32 %r24, %r11, 1;    // H - 1

    mov.f32 %f0, 0F00000000; // sumR
    mov.f32 %f1, 0F00000000; // sumG
    mov.f32 %f2, 0F00000000; // sumB
    mov.f32 %f3, 0F00000000; // cnt

    mov.u32 %r25, 0; // dy = 0
LOOP_Y:
    setp.ge.u32 %p2, %r25, %r22;
    @%p2 bra LOOP_DONE;
    add.u32 %r26, %r19, %r25;
    min.u32 %r26, %r26, %r24; // py

    mov.u32 %r27, 0; // dx = 0
LOOP_X:
    setp.ge.u32 %p3, %r27, %r21;
    @%p3 bra NEXT_Y;
    add.u32 %r28, %r18, %r27;
    min.u32 %r28, %r28, %r23; // px

    mul.wide.u32 %rd3, %r26, %r12;
    shl.b32 %r29, %r28, 2;
    cvt.u64.u32 %rd4, %r29;
    add.u64 %rd3, %rd3, %rd4;
    add.u64 %rd3, %rd0, %rd3;
    ld.global.u32 %r30, [%rd3];

    setp.ne.u32 %p4, %r17, 0;
    @%p4 bra UNPACK10_UV;

    and.b32 %r31, %r30, 0xff;
    shr.u32 %r32, %r30, 8;
    and.b32 %r32, %r32, 0xff;
    shr.u32 %r33, %r30, 16;
    and.b32 %r33, %r33, 0xff;
    cvt.rn.f32.u32 %f4, %r31;
    cvt.rn.f32.u32 %f5, %r32;
    cvt.rn.f32.u32 %f6, %r33;
    mov.f32 %f7, 0F3b808081; // 1/255
    bra ACCUM_UV;

UNPACK10_UV:
    and.b32 %r31, %r30, 0x3ff;
    shr.u32 %r32, %r30, 10;
    and.b32 %r32, %r32, 0x3ff;
    shr.u32 %r33, %r30, 20;
    and.b32 %r33, %r33, 0x3ff;
    cvt.rn.f32.u32 %f4, %r31;
    cvt.rn.f32.u32 %f5, %r32;
    cvt.rn.f32.u32 %f6, %r33;
    mov.f32 %f7, 0F3a802008; // 1/1023

ACCUM_UV:
    fma.rn.f32 %f0, %f4, %f7, %f0;
    fma.rn.f32 %f1, %f5, %f7, %f1;
    fma.rn.f32 %f2, %f6, %f7, %f2;
    add.f32 %f3, %f3, 0F3f800000;

    add.u32 %r27, %r27, 1;
    bra LOOP_X;

NEXT_Y:
    add.u32 %r25, %r25, 1;
    bra LOOP_Y;

LOOP_DONE:
    rcp.rn.f32 %f8, %f3;
    mul.f32 %f0, %f0, %f8; // avgR
    mul.f32 %f1, %f1, %f8; // avgG
    mul.f32 %f2, %f2, %f8; // avgB

    ld.param.f32 %f9,  [p_kr];
    ld.param.f32 %f10, [p_kg];
    ld.param.f32 %f11, [p_kb];
    ld.param.f32 %f12, [p_uDenInv];
    ld.param.f32 %f13, [p_vDenInv];
    ld.param.f32 %f14, [p_cGain];
    ld.param.f32 %f15, [p_cOff];
    ld.param.f32 %f16, [p_maxVal];

    // yn = kr*R + kg*G + kb*B
    mul.f32 %f17, %f9, %f0;
    fma.rn.f32 %f17, %f10, %f1, %f17;
    fma.rn.f32 %f17, %f11, %f2, %f17;

    // un = (B - yn) * uDenInv, vn = (R - yn) * vDenInv
    sub.f32 %f18, %f2, %f17;
    mul.f32 %f18, %f18, %f12;
    sub.f32 %f19, %f0, %f17;
    mul.f32 %f19, %f19, %f13;

    fma.rn.f32 %f18, %f18, %f14, %f15;
    fma.rn.f32 %f19, %f19, %f14, %f15;
    max.f32 %f18, %f18, 0F00000000;
    min.f32 %f18, %f18, %f16;
    max.f32 %f19, %f19, 0F00000000;
    min.f32 %f19, %f19, %f16;

    cvt.rni.u32.f32 %r34, %f18; // U
    cvt.rni.u32.f32 %r35, %f19; // V

    mul.wide.u32 %rd5, %r7, %r13;
    mul.wide.u32 %rd6, %r3, %r16;
    add.u64 %rd5, %rd5, %rd6;
    add.u64 %rd7, %rd1, %rd5;
    add.u64 %rd8, %rd2, %rd5;

    setp.eq.u32 %p5, %r16, 1;
    @%p5 bra STORE_U8_UV;
    st.global.u16 [%rd7], %r34;
    st.global.u16 [%rd8], %r35;
    bra EXIT_UV;

STORE_U8_UV:
    st.global.u8 [%rd7], %r34;
    st.global.u8 [%rd8], %r35;

EXIT_UV:
    ret;
}
)PTX";

} // namespace vfg_ptx
