package price

import (
	"fmt"
	"pricerth/internal/parser"
	"testing"
)

func TestStandoutsRequireDistinctSellers(t *testing.T) {
	chest := func(ev, es float64) *ItemSummary {
		return &ItemSummary{BaseType: "Garb", Rarity: "Rare", Props: []ItemProp{{"Evasion Rating", ev}, {"Energy Shield", es}}}
	}
	r := &Result{Mine: chest(1400, 450), Item: &parser.Item{Class: "Body Armours"}}
	for i := range 10 {
		x := chest(1400, 320)
		if i < 4 {
			x = chest(1050, 440)
		}
		r.Compared = append(r.Compared, Listing{Seller: fmt.Sprint(i), Item: x, Divine: 5, Cmp: &Comparison{Deficit: 2}})
	}
	a := r.Standouts()
	if len(a.Rolls) != 1 || a.Rolls[0].Below != 10 || a.Rolls[0].Name != "energy shield" || a.Pair[0] == "" || a.Both != 0 {
		t.Fatal(a)
	}
	r.Compared[0].Item = chest(1400, 450)
	r.Compared[1].Item = chest(1400, 450)
	if b := r.Standouts(); b.Pair[0] != "" || len(b.Rolls) > 0 {
		t.Fatal(b)
	}
	r.Compared[1].Seller = "0"
	r.Compared[2].Item = chest(1400, 0)
	r.Compared[3].Seller = "own"
	r.OwnListing = &Listing{Seller: "OWN"}
	r.Compared[4].Status = ListingBait
	r.Compared[5].fresh = true
	r.Compared[6].Stuck = true
	r.Compared[7].Item.BaseType = "Other"
	if b := r.Standouts(); b.Sellers != 4 || b.Pair[0] != "" || len(b.Rolls) > 0 {
		t.Fatal(b)
	}
}
