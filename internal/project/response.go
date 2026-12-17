package project

import (
	"math"
	"slices"
	"time"
)

// Response fits a class and price band on confirmed sales. Aged listings
// and price reductions can veto an increase but never become fake sales.
type Response struct {
	Sold, Open, Reduced, Tested        int
	MarketError, AdjustedError, Factor float64
	Reason                             string
}

func (l Library) MarketResponse(league, class string, amount float64, now time.Time) Response {
	var r Response
	if amount <= 0 || class == "" || league == "" {
		return r
	}
	since := now.AddDate(0, 0, -60)
	inBand := func(a float64) bool { return a >= amount*.5 && a <= amount*2 }
	seen := map[time.Time]bool{}
	var history []Sale
	for _, s := range l.Sales {
		if s.League != league || s.Class != class || s.At.Before(since) || s.At.After(now) || !inBand(s.Estimated) || s.Received <= 0 || seen[s.At.UTC()] {
			continue
		}
		seen[s.At.UTC()] = true
		history = append(history, s)
		if s.Listing != nil && len(s.Listing.Changes) > 1 && s.Listing.Latest() < s.Listing.Changes[0].Unit*.9 {
			r.Reduced++
		}
	}
	for _, h := range l.Owned {
		if h.Item == nil || h.Item.Class != class || h.League != league || h.Listing == nil || len(h.Listing.Changes) == 0 || !inBand(h.Listing.Latest()) {
			continue
		}
		first := h.Listing.Changes[0]
		if first.At.Before(since) || first.At.After(now) {
			continue
		}
		if now.Sub(h.Listing.Changes[len(h.Listing.Changes)-1].At) >= 48*time.Hour {
			r.Open++
		}
		if h.Listing.Latest() < first.Unit*.9 {
			r.Reduced++
		}
	}
	slices.SortFunc(history, func(a, b Sale) int { return a.At.Compare(b.At) })
	var ratios, base, adjusted []float64
	factor := func() float64 {
		return 1 + max(-.12, min(.12, (median(ratios)-1)*float64(len(ratios))/float64(len(ratios)+8)))
	}
	for _, s := range history {
		if len(ratios) >= 6 {
			base = append(base, math.Abs(s.Estimated/s.Received-1))
			adjusted = append(adjusted, math.Abs(s.Estimated*factor()/s.Received-1))
		}
		ratios = append(ratios, s.Received/s.Estimated)
	}
	r.Sold = len(history)
	r.Tested = len(base)
	if r.Tested > 0 {
		r.MarketError = median(base)
		r.AdjustedError = median(adjusted)
	}
	switch {
	case r.Tested < 4:
		r.Reason = "Needs ten independent sales with estimates."
	case r.AdjustedError+.01 >= r.MarketError:
		r.Reason = "Earlier sales did not improve later predictions enough."
	case factor() > 1 && (r.Open >= 3 || r.Reduced >= 3):
		r.Reason = "Price cuts or slow listings block an increase."
	default:
		r.Factor = factor()
	}
	return r
}
