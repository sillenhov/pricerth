package craft

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/htc"
	"pricerth/internal/price"
)

func prepCostTest(_ context.Context, name string) (float64, bool) {
	p, known := map[string]float64{socketOrb: .004, "Greater Iron Rune": .02, "Armourer's Scrap": .003}[name]
	return p, known
}

func TestEmpyreanCoatPreparation(t *testing.T) {
	it := item(t, "body_empyrean_coat.txt")
	res := &price.Result{Item: it, Mine: price.CandidateSummary(it, price.Deps{})}
	hint := PreparationHint(it, res.Mine)
	if !strings.Contains(hint, "2 × Greater Iron Rune") || !strings.Contains(hint, "521 → 612 ES") {
		t.Fatal(hint)
	}
	a := &Advice{Verdict: Verdict{ID: VNoGain}}
	a.AddPreparation(t.Context(), res, price.Deps{}, prepCostTest, nil, false)
	q := examplePrep(a.Preparation, 0)
	if q == nil || q.Sockets != 2 || q.Count != 2 || !q.Known || math.Abs(q.Cost-.048) > 1e-8 || q.Supported() || q.Item.EmptyRuneSockets != 0 || q.Item.RuneSockets != 2 || q.Item.Mods[len(q.Item.Mods)-1].Text != "36% increased Armour, Evasion and Energy Shield" {
		t.Fatalf("%+v", q)
	}
	if it.RuneSockets != 0 || it.Properties["Energy Shield"] != 521 || len(it.Mods) != 4 || a.OpenSuffixes != 2 {
		t.Fatal("starting item changed or slots missing")
	}
	q.Preview = price.CraftPreview{Value: 1.57, Basis: price.BasisAbove, Sellers: 34}
	lines := Render(a, money)
	if lines[0].Kind != LineVerdict || !strings.Contains(lines[0].Text, "612 ES") || !strings.Contains(visible(lines), "Over 1.6 div") || !strings.Contains(visible(lines), "gain uncertain") || !strings.Contains(visible(lines), "612 → 735 ES") || strings.Contains(visible(lines), "Estimated net") {
		t.Fatal(visible(lines))
	}
	for _, text := range []string{"1. Add sockets · 2 × Artificer's Orb", "2. Insert 2 × Greater Iron Rune", "Total material cost"} {
		l := lineOf(t, lines, text)
		if l.Kind != LineFact || l.Right == "" || l.Page != "" {
			t.Fatal(l)
		}
	}
	runed := q.Item
	s := price.CandidateSummary(runed, price.Deps{})
	if got := PreparationHint(runed, s); got != "20% quality · 612 → 735 ES · 2 open suffixes" {
		t.Fatal(got)
	}
	if q := examplePrep(a.Preparation, .01); q != nil {
		t.Fatalf("outside budget %+v", q)
	}
}

func TestPreparationSocketCounts(t *testing.T) {
	for _, tc := range []struct {
		name           string
		sockets, empty int
		known          bool
		add, fill      int
	}{
		{"empty pair", 2, 2, true, 0, 2}, {"one occupied", 2, 1, true, 0, 1}, {"add one and fill two", 1, 1, true, 1, 2}, {"unknown existing", 1, 0, false, 1, 1}, {"unknown pair", 2, 0, false, 0, 0}, {"occupied pair", 2, 0, true, 0, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			it := item(t, "body_empyrean_coat.txt")
			it.RuneSockets = tc.sockets
			it.EmptyRuneSockets = tc.empty
			s := price.CandidateSummary(it, price.Deps{})
			s.SocketContentsKnown = tc.known
			s.OccupiedSockets = tc.sockets - tc.empty
			q := examplePrep(prepOptions(it, s), 0)
			if tc.fill == 0 {
				if q == nil || !q.UpperBound {
					t.Fatalf("should only offer quality %+v", q)
				}
			} else if q == nil || q.Count != tc.fill || q.Sockets != tc.add || q.Item.RuneSockets != 2 || q.Item.EmptyRuneSockets != 0 {
				t.Fatalf("%+v", q)
			}
			s.Fixed = true
			if got := PreparationHint(it, s); got != "" {
				t.Fatal("fixed", got)
			}
		})
	}
}

func TestPreparationEvidenceAndMissingCost(t *testing.T) {
	it := item(t, "body_empyrean_coat.txt")
	res := &price.Result{Item: it, Mine: price.CandidateSummary(it, price.Deps{})}
	a := &Advice{Verdict: Verdict{ID: VNoGain}}
	a.AddPreparation(t.Context(), res, price.Deps{}, func(ctx context.Context, n string) (float64, bool) {
		if n == socketOrb {
			return 0, false
		}
		return prepCostTest(ctx, n)
	}, nil, false)
	q := examplePrep(a.Preparation, 0)
	q.Current = price.Benchmark{Fair: 1, High: 1.2, Supported: true}
	q.After = price.Benchmark{Fair: 2, Low: 1.9, Supported: true}
	if q.Known || a.profitablePrep() != nil {
		t.Fatal("missing socket price counted as free")
	}
	q.Known = true
	if a.profitablePrep() != q {
		t.Fatal("independent comparisons ignored")
	}
	q.After.Low = 1.1
	if a.profitablePrep() != nil {
		t.Fatal("overlapping ranges")
	}
	q.After.Low = 1.9
	a.PriceBound = BoundFloor
	if a.profitablePrep() != nil {
		t.Fatal("a floor does not establish a profit")
	}
}

func TestOpenRollsSeparateRisks(t *testing.T) {
	step := &Step{Kind: KindExalt, Engine: htc.Step{Name: "Exalted Orb"}, CostKnown: true, Cost: .01, Net: -.16, Ahead: .39, Behind: .61, Odds: OddsExact, Standing: Loses}
	greater := &Step{Kind: KindExalt, Engine: htc.Step{Name: "Greater Exalted Orb"}, Variants: []*Step{step}, Standing: Loses}
	bone := &Step{Kind: KindDesecrate, Engine: htc.Step{Name: "Preserved Rib"}, Odds: OddsOffers, CostKnown: true, Cost: .04, Standing: Unvalued, AtLeast: .6, Offers: []Offer{{Text: "+13% to Fire and Chaos Resistances"}}}
	a := &Advice{Verdict: Verdict{ID: VNoGain}, Steps: []*Step{greater, bone}, OpenSuffixes: 1}
	r := renderer{a: a, money: money}
	lines := r.openRolls()
	if len(lines) != 3 || !strings.Contains(lines[0].Text, "1 open suffix") || !strings.Contains(lines[1].Hint, "39%") || !strings.Contains(lines[1].Hint, "−0.16") || !strings.Contains(lines[2].Hint, "rough") {
		t.Fatal(lines)
	}
	a.PriceBound = BoundFloor
	if slices.ContainsFunc(r.openRolls(), func(l Line) bool { return strings.Contains(l.Hint, "39%") }) {
		t.Fatal("showing firm odds against a bound")
	}
	a.OpenSuffixes = 0
	if len(r.openRolls()) != 0 {
		t.Fatal("full item")
	}
}
