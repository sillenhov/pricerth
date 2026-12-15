package parser

import (
	"regexp"
	"strconv"
	"strings"
)

// header is the parsed form of an advanced-format mod header such as
// { Prefix Modifier "Hoarder's" (Tier: 1) — Elemental, Fire }.
type header struct {
	typ   ModType
	affix Affix
	name  string
	tier  int
	tags  []string
}

var (
	headerRe     = regexp.MustCompile(`^\{+\s*(.*?)\s*\}+$`)
	headerHeadRe = regexp.MustCompile(`^([^"(]+?)(?:\s+"([^"]*)")?(?:\s*\(Tier: (\d+)\))?(?:\s*\(Rank: (\d+)\))?$`)
)

// parseHeader recognizes an advanced-format header line. Anything after a
// second " — " (e.g. "— 22% Increased") is ignored.
func parseHeader(line string) (header, bool) {
	m := headerRe.FindStringSubmatch(line)
	if m == nil {
		return header{}, false
	}
	parts := strings.Split(m[1], " — ")
	var h header
	kind := strings.TrimSpace(parts[0])
	if hm := headerHeadRe.FindStringSubmatch(kind); hm != nil {
		kind, h.name = hm[1], hm[2]
		h.tier, _ = strconv.Atoi(hm[3])
	}
	h.typ, h.affix = classifyHeader(kind)
	if len(parts) > 1 {
		for _, tag := range strings.Split(parts[1], ",") {
			if tag = strings.TrimSpace(tag); tag != "" {
				h.tags = append(h.tags, tag)
			}
		}
	}
	return h, true
}

// classifyHeader maps a header kind ("Fractured Prefix Modifier",
// "Corruption Enhancement", ...) to the mod's stat category and affix.
func classifyHeader(kind string) (ModType, Affix) {
	k := strings.ToLower(kind)
	affix := AffixNone
	switch {
	case strings.Contains(k, "prefix"):
		affix = AffixPrefix
	case strings.Contains(k, "suffix"):
		affix = AffixSuffix
	case strings.Contains(k, "unique"):
		affix = AffixUnique
	case strings.Contains(k, "implicit"):
		affix = AffixImplicit
	}
	switch {
	case strings.Contains(k, "enhancement"):
		return ModEnchant, affix
	case strings.Contains(k, "fractured"):
		return ModFractured, affix
	case strings.Contains(k, "desecrated"):
		return ModDesecrated, affix
	case strings.Contains(k, "crafted"):
		return ModCrafted, affix
	case strings.Contains(k, "implicit"):
		return ModImplicit, affix
	}
	return ModExplicit, affix
}

// typeSuffixes are the plain-format markers at the end of a mod line.
var typeSuffixes = []struct {
	suffix string
	typ    ModType
}{
	{" (implicit)", ModImplicit},
	{" (enchant)", ModEnchant},
	{" (added rune)", ModRune},
	{" (rune)", ModRune},
	{" (crafted)", ModCrafted},
	{" (fractured)", ModFractured},
	{" (desecrated)", ModDesecrated},
	{" (mutated)", ModExplicit},
	{" (augmented)", ""},
}

const unscalableSuffix = " — Unscalable Value"

// cleanLine is one mod line with its decorations removed.
type cleanLine struct {
	text       string  // stat-matchable text, e.g. "+82 to Armour"
	typ        ModType // from a "(rune)"-style suffix; "" if none
	unscalable bool
	values     []float64
	ranges     []Range // aligned with values; trailing values without a range are omitted
}

var (
	thousandsRe = regexp.MustCompile(`(\d),(\d{3})\b`)
	rollRe      = regexp.MustCompile(`([+-]?\d+(?:\.\d+)?)(?:\((-?\d+(?:\.\d+)?)(?:-(-?\d+(?:\.\d+)?))?\))?`)
)

// cleanModLine strips type suffixes, "— Unscalable Value", thousands separators
// and roll ranges ("19(16-19)%" -> "19%") from a mod line and collects its values.
func cleanModLine(raw string) cleanLine {
	var c cleanLine
	s := strings.TrimSpace(raw)
	for changed := true; changed; {
		changed = false
		if strings.HasSuffix(s, unscalableSuffix) {
			s, c.unscalable, changed = strings.TrimSuffix(s, unscalableSuffix), true, true
		}
		for _, ts := range typeSuffixes {
			if strings.HasSuffix(s, ts.suffix) {
				s, changed = strings.TrimSuffix(s, ts.suffix), true
				if ts.typ != "" && c.typ == "" {
					c.typ = ts.typ
				}
			}
		}
	}
	// Some copies end option stats with empty parentheses: "Allocates Incendiary()".
	s = strings.TrimSuffix(s, "()")
	for thousandsRe.MatchString(s) {
		s = thousandsRe.ReplaceAllString(s, "$1$2")
	}

	var b strings.Builder
	last := 0
	ranged := -1 // index of the last value that had a range
	for _, m := range rollRe.FindAllStringSubmatchIndex(s, -1) {
		b.WriteString(s[last:m[0]])
		num := s[m[2]:m[3]]
		b.WriteString(num)
		last = m[1]
		v, _ := strconv.ParseFloat(num, 64)
		c.values = append(c.values, v)
		r := Range{}
		if m[4] >= 0 {
			lo, _ := strconv.ParseFloat(s[m[4]:m[5]], 64)
			hi := lo
			if m[6] >= 0 {
				hi, _ = strconv.ParseFloat(s[m[6]:m[7]], 64)
			}
			if lo > hi {
				lo, hi = hi, lo
			}
			r = Range{Min: lo, Max: hi}
			ranged = len(c.values) - 1
		}
		c.ranges = append(c.ranges, r)
	}
	b.WriteString(s[last:])
	c.text = b.String()
	c.ranges = c.ranges[:ranged+1]
	if len(c.ranges) == 0 {
		c.ranges = nil
	}
	return c
}

// buildMod combines one or more cleaned lines of one stat (all with the same
// suffix type) into a Mod. h may be nil for lines outside an advanced header.
func buildMod(raws []string, lines []cleanLine, h *header) Mod {
	var m Mod
	var texts []string
	for _, l := range lines {
		texts = append(texts, l.text)
		m.Unscalable = m.Unscalable || l.unscalable
		if l.ranges != nil {
			for len(m.Ranges) < len(m.Values) {
				m.Ranges = append(m.Ranges, Range{})
			}
			m.Ranges = append(m.Ranges, l.ranges...)
		}
		m.Values = append(m.Values, l.values...)
	}
	m.Text = strings.Join(texts, "\n")
	m.Raw = strings.Join(raws, "\n")

	m.Type = lines[0].typ // a line suffix beats the header
	if h != nil {
		if m.Type == "" {
			m.Type = h.typ
		}
		m.Affix, m.Name, m.Tier = h.affix, h.name, h.tier
		m.Tags = append([]string(nil), h.tags...)
	}
	switch {
	case m.Type == "":
		m.Type = ModExplicit
	case m.Type == ModImplicit && h == nil:
		m.Affix = AffixImplicit
	}
	if strings.HasPrefix(m.Text, "Grants Skill:") {
		m.Type = ModSkill
	}
	return m
}

// modsFromLines turns consecutive raw mod lines (all under header h, or all
// outside a header when h is nil) into mods, joining multi-line stats. With
// typedOnly, lines without a "(rune)"-style suffix are dropped: in the advanced
// format every real mod outside a header carries one.
func modsFromLines(raws []string, h *header, typedOnly bool) []Mod {
	lines := make([]cleanLine, len(raws))
	texts := make([]string, len(raws))
	for i, r := range raws {
		lines[i] = cleanModLine(r)
		texts[i] = lines[i].text
	}
	var mods []Mod
	for _, g := range groupMultiLine(texts) {
		if !sameType(lines[g[0]:g[1]]) {
			// A multi-line template never mixes suffix types; treat the lines separately.
			for i := g[0]; i < g[1]; i++ {
				mods = appendMod(mods, raws[i:i+1], lines[i:i+1], h, typedOnly)
			}
			continue
		}
		mods = appendMod(mods, raws[g[0]:g[1]], lines[g[0]:g[1]], h, typedOnly)
	}
	return mods
}

func appendMod(mods []Mod, raws []string, lines []cleanLine, h *header, typedOnly bool) []Mod {
	if typedOnly && lines[0].typ == "" && !strings.HasPrefix(lines[0].text, "Grants Skill:") {
		return mods
	}
	return append(mods, buildMod(raws, lines, h))
}

func sameType(lines []cleanLine) bool {
	for _, l := range lines[1:] {
		if l.typ != lines[0].typ {
			return false
		}
	}
	return true
}

var noteRe = regexp.MustCompile(`^Note:\s*(~b/o|~price)\s+(\d+(?:\.\d+)?(?:/\d+(?:\.\d+)?)?)\s+(\S.*)$`)

// parseNote parses "Note: ~b/o 5 chaos"; nil when the note is not a price.
func parseNote(line string) *PriceNote {
	m := noteRe.FindStringSubmatch(strings.TrimSpace(line))
	if m == nil {
		return nil
	}
	amount := m[2]
	var v float64
	if num, den, ok := strings.Cut(amount, "/"); ok {
		n, _ := strconv.ParseFloat(num, 64)
		d, _ := strconv.ParseFloat(den, 64)
		if d == 0 {
			return nil
		}
		v = n / d
	} else {
		v, _ = strconv.ParseFloat(amount, 64)
	}
	return &PriceNote{Kind: m[1], Amount: v, Currency: strings.TrimSpace(m[3])}
}
