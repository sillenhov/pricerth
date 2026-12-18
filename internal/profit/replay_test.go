package profit

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"testing"
	"time"

	"pricerth/internal/price"
)

// This closed market has no random rolls. Both policies evaluate exactly
// the same paid quality step, so the first-page comparison isolates order.
func replayMarket(t testing.TB) (Finder, Filters) {
	t.Helper()
	now := time.Date(2026, 12, 17, 14, 0, 0, 0, time.UTC)
	var offers Snapshot
	p, f := market(t, 10)
	p.Now = now
	for i, v := range []float64{12, 9, 8, 7} {
		x, _ := market(t, v)
		for j, o := range x.Source.(Snapshot) {
			o.Item.BaseType = fmt.Sprintf("Base %d", i)
			o.Listing.ID = fmt.Sprintf("offer-%d-%d", i, j)
			o.Seen, o.Listing.Indexed = now.Add(-time.Minute), now.Add(-time.Hour)
			offers = append(offers, o)
		}
	}
	for i := range 40 {
		cheap := offers[0]
		it := *cheap.Item
		it.BaseType = "Low value"
		cheap.Item = &it
		cheap.Listing.ID = fmt.Sprintf("cheap-%d", i)
		cheap.Listing.Seller = cheap.Listing.ID
		cheap.Listing.Divine = 1
		offers = append(offers, cheap)
	}
	// Later withdrawals and old asks must not leak into the earlier ranking.
	withdrawn := offers[0]
	withdrawn.Seen = now.Add(time.Minute)
	withdrawn.Listing.Status = price.ListingUnpriced
	old := offers[8]
	old.Seen = now.Add(-price.ResultTTL)
	old.Listing.ID = "old"
	old.Listing.Divine = .01
	p.Source = append(offers, withdrawn, old)
	return p, f
}

func TestProfitReplay(t *testing.T) {
	p, f := replayMarket(t)
	run := func(cheapest bool) []Choice {
		s, err := p.Begin(t.Context(), f)
		if err != nil || len(s.queue) != 44 || s.Report.Stale != 2 {
			t.Fatal(err, len(s.queue), s.Report.Stale)
		}
		if cheapest {
			slices.SortStableFunc(s.queue, func(a, b Offer) int { return cmp.Compare(a.Listing.Divine, b.Listing.Divine) })
		}
		r, e := s.Next(t.Context())
		if e != nil || r.Checked != 32 || r.Skipped != 12 {
			t.Fatal(e, r.Checked, r.Skipped)
		}
		var hits []Choice
		for _, c := range r.Results {
			if c.Group == Recommended {
				hits = append(hits, c)
			}
		}
		return hits
	}
	base, active := run(true), run(false)
	if len(base) != 0 || len(active) != 3 {
		t.Fatalf("expected 0 and 3 strong offers, got %d and %d", len(base), len(active))
	}
	slices.Reverse(p.Source.(Snapshot))
	rerun := run(false)
	if len(rerun) != len(active) {
		t.Fatal("unstable count")
	}
	for i, c := range active {
		if c.Offer.Listing.ID != rerun[i].Offer.Listing.ID || c.Quote.Net != []float64{6, 3, 2}[i] {
			t.Fatalf("unstable rank %d", i)
		}
		if c.Quote.Coverage != 1 || c.Quote.Target != 1 {
			t.Fatal("incomplete evidence")
		}
		atLimit := Score(c.Quote.MaxBuy, c.Steps, c.Outcomes, f)
		if atLimit.ROI+1e-8 < f.MinROI || atLimit.Conservative+1e-8 < f.MinProfit || atLimit.Loss > .5 {
			t.Fatal("unsafe bid ceiling", atLimit)
		}
	}
	for _, v := range []struct {
		discount     float64
		losses, pass int
	}{{0, 0, 3}, {.25, 0, 1}, {.4, 2, 0}} {
		losses, pass := 0, 0
		for _, c := range active {
			recovery := (1 - v.discount) * c.Quote.Expected
			invested := c.Quote.Investment
			if recovery < invested {
				losses++
			}
			if recovery >= max(invested+f.MinProfit, invested*(1+f.MinROI)) {
				pass++
			}
		}
		t.Logf("resale cut %.0f%% · both targets %d/3 · losses %d/3", v.discount*100, pass, losses)
		if losses != v.losses || pass != v.pass {
			t.Fatal(losses, pass)
		}
	}
	// The withdrawn listing is now excluded, without making a sale claim.
	p.Now = p.Now.Add(time.Minute)
	s, e := p.Begin(t.Context(), f)
	if e != nil || len(s.queue) != 43 {
		t.Fatal(e, len(s.queue))
	}
}

func BenchmarkFinderPage(b *testing.B) {
	p, f := replayMarket(b)
	var first time.Duration
	for b.Loop() {
		start := time.Now()
		s, e := p.Begin(b.Context(), f)
		if e != nil {
			b.Fatal(e)
		}
		r, e := s.Advance(b.Context(), func(part Search) {
			if part.Report.Checked == 1 {
				if len(part.Report.Results) == 0 || part.Report.Results[0].Group != Recommended {
					b.Fatal("first result missing")
				}
				first += time.Since(start)
			}
		})
		if e != nil || r.Checked != 32 {
			b.Fatal(e)
		}
	}
	b.ReportMetric(float64(first.Microseconds())/float64(b.N), "µs/first")
}

func BenchmarkFinderCancel(b *testing.B) {
	p, f := replayMarket(b)
	var latency time.Duration
	for b.Loop() {
		s, e := p.Begin(b.Context(), f)
		if e != nil {
			b.Fatal(e)
		}
		ctx, cancel := context.WithCancel(b.Context())
		var start time.Time
		r, e := s.Advance(ctx, func(part Search) { start = time.Now(); cancel() })
		cancel()
		latency += time.Since(start)
		if e != context.Canceled || r.Checked != 1 {
			b.Fatal(e, r.Checked)
		}
	}
	b.ReportMetric(float64(latency.Nanoseconds())/float64(b.N), "ns/stop")
}
