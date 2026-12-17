package price

import (
	"time"

	bolt "go.etcd.io/bbolt"
	"pricerth/internal/parser"
)

// LocalQuotes reads one transaction for an entire set of owned items.
// Ignore low confidence estimates, custom search variants and stale marks.
func LocalQuotes(dir, league string, items map[string]*parser.Item, now time.Time) (map[string]TrendPoint, error) {
	keys := make(map[string]string, len(items))
	for id, it := range items {
		if it != nil {
			keys[historyKey(&Result{League: league, Item: it})] = id
		}
	}
	out := map[string]TrendPoint{}
	if len(keys) == 0 {
		return out, nil
	}
	err := historyDB(dir, false, func(b *bolt.Bucket) error {
		return scanPoints(b, now.Add(-24*time.Hour).Unix(), func(o observation) {
			id, ok := keys[o.Key]
			if !ok || o.Sellers != 0 || o.Time > now.Unix() {
				return
			}
			delete(keys, o.Key)
			if o.Confidence != ConfidenceHigh && o.Confidence != ConfidenceMedium {
				return
			}
			out[id] = TrendPoint{At: time.Unix(o.Time, 0), Divine: o.Divine, Confidence: o.Confidence}
		})
	})
	return out, err
}

// CraftMovement uses an estimate at the start of tracking and another
// after the final check. Attribute market movement only when the exact
// same trade query has independent observations at both endpoints.
func (t Trends) CraftMovement(end Trends, created, first, last time.Time) (before, after TrendPoint, market float64, paired bool) {
	if t.Filtered || end.Filtered || created.IsZero() || first.Before(created) || last.Before(first) {
		return
	}
	for _, p := range t.Estimates {
		if !p.At.After(created) && created.Sub(p.At) <= time.Hour {
			before = p
			break
		}
	}
	if before.At.IsZero() {
		return
	}
	for _, p := range end.Estimates {
		if p.At.After(before.At) && !p.At.Before(last.Add(-time.Hour)) {
			after = p
			break
		}
	}
	if after.At.IsZero() || before.query == "" || before.query != after.query || t.Query != before.query || end.Query != after.query {
		return
	}
	pair := Trends{Query: t.Query, Estimates: []TrendPoint{after, before}, Asks: end.Asks}
	a, b, ok := pair.PairedAsks()
	if ok && a.Sellers >= 3 && b.Sellers >= 3 && before.Confidence != ConfidenceLow && after.Confidence != ConfidenceLow {
		market = before.Divine * (b.Divine/a.Divine - 1)
		paired = true
	}
	return
}
