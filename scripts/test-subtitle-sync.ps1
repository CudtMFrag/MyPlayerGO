param(
    [switch]$InstallFrontendDependencies,
    [switch]$BackendOnly,
    [switch]$WithLapse,
    [switch]$WithPlayer,
    [switch]$MandarinAudio,
    [switch]$IntegrationOnly
)
$ErrorActionPreference = 'Stop'
Set-Location (Join-Path $PSScriptRoot '..')
$env:CGO_ENABLED = '0'
$logDir = New-Item -ItemType Directory -Path 'logs' -Force
$log = Join-Path $logDir.FullName 'subtitle-sync-tests.log'
Start-Transcript -Path $log -Force
try {
    if (-not $BackendOnly) {
        Push-Location frontend
        try {
            if ($InstallFrontendDependencies -or -not (Test-Path node_modules)) {
                npm ci
                if ($LASTEXITCODE -ne 0) { throw 'npm ci failed' }
            }
            npm run build
            if ($LASTEXITCODE -ne 0) { throw 'Frontend build failed' }
        } finally {
            Pop-Location
        }
    }

    if (($WithPlayer -or $MandarinAudio -or $IntegrationOnly) -and -not $WithLapse) { throw 'These options require -WithLapse' }
    if ($WithLapse) {
        Add-Type -AssemblyName System.Speech
        $speaker = [System.Speech.Synthesis.SpeechSynthesizer]::new()
        $fixture = New-Item -ItemType Directory -Path 'dist/subsync-fixture' -Force
        $engine = (Resolve-Path -LiteralPath 'dist/lapse-upstream/v2.6.1/payload/windows-amd64').Path
        $culture = if ($MandarinAudio) { 'zh-CN' } else { 'en-US' }
        $audioLanguage = if ($MandarinAudio) { 'zho' } else { 'eng' }
        $captionText = if ($MandarinAudio) { 'Subtitle sample' } else { '字幕测试' }
        $voice = $speaker.GetInstalledVoices() | Where-Object {
            $_.Enabled -and $_.VoiceInfo.Culture.Name -eq $culture
        } | Select-Object -First 1
        if (-not $voice) { throw "An installed $culture Windows voice is needed for the test fixture" }
        $speaker.SelectVoice($voice.VoiceInfo.Name)
        $timestamps = @(2300, 6800, 11600, 16000, 22100, 26100, 32600, 37000, 44400, 48500, 53900, 59000, 64700, 71800, 75700, 81100, 87800, 92300, 98400, 105300)
        $sentences = @(
            'The library opens at a quarter past nine.', 'I took the long route along the river today.',
            'Leave the blue folder on the desk, please.', 'The bicycle needs a new front tire.',
            'Your parcel is waiting behind the counter.', 'The temperature dropped before it started raining.',
            'We will meet beside the station entrance.', 'Put the kettle on, and find a clean cup.',
            'A little brown dog raced across the field.', 'The book you lent me is in my bag.',
            'They planted an apple tree near the fence.', 'The lights went out for a few seconds.',
            'We should bring a flashlight to the cabin.', 'The sound came from the room down the hall.',
            'Please call me when you get to the airport.', 'I left the window open just a little.',
            'Our train leaves from platform number seven.', 'There is a small cafe across the street.',
            'She picked the red scarf for the trip.', 'Tomorrow we take the first bus into town.'
        )
        if ($MandarinAudio) {
            $sentences = @(
                '图书馆每天早上九点一刻开门。', '我今天沿着河边绕了一条远路。',
                '请把蓝色文件夹放在桌面上。', '自行车的前轮需要换一条轮胎。',
                '你的包裹已经放在柜台后面。', '下雨之前气温降了好几度。',
                '我们在火车站的入口旁见面。', '先烧一壶水，再拿一个干净的杯子。',
                '一只棕色的小狗从田野里跑过去。', '你借给我的那本书还在我的包里。',
                '他们在围栏边种了一棵苹果树。', '屋里的灯突然熄灭了几秒钟。',
                '到小木屋之前我们应该带个手电筒。', '声音是从走廊尽头的房间传出来的。',
                '到机场以后，记得给我打个电话。', '离开的时候，我把窗户留了一条缝。',
                '我们的火车从第七站台出发。', '街对面有一家小咖啡馆。',
                '她选了一条红色围巾带去旅行。', '明天我们坐第一班公共汽车进城。'
            )
        }
        $ffmpegInputs = @()
        $filters = @()
        $mix = @()
        $captions = @()
        $formatTime = { param($ms) [TimeSpan]::FromMilliseconds($ms).ToString('hh\:mm\:ss\,fff') }
        try {
            for ($i = 0; $i -lt $timestamps.Length; $i++) {
                $voice = Join-Path $fixture.FullName "voice-$i.wav"
                $speaker.SetOutputToWaveFile($voice)
                $speaker.Speak($sentences[$i])
                $speaker.SetOutputToNull()
                $duration = ffprobe -v error -show_entries format=duration -of 'default=noprint_wrappers=1:nokey=1' $voice
                if ($LASTEXITCODE -ne 0 -or -not $duration) { throw 'Cannot read voice fixture duration' }
                $durationMS = [math]::Round(1000 * [double]::Parse($duration, [Globalization.CultureInfo]::InvariantCulture))
                $ffmpegInputs += @('-i', $voice)
                $filters += ('[{0}:a]adelay={1}:all=1[s{0}]' -f $i, $timestamps[$i])
                $mix += "[s$i]"
                $start = $timestamps[$i] + 2400
                $captions += "$($i + 1)`n$(& $formatTime $start) --> $(& $formatTime ($start + $durationMS))`n$captionText $($i + 1)`n"
            }
        } finally {
            $speaker.Dispose()
        }
        $filter = ($filters -join ';') + ';' + ($mix -join '') + "amix=inputs=$($timestamps.Length):normalize=0,apad=pad_dur=3"
        ffmpeg -hide_banner -loglevel error -y @ffmpegInputs -filter_complex $filter -ar 16000 -ac 1 (Join-Path $fixture.FullName 'Speech fixture.wav')
        if ($LASTEXITCODE -ne 0) { throw 'Failed to mix the English audio fixture' }
        Set-Content -LiteralPath (Join-Path $fixture.FullName '中文字幕.srt') -Value (($captions -join "`n").Replace("`r`n", "`n")) -Encoding utf8NoBOM -NoNewline
        $env:MPG_SUBSYNC_FIXTURE = $fixture.FullName
        $env:MPG_SUBSYNC_ENGINE = $engine
        go test -v -run TestLapseIntegration ./internal/subsync
        if ($LASTEXITCODE -ne 0) { throw 'Real LAPSE test failed' }
    }

    if ($WithPlayer) {
        $audio = Join-Path $fixture.FullName 'Speech fixture.wav'
        $length = ffprobe -v error -show_entries format=duration -of 'default=noprint_wrappers=1:nokey=1' $audio
        if ($LASTEXITCODE -ne 0 -or -not $length) { throw 'Cannot read audio fixture duration' }
        ffmpeg -hide_banner -loglevel error -y -f lavfi -i 'color=s=320x180:r=2' -f lavfi -i 'anullsrc=r=16000:cl=mono' -i $audio -i (Join-Path $fixture.FullName '中文字幕.srt') -map 0:v -map 1:a -map 2:a -map 3:s -c:v libx264 -c:a flac -c:s srt -metadata:s:a:0 language=und -metadata:s:a:1 "language=$audioLanguage" -t $length (Join-Path $fixture.FullName 'Bilingual track fixture.mkv')
        if ($LASTEXITCODE -ne 0) { throw 'Failed to build two-track video fixture' }
        $env:MPG_SUBSYNC_AUDIO_LANGUAGE = $audioLanguage
        $env:MPG_SUBSYNC_PORTABLE = (Resolve-Path -LiteralPath 'dist/MyPlayerGO-Portable').Path
        go test -v -run TestSubSyncPlayerIntegration ./internal/service
        if ($LASTEXITCODE -ne 0) { throw 'Real player subtitle sync test failed' }
    }

    if (-not $IntegrationOnly) {
        go test -p 1 ./internal/subsync ./internal/store ./internal/extcat ./internal/service ./build/tools/extpack
        if ($LASTEXITCODE -ne 0) { throw 'Go tests failed' }
    }
} finally {
    Stop-Transcript
}
