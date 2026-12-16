package price

import (
	"sort"
	"time"
)

// entry is the Listing for l with the given status; the caller sets Divine.
func (r *runner) entry(l listing, status ListingStatus) Listing {
	return Listing{
		ID:           l.ID,
		Amount:       l.Amount,
		Currency:     l.Currency,
		CurrencyName: r.lookupName(l.Currency),
		Seller:       l.Seller,
		Indexed:      l.Indexed,
		Stack:        l.Stack,
		Stock:        l.Stock,
		Status:       status,
		Item:         l.Item,
	}
}

// lookupName is the display name of a trade currency id, "" if unknown.
func (r *runner) lookupName(id string) string {
	if r.game == nil {
		return ""
	}
	return r.game.CurrencyName(id)
}

// sortEntries orders entries cheapest first by Divine. Entries without a
// divine value follow, priced ones (the dominant unit without rates) by
// Amount; unpriced ones come last. The sort is stable.
func sortEntries(es []Listing) []Listing {
	group := func(e Listing) int {
		switch {
		case e.Divine > 0:
			return 0
		case e.Status != ListingUnpriced:
			return 1
		}
		return 2
	}
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if ga, gb := group(a), group(b); ga != gb {
			return ga < gb
		}
		switch group(a) {
		case 0:
			return a.Divine < b.Divine
		case 1:
			return a.Amount < b.Amount
		}
		return false
	})
	return es
}

// parseIndexed parses a trade API timestamp; zero if absent or malformed.
func parseIndexed(s string) time.Time {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return time.Time{}
	}
	return t
}

// skipStatus is ListingIncomparable (and records the missing key mod in
// reason) when l's item lacks or under-rolls a key mod of the user's item;
// "" otherwise, also without the user's item or the listing's item.
func (r *runner) skipStatus(l listing, reason *string) ListingStatus {
	if r.mine == nil || l.Item == nil {
		return ""
	}
	c := Compare(r.mine, l.Item)
	if !c.Incomparable {
		return ""
	}
	if *reason == "" {
		*reason = c.Reason
	}
	return ListingIncomparable
}

// withCurrentRoles returns ls with every listed item's mod roles assigned from
// the current rules, and its lines' InProps by the current build: cached
// summaries carry those of the run that fetched them. The cached items are
// copied, never changed.
func (r *runner) withCurrentRoles(ls []listing) []listing {
	out := make([]listing, len(ls))
	for i, l := range ls {
		out[i] = l
		if l.Item == nil {
			continue
		}
		it := *l.Item
		it.Mods = append([]ItemMod(nil), l.Item.Mods...)
		for j := range it.Mods {
			it.Mods[j].Role = r.rules.Role(r.item.Class, it.Mods[j].Text)
		}
		markLines(&it, r.item.Class)
		out[i].Item = &it
	}
	return out
}
