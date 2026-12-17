package project

import (
	"time"
)

type Performance struct {
	Liquidity
	Listed, Acquired    int
	Committed, Realized float64
	Sales               int
}

// Compare strategies within a league. Only unit equipment sales with a
// recorded initial ask can supply a sale-to-ask ratio. Never inflate a quote.
func (l Library) Performance(league string, now time.Time) map[string]Performance {
	out := map[string]Performance{}
	for _, q := range l.Liquidity(league, now) {
		if q.Strategy != "" {
			out[q.Strategy] = Performance{Liquidity: q}
		}
	}
	for _, h := range l.Owned {
		if h.League != league {
			continue
		}
		label := h.Strategy
		if h.Investment != nil {
			label = h.Investment.Strategy
		}
		if h.Listing != nil && h.Listing.Strategy != "" {
			label = h.Listing.Strategy
		}
		if label == "" {
			continue
		}
		v := out[label]
		v.Strategy = label
		if h.Listing != nil {
			v.Listed++
		}
		v.Acquired++
		if h.PaidKnown {
			v.Committed += float64(h.Quantity) * h.Paid
		} else if h.Investment != nil {
			n, _ := h.Investment.Cost()
			v.Committed += n
		}
		out[label] = v
	}
	ratios := map[string][]float64{}
	for _, s := range l.Sales {
		if s.League != league || s.Class == "" || s.Listing == nil || s.Listing.Strategy == "" || len(s.Listing.Changes) == 0 || s.At.After(now) || s.At.Before(now.AddDate(0, 0, -90)) {
			continue
		}
		k := s.Listing.Strategy
		ratios[k] = append(ratios[k], min(1, s.Received/s.Listing.Changes[0].Unit))
	}
	for k, x := range ratios {
		v := out[k]
		v.Sales = len(x)
		if v.Sales >= 5 {
			v.Realized = median(x)
		}
		out[k] = v
	}
	return out
}
func (v Performance) Speed() float64 {
	if v.Observed < 5 {
		return -1
	}
	return float64(v.Within48) / float64(v.Observed)
}
func (v Performance) Proceeds(ask float64) float64 {
	if v.Sales < 5 || v.Realized <= 0 {
		return ask
	}
	return ask * min(1, v.Realized)
}
