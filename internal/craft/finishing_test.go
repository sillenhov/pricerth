package craft

import (
	"context"
	"math"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
)

func brambleItem(t *testing.T) *parser.Item {
	t.Helper()
	b, err := os.ReadFile("../price/testdata/bramble_cloak.txt")
	if err != nil {
		t.Fatal(err)
	}
	return parse(t, string(b))
}

func finishFor(a *Advice, material string) *Finish {
	for i, f := range a.Finishes {
		for _, u := range f.Uses {
			if u.Name == material {
				return &a.Finishes[i]
			}
		}
	}
	return nil
}

func finishAdvice(t *testing.T, in Inputs) *Advice {
	t.Helper()
	a, err := Advise(context.Background(), in)
	if err != nil || a == nil {
		t.Fatalf("Advise: %v", err)
	}
	return a
}

func TestFinishLockedAndCorrupted(t *testing.T) {
	p := brambleItem(t)
	p.Corrupted = true
	if NeedsEngine(p) || !Offered(p) {
		t.Fatal("corrupt rare must only need costs")
	}
	in := Inputs{Item: p, HeadlineDivine: 10, CurrencyCost: func(_ context.Context, name string) (float64, bool) { return 2, name == "Architect's Orb" }}
	a := finishAdvice(t, in)
	f := finishFor(a, "Architect's Orb")
	if a.Verdict.ID != VCorrupted || len(a.Finishes) != 1 || f == nil || f.AtRisk != 12 || f.BreakEven != 24 || !f.Known {
		t.Fatalf("double corruption %+v", f)
	}
	panel := visible(Render(a, nil))
	for _, want := range []string{"destroy", "12 div", "if half survive", "24 div"} {
		if !strings.Contains(panel, want) {
			t.Errorf("want %q in %s", want, panel)
		}
	}
	for _, b := range []PriceBound{BoundFloor, BoundCeiling} {
		x := in
		x.PriceBound = b
		if got := finishFor(finishAdvice(t, x), "Architect's Orb"); got == nil || got.AtRisk != 0 || got.BreakEven != 0 {
			t.Errorf("price bound led to stake: %+v", got)
		}
	}
	in.BudgetDivine = 1
	if a := finishAdvice(t, in); len(a.Finishes) != 0 || a.OverBudget != 1 {
		t.Error("overspend")
	}
	in.CurrencyCost = nil
	if f := finishFor(finishAdvice(t, in), "Architect's Orb"); f == nil || f.Known || f.AtRisk > 0 || f.BreakEven > 0 {
		t.Errorf("missing quote %+v", f)
	}
	in.BudgetDivine = 0
	p.Raw += "\n{ Corruption Enhancement }\n10% increased Strength"
	if finishFor(finishAdvice(t, in), "Kopec's Orb of Sacrifice") == nil {
		t.Error("lost corruption enchantment option")
	}
	for _, set := range []func(*parser.Item){
		func(x *parser.Item) { x.Mirrored = true }, func(x *parser.Item) { x.Sanctified = true }, func(x *parser.Item) { x.Unmodifiable = true }, func(x *parser.Item) { x.Unidentified = true }, func(x *parser.Item) { x.TwiceCorrupted = true },
	} {
		x := *p
		set(&x)
		a := finishAdvice(t, Inputs{Item: &x})
		if len(a.Finishes) > 0 || NeedsEngine(&x) || x.TwiceCorrupted && a.Verdict.ID != VTwiceCorrupted {
			t.Errorf("locked %+v", a.Verdict)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if a, err := Advise(ctx, in); err != context.Canceled || a != nil {
		t.Errorf("cancelled: %v", err)
	}
}

func TestFinishSkillGemAndUnique(t *testing.T) {
	b, err := os.ReadFile("../trade/testdata/items/gem_herald_of_ice_corrupted.txt")
	if err != nil {
		t.Fatal(err)
	}
	p := parse(t, string(b))
	in := Inputs{Item: p, HeadlineDivine: 3, CurrencyCost: func(context.Context, string) (float64, bool) { return .5, true }}
	a := finishAdvice(t, in)
	f := finishFor(a, "Crystallised Corruption")
	if !Offered(p) || NeedsEngine(p) || len(a.Finishes) != 1 || f == nil || f.BreakEven != 0 || f.AtRisk != 3.5 {
		t.Fatalf("gem %+v", a.Finishes)
	}
	p.Corrupted = false
	if a = finishAdvice(t, in); len(a.Finishes) != 1 || finishFor(a, "Vaal Orb") == nil {
		t.Errorf("clean gem %+v", a.Finishes)
	}
	p.Class = "Support Gems"
	if Offered(p) {
		t.Error("offered active gem crafts on a support")
	}
	in.Item = &parser.Item{Class: "Boots", Rarity: parser.RarityUnique}
	if a = finishAdvice(t, in); a.Verdict.ID != VFinishing || len(a.Finishes) != 2 || len(a.Prep) == 0 || finishFor(a, "Omen of Corruption") == nil {
		t.Errorf("unique %+v", a)
	}
	in.Item = &parser.Item{Class: "Tablet", Rarity: parser.RarityRare}
	if a = finishAdvice(t, in); len(a.Finishes) != 1 || finishFor(a, "Ancient Infuser") == nil {
		t.Errorf("tablet %+v", a.Finishes)
	}
}

func TestFinishLeague(t *testing.T) {
	p := brambleItem(t)
	ordinary, suffixes, _, n := markTargets(p)
	if n != 5 || len(ordinary) != 5 || len(suffixes) != 3 || !strings.Contains(ordinary[0], "+46") {
		t.Fatalf("affixes, not lines: %v %v %d", ordinary, suffixes, n)
	}
	for _, sample := range []struct {
		class   string
		lvl     int
		yes, no []string
	}{
		{"Body Armours", 80, []string{"Incurable Hide", "Undying Hide", "Bloodvial of Eldra", "Fracturing Orb", "Omen of Sanctification"}, []string{"Scarlet Hide", "Crimson Leather"}},
		{"Amulets", 75, []string{"Eternal Gold", "Auric Gold", "Bloodvial of Rithva", "Bloodvial of Sevira"}, []string{"Vermilion Gold"}},
		{"One Hand Maces", 81, []string{"Sanguine Iron", "Sovereign Iron", "Bloodvial of Komaki"}, []string{"Incurable Hide"}},
		{"Quivers", 30, []string{"Crimson Iron", "Crimson Copper"}, []string{"Sanguine Iron", "Bloodvial of Komaki"}},
		{"Rings", 64, []string{"Vermilion Gold", "Auric Gold", "Eternal Gold"}, []string{"Bloodvial of Rithva", "Crimson Silver"}},
		{"Jewels", 75, []string{"Raw Bloodstone"}, []string{"Incurable Hide", "Bloodvial of Eldra"}},
	} {
		x := *p
		x.Class = sample.class
		x.ItemLevel = sample.lvl
		a := finishAdvice(t, Inputs{Item: &x})
		for _, name := range sample.yes {
			if finishFor(a, name) == nil {
				t.Errorf("%s level %d missing %q", x.Class, x.ItemLevel, name)
			}
		}
		for _, name := range sample.no {
			if finishFor(a, name) != nil {
				t.Errorf("%s level %d unexpected %q", x.Class, x.ItemLevel, name)
			}
		}
	}
	p.FracturedItem = true
	if a := finishAdvice(t, Inputs{Item: p}); slices.ContainsFunc(a.Finishes, func(f Finish) bool { return f.League }) {
		t.Error("offered mark on fractured item")
	}
	p.FracturedItem = false
	p.Mods = append(p.Mods, parser.Mod{Text: "Bloodmark", Type: parser.ModExplicit})
	a := finishAdvice(t, Inputs{Item: p})
	if a.Verdict.Reason != PendingForgemark || NeedsEngine(p) || len(a.Finishes) > 0 || len(a.Prep) != 1 {
		t.Errorf("pending bloodmark %+v", a.Verdict)
	}
}

func TestFinishSanctification(t *testing.T) {
	p := brambleItem(t)
	orig := brambleItem(t)
	draws := 0
	h := sanctifiedCopy(p, func() int {
		draws++
		if draws == 1 {
			return 122
		}
		return 78
	})
	if h == nil || !h.Sanctified || draws != 6 || !reflect.DeepEqual(orig, p) {
		t.Fatalf("bad copy, %d draws", draws)
	}
	txt := strings.Join(modTexts(h), "|")
	for _, want := range []string{"36% increased Armour", "+180 to Evasion Rating", "+57 to maximum Energy Shield", "+25 to Evasion Rating"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %s in %s", want, txt)
		}
	}
	v := &fake{costs: map[string]float64{"Omen of Sanctification": .25}, value: func(h *parser.Item) Valuation { return Valuation{Divine: 25, Confidence: Medium} }}
	in := Inputs{Item: p, Plan: true, Value: v}
	compare := func() *Finish {
		a := &Advice{Now: Valuation{Divine: 20, Confidence: Medium}}
		ad := advisor{ctx: context.Background(), in: in, p: p, costs: map[string]Use{}}
		if err := ad.finishing(a); err != nil {
			t.Fatal(err)
		}
		return finishFor(a, "Omen of Sanctification")
	}
	f := compare()
	if f == nil || !f.Known || f.Cost != 1.25 || f.Sanctify == nil {
		t.Fatalf("sanctification %+v", f)
	}
	s := f.Sanctify
	if s.Samples != 400 || s.Median != 25 || s.Net != 3.75 || s.Ahead != 1 || s.Behind != 0 || !reflect.DeepEqual(s, compare().Sanctify) || !reflect.DeepEqual(orig, p) {
		t.Errorf("projection %+v", s)
	}
	v.value = func(h *parser.Item) Valuation { return Valuation{} }
	if compare().Sanctify.Samples > 0 {
		t.Error("unpriced draws silently removed")
	}
	in.PriceBound = BoundCeiling
	v.value = func(*parser.Item) Valuation { t.Fatal("bound forecast"); return Valuation{} }
	if got := compare().Sanctify; got.Samples > 0 || len(got.Examples) != 3 {
		t.Errorf("bound %+v", got)
	}
}

func TestFinishForgemarkReplacements(t *testing.T) {
	p := brambleItem(t)
	ad := advisor{p: p}
	target := "58% reduced Ignite Duration on you"
	outcome := func(level int, side string, w, price float64) Outcome {
		return Outcome{P: w, Removed: target, Roll: &htc.Roll{ItemLevel: level, Side: side}, Value: Valuation{Divine: price, Confidence: Medium}}
	}
	pool := []Outcome{outcome(20, "suffix", .1, 100), outcome(55, "prefix", .2, 100), outcome(42, "suffix", .1, 10), outcome(50, "suffix", .3, 30)}
	a := &Advice{Now: Valuation{Divine: 20, Confidence: High}, Steps: []*Step{{Kind: KindChaos, Outcomes: pool}}}
	got := ad.replacements(a, 35, 1)
	if len(got) != 1 || got[0].Target != target || math.Abs(got[0].Net-4) > eps || math.Abs(got[0].Ahead-.75) > eps {
		t.Fatalf("greater %+v", got)
	}
	if got = ad.replacements(a, 50, 2); len(got) != 1 || got[0].Net != 8 || got[0].Ahead != 1 {
		t.Errorf("perfect %+v", got)
	}
	pool[2].Why = NoPrice
	if len(ad.replacements(a, 35, 1)) != 0 {
		t.Error("discarded losing unpriced rolls")
	}
}

func TestFinishInfuserAndSiphoner(t *testing.T) {
	p := brambleItem(t)
	a := finishAdvice(t, Inputs{Item: p})
	if finishFor(a, "Vaal Armourer's Infuser") == nil {
		t.Error("missing armour quality option")
	}
	for _, q := range []int{0, 19, 30, 31} {
		p.Quality = q
		if qualityInfuser(p) != "" {
			t.Errorf("quality %d outside limits", q)
		}
	}
	p.Class = "Amulets"
	p.Quality = 20
	if qualityInfuser(p) != "" {
		t.Error("used ordinary quality on jewellery")
	}
	p.CatalystQuality = 20
	if qualityInfuser(p) != "Vaal Catalysing Infuser" {
		t.Error("catalyst quality ignored")
	}
	p.Corrupted = true
	a = finishAdvice(t, Inputs{Item: p})
	if finishFor(a, "Vaal Siphoner") == nil || finishFor(a, "Vaal Catalysing Infuser") != nil {
		t.Error("wrong options on corrupted amulet")
	}
	p.Class = "Belts"
	if finishFor(finishAdvice(t, Inputs{Item: p}), "Vaal Siphoner") != nil {
		t.Error("belt is not jewellery")
	}
}
