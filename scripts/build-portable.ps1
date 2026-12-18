$ErrorActionPreference = "Stop"

# Builds dist\MyPlayerGO-Portable\MyPlayerGO.exe (see scripts\README.md).
$Root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
Set-Location $Root

if (Test-Path "$Root\.tools\go\bin\go.exe") {
    $env:PATH = "$Root\.tools\go\bin;$env:PATH"
}
$env:CGO_ENABLED = "0"

Write-Host "[1/3] Building frontend..."
Push-Location "$Root\frontend"
npm run build
Pop-Location

Write-Host "[2/3] Running Go tests..."
go test ./...

Write-Host "[3/3] Compiling MyPlayerGO.exe (Windows GUI, pure Go)..."
$OutDir = "$Root\dist\MyPlayerGO-Portable"
New-Item -ItemType Directory -Force -Path $OutDir, "$OutDir\data", "$OutDir\runtime\shaders", "$OutDir\runtime\scripts" | Out-Null

# MediaInfo CLI (MediaInfoLib, BSD-2-Clause) reads 媒体信息. It is downloaded
# once into runtime\mediainfo (see SOURCE.txt there), never at build time.
# Without it the app falls back to its mpv probe.
if (Test-Path "$Root\runtime\mediainfo\MediaInfo.exe") {
    New-Item -ItemType Directory -Force -Path "$OutDir\runtime\mediainfo" | Out-Null
    Copy-Item "$Root\runtime\mediainfo\MediaInfo.exe", "$Root\runtime\mediainfo\LIBCURL.DLL", "$Root\runtime\mediainfo\LICENSE" "$OutDir\runtime\mediainfo" -Force
    Write-Host "    bundled MediaInfo CLI"
} else {
    Write-Host "    runtime\mediainfo\MediaInfo.exe missing (media info uses the mpv probe)"
}

# Optional built-in TMDB key, so scraping works without one in Settings:
# $env:MPG_TMDB_KEY, or the file secrets\tmdb.key (gitignored, never in dist).
# The key itself is never printed.
# The version: the VERSION file is its only source (关于 shows it).
$Version = (Get-Content -Raw "$Root\VERSION").Trim()
$LdFlags = "-H=windowsgui -s -w -X github.com/WhiteBr1ck/MyPlayerGO/internal/buildinfo.Version=$Version"
$TmdbKey = $env:MPG_TMDB_KEY
if (-not $TmdbKey -and (Test-Path "$Root\secrets\tmdb.key")) {
    $TmdbKey = Get-Content -Raw "$Root\secrets\tmdb.key"
}
if ($TmdbKey) { $TmdbKey = $TmdbKey.Trim() }
if ($TmdbKey) {
    if ($TmdbKey -notmatch '^[A-Za-z0-9._-]+$') {
        throw "Built-in TMDB key has unexpected characters (expected a v3 key or v4 token)."
    }
    $LdFlags += " -X github.com/WhiteBr1ck/MyPlayerGO/internal/scrape.BuiltinTMDBKey=$TmdbKey"
    Write-Host "    with built-in TMDB key"
} else {
    Write-Host "    no built-in TMDB key (keyless sources only until one is set in Settings)"
}

# The icon resource (cmd\myplayergo\rsrc_windows_amd64.syso, generated, not in git).
go run ./build/tools/winres
if ($LASTEXITCODE -ne 0) { throw "winres failed" }
go build -trimpath -ldflags $LdFlags -o "$OutDir\MyPlayerGO.exe" ./cmd/myplayergo
Remove-Variable TmdbKey, LdFlags

Write-Host "Portable build ready: $OutDir\MyPlayerGO.exe"
