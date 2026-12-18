package mediainfo

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/WhiteBr1ck/MyPlayerGO/internal/i18n"
)

// Thin is the digit-group separator: a narrow no-break space, as MediaInfo
// writes "3 840" but never broken across lines.
const Thin = "\u202f"

// Group writes an integer with thin-space digit groups: 3840 -> "3 840".
func Group(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteString(Thin)
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// Size is a byte count the way MediaInfo writes it: three significant
// digits in binary units ("360 MiB", "57.6 MiB", "45.2 GiB").
func Size(bytes float64) string {
	if bytes <= 0 {
		return ""
	}
	if bytes < 1024 {
		return i18n.T("mi.unit.bytes", Group(int64(bytes)))
	}
	units := []string{"KiB", "MiB", "GiB", "TiB", "PiB"}
	v := bytes / 1024
	i := 0
	for v >= 1000 && i < len(units)-1 {
		v /= 1024
		i++
	}
	return sig3(v) + " " + units[i]
}

func sig3(v float64) string {
	switch {
	case v >= 100:
		return strconv.FormatFloat(math.Round(v), 'f', 0, 64)
	case v >= 10:
		return strconv.FormatFloat(v, 'f', 1, 64)
	default:
		return strconv.FormatFloat(v, 'f', 2, 64)
	}
}

// Duration is a length the way MediaInfo writes it, in Chinese:
// "2 小时 35 分钟", "1 分钟 35 秒", "48 秒 965 毫秒".
func Duration(sec float64) string {
	if sec <= 0 {
		return ""
	}
	ms := int64(math.Round(sec * 1000))
	h := ms / 3600000
	m := ms / 60000 % 60
	s := ms / 1000 % 60
	switch {
	case h > 0:
		return i18n.T("mi.unit.hrMin", h, m)
	case m > 0:
		return i18n.T("mi.unit.minSec", m, s)
	case s > 0:
		return i18n.T("mi.unit.secMs", s, ms%1000)
	default:
		return i18n.T("mi.unit.ms", ms)
	}
}

// Clock is "01:02:03.456".
func Clock(sec float64) string {
	ms := int64(math.Round(sec * 1000))
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

// BitRate is "448 kb/s", "5 547 kb/s", "61.5 Mb/s", "109 Mb/s".
func BitRate(bps float64) string {
	switch {
	case bps <= 0:
		return ""
	case bps < 1000:
		return fmt.Sprintf("%d b/s", int64(math.Round(bps)))
	case bps < 10_000_000:
		return Group(int64(math.Round(bps/1000))) + " kb/s"
	default:
		return sig3(bps/1e6) + " Mb/s"
	}
}

// Pixels is "3 840 像素".
func Pixels(n float64) string {
	if n <= 0 {
		return ""
	}
	return i18n.T("mi.unit.pixels", Group(int64(n)))
}

// FrameRate is "23.976 (24000/1001) FPS", "24.000 FPS"; spf adds an audio
// frame's sample count: "31.250 FPS (1536 SPF)".
func FrameRate(fps, num, den, spf float64) string {
	if fps <= 0 {
		return ""
	}
	s := strconv.FormatFloat(fps, 'f', 3, 64)
	if num > 0 && den > 1 {
		s += fmt.Sprintf(" (%d/%d)", int64(num), int64(den))
	}
	s += " FPS"
	if spf > 0 {
		s += fmt.Sprintf(" (%d SPF)", int64(spf))
	}
	return s
}

// SampleRate is "48.0 kHz", "44.1 kHz", "96.0 kHz".
func SampleRate(hz float64) string {
	if hz <= 0 {
		return ""
	}
	if hz < 1000 {
		return fmt.Sprintf("%d Hz", int64(hz))
	}
	return strconv.FormatFloat(hz/1000, 'f', 1, 64) + " kHz"
}

// AspectRatio is "16:9", "4:3", "2.40:1".
func AspectRatio(r float64) string {
	if r <= 0 {
		return ""
	}
	known := []struct {
		v float64
		s string
	}{{4.0 / 3, "4:3"}, {16.0 / 9, "16:9"}, {1.25, "5:4"}, {1.5, "3:2"}, {1.6, "16:10"}, {2.0, "2:1"}}
	for _, k := range known {
		if math.Abs(r-k.v) < 0.006 {
			return k.s
		}
	}
	s := strconv.FormatFloat(r, 'f', 3, 64)
	s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	if !strings.Contains(s, ".") {
		s += ".0"
	}
	if len(s[strings.Index(s, "."):]) == 2 {
		s += "0" // 2.4 -> 2.40
	}
	return s + ":1"
}

// Channels is "8 声道".
func Channels(n float64) string {
	if n <= 0 {
		return ""
	}
	return i18n.T("mi.unit.channels", int64(n))
}

var layoutName = regexp.MustCompile(`^\d{1,2}\.\d`)

// ChannelShort is "7.1", "5.1", "2.0" from a channel count and layout.
func ChannelShort(n float64, layout string) string {
	c := int(n)
	if c <= 0 {
		return ""
	}
	// mpv names the layout itself: "7.1", "5.1(side)".
	if m := layoutName.FindString(layout); m != "" {
		return m
	}
	lfe := strings.Contains(strings.ToUpper(layout), "LFE")
	if lfe && c > 2 {
		return fmt.Sprintf("%d.1", c-1)
	}
	if c > 2 && layout == "" && (c == 6 || c == 8) {
		return fmt.Sprintf("%d.1", c-1)
	}
	return fmt.Sprintf("%d.0", c)
}

// Millis is "-548 毫秒".
func Millis(sec float64) string {
	return i18n.T("mi.unit.ms", int64(math.Round(sec*1000)))
}

// Multi applies f to each " / "-separated value (MediaInfo joins the
// values of a stream's sub-parts this way).
func Multi(s string, f func(string) string) string {
	if s == "" {
		return ""
	}
	var out []string
	for _, p := range splitMulti(s) {
		if v := f(p); p != "" && v != "" {
			out = append(out, v)
		}
	}
	return strings.Join(out, " / ")
}
