package price

import (
	"context"
	"testing"
	"time"

	"pricerth/internal/parser"
	"pricerth/internal/sources"
	"pricerth/internal/trade"
)

func TestProfitCacheIsolation(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	c := newResultCache(dir, nil)
	s := &ItemSummary{Class: "Helmets", BaseType: "Archon Crown"}
	for key, league := range map[string]string{"ok": "A", "other": "B", "old": "A", "own": "A"} {
		saved := now
		if key == "old" {
			saved = saved.Add(-ResultTTL)
		}
		c.put(key, &queryResult{League: league, Saved: saved, Listings: []listing{{ID: key, Item: s, Seller: key, Amount: 3, Currency: "exalted", Checked: key == "own"}}})
	}
	got := CachedOffers(context.Background(), dir, "A", "Helmets", "", now, Rates{ExaltedPerDivine: 3})
	if len(got) != 1 || got[0].ID != "ok" || got[0].Divine != 1 || !got[0].Observed.Equal(now) {
		t.Fatal("unexpected offers", len(got))
	}
}

func TestProfitRefresh(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	c := newResultCache(dir, nil)
	c.put("query", &queryResult{Saved: now.Add(-time.Second)})
	if c.get("query") == nil {
		t.Fatal("missing ordinary cache hit")
	}
	c.after = now
	if c.get("query") != nil {
		t.Fatal("old result reused for purchase check")
	}
	c.put("query", &queryResult{Saved: time.Now()})
	if c.get("query") == nil {
		t.Fatal("refresh should share newer requests")
	}
}

func TestCachedGemAskUsesOnlyMatchingFreshSearch(t *testing.T) {
	dir := t.TempDir()
	cache := newResultCache(dir, nil)
	const name = "Repulsion"
	it := &parser.Item{Class: "Skill Gems", Rarity: parser.RarityGem, BaseType: name, GemLevel: 20}
	key := cacheKey("search", "A", trade.BuildQuery(it, nil, nil).Search)
	summary := &ItemSummary{Class: it.Class, BaseType: name, GemLevel: 20}
	q := &queryResult{League: "A", Saved: time.Now(), Listings: []listing{
		{Amount: 2, Currency: "regal", Item: summary},
		{Amount: 4, Currency: "exalted", Item: summary},
		{Amount: 1, Currency: "divine", Item: summary, Checked: true},
		{Amount: 1, Currency: "divine", Item: &ItemSummary{BaseType: name, GemLevel: 18}},
		{Amount: 1, Currency: "divine", Item: &ItemSummary{BaseType: name, Corrupted: true}},
		{Amount: 1, Currency: "divine", Item: &ItemSummary{BaseType: "Skyfall"}},
	}}
	cache.put(key, q)
	never := func() *sources.Rates { t.Error("resolved rates for a cache miss"); return nil }
	if CachedGemAsk(dir, "A", name, 0, never) != 0 || CachedGemAsk(dir, "B", name, 20, never) != 0 || CachedGemAsk(dir, "A", "Skyfall", 20, never) != 0 {
		t.Fatal("used the wrong cache entry")
	}
	r := &sources.Rates{ExaltedPerDivine: 200, Values: map[string]float64{"regal": .005}}
	rates := func() *sources.Rates { return r }
	if got := CachedGemAsk(dir, "A", name, 20, rates); got != .015 {
		t.Fatal(got)
	}
	r.Stale = true
	if got := CachedGemAsk(dir, "A", name, 20, rates); got != 0 {
		t.Fatal("used stale rates", got)
	}
	q.Saved = time.Now().Add(-2 * ResultTTL)
	cache.put(key, q)
	if got := CachedGemAsk(dir, "A", name, 20, never); got != 0 {
		t.Fatal("used stale search", got)
	}
}
