package main

import (
	"context"
	"errors"
	"testing"

	"pricerth/internal/htc"
	"pricerth/internal/parser"
	"pricerth/internal/price"
)

func TestTargetsFor(t *testing.T) {
	it := parseFile(t, "internal/craft/testdata/items/magic_tiara.txt")
	loaded := false
	c := newCrafter(price.Options{DisableNinja: true}, nil, func() (*htc.Engine, error) { loaded = true; return testEngine(t), nil })
	for _, p := range []*parser.Item{nil, {Rarity: parser.RarityRare, Mirrored: true}, {Rarity: parser.RarityRare, Corrupted: true}, {Rarity: parser.RarityRare, Sanctified: true}, {Rarity: parser.RarityRare, TwiceCorrupted: true}, {Rarity: parser.RarityUnique}} {
		if targetsFor(p, c) != nil {
			t.Fatal("offered ordinary modifier changes for locked or unsupported item")
		}
	}
	plan := targetsFor(it, c)
	if plan == nil || targetsFor(it, nil) != nil || loaded {
		t.Fatal("wrong eligibility or loaded eagerly")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := plan(ctx, &price.Result{Item: it}); !errors.Is(err, context.Canceled) || loaded {
		t.Fatal("did not cancel")
	}
	if _, err := plan(context.Background(), nil); err == nil || loaded {
		t.Fatal("no result")
	}
	p, err := plan(context.Background(), &price.Result{Item: it})
	if err != nil || !loaded || len(p.Mods()) == 0 {
		t.Fatalf("no modifier pool without valuation: %v", err)
	}
}
