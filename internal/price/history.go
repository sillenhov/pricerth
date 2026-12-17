package price

import (
	"cmp"
	"math"
	"slices"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

const historyInterval = time.Hour

type HistoryPoint struct {
	At     time.Time
	Divine float64
}

// PriceHistory summarizes prior checks, excluding the current observation.
// Amounts are per item in divines regardless of the displayed currency.
type PriceHistory struct {
	Recent   []HistoryPoint `json:"-"`
	Count    int            `json:"previousChecks"`
	At       time.Time      `json:"previousAt"`
	Previous float64        `json:"previousDivine"`
	Min      float64        `json:"minDivine"`
	Max      float64        `json:"maxDivine"`
}

type observation struct {
	Peer       string     `json:"-"`
	Confidence Confidence `json:"-"`
	Support    int        `json:"-"`
	Search     string     `json:"-"`
	Sellers    int        `json:"-"`
	Key        string     `json:"key"`
	Time       int64      `json:"time"`
	Divine     float64    `json:"divine"`
}

func historyKey(res *Result) string {
	item := *res.Item
	item.Raw, item.Note, item.StackSize, item.MaxStackSize = "", nil, 0, 0
	item.Dropped = nil
	item.Mods = slices.Clone(item.Mods)
	for i := range item.Mods {
		item.Mods[i].Raw = ""
	}
	return cacheKey("history-v1", res.League, item)
}

func legacyHistoryKey(res *Result) string {
	item := *res.Item
	item.Raw, item.Note, item.StackSize, item.MaxStackSize = "", nil, 0, 0
	return cacheKey("history-v1", res.League, item)
}

func validPrice(x float64) bool { return x > 0 && !math.IsInf(x, 0) }

// Group only standard checks on comparable bases. This fingerprint never
// replaces the exact item key or influences the price model.
func peerKey(r *Result) string {
	it := r.Item
	if it.Class == "" || it.BaseType == "" || it.Unidentified || len(r.filterChoices) > 0 || it.IsCurrency() {
		return ""
	}
	name := ""
	if it.IsUnique() {
		name = it.Name
	}
	return cacheKey("base-history", r.League, []any{it.Class, it.BaseType, it.Rarity, name, it.ItemLevel / 10, it.GemLevel, it.AreaLevel, it.WaystoneTier, it.RuneSockets, it.GemSockets, it.Corrupted, it.TwiceCorrupted, it.Sanctified, it.FracturedItem, it.Mirrored})
}

type marketSnapshot struct {
	search   string
	response *queryResult
}

func (res *Result) seriesKey(key string) string {
	if len(res.filterChoices) == 0 {
		return key
	}
	choices := slices.Clone(res.filterChoices)
	slices.SortFunc(choices, func(a, b FilterChoice) int { return cmp.Compare(a.ID, b.ID) })
	return cacheKey("filtered-history", key, choices)
}

func (s marketSnapshot) sample(res *Result, now time.Time) observation {
	q := s.response
	if q == nil || q.Saved.IsZero() || q.FetchNote != "" || q.Saved.After(now) || now.Sub(q.Saved) >= ResultTTL {
		return observation{}
	}
	ids := map[string]bool{}
	for _, l := range q.Listings {
		if l.ID != "" {
			ids[l.ID] = true
		}
	}
	cheapest := map[string]float64{}
	for _, l := range res.MarketListings() {
		if !ids[l.ID] || res.IsOwn(l) || l.Status != ListingUsed && l.Status != ListingAbove || !validPrice(l.Divine) {
			continue
		}
		seller := strings.ToLower(strings.TrimSpace(l.Seller))
		if seller == "" || res.OwnListing != nil && strings.EqualFold(res.OwnListing.Seller, seller) {
			continue
		}
		if price, ok := cheapest[seller]; !ok || l.Divine < price {
			cheapest[seller] = l.Divine
		}
	}
	var prices []float64
	for _, p := range cheapest {
		prices = append(prices, p)
	}
	if len(prices) < 2 {
		return observation{}
	}
	slices.Sort(prices)
	return observation{Key: res.seriesKey(s.search), Time: q.Saved.Unix(), Divine: median(prices), Sellers: len(prices)}
}

func recordHistory(res *Result, dir string, now time.Time) error {
	return recordSnapshots(res, dir, now, 0, marketSnapshot{})
}

func recordSnapshots(res *Result, dir string, now time.Time, days int, s marketSnapshot) error {
	if res.Item == nil || res.League == "" || res.FilterError != "" {
		return nil
	}
	if s.search != "" {
		res.searchHistory = res.seriesKey(s.search)
	}
	ask := s.sample(res, now)
	if ask.Sellers > 0 {
		res.observedAsk = TrendPoint{At: time.Unix(ask.Time, 0), Divine: ask.Divine, Sellers: ask.Sellers}
	}
	d, ok := res.Rates.ToDivine(res.Headline)
	valid := ok && validPrice(d) && res.BoundKind == BoundNone && len(res.Cautions) == 0 && res.Confidence != ConfidenceNone && (res.Basis == BasisSimilar || res.Basis == BasisAsks || res.Basis == BasisMarket)
	if !valid && ask.Sellers == 0 {
		return nil
	}
	key := res.seriesKey(historyKey(res))
	legacy := res.seriesKey(legacyHistoryKey(res))
	cutoff := now.Add(-time.Duration(historyDays(days)) * 24 * time.Hour).Unix()
	return historyDB(dir, true, func(b *bolt.Bucket) error {
		h := PriceHistory{}
		add := valid
		err := scanPoints(b, cutoff, func(o observation) {
			if o.Key == ask.Key && o.Time >= ask.Time {
				ask.Sellers = 0
			}
			if !valid || (o.Key != key && o.Key != legacy) || o.Time > now.Unix() {
				return
			}
			if o.Time > now.Add(-historyInterval).Unix() {
				add = false
				return
			}
			if h.Count == 0 {
				h.Min = o.Divine
				h.At, h.Previous = time.Unix(o.Time, 0).UTC(), o.Divine
			}
			h.Count++
			if len(h.Recent) < 6 {
				h.Recent = append(h.Recent, HistoryPoint{time.Unix(o.Time, 0).UTC(), o.Divine})
			}
			h.Min, h.Max = min(h.Min, o.Divine), max(h.Max, o.Divine)
		})
		if err != nil {
			return err
		}
		if h.Count > 0 {
			res.History = &h
		}
		if add {
			if err := putPoint(b, observation{Key: key, Time: now.Unix(), Divine: d, Search: res.searchHistory, Peer: peerKey(res), Confidence: res.Confidence, Support: res.Evidence().CloseSellers}); err != nil {
				return err
			}
		}
		if ask.Sellers > 0 && ask.Time >= cutoff {
			if err := putPoint(b, ask); err != nil {
				return err
			}
		}
		_, err = prunePoints(b, cutoff)
		return err
	})
}

// TrendPoint is an observation at the original check or fetch time.
// Seller counts belong to the observed sample, not the whole market.
type TrendPoint struct {
	Confidence Confidence
	Support    int
	query      string
	At         time.Time
	Divine     float64
	Sellers    int
}

type Trends struct {
	Estimates, Asks, Peers []TrendPoint // latest first
	Filtered               bool
	Query                  string
}

func (res *Result) Trends(dir string, now time.Time, days int) (Trends, error) {
	var trend Trends
	if res == nil || res.Item == nil || res.League == "" {
		return trend, nil
	}
	trend.Filtered = len(res.filterChoices) > 0
	item := res.seriesKey(historyKey(res))
	legacy := res.seriesKey(legacyHistoryKey(res))
	query := res.searchHistory
	group := peerKey(res)
	seen := map[string]bool{}
	since := now.Add(-time.Duration(historyDays(days)) * 24 * time.Hour).Unix()
	err := historyDB(dir, false, func(b *bolt.Bucket) error {
		// A saved copy can recover its last linked query without rerunning it.
		var asks []observation
		err := scanPoints(b, since, func(o observation) {
			if o.Time > now.Unix() {
				return
			}
			if o.Sellers != 0 {
				asks = append(asks, o)
				return
			}
			point := TrendPoint{At: time.Unix(o.Time, 0), Divine: o.Divine, Confidence: o.Confidence, Support: o.Support, query: o.Search}
			if o.Key != item && o.Key != legacy && group != "" && o.Peer == group && !seen[o.Key] {
				seen[o.Key] = true
				if o.Confidence == ConfidenceHigh || o.Confidence == ConfidenceMedium {
					trend.Peers = append(trend.Peers, point)
				}
			}
			if o.Key == item || o.Key == legacy {
				trend.Estimates = append(trend.Estimates, point)
				if query == "" {
					query = o.Search
				}
			}
		})
		trend.Query = query
		for _, o := range asks {
			if o.Key == query {
				trend.Asks = append(trend.Asks, TrendPoint{At: time.Unix(o.Time, 0), Divine: o.Divine, Sellers: o.Sellers})
			}
		}
		return err
	})
	return trend, err
}
