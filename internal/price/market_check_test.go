package price

import (
	"context"
	"pricerth/internal/trade"
	"slices"
	"testing"
)

func TestMarketCheckIndependent(t *testing.T) {
	ctx := context.Background()
	api, deps, res, _ := revalueRun(t, 2)
	rv, err := NewRevaluer(ctx, res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	rv.pool[0].Seller = trade.SellerKey("existing")
	api.mu.Lock()
	api.sellers = []string{"a", "b", "d", "D", "e", "f", "", "existing"}
	for i := 3; i <= 8; i++ {
		x := likeMine()
		x["explicitMods"].([]any)[1].(map[string]any)["description"] = "+40% to Fire Resistance"
		if i == 6 {
			x["baseType"] = "Other"
		}
		api.prices = append(api.prices, div(float64(i)))
		api.items = append(api.items, x)
	}
	api.mu.Unlock()
	n := api.count("search")
	for range 2 {
		asks, err := rv.OutcomeAsks(ctx, withFire(res.Item, 40), nil)
		if err != nil || !slices.Equal(asks, []float64{3, 5}) {
			t.Fatalf("asks %v err %v", asks, err)
		}
	}
	if api.count("search") != n+1 || rv.searches != 1 {
		t.Fatal("cache or budget bypassed")
	}
	if _, n, _, _, _ := rv.Model(); n != 2 {
		t.Fatal("check entered training pool")
	}
}

func TestMarketCheckLimitedAndCancelled(t *testing.T) {
	api, deps, res, _ := revalueRun(t, 4)
	ctx := context.Background()
	rv, err := NewRevaluer(ctx, res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	before := api.count("search")
	rv.searches = MaxAdviceSearches
	if _, err = rv.OutcomeAsks(ctx, withFire(res.Item, 40), nil); err != ErrAdviceBudget {
		t.Fatalf("budget %v", err)
	}
	rv.searches = 0
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = rv.OutcomeAsks(ctx, withFire(res.Item, 40), nil); err != context.Canceled {
		t.Fatalf("cancel %v", err)
	}
	if api.count("search") != before || rv.searches != 0 {
		t.Fatal("unexpected trade search")
	}
}
