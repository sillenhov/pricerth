package project

import "testing"

func TestSaleAccuracy(t *testing.T) {
	var l Library
	for _, v := range []float64{1, 2, 5} {
		l.Sales = append(l.Sales, Sale{League: "A", Class: "Armour", Estimated: v, Received: 2, Features: "evasion + ES"})
	}
	l.Sales = append(l.Sales, Sale{League: "B", Class: "Armour", Estimated: 3, Received: 2})
	for _, dimension := range []string{"Category", "Price", "Rolls"} {
		a := l.Accuracy("A", dimension)
		if len(a) != 1 || a[0].Count != 3 || a[0].Misses != 1 || a[0].Within != 1 || a[0].Bias != 0 || a[0].Error != .5 {
			t.Fatal(a)
		}
	}
}
