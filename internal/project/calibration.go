package project

import (
	"slices"
	"time"

	"pricerth/internal/price"
)

type Calibration struct {
	Count      int
	Ratio, Ask float64
}

// PersonalAsk uses the original market estimate as the denominator, even
// if the user sold at an earlier personalized suggestion.
func (l Library) PersonalAsk(league string, r *price.Result, now time.Time) Calibration {
	var c Calibration
	if r == nil || r.Item == nil || r.Mine == nil || r.Mine.BaseType == "" || r.Suggestions == nil || (r.Mine.Rarity != "Magic" && r.Mine.Rarity != "Rare") || r.Basis != price.BasisSimilar {
		return c
	}
	p := r.Suggestions
	var ratios []float64
	seen := map[time.Time]bool{}
	for _, s := range l.Sales {
		if s.League != league || s.Class != r.Item.Class || s.Base != r.Mine.BaseType || s.Rarity != r.Mine.Rarity || s.Corrupted != r.Mine.Corrupted ||
			s.At.After(now) || now.Sub(s.At) > 30*24*time.Hour || seen[s.At] || s.Estimated <= 0 || s.Received <= 0 || s.Estimated < p.Fair/2 || s.Estimated > 2*p.Fair {
			continue
		}
		seen[s.At] = true
		ratios = append(ratios, s.Received/s.Estimated)
	}
	n := len(ratios)
	c.Count = n
	if n < 5 {
		return c
	}
	slices.Sort(ratios)
	c.Ratio = (ratios[(n-1)/2] + ratios[n/2]) / 2
	if ratios[3*n/4] > 1.6*ratios[n/4] {
		return c
	}
	correction := (c.Ratio - 1) * float64(n) / float64(n+5)
	c.Ask = min(p.Patient, max(p.Quick, p.Fair*(1+max(-.15, min(.15, correction)))))
	return c
}
