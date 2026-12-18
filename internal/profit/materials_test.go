package profit

import (
	"context"
	"errors"
	"testing"
	"time"

	"pricerth/internal/gamedata"
	"pricerth/internal/price"
	"pricerth/internal/watch"
)

func TestProfitMaterials(t *testing.T) {
	m := newMaterials("Test", price.Rates{ExaltedPerDivine: 200}, gamedata.New(t.TempDir()), false)
	calls := map[string]int{}
	m.read = func(_ context.Context, league, category, _ string) ([]watch.Quote, error) {
		calls[category]++
		if category == "Runes" {
			return nil, errors.New("stale")
		}
		return []watch.Quote{{Name: "Armourer's Scrap", Unit: .01, At: time.Now()}, {Name: "Artificer's Orb", Unit: .02, At: time.Now()}, {Name: "Perfect Exalted Orb", Unit: 2}}, nil
	}
	for name, want := range map[string]float64{"Exalted Orb": .005, "Armourer's Scrap": .01, "Artificer's Orb": .02, "Perfect Exalted Orb": 0, "Lesser Iron Rune": 0, "Greater Iron Rune": 0} {
		v, ok := m.lookup(t.Context(), name)
		if ok != (want > 0) || v != want {
			t.Errorf("%s = %v, %v", name, v, ok)
		}
	}
	if calls["Currency"] != 1 || calls["Runes"] != 1 || len(calls) != 2 {
		t.Fatal(calls)
	}
	m.disabled = true
	if _, ok := m.lookup(t.Context(), "Artificer's Orb"); ok {
		t.Fatal("disabled prices")
	}
}

func TestProfitStaleConversion(t *testing.T) {
	now := time.Now()
	p := Local{Now: now, League: "Test", Rates: price.Rates{ExaltedPerDivine: 100}, Check: &price.Result{League: "Test", EstimatedAt: now, StaleRates: true, Compared: []price.Listing{
		{Amount: 50, Currency: "exalted", Divine: 75, Observed: now.Add(-time.Minute)},
		{Amount: 50, Currency: "chaos", Divine: 50},
		{Amount: 4, Currency: "divine", Divine: 4},
	}}}
	offers, e := p.Offers(t.Context(), Default())
	if e != nil || len(offers) != 3 || offers[0].Origin != "Price check" || offers[0].Listing.Divine != .5 || offers[1].Listing.Divine != 0 || offers[2].Listing.Divine != 4 || !offers[0].Seen.Equal(now.Add(-time.Minute)) {
		t.Fatal(e, offers)
	}
}
