package main

import (
	"context"
	"errors"

	"pricerth/internal/craft"
	"pricerth/internal/parser"
	"pricerth/internal/price"
	"pricerth/internal/ui"
)

// The planner works from the copied item and currency quotes. It does
// not need a headline valuation, a wider pool or another trade search.
func targetsFor(item *parser.Item, c *crafter) ui.TargetsFunc {
	if c == nil || !craft.Offered(item) || !craft.NeedsEngine(item) {
		return nil
	}
	return func(ctx context.Context, res *price.Result) (ui.TargetBackend, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if res == nil || res.Item == nil {
			return nil, errors.New("Check the item again to read its modifiers.")
		}
		eng, err := c.engine()
		if err != nil || eng == nil {
			return nil, errors.New("Could not load the crafting engine.")
		}
		in := craft.Inputs{Engine: eng, Item: res.Item, BudgetDivine: c.budget, CostSourceOff: c.opts.DisableNinja}
		if c.deps != nil {
			deps, opts := c.deps(), c.opts
			in.Rules = deps.Mods
			if opts.League == "" {
				opts.League = res.League
			}
			in.CurrencyCost = func(ctx context.Context, name string) (float64, bool) {
				return price.CheckedCost(ctx, deps, opts, res, name)
			}
		}
		return craft.NewTargetPlanner(ctx, in)
	}
}
