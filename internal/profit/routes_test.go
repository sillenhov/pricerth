package profit

import (
	"context"
	"fmt"
	"math"
	"os"
	"pricerth/internal/stats"
	"strings"
	"testing"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

func pay(v float64) []Step { return []Step{{Name: "craft", Known: true, Cost: v}} }

func TestProfitBranchEconomics(t *testing.T) {
	f := Default()
	hit := &Route{Steps: pay(.25), Outcomes: []Outcome{{Probability: 1, Market: benchmark(10)}}}
	dist := []Outcome{{Probability: .4, Next: hit}, {Probability: .6, Market: benchmark(4)}}
	q := Score(4, pay(.5), dist, f)
	if !q.Complete || math.Abs(q.Net-1.8) > 1e-8 || math.Abs(q.Cost-.6) > 1e-8 || q.MaxCost != .75 || q.Target != .4 || q.Loss != .6 || q.WorstLoss != .5 || q.MaxBuy > 3.5 {
		t.Fatal(q)
	}
	c := Choice{Offer: Offer{Listing: price.Listing{Divine: 4}}, Steps: pay(.5), Quote: q, Before: benchmark(4)}
	classify(&c, f)
	if c.Group != Risk {
		t.Fatal(c.Group)
	}
	hit.Outcomes[0].Probability = .99
	if Score(4, pay(.5), dist, f).Complete {
		t.Fatal("incomplete branch")
	}
	hit.Outcomes[0].Probability = 1
	hit.Steps[0].Known = false
	if Score(4, pay(.5), dist, f).Known {
		t.Fatal("accepted unpriced continuation")
	}
}

func TestProfitConditionalStop(t *testing.T) {
	f := Default()
	p := newPlan(t.Context(), Finder{}, f, Offer{Listing: price.Listing{Divine: 4}}, nil, nil)
	end := &position{ask: benchmark(11)}
	finish := move{pay(1), []draw{{1, end}}}
	good := &position{ask: benchmark(13), moves: []move{finish}}
	weak := &position{ask: benchmark(4), moves: []move{finish}}
	m := move{pay(.5), []draw{{.6, good}, {.4, weak}}}
	path, ok := p.eval(&position{}, m, 0)
	if !ok || path.route.Outcomes[0].Next != nil || path.route.Outcomes[1].Next == nil || math.Abs(path.quote.Cost-.9) > 1e-8 || path.quote.MaxCost != 1.5 || path.quote.Target != 1 {
		t.Fatal(path)
	}
	p.filters.Budget = 5
	clear(p.solved)
	path, ok = p.eval(&position{}, m, 0)
	if !ok || path.route.Outcomes[1].Next != nil || path.quote.MaxCost != .5 {
		t.Fatal("hard cap applied to average", path)
	}
}

func TestProfitMagicAdditions(t *testing.T) {
	buf, e := os.ReadFile("../craft/testdata/items/magic_tiara.txt")
	if e != nil {
		t.Fatal(e)
	}
	it, e := parser.Parse(string(buf))
	if e != nil {
		t.Fatal(e)
	}
	eng, e := htc.New()
	if e != nil {
		t.Fatal(e)
	}
	inputs := craft.Inputs{Engine: eng, Item: it, CurrencyCost: func(context.Context, string) (float64, bool) { return .1, true }}
	var rare *parser.Item
	plan, e := craft.CheckSlams(t.Context(), inputs)
	if e != nil {
		t.Fatal(e)
	}
	var regal, essence bool
	for _, a := range plan.Actions {
		if a.Evidence != "Verified" || !a.Known || len(a.Uses) == 0 {
			t.Fatal(a.Name)
		}
		switch a.Step.Currency {
		case "regal":
			regal = true
		case "essence":
			essence = true
		default:
			t.Fatal(a.Step)
		}
		if a.Step.Currency == "essence" && strings.Contains(a.Step.Name, "Body") {
			item, err := plan.Preview(a, 0)
			if err != nil {
				t.Fatal(err)
			}
			rare = item
		}
	}
	t.Log("verified options", len(plan.Actions), "regal", regal, "essence", essence)
	if !regal || !essence || rare == nil || rare.Rarity != parser.RarityRare || it.Rarity != parser.RarityMagic {
		t.Fatal("missing paid magic upgrade")
	}
	inputs.Item = rare
	full, e := craft.CheckSlams(t.Context(), inputs)
	if e != nil || !full.Capacity.Verified || len(full.Actions) == 0 || full.Capacity.Prefixes+full.Capacity.Suffixes != 3 {
		t.Fatal("upgraded rare", e, len(full.Actions), full.Capacity.Prefixes, full.Capacity.Suffixes)
	}
}

func TestProfitAllOpenSlots(t *testing.T) {
	// A small exhaustive distribution isolates the solver from market data.
	// The real engine upgrade and directional pool are tested separately.
	for _, n := range []int{2, 4} {
		f := Default()
		p := newPlan(t.Context(), Finder{}, f, Offer{Listing: price.Listing{Divine: 4}}, nil, nil)
		x := &position{ask: benchmark(10)}
		for range n {
			x = &position{ask: benchmark(4), moves: []move{{pay(.25), []draw{{1, x}}}}}
		}
		d := p.choose(x, 0)
		if d.quote.Target != 1 || d.quote.MaxCost != float64(n)*.25 || d.quote.Expected != 10 {
			t.Fatal(n, d)
		}
		f.Budget = 4 + float64(n-1)*.25
		p.filters = f
		clear(p.solved)
		if d := p.choose(x, 0); len(d.route.Steps) > 0 {
			t.Fatal("unaffordable final step was assumed", n, d)
		}
	}
}

// Build synthetic asks using a real paid rarity upgrade and every tier in
// the following directional draw. There are no intermediate rare asks.
func TestProfitMagicFinish(t *testing.T) {
	buf, err := os.ReadFile("../craft/testdata/items/magic_tiara.txt")
	if err != nil {
		t.Fatal(err)
	}
	it, err := parser.Parse(string(buf))
	if err != nil {
		t.Fatal(err)
	}
	it.Properties = map[string]float64{"Energy Shield": 214}
	engine, err := htc.New()
	if err != nil {
		t.Fatal(err)
	}
	idx, err := stats.LoadFile("../gamedata/testdata/stats.json")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	cost := func(_ context.Context, name string) (float64, bool) {
		switch name {
		case "Greater Essence of the Body", "Perfect Exalted Orb", "Omen of Dextral Exaltation":
			return .1, true
		}
		return 0, false
	}
	var data Snapshot
	add := func(item *parser.Item, v float64) {
		for range 5 {
			id := fmt.Sprint(len(data))
			data = append(data, Offer{Listing: price.Listing{ID: id, Seller: id, Divine: v, Indexed: now.Add(-time.Hour)}, Item: item, Seen: now, EvidenceOnly: len(data) > 0})
		}
	}
	add(it, 4)
	next := func(item *parser.Item, which string) []*parser.Item {
		plan, e := craft.CheckSlams(t.Context(), craft.Inputs{Engine: engine, Item: item, CurrencyCost: cost})
		if e != nil {
			t.Fatal(e)
		}
		for _, act := range plan.Actions {
			if !act.Known || !strings.Contains(act.Name, which) {
				continue
			}
			var out []*parser.Item
			for i := range act.Outcomes {
				changed, e := plan.Preview(act, i)
				if e != nil {
					t.Fatal(e)
				}
				props, ok := price.ProjectProperties(item, changed)
				if !ok {
					t.Fatal("missing property projection")
				}
				changed.Properties = props
				out = append(out, changed)
			}
			return out
		}
		t.Fatalf("no %s on %s", which, item.Rarity)
		return nil
	}
	rare := next(it, "Greater Essence")[0]
	for _, x := range next(rare, "Dextral") {
		add(x, 10)
	}
	p := Finder{League: "Test", Engine: engine, Source: data, Cost: cost, Now: now, Summarize: func(it *parser.Item) *price.ItemSummary { return price.CandidateSummary(it, price.Deps{Stats: idx}) }}
	f := Default()
	f.Quality, f.Sockets, f.Runes = false, false, false
	f.Class = it.Class
	search, e := p.Begin(t.Context(), f)
	if e != nil {
		t.Fatal(e)
	}
	r, e := search.Next(t.Context())
	if e != nil || len(r.Results) != 1 {
		t.Fatal(e, r.Checked, r.Below)
	}
	c := r.Results[0]
	t.Log(c.Group, c.Reason, c.Quote, c.Action(), len(data))
	if c.Group != Recommended || !c.Conditional() || len(c.Outcomes) != 1 || len(c.Outcomes[0].Next.Steps) != 2 || math.Abs(c.Quote.MaxCost-.3) > 1e-8 || c.Quote.Target < .99 {
		t.Fatal("expected a conditional rarity upgrade followed by a slam")
	}
	if steps, b := c.ExamplePath(); len(steps) != 3 || !b.Supported || c.Paths() < 2 {
		t.Fatal("missing continuation", steps)
	}
	if c.Projected == nil || price.Capacity(p.Summarize(c.Projected)).Used != 4 {
		t.Fatal("expected four modifiers")
	}
	search = search.ForOffer(c.Offer)
	if search.finder.Source != nil || len(search.queue) > 0 || len(search.Report.Results) > 0 {
		t.Fatal("simulator retained unrelated listings")
	}
	search.finder.Cost = func(context.Context, string) (float64, bool) {
		t.Fatal("fetched prices during a roll")
		return 0, false
	}
	if steps, sale := search.After(t.Context(), c.Offer, rare, .1); len(steps) != 2 || sale != 0 {
		t.Fatal("did not continue", steps, sale)
	}
	if steps, sale := search.After(t.Context(), c.Offer, c.Projected, .3); len(steps) != 0 || sale != 10 {
		t.Fatal("should sell after the final roll", steps, sale)
	}
	search.filters.Budget = 4.25
	if steps, sale := search.After(t.Context(), c.Offer, rare, .1); len(steps) != 0 || sale != 0 {
		t.Fatal("spent materials must reduce remaining budget")
	}
	search.Report.Expires = time.Now()
	if steps, sale := search.After(t.Context(), c.Offer, c.Projected, .3); len(steps) != 0 || sale != 0 {
		t.Fatal("expired sale")
	}

}
