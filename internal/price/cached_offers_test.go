package price

import (
	"context"
	"testing"
	"time"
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
	if len(got) != 1 || got[0].ID != "ok" || got[0].Divine != 1 {
		t.Fatal("unexpected offers", len(got))
	}
}
