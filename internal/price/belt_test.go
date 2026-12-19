package price

import (
	"strings"
	"testing"

	"pricerth/internal/parser"
	"pricerth/internal/stats"
	"pricerth/internal/trade"
)

func TestBeltComparisonUsesActualCharmSlots(t *testing.T) {
	ix, err := stats.LoadFile("../gamedata/testdata/stats.json")
	if err != nil {
		t.Fatal(err)
	}
	belt := &parser.Item{Class: "Belts", Rarity: parser.RarityRare, BaseType: "Heavy Belt"}
	belt.Mods = []parser.Mod{{Type: parser.ModImplicit, Text: "Has 2 Charm Slots"}}
	two := mineSummary(belt, ix)
	belt.Mods[0].Text = "Has 3 Charm Slots"
	three := mineSummary(belt, ix)
	if Compare(two, three).Surplus <= 0 || Compare(three, two).Deficit <= 0 {
		t.Fatal("two and three slots share a search but should compare differently")
	}
}

func TestUniqueBeltPrefersSlotMatchAndFlagsMixedPrices(t *testing.T) {
	item := &parser.Item{Class: "Belts", Rarity: parser.RarityUnique, Name: "Headhunter", BaseType: "Heavy Belt", Mods: []parser.Mod{{Type: parser.ModImplicit, Text: "Has 2 Charm Slots"}}}
	r := &runner{item: item, plan: trade.BuildQuery(item, nil, nil), rates: &rateResolver{}, beltSlots: trade.BeltCharmSlots(item)}
	matched := outcome{res: SourceResult{Source: SourceTrade, Estimate: Amount{Value: 9, Unit: UnitDivine}, Listings: 1, Confidence: ConfidenceLow}, basis: BasisAsks}
	for _, source := range []string{SourceScout, SourceNinja} {
		mixed := outcome{res: SourceResult{Source: source, Estimate: Amount{Value: 3, Unit: UnitDivine}, Listings: 100, Confidence: ConfidenceHigh}}
		res := &Result{Item: item}
		r.combine(res, []outcome{mixed, matched})
		if res.HeadlineSource != SourceTrade || res.Headline != matched.res.Estimate {
			t.Fatalf("lost slot-matched quote to %s", source)
		}
		res = &Result{Item: item}
		r.combine(res, []outcome{mixed})
		if res.HeadlineSource != source || res.Confidence != ConfidenceLow || !strings.Contains(strings.Join(res.Cautions, " "), "charm slot") || res.BoundKind != BoundNone {
			t.Errorf("unmarked mixed fallback: %s %s %v", res.HeadlineSource, res.Confidence, res.Cautions)
		}
	}
}
