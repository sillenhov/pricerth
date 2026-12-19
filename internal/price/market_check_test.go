package price

import (
	"context"
	"pricerth/internal/trade"
	"slices"
	"testing"
	"time"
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

func TestPreparationPreviewSharesBudgetAndPreservesModel(t *testing.T) {
	ctx := t.Context()
	api, deps, res, _ := revalueRun(t, 4)
	rv, err := NewRevaluer(ctx, res, opts(), deps)
	if err != nil {
		t.Fatal(err)
	}
	before := rv.Value(res.Item)
	api.mu.Lock()
	api.sellers = []string{"a", "b", "c", "d"}
	api.mu.Unlock()
	n := api.count("search")
	changed := withFire(res.Item, 40)
	for range 2 {
		p, err := rv.PreviewPreparation(ctx, changed)
		if err != nil || p.Value <= 0 || p.Sellers != 4 || p.Like == 0 {
			t.Fatalf("preview %+v err %v", p, err)
		}
	}
	if sent := api.count("search") - n; sent < 1 || sent > 2 || sent != rv.searches {
		t.Fatal("cache or budget bypassed", sent, rv.searches)
	}
	if rv.Value(res.Item) != before || len(rv.pool) != 4 {
		t.Fatal("preview modified the checked pool")
	}
	rv.searches = MaxAdviceSearches
	if _, err := rv.PreviewPreparation(ctx, withFire(res.Item, 63)); err != ErrAdviceBudget {
		t.Fatal("preview bypassed budget", err)
	}
	rv.r.opts.Filters = []FilterChoice{{}}
	if p, err := rv.PreviewPreparation(ctx, changed); err != nil || p.Value != 0 {
		t.Fatal("preview should not ignore user filters", err, p)
	}
}

func TestPreviewIndependentSellers(t *testing.T) {
	mine := mineSummaryWith(keyedMine(), keyedMatcher, nil)
	var ls []listing
	for i, seller := range []string{"mine", "one", "ONE", "two", "", "three"} {
		ls = append(ls, listing{ID: string(rune('a' + i)), Item: mine, Seller: seller, Amount: 3, Currency: "divine"})
	}
	if p := previewAsks(mine, ls[:5], "Mine", Rates{}, time.Time{}); p.Value != 0 {
		t.Fatal("not enough sellers", p)
	}
	ls = append(ls, ls[5])
	if p := previewAsks(mine, ls, "Mine", Rates{}, time.Time{}); p.Value != 3 || p.Sellers != 3 {
		t.Fatalf("%+v", p)
	}
}
