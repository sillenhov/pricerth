package parser

import (
	_ "embed"
	"regexp"
	"sort"
	"strings"
)

// multiLineStatsText lists the trade stat templates that span several lines,
// separated by blank lines. It is generated from the stats snapshot by
// TestMultiLineListMatchesStatsSnapshot (-update) so the parser can tell a
// genuinely multi-line stat from two stats under one advanced header without
// loading the stat index.
//
//go:embed multiline_stats.txt
var multiLineStatsText string

// multiLineStats maps the skeleton of a template's first line to the line
// skeletons of every multi-line template starting with it, longest first.
var multiLineStats = buildMultiLineStats(multiLineStatsText)

func buildMultiLineStats(text string) map[string][][]string {
	out := map[string][][]string{}
	for _, block := range strings.Split(strings.TrimSpace(text), "\n\n") {
		var sk []string
		for _, line := range strings.Split(block, "\n") {
			sk = append(sk, lineSkeleton(line))
		}
		if len(sk) < 2 {
			continue
		}
		out[sk[0]] = append(out[sk[0]], sk)
	}
	for _, tpls := range out {
		sort.SliceStable(tpls, func(i, j int) bool { return len(tpls[i]) > len(tpls[j]) })
	}
	return out
}

var (
	markupWithTagRe = regexp.MustCompile(`\[[^\]|]*\|([^\]]*)\]`)
	markupRe        = regexp.MustCompile(`\[([^\]|]*)\]`)
	anAdditionalRe  = regexp.MustCompile(`(?i)\ban additional\b`)
	skeletonNumRe   = regexp.MustCompile(`[+-]?(?:\d+(?:\.\d+)?|#)`)
	pluralRe        = regexp.MustCompile(`\b([a-z]{3,})s\b`)
)

// lineSkeleton reduces one line of mod text or of a stat template to a
// comparable form: [Tag|Text] markup resolved to Text, "an additional" and
// every number or "#" (with its sign) replaced by "#", lower case, spaces
// collapsed, and a trailing "s" dropped from words of four letters or more
// (templates say "# use remaining" where items say "10 uses remaining").
func lineSkeleton(s string) string {
	s = markupWithTagRe.ReplaceAllString(s, "$1")
	s = markupRe.ReplaceAllString(s, "$1")
	s = anAdditionalRe.ReplaceAllString(s, "# additional")
	s = skeletonNumRe.ReplaceAllString(s, "#")
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	return pluralRe.ReplaceAllString(s, "$1")
}

// groupMultiLine splits consecutive cleaned mod lines into stats: each group is
// a single line, or several lines that together form one multi-line template.
// Groups are returned as [start, end) index pairs.
func groupMultiLine(texts []string) [][2]int {
	var groups [][2]int
	for i := 0; i < len(texts); {
		n := multiLineLen(texts[i:])
		groups = append(groups, [2]int{i, i + n})
		i += n
	}
	return groups
}

// multiLineLen returns how many of the leading lines form one multi-line stat (1 if none).
func multiLineLen(texts []string) int {
	for _, tpl := range multiLineStats[lineSkeleton(texts[0])] {
		if len(tpl) > len(texts) {
			continue
		}
		match := true
		for j := 1; j < len(tpl); j++ {
			if lineSkeleton(texts[j]) != tpl[j] {
				match = false
				break
			}
		}
		if match {
			return len(tpl)
		}
	}
	return 1
}
