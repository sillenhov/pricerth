package craft

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestBaseCrafts(t *testing.T) {
	p := item(t, "ring_normal_sapphire.txt")
	cost := func(_ context.Context, s string) (float64, bool) {
		if s == "Orb of Transmutation" {
			return .1, true
		}
		return 1, true
	}
	a, err := Advise(context.Background(), Inputs{Item: p, Engine: engine(t), BudgetDivine: .15, CurrencyCost: cost})
	if err != nil || a.Verdict.ID != VBase || len(a.BaseOptions) != 1 || a.BaseOptions[0].Cost != .1 || len(a.BaseOptions[0].Outcomes) == 0 {
		t.Fatalf("normal %+v err %v", a, err)
	}
	if limited, err := Advise(context.Background(), Inputs{Item: p, Engine: engine(t), BudgetDivine: .05, CurrencyCost: cost}); err != nil || limited.Verdict.ID != VOverBudget || limited.OverBudget < 1 {
		t.Fatal("base budget failed")
	}
	p.Corrupted = true
	if a, _ := Advise(context.Background(), Inputs{Item: p, Engine: engine(t)}); a.Verdict.ID != VCorrupted {
		t.Fatal("corrupted base offered")
	}
	head, _, _ := strings.Cut(itemText(t, "ring_dire_nail.txt"), "{ Prefix Modifier \"Collector")
	magic := strings.Replace(head, "Rarity: Rare\nDire Nail\nTopaz Ring", "Rarity: Magic\nStout Topaz Ring", 1)
	f := &fake{}
	a, err = Advise(context.Background(), Inputs{Item: parse(t, magic), Engine: engine(t), Value: f, Plan: true, Widen: true})
	if err != nil || a.Verdict.ID != VBase || f.widened != 0 || f.sawItem() > 0 {
		t.Fatalf("magic %+v err %v", a, err)
	}
	for _, k := range []string{"augment", "regal", "essence", "annul"} {
		if !slices.ContainsFunc(a.BaseOptions, func(b BaseOption) bool {
			return b.Action == baseActions[k] && len(b.Outcomes) > 0 && b.Priority+b.Unknown <= 1+eps
		}) {
			t.Errorf("no %s among %d options", k, len(a.BaseOptions))
		}
	}
	if !slices.ContainsFunc(Render(a, nil), func(l Line) bool { return l.Kind == LineStep && l.Right == "Cost unknown" }) {
		t.Error("missing costs not labelled")
	}
}

func TestTargetTiaraAdvice(t *testing.T) {
	costs := map[string]float64{"Regal Orb": .71, "Greater Regal Orb": 2.18, "Perfect Regal Orb": 28.5, "Greater Essence of the Mind": .214, "Greater Essence of the Body": .815}
	in := Inputs{Item: item(t, "magic_tiara.txt"), Engine: engine(t), PriceBound: BoundCeiling, CurrencyCost: func(_ context.Context, s string) (float64, bool) { v, ok := costs[s]; return v / 200, ok }}
	a, err := Advise(context.Background(), in)
	if err != nil || a.Verdict.ID != VBase {
		t.Fatalf("tiara: %v", err)
	}
	lines := Render(a, func(v float64, sig int) string { return strings.TrimSuffix(money(v*200, sig), " div") + " ex" })
	var save, suggested, price, guaranteed, odds bool
	for _, l := range lines {
		switch {
		case l.Kind == LineVerdict:
			save = strings.Contains(l.Text, "save your currency")
		case l.Page == "" && l.Kind == LineHeading && l.Right == "Cost per use":
			price = true
		case l.Page == "" && l.Kind == LineStep && l.Text == "Greater Essence of the Mind":
			suggested = l.Right == "0.214 ex" && strings.Contains(l.Hint, "maximum Mana")
		case l.Page == "Essences" && l.Text == "Greater Essence of the Body":
			guaranteed = l.Right == "0.815 ex" && strings.Contains(l.Hint, "Guaranteed") && strings.Contains(l.Hint, "120–139")
		case l.Page == "Orbs" && l.Text == "Regal Orb":
			odds = l.Right == "0.71 ex" && strings.Contains(l.Hint, "chance")
		}
	}
	if !save || !suggested || !price || !guaranteed || !odds {
		t.Errorf("save %v upgrade %v cost %v fixed %v roll %v", save, suggested, price, guaranteed, odds)
	}
	var text strings.Builder
	if err := WriteText(&text, lines); err != nil || !strings.Contains(text.String(), "Guaranteed") {
		t.Error("text output lost roll information")
	}
	p, err := NewTargetPlanner(context.Background(), in)
	if err != nil {
		t.Fatal(err)
	}
	var keep []string
	var life Goal
	for _, m := range p.Mods() {
		if m.Current {
			keep = append(keep, m.ID)
		}
		if m.Text == "+# to maximum Life" {
			life = Goal{ID: m.ID}
		}
	}
	r := solveActions(t, p, []Goal{life}, keep, nil)
	if len(keep) != 2 || len(r.Routes) == 0 || r.Routes[0].Chance != 1 || r.Routes[0].Cost != .815/200 || !strings.Contains(r.Routes[0].Steps[0], "120–139") {
		t.Errorf("missing fixed life upgrade: %d locks, %d routes, %s", len(keep), len(r.Routes), r.Message)
	}
}
