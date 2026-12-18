package profit

import (
	"context"
	"errors"
	"fmt"
	"pricerth/internal/gamedata"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/trade"
	"slices"
	"time"
)

// A probe corresponds to one player-requested search. Its returned IDs
// are finite. A partial response must not be mistaken for an empty market.
type Probe struct {
	Criteria Criteria
	Band     int  // zero for the whole budget, 1..3 for thirds
	Compare  bool // include one focused resale comparison for the active strategy
	AsIs     bool
	Finished bool         // fetch finished comparables without purchase limits
	Example  *parser.Item // evidence only, without purchase constraints
}

type Coverage struct {
	Total, Returned, Fetched, Rejected int
	Inexact                            bool
	Problem, Scope                     string
}

func (c Coverage) Incomplete() bool {
	return c.Inexact || c.Problem != "" || c.Returned < c.Total || c.Fetched < c.Returned || c.Rejected > 0
}
func (c Coverage) Summary() string {
	if c.Scope == "" {
		return ""
	}
	total := fmt.Sprint(c.Total)
	if c.Inexact {
		total += "+"
	}
	if c.Problem != "" && c.Returned == 0 {
		return "Live search · " + c.Scope
	}
	out := fmt.Sprintf("%s · %d read of %s reported", c.Scope, c.Fetched, total)
	if c.Rejected > 0 {
		out += fmt.Sprintf(" · %d unusable", c.Rejected)
	}
	return out
}

func (p Probe) band(f Filters) (float64, float64, bool) {
	n := f.purchaseCap()
	if p.Example != nil || p.Finished || p.Band < 1 || p.Band > 3 || n <= 0 {
		return 0, 0, false
	}
	return float64(p.Band-1) * n / 3, float64(p.Band) * n / 3, true
}

func (p Probe) query(f Filters) *trade.SearchRequest {
	f.Criteria = p.Criteria
	if p.Finished {
		f.Budget = 0
		f.MaxBuy = 0
	}
	req := marketRequest(f, p.Example)
	if p.Finished && !p.AsIs && f.Quality && trade.ClassMaxSockets(f.Class) > 0 {
		req.Query.SetFilter(trade.GroupType, "quality", trade.RangeFilter(trade.F(20), trade.F(20)))
	}
	if low, high, ok := p.band(f); ok {
		pr := trade.Filter{Option: "divine", Max: trade.F(high)}
		if low > 0 {
			pr.Min = trade.F(low)
		}
		req.Query.SetFilter(trade.GroupTrade, "price", pr)
	}
	return req
}

func (p Probe) URL(league string, f Filters) string {
	if league == "" {
		return ""
	}
	return trade.SearchURLForQuery(league, p.query(f))
}

func (p Probe) label() string {
	name := p.Criteria.Label()
	if p.Example != nil || p.Finished {
		return "Comparables · " + name
	}
	if p.Band >= 1 && p.Band <= 3 {
		name += " · " + []string{"low", "middle", "upper"}[p.Band-1] + " band"
	}
	return name
}

func probeError(err error) string {
	var limit *trade.RateLimitError
	var api *trade.APIError
	var maintenance *trade.MaintenanceError
	switch {
	case errors.As(err, &limit):
		return fmt.Sprintf("Trade limit reached. Retry in %s.", limit.Wait.Round(time.Second))
	case errors.As(err, &api) && (api.Status == 401 || api.Status == 403):
		return "Trade access denied. Use the filtered trade link or import offers."
	case errors.Is(err, trade.ErrBadQuery):
		return "Trade rejected this search. Check its filters on the trade site."
	case errors.As(err, &maintenance):
		return "Trade is under maintenance. Try again later."
	case errors.As(err, &api):
		return fmt.Sprintf("Trade returned HTTP %d. Use the filtered trade link.", api.Status)
	case errors.Is(err, context.DeadlineExceeded):
		return "Trade timed out. Use the filtered trade link."
	default:
		return "Trade search unavailable. Check your connection or use imported offers."
	}
}

type liveMarket struct {
	client   *trade.Client
	progress func(Coverage)
	deps     price.Deps
}

func (m liveMarket) search(ctx context.Context, league string, rates price.Rates, f Filters, p Probe) (Snapshot, Coverage) {
	c := Coverage{Scope: p.label()}
	var offers Snapshot
	r, err := m.client.Search(ctx, league, p.query(f))
	if err != nil {
		c.Problem = probeError(err)
		return nil, c
	}
	c.Total, c.Returned, c.Inexact = r.Total, len(r.Result), r.Inexact
	if r.ID == "" && len(r.Result) > 0 {
		c.Problem = "Incomplete trade response."
		return nil, c
	}
	for start := 0; start < len(r.Result); start += trade.FetchBatch {
		if m.progress != nil {
			m.progress(c)
		}
		ids := r.Result[start:min(start+trade.FetchBatch, len(r.Result))]
		fetched, _, err := m.client.Fetch(ctx, r.ID, ids)
		if err != nil {
			c.Problem = probeError(err)
			break
		}
		c.Fetched += len(fetched)
		c.Rejected += len(ids) - len(fetched)
		for _, v := range fetched {
			class := p.Criteria.Class
			if class == AllTypes || isParent(class) {
				if c := classOf(v.Item); c != "Other" || class == AllTypes {
					class = c
				}
			}
			l, ok := price.MarketListing(v, class, m.deps, rates)
			if !ok || !slices.Contains(ids, v.ID) {
				c.Rejected++
				continue
			}
			offers = append(offers, Offer{Listing: l, Seen: time.Now(), Origin: "Trade", EvidenceOnly: p.Example != nil || p.Finished})
		}
	}
	return offers, c
}

// Keep recent cohorts for the next deliberate comparison. Re-observing a
// candidate as evidence must not remove it from the purchase results.
func (l *Local) fetch(ctx context.Context, m liveMarket, f Filters) {
	var offers Snapshot
	var c Coverage
	id := m.exchangeID(l.Request.Criteria)
	if id != "" {
		offers, c = m.exchange(ctx, l.League, l.Rates, f, *l.Request, id)
	} else {
		offers, c = m.search(ctx, l.League, l.Rates, f, *l.Request)
	}
	if p := l.Request; id == "" && p.Compare && c.Problem == "" && ctx.Err() == nil {
		if follow, ok := comparisonProbe(offers, f, p.Criteria); ok {
			other, b := m.search(ctx, l.League, l.Rates, f, follow)
			c.Scope += " + " + b.Scope
			c.Inexact = c.Inexact || b.Inexact
			c.Total += b.Total
			c.Fetched += b.Fetched
			c.Returned += b.Returned
			c.Rejected += b.Rejected
			if b.Problem != "" {
				c.Problem = "Comparison unavailable. " + b.Problem
			}
			offers = append(offers, other...)
		}
	}
	l.Coverage = c
	now := time.Now()
	byID := map[string]int{}
	var fresh Snapshot
	for _, o := range append(l.Market, offers...) {
		if now.Sub(o.Seen) >= price.ResultTTL {
			continue
		}
		id := o.Listing.ID
		if n, ok := byID[id]; ok {
			o.EvidenceOnly = o.EvidenceOnly && fresh[n].EvidenceOnly
			fresh[n] = o
		} else {
			byID[id] = len(fresh)
			fresh = append(fresh, o)
		}
	}
	l.Market = fresh
}

// A single, shared finish cohort maximizes overlap without a request per
// candidate. Never quote a finished stage without verifying its exact
// preparation, actual stats and independent sellers afterwards.
func comparisonProbe(offers Snapshot, f Filters, active Criteria) (Probe, bool) {
	grouped := map[string]int{}
	best, bestResale := 0, 0
	var pick, resale *price.ItemSummary
	resales := map[string]int{}
	for _, o := range offers {
		l := o.Listing
		if !active.Matches(l.Item) || o.EvidenceOnly || !l.Indexed.IsZero() && (time.Since(l.Indexed) > 24*time.Hour || time.Until(l.Indexed) > time.Minute) ||
			f.MaxBuy > 0 && lotPrice(l) > f.MaxBuy || f.Budget > 0 && lotPrice(l) > f.Budget {
			continue
		}
		a := price.Capacity(l.Item)
		k := poolKey(l.Item) + l.Item.Rarity
		if l.Item.Rarity == "Unique" {
			k += l.Item.Name
		}
		if l.Item.CraftCopy() == nil || !a.Known || !(f.Quality && a.QualityRoom > 0 || f.Sockets && a.SocketRoom > 0 || f.Runes && a.EmptySockets > 0 || f.Slams && (a.Prefixes+a.Suffixes > 0 || l.Item.Rarity == "Magic")) {
			if len(f.Sequence) == 0 && !l.Item.Uncertain && (gamedata.ClassCategory(l.Item.Class) != "" || l.Item.BaseType != "") {
				resales[k]++
				if resales[k] > bestResale {
					resale = l.Item
					bestResale = resales[k]
				}
			}
			continue
		}
		grouped[k]++
		if pick == nil || grouped[k] > best {
			pick = l.Item
			best = grouped[k]
		}
	}
	if pick == nil {
		if resale == nil {
			return Probe{}, false
		}
		c := ResaleCriteria(resale)
		return Probe{Criteria: c, Finished: true, AsIs: true}, true
	}
	other := Criteria{Class: pick.Class, Base: pick.BaseType, Rarity: pick.Rarity, Totals: price.ItemTotals{}}
	if f.Slams && pick.Rarity == "Magic" {
		other.Rarity = "Rare"
	}
	props := price.Totals(pick, true)
	if !f.Slams {
		other.Prefixes, other.Suffixes = pick.OpenPrefixes, pick.OpenSuffixes
		other.ModCount = price.Capacity(pick).Used
	}
	for _, key := range []string{"Energy Shield", "Armour", "Evasion Rating", price.PropPhysicalDPS, price.PropTotalDPS} {
		if v := props[key]; v > 0 {
			other.Totals[key] = .9 * v
		}
	}
	for k, v := range f.Finish {
		other.Totals[k] = max(v, other.Totals[k])
	}
	return Probe{Criteria: other, Finished: true}, true
}
