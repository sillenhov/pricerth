package profit

import (
	"context"
	"errors"
	"fmt"
	"pricerth/internal/craft"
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
	recipe   bool         // sample a modifiable unique, using the same constraints as the trade link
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
	// A numeric price filter restricts the seller's currency. For narrow
	// base-specific preparations keep all currencies in one price-ordered
	// query. Apply the player's converted cap to each purchase locally.
	if p.Finished || p.Band == 0 && f.Base != "" && !f.Slams && len(f.Finish) > 0 {
		f.Budget = 0
		f.MaxBuy = 0
	}
	req := marketRequest(f, p.Example)
	if p.Finished && !p.AsIs {
		for _, k := range []string{"corrupted", "mirrored"} {
			req.Query.SetFilter(trade.GroupMisc, k, trade.BoolFilter(false))
		}
	}
	if p.recipe {
		req.Query.SetFilter(trade.GroupMisc, "sanctified", trade.BoolFilter(false))
	}
	if p.Finished && !p.AsIs && f.Quality && (!f.Slams || f.Finish["Quality"] == 20) && trade.ClassMaxSockets(f.Class) > 0 {
		req.Query.SetFilter(trade.GroupType, "quality", trade.RangeFilter(trade.F(20), trade.F(20)))
	}
	if _, _, ok := p.band(f); ok {
		cap := f.tradeLimit()
		pr := trade.Filter{Option: string(cap.Unit), Max: trade.F(float64(p.Band) * cap.Value / 3)}
		if p.Band > 1 {
			pr.Min = trade.F(float64(p.Band-1) * cap.Value / 3)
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
		if maintenance.TemporaryGateway {
			return fmt.Sprintf("Trade gateway returned HTTP %d. Showing available offers.", maintenance.Status)
		}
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

type marketPage struct {
	probe    Probe
	id       string
	ids      []string
	coverage Coverage
	offers   Snapshot
}

func (m liveMarket) open(ctx context.Context, league string, rates price.Rates, f Filters, p Probe) (*marketPage, error) {
	page := &marketPage{probe: p, coverage: Coverage{Scope: p.label()}}
	if id := m.exchangeID(p.Criteria); id != "" {
		page.offers, page.coverage = m.exchange(ctx, league, rates, f, p, id)
		if page.coverage.Problem != "" {
			return page, errors.New(page.coverage.Problem)
		}
		return page, nil
	}
	// Do not consume a search if its results cannot be fetched during this scan.
	if lim := m.client.Limiter; lim != nil {
		if wait := lim.Wait(trade.PolicyFetch); wait > lim.MaxWait {
			err := &trade.RateLimitError{Policy: trade.PolicyFetch, Wait: wait}
			page.coverage.Problem = probeError(err)
			return page, err
		}
	}
	r, err := m.client.Search(ctx, league, p.query(f))
	if err != nil {
		page.coverage.Problem = probeError(err)
		return page, err
	}
	page.id, page.ids = r.ID, r.Result
	c := &page.coverage
	c.Total, c.Returned, c.Inexact = r.Total, len(r.Result), r.Inexact
	if page.id == "" && len(page.ids) > 0 {
		c.Problem = "Incomplete trade response."
		return page, errors.New(c.Problem)
	}
	return page, nil
}

func (m liveMarket) read(ctx context.Context, rates price.Rates, page *marketPage) error {
	c := &page.coverage
	if m.progress != nil {
		m.progress(*c)
	}
	ids := page.ids[:min(trade.FetchBatch, len(page.ids))]
	fetched, _, err := m.client.Fetch(ctx, page.id, ids)
	if err != nil {
		c.Problem = probeError(err)
		return err
	}
	page.ids = page.ids[len(ids):]
	c.Fetched += len(fetched)
	c.Rejected += len(ids) - len(fetched)
	for _, v := range fetched {
		class := page.probe.Criteria.Class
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
		page.offers = append(page.offers, Offer{Listing: l, Seen: time.Now(), Origin: "Trade", EvidenceOnly: page.probe.Example != nil || page.probe.Finished})
	}
	return nil
}

func (m liveMarket) search(ctx context.Context, league string, rates price.Rates, f Filters, p Probe) (Snapshot, Coverage) {
	page, err := m.open(ctx, league, rates, f, p)
	for err == nil && len(page.ids) > 0 {
		err = m.read(ctx, rates, page)
	}
	return page.offers, page.coverage
}

func (c *Coverage) add(b Coverage) {
	c.Inexact = c.Inexact || b.Inexact
	c.Total += b.Total
	c.Fetched += b.Fetched
	c.Returned += b.Returned
	c.Rejected += b.Rejected
	if c.Problem == "" {
		c.Problem = b.Problem
	}
}

// Keep recent cohorts for the next deliberate comparison. Re-observing a
// candidate as evidence must not remove it from the purchase results.
func (l *Local) fetch(ctx context.Context, m liveMarket, f Filters) {
	offers, c := m.search(ctx, l.League, l.Rates, f, *l.Request)
	if p := l.Request; p.Compare && m.exchangeID(p.Criteria) == "" && c.Problem == "" && ctx.Err() == nil {
		if follow, ok := comparisonProbe(offers, f, p.Criteria); ok {
			other, b := m.search(ctx, l.League, l.Rates, f, follow)
			c.Scope += " + " + b.Scope
			c.add(b)
			if b.Problem != "" {
				c.Problem = "Comparison unavailable. " + b.Problem
			}
			offers = append(offers, other...)
		}
	}
	l.Coverage = c
	l.merge(offers)
}
func (l *Local) merge(offers Snapshot) {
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
	first := map[string]*price.ItemSummary{}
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
		o.resolveItem()
		if o.Item == nil || !a.Known || !(f.Quality && a.QualityRoom > 0 || f.Sockets && a.SocketRoom > 0 || f.Runes && a.EmptySockets > 0 || f.Slams && (a.Prefixes+a.Suffixes > 0 || l.Item.Rarity == "Magic")) {
			if len(f.Sequence) == 0 && !l.Item.Uncertain && (gamedata.ClassCategory(l.Item.Class) != "" || l.Item.BaseType != "") {
				resales[k]++
				if resales[k] > bestResale {
					resale = l.Item
					bestResale = resales[k]
				}
			}
			continue
		}
		if !f.Slams {
			k += fmt.Sprintf("/%d/%d", a.Prefixes, a.Suffixes)
		}
		if first[k] == nil {
			first[k] = l.Item
		}
		grouped[k]++
		if pick == nil || grouped[k] > best {
			pick = first[k]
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
	if !f.Slams && len(f.Finish) == 0 && len(f.Sequence) == 0 {
		// On unprepared equipment search around an attainable finish,
		// instead of filling the result window with weaker stock.
		if end := typicalFinish(pick, f); end != nil {
			props = price.Totals(end, true)
			other.Totals["Sockets"] = float64(end.Sockets)
		}
	}
	if f.Slams && pick.Rarity == "Rare" && active.ModCount > 0 && pick.OpenPrefixes+pick.OpenSuffixes > 0 {
		other.ModCount = price.Capacity(pick).Used + 1
	}
	// Every allowed step preserves the existing resists and other
	// positive totals. Open affixes may be consumed by the recipe.
	for k, v := range active.Totals {
		switch k {
		case "Quality", "Sockets", "Empty sockets", "Open prefixes", "Open suffixes":
		default:
			other.Totals[k] = v
		}
	}
	if !f.Slams {
		other.Prefixes, other.Suffixes = pick.OpenPrefixes, pick.OpenSuffixes
		other.ModCount = price.Capacity(pick).Used
	}
	for _, key := range []string{"Energy Shield", "Armour", "Evasion Rating", price.PropPhysicalDPS, price.PropTotalDPS} {
		if v := props[key]; v > 0 {
			factor := .9
			if !f.Slams && len(f.Finish) == 0 && len(f.Sequence) == 0 {
				factor = .97
			}
			other.Totals[key] = max(other.Totals[key], factor*v)
		}
	}
	for k, v := range f.Finish {
		if !f.Slams && k == price.PropPhysicalDPS {
			// A slightly weaker weapon can undercut the target. Fetch it
			// for comparison while retaining the full finish requirement.
			v *= weaponFloor
		}
		other.Totals[k] = max(v, other.Totals[k])
	}
	return Probe{Criteria: other, Finished: true}, true
}

// This only selects the search window. The evaluator prices every
// reachable grade and checks materials and the budget independently.
func typicalFinish(s *price.ItemSummary, f Filters) *price.ItemSummary {
	o := Offer{Listing: price.Listing{Item: s}}
	o.resolveItem()
	if o.Item == nil {
		return nil
	}
	it, c := o.Item, price.Capacity(s)
	for {
		next := it
		for _, p := range craft.Preparations(it, c) {
			switch {
			case f.Quality && p.Material == c.QualityMaterial:
				c.QualityRoom = 0
			case f.Sockets && p.Material == "Artificer's Orb":
				c.SocketRoom--
				c.EmptyKnown = true
				c.EmptySockets++
			case f.Runes && p.Material == "Greater Iron Rune":
				c.EmptySockets--
			default:
				continue
			}
			next = p.Item
			break
		}
		if it == next {
			break
		}
		it = next
	}
	if it == o.Item {
		return nil
	}
	return price.CandidateSummary(it, price.Deps{})
}
