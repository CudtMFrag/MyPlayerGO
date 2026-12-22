package subtrans

import (
	"fmt"
	"html"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var (
	reCueTime  = regexp.MustCompile(`(?:(\d+):)?(\d{1,2}):(\d{2})[,.](\d{1,3})\s*-->\s*(?:(\d+):)?(\d{1,2}):(\d{2})[,.](\d{1,3})`)
	reTag      = regexp.MustCompile(`<[^<>\n]{1,200}>`)
	reOverride = regexp.MustCompile(`\{[^}]*\}`)
	reDrawing  = regexp.MustCompile(`\\p[1-9]`)
)

// plainText is SRT or WebVTT text without its markup.
func plainText(s string) string {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	s = html.UnescapeString(reOverride.ReplaceAllString(reTag.ReplaceAllString(s, ""), ""))
	return lines(s)
}

// plainASS is an ASS line's words; "" for a drawing.
func plainASS(s string) string {
	for _, o := range reOverride.FindAllString(s, -1) {
		if reDrawing.MatchString(o) {
			return ""
		}
	}
	s = reOverride.ReplaceAllString(s, "")
	return lines(strings.NewReplacer(`\N`, "\n", `\n`, "\n", `\h`, " ").Replace(s))
}

// lines trims each line and drops the empty ones.
func lines(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

func seconds(h, m, s, ms string) float64 {
	hh, _ := strconv.Atoi(h)
	mm, _ := strconv.Atoi(m)
	ss, _ := strconv.Atoi(s)
	f, _ := strconv.ParseFloat("0."+ms, 64)
	return float64(hh*3600+mm*60+ss) + f
}

// Parse reads a subtitle file's text: ASS/SSA, SRT or WebVTT.
func Parse(s string) []Cue {
	s = strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
	if strings.Contains(s, "\nDialogue:") {
		return tidy(parseASS(s))
	}
	var out []Cue
	ls := strings.Split(s, "\n")
	for i := 0; i < len(ls); i++ {
		m := reCueTime.FindStringSubmatch(ls[i])
		if m == nil {
			continue
		}
		c := Cue{Start: seconds(m[1], m[2], m[3], m[4]), End: seconds(m[5], m[6], m[7], m[8])}
		var text []string
		for i+1 < len(ls) && strings.TrimSpace(ls[i+1]) != "" {
			i++
			text = append(text, ls[i])
		}
		c.Text = plainText(strings.Join(text, "\n"))
		out = append(out, c)
	}
	return tidy(out)
}

func parseASS(s string) []Cue {
	start, end, text, n := 1, 2, 9, 10 // the usual Format of [Events]
	events := false
	var out []Cue
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(l, "["):
			events = strings.EqualFold(l, "[Events]")
		case events && strings.HasPrefix(l, "Format:"):
			f := strings.Split(l[len("Format:"):], ",")
			n = len(f)
			for i, x := range f {
				switch strings.ToLower(strings.TrimSpace(x)) {
				case "start":
					start = i
				case "end":
					end = i
				case "text":
					text = i
				}
			}
		case events && strings.HasPrefix(l, "Dialogue:"):
			f := strings.SplitN(l[len("Dialogue:"):], ",", n)
			if len(f) < n || max(start, end, text) >= n {
				continue
			}
			out = append(out, Cue{Start: assSeconds(f[start]), End: assSeconds(f[end]), Text: plainASS(f[text])})
		}
	}
	return out
}

func assSeconds(s string) float64 {
	p := strings.Split(strings.TrimSpace(s), ":")
	v := 0.0
	for _, x := range p {
		f, _ := strconv.ParseFloat(x, 64)
		v = v*60 + f
	}
	return v
}

// SRT writes the lines with their translations as a subtitle file: the
// translation alone, or above the original (both). A line not translated
// yet keeps its own words.
func SRT(cues []Cue, tr map[string]string, both bool) string {
	var b strings.Builder
	at := func(sec float64) string {
		ms := int64(math.Round(sec * 1000))
		return fmt.Sprintf("%02d:%02d:%02d,%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
	}
	esc := strings.NewReplacer("<", "‹", ">", "›") // mpv reads them as tags
	for i, c := range cues {
		s := c.Text
		if t := tr[c.Text]; t != "" && t != c.Text {
			s = t
			if both {
				s += "\n" + c.Text
			}
		}
		fmt.Fprintf(&b, "%d\n%s --> %s\n%s\n\n", i+1, at(c.Start), at(c.End), esc.Replace(s))
	}
	return b.String()
}
