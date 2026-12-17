package price

import (
	"fmt"
	"pricerth/internal/parser"
	"testing"
)

func TestCohortHybridGuards(t *testing.T) {
	item := func(es float64) *ItemSummary {
		return &ItemSummary{BaseType: "Assassin Garb", Rarity: "Rare", Props: []ItemProp{{"Evasion Rating", 1439}, {"Energy Shield", es}}}
	}
	r := &Result{Mine: item(451), Item: &parser.Item{Class: "Body Armours"}, Basis: BasisSimilar, HeadlineSource: SourceTrade, Headline: Amount{3, UnitDivine}}
	for i, v := range []float64{1, 20, 22, 23, 2, 35, 34, 32, 1} {
		x := 451.
		if i == 4 {
			x = 205
		}
		if i >= 5 {
			x = 540
		}
		r.Compared = append(r.Compared, Listing{Seller: fmt.Sprint(i), Item: item(x), Divine: v, Cmp: &Comparison{}})
	}
	r.Compared[8].Status = ListingDuplicate
	c := r.Cohort()
	if c.Sellers != 3 || c.Median != 22 || c.Unusual != 1 || c.Missing != 1 || c.UpgradeLow != 33 || len(c.Features) != 2 {
		t.Fatal(c)
	}
	r.checkCohort()
	if len(r.Cautions) != 1 || r.Confidence != ConfidenceLow {
		t.Fatal(r.Cautions)
	}
	r.Compared = r.Compared[1:3]
	if r.Cohort().Low > 0 {
		t.Fatal("range from two sellers")
	}
}
func TestCohortDPSAndUses(t *testing.T) {
	s := &ItemSummary{BaseType: "Bow", Rarity: "Rare", Props: []ItemProp{{PropTotalDPS, 500}, {PropPhysicalDPS, 410}}}
	if len(features(s, "Bows")) != 2 {
		t.Fatal(features(s, "Bows"))
	}
	s.Props = nil
	s.Uses = 12
	if a := features(s, "Tablets"); len(a) != 1 || a[0].amount != 12 {
		t.Fatal(a)
	}
}
