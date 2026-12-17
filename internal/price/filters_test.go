package price

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

func TestFiltersEverySearchAndNoFalsePrice(t *testing.T) {
	it, m := ladderHelmet(t, "fire:8", "cold:1", "rar:1", "spirit:2", "cast:1", "dmg:2")
	it.Properties = map[string]float64{"Energy Shield": 214}
	it.Quality = 20
	ls := newLadderSetup(t, nil)
	ls.opts.Filters = []FilterChoice{{ID: "base", Required: true}, {ID: "Energy Shield", Required: true}, {ID: ladderMods["fire"].id, Required: true}}
	// Return asks even if none of the fetched items proves all the locks.
	ls.api.answer = func(string) searchAnswer { return n(4, div(1)) }
	res, src, _ := ls.run(t, context.Background(), it, m)
	queries := ls.queries()
	if len(queries) < 3 {
		t.Fatalf("no fallbacks tried: %v", queries)
	}
	for _, q := range queries {
		if !strings.HasPrefix(q, "T ") || !strings.Contains(q, "fire:30") || !strings.Contains(q, "es:214") {
			t.Errorf("a requirement was relaxed: %s", q)
		}
	}
	if !res.Headline.IsZero() || len(src.Entries) > 0 || len(res.Compared) > 0 {
		t.Fatalf("unverified listing priced: %v", res.Headline)
	}
}

func TestFiltersRecheckCachedResultsAndRevalue(t *testing.T) {
	it, m := ladderHelmet(t, "fire:2", "rar:1")
	ls := newLadderSetup(t, nil)
	ls.opts.RecordHistory = true
	ls.opts.Filters = []FilterChoice{{ID: ladderMods["fire"].id, Weight: 2, Required: true}}
	under := likeMine()
	under["explicitMods"].([]any)[1].(map[string]any)["description"] = "+29% to Fire Resistance"
	ls.api.answer = func(string) searchAnswer {
		return searchAnswer{prices: []trade.Price{div(.1), div(4), div(4), div(4)}, items: []map[string]any{under, likeMine(), likeMine(), likeMine()}, ids: []string{"reject", "a", "b", "c"}}
	}
	for i := 0; i < 2; i++ {
		res, _, _ := ls.run(t, context.Background(), it, m)
		if res.Headline.IsZero() || len(res.Compared) != 3 || res.History != nil {
			t.Fatalf("check %d: %s, %d entries, history %+v", i, res.Headline, len(res.Compared), res.History)
		}
		for _, l := range res.Compared {
			if l.ID == "reject" || l.Amount < 4 {
				t.Fatal("weak listing entered the price pool")
			}
		}
		if _, err := os.Stat(filepath.Join(ls.dir, historyFile)); !os.IsNotExist(err) {
			t.Fatal("custom price was recorded")
		}
		deps := ls.api.deps(t, ls.dir)
		deps.Stats = m
		v, err := NewRevaluer(context.Background(), res, opts(), deps)
		if err != nil {
			t.Fatal(err)
		}
		if len(v.r.required) != 1 || v.mine.weight(ladderMods["fire"].id) != 2 || !strings.Contains(ladderKey(v.r.plan.Ladder.Loose().Search.Query), "fire:30") {
			t.Fatal("advisor widened past the selected filters")
		}
	}
}

func TestFilterWeightsAreScopedAndAffectComparison(t *testing.T) {
	it, m := ladderHelmet(t, "fire:1", "cold:1", "rar:1")
	mine := mineSummary(it, m)
	theirs := mineSummary(it, m)
	theirs.Mods = theirs.Mods[1:]
	theirs.Mods[0].Text = "+60% to Cold Resistance"
	theirs.Mods[0].Value = 60
	before := Compare(mine, theirs)
	compare := func(weight float64) Comparison {
		r := &runner{mine: mineSummary(it, m), opts: Options{Filters: []FilterChoice{{ID: ladderMods["fire"].id, Weight: weight}}}}
		tuning, p := r.tune(filtersFor(it, r.mine))
		if p != "" || len(r.required) != 0 {
			t.Fatalf("weight created a requirement: %q %+v", p, r.required)
		}
		plan := trade.BuildQueryAdjusted(it, m, fakeLookup{}, nil, tuning)
		if weight > 1 && !strings.Contains(plan.Ladder.Stats()[0].Label, "Fire Resistance") {
			t.Fatal("weight did not affect search priority")
		}
		return Compare(r.mine, theirs)
	}
	low, high := compare(.5), compare(3)
	if before.Deficit != 0 || low.Deficit <= 0 || high.Deficit <= low.Deficit || high.Match >= low.Match || high.Incomparable {
		t.Fatalf("unexpected deficits or coverage: %g %g %g", before.Deficit, low.Deficit, high.Deficit)
	}
	if Compare(mine, theirs).Deficit != 0 || mine.weights != nil || theirs.weights != nil {
		t.Fatal("altered original item or cached listing")
	}
}

func TestFiltersLocksAreDirectionalAndSeparate(t *testing.T) {
	it, m := ladderHelmet(t, "fire:2")
	it.Properties = map[string]float64{"Energy Shield": 200}
	it.Quality = 20
	for _, a := range []struct {
		text, id string
		value    float64
	}{
		{"96% increased Energy Shield", "explicit.stat_local", 96},
		{"15% reduced Duration", "explicit.stat_neg", -15},
		{"Cannot be Frozen", "explicit.stat_flag", 0},
		{"+12% to Fire Resistance", ladderMods["fire"].id, 12},
	} {
		it.Mods = append(it.Mods, parser.Mod{Type: parser.ModExplicit, Text: a.text, Tier: 8})
		m[a.text] = stats.Match{ID: a.id, Value: a.value, Text: strings.ReplaceAll(a.text, "96", "#")}
	}
	mine := mineSummary(it, m)
	rows := filtersFor(it, mine)
	r := &runner{mine: mine}
	for _, row := range rows {
		if row.ID == "explicit.stat_local" && !row.LockOnly {
			t.Error("double counting a local mod")
		}
		if row.ID == ladderMods["fire"].id && !strings.Contains(row.Label, "42%") {
			t.Fatalf("merged roll: %q", row.Label)
		}
		r.opts.Filters = append(r.opts.Filters, FilterChoice{ID: row.ID, Required: true})
	}
	tuning, problem := r.tune(rows)
	if problem != "" || !r.accepts(mine) || r.accepts(nil) {
		t.Fatalf("failed self match: %s", problem)
	}
	for _, kind := range []string{"base", "local", "short", "reduced", "flag", "rune", "total"} {
		listed := mineSummary(it, m)
		switch kind {
		case "base":
			listed.BaseType = "Other"
		case "local":
			listed.Mods[1].Value--
		case "short":
			listed.Mods[4].Value--
		case "reduced":
			listed.Mods[2].Value++
		case "flag":
			listed.Mods = slices.Delete(listed.Mods, 3, 4)
		case "rune":
			listed.Mods[0].Domain = "rune"
		case "total":
			listed.Props[0].Value--
		}
		if r.accepts(listed) {
			t.Errorf("%s requirement ignored", kind)
		}
	}
	stronger := mineSummary(it, m)
	stronger.Mods[2].Value--
	stronger.Mods[0].Domain = "fractured"
	if !r.accepts(stronger) {
		t.Fatal("stronger roll rejected")
	}
	plan := trade.BuildQueryAdjusted(it, m, fakeLookup{}, nil, tuning)
	for _, q := range []*trade.SearchRequest{plan.Search, plan.Ladder.Loose().Search} {
		if len(q.Query.Stats) != 1 || len(q.Query.Stats[0].Filters) != 4 {
			t.Fatalf("wrong query %+v", q)
		}
		for _, f := range q.Query.Stats[0].Filters {
			switch f.ID {
			case "explicit.stat_neg":
				if f.Value == nil || f.Value.Max == nil || *f.Value.Max != -15 {
					t.Errorf("wrong reduction %+v", f)
				}
			case "explicit.stat_flag":
				if f.Value != nil {
					t.Error("boolean roll bounded")
				}
			case "explicit.stat_local":
				if *f.Value.Min != 96 {
					t.Error("local disappeared")
				}
			case ladderMods["fire"].id:
				if *f.Value.Min != 42 {
					t.Error("merged roll wrong")
				}
			}
		}
	}
}

func TestFiltersRejectBadChoicesBeforeSearch(t *testing.T) {
	it, m := ladderHelmet(t, "fire:2")
	for _, c := range []FilterChoice{{ID: "unknown", Required: true}, {ID: ladderMods["fire"].id, Weight: math.NaN()}, {ID: "base", Weight: 2}} {
		api := newFakeAPI(t)
		deps := api.deps(t, t.TempDir())
		deps.Stats = m
		opt := opts()
		opt.Filters = []FilterChoice{c}
		if res := Run(context.Background(), it, opt, deps, nil); res.FilterError == "" || api.totalCalls() != 0 {
			t.Fatalf("invalid filter accepted: %+v", c)
		}
	}
}

// The raw search is identical for both weights. A cached set of prices must
// be compared again, and the estimator should value the same missing roll
// more highly in the second check.
func TestFilterWeightChangesEstimateFromSameAsks(t *testing.T) {
	it, m := ladderHelmet(t, "rar:1")
	ls := newLadderSetup(t, nil)
	sale := likeMine()
	sale["explicitMods"] = []any{map[string]any{"description": "18% increased Rarity of Items found", "domain": "explicit", "hash": "stat." + ladderMods["rar"].id}}
	ls.api.answer = func(string) searchAnswer {
		return searchAnswer{prices: repeat(4, div(10)), items: []map[string]any{sale, sale, sale, sale}, ids: []string{"a", "b", "c", "d"}}
	}
	query := func(w float64) *Result {
		ls.opts.Filters = []FilterChoice{{ID: ladderMods["rar"].id, Weight: w}}
		res, _, _ := ls.run(t, context.Background(), it, m)
		return res
	}
	low := query(.5)
	calls := ls.api.count("search")
	high := query(3)
	if low.Headline.IsZero() || low.Headline.Unit != high.Headline.Unit || low.Headline.Value >= high.Headline.Value || ls.api.count("search") != calls {
		t.Fatalf("weighted estimates %v and %v (searches %d then %d)", low.Headline, high.Headline, calls, ls.api.count("search"))
	}
}

func TestFilterEquipmentAndDPS(t *testing.T) {
	it := &parser.Item{Class: "Bows", Rarity: parser.RarityRare, BaseType: "Dualstring Bow", Quality: 20, Properties: map[string]float64{"Physical Damage": 150, "Attacks per Second": 1.5}}
	r := &runner{mine: mineSummary(it, nil), opts: Options{Filters: []FilterChoice{{ID: PropTotalDPS, Weight: 2, Required: true}}}}
	tuning, issue := r.tune(filtersFor(it, r.mine))
	if issue != "" {
		t.Fatal(issue)
	}
	p := trade.BuildQueryAdjusted(it, nil, fakeLookup{}, nil, tuning)
	minDPS := p.Search.Query.Filters[trade.GroupEquipment].Filters["dps"].Min
	if minDPS == nil || *minDPS != 225 || profileOf(r.mine, it.Class)[dpsKey].Units != 2*DPSUnits || !r.accepts(r.mine) {
		t.Fatal("DPS filter and value weight disagree")
	}
	it.Properties["Physical Damage"] = 149
	if r.accepts(mineSummary(it, nil)) {
		t.Fatal("below minimum DPS")
	}
}
