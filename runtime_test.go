package main

import (
	"context"
	"fmt"
	"testing"
	"time"

	"pricerth/config"
	"pricerth/internal/price"
	"pricerth/internal/ui"
)

func TestResidentDataAndQuoteIsolation(t *testing.T) {
	r := newCheckRuntime()
	d := r.dataFor("dir", "agent")
	if d != r.dataFor("dir", "agent") {
		t.Fatal("index evicted between checks")
	}
	d.born = d.born.Add(-2 * time.Hour)
	if d == r.dataFor("dir", "agent") {
		t.Fatal("stale data reused")
	}
	if r.dataFor("dir", "agent") == r.dataFor("dir", "changed") {
		t.Fatal("agent ignored")
	}
	cfg := config.Default()
	opts := price.Options{League: "A"}
	key := recentKey("test", cfg, opts)
	res := &price.Result{Headline: price.Amount{Value: 2, Unit: price.UnitDivine}, Basis: price.BasisSimilar}
	r.remember(key, res)
	if q := r.recall(key); q.Amount.Value != 2 || q.At.IsZero() {
		t.Fatal(q)
	}
	for _, k := range [][32]byte{recentKey("test + note", cfg, opts), recentKey("test", cfg, price.Options{League: "B"}), recentKey("test", &config.Config{Unit: "chaos"}, opts)} {
		if !r.recall(k).At.IsZero() {
			t.Fatal("crossed checks")
		}
	}
	res.Cautions = []string{"thin"}
	r.remember(key, res)
	if !r.recall(key).At.IsZero() {
		t.Fatal("caution reused")
	}
	res.Cautions = nil
	for n := range 66 {
		r.remember(recentKey(fmt.Sprint(n), cfg, opts), res)
	}
	if len(r.recent) != 64 {
		t.Fatal("unbounded quotes")
	}
	r.recent[key] = ui.RecentQuote{At: time.Now().Add(-price.ResultTTL)}
	if !r.recall(key).At.IsZero() {
		t.Fatal("expired quote")
	}
}

func TestCheckRuntimeRetainsIndependentContexts(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	r := newCheckRuntime()
	for _, s := range []string{"garbage", "Item Class: Quest Items\nRarity: Quest\nOrigin Spark\n--------\n"} {
		var c ui.Check
		ctx, cancel := context.WithCancel(context.Background())
		r.check(ctx, s, func(got ui.Check) { c = got })
		if s == "garbage" {
			if c.Err == nil {
				t.Fatal("expected parse error")
			}
		} else if c.Item == nil || c.Final == nil || !(<-c.Final).Untradeable {
			t.Fatal("quest check failed")
		}
		cancel()
	}
}
