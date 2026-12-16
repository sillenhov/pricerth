package numfmt

import (
	"regexp"
	"strings"
)

var modNumber = regexp.MustCompile(`[+\-−]?\d+(?:\.\d+)?%?`)

// ModValues keeps the signs and units of independent rolls in text order.
// Only join a pair as a range when the modifier explicitly says "to".
// For combined stats, totals replaces each magnitude while retaining its unit.
func ModValues(text string, totals ...string) string {
	locs := modNumber.FindAllStringIndex(text, -1)
	var out strings.Builder
	for i, loc := range locs {
		n := strings.ReplaceAll(text[loc[0]:loc[1]], "-", "−")
		if len(totals) == len(locs) {
			n = strings.TrimRight(n, "0123456789.%") + totals[i] + strings.TrimLeft(n, "+−0123456789.")
		}
		if i > 0 {
			if strings.TrimSpace(text[locs[i-1][1]:loc[0]]) == "to" {
				out.WriteString("–")
			} else {
				out.WriteString(" / ")
			}
		}
		out.WriteString(n)
	}
	return out.String()
}
