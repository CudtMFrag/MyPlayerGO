package subsync

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Match only cue headers. Leave text, markup, cue settings and line endings intact.
var srtHeader = regexp.MustCompile(`(?m)^[0-9]+[ \t]*\r?\n([0-9]{2,}:[0-9]{2}:[0-9]{2},[0-9]{3})[ \t]+-->[ \t]+([0-9]{2,}:[0-9]{2}:[0-9]{2},[0-9]{3})`)

// ExtendSRT extends each cue to the minimum duration where space permits. It
// also trims overlaps between distinct start times without moving a cue's start.
// Simultaneous cues are kept together because they can be intentional.
func ExtendSRT(path string, minimumMS int64) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	content := string(raw)
	hasBOM := strings.HasPrefix(content, "\ufeff")
	content = strings.TrimPrefix(content, "\ufeff")
	type cue struct {
		start, end     int64
		endFrom, endTo int
	}
	var cues []cue
	var starts []int64
	for _, m := range srtHeader.FindAllStringSubmatchIndex(content, -1) {
		start := srtMillis(content[m[2]:m[3]])
		end := srtMillis(content[m[4]:m[5]])
		cues = append(cues, cue{start, end, m[4], m[5]})
		starts = append(starts, start)
	}
	if len(cues) == 0 {
		return fmt.Errorf("no SRT cue headers in %s", path)
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i] < starts[j] })
	var out strings.Builder
	if hasBOM {
		out.WriteString("\ufeff")
	}
	cursor := 0
	for _, c := range cues {
		end := max(c.end, c.start+minimumMS)
		next := sort.Search(len(starts), func(i int) bool { return starts[i] > c.start })
		if next < len(starts) {
			end = min(end, starts[next])
		}
		out.WriteString(content[cursor:c.endFrom])
		fmt.Fprintf(&out, "%02d:%02d:%02d,%03d", end/3600000, end/60000%60, end/1000%60, end%1000)
		cursor = c.endTo
	}
	out.WriteString(content[cursor:])
	return os.WriteFile(path, []byte(out.String()), 0o644)
}

func srtMillis(s string) int64 {
	fields := strings.FieldsFunc(s, func(r rune) bool { return r == ':' || r == ',' })
	var ms int64
	for i, factor := range []int64{3600000, 60000, 1000, 1} {
		v, _ := strconv.ParseInt(fields[i], 10, 64)
		ms += v * factor
	}
	return ms
}
