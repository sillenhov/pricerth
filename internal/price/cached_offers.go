package price

import (
	"context"
	"os"
	"pricerth/internal/trade"
	"strings"
	"time"
)

// CachedOffers considers only fresh, complete queries in the same league.
// A price check always owns its result. Reading the cache never changes it.
func CachedOffers(ctx context.Context, dir, league, class, base string, now time.Time, rates Rates) []Listing {
	if dir == "" || league == "" {
		return nil
	}
	cache := newResultCache(dir, func() time.Time { return now })
	files, _ := os.ReadDir(cache.dir)
	type entry struct {
		l Listing
		t time.Time
	}
	by := map[string]entry{}
	own := map[string]bool{}
	for _, f := range files {
		if ctx.Err() != nil {
			return nil
		}
		name := f.Name()
		if !strings.HasPrefix(name, resultFilePrefix()) || !strings.HasSuffix(name, ".json") {
			continue
		}
		info, e := f.Info()
		if e != nil || !info.Mode().IsRegular() || info.Size() > 16<<20 || now.Sub(info.ModTime()) >= ResultTTL {
			continue
		}
		r := cache.get(strings.TrimSuffix(strings.TrimPrefix(name, resultFilePrefix()), ".json"))
		if r == nil || r.League != league || r.FetchNote != "" {
			continue
		}
		for _, q := range r.Listings {
			if q.Checked {
				own[q.Seller] = true
			}
			if q.ID == "" || q.Item == nil || q.Seller == "" || class != "" && !strings.EqualFold(q.Item.Class, class) || base != "" && !strings.EqualFold(base, q.Item.BaseType) || !r.Saved.After(by[q.ID].t) {
				continue
			}
			v, ok := rates.ToDivine(Amount{Value: q.Amount, Unit: Unit(normalizeCurrency(q.Currency))})
			if !ok || !validPrice(v) {
				continue
			}
			by[q.ID] = entry{Listing{ID: q.ID, Item: q.Item, Seller: q.Seller, Observed: r.Saved.UTC(), Indexed: q.Indexed, Stack: q.Stack, Amount: q.Amount, Currency: q.Currency, Divine: v}, r.Saved}
		}
	}
	var list []Listing
	for _, e := range by {
		if !own[e.l.Seller] {
			list = append(list, e.l)
		}
	}
	return list
}

// ExchangeSnapshot uses the enabled price feeds only. Do not query the
// trade exchange or request a game session for a local opportunity scan.
func ExchangeSnapshot(ctx context.Context, deps Deps, opts Options) Rates {
	if opts.League == "" {
		return Rates{}
	}
	deps = withDefaults(deps)
	r := &runner{opts: opts, league: opts.League, game: lookupOf(deps)}
	r.connect(deps)
	chain := r.rates.chain[:0]
	for _, src := range r.rates.chain {
		if src.name != SourceExchange {
			chain = append(chain, src)
		}
	}
	r.rates.chain = chain
	_, _, _ = r.rates.get(ctx)
	rates, ok, stale, _ := r.rates.state()
	if !ok || stale {
		return Rates{}
	}
	return rates
}

// MarketListing shares the ordinary check's affix, quality and price decoding
// with Profit Maker. The client already replaced the seller name with a key.
func MarketListing(v trade.FetchResult, class string, deps Deps, rates Rates) (Listing, bool) {
	p := v.Listing.Price
	if p == nil || v.Gone || v.ID == "" || p.Currency == "" || !validPrice(p.Amount) || v.Listing.Account.Name == "" {
		return Listing{}, false
	}
	t := listedItemSummaryWith(v.Item, deps.Stats, deps.Mods, class)
	if t == nil || t.BaseType == "" {
		return Listing{}, false
	}
	unit := Unit(normalizeCurrency(p.Currency))
	amount := p.Amount / float64(max(1, v.Item.StackSize))
	value, ok := rates.ToDivine(Amount{Value: amount, Unit: unit})
	if !ok || !validPrice(value) {
		return Listing{}, false
	}
	return Listing{ID: v.ID, Amount: amount, Currency: p.Currency, Divine: value, Indexed: parseIndexed(v.Listing.Indexed), Seller: v.Listing.Account.Name, Stack: v.Item.StackSize, Item: t}, true
}
