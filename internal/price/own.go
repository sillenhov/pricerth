package price

import (
	"maps"
	"slices"
	"strings"

	"pricerth/internal/parser"
	"pricerth/internal/trade"
)

// excludeListings filters the raw search result before counting sellers or
// deciding whether to widen. Cache entries are shared by checks of different
// items, so keep the selected id on this check and never mutate the cache.
// Only the trade search calls this, under the Revaluer lock during advice.
func (r *runner) excludeListings(ls []listing) []listing {
	if len(r.required) == 0 && len(r.opts.ExcludeItems) == 0 && r.own == nil && (r.item == nil || r.item.Note == nil && !r.canInferListing()) {
		return ls
	}
	out := make([]listing, 0, len(ls))
	for _, l := range ls {
		if !r.accepts(l.Item) || l.ID != "" && slices.Contains(r.opts.ExcludeItems, l.ID) {
			continue
		}
		if r.own == nil && r.matchesCheckedItem(l) {
			entry := r.entry(l, ListingOwn)
			entry.Inferred = r.item.Note == nil
			r.own = &entry
		}
		if r.own == nil || l.ID != r.own.ID {
			out = append(out, l)
		}
	}
	return out
}

// An advanced copy of a rare can predate its listing. Without a note,
// require two properties and at least five distinct rolled stats in addition
// to the same rare name, base, item level, quality, sockets and corruption.
func (r *runner) canInferListing() bool {
	return r.item != nil && r.item.Advanced && len(r.item.Dropped) == 0 &&
		r.item.Rarity == parser.RarityRare && r.mine != nil && len(r.mine.Props) >= 2
}

func exactRareCopy(m, t *ItemSummary) bool {
	if len(m.Props) != len(t.Props) {
		return false
	}
	for _, p := range m.Props {
		if p.Value <= 0 || p.Value != propOf(t, p.Name) {
			return false
		}
	}
	type roll struct {
		text  string
		value float64
	}
	rolls := func(s *ItemSummary) map[string]roll {
		for _, x := range s.Mods {
			if x.StatID == "" || trade.IsPlaceholder(x.Text) {
				return nil
			}
		}
		// The API combines flat rolls from multiple prefixes. Preserve
		// full stat IDs to distinguish an ordinary roll from a desecrated
		// one. The trade site also shows conditional rune bonuses absent
		// from the clipboard. The rune's actual effect must still match.
		lines := mergeModsBy(s.Mods, func(x ItemMod) (string, bool) {
			return x.StatID, x.Domain != "rune" || !strings.HasPrefix(x.Text, "Bonded: ")
		})
		out := make(map[string]roll, len(lines))
		var n int
		for _, x := range lines {
			if x.Value != 0 && (strings.HasPrefix(x.StatID, "explicit.") || strings.HasPrefix(x.StatID, "desecrated.")) {
				n++
			}
			out[x.StatID] = roll{x.Text, x.Value}
		}
		if n < 5 {
			return nil
		}
		return out
	}
	a := rolls(m)
	return a != nil && maps.Equal(a, rolls(t))
}

// A price note has no listing id. Match the original currency and amount,
// never a converted equivalent. A stack price or a missing item level does
// not identify one particular item.
func (r *runner) matchesCheckedItem(l listing) bool {
	m, t := r.mine, l.Item
	if r.item == nil || t == nil || l.ID == "" || l.Stack > 1 || r.item.StackSize > 1 {
		return false
	}
	n := r.item.Note
	if n == nil {
		if !r.canInferListing() {
			return false
		}
	} else if n.Amount <= 0 || n.Amount != l.Amount || n.Currency == "" || normalizeCurrency(n.Currency) != normalizeCurrency(l.Currency) {
		return false
	}
	if m == nil {
		// A waystone can have an item level and a distinct rare name even
		// though it is priced by tier without comparing individual stats.
		if r.item.ItemLevel <= 0 || r.item.IsCurrency() || r.item.IsGem() {
			return false
		}
		m = mineSummaryWith(r.item, r.matcher, r.rules)
	}
	if m.ItemLevel <= 0 || m.ItemLevel != t.ItemLevel || m.Rarity != t.Rarity || m.Name != t.Name ||
		m.Quality != t.Quality || m.Corrupted != t.Corrupted || m.Sockets != t.Sockets || m.Uses != t.Uses {
		return false
	}
	base := m.BaseType
	if r.item.Rarity == parser.RarityMagic {
		// The plain clipboard gives only the full magic name. Require
		// either that exact type line or the base parsed from affixes.
		if r.plan != nil && r.plan.Search != nil && r.plan.Search.Query.Type != "" {
			base = r.plan.Search.Query.Type
		} else if base != "" && base == l.MagicName {
			base = t.BaseType
		}
	}
	if base == "" || base != t.BaseType {
		return false
	}
	switch r.item.Rarity {
	case parser.RarityRare:
		// Rare names distinguish items even when the API merges mod lines.
		return m.Name != "" && (n != nil || exactRareCopy(m, t))
	case parser.RarityUnique:
		if m.Name == "" {
			return false
		}
	case parser.RarityMagic, parser.RarityNormal:
	default:
		return false
	}
	// Common names alone would match unrelated copies at the going price.
	// Compare visible lines. The clipboard and the trade site can group
	// the same lines differently, especially a tablet's remaining uses.
	rolls := func(s *ItemSummary) []string {
		lines := make([]string, 0, len(s.Mods))
		for _, mod := range s.Mods {
			for _, text := range strings.Split(mod.Text, "\n") {
				if line := strings.Join(strings.Fields(text), " "); line != "" {
					lines = append(lines, line)
				}
			}
		}
		slices.Sort(lines)
		return lines
	}
	return slices.Equal(rolls(m), rolls(t))
}

const ownStuckReason = "unsold at half this price or less"

// ownAt describes the excluded ask relative to this particular estimate.
// Recompute for the winning source, which can differ from the trade source.
func (r *runner) ownAt(estimate Amount) *Listing {
	if r.own == nil {
		return nil
	}
	l := *r.own
	conv, _ := r.rates.resolved()
	l.Divine, _ = conv.toDivine(l.Amount, l.Currency)
	age, known := listingAge(l.Indexed, r.now())
	if known && age >= StuckAge && !estimate.IsZero() {
		if normalizeCurrency(l.Currency) == string(estimate.Unit) {
			l.Stuck = l.Amount <= StuckFraction*estimate.Value
		} else if value, ok := conv.toDivine(estimate.Value, string(estimate.Unit)); ok {
			l.Stuck = l.Divine > 0 && l.Divine <= StuckFraction*value
		}
	}
	return &l
}
