param(
    # llvm-mingw's compiler for 64-bit Windows.
    [string]$ClangXX = 'x86_64-w64-mingw32-clang++',
    [string]$Out = ''
)
# Builds vsvfx.dll and vfg-worker.exe (NVIDIA AI 插帧) into -Out, by default
# dist\vsvfx. The public headers of NVIDIA's Video Effects SDK and of
# VapourSynth are downloaded into its include folder.
$ErrorActionPreference = 'Stop'
if (-not $Out) { $Out = Join-Path $PSScriptRoot '..\..\..\dist\vsvfx' }
$Headers = @{
    nvvfx       = @('https://raw.githubusercontent.com/NVIDIA-Maxine/Maxine-VFX-SDK/master/nvvfx/include', 'nvCVImage.h', 'nvCVStatus.h', 'nvVideoEffects.h')
    vapoursynth = @('https://raw.githubusercontent.com/vapoursynth/vapoursynth/R82/include', 'VapourSynth4.h', 'VSHelper4.h', 'VSConstants4.h')
}
foreach ($dir in $Headers.Keys) {
    $to = Join-Path $Out "include\$dir"
    New-Item -ItemType Directory -Force -Path $to | Out-Null
    $from, $names = $Headers[$dir]
    foreach ($n in $names) {
        if (Test-Path -LiteralPath "$to\$n") { continue }
        curl.exe -fsSL "$from/$n" -o "$to\$n"
        if ($LASTEXITCODE -ne 0) { throw "download failed: $from/$n" }
    }
}
$Flags = @('-O2', '-s', '-std=c++17', '-Wall', '-Wextra', "-I$Out", '-static', '-municode')
& $ClangXX @Flags -mwindows "$PSScriptRoot\vfg_worker.cpp" -o "$Out\vfg-worker.exe"
if ($LASTEXITCODE -ne 0) { throw 'vfg-worker.exe failed' }
& $ClangXX @Flags -shared "$PSScriptRoot\vsvfx_plugin.cpp" -o "$Out\vsvfx.dll"
if ($LASTEXITCODE -ne 0) { throw 'vsvfx.dll failed' }
Get-ChildItem -LiteralPath $Out -File | Format-Table Name, Length -AutoSize
