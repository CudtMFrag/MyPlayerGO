param(
    [string]$Out = ''
)
$ErrorActionPreference = 'Stop'
$Root = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$logDir = New-Item -ItemType Directory -Force -Path (Join-Path $Root 'logs')
$stage = Join-Path $Root 'dist/lapse-upstream/v2.6.1'
$platformDir = Join-Path $stage 'windows-amd64'
$zip = Join-Path $stage 'lapse-windows-x64.zip'
$checksums = Join-Path $stage 'SHA256SUMS'
$release = 'https://github.com/Schwponaco-org/lapse/releases/download/v2.6.1'
New-Item -ItemType Directory -Force -Path $platformDir | Out-Null

Start-Transcript -Path (Join-Path $logDir.FullName 'subtitle-sync-package.log') -Force
try {
    Invoke-WebRequest -Uri ($release + '/SHA256SUMS') -OutFile $checksums
    $entry = Select-String -LiteralPath $checksums -Pattern '^([0-9a-f]{64})\s+\*?(?:\./)?lapse-windows-x64\.zip\s*$'
    if (@($entry).Count -ne 1 -or -not $entry) { throw 'LAPSE Windows archive checksum is missing' }
    $expected = $entry.Matches[0].Groups[1].Value
    if (-not (Test-Path -LiteralPath $zip) -or (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash -ne $expected) {
        Invoke-WebRequest -Uri ($release + '/lapse-windows-x64.zip') -OutFile $zip
    }
    if ((Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash -ne $expected) {
        throw 'LAPSE Windows archive SHA-256 mismatch'
    }
    Expand-Archive -LiteralPath $zip -DestinationPath $platformDir -Force
    $program = @(Get-ChildItem -LiteralPath $platformDir -Filter lapse.exe -File -Recurse)
    if ($program.Count -ne 1) { throw 'Expected one LAPSE executable in the archive' }
    & $program[0].FullName --version
    if ($LASTEXITCODE -ne 0) { throw 'LAPSE version check failed' }
    & $program[0].FullName --vad
    if ($LASTEXITCODE -ne 0) { throw 'LAPSE could not load Silero VAD' }

    # Normalize the official archive's top-level folder, if it has one.
    $payloadRoot = Join-Path $stage 'payload'
    $payload = New-Item -ItemType Directory -Force -Path (Join-Path $payloadRoot 'windows-amd64')
    Get-ChildItem -LiteralPath $program[0].DirectoryName -Force |
        Copy-Item -Destination $payload.FullName -Recurse -Force

    if ($Out) {
        & (Join-Path $PSScriptRoot 'build-extensions.ps1') -Only ext-subtitle-sync -LapseSource $payloadRoot -Out $Out
    } else {
        & (Join-Path $PSScriptRoot 'build-extensions.ps1') -Only ext-subtitle-sync -LapseSource $payloadRoot
    }
} finally {
    Stop-Transcript
}
