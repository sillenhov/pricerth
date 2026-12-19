package price

import (
	"fmt"
	"testing"
	"time"
)

func TestIndependentPriceEvidence(t *testing.T) {
	for _, tt := range []struct {
		name string
		asks []float64
		one  bool
		want Confidence
	}{
		{"agreement", []float64{2, 2, 2, 2, 2, 2, 2, 100}, false, ConfidenceHigh},
		{"divided", []float64{2, 2, 2, 2, 9, 9, 9, 9}, false, ConfidenceMedium},
		{"wide but smaller", []float64{2, 2, 20, 20}, false, ConfidenceLow},
		{"repeated seller", []float64{2, 2, 2, 2, 2, 2, 2, 2}, true, ConfidenceLow},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var ls []Listing
			for i, a := range tt.asks {
				s := fmt.Sprint(i)
				if tt.one {
					s = "one"
				}
				ls = append(ls, Listing{Divine: a, Seller: s, Cmp: &Comparison{}})
			}
			e := estimatePoolWith(ls, "Rings", time.Time{}, defaultParams())
			if e.Value != 2 || e.Confidence != tt.want {
				t.Errorf("%+v", e)
			}
		})
	}
}

func TestFreshOutlierCannotTrainSlope(t *testing.T) {
	var ls []Listing
	for i := range 8 {
		l := cl(1+float64(i), .1, .2, 2*time.Hour)
		l.Cmp.Units = float64(i)
		ls = append(ls, l)
	}
	want := pool(ls)
	outlier := cl(.01, .1, .2, time.Minute)
	outlier.Cmp.Units = 50
	ls = append(ls, outlier)
	e := pool(ls)
	if e.Fresh != 1 || e.Slope != want.Slope || e.Value != want.Value || e.N != want.N || !ls[len(ls)-1].fresh {
		t.Fatalf("outlier influenced slope %v -> %v, price %v -> %v", want.Slope, e.Slope, want.Value, e.Value)
	}
}

func TestWideEquipmentRange(t *testing.T) {
	result := Result{Mine: &ItemSummary{Rarity: "Rare", Class: "Body Armours"}, HeadlineSource: SourceTrade, Headline: Amount{7, UnitDivine}, Basis: BasisSimilar, Low: Amount{4.16, UnitDivine}, High: Amount{9.17, UnitDivine}, Confidence: ConfidenceHigh}
	result.checkRange()
	if !result.WideEquipmentRange() || result.Confidence != ConfidenceMedium || result.Headline.Value != 7 {
		t.Fatalf("%+v", result)
	}
	result.Confidence = ConfidenceLow
	result.checkRange()
	if result.Confidence != ConfidenceLow {
		t.Fatal("stronger than before")
	}
	result.Basis = BasisAbove
	if result.WideEquipmentRange() {
		t.Fatal("bound shown as a range")
	}
	result.Basis = BasisSimilar
	result.High = Amount{8, UnitDivine}
	if result.WideEquipmentRange() {
		t.Fatal("within tolerance")
	}
}
