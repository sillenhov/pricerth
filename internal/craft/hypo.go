package craft

import (
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

// addedRoll is an added roll parsed into the mods a real advanced copy would carry.
type addedRoll struct {
	mods []parser.Mod
	text string // the mods' Text, "\n" between them
	ok   bool
}

// rollCache keeps parsed added rolls for one checked item: the same roll recurs across strengths, omens
// and removals, and parsing is the costly part of a hypothetical.
type rollCache map[string]addedRoll

// hypothetical is the checked item after outcome o of a step of kind kind (spec §6.1): the removed
// modifier's header group dropped, the added roll appended under a header one above the item's highest.
// removed and added are the printed lines ("\n" between them; "" for none). ok is false when the added
// roll's text is not known (§4.5); hyp is then nil.
func hypothetical(p *parser.Item, it *htc.Item, kind Kind, o htc.Outcome) (hyp *parser.Item, removed, added string, ok bool) {
	return hypotheticalWith(nil, p, it, kind, o)
}

func hypotheticalWith(cache rollCache, p *parser.Item, it *htc.Item, kind Kind, o htc.Outcome) (*parser.Item, string, string, bool) {
	return hypotheticalValues(cache, p, it, kind, o, middle)
}
func hypotheticalValues(cache rollCache, p *parser.Item, it *htc.Item, kind Kind, o htc.Outcome, pick rollValue) (*parser.Item, string, string, bool) {
	h := *p
	h.Mods = make([]parser.Mod, 0, len(p.Mods)+2)
	var removed string
	if o.Removed >= 0 {
		if it == nil || o.Removed >= len(it.Mods) || it.Mods[o.Removed].Header <= 0 {
			return nil, "", "", false
		}
		header := it.Mods[o.Removed].Header
		var gone []string
		for _, m := range p.Mods {
			if m.Header == header {
				gone = append(gone, m.Text)
				continue
			}
			h.Mods = append(h.Mods, m)
		}
		if len(gone) == 0 {
			return nil, "", "", false
		}
		removed = strings.Join(gone, "\n")
	} else {
		h.Mods = append(h.Mods, p.Mods...)
	}
	if o.Added == nil {
		return &h, removed, "", true
	}
	var a addedRoll
	if cache != nil {
		a = parseRoll(cache, p, kind, o.Added)
	} else {
		a = parseWithValues(p, kind, o.Added, pick)
	}
	if !a.ok {
		return nil, removed, "", false
	}
	top := 0
	for _, m := range p.Mods {
		top = max(top, m.Header)
	}
	for _, m := range a.mods {
		m.Header = top + 1
		h.Mods = append(h.Mods, m)
	}
	return &h, removed, a.text, true
}

// parseRoll renders r as an advanced copy writes it and parses it from a minimal item of the checked
// item's class, base and level (spec §6.1), so the matcher picks the class-specific stat variants.
func parseRoll(cache rollCache, p *parser.Item, kind Kind, r *htc.Roll) addedRoll {
	key := fmt.Sprintf("%s|%s|%s|%d|%q|%v", kind, r.Side, r.TierName, r.Tier, r.Text, r.Ranges)
	if a, ok := cache[key]; ok {
		return a
	}
	a := parseRollText(p, kind, r)
	if cache != nil {
		cache[key] = a
	}
	return a
}

func parseRollText(p *parser.Item, kind Kind, r *htc.Roll) addedRoll {
	return parseWithValues(p, kind, r, middle)
}
func parseWithValues(p *parser.Item, kind Kind, r *htc.Roll, pick rollValue) addedRoll {
	lines, ok := rolledLines(r, pick)
	if !ok {
		return addedRoll{}
	}
	var side string
	switch r.Side {
	case "prefix":
		side = "Prefix"
	case "suffix":
		side = "Suffix"
	default:
		return addedRoll{}
	}
	var prefix string
	switch kind {
	case KindDesecrate:
		prefix = "Desecrated "
	case KindEssence:
		prefix = "Crafted "
	}
	header := "{ " + prefix + side + " Modifier }"
	if r.Tier > 0 {
		name := ""
		if r.TierName != "" {
			name = fmt.Sprintf(" %q", r.TierName)
		}
		header = fmt.Sprintf("{ %s%s Modifier%s (Tier: %d) }", prefix, side, name, r.Tier)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Item Class: %s\nRarity: Rare\nHypothetical\n%s\n--------\n", p.Class, p.BaseType)
	if p.ItemLevel > 0 {
		fmt.Fprintf(&b, "Item Level: %d\n--------\n", p.ItemLevel)
	}
	b.WriteString(header + "\n" + strings.Join(lines, "\n") + "\n")
	q, err := parser.Parse(b.String())
	if err != nil || len(q.Dropped) > 0 {
		return addedRoll{}
	}
	var a addedRoll
	var texts []string
	for _, m := range q.Mods {
		if m.Affix != parser.AffixPrefix && m.Affix != parser.AffixSuffix {
			return addedRoll{}
		}
		a.mods = append(a.mods, m)
		texts = append(texts, m.Text)
	}
	if len(a.mods) == 0 {
		return addedRoll{}
	}
	a.text, a.ok = strings.Join(texts, "\n"), true
	return a
}

// numberRe is a number as the parser reads one from a mod line (the value, with its written sign).
var numberRe = regexp.MustCompile(`[+-]?\d+(?:\.\d+)?`)

// rerolled reports whether a Divine Orb rerolls the mod: implicit and explicit modifiers, fractured
// ones excepted (R11), that carry ranges from the advanced copy.
func rerolled(m parser.Mod) bool {
	switch m.Type {
	case parser.ModImplicit, parser.ModExplicit, parser.ModDesecrated, parser.ModCrafted:
		return len(m.Ranges) > 0
	}
	return false
}

// reroll is the item after one Divine Orb (spec §6.4, R12): every rerolled mod gets a uniform
// value in each of its ranges, at the precision the copy writes it with, written into its Text
// in order; a mod under "— N% Increased" gets its printed value drawn in its printed range, and
// the increased value in its Text (rerollIncreased). A number printed without a range is a
// constant of the wording ("retain 40% of Glory", "per 100 maximum Life"), which a Divine Orb
// does not change: it keeps its value. The parser trims such trailing numbers from Ranges, so a
// missing trailing range is the zero range. ok is false when a mod's numbers cannot be told
// apart (more ranges than values, or a text whose number count is not its values'), so the
// reroll's text is not known.
func reroll(p *parser.Item, rng *rand.Rand) (*parser.Item, bool) {
	h := *p
	h.Mods = append([]parser.Mod(nil), p.Mods...)
	for i := range h.Mods {
		m := &h.Mods[i]
		if !rerolled(*m) {
			continue
		}
		spots := numberRe.FindAllStringIndex(m.Text, -1)
		if len(spots) != len(m.Values) || len(m.Ranges) > len(m.Values) {
			return nil, false
		}
		values := make([]float64, len(m.Values))
		if m.Increased != 0 {
			if !rerollIncreased(m, values, rng) {
				return nil, false
			}
		} else {
			for j := range values {
				values[j] = m.Values[j]
				if r := rangeAt(m.Ranges, j); r != (parser.Range{}) {
					values[j] = uniform(r, decimals(m.Values[j]), rng)
				}
			}
		}
		var b strings.Builder
		last := 0
		for j, s := range spots {
			b.WriteString(m.Text[last:s[0]])
			var sign byte
			if c := m.Text[s[0]]; c == '+' || c == '-' {
				sign = c
			}
			b.WriteString(signed(sign, values[j]))
			last = s[1]
		}
		b.WriteString(m.Text[last:])
		m.Text, m.Values = b.String(), values
	}
	return &h, true
}

// rerollIncreased rerolls a modifier under "— N% Increased" (parser.Mod.Increased): each printed
// value with a range is drawn uniformly in its printed range at the printed precision, and the
// effective value (values[j], for the text) follows from it by the parser's rule (increase). A
// number printed without a range (a constant of the wording, "retain 40% of Glory"; the parser
// trims trailing ones from Ranges, rangeAt) is neither drawn nor increased: it keeps its printed
// value. A value the parser left as printed in a modifier with an Unscalable line stays as drawn
// (such a line is not increased). It sets m.PrintedValues; false when the printed numbers do not
// pair with the effective ones.
func rerollIncreased(m *parser.Mod, values []float64, rng *rand.Rand) bool {
	if len(m.PrintedValues) != len(m.Values) || len(m.PrintedRanges) != len(m.Ranges) || len(m.Ranges) > len(m.Values) {
		return false
	}
	printed := slices.Clone(m.PrintedValues)
	for j := range values {
		values[j] = m.PrintedValues[j]
		r := rangeAt(m.PrintedRanges, j)
		if r == (parser.Range{}) {
			continue
		}
		printed[j] = uniform(r, decimals(m.PrintedValues[j]), rng)
		values[j] = printed[j]
		if !m.Unscalable || m.Values[j] != m.PrintedValues[j] {
			values[j] = increase(printed[j], m.Increased, printedDecimal(*m, j))
		}
	}
	m.PrintedValues = printed
	return true
}

// rangeAt is the range of number j: the zero range (printed without one) past the end of ranges, which
// the parser trims of trailing zero ranges.
func rangeAt(ranges []parser.Range, j int) parser.Range {
	if j < len(ranges) {
		return ranges[j]
	}
	return parser.Range{}
}

// increase is v under a header "— n% Increased" as the parser makes a modifier's effective number of
// its printed one (parser.Mod.Increased): v + v × n / 100, truncated toward zero to an integer, or to
// two decimals for a number written with decimals, after adding the parser's epsilon. A copy of the
// parser's incrRoll (internal/parser/mods.go), which is unexported; TestIncreaseMatchesParser pins it.
func increase(v float64, n int, decimal bool) float64 {
	rounding := 1.0
	if decimal {
		rounding = 100
	}
	res := v + v*float64(n)/100
	return math.Trunc((res+0x1p-52)*rounding) / rounding
}

// printedDecimal: the printed number j of m (a modifier under "— N% Increased") is written with
// decimals, its value or an end of its range.
func printedDecimal(m parser.Mod, j int) bool {
	d := decimals(m.PrintedValues[j])
	if j < len(m.PrintedRanges) {
		d = max(d, decimals(m.PrintedRanges[j].Min), decimals(m.PrintedRanges[j].Max))
	}
	return d > 0
}

// uniform draws a value of r at the precision of its ends or of the rolled value (whichever writes
// more decimals), every value at that precision equally likely.
func uniform(r parser.Range, valueDecimals int, rng *rand.Rand) float64 {
	p := math.Pow(10, float64(max(decimals(r.Min), decimals(r.Max), valueDecimals)))
	lo, hi := math.Round(r.Min*p), math.Round(r.Max*p)
	if hi < lo {
		lo, hi = hi, lo
	}
	return (lo + float64(rng.IntN(int(hi-lo)+1))) / p
}
