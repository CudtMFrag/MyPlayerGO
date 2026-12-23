param(
    # The BD-J runtime folder (libbluray-j2se-*.jar and jre\). Default: the
    # portable folder's downloaded copy, else its old runtime\bdj.
    [string]$BdjSource = '',
    # A folder with Anime4K's shaders (画面增强), or 'download' (the official
    # release, checked against its pinned SHA-256). Default: the portable
    # folder's downloaded copy, else 'download'.
    [string]$Anime4KSource = '',
    # NVIDIA AI 插帧's folder. Default: dist\nvidia-interp, which
    # build-nvidia-interp.ps1 makes.
    [string]$NvidiaSource = '',
    # 网盘's folder. Default: dist\cloud-drives, which build-cloud-drives.ps1
    # makes.
    [string]$CloudSource = '',
    # LAPSE release folders grouped by OS/architecture, prepared by build-subtitle-sync.ps1.
    [string]$LapseSource = '',
    # Build only these packages (ids such as ext-bdj-menu); the others keep
    # their entry in the existing manifest.
    [string[]]$Only = @(),
    # Publish a package at a version of its own: 'ext-bdj-menu=1.5.2'.
    [string[]]$SetVersion = @(),
    # The oldest app version the built packages need (empty: any).
    [string]$MinApp = '',
    [string]$Out = ''
)
# Builds the extension catalogue into dist\extensions: one zip per package
# (蓝光菜单, 画面增强, HDR 分析, NVIDIA AI 插帧, 网盘) and extensions.json, the
# assets of the "extensions" release (see scripts\README.md). Nothing is
# uploaded.
$ErrorActionPreference = 'Stop'
$Root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
Set-Location $Root
if (Test-Path "$Root\.tools\go\bin\go.exe") { $env:PATH = "$Root\.tools\go\bin;$env:PATH" }
$env:CGO_ENABLED = '0'

$Portable = Join-Path $Root 'dist\MyPlayerGO-Portable'
if (-not $Out) { $Out = Join-Path $Root 'dist\extensions' }
if (-not $BdjSource) {
    $BdjSource = @((Join-Path $Portable 'data\extensions\bdj'), (Join-Path $Portable 'runtime\bdj')) |
        Where-Object { Test-Path -LiteralPath (Join-Path $_ 'jre\bin\server\jvm.dll') } | Select-Object -First 1
}
if (-not $Anime4KSource) {
    $Anime4KSource = Join-Path $Portable 'data\extensions\anime4k'
    if (-not (Test-Path -LiteralPath (Join-Path $Anime4KSource 'Anime4K_Clamp_Highlights.glsl'))) { $Anime4KSource = 'download' }
}

if (-not $CloudSource) { $CloudSource = Join-Path $Root 'dist\cloud-drives' }
if (-not $NvidiaSource) { $NvidiaSource = Join-Path $Root 'dist\nvidia-interp' }

$ArgsList = @('run', './build/tools/extpack', '-out', $Out, '-anime4k', $Anime4KSource, '-nvidia', $NvidiaSource, '-cloud', $CloudSource)
if ($LapseSource) { $ArgsList += @('-lapse', $LapseSource) }
if ($BdjSource) { $ArgsList += @('-bdj', $BdjSource) }
if ($Only.Count -gt 0) { $ArgsList += @('-only', ($Only -join ',')) }
foreach ($v in $SetVersion) { $ArgsList += @('-v', $v) }
if ($MinApp) { $ArgsList += @('-min-app', $MinApp) }

Write-Host "BD-J runtime: $(if ($BdjSource) { $BdjSource } else { '(not found: pass -BdjSource)' })"
Write-Host "Anime4K:      $Anime4KSource"
Write-Host "NVIDIA:       $NvidiaSource"
& go @ArgsList
if ($LASTEXITCODE -ne 0) { throw 'extpack failed' }
Get-ChildItem -LiteralPath $Out | Format-Table Name, @{ n = 'MB'; e = { [math]::Round($_.Length / 1MB, 1) } } -AutoSize
