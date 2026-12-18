package main

import (
	"context"
	"fmt"
	"pricerth/config"
	"pricerth/internal/gamedata"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/practice"
	"pricerth/internal/price"
	"pricerth/internal/ui"
)

// No configuration, project directory, game capture or trade client
// is involved. Both crafting tools use the normal embedded modifier pool.
func practiceCheck() ui.Check {
	it, err := practice.Tiara()
	if err != nil {
		return ui.Check{Err: err}
	}
	const league = "Offline example"
	summary := func(res int) *price.ItemSummary {
		return &price.ItemSummary{BaseType: "Ancestral Tiara", Rarity: "Magic", ItemLevel: 82, Mods: []price.ItemMod{
			{Domain: "explicit", StatID: "explicit.practice_es", Text: "96% increased Energy Shield", Value: 96, Tier: "P1"},
			{Domain: "explicit", StatID: "explicit.practice_lightning", Text: fmt.Sprintf("+%d%% to Lightning Resistance", res), Value: float64(res), Tier: "S2"},
		}}
	}
	examples := func(require bool) *price.Result {
		r := &price.Result{Item: it, Mine: summary(37), League: league, Basis: price.BasisSimilar, Confidence: price.ConfidenceLow, ConfidenceReason: "Small practice sample", Rates: practice.Rates, Filters: []price.FilterRow{{ID: "lightning", Label: "Lightning Resistance · 37%", LockOnly: true}}}
		for i, res := range []int{36, 37, 40} {
			if require && res < 37 {
				continue
			}
			ex := float64(2 + i)
			diff := "Same Lightning Resistance"
			if res != 37 {
				diff = fmt.Sprintf("%+d%% Lightning Resistance", res-37)
			}
			r.Compared = append(r.Compared, price.Listing{Amount: ex, Currency: "exalted", Divine: ex / r.Rates.ExaltedPerDivine, Seller: fmt.Sprintf("example-%d", i), Status: price.ListingUsed, Standing: price.StandingSame, Item: summary(res), Cmp: &price.Comparison{}, Gap: diff})
		}
		r.Like, r.Listings = len(r.Compared), len(r.Compared)
		r.Headline = price.Amount{Value: r.Compared[0].Amount, Unit: price.UnitExalted}
		return r
	}
	opts := ui.Options{Icons: gamedata.CachedIcons(config.CacheDir()), League: league, Practice: true, NoHistory: true, Workspace: "Valuation", TargetBudget: 3}
	opts.Reprice = func(ctx context.Context, choices []price.FilterChoice) *price.Result {
		if ctx.Err() != nil {
			return nil
		}
		for _, c := range choices {
			if c.ID == "lightning" && c.Required {
				return examples(true)
			}
		}
		return examples(false)
	}
	inputs := func(r *price.Result) (craft.Inputs, error) {
		engine, e := htc.New()
		if e != nil {
			return craft.Inputs{}, e
		}
		quote, _ := r.Rates.ToDivine(r.Headline)
		return craft.Inputs{Item: it, Engine: engine, HeadlineDivine: quote, CurrencyCost: practice.CurrencyCost, BudgetDivine: 3, Plan: true}, nil
	}
	opts.Targets = func(ctx context.Context, r *price.Result) (ui.TargetBackend, error) {
		in, e := inputs(r)
		if e != nil {
			return nil, e
		}
		return craft.NewTargetPlanner(ctx, in)
	}
	opts.Crafts = func(ctx context.Context, r *price.Result, report func(ui.CraftStatus)) ui.CraftAdvice {
		if in, e := inputs(r); e == nil {
			if advice, e := craft.Advise(ctx, in); e == nil && advice != nil {
				return renderAdvice(advice, r)
			}
		}
		return ui.CraftAdvice{Retry: true, Lines: []ui.CraftLine{{Kind: ui.CraftDetail, Text: "Practice interrupted. Reopen Crafts to retry."}}}
	}
	final := make(chan *price.Result, 1)
	final <- examples(false)
	close(final)
	return ui.Check{Item: it, Options: opts, Final: final}
}
