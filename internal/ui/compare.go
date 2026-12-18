package ui

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"pricerth/internal/modvalue"
	"pricerth/internal/numfmt"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// The comparison tooltip (overlay spec §7.2): the listed item against yours
// as a yours/theirs table. Pure; no GTK.

// compareFunc compares a listed item with the user's. It is price.Compare;
// the demo may substitute it through Options.
type compareFunc func(mine, theirs *price.ItemSummary) price.Comparison

// tooltipWidth is the tooltip's width (spec §7.2).
const tooltipWidth = 440

// Row classes of the theirs column.
const (
	tipHigher = "higher" // Verdigris: theirs is higher (or only theirs has it)
	tipLower  = "lower"  // Rust: theirs is lower (or lacks it)
	tipEqual  = "equal"  // Ash
)

// tipRow is one stat line: label, yours, theirs.
type tipRow struct {
	Label   string
	Key     bool   // "key" after the label, in Brass
	Ignored bool   // trash: "ignored" at the far right, values in Ash
	Yours   string // "–" when yours lacks it; "" without your item
	Theirs  string // "–" when theirs lacks it
	Class   string // tipHigher, tipLower, tipEqual; "" for ignored rows and without a comparison
}

// tipView is everything the tooltip shows. OK is false when the listing has
// no item details (bulk offers, old cache): no tooltip.
type tipView struct {
	totals      []totalLine
	OK          bool
	Title       string
	RarityClass string
	Price       string // in the overlay's unit: "19.3 ex"
	Info        string // "Topaz Ring, level 82, listed 14 h ago"
	Match       string // "61% match"; "" without your item
	Reason      string // why it cannot be compared, in place of the table
	Rows        []tipRow
	Slots       []tipRow // "Open prefixes" and "Open suffixes", when known for both
	Note        string   // the comparison's note, last, Ash 12
}

// tooltipFor builds the tooltip for e: the estimator's comparison when the
// listing has one, else a comparison made now with cmp (price.Compare when
// nil); none without your item.
func tooltipFor(cmp compareFunc, e price.Listing, mine *price.ItemSummary, unit price.Unit, rates price.Rates, now time.Time) tipView {
	if e.Item == nil {
		return tipView{}
	}
	var c price.Comparison
	compared := false
	switch {
	case mine == nil:
	case e.Cmp != nil:
		c, compared = *e.Cmp, true
	default:
		if cmp == nil {
			cmp = price.Compare
		}
		c, compared = cmp(mine, e.Item), true
	}
	return buildTooltip(e, mine, c, compared, unit, rates, now)
}

// buildTooltip builds the tooltip from a comparison; compared is false when
// there is none (no item of yours).
func buildTooltip(e price.Listing, mine *price.ItemSummary, c price.Comparison, compared bool, unit price.Unit, rates price.Rates, now time.Time) tipView {
	it := e.Item
	if it == nil {
		return tipView{}
	}
	v := tipView{OK: true, Title: it.Name, RarityClass: rarityClass(parser.Rarity(it.Rarity))}
	var info []string
	if v.Title == "" {
		v.Title = it.BaseType
	} else if it.BaseType != "" {
		info = append(info, it.BaseType)
	}
	if a, ok := amountIn(e, unit, rates); ok {
		v.Price = toMoney(a, shownSig(sigQuoted, !asListed(e, a)), rates).String()
	} else if e.Amount > 0 && e.Currency != "" {
		// No rate for its currency: as listed.
		name := e.CurrencyName
		if name == "" {
			name = e.Currency
		}
		v.Price = fmtNum(e.Amount, sigQuoted) + " " + name
	}
	if it.ItemLevel > 0 {
		info = append(info, fmt.Sprintf("level %d", it.ItemLevel))
	}
	if it.Quality > 0 {
		info = append(info, fmt.Sprintf("%d%% quality", it.Quality))
	}
	if it.Corrupted {
		info = append(info, "corrupted")
	}
	if !e.Indexed.IsZero() {
		if age := ageShort(now.Sub(e.Indexed)); age == "now" {
			info = append(info, "listed just now")
		} else {
			info = append(info, "listed "+age+" ago")
		}
	}
	v.Info = strings.Join(info, ", ")

	if !compared || mine == nil {
		if it.Sockets > 0 {
			v.Rows = append(v.Rows, tipRow{Label: propSockets, Theirs: strconv.Itoa(it.Sockets)})
		}
		if it.Uses > 0 {
			v.Rows = append(v.Rows, tipRow{Label: propUses, Theirs: strconv.Itoa(it.Uses)})
		}
		for _, p := range it.Props {
			if skipProp(p.Name) {
				continue
			}
			v.Rows = append(v.Rows, tipRow{Label: p.Name, Theirs: formatNum(p.Value)})
		}
		for _, m := range it.Mods {
			if m.InProps {
				continue // already in a property row above
			}
			label, value := modLabelValue(m.Text)
			v.Rows = append(v.Rows, tipRow{Label: label, Theirs: value, Key: m.Role == modvalue.Key, Ignored: m.Role == modvalue.Trash})
		}
		return v
	}

	v.totals = totalLines(mine, it, false, "Yours", "Theirs")
	if c.Incomparable || e.Status == price.ListingIncomparable {
		// No match: the reason takes the table's place.
		reason := c.Reason
		if reason == "" {
			reason = "a key mod of yours"
		}
		v.Reason = "Cannot be compared: it lacks " + strings.TrimSuffix(reason, ".") + "."
		return v
	}
	v.Match = percentNarrow(c.Match) + " match"
	v.Note = c.Note

	// The property rows first, as one block: the counts that sit with the
	// item level and quality (sockets, a tablet's uses) at its top, then the
	// others in the summary's order.
	props := slices.Clone(c.Props)
	slices.SortStableFunc(props, func(a, b price.PropDiff) int { return cmp.Compare(propRank(a.Name), propRank(b.Name)) })
	for _, p := range props {
		if skipProp(p.Name) {
			continue
		}
		row := tipRow{Label: p.Name, Yours: formatNum(p.Mine), Theirs: formatNum(p.Theirs)}
		switch p.Kind {
		case price.DiffBetter:
			row.Class = tipHigher
		case price.DiffWorse:
			row.Class = tipLower
		case price.DiffExtra:
			row.Class, row.Yours = tipHigher, "–"
		case price.DiffMissing:
			row.Class, row.Theirs = tipLower, "–"
		default:
			row.Class = tipEqual
		}
		v.Rows = append(v.Rows, row)
	}
	// Then the modifier rows in the spec's order: lower, higher, only
	// theirs, equal, ignored.
	var groups [5][]tipRow
	const (
		gLower = iota
		gHigher
		gExtra
		gEqual
		gIgnored
	)
	for _, d := range c.Mods {
		if d.InProps() {
			continue // already in a property row above (the backend's rule)
		}
		label := ""
		row := tipRow{Yours: "–", Theirs: "–"}
		for _, m := range []*price.ItemMod{d.Mine, d.Theirs} {
			if m == nil {
				continue
			}
			row.Key = row.Key || m.Role == modvalue.Key
			row.Ignored = row.Ignored || m.Role == modvalue.Trash
		}
		if d.Mine != nil {
			label, row.Yours = modLabelValue(d.Mine.Text)
			row.Yours = hasIt(row.Yours)
		}
		if d.Theirs != nil {
			l, value := modLabelValue(d.Theirs.Text)
			if label == "" {
				label = l
			}
			row.Theirs = hasIt(value)
		}
		if label == "" {
			continue
		}
		row.Label = label
		g := gEqual
		switch {
		case row.Ignored:
			g = gIgnored
		case d.Kind == price.DiffBetter:
			g, row.Class = gHigher, tipHigher
		case d.Kind == price.DiffWorse || d.Kind == price.DiffMissing:
			g, row.Class = gLower, tipLower
		case d.Kind == price.DiffExtra:
			g, row.Class = gExtra, tipHigher
		default:
			row.Class = tipEqual
		}
		groups[g] = append(groups[g], row)
	}
	for _, g := range groups {
		v.Rows = append(v.Rows, g...)
	}
	if mine.SlotsKnown && it.SlotsKnown {
		v.Slots = []tipRow{
			{Label: "Open prefixes", Yours: strconv.Itoa(mine.OpenPrefixes), Theirs: strconv.Itoa(it.OpenPrefixes)},
			{Label: "Open suffixes", Yours: strconv.Itoa(mine.OpenSuffixes), Theirs: strconv.Itoa(it.OpenSuffixes)},
		}
	}
	return v
}

// textHasIt is the value of a side that has a stat whose line carries no
// number ("Immune to Curses"); a side without it reads "–" (spec §7.2).
const textHasIt = "yes"

// hasIt is a present side's value: its number, or textHasIt.
func hasIt(value string) string {
	if value == "" {
		return textHasIt
	}
	return value
}

// skipProp: item level and quality are on the tooltip's second line.
func skipProp(name string) bool { return name == "Item Level" || name == "Quality" }

// The comparison's count rows (price.Compare): sockets when either item has
// one above its class maximum, a tablet's uses remaining.
const (
	propSockets = "Sockets"
	propUses    = "Uses remaining"
)

// propRank orders the property rows: the counts first (with the item level
// and quality of the line above), then the rest.
func propRank(name string) int {
	if name == propSockets || name == propUses {
		return 0
	}
	return 1
}

// Mod text rules (spec §7.2). num is a number with its sign and %; a "#"
// (a stat's trade text) counts as a number, as in the backend's labels.
const num = `[+-]?(?:\d+(?:\.\d+)?|#)%?`

var (
	reTo        = regexp.MustCompile(`^(` + num + `) to ([^\d#].*)$`)
	reTotal     = regexp.MustCompile(`^(` + num + `) total (.+)$`)
	reIncreased = regexp.MustCompile(`^(` + num + `) increased (.+)$`)
	reReduced   = regexp.MustCompile(`^(` + num + `) reduced (.+)$`)
	reAdds      = regexp.MustCompile(`^Adds (\d+(?:\.\d+)?) to (\d+(?:\.\d+)?) (.+)$`)

	// reTemplate is a number (or a "#") with a sign directly before it: the
	// fallback writes each as "#" (a "%" after it stays).
	reTemplate = regexp.MustCompile(`[+\-−]?(?:\d+(?:\.\d+)?|#)`)
)

// gapWords are the words that need the number after them: a "#" next to
// one of them is not dropped ("Slowed by #%", "for every # Rage", "#% of
// Damage taken").
var gapWords = map[string]bool{"by": true, "to": true, "of": true, "at": true, "for": true, "per": true, "than": true,
	"every": true, "with": true, "a": true, "an": true, "is": true, "are": true, "equal": true}

// modLabelValue derives a stat line's label and value from a mod's text by
// the first rule that matches: "N to X", "N total X", "N increased X",
// "N reduced X", "Adds A to B X", else the fallback: the label is the text
// as a template (fallbackLabel), the value the signed values in order. A "#"
// in place of a number (trade-site wording) has no value to show.
func modLabelValue(text string) (label, value string) {
	text = strings.TrimSpace(text)
	if len(reTemplate.FindAllStringIndex(text, 2)) == 2 && !reAdds.MatchString(text) {
		return fallbackLabel(text), numfmt.ModValues(text)
	}
	if m := reTo.FindStringSubmatch(text); m != nil {
		return capitalise(m[2]), known(signed(strings.TrimPrefix(m[1], "+")))
	}
	if m := reTotal.FindStringSubmatch(text); m != nil {
		return "Total " + m[2], known(signed(strings.TrimPrefix(m[1], "+")))
	}
	if m := reIncreased.FindStringSubmatch(text); m != nil {
		return capitalise(m[2]), known(signed(m[1]))
	}
	if m := reReduced.FindStringSubmatch(text); m != nil {
		n := strings.TrimLeft(m[1], "+-")
		return capitalise(m[2]), known("−" + n)
	}
	if m := reAdds.FindStringSubmatch(text); m != nil {
		return capitalise(m[3]), m[1] + "–" + m[2]
	}
	return fallbackLabel(text), numfmt.ModValues(text)
}

// fallbackLabel is a mod text's label when no named rule matches (spec
// §7.2): the text as a template, every number (with a "+" or "−" directly
// before it) as "#", a "%" after it kept. A single "#" that can go without
// leaving a gap is dropped with its "%": it is a word of its own, not the
// last, followed by a space and a letter, and neither the word before it
// nor the one after it is a gapWord ("Grants # additional Skill Slot" →
// "Grants additional Skill Slot"). Otherwise the template is the label,
// the trade site's wording ("Immobilise enemies at #% buildup instead of
// #%").
func fallbackLabel(text string) string {
	tpl := strings.Join(strings.Fields(reTemplate.ReplaceAllString(text, "#")), " ")
	if strings.Count(tpl, "#") != 1 {
		return tpl
	}
	i := strings.Index(tpl, "#")
	j := i + 1
	if j < len(tpl) && tpl[j] == '%' {
		j++
	}
	before, after := tpl[:i], tpl[j:]
	if i > 0 && before[i-1] != ' ' {
		return tpl // inside a word
	}
	r, _ := utf8.DecodeRuneInString(strings.TrimPrefix(after, " "))
	if !strings.HasPrefix(after, " ") || !unicode.IsLetter(r) {
		return tpl // the last word, or followed by punctuation
	}
	if w := strings.Fields(before); len(w) > 0 && gapWords[strings.ToLower(w[len(w)-1])] {
		return tpl
	}
	if gapWords[strings.ToLower(strings.Fields(after)[0])] {
		return tpl
	}
	label := strings.Join(strings.Fields(before+after), " ")
	if i == 0 {
		label = capitalise(label)
	}
	return label
}

// known is a value, or "" when its number is a "#".
func known(v string) string {
	if strings.Contains(v, "#") {
		return ""
	}
	return v
}

// signed writes a leading hyphen-minus as a minus sign.
func signed(s string) string {
	if strings.HasPrefix(s, "-") {
		return "−" + s[1:]
	}
	return s
}

// formatNum prints v with at most 2 decimals and no trailing zeros.
func formatNum(v float64) string {
	s := strconv.FormatFloat(v, 'f', 2, 64)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "-0" {
		return "0"
	}
	return s
}
