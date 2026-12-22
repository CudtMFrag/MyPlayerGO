param(
    [string]$Out = '',
    # Where downloads are kept.
    [string]$Cache = ''
)
# Assembles the 网盘 extension: the official OpenList program, unchanged, with
# its licence and where its source is, one folder for each platform in
# dist\cloud-drives. scripts\build-extensions.ps1 packs them.
#
# A new OpenList version: change $Version and the SHA-256 (GitHub shows them
# beside the files), run the tests named in scripts\README.md, sign in to a
# drive once, then publish with a new extension version.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
$Root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
if (-not $Out) { $Out = Join-Path $Root 'dist\cloud-drives' }
if (-not $Cache) { $Cache = Join-Path $Root 'dist\cloud-drives-cache' }

$Version = 'v4.2.10'
$Builds = @(
    @{ Platform = 'windows-amd64'; File = 'openlist-windows-amd64.zip'; Program = 'openlist.exe'; SHA256 = 'e5317fb186a541558421ffebd4b0b9579d0292f9e884025f0b85994bbf6c7c81' }
    @{ Platform = 'darwin-arm64'; File = 'openlist-darwin-arm64.tar.gz'; Program = 'openlist'; SHA256 = '160f22aba518107bc4523c4b1a27afb6af3b00aed9870ea37505ebca2d4b8ccc' }
    @{ Platform = 'darwin-amd64'; File = 'openlist-darwin-amd64.tar.gz'; Program = 'openlist'; SHA256 = '5ec248be32c70ac6e5331b95ad8307827b63fb6a26742d22ce401b8093b491dd' }
)
$Repo = 'https://github.com/OpenListTeam/OpenList'

New-Item -ItemType Directory -Force -Path (Join-Path $Cache $Version) | Out-Null
if (Test-Path -LiteralPath $Out) { Remove-Item -LiteralPath $Out -Recurse -Force }
$License = Join-Path $Cache "$Version\LICENSE"
if (-not (Test-Path -LiteralPath $License)) { Invoke-WebRequest -UseBasicParsing "https://raw.githubusercontent.com/OpenListTeam/OpenList/$Version/LICENSE" -OutFile $License }

foreach ($b in $Builds) {
    $file = Join-Path $Cache "$Version\$($b.File)"
    if (-not (Test-Path -LiteralPath $file)) { Invoke-WebRequest -UseBasicParsing "$Repo/releases/download/$Version/$($b.File)" -OutFile $file }
    if ((Get-FileHash -LiteralPath $file -Algorithm SHA256).Hash -ne $b.SHA256) { throw "wrong SHA-256: $file" }
    $dir = Join-Path $Out $b.Platform
    New-Item -ItemType Directory -Force -Path $dir | Out-Null
    # Windows' own tar reads both kinds of archive.
    & "$env:SystemRoot\System32\tar.exe" -xf $file -C $dir $b.Program
    if ($LASTEXITCODE -ne 0) { throw "could not unpack $file" }
    Copy-Item -LiteralPath $License (Join-Path $dir 'LICENSE.txt')
    [IO.File]::WriteAllText((Join-Path $dir 'NOTICE.txt'), @"
网盘 for MyPlayerGO

$($b.Program) is OpenList $Version by the OpenList Projects Contributors, the
official program for $($b.Platform), unchanged. MyPlayerGO runs it as a program
of its own, on this computer only. MyPlayerGO is not made by the OpenList team.

License:     GNU Affero General Public License v3.0 (LICENSE.txt)
Source code: $Repo/tree/$Version
             $Repo/archive/refs/tags/$Version.tar.gz
"@.Replace("`r`n", "`n"))
}
Get-ChildItem -LiteralPath $Out -Recurse -File | Format-Table @{ n = 'File'; e = { $_.FullName.Substring($Out.Length + 1) } }, Length -AutoSize