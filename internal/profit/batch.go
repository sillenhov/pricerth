package profit

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"pricerth/internal/trade"
)

// A foreground scan shares the ordinary trade limiter. Keep a finite
// first pass so the early offers are still fresh when evaluation starts.
// The server's live limits take precedence over both bounds.
const (
	maxPresetSearches = 26
	maxPresetBatches  = 38
	ingredientRecheck = 30 * time.Second
)

func (l *Local) fetchPresets(ctx context.Context, m liveMarket, band int) {
	ctx, cancel := context.WithTimeout(ctx, 165*time.Second)
	defer cancel()
	fetched := 0
	if l.Reading != nil {
		defer l.Reading(0, nil)
	}
	update := func(n int) {
		fetched += n
		if n > 0 && l.Reading != nil {
			l.Reading(fetched, cancel)
		}
	}

	l.Reads = make([]Coverage, len(l.Presets))
	starts := make([]*marketPage, len(l.Presets))
	ends := make([]*marketPage, len(l.Presets))
	var pages []*marketPage
	shared := map[string]*marketPage{}
	left := maxPresetBatches
	searches, retries := maxPresetSearches, 2
	stopped := ""
	limited := false
	// One delayed retry for an isolated gateway failure. Both attempts
	// spend the same request budget and go through the shared limiter.
	recoverGateway := func(err error) bool {
		var outage *trade.MaintenanceError
		if retries == 0 || ctx.Err() != nil || !errors.As(err, &outage) || !outage.TemporaryGateway || m.client.Limiter == nil {
			return false
		}
		retries--
		if m.progress != nil {
			m.progress(Coverage{Scope: "Trade gateway unavailable · retry in 8s"})
		}
		return m.client.Limiter.Sleep(ctx, 8*time.Second) == nil
	}
	read := func(page *marketPage) {
		if ctx.Err() != nil || left == 0 || len(page.ids) == 0 || page.coverage.Problem != "" || stopped != "" {
			return
		}
		left--
		before := page.coverage.Fetched
		err := m.read(ctx, l.Rates, page)
		if left > 0 && recoverGateway(err) {
			left--
			page.coverage.Problem = ""
			err = m.read(ctx, l.Rates, page)
		}
		if err != nil {
			stopped = page.coverage.Problem
		}
		update(page.coverage.Fetched - before)
	}
	open := func(probe Probe, filters Filters, label string) *marketPage {
		key := probe.URL(l.League, filters)
		if page := shared[key]; page != nil {
			if !probe.Finished && page.probe.Finished {
				page.probe.Finished = false
				for j := range page.offers {
					page.offers[j].EvidenceOnly = false
				}
			}
			return page
		}
		if stopped != "" || ctx.Err() != nil {
			return nil
		}
		if searches == 0 {
			limited = true
			return nil
		}
		if m.progress != nil {
			if lim := m.client.Limiter; lim != nil {
				if d := lim.Wait(trade.PolicySearch); d > time.Second && d <= lim.MaxWait {
					label += fmt.Sprintf(" · wait %s", d.Round(time.Second))
				}
			}
			m.progress(Coverage{Scope: label})
		}
		searches--
		page, err := m.open(ctx, l.League, l.Rates, filters, probe)
		if searches > 0 && recoverGateway(err) {
			searches--
			page, err = m.open(ctx, l.League, l.Rates, filters, probe)
		}
		page.coverage.Scope = label
		shared[key] = page
		pages = append(pages, page)
		update(page.coverage.Fetched)
		if err != nil {
			if !errors.Is(err, trade.ErrBadQuery) {
				stopped = page.coverage.Problem
			}
		} else {
			read(page)
		}
		return page
	}

	// Recipe evidence shares the ordinary request budget, cooldown and
	// cancellation. Stop checking a recipe as soon as one side is empty.
	var ingredients []*marketPage
	if len(l.recipePlan) > 0 {
		l.recipeIDs = map[recipeKey][]string{}
		for i, c := range l.recipePlan {
			p := open(Probe{Criteria: c, Finished: true, recipe: true}, Default(), "Check · "+c.Label())
			if p == nil || p.coverage.Problem != "" || ctx.Err() != nil {
				break
			}
			l.recipeIDs[keyOf(c)] = p.offerIDs()
			if len(p.offers) < minRecipeSellers {
				ingredients = nil
				break
			}
			// The last search prices the finished item.
			if i < len(l.recipePlan)-1 {
				ingredients = append(ingredients, p)
			}
		}
	}

	// Start each distinct search before expanding crowded ones. The same
	// listing can serve as evidence for every preset, regardless of its cap.
	compare := func(i int) {
		page := starts[i]
		if page == nil || page.coverage.Problem != "" || m.exchangeID(page.probe.Criteria) != "" {
			return
		}
		f := l.Presets[i].Filters
		if p, ok := comparisonProbe(page.offers, f, f.Criteria); ok {
			ends[i] = open(p, f, "Compare · "+l.Presets[i].Name)
		}
	}
	for i, st := range l.Presets {
		label := fmt.Sprintf("%d/%d · %s", i+1, len(starts), st.Name)
		starts[i] = open(Probe{Criteria: st.Filters.Criteria, Band: band}, st.Filters, label)
		// Pair explicit targets early, leaving room for all starting
		// searches even on installations with many custom presets.
		if len(st.Filters.Finish) > 0 && len(starts)-i <= searches {
			compare(i)
		}
	}
	for i := range starts {
		if ends[i] == nil {
			compare(i)
		}
	}
	// Reserve existing fetch capacity only after each preset has had
	// its turn. Cheap ingredients can disappear during a long scan.
	if !l.Automatic || len(l.recipeIDs) != len(l.recipePlan) {
		ingredients = nil
	}
	now := time.Now
	if lim := m.client.Limiter; lim != nil {
		now = lim.Now
	}
	due := func(p *marketPage) bool {
		return len(p.offers) > 0 && now().Sub(p.offers[0].Seen) >= ingredientRecheck
	}
	reserve := 0
	if len(ingredients) > 0 && due(ingredients[0]) {
		reserve = min(left, len(ingredients))
		left -= reserve
	}
	for stopped == "" && left > 0 && ctx.Err() == nil {
		prev := left
		for _, page := range pages {
			if !page.probe.recipe {
				read(page)
			}
		}
		if left == prev {
			break
		}
	}
	left += reserve
	for _, p := range ingredients {
		if stopped != "" || left == 0 || ctx.Err() != nil {
			break
		}
		if !due(p) {
			continue
		}
		if lim := m.client.Limiter; lim != nil && !lim.CanAcquireNow(trade.PolicyFetch) {
			break
		}
		left--
		if err := l.recheckIngredient(ctx, m, p); err != nil {
			stopped = probeError(err)
		}
	}
	var offers Snapshot
	total := Coverage{}
	for _, page := range pages {
		offers = append(offers, page.offers...)
		total.add(page.coverage)
	}
	completed := 0
	for i, st := range l.Presets {
		c := Coverage{Scope: st.Name}
		if start := starts[i]; start != nil {
			c.add(start.coverage)
			if start.coverage.Problem == "" {
				completed++
			}
		} else {
			c.Problem = "Recent offers only"
		}
		if end := ends[i]; end != nil && end != starts[i] {
			c.add(end.coverage)
		}
		l.Reads[i] = c
	}
	total.Scope = fmt.Sprintf("%d/%d presets live", completed, len(starts))
	if ctx.Err() == context.Canceled {
		total.Problem = "Stopped early. Showing the offers already read."
	} else if stopped != "" {
		total.Problem = stopped
	} else if ctx.Err() != nil {
		total.Problem = "Scan timed out. Showing the offers already read."
	} else if limited {
		total.Problem = "Some searches exceeded the scan limit. Open a preset to check it separately."
	}
	l.Coverage = total
	l.merge(offers)
}

func (p *marketPage) offerIDs() []string {
	ids := make([]string, len(p.offers))
	for i, o := range p.offers {
		ids[i] = o.Listing.ID
	}
	return ids
}

// Each ingredient has at most one batch. Refresh only those same offers.
// A failed request says nothing about availability. A successful response
// replaces the original asks, including when every listing has gone.
func (l *Local) recheckIngredient(ctx context.Context, m liveMarket, page *marketPage) error {
	key := keyOf(page.probe.Criteria)
	ids := l.recipeIDs[key]
	fresh := marketPage{id: page.id, ids: ids, probe: page.probe,
		coverage: Coverage{Scope: "Recheck · " + page.probe.Criteria.Label()}}
	if err := m.read(ctx, l.Rates, &fresh); err != nil {
		return err
	}
	page.offers = fresh.offers
	page.coverage.Rejected += fresh.coverage.Rejected
	l.recipeIDs[key] = fresh.offerIDs()
	if len(page.offers) < len(ids) {
		l.Market = slices.DeleteFunc(slices.Clone(l.Market), func(o Offer) bool {
			return slices.Contains(ids, o.Listing.ID)
		})
	}
	return nil
}
