package main

import (
	"context"
	"strings"
	"time"

	"pricerth/internal/craft"
	"pricerth/internal/htc"
	"pricerth/internal/practice"
	"pricerth/internal/price"
	"pricerth/internal/ui"
)

// Exercise the actual modifier pool and solver offline. All prices are
// illustrative. Use a magic item so both rarity upgrades and adds are visible.
func targetExample(opts *ui.Options, goals, query string) scenario {
	it, err := practice.Tiara()
	if err != nil {
		panic(err)
	}
	opts.StartTargets = true
	opts.DemoGoals = strings.Split(goals, ";")
	opts.DemoQuery = query
	opts.Targets = func(ctx context.Context, _ *price.Result) (ui.TargetBackend, error) {
		engine, err := htc.New()
		if err != nil {
			return nil, err
		}
		return craft.NewTargetPlanner(ctx, craft.Inputs{Item: it, Engine: engine, CurrencyCost: practice.CurrencyCost})
	}
	return scenario{
		item:    it,
		finalAt: 180 * time.Millisecond,
		result:  &price.Result{Headline: price.Amount{Value: 1, Unit: price.UnitExalted}, Basis: price.BasisBelow, Rates: demoRates},
		crafts: cannedCrafts(func() []ui.CraftLine {
			return []ui.CraftLine{note("Use Plan to compare modifiers on this example item. Prices are illustrative.")}
		}),
	}
}
