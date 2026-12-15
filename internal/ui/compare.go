package ui

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

// Pure model of the listing hover tooltip: their item, compared line by line
// with the user's.

// compareFunc compares a listed item with the user's. It is price.Compare;
// tests and the demo may substitute it through Options.
type compareFunc func(mine, theirs *price.ItemSummary) price.Comparison

// Tooltip width. Every line is bounded in characters (labels wrap or ellipsize
// at tipCharBudget; the title at tipTitleChars), so the widest child, hence the
// tooltip, stays within tooltipMaxWidth by construction: see
// TestTooltipWidthBudget.
const (
	tooltipMaxWidth = 480
	tipCharBudget   = 56  // characters per line of mod text / tags + delta
	tipTitleChars   = 40  // the title is bigger type
	tipWidestCharPx = 7.5 // widest realistic glyph width at the tooltip's font size
	tipPaddingPx    = 24  // tooltip padding and borders
)

// tipLineChars is the width in characters of a mod's second line: its tags (with
// their padding) and the delta.
func tipLineChars(m tipMod) int {
	n := 0
	for _, t := range m.Tags {
		n += len([]rune(t)) + 3
	}
	if m.Delta != "" {
		if n > 0 {
			n += 2
		}
		n += len([]rune(m.Delta))
	}
	return n
}

// tipProp is one property row: label, yours, theirs. Class is a Diff kind
// ("better", "worse", "same"), "absent" when a side lacks it, "" without a
// comparison.
type tipProp struct{ Name, Mine, Theirs, Class string }

// tipMod is one mod line.
type tipMod struct {
	Text  string
	Tags  []string // domain, tier, "only theirs" / "not on theirs"
	Delta string   // "74 → 81 (+7)" when both sides have it and differ
	Class string   // Diff kind; "" without a comparison
	Dim   bool     // the user's mod missing from theirs
	Key   bool     // a key mod (tag "key", amber)
	Trash bool     // a trash mod (tag "trash", dim, struck through)
}

// tooltipView is everything the tooltip shows. OK is false when the entry has
// no item (bulk exchange offers, old cache): no tooltip.
type tooltipView struct {
	OK          bool
	Title       string
	RarityClass string
	Base        string
	Info        string // "ilvl 82 · 20% quality · Corrupted"
	Meta        string // "<price> · <age> · <seller>"
	Listed      string // "listed as 100 Exalted Orb" when listed in another currency than shown
	Summary     string // "vs yours: ..." ; "" without mine
	Banner      string // "✗ lacks <key mod> — not comparable" when incomparable
	Slots       string // "open slots: yours 1P 1S · theirs 0P 0S" when both are known
	Props       []tipProp
	Mods        []tipMod
}

// tooltipModel builds the tooltip for e, comparing with mine using price.Compare.
func tooltipModel(e price.Listing, mine *price.ItemSummary, unit price.Unit, rates price.Rates, now time.Time) tooltipView {
	return tooltipModelWith(price.Compare, e, mine, unit, rates, now)
}

func tooltipModelWith(cmp compareFunc, e price.Listing, mine *price.ItemSummary, unit price.Unit, rates price.Rates, now time.Time) tooltipView {
	if e.Item == nil {
		return tooltipView{}
	}
	var c price.Comparison
	if mine != nil {
		if cmp == nil {
			cmp = price.Compare
		}
		c = cmp(mine, e.Item)
	}
	return buildTooltip(e, mine, c, unit, rates, now)
}

// buildTooltip builds the tooltip from an already computed comparison.
func buildTooltip(e price.Listing, mine *price.ItemSummary, c price.Comparison, unit price.Unit, rates price.Rates, now time.Time) tooltipView {
	it := e.Item
	if it == nil {
		return tooltipView{}
	}
	v := tooltipView{OK: true, Title: it.Name, Base: it.BaseType, RarityClass: rarityClass(parser.Rarity(it.Rarity))}
	if v.Title == "" {
		v.Title, v.Base = it.BaseType, ""
	}
	var info []string
	if it.ItemLevel > 0 {
		info = append(info, fmt.Sprintf("ilvl %d", it.ItemLevel))
	}
	if it.Quality > 0 {
		info = append(info, fmt.Sprintf("%d%% quality", it.Quality))
	}
	if it.Corrupted {
		info = append(info, "Corrupted")
	}
	v.Info = strings.Join(info, " · ")

	meta := []string{listingValue(e, unit, rates)}
	if !e.Indexed.IsZero() {
		meta = append(meta, ageText(now.Sub(e.Indexed)))
	}
	if e.Seller != "" {
		meta = append(meta, e.Seller)
	}
	v.Meta = strings.Join(meta, " · ")
	if e.Currency != "" && e.Currency != string(unit) && e.Status != price.ListingUnpriced {
		name := e.CurrencyName
		if name == "" {
			name = e.Currency
		}
		v.Listed = "listed as " + plainNumber(e.Amount) + " " + name
	}

	if mine == nil {
		for _, p := range it.Props {
			v.Props = append(v.Props, tipProp{Name: p.Name, Theirs: formatNum(p.Value)})
		}
		for _, m := range it.Mods {
			v.Mods = append(v.Mods, roleMod(tipMod{Text: m.Text, Tags: modTags(m, "")}, m))
		}
		return v
	}

	if c.Incomparable || e.Status == price.ListingIncomparable {
		reason := c.Reason
		if reason == "" {
			reason = "a key mod"
		}
		v.Banner = "✗ lacks " + reason + " — not comparable"
	}
	if mine.SlotsKnown && it.SlotsKnown {
		v.Slots = fmt.Sprintf("open slots: yours %dP %dS · theirs %dP %dS", mine.OpenPrefixes, mine.OpenSuffixes, it.OpenPrefixes, it.OpenSuffixes)
	}
	v.Summary = fmt.Sprintf("%d%% match · %s", int(math.Round(c.Match*100)), compareSummaryText(c))
	for _, p := range c.Props {
		row := tipProp{Name: p.Name, Mine: formatNum(p.Mine), Theirs: formatNum(p.Theirs), Class: string(p.Kind)}
		switch p.Kind {
		case price.DiffExtra:
			row.Mine, row.Class = "—", "absent"
		case price.DiffMissing:
			row.Theirs, row.Class = "—", "absent"
		}
		v.Props = append(v.Props, row)
	}
	for _, d := range c.Mods {
		row := tipMod{Class: string(d.Kind)}
		switch d.Kind {
		case price.DiffMissing:
			if d.Mine == nil {
				continue
			}
			row.Text, row.Dim = d.Mine.Text, true
			row.Tags = modTags(*d.Mine, "not on theirs")
			row = roleMod(row, *d.Mine)
		case price.DiffExtra:
			if d.Theirs == nil {
				continue
			}
			row.Text = d.Theirs.Text
			row.Tags = modTags(*d.Theirs, "only theirs")
			row = roleMod(row, *d.Theirs)
		default:
			if d.Theirs == nil {
				continue
			}
			row.Text = d.Theirs.Text
			row.Tags = modTags(*d.Theirs, "")
			row = roleMod(row, *d.Theirs)
			switch {
			case d.Mine == nil:
			case d.Kind != price.DiffSame:
				row.Delta = deltaText(d.Mine.Value, d.Theirs.Value)
			case d.Mine.Value != 0 || d.Theirs.Value != 0:
				row.Delta = formatNum(d.Mine.Value) + " → " + formatNum(d.Theirs.Value)
			}
		}
		v.Mods = append(v.Mods, row)
	}
	return v
}

// modTags lists the domain (when not explicit), the tier and an extra tag.
func modTags(m price.ItemMod, extra string) []string {
	var tags []string
	if m.Domain != "" && m.Domain != "explicit" {
		tags = append(tags, m.Domain)
	}
	if m.Tier != "" {
		tags = append(tags, m.Tier)
	}
	if extra != "" {
		tags = append(tags, extra)
	}
	return tags
}

// roleMod marks a mod row as key or trash: the role tag goes before the
// "only theirs" / "not on theirs" tag.
func roleMod(row tipMod, m price.ItemMod) tipMod {
	var role string
	switch m.Role {
	case modvalue.Key:
		role, row.Key = "key", true
	case modvalue.Trash:
		role, row.Trash = "trash", true
	default:
		return row
	}
	n := len(row.Tags)
	if n > 0 && (row.Tags[n-1] == "only theirs" || row.Tags[n-1] == "not on theirs") {
		row.Tags = append(row.Tags[:n-1:n-1], role, row.Tags[n-1])
	} else {
		row.Tags = append(row.Tags[:n:n], role)
	}
	return row
}

// compareSummaryText is "vs yours: 3 better · 1 worse · 2 missing · 1 extra";
// zero parts are left out, all zero is "same as yours".
func compareSummaryText(c price.Comparison) string {
	var parts []string
	for _, p := range []struct {
		n    int
		name string
	}{{c.Better, "better"}, {c.Worse, "worse"}, {c.Missing, "missing"}, {c.Extra, "extra"}, {c.Trash, "trash"}} {
		if p.n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", p.n, p.name))
		}
	}
	if len(parts) == 0 {
		return "same as yours"
	}
	return "vs yours: " + strings.Join(parts, " · ")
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

// deltaText is "74 → 81 (+7)" or "81 → 74 (−7)".
func deltaText(mine, theirs float64) string {
	d := theirs - mine
	sign := "+"
	if d < 0 {
		sign, d = "−", -d
	}
	return fmt.Sprintf("%s → %s (%s%s)", formatNum(mine), formatNum(theirs), sign, formatNum(d))
}
