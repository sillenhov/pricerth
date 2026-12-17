package project

import (
	"math"
	"slices"
	"time"

	"pricerth/internal/price"
)

type SaleWindow struct {
	Count             int
	Low, Median, High float64
}

type Calibration struct {
	Timing                     SaleWindow
	Count, Tested              int
	Ratio, Ask                 float64
	MarketError, AdjustedError float64
	Paused                     bool
}

func median(xs []float64) float64 {
	slices.Sort(xs)
	return (xs[(len(xs)-1)/2] + xs[len(xs)/2]) / 2
}

// An older record may lack the listing range. In that case score the
// bounded correction alone, without borrowing today's market range.
func adjustedAsk(p price.ListingPrices, history []Sale) (ask, ratio float64) {
	var ratios []float64
	for _, s := range history {
		if s.Estimated >= p.Fair/2 && s.Estimated <= 2*p.Fair {
			ratios = append(ratios, s.Received/s.Estimated)
		}
	}
	n := len(ratios)
	if n < 5 {
		return 0, 0
	}
	ratio = median(ratios)
	if ratios[3*n/4] > 1.6*ratios[n/4] {
		return 0, ratio
	}
	correction := (ratio - 1) * float64(n) / float64(n+5)
	ask = p.Fair * (1 + max(-.15, min(.15, correction)))
	if p.Quick > 0 && p.Quick <= p.Fair && p.Patient >= p.Fair {
		ask = min(p.Patient, max(p.Quick, ask))
	}
	return ask, ratio
}

// PersonalAsk uses the original market estimate as the denominator, even
// if the user sold at an earlier personalized suggestion.
func (l Library) PersonalAsk(league string, r *price.Result, now time.Time) Calibration {
	var c Calibration
	if r == nil || r.Item == nil || r.Mine == nil || r.Mine.BaseType == "" || r.Suggestions == nil || r.Suggestions.Fair <= 0 || (r.Mine.Rarity != "Magic" && r.Mine.Rarity != "Rare") || r.Basis != price.BasisSimilar || r.BoundKind != price.BoundNone {
		return c
	}
	p := r.Suggestions
	var sales []Sale
	seen := map[time.Time]bool{}
	for _, s := range l.Sales {
		at := s.At.UTC()
		if s.League != league || s.Class != r.Item.Class || s.Base != r.Mine.BaseType || s.Rarity != r.Mine.Rarity || s.Corrupted != r.Mine.Corrupted ||
			at.After(now) || now.Sub(at) > 30*24*time.Hour || seen[at] || s.Estimated <= 0 || s.Received <= 0 || s.Estimated < p.Fair/2 || s.Estimated > 2*p.Fair {
			continue
		}
		seen[at] = true
		sales = append(sales, s)
	}
	c.Count = len(sales)
	c.Timing = saleWindow(sales, 1)
	c.Ask, c.Ratio = adjustedAsk(*p, sales)
	if c.Count < 6 {
		return c
	}
	slices.SortFunc(sales, func(a, b Sale) int { return a.At.Compare(b.At) })
	// Score the last eight comparable sales in chronological order. Each
	// prediction sees only earlier sales, including when imported out of order.
	var market, adjusted []float64
	for i := max(5, c.Count-8); i < c.Count; i++ {
		s := sales[i]
		ask, _ := adjustedAsk(price.ListingPrices{Fair: s.Estimated, Quick: s.Quick, Patient: s.Patient}, sales[:i])
		if ask <= 0 {
			continue
		}
		market = append(market, math.Abs(s.Estimated-s.Received)/s.Received)
		adjusted = append(adjusted, math.Abs(ask-s.Received)/s.Received)
	}
	c.Tested = len(market)
	if c.Tested > 0 {
		c.MarketError, c.AdjustedError = median(market), median(adjusted)
		c.Paused = c.Tested >= 3 && c.AdjustedError >= c.MarketError
		if c.Paused {
			c.Ask = 0
		}
	}
	return c
}

// Compare sale times near the proposed ask relative to each item's own
// market estimate. Records without an original ask cannot establish pace.
func saleWindow(sales []Sale, ratio float64) SaleWindow {
	var hrs []float64
	for _, s := range sales {
		if s.Hours > 0 && s.Estimated > 0 && s.Asking > 0 && math.Abs(s.Asking/s.Estimated-ratio) <= .1+1e-9 {
			hrs = append(hrs, s.Hours)
		}
	}
	w := SaleWindow{Count: len(hrs)}
	if len(hrs) >= 5 {
		w.Median = median(hrs)
		w.Low, w.High = hrs[(len(hrs)-1)/4], hrs[(3*len(hrs))/4]
	}
	return w
}
