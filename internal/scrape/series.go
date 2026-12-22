package scrape

import "strings"

// What names say about a show's folders, for the browser's poster wall.

// SeasonFolder reads a folder's name as one season of a show: "Season 1",
// "第二季", "Specials" (season 0), or a release of one ("Show.S02.1080p…",
// whose title is returned to tell shows apart).
func SeasonFolder(name string) (season int, title string, ok bool) {
	if n, ok := seasonDir(name); ok {
		return n, "", true
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "specials", "special", "sp", "sps", "ova", "ovas", "特别篇", "番外", "番外篇":
		return 0, "", true
	}
	if g := ParseName(name); g.Season > 0 && g.Episode == 0 && reSeasonMark.MatchString(name) {
		return g.Season, TitleKey(g.Title), true
	}
	return 0, "", false
}

// TitleKey is a title for comparing: letters and digits only, one case.
func TitleKey(s string) string { return string(normTitle(s)) }

// IsExtra reports whether a video is named as a trailer, sample or extra.
func IsExtra(name string) bool { return isExtra(name) }

// SidelineFolder reports whether a folder is named as something kept beside
// the episodes (extras, subtitles, scans), not a part of the show.
func SidelineFolder(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "extras", "extra", "featurettes", "sample", "samples", "subs", "sub", "subtitles", "字幕", "fonts", "字体", "scans", "cds", "cd", "menu", "menus", "nc", "ncop", "nced", "pv", "花絮", "预告":
		return true
	}
	return strings.HasPrefix(name, ".")
}
