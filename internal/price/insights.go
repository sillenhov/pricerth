package price

import (
	"math"
	"slices"
	"time"
)

// SearchObservation is only available after an eligible primary query.
// Watches must match the complete query including its applied weights.
func (r *Result) SearchObservation(key string) (TrendPoint, bool) {
	if r == nil || key == "" || r.searchHistory != key || r.observedAsk.Sellers < 2 {
		return TrendPoint{}, false
	}
	return r.observedAsk, true
}

// PairedAsks links each end of the estimate history to a real response.
// Missing quotes, fallback-only searches and different queries cannot
// explain an estimate change. The two deltas are independent observations.
func (t Trends) PairedAsks() (earlier, latest TrendPoint, ok bool) {
	if len(t.Estimates) < 2 || t.Query == "" {
		return
	}
	first, last := t.Estimates[len(t.Estimates)-1], t.Estimates[0]
	if first.query != t.Query || last.query != t.Query {
		return
	}
	for _, p := range t.Asks {
		if d := last.At.Sub(p.At); latest.At.IsZero() && d >= 0 && d < ResultTTL {
			latest = p
		}
		if d := first.At.Sub(p.At); d >= 0 && d < ResultTTL {
			earlier = p
			break
		}
	}
	return earlier, latest, !earlier.At.IsZero() && latest.At.After(earlier.At)
}

type Distribution struct {
	Low, Median, High, TypicalMove float64
	Count                          int
}

// Describe takes newest-first observations. TypicalMove is the median
// absolute percent change between adjacent observations, not annualized.
func Describe(points []TrendPoint) Distribution {
	if len(points) == 0 {
		return Distribution{}
	}
	values := make([]float64, 0, len(points))
	var changes []float64
	for i, p := range points {
		if !validPrice(p.Divine) {
			continue
		}
		values = append(values, p.Divine)
		if i > 0 && validPrice(points[i-1].Divine) && points[i-1].At.After(p.At) {
			changes = append(changes, 100*math.Abs(points[i-1].Divine/p.Divine-1))
		}
	}
	if len(values) == 0 {
		return Distribution{}
	}
	slices.Sort(values)
	d := Distribution{Count: len(values), Low: quantile(values, .25), Median: median(values), High: quantile(values, .75)}
	if len(changes) >= 2 {
		slices.Sort(changes)
		d.TypicalMove = median(changes)
	}
	return d
}

// SearchReference keeps one quote per elapsed hour to avoid multiple
// refreshments in a short session dominating a saved alert threshold.
func (t Trends) SearchReference() Distribution {
	var hours []TrendPoint
	for _, p := range t.Asks {
		if p.Sellers < 2 || len(hours) > 0 && hours[len(hours)-1].At.Sub(p.At) < time.Hour {
			continue
		}
		hours = append(hours, p)
	}
	return Describe(hours)
}
