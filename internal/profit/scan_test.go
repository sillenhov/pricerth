package profit

import (
	"context"
	"fmt"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

func benchmark(v float64) price.Benchmark {
	return price.Benchmark{Low: v, Fair: v, High: v, Near: 4, Supported: true, Confidence: price.ConfidenceMedium}
}
func TestProfitScoring(t *testing.T) {
	f := Default()
	steps := []Step{{Cost: .1, Known: true}, {Cost: .9, Known: true}}
	q := Score(5, steps, []Outcome{{1, nil, benchmark(10), nil}}, f)
	if q.Investment != 6 || q.MaxBuy != 7 || q.Net != 4 || q.ROI != 4./6 || q.BreakEven != 1 || q.Loss > 0 {
		t.Fatal(q)
	}
	f.MinProfit = 4
	if q := Score(5, steps, []Outcome{{1, nil, benchmark(10), nil}}, f); q.MaxBuy != 5 {
		t.Fatal(q)
	}
	f.Budget = 5
	if q := Score(5, steps, []Outcome{{1, nil, benchmark(10), nil}}, f); q.MaxBuy != 4 {
		t.Fatal(q)
	}
	for _, p := range []float64{.1, 1.1, math.Inf(1), -1, math.NaN()} {
		if Score(5, steps, []Outcome{{p, nil, benchmark(100), nil}}, f).Complete {
			t.Error("accepted incomplete distribution")
		}
	}
	if Score(5, []Step{{Known: false}}, []Outcome{{1, nil, benchmark(100), nil}}, f).Known {
		t.Error("unknown cost")
	}
	q = Score(5, steps, []Outcome{{.05, nil, benchmark(500), nil}, {.95, nil, benchmark(3), nil}}, f)
	c := Choice{Steps: steps, Quote: q, Before: benchmark(6), Offer: Offer{Listing: price.Listing{Divine: 5}}}
	classify(&c, Default())
	if c.Group == Recommended || q.Net <= 0 || q.Loss != .95 || q.WorstLoss != 3 {
		t.Fatal(c.Group, q)
	}
	q = Score(5, steps, []Outcome{{.7, nil, benchmark(100), nil}, {.3, nil, price.Benchmark{}, nil}}, f)
	c.Quote = q
	classify(&c, Default())
	if c.Group != Missing || q.Loss != .3 || q.Expected != 70 || q.WorstLoss != 6 {
		t.Fatal(c.Group, q)
	}
}
func market(t testing.TB, prepared float64) (Finder, Filters) {
	t.Helper()
	now := time.Now()
	f := Default()
	f.Class = "Body Armours"
	f.Sockets = false
	f.Runes = false
	var offers Snapshot
	for i := range 13 {
		it := &parser.Item{Class: f.Class, Rarity: parser.RarityRare, ItemLevel: 82, BaseType: "Assassin Garb", Name: fmt.Sprintf("Example %d", i), Advanced: true, Properties: map[string]float64{"Energy Shield": 400}, Mods: []parser.Mod{{Type: parser.ModExplicit, Header: 1, Affix: parser.AffixSuffix, Text: "+20 to Dexterity", Tier: 2}}}
		ask := 5.
		if i >= 7 {
			it.Quality = 20
			it.Properties["Energy Shield"] = 480
			ask = prepared
		}
		offers = append(offers, Offer{Listing: price.Listing{Divine: ask, Seller: it.Name, Indexed: now}, Item: it, Seen: now, EvidenceOnly: i > 0})
	}
	return Finder{League: "Example", Source: offers, Cost: func(context.Context, string) (float64, bool) { return .05, true }, Now: now}, f
}
func TestProfitQuality(t *testing.T) {
	for _, v := range []float64{5, 10} {
		p, f := market(t, v)
		r, e := p.Scan(context.Background(), f)
		if e != nil {
			t.Fatal(e)
		}
		if v == 5 {
			if len(r.Results) != 0 || r.Below != 1 {
				t.Fatal("no verified improvement", len(r.Results), r.Below)
			}
			continue
		}
		if len(r.Results) == 0 {
			t.Fatal("missing verified opportunity")
		}
		c := r.Results[0]
		if (v > 5) != (c.Group == Recommended) {
			t.Fatalf("prepared %.1f · %s %s %.2f", v, c.Group, c.Reason, c.Quote.Conservative)
		}
		if v > 5 && (c.Quote.Net != 4 || c.Before.Near != 6 || c.Projected.Quality != 20 || c.Offer.Item.Quality != 0) {
			t.Fatal(c.Quote)
		}
	}
}
func TestProfitSockets(t *testing.T) {
	for _, v := range []float64{5, 10} {
		p, f := market(t, v)
		for i, o := range p.Source.(Snapshot) {
			if i >= 7 {
				o.Item.Quality = 0
				o.Item.Properties["Energy Shield"] = 400
				o.Item.RuneSockets = 1
			}
		}
		f.Quality = false
		f.Sockets = true
		f.MaxCraft = .06
		r, e := p.Scan(context.Background(), f)
		if e != nil {
			t.Fatal(e)
		}
		if v == 5 {
			if len(r.Results) != 0 || r.Below != 1 {
				t.Fatal("no verified improvement", len(r.Results), r.Below)
			}
			continue
		}
		if len(r.Results) == 0 {
			t.Fatal("missing verified opportunity")
		}
		c := r.Results[0]
		if (v > 5) != (c.Group == Recommended) {
			t.Fatalf("%v %v", c.Group, c.Quote)
		}
	}
}
func TestProfitIndependentSellers(t *testing.T) {
	p, f := market(t, 50)
	a := p.Source.(Snapshot)
	a[7].Listing.Status = price.ListingOwn
	a[8].Listing.Seller = a[0].Listing.Seller
	a[9].Seen = p.Now.Add(-10 * time.Minute)
	a[10].Listing.Status = price.ListingBait
	a[11].Listing.Seller = a[12].Listing.Seller
	r, e := p.Scan(context.Background(), f)
	if e != nil || r.Stale != 1 || len(r.Results) == 0 || r.Results[0].Group == Recommended {
		t.Fatal(r.Stale, e)
	}
}
func TestProfitSlamCatalogue(t *testing.T) {
	txt, e := os.ReadFile("../htc/testdata/items/ring_skull_whorl.txt")
	if e != nil {
		t.Fatal(e)
	}
	text, _, _ := strings.Cut(string(txt), "{ Suffix Modifier")
	text = strings.Replace(text, "{ Prefix Modifier \"Collector's\" (Tier: 2) }\n14(12-15)% increased Rarity of Items found\n", "", 1)
	it, e := parser.Parse(text)
	if e != nil {
		t.Fatal(e)
	}
	eng, e := htc.New()
	if e != nil {
		t.Fatal(e)
	}
	p, e := craft.NewTargetPlanner(context.Background(), craft.Inputs{Engine: eng, Item: it, CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	if e != nil {
		t.Fatal(e)
	}
	cap := p.Capacity()
	if !cap.Verified || len(cap.Families) == 0 || cap.Suffixes != 3 {
		t.Fatal("missing eligible families", cap)
	}
	fast, err := craft.CheckSlams(t.Context(), craft.Inputs{Engine: eng, Item: it, CurrencyCost: func(context.Context, string) (float64, bool) { return 1, true }})
	full := p.Slams(t.Context())
	if err != nil || !reflect.DeepEqual(fast.Actions, full) || cap.Prefixes != fast.Capacity.Prefixes || cap.Suffixes != fast.Capacity.Suffixes {
		t.Fatalf("catalogue mismatch, %d quick vs %d full, %v", len(fast.Actions), len(full), err)
	}
	var directional, ordinary bool
	for _, a := range p.Slams(context.Background()) {
		mass := 0.
		for i, x := range a.Outcomes {
			mass += x.P
			if i == 0 {
				if _, e := p.Preview(a, i); e != nil {
					t.Fatal(e)
				}
			}
		}
		if math.Abs(mass-1) > 1e-8 {
			t.Fatal("incomplete", mass)
		}
		if a.Step.OmenName != "" {
			directional = true
			if len(a.Uses) != 2 || a.Uses[0].Name != a.Step.OmenName {
				t.Fatal(a.Uses)
			}
		} else {
			ordinary = true
		}
	}
	if !directional || !ordinary {
		t.Fatal("missing exalted variants", directional, ordinary)
	}
}
func BenchmarkFinder(b *testing.B) {
	p, f := market(b, 10)
	for b.Loop() {
		if _, e := p.Scan(context.Background(), f); e != nil {
			b.Fatal(e)
		}
	}
}

func TestShortlistPaging(t *testing.T) {
	p, f := market(t, 10)
	p.Engine = nil
	f.Others = []Criteria{{Class: "Body Armours", Base: "Assassin Garb"}, {Class: "Helmets"}}
	var data Snapshot
	for i := range 40 {
		o := p.Source.(Snapshot)[0]
		o.Listing.ID = fmt.Sprint(i)
		o.Listing.Seller = o.Listing.ID
		o.Listing.Divine = 1 + float64(i)
		it := *o.Item
		if i == 39 {
			it.Class, it.BaseType = "Helmets", "Ancestral Tiara"
		}
		o.Item = &it
		data = append(data, o, o)
	}
	p.Source = data
	s, err := p.Begin(t.Context(), f)
	if err != nil || len(s.queue) != 40 || s.queue[1].Search != 2 {
		t.Fatalf("queue %d %v", len(s.queue), err)
	}
	r, err := s.Next(t.Context())
	if err != nil || r.Checked != 32 || r.Skipped != 8 {
		t.Fatal(err, r.Checked, r.Skipped)
	}
	next, err := s.Next(t.Context())
	if err != nil || next.Checked != 40 || next.Skipped != 0 || r.Checked != 32 {
		t.Fatal(err, next.Checked, next.Skipped)
	}
}

func TestOccupiedAffixFilter(t *testing.T) {
	f := Default()
	f.ModCount = 2
	f.Class = "Helmets"
	it := &parser.Item{Class: f.Class, Rarity: parser.RarityMagic, Advanced: true}
	for _, m := range []parser.Mod{
		{Type: parser.ModExplicit, Header: 1, Affix: parser.AffixPrefix, Text: "+20 to Armour"},
		{Type: parser.ModExplicit, Header: 1, Affix: parser.AffixPrefix, Text: "+25 to maximum Life"},
		{Type: parser.ModExplicit, Header: 2, Affix: parser.AffixSuffix, Text: "+15 to Dexterity"},
	} {
		it.Mods = append(it.Mods, m)
		if f.Matches(price.CandidateSummary(it, price.Deps{})) != (m.Header == 2) {
			t.Fatal("hybrid counted twice or magic rejected")
		}
	}
	it.Rarity = parser.RarityRare
	f.ModCount = 4
	for n := 3; n <= 5; n++ {
		side := parser.AffixPrefix
		if n > 4 {
			side = parser.AffixSuffix
		}
		it.Mods = append(it.Mods, parser.Mod{Type: parser.ModExplicit, Header: n, Affix: side, Text: "Example"})
		if f.Matches(price.CandidateSummary(it, price.Deps{})) != (n == 4) {
			t.Fatal(n)
		}
	}
	f.ModCount = 0
	if !f.Matches(price.CandidateSummary(it, price.Deps{})) {
		t.Fatal("five-mod advanced match rejected")
	}
}

func TestReverseDiscoveryBeyondPage(t *testing.T) {
	p, f := market(t, 10)
	data := p.Source.(Snapshot)
	// A broad cheap pool has no room for any premium. The useful base
	// should be evaluated on the first pass, before all 40 cheap offers.
	for i := range 40 {
		o := data[0]
		it := *o.Item
		it.BaseType = "Cheap body"
		o.Item = &it
		o.Listing.ID = fmt.Sprintf("cheap%d", i)
		o.Listing.Seller = o.Listing.ID
		o.Listing.Divine = 1
		data = append(data, o)
	}
	p.Source = data
	f.MaxBuy = 5
	s, e := p.Begin(t.Context(), f)
	if e != nil || len(s.queue) != 41 || s.queue[0].Item.BaseType != "Assassin Garb" || s.queue[0].potential <= 0 {
		t.Fatal(e, len(s.queue))
	}
	r, e := s.Next(t.Context())
	if e != nil || r.Checked != 32 || len(r.Results) == 0 || r.Results[0].Group != Recommended {
		t.Fatal(e, r.Checked)
	}
	// The rank hint is never evidence. An expensive finished cohort with
	// a different local stat profile cannot qualify on price alone.
	for _, o := range data[7:13] {
		o.Item.Properties = map[string]float64{"Armour": 4000}
	}
	r, e = p.Scan(t.Context(), f)
	if e != nil {
		t.Fatal(e)
	}
	for _, c := range r.Results {
		if c.Group == Recommended {
			t.Fatal("coarse ranking priced a noncomparable finish")
		}
	}
}

func TestProfitCancelResume(t *testing.T) {
	p, f := market(t, 10)
	data := p.Source.(Snapshot)
	for i := range 7 {
		data[i].EvidenceOnly = false
	}
	s, e := p.Begin(t.Context(), f)
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var checkpoint Search
	_, e = s.Advance(ctx, func(v Search) {
		if v.Report.Checked == 2 {
			checkpoint = v
			cancel()
		}
	})
	if e != context.Canceled || !checkpoint.Report.Partial || checkpoint.Report.Checked != 2 || checkpoint.Report.Skipped != 5 || s.Report.Checked != 0 {
		t.Fatal(e, checkpoint.Report.Checked)
	}
	keep := checkpoint.Report
	final, e := checkpoint.Next(t.Context())
	if e != nil || final.Partial || final.Checked != 7 || final.Skipped != 0 || len(final.Results) != 7 || len(keep.Results) != 2 || !keep.Expires.Equal(final.Expires) {
		t.Fatal(e, final.Checked, len(final.Results))
	}
}

func TestProfitEntireQueue(t *testing.T) {
	for _, n := range []int{0, 1, 32, 33, 65, 100, 1000} {
		p, f := market(t, 10)
		f.Class = AllTypes
		f.Others = []Criteria{{Class: "Helmets"}}
		var data Snapshot
		for i := range n {
			o := p.Source.(Snapshot)[0]
			o.Listing.ID = fmt.Sprint(i)
			it := *o.Item
			it.BaseType = "Base " + o.Listing.ID
			o.Item = &it
			data = append(data, o, o)
		}
		p.Source = data
		r, e := p.Scan(t.Context(), f)
		if e != nil || r.Partial || r.Checked != n || len(r.Results) != n || r.Skipped != 0 {
			t.Fatal(n, e, r.Checked, len(r.Results))
		}
	}
	p, f := replayMarket(t)
	s, e := p.Begin(t.Context(), f)
	if e != nil {
		t.Fatal(e)
	}
	// Put every qualifying candidate after the old first page.
	slices.Reverse(s.queue)
	r, e := s.Advance(t.Context(), nil)
	if e != nil || r.Checked != 44 || r.Skipped != 0 || len(r.Results) < 3 || r.Results[0].Group != Recommended {
		t.Fatal(r.Checked, e)
	}
}
func TestProfitStartingFiltersAndOrder(t *testing.T) {
	p, f := market(t, 10)
	it := price.CandidateSummary(p.Source.(Snapshot)[0].Item, price.Deps{})
	f.Unaugmented = true
	f.NoQuality = true
	if !f.Matches(it) {
		t.Fatal("unsocketed")
	}
	it.Sockets = 1
	it.SocketContentsKnown = false
	if f.Matches(it) {
		t.Fatal("unknown contents")
	}
	it.SocketContentsKnown = true
	if !f.Matches(it) {
		t.Fatal("empty sockets")
	}
	f.Unsocketed = true
	if f.Matches(it) {
		t.Fatal("slot present")
	}
	f.Unsocketed = false
	it.OccupiedSockets = 1
	if f.Matches(it) {
		t.Fatal("occupied")
	}
	it.OccupiedSockets = 0
	it.Quality = 1
	if f.Matches(it) {
		t.Fatal("quality")
	}
	a, b := Quote{Conservative: 5, Target: 1}, Quote{Conservative: 10, Target: .85}
	list := []Choice{{Quote: a}, {Quote: b}}
	Sort(list, "Profit")
	if list[0].Quote != b || !better(b, a) {
		t.Fatal("ranking")
	}
	f = Default()
	f.Sockets, f.Runes = false, false
	f.Budget = 5.9
	r, e := p.Scan(t.Context(), f)
	if e != nil || r.Checked != 1 || len(r.Results) != 0 {
		t.Fatal("spent past budget", r.Checked, e)
	}
}
