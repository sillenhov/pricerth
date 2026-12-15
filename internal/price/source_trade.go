package price

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"pricerth/internal/sources"
	"pricerth/internal/trade"
)

// Notes of the trade source.
const (
	// noInstantNote: item searches only use instant-buyout (securable) listings.
	noInstantNote = "no instant-buyout listings"
	// relaxedNote marks a result from the relaxed retry (trade.Plan.Relaxed).
	relaxedNote = "similar items (relaxed search)"
	// relaxedSkippedNote: the relaxed retry would have had to wait for the
	// search rate limit, so it was left out to keep budget for the next check.
	relaxedSkippedNote = "relaxed search skipped (rate limit)"
	// relaxedWarning is the Result warning when the relaxed retry priced the
	// item: similar items can floor-price a good item with a thin market.
	relaxedWarning = "priced from similar items: check exact matches on the trade site"
	// exchangeSkippedNote: the bulk exchange would have had to wait for its
	// rate limit while poe.ninja / poe2scout price the item anyway.
	exchangeSkippedNote = "skipped (rate limit)"
	// wideSpreadNote marks an estimate whose window prices vary widely.
	wideSpreadNote = "prices vary widely"
)

// tradeSource runs the item search (see searches), fetches the first
// maxFetch listings and estimates the price from them.
func (r *runner) tradeSource(ctx context.Context) (o outcome) {
	start := time.Now()
	o = outcome{res: SourceResult{Source: SourceTrade}}
	defer func() { o.res.Elapsed = time.Since(start) }()

	sr, err := r.searches(ctx)
	qr := sr.used
	// "Open on trade site" shows the exact matches when there are any, even
	// when the price comes from the relaxed search.
	linked, linkedQuery := qr, sr.query
	if sr.relaxed && len(sr.strict.Listings) > 0 {
		linked, linkedQuery = sr.strict, r.plan.Search
	}
	if linked != nil && linked.QueryID != "" {
		o.res.URL = trade.SearchURL(r.league, linked.QueryID)
	} else {
		o.res.URL = trade.SearchURLForQuery(r.league, linkedQuery)
	}
	if err != nil {
		o.res.Err, o.res.Note = err, errNote(err)
		return o
	}
	o.res.Total = qr.Total
	if len(qr.Listings) == 0 {
		o.res.Note = joinNotes([]string{noInstantNote, sr.note})
		return o
	}
	var notes []string
	if sr.relaxed {
		notes = append(notes, relaxedNote, r.exactMatchesNote(ctx, sr.strict))
	}
	notes = append(notes, sr.note, qr.note)
	notes = append(notes, r.priceListings(ctx, &o, qr.Listings)...)
	if sr.relaxed && !o.res.Estimate.IsZero() {
		// Similar items, not this one: a good item with a thin market would
		// be floor-priced, so the estimate is never more than low confidence.
		o.res.Confidence = ConfidenceLow
		o.warning = relaxedWarning
	}
	o.res.Note = joinNotes(notes)
	return o
}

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
		est, status, ok = estimateListings(priced)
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
		est, status, ok = estimateListings(priced)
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

// exactMatchesNote summarises the strict search's listings when the relaxed
// search priced the item: "exact matches: 2 at ~5.00 divine" ("exact match: 1
// at ..."); "" when the strict search priced nothing.
func (r *runner) exactMatchesNote(ctx context.Context, strict *queryResult) string {
	if strict == nil || len(strict.Listings) == 0 {
		return ""
	}
	var exact outcome
	r.priceListings(ctx, &exact, strict.Listings)
	n := exact.res.Listings
	if n == 0 || exact.res.Estimate.IsZero() {
		return ""
	}
	if n == 1 {
		return "exact match: 1 at ~" + exact.res.Estimate.String()
	}
	return fmt.Sprintf("exact matches: %d at ~%s", n, exact.res.Estimate)
}

// searches runs the item search; at most 2 searches go out, instant-buyout (securable) only:
//   - without a relaxed retry: the plan's search;
//   - with one (rare / magic gear with stat filters): the strict search; if
//     it has fewer than MediumConfidenceListings listings, the relaxed
//     search, whose result is used only if it has more listings. The
//     relaxed search is skipped (with a note) when the search limiter could
//     not grant it right away and its result is not cached.
//
// Results are cached per kind, so strict and relaxed never share an entry.
func (r *runner) searches(ctx context.Context) (searchOutcome, error) {
	strict, retry := r.plan.Search, r.plan.Relaxed
	if retry == nil {
		qr, err := r.cachedSearch(ctx, "search", strict)
		return searchOutcome{used: qr, query: strict}, err
	}
	qr, err := r.cachedSearch(ctx, "search-strict", strict)
	out := searchOutcome{used: qr, query: strict}
	if err != nil || len(qr.Listings) >= MediumConfidenceListings {
		return out, err
	}
	if !r.searchFreeNow() && r.cache.get(cacheKey("search-relaxed", r.league, retry)) == nil {
		out.note = relaxedSkippedNote
		return out, nil
	}
	rq, rerr := r.cachedSearch(ctx, "search-relaxed", retry)
	switch {
	case rerr != nil:
		out.note = "relaxed search: " + errNote(rerr)
	case len(rq.Listings) > len(qr.Listings):
		return searchOutcome{used: rq, query: retry, relaxed: true, strict: qr}, nil
	}
	return out, nil
}

// searchOutcome is what searches found.
type searchOutcome struct {
	used    *queryResult         // the result to price (nil if the search failed)
	query   *trade.SearchRequest // its query
	relaxed bool                 // used is the relaxed retry's result
	strict  *queryResult         // with relaxed: the strict search's result (the exact matches)
	note    string               // a failed or skipped relaxed search
}

// searchFreeNow reports whether a trade search could go out without waiting
// for the rate limiter (always true without a limiter).
func (r *runner) searchFreeNow() bool {
	return r.client.Limiter == nil || r.client.Limiter.CanAcquireNow(trade.PolicySearch)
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
	out := &queryResult{QueryID: s.ID, Total: s.Total}
	fetched, ferr := r.client.FetchFirst(ctx, s, maxFetch)
	for _, f := range fetched {
		p := f.Listing.Price
		if p == nil || p.Amount <= 0 || p.Currency == "" {
			continue
		}
		amount := p.Amount
		if n := f.Item.StackSize; n > 1 {
			amount /= float64(n)
		}
		out.Listings = append(out.Listings, listing{
			Amount: amount, Currency: p.Currency, Seller: f.Listing.Account.Name,
			Indexed: parseIndexed(f.Listing.Indexed), Stack: f.Item.StackSize,
			Item: listedItemSummaryWith(f.Item, r.matcher, r.rules, r.item.Class),
		})
	}
	if ferr != nil {
		if len(fetched) == 0 {
			return out, false, ferr
		}
		// Partial: price from what we have, but do not cache it.
		out.note = fmt.Sprintf("only %d listings fetched (%s)", len(fetched), errNote(ferr))
		return out, false, nil
	}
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

// errNote is the short note shown for a failed source.
func errNote(err error) string {
	var rl *trade.RateLimitError
	var ae *trade.APIError
	var he *sources.HTTPError
	switch {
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
