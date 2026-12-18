/** A Blu-ray title's media information for the browser preview (built by
 * internal/mediainfo from a real MediaInfo report of a UHD disc clip). */
import { getLocale } from '../i18n';
import type { MediaInfoReport } from '../types/app';

export const MOCK_MEDIA_REPORT: MediaInfoReport = {"engine":"MediaInfo 26.10","chips":[{"text":"4K","kind":"res"},{"text":"DV P7 FEL","kind":"hdr"},{"text":"HDR10","kind":"hdr"},{"text":"HEVC","kind":"codec"},{"text":"TrueHD 7.1","kind":"audio"},{"text":"Atmos","kind":"feature"},{"text":"360 MiB","kind":"size"},{"text":"2 小时 46 分钟","kind":"duration"}],"sections":[{"kind":"general","title":"通用","summary":["BDAV"],"rows":[{"key":"ID","label":"ID","value":"0 (0x0)"},{"key":"CompleteName","label":"完整名称","value":"\\\\nas\\movies\\Dune.Part.Two.2024.2160p.UHD.BluRay.REMUX.DV.HDR.HEVC.TrueHD.7.1.Atmos"},{"key":"Format","label":"格式","value":"BDAV"},{"key":"Format_Info","label":"格式/信息","value":"Blu-ray Video"},{"key":"mpg.discTitle","label":"蓝光标题","value":"00800.mpls"},{"key":"mpg.discClip","label":"读取片段","value":"00075.m2ts"},{"key":"FileSize","label":"文件大小","value":"360 MiB"},{"key":"Duration","label":"时长","value":"2 小时 46 分钟"},{"key":"OverallBitRate_Mode","label":"总体码率模式","value":"可变 (VBR)"},{"key":"OverallBitRate","label":"总体码率","value":"61.5 Mb/s"},{"key":"OverallBitRate_Maximum","label":"最大总体码率","value":"109 Mb/s"},{"key":"FrameRate","label":"帧率","value":"23.976 FPS"}]},{"kind":"video","title":"视频 #1","summary":["HEVC","3840×2160","23.976 FPS","DV P7 FEL"],"rows":[{"key":"ID","label":"ID","value":"4113 (0x1011)"},{"key":"MenuID","label":"菜单 ID","value":"1 (0x1)"},{"key":"Format","label":"格式","value":"HEVC"},{"key":"Format_Info","label":"格式/信息","value":"High Efficiency Video Coding"},{"key":"Format_Profile","label":"格式配置","value":"Main 10@L5.1@High"},{"key":"HDR_Format","label":"HDR 格式","value":"Dolby Vision, Profile 7, BL+EL+RPU / SMPTE ST 2086, HDR10 compatible"},{"key":"CodecID","label":"编解码器 ID","value":"36"},{"key":"Duration","label":"时长","value":"48 秒 965 毫秒"},{"key":"BitRate_Mode","label":"码率模式","value":"可变 (VBR)"},{"key":"BitRate_Maximum","label":"最大码率","value":"80.0 Mb/s"},{"key":"Width","label":"宽度","value":"3\u202f840 像素"},{"key":"Height","label":"高度","value":"2\u202f160 像素"},{"key":"DisplayAspectRatio","label":"画面比例","value":"16:9"},{"key":"FrameRate","label":"帧率","value":"23.976 (24000/1001) FPS"},{"key":"ColorSpace","label":"色彩空间","value":"YUV"},{"key":"ChromaSubsampling","label":"色度抽样","value":"4:2:0 (Type 2)"},{"key":"BitDepth","label":"位深","value":"10 位"},{"key":"ScanType","label":"扫描类型","value":"逐行扫描"},{"key":"colour_range","label":"色彩范围","value":"Limited"},{"key":"colour_primaries","label":"色彩原色","value":"BT.2020"},{"key":"transfer_characteristics","label":"传输特性","value":"PQ"},{"key":"matrix_coefficients","label":"矩阵系数","value":"BT.2020 non-constant"},{"key":"MasteringDisplay_ColorPrimaries","label":"母带显示器色彩原色","value":"Display P3"},{"key":"MasteringDisplay_Luminance","label":"母带显示器亮度","value":"最低 0.0001 cd/m², 最高 1000 cd/m²"},{"key":"MaxCLL","label":"MaxCLL","value":"763 cd/m²"},{"key":"MaxFALL","label":"MaxFALL","value":"218 cd/m²"},{"key":"mpg.dvEL","label":"杜比视界增强层","value":"FEL（完整增强层）"}]},{"kind":"video","title":"视频 #2","summary":["HEVC","1920×1080","23.976 FPS","HDR10"],"rows":[{"key":"ID","label":"ID","value":"4117 (0x1015)"},{"key":"MenuID","label":"菜单 ID","value":"1 (0x1)"},{"key":"Format","label":"格式","value":"HEVC"},{"key":"Format_Info","label":"格式/信息","value":"High Efficiency Video Coding"},{"key":"Format_Profile","label":"格式配置","value":"Main 10@L5.1@High"},{"key":"HDR_Format","label":"HDR 格式","value":"SMPTE ST 2086, HDR10 compatible"},{"key":"CodecID","label":"编解码器 ID","value":"36"},{"key":"Duration","label":"时长","value":"48 秒 923 毫秒"},{"key":"BitRate_Mode","label":"码率模式","value":"可变 (VBR)"},{"key":"BitRate_Maximum","label":"最大码率","value":"4\u202f000 kb/s"},{"key":"Width","label":"宽度","value":"1\u202f920 像素"},{"key":"Height","label":"高度","value":"1\u202f080 像素"},{"key":"DisplayAspectRatio","label":"画面比例","value":"16:9"},{"key":"FrameRate","label":"帧率","value":"23.976 (24000/1001) FPS"},{"key":"ColorSpace","label":"色彩空间","value":"YUV"},{"key":"ChromaSubsampling","label":"色度抽样","value":"4:2:0 (Type 2)"},{"key":"BitDepth","label":"位深","value":"10 位"},{"key":"ScanType","label":"扫描类型","value":"逐行扫描"},{"key":"colour_range","label":"色彩范围","value":"Limited"},{"key":"colour_primaries","label":"色彩原色","value":"BT.2020"},{"key":"transfer_characteristics","label":"传输特性","value":"PQ"},{"key":"matrix_coefficients","label":"矩阵系数","value":"BT.2020 non-constant"},{"key":"MasteringDisplay_ColorPrimaries","label":"母带显示器色彩原色","value":"Display P3"},{"key":"MasteringDisplay_Luminance","label":"母带显示器亮度","value":"最低 0.0001 cd/m², 最高 1000 cd/m²"}]},{"kind":"audio","title":"音频 #1","summary":["英语","Dolby TrueHD with Dolby Atmos","7.1"],"rows":[{"key":"ID","label":"ID","value":"4352 (0x1100)"},{"key":"MenuID","label":"菜单 ID","value":"1 (0x1)"},{"key":"Format","label":"格式","value":"MLP FBA AC-3 16-ch"},{"key":"Format_Info","label":"格式/信息","value":"Meridian Lossless Packing FBA with 16-channel presentation"},{"key":"Format_Commercial_IfAny","label":"商业名称","value":"Dolby TrueHD with Dolby Atmos"},{"key":"MuxingMode","label":"混流模式","value":"流扩展 (Stream extension)"},{"key":"CodecID","label":"编解码器 ID","value":"131"},{"key":"Duration","label":"时长","value":"48 秒 928 毫秒"},{"key":"BitRate_Mode","label":"码率模式","value":"可变 (VBR)"},{"key":"BitRate","label":"码率","value":"448 kb/s"},{"key":"BitRate_Maximum","label":"最大码率","value":"5\u202f547 kb/s"},{"key":"Channels","label":"声道数","value":"8 声道"},{"key":"ChannelPositions","label":"声道位置","value":"Front: L C R, Side: L R, Back: L R, LFE"},{"key":"ChannelLayout","label":"声道布局","value":"L R C LFE Ls Rs Lb Rb"},{"key":"SamplingRate","label":"采样率","value":"48.0 kHz"},{"key":"FrameRate","label":"帧率","value":"31.250 FPS (1536 SPF)"},{"key":"Compression_Mode","label":"压缩模式","value":"无损"},{"key":"Video_Delay","label":"相对视频延迟","value":"-548 毫秒"},{"key":"StreamSize","label":"流大小","value":"2.61 MiB (1%)"},{"key":"Language","label":"语言","value":"英语"},{"key":"ServiceKind","label":"服务类型","value":"完整主音频 (CM)"},{"key":"NumberOfDynamicObjects","label":"动态对象数","value":"11"},{"key":"BedChannelCount","label":"床声道数","value":"1 声道"},{"key":"BedChannelConfiguration","label":"床声道配置","value":"LFE"},{"key":"dialnorm","label":"对白归一化","value":"-27 dB"}]},{"kind":"audio","title":"音频 #2","summary":["英语","Dolby Digital","5.1"],"rows":[{"key":"ID","label":"ID","value":"4353 (0x1101)"},{"key":"MenuID","label":"菜单 ID","value":"1 (0x1)"},{"key":"Format","label":"格式","value":"AC-3"},{"key":"Format_Info","label":"格式/信息","value":"Audio Coding 3"},{"key":"Format_Commercial_IfAny","label":"商业名称","value":"Dolby Digital"},{"key":"CodecID","label":"编解码器 ID","value":"129"},{"key":"Duration","label":"时长","value":"48 秒 928 毫秒"},{"key":"BitRate_Mode","label":"码率模式","value":"恒定 (CBR)"},{"key":"BitRate","label":"码率","value":"640 kb/s"},{"key":"Channels","label":"声道数","value":"6 声道"},{"key":"ChannelPositions","label":"声道位置","value":"Front: L C R, Side: L R, LFE"},{"key":"ChannelLayout","label":"声道布局","value":"L R C LFE Ls Rs"},{"key":"SamplingRate","label":"采样率","value":"48.0 kHz"},{"key":"FrameRate","label":"帧率","value":"31.250 FPS (1536 SPF)"},{"key":"Compression_Mode","label":"压缩模式","value":"有损"},{"key":"Video_Delay","label":"相对视频延迟","value":"-630 毫秒"},{"key":"StreamSize","label":"流大小","value":"3.73 MiB (1%)"},{"key":"Language","label":"语言","value":"英语"},{"key":"ServiceKind","label":"服务类型","value":"完整主音频 (CM)"},{"key":"dialnorm","label":"对白归一化","value":"-31 dB"}]},{"kind":"text","title":"文本 #1","summary":["中文","PGS"],"rows":[{"key":"ID","label":"ID","value":"4768 (0x12A0)"},{"key":"MenuID","label":"菜单 ID","value":"1 (0x1)"},{"key":"Format","label":"格式","value":"PGS"},{"key":"CodecID","label":"编解码器 ID","value":"144"},{"key":"Duration","label":"时长","value":"48 秒 193 毫秒"},{"key":"Language","label":"语言","value":"中文"},{"key":"Video_Delay","label":"相对视频延迟","value":"417 毫秒"}]},{"kind":"menu","title":"菜单","summary":["13 个章节"],"rows":[{"key":"mpg.chapter","label":"00:00:00.000","value":"章节 1"},{"key":"mpg.chapter","label":"00:08:32.300","value":"章节 2"},{"key":"mpg.chapter","label":"00:18:23.700","value":"章节 3"}]}]};

const EN_LABELS: Record<string, string> = {
  MenuID: 'Menu ID', CompleteName: 'Complete Name', Format: 'Format', Format_Info: 'Format/Info',
  Format_Commercial_IfAny: 'Commercial Name', Format_Profile: 'Format Profile', HDR_Format: 'HDR Format',
  MuxingMode: 'Muxing Mode', CodecID: 'Codec ID', FileSize: 'File Size', Duration: 'Duration',
  OverallBitRate_Mode: 'Overall Bit Rate Mode', OverallBitRate: 'Overall Bit Rate', OverallBitRate_Maximum: 'Maximum Overall Bit Rate',
  BitRate_Mode: 'Bit Rate Mode', BitRate: 'Bit Rate', BitRate_Maximum: 'Maximum Bit Rate',
  Width: 'Width', Height: 'Height', DisplayAspectRatio: 'Display Aspect Ratio', FrameRate: 'Frame Rate',
  ColorSpace: 'Color Space', ChromaSubsampling: 'Chroma Subsampling', BitDepth: 'Bit Depth', ScanType: 'Scan Type',
  colour_range: 'Color Range', colour_primaries: 'Color Primaries', transfer_characteristics: 'Transfer Characteristics',
  matrix_coefficients: 'Matrix Coefficients', MasteringDisplay_ColorPrimaries: 'Mastering Display Color Primaries',
  MasteringDisplay_Luminance: 'Mastering Display Luminance', Channels: 'Channels', ChannelPositions: 'Channel Positions',
  ChannelLayout: 'Channel Layout', SamplingRate: 'Sampling Rate', Compression_Mode: 'Compression Mode',
  Video_Delay: 'Delay Relative to Video', StreamSize: 'Stream Size', Language: 'Language', ServiceKind: 'Service Kind',
  NumberOfDynamicObjects: 'Dynamic Objects', BedChannelCount: 'Bed Channel Count', BedChannelConfiguration: 'Bed Channel Configuration',
  dialnorm: 'Dialogue Normalization', 'mpg.dvEL': 'Dolby Vision Enhancement Layer', 'mpg.discTitle': 'Blu-ray Title', 'mpg.discClip': 'Source Clip',
};

function enMockText(s: string): string {
  return s
    .replace(/(\d+) 小时 (\d+) 分钟/g, '$1 hr $2 min')
    .replace(/(\d+) 秒 (\d+) 毫秒/g, '$1 sec $2 ms')
    .replace(/(-?\d+) 毫秒/g, '$1 ms')
    .replace(/ 像素/g, ' px')
    .replace(/(\d+) 位/g, '$1 bits')
    .replace(/(\d+) 声道/g, '$1 channels')
    .replace(/(\d+) 个章节/g, '$1 chapters')
    .replace(/章节 (\d+)/g, 'Chapter $1')
    .replace('可变 (VBR)', 'Variable (VBR)')
    .replace('恒定 (CBR)', 'Constant (CBR)')
    .replace('逐行扫描', 'Progressive')
    .replace('无损', 'Lossless')
    .replace('有损', 'Lossy')
    .replace('流扩展 (Stream extension)', 'Stream extension')
    .replace('完整主音频 (CM)', 'Complete Main (CM)')
    .replace('FEL（完整增强层）', 'FEL (Full Enhancement Layer)')
    .replace(/最低 ([\d.]+) cd\/m², 最高 ([\d.]+) cd\/m²/g, 'min: $1 cd/m², max: $2 cd/m²')
    .replace(/^通用$/, 'General')
    .replace(/^视频/, 'Video')
    .replace(/^音频/, 'Audio')
    .replace(/^文本/, 'Text')
    .replace(/^菜单$/, 'Menu')
    .replace(/^英语$/, 'English')
    .replace(/^中文$/, 'Chinese')
    .replace(/^日语$/, 'Japanese')
    .replace(/^法语$/, 'French')
    .replace(/^韩语$/, 'Korean');
}

export function getMockMediaReport(): MediaInfoReport {
  if (getLocale() === 'zh-CN') return MOCK_MEDIA_REPORT;
  return {
    engine: MOCK_MEDIA_REPORT.engine,
    chips: MOCK_MEDIA_REPORT.chips.map((c) => ({ ...c, text: enMockText(c.text) })),
    sections: MOCK_MEDIA_REPORT.sections.map((s) => ({
      ...s,
      title: enMockText(s.title),
      summary: s.summary?.map(enMockText),
      rows: s.rows.map((r) => ({ ...r, label: EN_LABELS[r.key] ?? r.label, value: enMockText(r.value) })),
    })),
  };
}
