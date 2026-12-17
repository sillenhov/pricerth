package project

import (
	"strings"
	"testing"
	"time"
)

func TestListingHistory(t *testing.T) {
	now := time.Now().UTC()
	h := Holding{League: "A", Name: "Orb", Unit: 2, Paid: 1, PaidKnown: true, Quantity: 5, Quoted: now}
	l, e := (Library{}).SetHolding(h)
	if e != nil {
		t.Fatal(e)
	}
	set := func(days int, unit float64) {
		t.Helper()
		l, e = l.ListAt("A", h.Key(), "Upgrade", unit, now.AddDate(0, 0, -days))
		if e != nil {
			t.Fatal(e)
		}
	}
	set(5, 5)
	old := l
	set(2, 3)
	if old.Owned[0].Listing.Latest() != 5 || !strings.Contains(l.Owned[0].ListingAdvice(now), "cut") {
		t.Fatal("history or advice")
	}
	l, e = l.SellHolding("A", h.Key(), 2, 5)
	if e != nil || l.Sales[0].Asking != 6 || l.Sales[0].Spent != 2 || l.Sales[0].Hours < 119 || l.Owned[0].Quantity != 3 {
		t.Fatal(l, e)
	}
	set(1, 2)
	if l.Sales[0].Listing.Latest() != 3 {
		t.Fatal("old ask changed")
	}
	x := l.Liquidity("A", now)[0]
	if x.Sold != 1 || x.Open != 1 || x.Net != 3 || x.Observed != 2 || x.Within48 != 0 || x.UnsoldCost != 3 {
		t.Fatal(x)
	}
	l, e = l.Withdraw("A", h.Key(), now)
	if e != nil {
		t.Fatal(e)
	}
	set(0, 2)
	x = l.Liquidity("A", now)[0]
	if x.Withdrawn != 1 || x.Observed != 2 {
		t.Fatal(x)
	}
	l, e = l.SellHolding("A", h.Key(), 3, 6)
	if e != nil {
		t.Fatal(e)
	}
	x = l.Liquidity("A", now)[0]
	if x.Withdrawn != 1 || x.Open != 0 || x.Observed != 3 || x.Within48 != 1 {
		t.Fatal(x)
	}
	s := Store{Dir: t.TempDir()}
	if err := s.SaveLibrary(&l); err != nil {
		t.Fatal(err)
	}
	loaded, err := s.LoadLibrary()
	if err != nil || len(loaded.Sales[0].Listing.Changes) != 2 {
		t.Fatal(err)
	}
	if len(l.Liquidity("B", now)) != 0 {
		t.Fatal("cross-league")
	}
}
