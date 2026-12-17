package price

import (
	"testing"
	"time"
)

func TestLinkedMarketMovementAndPeerPrivacy(t *testing.T) {
	dir := t.TempDir()
	at := time.Unix(1800000000, 0)
	r := historicalResult()
	r.Compared = []Listing{{ID: "a", Seller: "x", Divine: 4, Status: ListingUsed, Cmp: &Comparison{}}, {ID: "b", Seller: "y", Divine: 6, Status: ListingUsed, Cmp: &Comparison{}}}
	q := &queryResult{Listings: []listing{{ID: "a"}, {ID: "b"}}}
	s := marketSnapshot{cacheKey("search", r.League, "query"), q}
	for i := range 3 {
		q.Saved = at.Add(time.Duration(i) * time.Hour)
		if i == 2 {
			r.Confidence = ConfidenceLow
		}
		if err := recordSnapshots(r, dir, q.Saved, 30, s); err != nil {
			t.Fatal(err)
		}
		r.Compared[0].Divine += 2
	}
	for _, name := range []string{"sibling", "low", "otherleague", "otherlevel", "corrupt", "filtered", "otherbase"} {
		other := historicalResult()
		other.Item.Name = name
		switch name {
		case "low":
			other.Confidence = ConfidenceLow
		case "otherleague":
			other.League = "y"
		case "otherlevel":
			other.Item.ItemLevel = 70
		case "corrupt":
			other.Item.Corrupted = true
		case "filtered":
			other.filterChoices = []FilterChoice{{ID: "x", Weight: 2}}
		case "otherbase":
			other.Item.BaseType = "Other"
		}
		for i := range 2 {
			other.Headline.Value += 5
			if err := recordHistory(other, dir, at.Add(time.Duration(i)*time.Hour)); err != nil {
				t.Fatal(err)
			}
		}
	}
	got, err := historicalResult().Trends(dir, q.Saved, 1)
	if err != nil || len(got.Estimates) != 3 || len(got.Peers) != 1 || got.Peers[0].Divine != 1.5 || got.Estimates[0].Confidence != ConfidenceLow || got.Estimates[0].Support != 2 {
		t.Fatal(err, got)
	}
	if a, b, ok := got.PairedAsks(); !ok || a.Divine != 5 || b.Divine != 7 {
		t.Fatal(a, b, ok)
	}
	if x := got.SearchReference(); x.Count != 3 || x.Median != 6 || x.TypicalMove <= 0 {
		t.Fatal(x)
	}
	if x, ok := r.SearchObservation(got.Query); !ok || x.Divine != 7 {
		t.Fatal(x, ok)
	}
	if _, ok := r.SearchObservation("other"); ok {
		t.Fatal("crossed searches")
	}
	got.Asks = append([]TrendPoint{{At: q.Saved.Add(5 * time.Minute), Sellers: 4, Divine: 12}}, got.Asks...)
	if x := got.SearchReference(); x.Count != 3 || x.Median != 6 {
		t.Fatal("tight repeat", x)
	}
	got.Estimates[0].query = "other"
	if _, _, ok := got.PairedAsks(); ok {
		t.Fatal("explained unrelated movements")
	}
}

func TestDealIndependentEligibleSellers(t *testing.T) {
	r := historicalResult()
	rule := OfferRule{Class: r.Item.Class, Base: r.Item.BaseType, Rarity: "Rare"}
	good := &ItemSummary{BaseType: rule.Base, Rarity: rule.Rarity}
	r.OwnListing = &Listing{ID: "mine", Seller: "same"}
	r.Compared = []Listing{{Seller: "a", Divine: 2, Item: good}, {Seller: "A", Divine: 5, Item: good}, {Seller: "b", Divine: 3, Item: good}, {Seller: "c", Divine: 4, Item: good}, {Seller: "SAME", Divine: .5, Item: good}, {Seller: "", Divine: .1, Item: good}, {Seller: "d", Divine: .7, Item: good, Status: ListingBait}}
	if a, _ := rule.Deal(r, nil); a != 0 {
		t.Fatal("weak evidence")
	}
	r.Compared = append(r.Compared, Listing{Seller: "d", Divine: 5, Item: good})
	if a, b := rule.Deal(r, nil); a != 2 || b != 4 {
		t.Fatal(a, b)
	}
	if a, _ := rule.Deal(r, func(*ItemSummary) bool { return false }); a != 0 {
		t.Fatal("upgrade rule ignored")
	}
	r.Compared[7].Divine = 1000
	if a, _ := rule.Deal(r, nil); a != 0 {
		t.Fatal("unstable comparison")
	}
}
