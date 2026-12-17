package price

import "testing"

func TestRelaxationsByIndependentSeller(t *testing.T) {
	rows := []FilterRow{{ID: "base", base: "Garb"}, {ID: "Energy Shield", property: true, value: 451}}
	c := []FilterChoice{{ID: "base", Required: true}, {ID: "Energy Shield", Required: true}}
	l := func(s, b string, x float64) Listing {
		return Listing{Seller: s, Divine: 8, Item: &ItemSummary{BaseType: b, Props: []ItemProp{{Name: "Energy Shield", Value: x}}}}
	}
	mine := l("me", "Garb", 1)
	mine.Status = ListingOwn
	r := &Result{Compared: []Listing{mine, l("one", "Garb", 451), l("One", "Garb", 380), l("two", "Garb", 410), l("TWO", "Garb", 430), l("both", "Other", 400), l("three", "Other", 500)}}
	got := r.Relaxations(rows, c)
	if got["base"] != 1 || got["Energy Shield"] != 1 {
		t.Fatal(got)
	}
}
