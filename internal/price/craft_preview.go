package price

import (
	"context"
	"slices"
	"strings"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/trade"
)

// CraftPreview is a fresh comparison for a projected item, in divines.
// A different search can change the price by itself. Never subtract the
// checked headline from this estimate to claim profit.
type CraftPreview struct {
	Value, Low, High float64
	Basis            Basis
	Like, Sellers    int
}

// PreviewPreparation uses at most the exact and near searches for one
// finished item. Both share the existing cache, rate limit and advice cap.
// The checked item's comparison pool and valuation model stay unchanged.
func (v *Revaluer) PreviewPreparation(ctx context.Context, it *parser.Item) (CraftPreview, error) {
	if it == nil || it.Rarity != parser.RarityRare || it.Class != v.class || len(v.r.opts.Filters) > 0 {
		return CraftPreview{}, nil
	}
	v.mu.Lock()
	r := *v.r
	v.mu.Unlock()
	plan := trade.BuildQueryWith(it, r.matcher, r.game, r.rules)
	if plan == nil || plan.Search == nil || len(plan.Unmatched) > 0 {
		return CraftPreview{}, nil
	}
	reqs := []*trade.SearchRequest{plan.Search}
	if plan.Ladder != nil {
		if near := plan.Ladder.Near(); near != nil && near.Search != nil {
			reqs = append(reqs, near.Search)
		}
	}
	var raw []listing
	for _, req := range reqs {
		q, _, err := v.adviceQuery(ctx, req, nil)
		if err != nil {
			return CraftPreview{}, err
		}
		if q == nil || q.FetchNote != "" {
			return CraftPreview{}, nil
		}
		raw = append(raw, q.Listings...)
	}
	mine := mineSummaryWith(it, r.matcher, r.rules)
	ls := r.withCurrentRoles(r.excludeListings(raw))
	var own string
	if r.own != nil {
		own = r.own.Seller
	}
	return previewAsks(mine, ls, own, v.rates, r.now()), nil
}

func previewAsks(mine *ItemSummary, raw []listing, own string, rates Rates, now time.Time) CraftPreview {
	seen := map[string]bool{}
	var ls []Listing
	for _, l := range raw {
		if l.ID == "" || seen[l.ID] || l.Seller == "" || strings.EqualFold(l.Seller, own) || l.Item == nil ||
			l.Item.Rarity != mine.Rarity || l.Item.Corrupted || l.Item.Fixed || l.Item.Uncertain || exactRareCopy(mine, l.Item) {
			continue
		}
		d, ok := rates.ToDivine(Amount{Value: l.Amount, Unit: Unit(l.Currency)})
		if !ok || !validPrice(d) {
			continue
		}
		c := compareIn(mine.Class, mine, l.Item)
		if c.Incomparable {
			continue
		}
		seen[l.ID] = true
		ls = append(ls, Listing{ID: l.ID, Item: l.Item, Seller: l.Seller, Divine: d, Indexed: l.Indexed, Cmp: &c})
	}
	slices.SortStableFunc(ls, byAsk)
	used := map[string]bool{}
	ls = slices.DeleteFunc(ls, func(l Listing) bool {
		k := strings.ToLower(l.Seller)
		duplicate := used[k]
		used[k] = true
		return duplicate
	})
	e := estimatePoolWith(ls, mine.Class, now, defaultParams())
	if e.N < 3 || e.Support < 1 || !validPrice(e.Value) || e.Stuck >= 0 {
		return CraftPreview{}
	}
	return CraftPreview{Value: e.Value, Low: e.Low, High: e.High, Like: e.Like, Basis: e.Basis, Sellers: e.N}
}
