package scrape

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Guess is what a file name (and the folders around it) says.
type Guess struct {
	Title    string `json:"title"`    // best search title (prefer the Latin/original title when present)
	AltTitle string `json:"altTitle"` // the other one (e.g. the Chinese title from 【】), "" if none
	Year     int    `json:"year"`
	Season   int    `json:"season"` // 0 when not a series
	Episode  int    `json:"episode"`
	Kind     string `json:"kind"` // "movie" or "tv"
	// KindSure: the kind comes from a marker (剧场版, The Movie, S01E02, 第3集),
	// not from the absence of episode numbers.
	KindSure bool `json:"kindSure"`
	// Confidence (0-100) that the name names a film or series at all;
	// below MinConfidence it is not matched automatically.
	Confidence int `json:"confidence"`
	// Junk: a recording, test clip, camera file or hash name; never matched automatically.
	Junk bool `json:"junk"`
}

// MinConfidence is the least Confidence a name needs to be matched automatically.
const MinConfidence = 50

// Matchable reports whether automatic matching should try the guess.
func (g Guess) Matchable() bool {
	return !g.Junk && g.Confidence >= MinConfidence && (g.Title != "" || g.AltTitle != "")
}

var videoExts = map[string]bool{
	"mkv": true, "mp4": true, "avi": true, "ts": true, "m2ts": true, "mts": true,
	"mov": true, "wmv": true, "flv": true, "webm": true, "rmvb": true, "rm": true,
	"mpg": true, "mpeg": true, "m4v": true, "iso": true, "strm": true, "vob": true,
	"3gp": true, "ogm": true, "ogv": true, "divx": true, "asf": true, "f4v": true,
}

func isVideoName(name string) bool {
	i := strings.LastIndexByte(name, '.')
	return i > 0 && videoExts[strings.ToLower(name[i+1:])]
}

var (
	reCNBracket = regexp.MustCompile(`【([^】]*)】`)
	reSquare    = regexp.MustCompile(`\[([^\]]*)\]`)
	reParenYear = regexp.MustCompile(`[(（]\s*((?:19|20)\d{2})\s*[)）]`)
	reSxEAny    = regexp.MustCompile(`(?i)S(\d{1,2})\s*E(\d{1,4})`)
	reCNMarker  = regexp.MustCompile(`第\s*([\d一二三四五六七八九十百两]+)\s*([集话話季期])`)
	reCNNoDi    = regexp.MustCompile(`(\d{1,4})\s*([集话話])`)
	reLeadNum   = regexp.MustCompile(`^(\d{1,3})\s+`)
	reCutSuffix = regexp.MustCompile(`(?i)[\s._-]*(导演剪辑版|剪辑版|裁剪版|裁剪|加长版|未删减版|修复版|重制版|国语版?|粤语版?|中字|双语|cut)$`)
	reAnimeEp   = regexp.MustCompile(`\s-\s+(\d{1,4})(?:v\d)?(?:\s*(?:end|fin|完))?(?:\s|$)`)
	reDotCodec  = regexp.MustCompile(`(?i)\b([hx])\.(26[45])\b`)
	reDotAudio  = regexp.MustCompile(`(?i)\b(ddp|dd|eac3|ac3|aac|dts|truehd|flac|lpcm|opus)[ .]?(\d)\.(\d)\b`)
	reSplit     = regexp.MustCompile(`[\s._]+`)
	reFps       = regexp.MustCompile(`(?i)(?:[48]k|\d{3,4}p)\d{2,3}(?:fps)?|\d{2,3}\s?fps`)
	reSqEp      = regexp.MustCompile(`(?i)^(?:第)?(\d{1,4})(?:v\d)?(?:[话話集])?\s*(?:end|fin|完)?$`)

	// Movie markers: the file is a film even when it carries numbers.
	reMovieWord = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:the[\s._-]+movie|gekijou?ban|movie)(?:$|[^\p{L}\p{N}])`)
	reMovieCJK  = regexp.MustCompile(`剧场版|劇場版|电影版|電影版|大电影|大電影`)

	reTokSxE   = regexp.MustCompile(`(?i)^s(\d{1,2})e(\d{1,4})(?:-?e?\d{1,4})*$`)
	reTokS     = regexp.MustCompile(`(?i)^s(\d{1,2})$`)
	reTokXxY   = regexp.MustCompile(`(?i)^(\d{1,2})x(\d{2,3})$`)
	reTokEp    = regexp.MustCompile(`(?i)^(?:ep(\d{1,4})|e(\d{2,4}))$`)
	reTokCN    = regexp.MustCompile(`^第([\d一二三四五六七八九十百两]+)([集话話季期])$`)
	reTokCNNo  = regexp.MustCompile(`^(\d{1,4})([集话話])$`)
	reTokYear  = regexp.MustCompile(`^(?:19|20)\d{2}$`)
	reTokNum   = regexp.MustCompile(`^\d{1,4}(?:v\d)?$`)
	reTokPad   = regexp.MustCompile(`^0\d{1,3}(?:v\d)?$`)
	reTokVer   = regexp.MustCompile(`(?i)^v\d$`)
	reNoiseRes = regexp.MustCompile(`(?i)^(?:\d{3,4}[pi]|[48]k|[hx]\.?26[45]|\d{1,2}-?bit|\d+audios?|\d{2,3}fps|(?:ddp?|dd\+|e?ac3|aac|dts(?:-?hd)?|truehd|flac|lpcm|opus)\d+(?:\.\d)?)$`)

	// A release: names carrying these are real media files.
	reTagged = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])(?:\d{3,4}p|2160|bluray|blu-ray|web-?dl|webrip|hdtv|remux|bdrip|x26[45]|h\.?26[45]|hevc|avc|hdr10|dovi|ddp|dts|truehd|atmos)(?:$|[^a-z0-9])`)
)

// Release tags that are never part of a title.
var strongNoise = toSet(`bluray blu-ray bdrip brrip bdremux bd25 bd50 bdmv remux web-dl webdl web-rip webrip
	hdtv hdrip dvdrip dvdscr hdcam itunes amzn dsnp hmax atvp pcok nf hevc avc av1 vp9 xvid divx hi10 hi10p
	hdr hdr10 hdr10+ hdr10plus dovi dv sdr hlg atmos truehd dts dts-hd dtshd dts-x dtsx ddp dd+ dd eac3 ac3
	aac flac lpcm pcm opus mp3 x264 x265 h264 h265 中字 国语 粤语 双语 中英 中英字幕 简繁 简中 繁中 内封 外挂
	国粤 国英 字幕 中英双字 chs cht gb big5 multisub multi-sub 简体 繁体 简日 繁日 简繁日 内嵌 60fps 120fps
	web-dl-clean`)

// Tags that are also ordinary words: they only end a title when trailing.
var weakNoise = toSet(`uhd hd fhd sd web dvd bd proper repack rerip extended unrated uncut remastered
	limited internal complete dual multi imax criterion directors director's dc theatrical edition version
	cut 3d sbs hsbs ma clean japanese english chinese mandarin cantonese korean subbed dubbed`)

// Words of recordings, test clips and extras: such files are never films.
var reJunkCJK = regexp.MustCompile(`录像|录屏|录制|屏幕录制|样张|测试|动效|实机|演示|实况|直播|回放|高光时刻|精彩时刻|击杀|五杀|吃鸡|对局|排位`)

var junkTokens = toSet(`sample gameplay trailer teaser screenshot screencast recording highlights replay demo
	featurette`)

// Camera, phone and capture-tool file names.
var reCamera = regexp.MustCompile(`(?i)^(?:vid|img|pxl|mvimg|dji|gopr|dsc|mov|mmexport|wx_camera|screenrecord(?:ing|er)?|screen[\s_-]?recording|屏幕录制|录屏)[\s_-]?\d`)

// Capture timestamps: "2025-01-03 22-11-05", "20250103_221105", "2025.01.03 - 22.11.05".
var reStamp = regexp.MustCompile(`(?:19|20)\d{2}[-._]?\d{2}[-._]?\d{2}[\s_\-T.]+\d{2}[-._:]?\d{2}[-._:]?\d{2}`)

// Games: recordings of them are named after them and must not match films
// (titles that are also films or series are left out).
var gameNames = []string{"影之刃零", "phantombladezero", "三角洲行动", "apexlegends", "apex英雄", "瓦罗兰特",
	"valorant", "无畏契约", "原神", "genshinimpact", "崩坏星穹铁道", "星穹铁道", "绝区零", "鸣潮", "王者荣耀",
	"和平精英", "绝地求生", "pubg", "csgo", "cs2", "counterstrike", "守望先锋", "overwatch", "fortnite",
	"堡垒之夜", "永劫无间", "黑神话悟空", "刺激战场", "暗区突围"}

// Names that are a game only when they are the whole title.
var gameExact = toSet(`三角洲 瓦 apex lol`)

func toSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// baseName strips the folders and a video extension.
func baseName(p string) string {
	name := p
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	if isVideoName(name) {
		name = name[:strings.LastIndexByte(name, '.')]
	}
	return name
}

// ParseName guesses title, year and episode numbering from a video file name.
func ParseName(fileName string) Guess {
	name := foldWidth(baseName(fileName))
	raw := name
	g := Guess{}

	movieMark := reMovieWord.MatchString(name) || reMovieCJK.MatchString(name)
	fps := reFps.MatchString(name)
	name = reFps.ReplaceAllString(name, " ")
	explicitEp := false

	var cn []string
	name = reCNBracket.ReplaceAllStringFunc(name, func(b string) string {
		inner := reCNBracket.FindStringSubmatch(b)[1]
		if t := cleanBracket(inner, &g, &explicitEp); t != "" {
			cn = append(cn, t)
		}
		return " "
	})
	var squares []string
	groupLead := strings.HasPrefix(strings.TrimSpace(name), "[")
	name = reSquare.ReplaceAllStringFunc(name, func(b string) string {
		squares = append(squares, reSquare.FindStringSubmatch(b)[1])
		return " "
	})
	if m := reParenYear.FindStringSubmatch(name); m != nil {
		setYear(&g, m[1])
		name = reParenYear.ReplaceAllString(name, " ")
	}
	if loc := reAnimeEp.FindStringSubmatchIndex(name); loc != nil {
		if n, _ := strconv.Atoi(name[loc[2]:loc[3]]); n > 0 && !(n >= 1900 && n <= 2099) {
			if g.Episode == 0 {
				g.Episode = n
			}
			name = name[:loc[0]]
		}
	}

	latin, cjk := titleFromText(name, &g, &explicitEp)
	if latin == "" && cjk == "" && len(cn) == 0 {
		latin, cjk = titleFromSquares(squares, groupLead, &g, &explicitEp)
	} else {
		squareNumbers(squares, &g)
	}

	var bracket string
	if len(cn) > 0 {
		bracket = cn[0]
	}
	switch {
	case latin != "":
		g.Title = latin
		g.AltTitle = firstNonEmpty(bracket, cjk)
	default:
		g.Title = firstNonEmpty(cjk, bracket)
		if bracket != "" && bracket != g.Title {
			g.AltTitle = bracket
		}
	}
	if g.AltTitle == g.Title {
		g.AltTitle = ""
	}
	if movieMark && !explicitEp {
		// "剧场版 … - 01" and "Movie 2" number films, not episodes.
		g.Episode = 0
		if g.Season > 0 && !explicitEp {
			g.Season = 0
		}
	}
	if g.Episode > 0 && g.Season == 0 {
		g.Season = 1
	}
	g.Kind = "movie"
	switch {
	case g.Season > 0 || g.Episode > 0:
		g.Kind, g.KindSure = "tv", true
	case movieMark:
		g.KindSure = true
	}
	g.rate(raw, fps, bracket != "")
	return g
}

// rate sets Confidence and Junk.
func (g *Guess) rate(raw string, fps, bracketTitle bool) {
	if isJunkName(raw) || isGame(g.Title) || isGame(g.AltTitle) {
		g.Junk = true
	}
	q := max(titleQuality(g.Title), titleQuality(g.AltTitle))
	if q < 0 {
		g.Junk = true
	}
	if g.Junk || q <= 0 {
		g.Confidence = 0
		return
	}
	c := q
	if g.Year > 0 {
		c += 20
	}
	if g.Episode > 0 || g.Season > 0 {
		c += 20
	}
	if reTagged.MatchString(raw) {
		c += 15
	}
	if bracketTitle {
		c += 10
	}
	if fps {
		c -= 30
	}
	g.Confidence = min(max(c, 0), 100)
}

// titleQuality: 0 no title, 15 a lone CJK character, 40 a very short or
// numeric title, 60 a real one; -1 a hash or a long number.
func titleQuality(t string) int {
	n := normTitle(t)
	if len(n) == 0 || genericDirs[string(n)] {
		return 0 // nothing, or "movie.mkv", "video.mp4"
	}
	if hashLike(string(n)) {
		return -1
	}
	cjk, lat := 0, 0
	for _, r := range n {
		switch {
		case isCJK(r):
			cjk++
		case unicode.IsLetter(r):
			lat++
		}
	}
	switch {
	case cjk >= 2 || lat >= 3:
		return 60
	case cjk == 1 && lat == 0:
		return 15
	}
	return 40
}

// hashLike: only hex digits, long, mixing letters and digits; or a long number.
func hashLike(s string) bool {
	digits, hex := 0, 0
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case r >= 'a' && r <= 'f':
			hex++
		default:
			return false
		}
	}
	if hex == 0 {
		return digits >= 8
	}
	return digits > 0 && digits+hex >= 12
}

func isJunkName(raw string) bool {
	if reJunkCJK.MatchString(raw) || reCamera.MatchString(strings.TrimSpace(raw)) || reStamp.MatchString(raw) {
		return true
	}
	for _, t := range reSplit.Split(strings.ToLower(raw), -1) {
		if junkTokens[strings.Trim(t, "-[]()【】")] {
			return true
		}
	}
	// Kodi's extras: "Film-trailer", "Film-sample".
	l := strings.ToLower(raw)
	for _, s := range []string{"-trailer", "-sample", "-featurette", "-behindthescenes"} {
		if strings.HasSuffix(l, s) {
			return true
		}
	}
	return false
}

func isGame(t string) bool {
	n := string(normTitle(t))
	if n == "" {
		return false
	}
	if gameExact[n] {
		return true
	}
	for _, gname := range gameNames {
		if rest, ok := strings.CutPrefix(n, gname); ok {
			if rest == "" {
				return true
			}
			r := []rune(rest)[0]
			if !unicode.IsLetter(r) {
				return true
			}
		}
	}
	return false
}

// cleanBracket extracts numbering from a 【】 block and returns the title left.
func cleanBracket(s string, g *Guess, explicitEp *bool) string {
	if m := reParenYear.FindStringSubmatch(s); m != nil {
		setYear(g, m[1])
		s = reParenYear.ReplaceAllString(s, " ")
	}
	if m := reSxEAny.FindStringSubmatch(s); m != nil {
		setSE(g, atoi(m[1]), atoi(m[2]))
		*explicitEp = true
		s = reSxEAny.ReplaceAllString(s, " ")
	}
	for _, m := range reCNMarker.FindAllStringSubmatch(s, -1) {
		applyCN(g, m[1], m[2])
		*explicitEp = true
	}
	s = strings.TrimSpace(reCNMarker.ReplaceAllString(s, " "))
	if m := reLeadNum.FindStringSubmatch(s); m != nil {
		rest := s[len(m[0]):]
		if hasCJK(rest) || strings.HasPrefix(m[1], "0") {
			s = rest
		}
	}
	for {
		t := reCutSuffix.ReplaceAllString(s, "")
		if t == s {
			break
		}
		s = t
	}
	s = trimPunct(s)
	if !hasLetter(s) || isStrongNoise(strings.ToLower(s)) {
		return ""
	}
	return s
}

type tokKind int

const (
	tWord tokKind = iota
	tPunct
	tYear
	tMarker
	tStrong
	tWeak
)

// titleFromText cuts the title out of the free text of a name and records
// year and numbering on g. It returns the Latin and CJK parts of the title.
func titleFromText(s string, g *Guess, explicitEp *bool) (latin, cjk string) {
	s = reDotCodec.ReplaceAllString(s, "$1$2")
	s = reDotAudio.ReplaceAllString(s, "$1$2$3")
	s = reSxEAny.ReplaceAllString(s, " $0 ")
	s = reCNMarker.ReplaceAllString(s, " 第$1$2 ")
	s = spaceCNNoDi(s)
	var toks []string
	for _, t := range reSplit.Split(s, -1) {
		if t != "" {
			toks = append(toks, t)
		}
	}
	maxYear := time.Now().Year() + 1
	cut := len(toks)
	yearAt := -1
	words := 0
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		k := classify(t)
		if i >= cut {
			// Past the title: only numbering ("第二季 第3集", "Episode 3") still counts.
			if k == tMarker {
				applyMarker(g, t)
				*explicitEp = true
			} else if l := strings.ToLower(t); (l == "episode" || l == "ep") && i+1 < len(toks) && reTokNum.MatchString(toks[i+1]) {
				setSE(g, 0, atoi(strings.SplitN(strings.ToLower(toks[i+1]), "v", 2)[0]))
				*explicitEp = true
			}
			continue
		}
		switch k {
		case tMarker:
			applyMarker(g, t)
			*explicitEp = true
			cut = i
		case tStrong:
			cut = i
		case tYear:
			if y := atoi(t); words > 0 && y <= maxYear {
				yearAt = i
			} else {
				words++
			}
		case tWord, tWeak:
			l := strings.ToLower(t)
			if (l == "season" || l == "episode" || l == "ep") && i+1 < len(toks) && reTokNum.MatchString(toks[i+1]) {
				n := atoi(strings.SplitN(strings.ToLower(toks[i+1]), "v", 2)[0])
				if l == "season" {
					setSE(g, n, 0)
				} else {
					setSE(g, 0, n)
				}
				*explicitEp = true
				cut = i
				break
			}
			words++
		}
	}
	end := cut
	if yearAt >= 0 {
		setYear(g, toks[yearAt])
		end = yearAt
	}
	title := toks[:end]
	var kept []string
	for _, t := range title {
		if hasLetter(t) || hasDigit(t) {
			kept = append(kept, t)
		}
	}
	if yearAt < 0 {
		for len(kept) > 0 && classify(kept[len(kept)-1]) == tWeak {
			kept = kept[:len(kept)-1]
		}
	}
	// "Show 05": a zero-padded number after the title is an episode.
	if n := len(kept); n >= 2 && reTokPad.MatchString(kept[n-1]) && hasLetter(strings.Join(kept[:n-1], "")) {
		if e := atoi(strings.SplitN(strings.ToLower(kept[n-1]), "v", 2)[0]); e > 0 {
			setSE(g, 0, e)
			kept = kept[:n-1]
		}
	}
	// A name that is only a number ("01.mkv") is an episode of the folder's show.
	if n := len(kept); n == 1 && reTokNum.MatchString(kept[0]) && len(kept[0]) <= 3 {
		if e := atoi(strings.SplitN(strings.ToLower(kept[0]), "v", 2)[0]); e > 0 {
			setSE(g, 0, e)
			kept = nil
		}
	}
	return splitScripts(kept)
}

// spaceCNNoDi sets "12集" (without 第) apart as its own token.
func spaceCNNoDi(s string) string {
	var b strings.Builder
	last := 0
	for _, m := range reCNNoDi.FindAllStringIndex(s, -1) {
		if strings.HasSuffix(strings.TrimRight(s[:m[0]], " "), "第") {
			continue
		}
		b.WriteString(s[last:m[0]])
		b.WriteString(" " + strings.ReplaceAll(s[m[0]:m[1]], " ", "") + " ")
		last = m[1]
	}
	b.WriteString(s[last:])
	return b.String()
}

// squareNumbers takes the episode (and year) from [] blocks next to a
// title found elsewhere: "[Group] Title [05][1080p]".
func squareNumbers(blocks []string, g *Guess) {
	for _, b := range blocks {
		b = strings.TrimSpace(b)
		if m := reSqEp.FindStringSubmatch(b); m != nil {
			n := atoi(m[1])
			switch {
			case n >= 1900 && n <= 2099:
				setYear(g, m[1])
			case n > 0 && n < 1900 && g.Episode == 0 && len(m[1]) <= 4 && !strings.HasSuffix(b, "0p"):
				g.Episode = n
			}
		}
	}
}

// titleFromSquares handles names made only of [] blocks: "[Group][Title][05][1080p]".
func titleFromSquares(blocks []string, groupLead bool, g *Guess, explicitEp *bool) (latin, cjk string) {
	var titles []string
	for _, b := range blocks {
		b = strings.TrimSpace(b)
		if reSqEp.MatchString(b) {
			squareNumbers([]string{b}, g)
			continue
		}
		allNoise := true
		for _, t := range reSplit.Split(b, -1) {
			if t == "" {
				continue
			}
			if k := classify(t); k != tStrong && k != tWeak && k != tPunct {
				allNoise = false
			}
		}
		if !allNoise && hasLetter(b) {
			titles = append(titles, b)
		}
	}
	if len(titles) == 0 {
		return "", ""
	}
	pick := titles[0]
	if len(titles) > 1 && groupLead {
		pick = titles[1] // the first block is the release group
	}
	return titleFromText(pick, g, explicitEp)
}

func classify(t string) tokKind {
	l := strings.ToLower(t)
	switch {
	case !hasLetter(t) && !hasDigit(t):
		return tPunct
	case reTokSxE.MatchString(t), reTokS.MatchString(t), reTokXxY.MatchString(t),
		reTokEp.MatchString(t), reTokCN.MatchString(t), reTokCNNo.MatchString(t):
		return tMarker
	case reTokYear.MatchString(t):
		return tYear
	case isStrongNoise(l):
		return tStrong
	case weakNoise[l], reTokVer.MatchString(l):
		return tWeak
	}
	return tWord
}

func isStrongNoise(l string) bool {
	if strongNoise[l] || reNoiseRes.MatchString(l) {
		return true
	}
	if i := strings.IndexByte(l, '-'); i > 0 {
		p := l[:i]
		return strongNoise[p] || reNoiseRes.MatchString(p)
	}
	if i := strings.IndexByte(l, '+'); i > 0 { // "Japanese+English" after a tag
		return strongNoise[l[:i]]
	}
	return false
}

func applyMarker(g *Guess, t string) {
	if m := reTokSxE.FindStringSubmatch(t); m != nil {
		setSE(g, atoi(m[1]), atoi(m[2]))
	} else if m := reTokS.FindStringSubmatch(t); m != nil {
		setSE(g, atoi(m[1]), 0)
	} else if m := reTokXxY.FindStringSubmatch(t); m != nil {
		setSE(g, atoi(m[1]), atoi(m[2]))
	} else if m := reTokEp.FindStringSubmatch(t); m != nil {
		setSE(g, 0, atoi(m[1]+m[2]))
	} else if m := reTokCN.FindStringSubmatch(t); m != nil {
		applyCN(g, m[1], m[2])
	} else if m := reTokCNNo.FindStringSubmatch(t); m != nil {
		setSE(g, 0, atoi(m[1]))
	}
}

func applyCN(g *Guess, num, unit string) {
	n := cnNum(num)
	if n <= 0 {
		return
	}
	if unit == "季" {
		setSE(g, n, 0)
	} else {
		setSE(g, 0, n)
	}
}

// setSE records numbering unless already known (【】 blocks are parsed first and win).
func setSE(g *Guess, season, episode int) {
	if season > 0 && g.Season == 0 {
		g.Season = season
	}
	if episode > 0 && g.Episode == 0 {
		g.Episode = episode
	}
}

func setYear(g *Guess, s string) {
	if y := atoi(s); y >= 1900 && y <= time.Now().Year()+1 && g.Year == 0 {
		g.Year = y
	}
}

/* ---------- Folders ---------- */

var reSeasonDir = regexp.MustCompile(`(?i)^(?:season|series|s)[\s._-]*(\d{1,2})(?:$|[\s._(\[-])`)
var reSeasonMark = regexp.MustCompile(`(?i)(?:^|[\s._\[(-])(?:s\d{1,2}|season[\s._-]*\d{1,2})(?:$|[\s._\])-])|第\s*[\d一二三四五六七八九十]+\s*季`)
var reSeasonDirCN = regexp.MustCompile(`^第\s*([\d一二三四五六七八九十]+)\s*季$`)

// Folder names that say nothing about what is inside.
var genericDirs = toSet(`movies movie films film 电影 影片 电影库 tv tvshows shows series 剧集 电视剧 美剧 日剧
	韩剧 国产剧 动漫 动画 番剧 新番 anime video videos 视频 downloads download 下载 media 媒体 媒体库 nas share
	shares public 新建文件夹 newfolder bdmv stream video_ts cd1 cd2 cd3 disc1 disc2 disk1 disk2 extras
	featurettes specials sample samples subs subtitles 4k 1080p 2160p uhd 合集 完结 收藏 library 影视
	home users desktop 桌面 recordings captures 录像 录屏 obs nvidia`)

func genericDir(name string) bool {
	return genericDirs[string(normTitle(name))] || genericDirs[strings.ToLower(strings.TrimSpace(name))]
}

func seasonDir(name string) (int, bool) {
	name = strings.TrimSpace(foldWidth(name))
	if m := reSeasonDir.FindStringSubmatch(name); m != nil {
		return atoi(m[1]), true
	}
	if m := reSeasonDirCN.FindStringSubmatch(name); m != nil {
		if n := cnNum(m[1]); n > 0 {
			return n, true
		}
	}
	return 0, false
}

// splitPath returns the file name of p and up to three folder names above
// it, nearest first. p is a Windows path, a UNC path, or a URL (smb://,
// https:// for WebDAV) whose host is left out.
func splitPath(p string) (file string, dirs []string) {
	isURL := strings.Contains(p, "://")
	unc := strings.HasPrefix(p, `\\`)
	if isURL {
		p = p[strings.Index(p, "://")+3:]
		if i := strings.IndexAny(p, "?#"); i >= 0 {
			p = p[:i]
		}
		if i := strings.IndexByte(p, '/'); i >= 0 {
			p = p[i+1:]
		} else {
			p = ""
		}
	}
	parts := strings.FieldsFunc(p, func(r rune) bool { return r == '/' || r == '\\' })
	if unc && len(parts) > 0 {
		parts = parts[1:] // the host
	}
	if len(parts) == 0 {
		return p, nil
	}
	if isURL {
		for i, s := range parts {
			if u, err := url.PathUnescape(s); err == nil {
				parts[i] = u
			}
		}
	}
	file = parts[len(parts)-1]
	for i := len(parts) - 2; i >= 0 && len(dirs) < 3; i-- {
		d := parts[i]
		if len(d) == 2 && d[1] == ':' { // a drive
			break
		}
		dirs = append(dirs, d)
	}
	return file, dirs
}

// ParsePath guesses from a file's full path: the file name first, the
// show folder when the name alone is weak ("Show/Season 1/E01.mkv",
// "Show (2019)/01.mkv"), and a season folder's number.
func ParsePath(fullPath string) Guess {
	file, dirs := splitPath(fullPath)
	g := ParseName(file)
	if g.Junk || len(dirs) == 0 {
		return g
	}
	i := 0
	season, inSeason := seasonDir(dirs[0])
	if inSeason {
		i = 1
	}
	for i < len(dirs) && genericDir(dirs[i]) {
		i++
	}
	if inSeason && season > 0 && (g.Season == 0 || g.Season == 1 && season != 1 && !reSxEAny.MatchString(file) && !strings.Contains(file, "季")) {
		g.Season = season
	}
	if inSeason {
		g.Kind, g.KindSure = "tv", true
	}
	if i >= len(dirs) {
		return g
	}
	fg := ParseName(dirs[i])
	if fg.Junk || fg.Confidence < MinConfidence-10 {
		return g
	}
	weakTitle := g.Title == "" && g.AltTitle == "" || g.Confidence < MinConfidence
	switch {
	case weakTitle:
		// The folder names the show (or film): "Show/Season 1/01.mkv".
		g.Title, g.AltTitle = fg.Title, fg.AltTitle
		if g.Year == 0 || inSeason {
			g.Year = fg.Year
		}
		if g.Season == 0 && fg.Season > 0 {
			g.Season = fg.Season
		}
		if g.Episode > 0 && g.Season == 0 {
			g.Season = 1
		}
		switch {
		case g.Season > 0 || g.Episode > 0:
			g.Kind, g.KindSure = "tv", true
		default:
			g.Kind, g.KindSure = fg.Kind, fg.KindSure
		}
		g.Confidence = max(g.Confidence, fg.Confidence)
	case related(g, fg):
		// "火星救援 (2015)/The.Martian.mkv": the folder adds what the name lacks.
		if g.Year == 0 && !(g.Kind == "tv" && g.Season > 1) {
			g.Year = fg.Year
		}
		for _, t := range []string{fg.Title, fg.AltTitle} {
			if g.AltTitle == "" && t != "" && hasCJK(t) != hasCJK(g.Title) {
				g.AltTitle = t
			}
		}
		if g.Season == 0 && fg.Season > 0 && g.Episode > 0 {
			g.Season = fg.Season
		}
		if !g.KindSure && fg.KindSure {
			g.Kind, g.KindSure = fg.Kind, true
		}
		if g.Year > 0 && g.Confidence < 100 {
			g.Confidence = min(100, max(g.Confidence, fg.Confidence))
		}
	case g.Kind == "tv" && g.Episode > 0 && g.AltTitle == "" && fg.Episode == 0 && fg.Title != "" && hasCJK(fg.Title) != hasCJK(g.Title):
		// An episode in a folder named in the other script, the show's
		// name: "安达与岛村/[Group] Adachi to Shimamura - 01.mkv". Its
		// romaji alone may match nothing a source lists under its Chinese
		// and Japanese names.
		g.AltTitle = fg.Title
	case g.Year == 0 && fg.Year > 0 && g.Kind == "movie" && fg.Kind == "movie" && fg.Episode == 0:
		// A film's own folder, "Title (Year)", maybe in the other language:
		// "火星救援 (2015)/The.Martian.mkv".
		g.Year = fg.Year
		for _, t := range []string{fg.Title, fg.AltTitle} {
			if g.AltTitle == "" && t != "" && hasCJK(t) != hasCJK(g.Title) {
				g.AltTitle = t
			}
		}
	}
	return g
}

// related: two guesses name the same thing (one title contains or nearly equals the other).
func related(a, b Guess) bool {
	for _, x := range []string{a.Title, a.AltTitle} {
		nx := simNorm(x)
		if len(nx) == 0 {
			continue
		}
		for _, y := range []string{b.Title, b.AltTitle} {
			ny := simNorm(y)
			if len(ny) == 0 {
				continue
			}
			if similarity(nx, ny) >= 0.6 || strings.Contains(string(nx), string(ny)) || strings.Contains(string(ny), string(nx)) {
				return true
			}
		}
	}
	return false
}

// splitScripts separates "火星救援 The Martian" into its Latin and CJK parts.
func splitScripts(toks []string) (latin, cjk string) {
	var lat, han []string
	latLetters := 0
	for _, t := range toks {
		if hasCJK(t) {
			han = append(han, t)
		} else {
			lat = append(lat, t)
			for _, r := range t {
				if unicode.IsLetter(r) {
					latLetters++
				}
			}
		}
	}
	if len(han) > 0 && latLetters >= 2 {
		return trimPunct(strings.Join(lat, " ")), trimPunct(strings.Join(han, " "))
	}
	all := trimPunct(strings.Join(toks, " "))
	if hasCJK(all) {
		return "", all
	}
	return all, ""
}

var cnDigits = map[rune]int{'一': 1, '二': 2, '两': 2, '三': 3, '四': 4, '五': 5, '六': 6, '七': 7, '八': 8, '九': 9}

// cnNum parses "12", "十二", "二十三" (up to 999).
func cnNum(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	total, cur := 0, 0
	for _, r := range s {
		switch r {
		case '百':
			if cur == 0 {
				cur = 1
			}
			total += cur * 100
			cur = 0
		case '十':
			if cur == 0 {
				cur = 1
			}
			total += cur * 10
			cur = 0
		default:
			d, ok := cnDigits[r]
			if !ok {
				return 0
			}
			cur = d
		}
	}
	return total + cur
}

func foldWidth(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 0xFF01 && r <= 0xFF5E:
			return r - 0xFEE0
		case r == 0x3000:
			return ' '
		}
		return r
	}, s)
}

func isCJK(r rune) bool {
	return unicode.Is(unicode.Han, r) || unicode.Is(unicode.Hiragana, r) ||
		unicode.Is(unicode.Katakana, r) || unicode.Is(unicode.Hangul, r)
}

func hasCJK(s string) bool {
	for _, r := range s {
		if isCJK(r) {
			return true
		}
	}
	return false
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

func hasDigit(s string) bool {
	for _, r := range s {
		if unicode.IsDigit(r) {
			return true
		}
	}
	return false
}

func trimPunct(s string) string {
	return strings.TrimFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if s != "" {
			return s
		}
	}
	return ""
}
