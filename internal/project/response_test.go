package project

import (
	"pricerth/internal/parser"
	"testing"
	"time"
)

func TestMarketResponse(t *testing.T) {
	now := time.Now()
	var l Library
	for i := range 11 {
		l.Sales = append(l.Sales, Sale{League: "A", Class: "Body", At: now.Add(-time.Duration(i) * time.Hour), Estimated: 20, Received: 25})
	}
	r := l.MarketResponse("A", "Body", 20, now)
	if r.Factor <= 1 || r.Factor > 1.12 || r.Tested != 5 || r.MarketError <= r.AdjustedError {
		t.Fatal(r)
	}
	if l.MarketResponse("B", "Body", 20, now).Sold != 0 {
		t.Fatal("league")
	}
	for range 3 {
		l.Owned = append(l.Owned, Holding{Item: &parser.Item{Class: "Body"}, League: "A", Listing: &ListingLog{Changes: []AskChange{{now.Add(-100 * time.Hour), 29}, {now.Add(-60 * time.Hour), 20}}}})
	}
	if r = l.MarketResponse("A", "Body", 20, now); r.Factor != 0 || r.Open != 3 || r.Reduced != 3 {
		t.Fatal(r)
	}
}
