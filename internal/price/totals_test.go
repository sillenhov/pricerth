package price

import (
	"pricerth/internal/parser"
	"pricerth/internal/trade"
	"testing"
)

func TestPrintedTotals(t *testing.T) {
	it := &parser.Item{Class: "Body Armours", Rarity: parser.RarityRare, Advanced: true, Properties: map[string]float64{"Energy Shield": 400}}
	for _, s := range []string{"+40 to maximum Energy Shield", "+25 to maximum Life", "+10 to Strength and Intelligence", "+8% to all Elemental Resistances", "+20% to Fire and Chaos Resistances"} {
		it.Mods = append(it.Mods, parser.Mod{Text: s, Type: parser.ModExplicit, Header: 1, Affix: parser.AffixPrefix})
	}
	a := CandidateSummary(it, Deps{})
	actual := Totals(a, false)
	for k, v := range (ItemTotals{"Energy Shield": 400, "Open prefixes": 2, "Life": 25, pseudo + "total_life": 45, pseudo + "total_mana": 20, "Fire Resistance": 28, trade.PseudoEleRes: 44, pseudo + "total_chaos_resistance": 20}) {
		if actual[k] != v {
			t.Errorf("%s = %g, want %g", k, actual[k], v)
		}
	}
	if !a.CanNormalize() || Totals(a, true)["Energy Shield"] != 480 {
		t.Fatal("lost 20% defence")
	}
}
func TestTunedTotals(t *testing.T) {
	it, m := ladderHelmet(t, "fire:2", "cold:1")
	r := &runner{mine: mineSummary(it, m)}
	r.opts.Filters = []FilterChoice{{ID: trade.PseudoEleRes, Required: true, Weight: 2}}
	tune, err := r.tune(filtersFor(it, r.mine))
	if err != "" {
		t.Fatal(err)
	}
	v := Totals(r.mine, false)[trade.PseudoEleRes]
	if v == 0 || !r.accepts(r.mine) || r.accepts(&ItemSummary{}) {
		t.Fatal("incorrect total requirement")
	}
	p := trade.BuildQueryAdjusted(it, m, fakeLookup{}, nil, tune)
	for _, q := range []*trade.SearchRequest{p.Search, p.Ladder.Loose().Search} {
		found := false
		for _, f := range q.Query.Stats[0].Filters {
			if f.ID == trade.PseudoEleRes && f.Value != nil && f.Value.Min != nil && *f.Value.Min == v {
				found = true
			}
		}
		if !found {
			t.Fatalf("missing required total %v in %+v", v, q)
		}
	}
}

func TestPrintedDPSAfterSimulation(t *testing.T) {
	it := &parser.Item{Class: "Bows", Rarity: parser.RarityRare, ItemLevel: 82, RuneSockets: 2, EmptyRuneSockets: 1, Properties: map[string]float64{"Physical Damage": 150, "Attacks per Second": 1.5, PropPhysicalDPS: 225, PropTotalDPS: 225}}
	s := CandidateSummary(it, Deps{})
	if !s.SocketContentsKnown || s.OccupiedSockets != 1 || Totals(s, false)[PropTotalDPS] != 225 || Totals(s, true)[PropTotalDPS] != 270 {
		t.Fatal(s)
	}
	for _, ps := range [][]ItemProp{s.Printed, s.Props} {
		counts := map[string]int{}
		for _, p := range ps {
			counts[p.Name]++
		}
		if counts[PropPhysicalDPS] != 1 || counts[PropTotalDPS] != 1 {
			t.Fatal(ps)
		}
	}
	s.Fixed = true
	s.OpenPrefixes = 2
	s.SlotsKnown = true
	if Totals(s, false)["Open prefixes"] != 0 {
		t.Fatal("fixed equipment has usable slots")
	}
}
