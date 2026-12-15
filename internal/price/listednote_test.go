package price

import (
	"reflect"
	"testing"
)

func pl(value, amount float64, currency string) pricedListing {
	return pricedListing{value: value, raw: listing{Amount: amount, Currency: currency}}
}

func TestWindowListings(t *testing.T) {
	// Unsorted input with one bait listing (0.001) and thirteen real ones.
	ls := []pricedListing{pl(9, 150, "chaos"), pl(0.001, 1, "wisdom")}
	for i := 21; i >= 10; i-- {
		ls = append(ls, pl(float64(i), float64(i), "divine"))
	}
	est, status, _ := estimateListings(ls)
	win := usedListings(ls, status)
	if est.Dropped != 1 || est.Used != 10 || len(win) != 10 {
		t.Fatalf("dropped %d used %d window %d", est.Dropped, est.Used, len(win))
	}
	want := []listing{{Amount: 150, Currency: "chaos"}, {Amount: 10, Currency: "divine"}, {Amount: 11, Currency: "divine"}, {Amount: 12, Currency: "divine"}, {Amount: 13, Currency: "divine"},
		{Amount: 14, Currency: "divine"}, {Amount: 15, Currency: "divine"}, {Amount: 16, Currency: "divine"}, {Amount: 17, Currency: "divine"}, {Amount: 18, Currency: "divine"}}
	if !reflect.DeepEqual(win, want) {
		t.Errorf("window = %v", win)
	}
}

func TestMostlyListedNote(t *testing.T) {
	r := &runner{game: fakeLookup{}}
	rep := func(n int, l listing) []listing {
		out := make([]listing, n)
		for i := range out {
			out[i] = l
		}
		return out
	}
	for _, c := range []struct {
		name string
		win  []listing
		unit Unit
		want string
	}{
		{"floor price in alch", rep(10, listing{Amount: 1, Currency: "alch"}), UnitExalted, "mostly listed at 1 Orb of Alchemy"},
		{"range in chaos (60%)", append([]listing{{Amount: 8, Currency: "chaos"}, {Amount: 9, Currency: "chaos"}, {Amount: 10, Currency: "chaos"}}, listing{Amount: 2, Currency: "exalted"}, listing{Amount: 3, Currency: "exalted"}),
			UnitDivine, "mostly listed at 8–10 Chaos Orb"},
		{"exalted listings, divine headline", []listing{{Amount: 60, Currency: "exalted"}, {Amount: 62.5, Currency: "exalted"}, {Amount: 1, Currency: "divine"}}, UnitDivine,
			"mostly listed at 60–62.5 Exalted Orb"},
		{"same as headline unit", rep(10, listing{Amount: 40, Currency: "exalted"}), UnitExalted, ""},
		{"alias of headline unit", rep(3, listing{Amount: 2, Currency: "div"}), UnitDivine, ""},
		{"below 60%", append(rep(5, listing{Amount: 8, Currency: "chaos"}), rep(5, listing{Amount: 1, Currency: "divine"})...), UnitDivine, ""},
		{"unknown name falls back to id", rep(3, listing{Amount: 2, Currency: "mystery-orb"}), UnitDivine, "mostly listed at 2 mystery-orb"},
		{"small amounts", []listing{{Amount: 0.05, Currency: "divine"}, {Amount: 0.25, Currency: "divine"}}, UnitExalted, "mostly listed at 0.05–0.25 Divine Orb"},
		{"empty window", nil, UnitDivine, ""},
	} {
		if got := r.mostlyListedNote(c.win, c.unit); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestPlainNumber(t *testing.T) {
	for v, want := range map[float64]string{1: "1", 8: "8", 2.5: "2.5", 12.25: "12.25", 1.005: "1", 150: "150", 1234.6: "1235", 0.05: "0.05", 0.0125: "0.0125"} {
		if got := plainNumber(v); got != want {
			t.Errorf("plainNumber(%v) = %q, want %q", v, got, want)
		}
	}
}
