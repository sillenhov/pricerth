package price

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/sources"
	"pricerth/internal/trade"
)

// The fallback ladder's budget (spec 2026-12-15-hard-stat-fallback-design.md §3).
const (
	// MaxFallbackSearches is how many ladder searches may go out to the
	// trade site after the exact one (cached results are free).
	MaxFallbackSearches = 5
	// MaxLadderWait is the longest the exact, near and core searches wait
	// for the search rate limit; a longer wait ends the ladder (the exact
	// search fails with the rate-limit error).
	MaxLadderWait = 10 * time.Second
	// MinTightenListings: an accepted search with fewer listings in total
	// is not tightened further.
	MinTightenListings = 8
)

// Notes of the trade source.
const (
	// noInstantNote: item searches only use instant-buyout (securable) listings.
	noInstantNote = "no instant-buyout listings"
	// exchangeSkippedNote: the bulk exchange would have had to wait for its
	// rate limit while poe.ninja / poe2scout price the item anyway.
	exchangeSkippedNote = "skipped (rate limit)"
	// wideSpreadNote marks an estimate whose window prices vary widely.
	wideSpreadNote = "prices vary widely"
)

// priceListings estimates a price from listings and fills o's estimate,
// range, listing count and confidence: in divines (shown in the display unit)
// when rates are known, else in the unit most listings use. It returns notes
// on how the estimate was made.
func (r *runner) priceListings(ctx context.Context, o *outcome, listings []listing) []string {
	var notes []string
	listings = r.withCurrentRoles(listings)
	var priced []pricedListing
	var est estimate
	var status []ListingStatus
	var ok, rated bool
	var reason string // the key mod the incomparable listings lack
	perSeller := !sellsInBulk(r.item)
	conv, _, rerr := r.rates.get(ctx)
	if rerr == nil {
		rated = true
		unknown := 0
		for _, l := range listings {
			d, known := conv.toDivine(l.Amount, l.Currency)
			if !known {
				unknown++
			}
			priced = append(priced, pricedListing{value: d, raw: l, skip: r.skipStatus(l, &reason)})
		}
		if unknown > 0 {
			notes = append(notes, fmt.Sprintf("%d listings in unknown currencies ignored", unknown))
		}
		est, status, ok = estimateListingsBy(priced, perSeller)
		if ok {
			r.present(o, est, "divine", conv)
		}
	} else {
		// No rates at all: price from the listings in the most common unit.
		cur, prices := dominantUnit(listings)
		for _, l := range listings {
			v := 0.0
			if normalizeCurrency(l.Currency) == cur {
				v = l.Amount
			}
			priced = append(priced, pricedListing{value: v, raw: l, skip: r.skipStatus(l, &reason)})
		}
		est, status, ok = estimateListingsBy(priced, perSeller)
		if ok {
			r.present(o, est, cur, converter{})
			notes = append(notes, fmt.Sprintf("no currency rates: only %d %s listings used", len(prices), cur))
		}
	}
	entries := make([]Listing, len(priced))
	for i, p := range priced {
		entries[i] = r.entry(p.raw, status[i])
		if rated {
			entries[i].Divine = p.value
		}
	}
	o.res.Entries = sortEntries(entries)
	if !ok && reason != "" {
		notes = append(notes, "no listings with "+reason)
	}
	if ok {
		notes = append(notes, baitNote(est), wideNote(est))
		if rated {
			notes = append(notes, r.mostlyListedNote(usedListings(priced, status), o.res.Estimate.Unit))
		}
	}
	return notes
}

// sellsInBulk reports whether item is a good that one seller lists many of and that is not
// searched by its stats (spec 9.1: waystones, gems, currency through the trade source; not
// uniques): each of a seller's listings is an instant buyout at its price, so the asking-price
// estimator keeps them all instead of the seller's cheapest.
func sellsInBulk(item *parser.Item) bool {
	return item != nil && !needsStats(item) && !item.IsUnique()
}

// fromPool compares the pooled listings with the user's item and, when the user's item has value
// units and the pool can price (estimator spec 8.4, 8.5: a comparable listing — compared, not
// incomparable, priced — and some weight), prices o from them (8.6): the estimate in the display
// unit, the listings behind it, the confidence and its reason, the basis, the stuck caution and
// the compared listings as o's entries. Their statuses are then the pool's: used, unpriced,
// incomparable, or not compared (no item details). It reports whether it priced o. o.compared is
// set whenever a listing was compared; when the pool does not price, its statuses stay the ones
// the asking-price estimator set. pool is not changed.
func (r *runner) fromPool(ctx context.Context, o *outcome, pool []Listing) bool {
	if r.mine == nil {
		return false
	}
	class := r.item.Class
	mine := profileOf(r.mine, class)
	pool = slices.Clone(pool)
	compared := false
	for i := range pool {
		l := &pool[i]
		if l.Item == nil {
			continue
		}
		theirs := listingProfile(r.mine, l.Item, class)
		c := compareWith(class, r.mine, l.Item, mine, theirs)
		l.Cmp, l.Standing, l.Gap = &c, standingOf(c), gapOf(mine, theirs, c)
		compared = true
	}
	if !compared {
		return false
	}
	pool = sortEntries(pool)
	// Unless the pool prices, the estimate is o's own search's: its listings carry its statuses,
	// and no other listing is "used".
	status := map[string]ListingStatus{}
	for _, e := range o.res.Entries {
		if e.ID != "" {
			status[e.ID] = e.Status
		}
	}
	for i := range pool {
		l := &pool[i]
		if s, ok := status[l.ID]; ok && l.ID != "" {
			l.Status = s
		} else if l.Status == ListingUsed {
			l.Status = ListingAbove
		}
	}
	o.compared = pool
	if mine.units() <= 0 {
		return false
	}
	priced := slices.Clone(pool)
	for i := range priced {
		l := &priced[i]
		switch {
		case l.Cmp == nil:
			l.Status = ListingNotCompared
		case l.Cmp.Incomparable:
			l.Status = ListingIncomparable
		case l.Divine <= 0:
			l.Status = ListingUnpriced
		default:
			l.Status = ListingUsed
		}
	}
	if !slices.ContainsFunc(priced, inPool) {
		return false
	}
	conv, _, err := r.rates.get(ctx)
	if err != nil {
		return false
	}
	now := r.now()
	e := estimatePoolWith(priced, class, now, defaultParams())
	o.at = now
	if e.Value <= 0 {
		return false // no weight: nothing like the user's item
	}
	u := chooseUnit(e.Value, r.prefer, r.plan.ExchangeID, conv)
	o.res.Estimate, o.res.Low, o.res.High = conv.amount(e.Value, u), conv.amount(e.Low, u), conv.amount(e.High, u)
	o.divine = e.Value
	o.res.Listings, o.res.Confidence, o.res.Entries = e.Used, e.Confidence, priced
	o.basis, o.reason, o.like, o.compared = e.Basis, e.Reason, e.Like, priced
	if e.Stuck >= 0 {
		s := priced[e.Stuck]
		o.stuck = stuckCaution(s.Indexed, now, conv.amount(s.Divine, u))
	}
	if e.Better >= 0 {
		o.better = betterCautionOf(priced[e.Better], func(d float64) Amount { return conv.amount(d, u) })
	}
	if e.Fresh > 0 {
		o.fresh = freshDiagnostic(e.Fresh, e.FreshAge)
	}
	return true
}

// poolSupport is the estimator's support (8.5) of pool against the user's item at the check's
// clock, and whether the pool can price the item at all (fromPool's conditions short of the
// rates: the user's item has value units, a listing has item details and a price in divine).
// pool is not changed.
func (r *runner) poolSupport(pool []Listing) (float64, bool) {
	if r.mine == nil {
		return 0, false
	}
	class := r.item.Class
	if profileOf(r.mine, class).units() <= 0 {
		return 0, false
	}
	var ls []Listing
	for _, l := range pool {
		if l.Item == nil {
			continue
		}
		c := compareIn(class, r.mine, l.Item)
		l.Cmp, l.Status = &c, ListingUsed
		switch {
		case c.Incomparable:
			l.Status = ListingIncomparable
		case l.Divine <= 0:
			l.Status = ListingUnpriced
		}
		ls = append(ls, l)
	}
	if !slices.ContainsFunc(ls, inPool) {
		return 0, false
	}
	return estimatePoolWith(ls, class, r.now(), defaultParams()).Support, true
}

// now is the time on the check's clock (Deps.Clock through the limiter).
func (r *runner) now() time.Time {
	if r.client != nil && r.client.Limiter != nil {
		return r.client.Limiter.Now()
	}
	return time.Now()
}

// pooledMatchesNote says how many of the exact search's listings are in the
// pool's estimate when a ladder search priced the item: "exact matches: 2"
// ("exact match: 1"); "" for none. No per-search price beside the pool's
// (spec section 4).
func pooledMatchesNote(exact *attempt, pool []Listing) string {
	ids := map[string]bool{}
	for _, e := range exact.o.res.Entries {
		if e.ID != "" {
			ids[e.ID] = true
		}
	}
	n := 0
	for _, l := range pool {
		if l.ID != "" && ids[l.ID] && l.Status == ListingUsed {
			n++
		}
	}
	switch n {
	case 0:
		return ""
	case 1:
		return "exact match: 1"
	}
	return fmt.Sprintf("exact matches: %d", n)
}

// exactMatchesNote summarises the exact search's estimate when a ladder
// search priced the item: "exact matches: 2 at ~5.00 divine" ("exact match:
// 1 at ..."); "" when the exact search priced nothing.
func exactMatchesNote(exact SourceResult) string {
	n := exact.Listings
	if n == 0 || exact.Estimate.IsZero() {
		return ""
	}
	if n == 1 {
		return "exact match: 1 at ~" + cautionAmount(exact.Estimate)
	}
	return fmt.Sprintf("exact matches: %d at ~%s", n, cautionAmount(exact.Estimate))
}

// skipExchange reports whether the bulk-exchange row of an exchange item is
// left out: poe.ninja and poe2scout lead the headline for currency, so the
// exchange request only goes out when the limiter can grant it without
// waiting (or its result is cached). With both third-party sources disabled
// it is the only source and always runs.
func (r *runner) skipExchange(req *trade.ExchangeRequest) bool {
	if r.opts.DisableNinja && r.opts.DisableScout {
		return false
	}
	if r.client.Limiter == nil || r.client.Limiter.CanAcquireNow(trade.PolicyExchange) {
		return false
	}
	return r.cache.get(cacheKey("exchange", r.league, req)) == nil
}

// cachedSearch runs search(q) through the result cache under kind.
func (r *runner) cachedSearch(ctx context.Context, kind string, q *trade.SearchRequest) (*queryResult, error) {
	qr, _, err := r.cache.do(ctx, cacheKey(kind, r.league, q), func(ctx context.Context) (*queryResult, bool, error) {
		return r.search(ctx, q)
	})
	return qr, err
}

// search runs q and fetches its first maxFetch listings. Prices are per
// unit: a stack's price is divided by its size. complete is false when a fetch failed part way.
func (r *runner) search(ctx context.Context, q *trade.SearchRequest) (*queryResult, bool, error) {
	s, err := r.client.Search(ctx, r.league, q)
	if err != nil {
		return nil, false, err
	}
	out := &queryResult{League: r.league, QueryID: s.ID, Total: s.Total, Fetched: min(len(s.Result), maxFetch)}
	fetched, unreadable, ferr := r.client.FetchFirst(ctx, s, maxFetch)
	for _, f := range fetched {
		p := f.Listing.Price
		if p == nil || p.Amount <= 0 || p.Currency == "" {
			continue
		}
		amount := p.Amount
		if n := f.Item.StackSize; n > 1 {
			amount /= float64(n)
		}
		var magicName string
		if f.Item.Rarity == "Magic" {
			magicName = stripMarkup(f.Item.TypeLine)
		}
		l := listing{
			MagicName: magicName,
			ID:        f.ID, Amount: amount, Currency: p.Currency, Seller: f.Listing.Account.Name,
			Indexed: parseIndexed(f.Listing.Indexed), Stack: f.Item.StackSize,
			Item: listedItemSummaryWith(f.Item, r.matcher, r.rules, r.item.Class),
		}
		l.Build = l.Item.CraftCopy()
		l.Checked = r.matchesCheckedItem(l)
		out.Listings = append(out.Listings, l)
	}
	var unread string
	switch {
	case unreadable == 1:
		unread = "1 listing could not be read"
	case unreadable > 1:
		unread = fmt.Sprintf("%d listings could not be read", unreadable)
	}
	if ferr != nil {
		if len(fetched) == 0 {
			return out, false, ferr
		}
		// Partial: price from what we have, but do not cache it.
		out.FetchNote = joinNotes([]string{fmt.Sprintf("only %d listings fetched (%s)", len(fetched), errNote(ferr)), unread})
		return out, false, nil
	}
	out.FetchNote = unread
	return out, true, nil
}

// exchangeSource prices currency on the bulk exchange.
func (r *runner) exchangeSource(ctx context.Context) (o outcome) {
	start := time.Now()
	o = outcome{res: SourceResult{Source: SourceExchange}}
	defer func() { o.res.Elapsed = time.Since(start) }()

	req := r.plan.Exchange
	if r.skipExchange(req) {
		o.res.Note = exchangeSkippedNote
		return o
	}
	qr, err := r.exchange(ctx, req)
	if qr != nil && qr.QueryID != "" {
		o.res.URL = trade.ExchangeURL(r.league, qr.QueryID)
	}
	if err != nil {
		o.res.Err, o.res.Note = err, errNote(err)
		return o
	}
	o.res.Total = qr.Total
	offers := make([]pricedListing, len(qr.Listings))
	for i, l := range qr.Listings {
		offers[i] = pricedListing{value: l.Amount, raw: l}
	}
	est, status, ok := estimateListings(offers)
	if !ok {
		o.res.Note = "no offers found"
		return o
	}
	// Offers are priced in the "have" currency per unit of "want".
	cur := req.Query.Have[0]
	if r.plan.Invert {
		est, cur = est.invert(), req.Query.Want[0]
	}
	conv, _, _ := r.rates.get(ctx)
	r.present(&o, est, cur, conv)
	entries := make([]Listing, len(offers))
	for i, p := range offers {
		e := r.entry(p.raw, status[i])
		if r.plan.Invert {
			// The offer is "X exalted per divine": priced per Exalted Orb it is
			// 1/X divine, and the seller's stock is divines, not the item.
			e.Amount, e.Currency, e.Stock = 1/p.raw.Amount, cur, 0
			e.CurrencyName = r.lookupName(cur)
		}
		e.Divine, _ = conv.toDivine(e.Amount, e.Currency)
		entries[i] = e
	}
	o.res.Entries = sortEntries(entries)
	notes := []string{baitNote(est), wideNote(est)}
	if !r.plan.Invert {
		// Inverted offers are "exalted per divine", not the item's price.
		notes = append(notes, r.mostlyListedNote(usedListings(offers, status), o.res.Estimate.Unit))
	}
	o.res.Note = joinNotes(notes)
	return o
}

// exchange runs (or reuses) a bulk-exchange query. Each listing is one offer:
// Amount = "have" currency paid per unit received.
func (r *runner) exchange(ctx context.Context, req *trade.ExchangeRequest) (*queryResult, error) {
	qr, _, err := r.cache.do(ctx, cacheKey("exchange", r.league, req), func(ctx context.Context) (*queryResult, bool, error) {
		resp, err := r.client.Exchange(ctx, r.league, req)
		if err != nil {
			return nil, false, err
		}
		have, want := req.Query.Have[0], req.Query.Want[0]
		out := &queryResult{QueryID: resp.ID, Total: resp.Total}
		for _, res := range resp.Result {
			if res == nil {
				continue
			}
			for _, off := range res.Listing.Offers {
				pay, get := off.Exchange, off.Item
				if pay.Currency != have || get.Currency != want || pay.Amount <= 0 || get.Amount <= 0 {
					continue
				}
				if get.Stock > 0 && get.Stock < int(get.Amount) {
					continue // cannot fill even one trade
				}
				out.Listings = append(out.Listings, listing{
					Amount: pay.Amount / get.Amount, Currency: have, Seller: res.Listing.Account.Name,
					Indexed: parseIndexed(res.Listing.Indexed), Stock: get.Stock,
				})
			}
		}
		return out, true, nil
	})
	return qr, err
}

// exchangeRates is the last rate fallback: exalted per divine from the bulk exchange.
func (r *runner) exchangeRates(ctx context.Context) (*sources.Rates, error) {
	qr, err := r.exchange(ctx, trade.NewExchangeRequest(trade.CurrencyExalted, trade.CurrencyDivine))
	if err != nil {
		return nil, err
	}
	var ratios []float64
	for _, l := range qr.Listings {
		ratios = append(ratios, l.Amount)
	}
	est, ok := estimatePrices(ratios)
	if !ok || est.Used < MediumConfidenceListings {
		return nil, errors.New("too few exalted→divine offers")
	}
	return &sources.Rates{
		Source:           SourceExchange,
		ExaltedPerDivine: est.Value,
		Values:           map[string]float64{"divine": 1, "exalted": 1 / est.Value},
	}, nil
}

// present fills Estimate/Low/High/Listings/Confidence from est (in currency
// cur), converting to divines when possible.
func (r *runner) present(o *outcome, est estimate, cur string, conv converter) {
	o.res.Listings = est.Used
	o.res.Confidence = confidenceFor(est.Used)
	if est.Wide {
		o.res.Confidence = lowerConfidence(o.res.Confidence)
	}
	if d, ok := conv.toDivine(est.Value, cur); ok {
		lo, _ := conv.toDivine(est.Low, cur)
		hi, _ := conv.toDivine(est.High, cur)
		u := chooseUnit(d, r.prefer, r.plan.ExchangeID, conv)
		o.res.Estimate, o.res.Low, o.res.High = conv.amount(d, u), conv.amount(lo, u), conv.amount(hi, u)
		o.divine = d
		return
	}
	// No rate for cur: show it as listed (cur is a display unit here).
	u := Unit(normalizeCurrency(cur))
	o.res.Estimate = Amount{Value: est.Value, Unit: u}
	o.res.Low = Amount{Value: est.Low, Unit: u}
	o.res.High = Amount{Value: est.High, Unit: u}
}

// dominantUnit returns the display unit most listings use and their prices.
func dominantUnit(ls []listing) (string, []float64) {
	by := map[string][]float64{}
	for _, l := range ls {
		c := normalizeCurrency(l.Currency)
		if validUnit(Unit(c)) && c != "" {
			by[c] = append(by[c], l.Amount)
		}
	}
	best := ""
	for _, c := range []string{"divine", "exalted", "chaos"} {
		if len(by[c]) > len(by[best]) {
			best = c
		}
	}
	return best, by[best]
}

func baitNote(est estimate) string {
	switch est.Dropped {
	case 0:
		return ""
	case 1:
		return "1 bait listing ignored"
	}
	return fmt.Sprintf("%d bait listings ignored", est.Dropped)
}

func wideNote(est estimate) string {
	if est.Wide {
		return wideSpreadNote
	}
	return ""
}

func joinNotes(notes []string) string {
	var out []string
	for _, n := range notes {
		if n != "" {
			out = append(out, n)
		}
	}
	return strings.Join(out, "; ")
}

// maintenanceNote is the trade source's note while the trade site is down
// for maintenance (*trade.MaintenanceError).
const maintenanceNote = "the trade site is down for maintenance"

// errNote is the short note shown for a failed source.
func errNote(err error) string {
	var rl *trade.RateLimitError
	var ae *trade.APIError
	var he *sources.HTTPError
	var me *trade.MaintenanceError
	switch {
	case errors.As(err, &me):
		return maintenanceNote
	case errors.As(err, &rl):
		return fmt.Sprintf("rate limited, retry in %s", rl.Wait.Round(time.Second))
	case errors.Is(err, trade.ErrBadQuery) && errors.As(err, &ae):
		return "query rejected: " + ae.Message
	case errors.As(err, &ae):
		return fmt.Sprintf("trade API error (HTTP %d)", ae.Status)
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, sources.ErrNotFound):
		return "no price for this item"
	case errors.As(err, &he):
		return fmt.Sprintf("HTTP %d", he.Status)
	}
	s := err.Error()
	if len(s) > 80 {
		s = s[:77] + "..."
	}
	return s
}
