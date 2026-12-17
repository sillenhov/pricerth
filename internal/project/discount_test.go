package project

import (
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"testing"
	"time"
)

func TestDiscountWatchRequiresBudgetAndSupportingOffers(t *testing.T) {
	store := Store{Dir: t.TempDir()}
	rule := WatchRule{League: "A", Name: "Cap", Offer: &price.OfferRule{Class: "Helmets", Base: "Cap", Rarity: "Rare"}, Quantity: 1, Target: 3, BelowOthers: 25}
	if _, err := store.AddWatch(rule); err != nil {
		t.Fatal(err)
	}
	gear := &price.ItemSummary{BaseType: "Cap", Rarity: "Rare"}
	result := &price.Result{Item: &parser.Item{Class: "Helmets"}, League: "A"}
	for _, s := range []string{"a", "b", "c", "d"} {
		result.Compared = append(result.Compared, price.Listing{Item: gear, Seller: s, Divine: 4})
	}
	check := func(expected bool) Watch {
		t.Helper()
		l, e := store.WatchOffers("A", result, "Helmets", gear, 0.2)
		if e != nil || l.Rules[0].Pending != expected {
			t.Fatal(e, l)
		}
		return l.Rules[0]
	}
	check(false)
	result.Compared[0].Divine = 3
	w := check(true)
	if w.Alert.Price != 3 || w.Alert.Reference != 4 {
		t.Fatal(w)
	}
	store.TakeAlerts()
	result.Compared[3].Seller = ""
	check(false)
	result.Compared[3].Seller = "d"
	check(false)
	next, err := w.WithDrop(20)
	if err != nil || next.Target != 2.4 || next.DropFrom != 3 || next.BelowOthers != 25 || w.Target != 3 {
		t.Fatal(next, err)
	}
	if _, err = store.AddWatch(next); err != nil {
		t.Fatal(err)
	}
}
func TestSavedSearchIsNeverAnExchangeOrGearWatch(t *testing.T) {
	s := Store{Dir: t.TempDir()}
	r := WatchRule{SearchKey: "0123456789abcdef0123456789abcdef", League: "A", Name: "Market", Quantity: 1, Target: 4, DropFrom: 5}
	if r.UsesExchange() {
		t.Fatal("background request")
	}
	if _, err := s.AddWatch(r); err != nil {
		t.Fatal(err)
	}
	l, err := s.WatchOffers("A", nil, "Rings", nil, 2)
	if err != nil || l.Rules[0].Unread {
		t.Fatal(l, err)
	}
	at := time.Now()
	for i := range 2 {
		l, err = s.UpdateWatches([]WatchUpdate{{ID: 1, At: at.Add(time.Duration(i) * time.Minute), Point: WatchPoint{Price: 4, At: at}}})
		if err != nil || len(l.Rules[0].Recent) != 1 || !l.Rules[0].Unread {
			t.Fatal(l, err)
		}
	}
	r.SearchKey = "not a hash"
	if _, err := s.AddWatch(r); err == nil {
		t.Fatal("bad query saved")
	}
}
