package price

import (
	"fmt"
	"pricerth/internal/parser"
	"testing"
)

func TestRevisionHybrid(t *testing.T) {
	item := func(es float64) *ItemSummary {
		return &ItemSummary{BaseType: "Assassin Garb", Rarity: "Rare", Props: []ItemProp{{"Evasion Rating", 1439}, {"Energy Shield", es}}}
	}
	r := &Result{Mine: item(451), Item: &parser.Item{Class: "Body Armours", BaseType: "Assassin Garb", Rarity: parser.RarityRare}, Headline: Amount{3, UnitDivine}, Basis: BasisSimilar, HeadlineSource: SourceTrade}
	r.Filters = filtersFor(r.Item, r.Mine)
	for i, a := range []float64{22, 23, 24, 25, 26, 3, 4, 5} {
		es := 451.
		if i > 4 {
			es = 205
		}
		r.Compared = append(r.Compared, Listing{Seller: fmt.Sprint(i), Item: item(es), Cmp: &Comparison{Deficit: .1}, Divine: a})
	}
	if x := r.StatContrasts(); len(x) != 1 || x[0].Difference != 20 {
		t.Fatal(x)
	}
	copy := *r
	copy.Compared = copy.Compared[:4]
	copy.checkCohort()
	if copy.Revision != nil {
		t.Fatal("thin sample")
	}
	r.checkCohort()
	if r.Revision == nil || r.Revision.Original != 3 || r.Headline.Value < 22 || r.Headline.Value > 24 || r.Confidence != ConfidenceLow || listingPrices(r) != nil {
		t.Fatalf("%+v %+v", r.Revision, r.Cohort())
	}
}
