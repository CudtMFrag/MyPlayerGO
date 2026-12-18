package scrape

import (
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"
)

// Matching thresholds. A candidate is picked automatically only when its
// title similarity is at least minTitleSim, its total score at least
// minScore, and it beats the runner-up by at least minMargin.
const (
	minTitleSim = 0.75
	minScore    = 0.85
	minMargin   = 0.08

	yearExact     = 0.15
	yearNear      = 0.05
	yearMismatch  = -0.25
	kindMatch     = 0.05
	kindMismatch  = -0.10
	kindSure      = 0.10  // the name says film (剧场版, The Movie) or episode (S01E02)
	kindSureMiss  = -0.30 // ...and the candidate is the other kind
	popWeight     = 0.15  // relative popularity among the candidates (log scale)
	confirmedSim  = 0.80  // floor for a result ranked #1 for both Title and AltTitle
	numberPenalty = 0.85  // factor when both titles carry numbers and they differ
)

// cand is a search result plus what scoring needs.
type cand struct {
	Candidate
	popularity float64
	firstFor   map[string]bool // normalized queries this result came first for
	aliases    []string        // other known names (Bangumi's 别名)
	sim        float64
}

// normTitle lowercases, folds full-width forms and keeps only letters and digits.
func normTitle(s string) []rune {
	var out []rune
	for _, r := range foldWidth(s) {
		r = unicode.ToLower(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			out = append(out, r)
		}
	}
	return out
}

// Words that mark a film in some names of it but not in others:
// "Chainsaw Man – The Movie: Reze Arc" is "剧场版 链锯人 蕾塞篇" is "电锯人蕾赛篇".
var reSimStrip = regexp.MustCompile(`(?i)\bthe\s+movie\b|\bmovie\b|\bgekijou?ban\b|剧场版|劇場版|电影版|電影版|大电影|大電影`)

// simNorm is normTitle without film markers (unless nothing else is left).
func simNorm(s string) []rune {
	if n := normTitle(reSimStrip.ReplaceAllString(s, " ")); len(n) > 0 {
		return n
	}
	return normTitle(s)
}

// similarity of two normalized titles in [0,1]: edit-distance ratio, with
// credit for containment (and more for a CJK prefix such as 更衣人偶 in
// 更衣人偶坠入爱河, as Chinese file names often use the short name).
func similarity(a, b []rune) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	if string(a) == string(b) {
		return 1
	}
	long, short := a, b
	if len(short) > len(long) {
		long, short = short, long
	}
	s := 1 - float64(levenshtein(a, b))/float64(len(long))
	ratio := float64(len(short)) / float64(len(long))
	cjk := hasCJK(string(short))
	switch {
	case cjk && len(short) >= 2 && strings.HasPrefix(string(long), string(short)):
		s = math.Max(s, 0.6+0.4*ratio)
	case (cjk && len(short) >= 2 || len(short) >= 4) && strings.Contains(string(long), string(short)):
		s = math.Max(s, 0.45+0.45*ratio)
	}
	return s
}

// numbersDiffer reports whether both titles contain numbers (digits or
// Chinese numerals such as 第二季) and the sequences differ.
func numbersDiffer(a, b []rune) bool {
	na, nb := numbers(a), numbers(b)
	return len(na) > 0 && len(nb) > 0 && !slices.Equal(na, nb)
}

func numbers(s []rune) []int {
	var out []int
	for i := 0; i < len(s); {
		j := i
		switch {
		case unicode.IsDigit(s[i]):
			for j < len(s) && unicode.IsDigit(s[j]) {
				j++
			}
			out = append(out, atoi(string(s[i:j])))
		case strings.ContainsRune("一二三四五六七八九十两", s[i]):
			for j < len(s) && strings.ContainsRune("零一二三四五六七八九十百两", s[j]) {
				j++
			}
			out = append(out, cnNum(string(s[i:j])))
		default:
			j++
		}
		i = j
	}
	return out
}

func levenshtein(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// titleSim is the best similarity between the guess's titles and the
// candidate's localized and original titles and aliases.
func titleSim(g Guess, c *cand) float64 {
	best := 0.0
	names := append([]string{c.Title, c.OriginalTitle}, c.aliases...)
	for _, q := range []string{g.Title, g.AltTitle} {
		nq := simNorm(q)
		if len(nq) == 0 {
			continue
		}
		for _, t := range names {
			nt := simNorm(t)
			sim := similarity(nq, nt)
			if numbersDiffer(nq, nt) {
				sim *= numberPenalty // "Season 2" is not "Season 3"
			}
			best = math.Max(best, sim)
		}
	}
	if best < confirmedSim && confirmed(g, c) {
		best = confirmedSim
	}
	return best
}

// confirmed reports whether the source ranked c first for both of the guess's titles.
func confirmed(g Guess, c *cand) bool {
	a, b := string(normTitle(g.Title)), string(normTitle(g.AltTitle))
	return a != "" && b != "" && a != b && c.firstFor[a] && c.firstFor[b]
}

// scoreAll scores every candidate against g and sorts them best first.
// Popularity counts relative to the same source's candidates (the
// sources measure it differently).
func scoreAll(g Guess, cs []*cand) {
	maxPops := map[string]float64{}
	for _, c := range cs {
		maxPops[c.Source] = math.Max(maxPops[c.Source], c.popularity)
	}
	for _, c := range cs {
		c.sim = titleSim(g, c)
		s := c.sim
		if g.Year > 0 && c.Year > 0 {
			switch d := abs(g.Year - c.Year); {
			case d == 0:
				s += yearExact
			case d == 1:
				s += yearNear
			case c.Kind == "tv" && g.Season > 1:
				// A later season's year is not the show's first-air year.
			default:
				s += yearMismatch
			}
		}
		switch {
		case g.Kind == "":
		case g.KindSure && g.Kind == c.Kind:
			s += kindSure
		case g.KindSure:
			s += kindSureMiss
		case g.Kind == c.Kind:
			s += kindMatch
		default:
			s += kindMismatch
		}
		if maxPop := maxPops[c.Source]; maxPop > 0 && c.popularity > 0 {
			s += popWeight * math.Log10(1+c.popularity) / math.Log10(1+maxPop)
		}
		c.Score = math.Round(s*1000) / 1000
	}
	sort.SliceStable(cs, func(i, j int) bool { return cs[i].Score > cs[j].Score })
}

// pick returns the best candidate if it is a confident, unambiguous match.
// cs must be sorted by scoreAll.
func pick(cs []*cand) (*cand, bool) {
	if len(cs) == 0 {
		return nil, false
	}
	top := cs[0]
	if top.sim < minTitleSim || top.Score < minScore {
		return nil, false
	}
	if len(cs) > 1 && top.Score-cs[1].Score < minMargin {
		return nil, false
	}
	return top, true
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
