package craft

import (
	"context"
	"math"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/numfmt"
	"pricerth/internal/price"
	"pricerth/internal/stats"
)

// A one-exalt body armour with six affixes can still accept sockets and
// quality. Exercise the regular price model with market searches disabled.
func vortexWard(t *testing.T) (*Advice, *PrepQuote) {
	t.Helper()
	it := item(t, "body_vortex_ward.txt")
	deps := price.Deps{CacheDir: t.TempDir(), Stats: &stats.Index{}}
	res := &price.Result{
		Item: it, Mine: price.CandidateSummary(it, deps), League: "Test",
		Rates: price.Rates{ExaltedPerDivine: 250}, Headline: price.Amount{Value: 1, Unit: price.UnitExalted},
	}
	for _, seller := range []string{"a", "b", "c", "d"} {
		res.Compared = append(res.Compared, price.Listing{Item: price.CandidateSummary(it, deps), Seller: seller, Divine: 1.0 / 250, Cmp: &price.Comparison{}})
	}
	model, err := price.NewRevaluer(t.Context(), res, price.Options{}, deps)
	if err != nil {
		t.Fatal(err)
	}
	a := &Advice{Verdict: Verdict{ID: VNoGain}}
	a.AddPreparation(t.Context(), res, deps, func(_ context.Context, name string) (float64, bool) {
		v, ok := map[string]float64{socketOrb: 1.2, "Greater Iron Rune": 5.1, "Armourer's Scrap": 2.335, "Perfect Iron Rune": 58}[name]
		return v / 250, ok
	}, model, false)
	q := examplePrep(a.Preparation, 0)
	if q == nil || q.withQuality == nil || !q.Known || q.modeled <= a.prepPrice || q.Supported() {
		t.Fatalf("missing rune projection %+v", q)
	}
	return a, q
}

func inEx(v float64, sig int) string { return numfmt.Num(v*250, sig) + " ex" }

func TestPreparationCostsVersusSellingNow(t *testing.T) {
	a, q := vortexWard(t)
	if q.Change != "949 → 1218 armour" || q.withQuality.Change != "949 → 1461 armour" || q.withQuality.Count != 20 || q.withQuality.Item.Quality != 20 || q.Item.Quality != 0 {
		t.Errorf("projections %s, %s", q.Change, q.withQuality.Change)
	}
	// A different seller pool must never turn a modeled loss into a recommendation.
	q.Preview = price.CraftPreview{Basis: price.BasisSimilar, Value: 5, Low: 1, High: 10, Sellers: 40, Like: 22}
	lines := Render(a, inEx)
	if a.profitablePrep() != nil || !strings.Contains(lines[0].Text, "Skip") || !lines[1].SummaryFact() || lines[1].Gain != -1 {
		t.Fatal(visible(lines))
	}
	for label, want := range map[string]string{
		"Total material cost":         "12.6 ex",
		"Break-even sale":             "13.6 ex",
		"Up to 20 × Armourer's Scrap": "46.7 ex",
		"Total including quality":     "Up to 59.3 ex",
		"Break-even at full cost":     "60.3 ex",
		prepModelNet:                  minus + inEx(a.prepPrice+q.Cost-q.modeled, numfmt.SigQuoted),
		prepMaxNet:                    minus + inEx(a.prepPrice+q.withQuality.Cost-q.modeled, numfmt.SigQuoted),
	} {
		if got := lineOf(t, lines, label).Right; got != want {
			t.Errorf("%s = %s want %s", label, got, want)
		}
	}
	if !slices.ContainsFunc(lines, func(l Line) bool {
		return l.Page == "Rolls" && strings.Contains(l.Text, "Perfect Iron Rune") && strings.Contains(l.Hint, "Cost 118 ex") && strings.Contains(l.Hint, "119 ex") && l.Gain == -1
	}) {
		t.Error(visible(lines))
	}
	a.BudgetDivine = 15.0 / 250
	if s := visible(Render(a, inEx)); strings.Contains(s, "Total including quality") || !strings.Contains(s, "Break-even sale  13.6 ex") {
		t.Error(s)
	}
}

func TestPreparationNetNeedsPriceAndCosts(t *testing.T) {
	a, q := vortexWard(t)
	for bound, want := range map[PriceBound]string{BoundFloor: "Over 13.6 ex", BoundCeiling: "Under 13.6 ex"} {
		a.PriceBound = bound
		lines := Render(a, inEx)
		if lineOf(t, lines, "Break-even sale").Right != want || lines[1].Right != "Unknown" || a.profitablePrep() != nil {
			t.Error(visible(lines))
		}
	}
	a.PriceBound = BoundNone
	a.prepPrice = 0
	if lines := Render(a, inEx); lines[1].Right != "Unknown" || lineOf(t, lines, "Break-even sale").Right != "Unknown" {
		t.Error(visible(lines))
	}
	a.prepPrice = 1.0 / 250
	q.modeled = 0
	if lines := Render(a, inEx); lines[1].Right != "Unknown" || lineOf(t, lines, "Break-even sale").Right != "13.6 ex" {
		t.Error(visible(lines))
	}
	q.modeled = 1
	if lines := Render(a, inEx); lines[1].Gain != 0 || !strings.HasPrefix(lines[1].Right, "+") || !strings.Contains(visible(lines), "do not confirm") || a.profitablePrep() != nil {
		t.Error(visible(lines))
	}
}

func TestPreparationFullRouteUsesIndependentPrices(t *testing.T) {
	a, q := vortexWard(t)
	f := q.withQuality
	q.Current = price.Benchmark{Fair: 1, High: 1.1, Supported: true}
	q.After = price.Benchmark{Fair: 1, Low: .9, Supported: true}
	f.Current = q.Current
	f.After = price.Benchmark{Fair: 2, Low: 1.9, Supported: true}
	lines := Render(a, inEx)
	if a.profitablePrep() != f || !strings.Contains(lines[0].Text, "20% quality") || !strings.Contains(lines[0].Text, "1461 armour") {
		t.Fatal(visible(lines))
	}
	if lines[1].Gain != 1 || lines[1].Right != "+191 ex" || lineOf(t, lines, "Break-even at full cost").Right != "309 ex" {
		t.Fatal(visible(lines))
	}
	a.BudgetDivine = f.Cost - .001
	if a.profitablePrep() != nil {
		t.Error("combined cost exceeds budget")
	}
	a.BudgetDivine = 0
	f.After.Low = 1.2
	if a.profitablePrep() != nil {
		t.Error("overlapping ranges")
	}
}

func TestPreparationMissingMaterialNeverFree(t *testing.T) {
	it := item(t, "body_vortex_ward.txt")
	res := &price.Result{Item: it, Mine: price.CandidateSummary(it, price.Deps{}), Headline: price.Amount{Value: 2, Unit: price.UnitDivine}}
	for _, missing := range []string{socketOrb, "Greater Iron Rune", "Armourer's Scrap"} {
		a := &Advice{Verdict: Verdict{ID: VNoGain}}
		a.AddPreparation(t.Context(), res, price.Deps{}, func(_ context.Context, n string) (float64, bool) {
			if n == missing {
				return math.NaN(), true
			}
			return .01, true
		}, nil, false)
		q := examplePrep(a.Preparation, 0)
		q.modeled = 10
		lines := Render(a, money)
		if q.withQuality.Known || strings.Contains(visible(lines), "NaN") ||
			lineOf(t, lines, "Total including quality").Right != "Cost unknown" ||
			lineOf(t, lines, "Break-even at full cost").Right != "Unknown" ||
			(lines[1].Right == "Unknown") != (missing != "Armourer's Scrap") {
			t.Error(missing, visible(lines))
		}
	}
}

func TestQualityOnlyChargesRemainingPoints(t *testing.T) {
	it := item(t, "body_empyrean_coat.txt")
	it.Quality = 17
	it.RuneSockets = 2
	res := &price.Result{Item: it, Mine: price.CandidateSummary(it, price.Deps{}), Headline: price.Amount{Value: 2, Unit: price.UnitDivine}}
	res.Mine.SocketContentsKnown = true
	res.Mine.OccupiedSockets = 2
	a := &Advice{Verdict: Verdict{ID: VNoGain}}
	a.AddPreparation(t.Context(), res, price.Deps{}, prepCostTest, nil, false)
	lines := Render(a, money)
	if len(a.Preparation) != 1 || lines[1].Right != "−0.009 div" || lineOf(t, lines, "3 × Armourer's Scrap").Right != "Up to 0.009 div" ||
		!strings.Contains(visible(lines), "already assume 20% quality") || strings.Contains(visible(lines), "Insert") {
		t.Error(visible(lines))
	}
}
