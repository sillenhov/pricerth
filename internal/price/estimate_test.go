package price

import (
	"math"
	"slices"
	"testing"
)

func TestEstimatePrices(t *testing.T) {
	cases := []struct {
		name   string
		prices []float64
		want   estimate
		ok     bool
	}{
		{"empty", nil, estimate{}, false},
		{"zeros ignored", []float64{0, -1}, estimate{}, false},
		{"single", []float64{5}, estimate{Value: 5, Low: 5, High: 5, Used: 1, Kept: 1}, true},
		{"odd median", []float64{3, 1, 2}, estimate{Value: 2, Low: 1, High: 3, Used: 3, Kept: 3}, true},
		{"even median", []float64{4, 1, 2, 3}, estimate{Value: 2.5, Low: 1, High: 4, Used: 4, Kept: 4}, true},
		{
			// Real exalted→divine exchange offers (exalted per divine): two 1:1 bait offers.
			"exchange bait dropped",
			[]float64{1, 1, 70, 78, 79, 80, 80, 140, 140, 200, 5555},
			estimate{Value: 80, Low: 70, High: 5555, Used: 9, Kept: 9, Dropped: 2},
			true,
		},
		{
			// Bait at exactly a third of the median is kept (only "below" is dropped).
			"cut is inclusive",
			[]float64{10, 30, 30, 30, 30},
			estimate{Value: 30, Low: 10, High: 30, Used: 5, Kept: 5},
			true,
		},
		// Bait is only dropped from MinBaitListings (5) priced listings on.
		{"2 listings: none dropped", []float64{50, 1}, estimate{Value: 25.5, Low: 1, High: 50, Used: 2, Kept: 2}, true},
		{"4 listings: none dropped", []float64{60, 1, 50, 40}, estimate{Value: 45, Low: 1, High: 60, Used: 4, Kept: 4}, true},
		{"5 listings: bait dropped", []float64{70, 1, 60, 50, 40}, estimate{Value: 55, Low: 40, High: 70, Used: 4, Kept: 4, Dropped: 1}, true},
		{
			// 25 listings: the reference median uses the cheapest 20 (median 10.5),
			// the estimate the cheapest 10 kept ones.
			"windows",
			[]float64{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 100, 100, 100, 100, 100},
			estimate{Value: 8.5, Low: 4, High: 13, Used: 10, Kept: 22, Dropped: 3},
			true,
		},
	}
	for _, c := range cases {
		got, ok := estimatePrices(c.prices)
		if ok != c.ok || got != c.want {
			t.Errorf("%s: got %+v (%v), want %+v (%v)", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestEstimateInvert(t *testing.T) {
	e, _ := estimatePrices([]float64{1, 1, 70, 78, 79, 80, 80, 140, 140, 200, 5555})
	inv := e.invert()
	if math.Abs(inv.Value-1.0/80) > 1e-12 || math.Abs(inv.Low-1.0/5555) > 1e-12 || math.Abs(inv.High-1.0/70) > 1e-12 {
		t.Fatalf("invert = %+v", inv)
	}
}

func TestConfidenceFor(t *testing.T) {
	for n, want := range map[int]Confidence{0: ConfidenceNone, 1: ConfidenceLow, 2: ConfidenceLow, 3: ConfidenceMedium,
		7: ConfidenceMedium, 8: ConfidenceHigh, 10: ConfidenceHigh} {
		if got := confidenceFor(n); got != want {
			t.Errorf("confidenceFor(%d) = %q, want %q", n, got, want)
		}
	}
}

func sl(value float64, seller string) pricedListing {
	return pricedListing{value: value, raw: listing{Seller: seller}}
}

func TestEstimateOnePerSeller(t *testing.T) {
	ls := []pricedListing{sl(2, "A"), sl(3, "a"), sl(3.5, "B"), sl(4, "C"), sl(5, "D"), sl(6, ""), sl(6, "")}
	est, st, ok := estimateListings(ls)
	if !ok || est.Kept != 6 {
		t.Fatalf("est = %+v ok %v, want Kept 6", est, ok)
	}
	want := []ListingStatus{ListingUsed, ListingDuplicate, ListingUsed, ListingUsed, ListingUsed, ListingUsed, ListingUsed}
	if !slices.Equal(st, want) {
		t.Errorf("status = %v", st)
	}
	// The cheaper listing wins whatever the order.
	_, st, _ = estimateListings([]pricedListing{sl(2, "x"), sl(1, "X")})
	if !slices.Equal(st, []ListingStatus{ListingDuplicate, ListingUsed}) {
		t.Errorf("reversed = %v", st)
	}
}

func TestEstimateStatuses(t *testing.T) {
	// 12 listings, the cheapest is bait: 1 bait, 10 used, 1 above; a zero is unpriced.
	var ls []pricedListing
	for _, v := range []float64{0.1, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 0} {
		ls = append(ls, sl(v, ""))
	}
	_, st, _ := estimateListings(ls)
	count := map[ListingStatus]int{}
	for _, s := range st {
		count[s]++
	}
	if count[ListingBait] != 1 || count[ListingUsed] != 10 || count[ListingAbove] != 1 || count[ListingUnpriced] != 1 ||
		st[0] != ListingBait || st[11] != ListingAbove || st[12] != ListingUnpriced {
		t.Errorf("status = %v", st)
	}
}

func TestEstimateWideSpread(t *testing.T) {
	cases := []struct {
		name   string
		prices []float64
		wide   bool
	}{
		{"wide", []float64{0.88, 1, 2, 3, 4, 7, 9}, true},
		{"tight", []float64{1, 1.2, 1.5, 2, 2, 2.5, 3, 3, 4, 5}, false},
		{"three never wide", []float64{1, 10, 100}, false},
		{"exactly 2 is not wide", []float64{1, 1, 2, 2}, false},
	}
	for _, c := range cases {
		est, ok := estimatePrices(c.prices)
		if !ok || est.Wide != c.wide {
			t.Errorf("%s: Wide = %v, want %v (%+v)", c.name, est.Wide, c.wide, est)
		}
	}
	// 0.88,1,2,3,4,7,9: Q1 = 1.5, Q3 = 5.5.
	w := []float64{0.88, 1, 2, 3, 4, 7, 9}
	if q1, q3 := quantile(w, 0.25), quantile(w, 0.75); !near(q1, 1.5) || !near(q3, 5.5) {
		t.Errorf("quartiles = %v %v", q1, q3)
	}
}

func TestLowerConfidence(t *testing.T) {
	for in, want := range map[Confidence]Confidence{ConfidenceHigh: ConfidenceMedium, ConfidenceMedium: ConfidenceLow, ConfidenceLow: ConfidenceLow, ConfidenceNone: ConfidenceNone} {
		if got := lowerConfidence(in); got != want {
			t.Errorf("lowerConfidence(%q) = %q, want %q", in, got, want)
		}
	}
}
