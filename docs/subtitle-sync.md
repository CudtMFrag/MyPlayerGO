## 字幕自动对轴

Windows x64 使用 `scripts/build-subtitle-sync.ps1` 准备 LAPSE 2.6.1。脚本会验证官方发布的 SHA-256、检查 Silero VAD，再生成 `dist/extensions/subtitle-sync-1.0.zip` 和扩展目录清单。其他平台可把对应的官方发布文件按平台放入同一源目录，再向 `extpack` 传入 `-lapse` 和 `-platform`。发布二进制时保留上游许可证及对应源码信息。 [LAPSE v2.6.1](https://github.com/Schwponaco-org/lapse/releases/tag/v2.6.1)

播放器的「字幕」面板里打开「字幕自动对轴」，播放本地媒体，选中文本字幕和音轨后开始。支持本地外挂字幕，以及播放器可导出为 SRT 的内嵌文本字幕。扩展根据所选音轨的语音活动校准，音轨和字幕可以使用任意语言，成功后从应用数据目录加载字幕副本。用「恢复原字幕」可切回原轨道。开启「延长字幕显示时间」后，SRT 字幕会尽量显示至少 1.2 秒，让短暂闪过的字幕更容易读完。延长时最多到下一句开始。这是 MyPlayerGO 为该选项设定的默认值。

`scripts/test-subtitle-sync.ps1` 检查前端和 Go 模块。`-WithLapse` 额外用 Windows 英文语音和 FFmpeg 合成媒体样本，验证字幕副本、偏移、原文件和取消操作。加上 `-MandarinAudio` 可反向测试普通话音轨配英文字幕。加上 `-WithPlayer` 可使用已准备好的便携版 mpv，验证外挂 SRT、内嵌 SRT、第二音轨、自动加载及恢复原轨。
