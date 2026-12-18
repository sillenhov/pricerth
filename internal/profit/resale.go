package profit

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"pricerth/internal/price"
)

func (o Offer) resaleOnly() bool {
	return o.Listing.Stack > 1 || o.Item == nil || !price.Capacity(o.Listing.Item).Known
}

// Snapshot prices are per unit, purchases and all Quote fields are per lot.
func lotPrice(l price.Listing) float64 { return l.Divine * float64(max(1, l.Stack)) }

func ResaleCriteria(s *price.ItemSummary) Criteria {
	c := Criteria{Class: s.Class, Base: s.BaseType}
	switch s.Rarity {
	case "Unique":
		c.Name = s.Name
		c.Rarity = s.Rarity
	case "Rare", "Normal", "Magic":
		c.Rarity = s.Rarity
	}
	for k, n := range map[string]int{"Gem level": s.GemLevel, "Waystone tier": s.WaystoneTier, "Quality": s.Quality, "Sockets": s.Sockets, "Uses remaining": s.Uses} {
		if n > 0 {
			if c.Totals == nil {
				c.Totals = price.ItemTotals{}
			}
			c.Totals[k] = float64(n)
		}
	}
	return c
}

// Require the same variant, rolls, preparation and lot size. In particular,
// a stack is never priced by extrapolating one expensive single item.
func resaleKey(l price.Listing) string {
	s := l.Item
	if s == nil || s.BaseType == "" || s.Uncertain || s.Rarity == "Unique" && s.Name == "" {
		return ""
	}
	var rolls []string
	for _, m := range s.Mods {
		rolls = append(rolls, m.Domain+" "+m.Text)
	}
	slices.Sort(rolls)
	level := s.ItemLevel
	if s.Rarity == "Gem" || s.Rarity == "Currency" {
		level = 0
	}
	name := ""
	if s.Rarity == "Unique" {
		name = s.Name
	}
	properties := s.Printed
	if len(properties) == 0 {
		properties = s.Props
	}
	return fmt.Sprintf("%q/%q/%q/%t/%t/%t/%t/%t/%d/%d/%d/%d/%d/%d/%d/%d/%q/%v", poolKey(s), name, s.Rarity, s.Fixed, s.Mirrored, s.Sanctified, s.Corrupted, s.TwiceCorrupted, level, s.GemLevel, s.WaystoneTier, s.Uses, s.Sockets, s.OccupiedSockets, s.Quality, max(1, l.Stack), rolls, properties)
}

type resaleIndex map[string][]price.Listing

func (idx resaleIndex) add(l price.Listing) {
	k := resaleKey(l)
	if k == "" {
		return
	}
	group := idx[k]
	for i, peer := range group {
		if strings.EqualFold(l.Seller, peer.Seller) {
			if l.Divine >= peer.Divine {
				return
			}
			group = slices.Delete(group, i, i+1)
			break
		}
	}
	// Leave room to remove the candidate and its seller.
	group = append(group, l)
	slices.SortFunc(group, func(a, b price.Listing) int { return cmp.Or(cmp.Compare(a.Divine, b.Divine), cmp.Compare(a.ID, b.ID)) })
	idx[k] = group[:min(len(group), 7)]
}

func (idx resaleIndex) compare(l price.Listing) price.Benchmark {
	b := price.Benchmark{}
	for _, p := range idx[resaleKey(l)] {
		if l.ID != "" && p.ID == l.ID || strings.EqualFold(l.Seller, p.Seller) {
			continue
		}
		b.Peers = append(b.Peers, p)
		if len(b.Peers) == 5 {
			break
		}
	}
	b.Sellers = len(b.Peers)
	if b.Sellers < 3 {
		b.Reason = "Need three independent sellers with the same variant, rolls and stack size."
		return b
	}
	b.Low, b.Fair, b.High = b.Peers[0].Divine, b.Peers[1].Divine, b.Peers[2].Divine
	if b.High > b.Low*1.5 {
		b.Reason = "The three cheapest comparable asks are too far apart."
		return b
	}
	b.Near = 3
	b.Confidence = price.ConfidenceMedium
	if b.Sellers >= 5 && b.Peers[4].Divine <= b.Low*1.2 {
		b.Confidence = price.ConfidenceHigh
		b.Near = 5
	}
	b.Supported = true
	return b
}

func suspect(l price.Listing, b price.Benchmark, now time.Time) bool {
	if !b.Supported || l.Indexed.IsZero() {
		return false
	}
	age := now.Sub(l.Indexed)
	return age < price.FreshAge && l.Divine < price.FreshFactor*b.Low || age >= price.StuckAge && l.Divine <= price.StuckFraction*b.Low
}

func (idx resaleIndex) evaluate(o Offer, f Filters, now time.Time) []Choice {
	l := o.Listing
	o.Item = nil // There is no verified craft to open in the simulator.
	b := idx.compare(l)
	c := Choice{Offer: o, Group: Missing, Before: b}
	switch {
	case len(f.Sequence) > 0:
		c.Reason = "The selected recipe needs a modifiable item with verified affix details."
	case l.Item.Uncertain:
		c.Reason = "Cannot verify the item variant and all modifiers."
	case !b.Supported:
		c.Reason = b.Reason
	case suspect(l, b, now):
		c.Reason = "Unusually low ask. Check availability before buying."
	default:
		actual := price.Totals(l.Item, false)
		for k, min := range f.Finish {
			if actual[k] < min {
				return nil
			}
		}
		f.Finish = nil
		c.Outcomes = []Outcome{{Probability: 1, Market: b}}
		c.Quote = Score(l.Divine, nil, c.Outcomes, f)
		classify(&c, f)
		if c.Group == "" {
			return nil
		}
	}
	return []Choice{c}
}
