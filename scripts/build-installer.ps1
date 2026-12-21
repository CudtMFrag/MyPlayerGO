param(
    # ISCC.exe of Inno Setup 7 (found in .tools\InnoSetup or the usual install folders otherwise).
    [string]$Compiler = '',
    # Where mpv and MediaInfo are taken from (they are not in git). The
    # extensions (BD-J runtime, Anime4K) are not bundled: see build-extensions.ps1.
    [string]$RuntimeSource = '',
    # Overrides VERSION (test builds of a fake newer release).
    [string]$Version = '',
    [switch]$SkipFrontend,
    [switch]$SkipTests
)
# Builds dist\MyPlayerGO-<version>-windows-x64-setup.exe: the installer is also the
# update payload (the app downloads it from the GitHub release, checks it
# against the SHA-256 GitHub records for the asset, and runs it silently).
# See scripts\README.md.
$ErrorActionPreference = 'Stop'
$Root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
Set-Location $Root

if (-not $Version) { $Version = (Get-Content -Raw (Join-Path $Root 'VERSION')).Trim() }
if ($Version -notmatch '^\d+\.\d+\.\d+(-[0-9A-Za-z.]+)?$') { throw "VERSION must be x.y.z or x.y.z-pre, got '$Version'" }
$Numeric = $Version -replace '-.*$', ''

if (-not $Compiler) {
    $Compiler = @(
        (Join-Path $Root '.tools\InnoSetup\ISCC.exe'),
        (Join-Path $env:LOCALAPPDATA 'Programs\Inno Setup 7\ISCC.exe'),
        (Join-Path $env:ProgramFiles 'Inno Setup 7\ISCC.exe'),
        (Join-Path ${env:ProgramFiles(x86)} 'Inno Setup 7\ISCC.exe')
    ) | Where-Object { Test-Path -LiteralPath $_ } | Select-Object -First 1
}
if (-not $Compiler -or -not (Test-Path -LiteralPath $Compiler)) { throw 'Inno Setup 7 not found: install it (https://jrsoftware.org/isdl.php) or pass -Compiler <path to ISCC.exe>.' }

if (-not $RuntimeSource) { $RuntimeSource = Join-Path $Root 'dist\MyPlayerGO-Portable\runtime' }
# mpv: the local copy in $RuntimeSource, else the one build\mpv\runtime.json
# pins (the "mpv-runtime" release), downloaded and checked once.
$Pin = Get-Content -Raw (Join-Path $Root 'build\mpv\runtime.json') | ConvertFrom-Json
$MpvSource = Join-Path $RuntimeSource 'mpv'
if (-not (Test-Path -LiteralPath (Join-Path $MpvSource 'mpv.exe'))) {
    $Cache = Join-Path $Root "dist\mpv-runtime\$($Pin.version)"
    if (-not (Test-Path -LiteralPath (Join-Path $Cache 'mpv.exe'))) {
        Write-Host "    mpv $($Pin.version): downloading the pinned runtime"
        $Zip = "$Cache.zip"
        New-Item -ItemType Directory -Force -Path (Split-Path $Zip) | Out-Null
        Invoke-WebRequest -Uri $Pin.url -OutFile $Zip -UseBasicParsing
        if ((Get-FileHash $Zip -Algorithm SHA256).Hash.ToLower() -ne $Pin.sha256) { Remove-Item $Zip; throw 'mpv runtime: SHA-256 mismatch' }
        Expand-Archive -Path $Zip -DestinationPath $Cache -Force
        Remove-Item $Zip
    }
    $MpvSource = $Cache
}
# The disc menus on every source need the patched mpv (internal/mpv/httpdisc.go).
$MpvText = [Text.Encoding]::ASCII.GetString([IO.File]::ReadAllBytes((Join-Path $MpvSource 'mpv.exe')))
if (-not $MpvText.Contains('Opening Blu-ray folder over HTTP.')) { throw "mpv in $MpvSource lacks the build\mpv patch" }
Remove-Variable MpvText
if ((Get-FileHash (Join-Path $MpvSource 'mpv.exe') -Algorithm SHA256).Hash.ToLower() -ne $Pin.exeSha256) {
    Write-Warning "mpv in $MpvSource is not the pinned build: upload it to the mpv-runtime release and update build\mpv\runtime.json (scripts\README.md)."
}

if (Test-Path "$Root\.tools\go\bin\go.exe") { $env:PATH = "$Root\.tools\go\bin;$env:PATH" }
$env:CGO_ENABLED = '0'

Write-Host "MyPlayerGO $Version"
if (-not $SkipFrontend) {
    Write-Host '[1/5] Frontend'
    Push-Location "$Root\frontend"
    npm run build
    if ($LASTEXITCODE -ne 0) { Pop-Location; throw 'frontend build failed' }
    Pop-Location
}
if (-not $SkipTests) {
    Write-Host '[2/5] Go tests'
    go test ./internal/...
    if ($LASTEXITCODE -ne 0) { throw 'go test failed' }
}

Write-Host '[3/5] MyPlayerGO.exe'
$Stage = Join-Path $Root 'dist\installer\MyPlayerGO'
if (Test-Path $Stage) { Remove-Item -Recurse -Force $Stage }
New-Item -ItemType Directory -Force -Path $Stage | Out-Null
# The version, and the optional built-in TMDB key (as build-portable.ps1;
# never printed, never in git).
$LdFlags = "-H=windowsgui -s -w -X github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo.Version=$Version"
$TmdbKey = $env:MPG_TMDB_KEY
if (-not $TmdbKey -and (Test-Path "$Root\secrets\tmdb.key")) { $TmdbKey = Get-Content -Raw "$Root\secrets\tmdb.key" }
if ($TmdbKey) { $TmdbKey = $TmdbKey.Trim() }
if ($TmdbKey) {
    if ($TmdbKey -notmatch '^[A-Za-z0-9._-]+$') { throw 'Built-in TMDB key has unexpected characters.' }
    $LdFlags += " -X github.com/WhiteBr1ck/MyPlayerGO/internal/scrape.BuiltinTMDBKey=$TmdbKey"
    Write-Host '    with built-in TMDB key'
} else {
    Write-Host '    no built-in TMDB key'
}
# The icon resource (cmd\myplayergo\rsrc_windows_amd64.syso, generated, not in git).
go run ./build/tools/winres
if ($LASTEXITCODE -ne 0) { throw 'winres failed' }
go build -trimpath -ldflags $LdFlags -o "$Stage\MyPlayerGO.exe" ./cmd/myplayergo
if ($LASTEXITCODE -ne 0) { throw 'go build failed' }
Remove-Variable TmdbKey, LdFlags

Write-Host '[4/5] Runtime'
# mpv: the player and its fontconfig only (not its own updater, docs or
# association scripts).
New-Item -ItemType Directory -Force -Path "$Stage\runtime\mpv\mpv" | Out-Null
Copy-Item "$MpvSource\mpv.exe", "$MpvSource\mpv.com" "$Stage\runtime\mpv"
if (Test-Path "$MpvSource\mpv\fonts.conf") { Copy-Item "$MpvSource\mpv\fonts.conf" "$Stage\runtime\mpv\mpv" }
# MediaInfo CLI (BSD-2-Clause), from the repository's runtime\mediainfo.
$Mi = if (Test-Path "$Root\runtime\mediainfo\MediaInfo.exe") { "$Root\runtime\mediainfo" } else { "$RuntimeSource\mediainfo" }
if (Test-Path "$Mi\MediaInfo.exe") {
    New-Item -ItemType Directory -Force -Path "$Stage\runtime\mediainfo" | Out-Null
    Copy-Item "$Mi\MediaInfo.exe", "$Mi\LIBCURL.DLL", "$Mi\LICENSE" "$Stage\runtime\mediainfo"
}
# The extensions (the Blu-ray menu's BD-J runtime, Anime4K) are downloaded
# on request from the "extensions" release (build-extensions.ps1).
# Shaders and scripts are written by the app at launch.
Copy-Item "$Root\LICENSE", "$Root\THIRD_PARTY_NOTICES.md" $Stage
Set-Content -Encoding ascii -Path "$Stage\MyPlayerGO.installed" -Value 'Installed by MyPlayerGO Setup. User data: %APPDATA%\MyPlayerGO'

Write-Host '[5/5] Installer'
$Out = Join-Path $Root 'dist'
& $Compiler /Q "/DAppVersion=$Version" "/DNumericVersion=$Numeric" "/DPackageDir=$Stage" "/DOutputDir=$Out" (Join-Path $Root 'build\windows\installer.iss')
if ($LASTEXITCODE -ne 0) { throw 'Inno Setup failed' }
$Setup = Join-Path $Out "MyPlayerGO-$Version-windows-x64-setup.exe"
$Hash = (Get-FileHash -LiteralPath $Setup -Algorithm SHA256).Hash.ToLowerInvariant()
Remove-Item -LiteralPath "$Setup.sha256" -ErrorAction SilentlyContinue
$Size = [math]::Round((Get-Item $Setup).Length / 1MB, 1)
Write-Host "Installer: $Setup ($Size MB)"
Write-Host "SHA-256:   $Hash"
