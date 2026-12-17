package price

import (
	"fmt"
	"pricerth/internal/parser"
	"testing"
)

func TestPremiumsRequireSeparateCloseSellers(t *testing.T) {
	chest := func(es float64, base string) *ItemSummary {
		return &ItemSummary{BaseType: base, Rarity: "Rare", Props: []ItemProp{{"Evasion Rating", 1400}, {"Energy Shield", es}}}
	}
	r := &Result{Mine: chest(450, "Garb"), Item: &parser.Item{Class: "Body Armours"}}
	for i := range 6 {
		it, ask := chest(450, "Garb"), 22.
		if i < 3 {
			it, ask = chest(385, "Garb"), 9
		}
		r.Compared = append(r.Compared, Listing{Seller: fmt.Sprint(i), Item: it, Divine: ask, Cmp: &Comparison{Deficit: .2}})
	}
	p := r.Premiums()
	if len(p) != 1 || p[0].Median != 22 || p[0].Typical != 9 || !p[0].MatchesGoal(map[string]float64{"Energy Shield": 400}) {
		t.Fatal(p)
	}
	a := r.Compared[0]
	for _, change := range []func(l *Listing){func(l *Listing) { l.Seller = "1" }, func(l *Listing) { l.Stuck = true }, func(l *Listing) { l.Status = ListingOwn }, func(l *Listing) { l.fresh = true }, func(l *Listing) { l.Seller = "" }, func(l *Listing) { l.Cmp = &Comparison{Deficit: 2} }, func(l *Listing) { l.Divine = 45 }} {
		r.Compared[0] = a
		change(&r.Compared[0])
		if p := r.Premiums(); len(p) != 0 {
			t.Fatal(p)
		}
	}
	r.Compared[0] = a
	for i := range 3 {
		r.Compared[i].Item = chest(450, "Robe")
	}
	p = r.Premiums()
	if len(p) != 1 || p[0].Base != "Garb" {
		t.Fatal(p)
	}
}
