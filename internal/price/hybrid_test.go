package price

import (
	"math"
	"os"
	"slices"
	"testing"

	"pricerth/internal/modvalue"
	"pricerth/internal/parser"
)

// Five asks from the original search and a subsequent exact copy, with
// synthetic identifiers. An ask is evidence for a comparison, never a sale.
func bramblePool(t *testing.T) (*runner, []Listing) {
	t.Helper()
	txt, err := os.ReadFile("testdata/bramble_cloak.txt")
	if err != nil {
		t.Fatal(err)
	}
	item, err := parser.Parse(string(txt))
	if err != nil {
		t.Fatal(err)
	}
	_, _, ls := loadPool(t, "testdata/bramble_cloak.json")
	mine := mineSummaryWith(item, snapshotStats(t), modvalue.Default())
	return &runner{item: item, mine: mine}, ls
}

func TestHybridChestUsesBothDefences(t *testing.T) {
	r, ls := bramblePool(t)
	class := r.item.Class
	ls = ls[:len(ls)-1]
	for i, l := range ls {
		c := compareIn(class, r.mine, l.Item)
		ls[i].Cmp = &c
	}
	e := estimatePoolWith(ls, class, poolNow, defaultParams())
	if ls[0].Cmp.Deficit <= CloseDeficit || e.Sets < 0 || ls[e.Sets].Item.BaseType != r.mine.BaseType || e.Like != 1 || e.Confidence != ConfidenceLow || e.Value < 18 || e.Value > 25 {
		t.Fatalf("weakest deficit %.3f, estimate %+v", ls[0].Cmp.Deficit, e)
	}
	t.Logf("reference %.2f divine, adjusted %.2f, %d close, %s confidence", ls[e.Sets].Divine, e.Value, e.Like, e.Confidence)
	// A cheaper true peer must still set the price.
	copy := *r.mine
	copy.Name = "Another Garb"
	c := compareIn(class, r.mine, &copy)
	ls = append(ls, Listing{Divine: 4, Item: &copy, Cmp: &c})
	if x := estimatePoolWith(ls, class, poolNow, defaultParams()); x.Value > 4+1e-8 {
		t.Fatalf("ignored a real alternative: %v", x.Value)
	}
}

func TestHybridChestWeightScopeAndCraftLimit(t *testing.T) {
	s := func(ev, es float64) *ItemSummary {
		return &ItemSummary{Rarity: "Rare", Props: []ItemProp{{"Evasion Rating", ev}, {"Energy Shield", es}}}
	}
	const class = "Body Armours"
	mine, weak := s(1000, 400), s(900, 360)
	if compareIn(class, mine, weak).Deficit <= CloseDeficit {
		t.Error("a 10% loss of both ratings was close")
	}
	if profileOf(mine, "Boots").units() != DefenceUnits || profileOf(s(0, 400), class).units() != DefenceUnits {
		t.Error("changed single defences or boots")
	}
	for _, tc := range []struct{ ev, es, want float64 }{
		{60, 747, DefenceUnits}, {1300, 40, DefenceUnits}, {750, 300, 8}, {1000, 300, evasionShieldUnits},
	} {
		if got := profileOf(s(tc.ev, tc.es), class).units(); math.Abs(got-tc.want) > 1e-8 {
			t.Errorf("evasion %.0f, shield %.0f: got %.2f units, want %.2f", tc.ev, tc.es, got, tc.want)
		}
	}
	unique := *mine
	unique.Rarity = "Unique"
	if profileOf(&unique, class).units() != DefenceUnits {
		t.Error("changed unique chest")
	}
	v := &Revaluer{class: class, mine: mine, pm: profileOf(mine, class)}
	for _, x := range []struct{ scale, want float64 }{{1.01, 0.14}, {1.6, DefenceUnits}, {0.5, -DefenceUnits}} {
		h := s(1000*x.scale, 400*x.scale)
		du, _ := v.unitsOf(h)
		if math.Abs(du-x.want) > 1e-8 {
			t.Errorf("rating multiplier %.2f: got %.2f units, want %.2f", x.scale, du, x.want)
		}
	}
}

func TestExactRareCopyWithoutNote(t *testing.T) {
	r, ls := bramblePool(t)
	l := ls[len(ls)-1]
	one := listing{ID: "copy", Amount: l.Amount, Currency: l.Currency, Item: l.Item}
	if !r.matchesCheckedItem(one) {
		t.Fatalf("same combined rolls missed: %v vs %v", r.mine.Mods, one.Item.Mods)
	}
	for name, change := range map[string]func(*ItemSummary){
		"rating":  func(s *ItemSummary) { s.Props[1].Value++ },
		"name":    func(s *ItemSummary) { s.Name = "Another Garb" },
		"unknown": func(s *ItemSummary) { s.Mods[0].StatID = "" },
		"rune":    func(s *ItemSummary) { s.Mods[0].Text = "18% increased Armour, Evasion and Energy Shield" },
		"roll":    func(s *ItemSummary) { s.Mods[len(s.Mods)-1].Value++ },
		"missing": func(s *ItemSummary) { s.Mods = s.Mods[:len(s.Mods)-1] },
	} {
		c, it := one, *one.Item
		it.Props = slices.Clone(it.Props)
		it.Mods = slices.Clone(it.Mods)
		c.Item = &it
		change(&it)
		if r.matchesCheckedItem(c) {
			t.Errorf("accepted mismatched %s", name)
		}
	}
	r.item.Advanced = false
	if r.matchesCheckedItem(one) {
		t.Error("inferred from a plain copy")
	}
	r.item.Advanced = true
	r.item.Note = &parser.PriceNote{Kind: "~price", Amount: one.Amount + 1, Currency: one.Currency}
	if r.matchesCheckedItem(one) {
		t.Error("ignored conflicting price note")
	}
	r.item.Note = nil
	peer := one
	peer.ID = "another"
	left := r.excludeListings([]listing{one, peer})
	if len(left) != 1 || left[0].ID != "another" || r.own == nil || !r.own.Inferred || r.own.ID != "copy" {
		t.Fatal("expected one inferred exclusion")
	}
}
