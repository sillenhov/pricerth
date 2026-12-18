package profit

import (
	"context"
	"errors"
	"fmt"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/trade"
	"slices"
	"strings"
	"time"
)

// A probe corresponds to one player-requested search. Its returned IDs
// are finite. A partial response must not be mistaken for an empty market.
type Probe struct {
	Criteria Criteria
	Band     int          // zero for the whole budget, 1..3 for thirds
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
	return fmt.Sprintf("%s · %d offers read · %s reported · %d unusable", c.Scope, c.Fetched, total, c.Rejected)
}

func (p Probe) query(f Filters) *trade.SearchRequest {
	f.Criteria = p.Criteria
	req := marketRequest(f, p.Example)
	if p.Band >= 1 && p.Band <= 3 && p.Example == nil {
		if g := req.Query.Filters[trade.GroupTrade]; g != nil {
			priceRange := g.Filters["price"]
			if priceRange.Max != nil {
				size := *priceRange.Max / 3
				if p.Band > 1 {
					priceRange.Min = trade.F(float64(p.Band-1) * size)
				}
				priceRange.Max = trade.F(float64(p.Band) * size)
				g.Filters["price"] = priceRange
			}
		}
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
	if p.Example != nil {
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
	switch {
	case errors.As(err, &limit):
		return fmt.Sprintf("Trade limit reached. Retry in %s.", limit.Wait.Round(time.Second))
	case errors.As(err, &api) && (api.Status == 401 || api.Status == 403):
		return "Trade access denied. Use the filtered trade link or import offers."
	case errors.Is(err, trade.ErrBadQuery):
		return "Trade rejected this search. Check its filters on the trade site."
	default:
		return "Trade search unavailable. Check your connection or use imported offers."
	}
}

type liveMarket struct {
	client *trade.Client
	deps   price.Deps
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
			if class == AllTypes {
				class = classOf(v.Item)
			}
			l, ok := price.MarketListing(v, class, m.deps, rates)
			if !ok || !slices.Contains(ids, v.ID) {
				c.Rejected++
				continue
			}
			offers = append(offers, Offer{Listing: l, Seen: time.Now(), Origin: "Trade", EvidenceOnly: p.Example != nil})
		}
	}
	return offers, c
}

func classOf(it trade.ItemDetails) string {
	for _, base := range htc.Bases() {
		if strings.EqualFold(it.BaseType, base.Name) || it.BaseType == "" && strings.EqualFold(it.TypeLine, base.Name) {
			return base.Class
		}
	}
	return "Other"
}

// Keep recent cohorts for the next deliberate comparison. Re-observing a
// candidate as evidence must not remove it from the purchase results.
func (l *Local) fetch(ctx context.Context, m liveMarket, f Filters) {
	offers, c := m.search(ctx, l.League, l.Rates, f, *l.Request)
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
