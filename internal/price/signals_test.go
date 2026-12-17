package price

import (
	"fmt"
	"pricerth/internal/parser"
	"strings"
	"testing"
)

func TestRollGroupsUseIndependentExactMinimums(t *testing.T) {
	r := &Result{Mine: &ItemSummary{BaseType: "Garb", Rarity: "Rare"}, Item: &parser.Item{Class: "Body Armours"}, Filters: []FilterRow{
		{ID: "Energy Shield", property: true, value: 400}, {ID: "Evasion Rating", property: true, value: 900},
	}}
	for i := range 8 {
		it := &ItemSummary{BaseType: "Garb", Rarity: "Rare", Props: []ItemProp{{"Energy Shield", 400}, {"Evasion Rating", 900}}}
		ask := 25.
		if i >= 3 {
			it.Props[i%2].Value--
			ask = 10
		}
		r.Compared = append(r.Compared, Listing{Seller: fmt.Sprint(i), Item: it, Divine: ask, Cmp: &Comparison{}})
	}
	gs := r.RollGroups()
	if len(gs) < 1 || !gs[0].Supported || len(gs[0].Required) != 2 || gs[0].Matches != 3 || gs[0].Other != 10 {
		t.Fatal(gs)
	}
	r.OwnListing = &r.Compared[1]
	r.Compared[2].Seller = "0"
	gs = r.RollGroups()
	for _, g := range gs {
		if g.Supported {
			t.Fatal("counted an own or duplicate", gs)
		}
	}
}
func TestCheaperAsksExplainInputs(t *testing.T) {
	r := Result{Basis: BasisSimilar, Headline: Amount{Value: 10, Unit: UnitDivine}, Compared: []Listing{
		{Divine: 1, Status: ListingOwn}, {Divine: 2, Status: ListingDuplicate}, {Divine: 8, Cmp: &Comparison{Deficit: 2}, Gap: "lower evasion"}, {Divine: 7, Sets: true}, {Divine: 20}}}
	cs := r.CheaperAsks()
	if len(cs) != 3 || !strings.Contains(cs[1].Reason, "duplicate") || !strings.Contains(cs[2].Reason, "lower evasion") {
		t.Fatal(cs)
	}
}
