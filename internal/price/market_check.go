package price

import (
	"context"
	"slices"
	"strings"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/trade"
)

// OutcomeAsks checks the post-craft item separately. The original pool
// must stay unchanged, even if a cached search returns overlapping IDs.
// Keep only close listings and one actual ask per seller. Values are in divines.
func (v *Revaluer) OutcomeAsks(ctx context.Context, it *parser.Item, wait func(time.Duration)) ([]float64, error) {
	if it == nil {
		return nil, nil
	}
	h, why := v.projectedItem(it)
	if why != "" {
		return nil, nil
	}
	r := v.r
	plan := trade.BuildQueryWith(h, r.matcher, r.game, r.rules)
	if plan == nil || plan.Search == nil || len(plan.Unmatched) > 0 {
		return nil, nil
	}
	if r.plan != nil && r.plan.Search != nil && cacheKey("search", r.league, plan.Search) == cacheKey("search", r.league, r.plan.Search) {
		return nil, nil
	}
	q, _, err := v.adviceQuery(ctx, plan.Search, wait)
	if err != nil {
		return nil, err
	}
	if q.FetchNote != "" {
		return nil, nil
	}
	conv, _, err := r.rates.get(ctx)
	if err != nil {
		return nil, err
	}
	mine := mineSummaryWith(h, r.matcher, r.rules)
	v.mu.Lock()
	defer v.mu.Unlock()
	ls := r.withCurrentRoles(r.excludeListings(q.Listings))
	used := map[string]bool{}
	for _, l := range v.pool {
		used[strings.ToLower(l.Seller)] = true
	}
	if r.own != nil {
		used[strings.ToLower(r.own.Seller)] = true
	}
	cheapest := map[string]Listing{}
	for _, l := range ls {
		seller := strings.ToLower(l.Seller)
		if l.ID == "" || v.ids[l.ID] || seller == "" || used[seller] || l.Item == nil || l.Item.BaseType != mine.BaseType || l.Item.Rarity != mine.Rarity || l.Item.Corrupted != mine.Corrupted {
			continue
		}
		d, ok := conv.toDivine(l.Amount, l.Currency)
		if !ok || !validPrice(d) {
			continue
		}
		c := compareIn(v.class, mine, l.Item)
		if c.Incomparable || c.Deficit > SameDeficit+unitEpsilon || c.Deficit+c.Surplus > LikeDistance+unitEpsilon {
			continue
		}
		if prev := cheapest[seller]; prev.Divine == 0 || d < prev.Divine {
			cheapest[seller] = Listing{Divine: d, Indexed: l.Indexed, Cmp: &c}
		}
	}
	peers := make([]Listing, 0, len(cheapest))
	var ps []pooled
	for _, l := range cheapest {
		ps = append(ps, pooled{at: len(peers), d: l.Cmp.Deficit, price: l.Divine})
		peers = append(peers, l)
	}
	markFresh(ps, peers, r.now(), defaultParams())
	asks := make([]float64, 0, len(peers))
	for _, p := range ps {
		if !p.fresh {
			asks = append(asks, p.price)
		}
	}
	slices.Sort(asks)
	return asks, nil
}
